package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

// BusyTimeout is how long a connection waits for a lock held by another process before
// the operation fails as unavailable. It also bounds the switch to WAL on first open,
// which SQLite's busy handler does not cover.
const BusyTimeout = 10 * time.Second

// Path is the one definition of where a project's store lives: the file named after the
// product, with the extension .db, in a directory of its own under the data directory.
// Each project has its own directory so that a harness sandbox can be given write access
// to one project's store, with the files SQLite keeps beside it, and to nothing else.
// Open creates both directories on first use, for their owner alone.
//
// No path is ever built from a name that is not a project name: a caller checks the
// name with ValidProject first and reports what is wrong with it, and Path panics on a
// name that got past that, rather than hand back a path outside the data directory.
func Path(dataDir, project string) string {
	if !ValidProject(project) {
		panic(fmt.Sprintf("store.Path: %q is not a project name; check it with store.ValidProject first", project))
	}
	dir := filepath.Join(dataDir, project)
	return brand.Settled(filepath.Join(dir, brand.Name+".db"), filepath.Join(dir, brand.Former+".db"))
}

// ValidProject reports whether name can name a project: lower-case letters, digits,
// '.', '_' and '-', at most 64 bytes, starting with a letter or a digit. That is the
// pattern ^[a-z0-9][a-z0-9._-]{0,63}$ of DESIGN section 2; a name that matches it is one
// path element and cannot leave the data directory.
func ValidProject(name string) bool {
	if len(name) == 0 || len(name) > 64 {
		return false
	}
	for i := 0; i < len(name); i++ {
		switch c := name[i]; {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9':
		case i > 0 && (c == '.' || c == '_' || c == '-'):
		default:
			return false
		}
	}
	return true
}

// Queryer is the read side of a transaction. It has the same methods as rank.Queryer,
// so a value of one type can be passed where the other is wanted.
type Queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Tx is a write transaction: a Queryer that can also change the store.
type Tx interface {
	Queryer
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// Store is one project's SQLite file, opened for reading and writing through a single
// connection. It is safe for concurrent use: transactions queue on that connection.
type Store struct {
	db   *sql.DB
	path string
	file File

	copied string // Copied
}

// File says which of this program's database files a Store is: the schema of its first
// version, and the steps from each version to the next. The project's store is one such
// file (Open); the buffer for leftovers, which lies beside it, is another. Both are opened
// with the same settings: write-ahead logging, the busy timeout, an immediate lock for
// every write.
type File struct {
	Schema string // the DDL of version 1, which never changes once it was released

	// Upgrades are the steps to the later versions, in order: the first takes a file from
	// version 1 to 2, the next from 2 to 3. Each is SQL that runs inside a transaction. A
	// new version is one more step at the end; a step that was released never changes. A
	// new file takes every step too, so that it cannot differ from one that was upgraded.
	Upgrades []string

	// A file can say which older programs may go on using it: the table `format` with the number of
	// the oldest version that reads and writes it well (`readable_from`), made and kept up to date
	// by the steps. A file without the table is for its own version and later ones.

	// Copies is how many copies of the file are kept, each from before an upgrade (copy.go). With 0
	// none is made.
	Copies int

	// Durable makes a commit wait until it is on the disk, so that a power failure loses nothing
	// that was confirmed. Without it the last commits can be gone after one, and the file is whole.
	Durable bool

	// Noun is what messages call the file ("store"), and Fresh what moving a file that
	// cannot be used out of the way gives ("to start a new backlog").
	Noun  string
	Fresh string
}

// Version is the version a file has after the last step. It is stored in PRAGMA
// user_version.
func (f File) Version() int { return 1 + len(f.Upgrades) }

// backlog is the project's store: the file Open opens.
var backlog = File{Schema: Schema, Noun: "store", Fresh: "to start a new backlog"}

// Open opens the store at path, creating the file, its directories and the schema when
// they are missing. Any number of processes may open the same new file at once: exactly
// one of them creates the schema and the others wait for it. A context that ends while
// Open waits for another process is an unavailable error.
func Open(ctx context.Context, path string) (*Store, error) {
	return OpenFile(ctx, path, backlog)
}

// OpenFile is Open for a database file of another kind: it creates the file with f's
// schema when it is missing, and refuses a file that holds anything else.
func OpenFile(ctx context.Context, path string, f File) (*Store, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, f.openError(path, err)
	}
	// The data directory and the project's directory in it (see Path) hold people's task
	// text; whichever of them is missing is created for its owner alone.
	if err := os.MkdirAll(filepath.Dir(abs), 0o700); err != nil {
		return nil, f.openError(abs, err)
	}
	s, err := connect(abs, f)
	if err != nil {
		return nil, f.openError(abs, err)
	}
	// A file somebody else made, or a newer version of this program, is refused before
	// anything is written to it: the switch to write-ahead logging below is stored in
	// the file.
	// Inside one read transaction, so that the version and the list of tables are read
	// from the same state of the file: between two separate reads another process can
	// commit the schema, and a store that was just created would look like a database
	// with tables and no version, which is what a foreign file looks like.
	if err := s.Read(ctx, func(q Queryer) error { return s.refuseForeign(ctx, q) }); err != nil {
		s.db.Close()
		return nil, f.wrapOpen(ctx, abs, err)
	}
	if err := s.ensureWAL(ctx); err != nil {
		s.db.Close()
		return nil, f.wrapOpen(ctx, abs, err)
	}
	if err := s.migrate(ctx); err != nil {
		s.db.Close()
		return nil, f.wrapOpen(ctx, abs, err)
	}
	dropped, err := s.discardStatistics(ctx)
	if err != nil {
		s.db.Close()
		return nil, f.wrapOpen(ctx, abs, err)
	}
	if dropped {
		copied := s.copied
		// This connection read the statistics with the schema, before it dropped
		// them, and would go on planning with them. A new connection has none.
		s.db.Close()
		if s, err = connect(abs, f); err != nil {
			return nil, f.openError(abs, err)
		}
		s.copied = copied
	}
	return s, nil
}

// connect opens the one connection of a Store without reading the file.
func connect(abs string, f File) (*Store, error) { return connectBy(abs, f, dsn(abs, f)) }

func connectBy(abs string, f File, dsn string) (*Store, error) {
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	// One connection: every transaction of this process queues on it, the pragmas in
	// the connection string are the only per-connection state, and there is one page
	// cache.
	db.SetMaxOpenConns(1)
	return &Store{db: db, path: abs, file: f}, nil
}

// discardStatistics removes the query planner's statistics tables when the file holds
// any, and reports whether it did. The store gathers none (see Close), so these were
// left by something else: an older build's PRAGMA optimize, or an ANALYZE somebody ran
// on the file. They describe the store as it was then (one task, perhaps), every
// connection plans with them for as long as they are there, and against a table said to
// hold one row SQLite reads the whole table rather than look a row up by id, a choice no
// hint in a statement can overrule. Dropping the tables changes the schema version of
// the file, so every other connection to it, a long-lived server's included, reads the
// schema again and forgets the statistics too.
func (s *Store) discardStatistics(ctx context.Context) (bool, error) {
	const find = `SELECT name FROM sqlite_master WHERE type = 'table' AND name GLOB 'sqlite_stat[1-4]'`
	var name string
	if err := s.db.QueryRowContext(ctx, find+` LIMIT 1`).Scan(&name); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	dropped := false
	err := s.Write(ctx, func(tx Tx) error {
		rows, err := tx.QueryContext(ctx, find)
		if err != nil {
			return err
		}
		var names []string
		for rows.Next() {
			if err := rows.Scan(&name); err != nil {
				rows.Close()
				return err
			}
			names = append(names, name)
		}
		if err := rows.Close(); err != nil {
			return err
		}
		for _, n := range names {
			// The names matched the pattern above: no quoting is needed.
			if _, err := tx.ExecContext(ctx, "DROP TABLE "+n); err != nil {
				return err
			}
			dropped = true
		}
		return nil
	})
	return dropped && err == nil, err
}

// refuseForeign says whether the file is one this program must leave alone: a database
// something else created, or a store of a schema version this build does not know. It
// only reads. A file that does not exist yet, or is empty, is fine, and so is one of an
// earlier version, which migrate upgrades.
func (s *Store) refuseForeign(ctx context.Context, q Queryer) error {
	v, err := userVersion(ctx, q)
	if err != nil {
		return err
	}
	f := s.file
	switch {
	case v >= 1 && v <= f.Version():
		return nil
	case v > f.Version() && opensTo(ctx, q, f.Version()):
		return nil // the later steps only added what this program need not know
	case v > f.Version():
		return api.Errorf(api.CodeInternal,
			"the %s has schema version %d and this program knows version %d", f.Noun, v, f.Version()).
			Hint("nothing is wrong with the file, so leave it where it is: use the newer version of the program that last wrote this %s", f.Noun)
	case v != 0:
		return api.Errorf(api.CodeInternal, "the %s has schema version %d, which no release wrote", f.Noun, v).
			Hint("something else wrote that number: restore the %s file from a copy", f.Noun)
	}
	var objects int
	if err := q.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master`).Scan(&objects); err != nil {
		return err
	}
	if objects != 0 {
		return api.Errorf(api.CodeInternal, "the file is a database that this program did not create").
			Hint("move the file away, or point the data directory somewhere else")
	}
	return nil
}

// opensTo reports whether a file says that programs of this version may use it.
func opensTo(ctx context.Context, q Queryer, version int) bool {
	var from int
	err := q.QueryRowContext(ctx, `SELECT readable_from FROM format`).Scan(&from)
	return err == nil && from >= 1 && from <= version
}

// Path is the absolute path of the store file.
func (s *Store) Path() string { return s.path }

// dsn builds the connection string. It is a file: URI so that a directory name with a
// space, '?', '#' or '%' in it survives, and so that mode=ro reaches SQLite (the driver
// drops SQLite's own parameters from a plain file name).
//
// A misspelt key or pragma name is ignored without an error by the driver and by SQLite
// alike; the store's tests read every setting back.
func dsn(abs string, f File) string {
	q := url.Values{}
	q.Add("_pragma", "foreign_keys(1)")
	if f.Durable {
		q.Add("_pragma", "synchronous(FULL)")
		// On a Mac an ordinary flush leaves the data in the drive's own memory. Elsewhere this
		// changes nothing.
		q.Add("_pragma", "fullfsync(1)")
	} else {
		q.Add("_pragma", "synchronous(NORMAL)")
	}
	// Every transaction that is not opened read-only begins with BEGIN IMMEDIATE:
	// a transaction that reads first and writes later fails under contention
	// without ever consulting the busy timeout.
	q.Set("_txlock", "immediate")
	return uriOf(abs, q)
}

// readOnlyDSN is dsn for a connection that writes nothing.
func readOnlyDSN(abs string) string {
	q := url.Values{}
	q.Set("mode", "ro")
	// What a statement sorts or materialises beyond its cache goes to a temporary
	// file, never to memory without bound. This is SQLite's default as the driver
	// builds it; the query connection does not rely on that.
	q.Add("_pragma", "temp_store(1)")
	return uriOf(abs, q)
}

func uriOf(abs string, q url.Values) string {
	// The driver applies busy_timeout before the other pragmas whatever the order here.
	q.Add("_pragma", fmt.Sprintf("busy_timeout(%d)", BusyTimeout.Milliseconds()))
	// Times are bound as unix seconds by the callers, never as time.Time. Should one
	// slip through, this stores it as the same unix seconds instead of the driver's
	// default text, which includes the process-local monotonic clock reading.
	q.Set("_time_integer_format", "unix")
	u := url.URL{Scheme: "file", Path: uriPath(abs, filepath.Separator), RawQuery: q.Encode()}
	return u.String()
}

// uriPath is the path of the file: URI for an absolute file name of a platform whose
// path separator is sep.
//
// The path of such a URI begins with a slash and is written with slashes. A Unix name
// is one already. A Windows name is not: C:\dir\bycatch.db has to become /C:/dir/bycatch.db, or
// the URI reads file://C:..., the drive letter stands where the host belongs, and SQLite
// refuses the address. SQLite takes the slash before a drive letter off again. A share,
// \\host\share\dir, keeps both of its slashes and makes file:////host/share/dir.
func uriPath(abs string, sep byte) string {
	if sep != '/' {
		abs = strings.ReplaceAll(abs, string(sep), "/")
	}
	if !strings.HasPrefix(abs, "/") {
		abs = "/" + abs
	}
	return abs
}

// ensureWAL switches a new file to write-ahead logging. The mode persists in the file,
// so on every later open this is one read. It is not set through the connection string:
// on a new file several processes race for the switch, SQLite reports the loser busy at
// once without calling the busy handler, and the driver would fail the open.
func (s *Store) ensureWAL(caller context.Context) error {
	ctx, cancel := context.WithTimeout(caller, BusyTimeout)
	defer cancel()
	delay := time.Millisecond
	for {
		mode, err := queryText(ctx, s.db, "PRAGMA journal_mode")
		if err == nil && mode == "wal" {
			return nil
		}
		if err == nil {
			mode, err = queryText(ctx, s.db, "PRAGMA journal_mode=WAL")
			if err == nil {
				if mode == "wal" {
					return nil
				}
				// SQLite keeps the old mode, without an error, when the file system
				// offers no shared memory (for instance when a sandbox forces
				// dot-file locking). Several processes could then corrupt each
				// other's view of the store, so this is fatal.
				return api.Errorf(api.CodeInternal,
					"the %s cannot use write-ahead logging here (journal mode stays %q)", s.file.Noun, mode).
					Hint("put the data directory on a local disk that this process may lock files on")
			}
		}
		if !IsBusy(err) {
			return err
		}
		select {
		case <-ctx.Done():
			if caller.Err() != nil {
				return waitedError()
			}
			return busyError()
		case <-time.After(delay):
		}
		if delay *= 2; delay > 50*time.Millisecond {
			delay = 50 * time.Millisecond
		}
	}
}

// migrate brings a file to the version this program knows: it creates the schema in a new
// file, and takes an older one through the steps it lacks. The version is read again inside
// the immediate transaction, so of any number of processes opening such a file at once
// exactly one does the work; the others wait on the write lock and then see it. All steps
// and the new number are one transaction: a file is upgraded whole or stays as it was.
func (s *Store) migrate(ctx context.Context) error {
	if v, err := userVersion(ctx, s.db); err == nil && v >= s.file.Version() {
		return nil
	}
	copied := ""
	err := s.Write(ctx, func(tx Tx) error {
		// Checked again under the write lock: another process may have created the
		// schema, or a foreign one, since Open looked.
		if err := s.refuseForeign(ctx, tx); err != nil {
			return err
		}
		v, err := userVersion(ctx, tx)
		if err != nil || v >= s.file.Version() {
			return err
		}
		if v == 0 {
			if _, err := tx.ExecContext(ctx, s.file.Schema); err != nil {
				return fmt.Errorf("create schema: %w", err)
			}
			v = 1
		} else if s.file.Copies > 0 {
			if copied, err = s.copyBefore(ctx, tx, v); err != nil {
				return err
			}
		}
		for ; v < s.file.Version(); v++ {
			if _, err := tx.ExecContext(ctx, s.file.Upgrades[v-1]); err != nil {
				return fmt.Errorf("upgrade the %s from version %d to %d: %w", s.file.Noun, v, v+1, err)
			}
		}
		_, err = tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", s.file.Version()))
		return err
	})
	if err != nil {
		if copied != "" {
			os.Remove(copied) // the file is as it was, and the next try makes a new one
		}
		return err
	}
	if copied != "" {
		s.copied = copied
		s.dropOldCopies()
	}
	return nil
}

// Write runs fn inside one immediate transaction and commits when fn returns nil. Every
// operation that changes the store does all of its reading and writing in one call, so
// that what it checked still holds when it writes. A failure, also a panic, changes
// nothing.
//
// Waiting for another writer ends with an unavailable error, which is safe to retry:
// after BusyTimeout, or as soon as ctx is done, whichever comes first. The driver's busy
// handler watches the context of the statement it waits for, so the wait for the write
// lock ends within moments of a caller's deadline; so does the wait for this process's
// one connection, and so does a statement that is running. A context that ends after fn
// has returned still stops the commit: either everything is written or nothing is.
func (s *Store) Write(ctx context.Context, fn func(tx Tx) error) (err error) {
	if ctx.Err() != nil {
		return stoppedError(ctx)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return beginError(ctx, err)
	}
	done := false
	defer func() {
		if !done {
			tx.Rollback()
		}
	}()
	if err := fn(tx); err != nil {
		return Classify(ctx, err)
	}
	done = true
	if err := tx.Commit(); err != nil {
		// The commit did not happen: database/sql and the driver both roll back a
		// transaction whose commit fails or whose context has ended.
		return Classify(ctx, err)
	}
	return nil
}

// Read runs fn inside one deferred transaction, so all of its statements see the same
// snapshot of the store. fn gets a Queryer and must not write: the driver's read-only
// option only makes the BEGIN deferred, and a write through such a transaction fails
// under contention instead of waiting.
func (s *Store) Read(ctx context.Context, fn func(q Queryer) error) error {
	if ctx.Err() != nil {
		return stoppedError(ctx)
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return beginError(ctx, err)
	}
	defer tx.Rollback()
	return Classify(ctx, fn(tx))
}

// Peek runs one cheap read outside any transaction. Operations use it to decide whether
// a write transaction is worth opening; whatever it reports is checked again inside one.
// The error, which the row reports when it is scanned, is the driver's own: Classify
// says what a caller can do about it.
func (s *Store) Peek(ctx context.Context, query string, args ...any) *sql.Row {
	return s.db.QueryRowContext(ctx, query, args...)
}

// Close closes the connection and nothing more. The store never gathers statistics for
// SQLite's query planner: no PRAGMA optimize here (DESIGN section 2 asked for it "before
// closing a connection that wrote"; that line is withdrawn) and no ANALYZE anywhere.
// Statistics are stored in the file and outlive whoever wrote them: gathered on a store
// of one task they said "one row" about every table to every later connection, and a
// long-lived server never reloads them at all, so the same statement got different plans
// in different processes. The statements pin their own plans instead (join order and
// index by name), and a test checks them under statistics that lie in both directions.
func (s *Store) Close() error {
	return s.db.Close()
}

// QueryDB is a second, read-only connection to a store file for statements the tool did
// not write itself (the query operation). The file is opened with mode=ro, so SQLite
// refuses every write to it, and the connection may attach no other database, which
// closes the remaining ways to reach a file: ATTACH and VACUUM INTO.
//
// Such a statement must not be able to take the process down by what it builds, because
// in serve mode the memory is everybody's. Do sets the limits below on the connection
// and refuses the functions in queryDenied: no value larger than QueryValueLimit is
// ever built, by any function. What SQLite sorts or materialises beyond its page cache
// goes to temporary files (see dsn), which costs disk for as long as the statement
// runs, not memory.
//
// One thing the driver does not offer: a bound on the memory of one connection. PRAGMA
// hard_heap_limit is accepted and reads back, but the SQLite the driver ships is built
// without memory statistics (SQLITE_DEFAULT_MEMSTATUS=0), so the limit is never
// enforced. It would be the limit of the whole process besides, the store's own
// connection and export included, and once lowered a pragma cannot raise it again. It
// is not used. What stays unbounded is therefore the number of values a statement keeps
// alive at one time, each of them at most QueryValueLimit: one for every column of a
// row, and the row again at every level of a nested subquery and in every term of a
// compound SELECT. The limits on columns, arguments and terms bound each factor, not
// the product: an ordinary statement holds kilobytes, a statement written for the
// purpose can still hold gigabytes (the core's tests measure both). Only a process of
// its own, with a limit from the operating system, bounds that; a server that must not
// trust its callers that far runs query in one.
type QueryDB struct {
	db *sql.DB
}

const (
	// QueryValueLimit is the largest value, in bytes, that a statement on the query
	// connection may read, build or return: any text or blob, and any row SQLite puts
	// together for a sort, a group or a temporary table. SQLite's own default is a
	// thousand times that, enough for one SELECT zeroblob(...) to take the process
	// down. One mebibyte is the size of the largest request the server accepts, so
	// every text that reached the store through it can still be read here, and it is
	// some hundred times what a long note holds.
	QueryValueLimit = 1 << 20

	// QueryStatementLimit is the longest statement, in bytes, the query connection
	// compiles. Statements people and agents write are a few hundred bytes; what a
	// statement can keep alive grows with its length.
	QueryStatementLimit = 16 << 10
)

// queryLimits are the SQLite limits of the query connection, each set by Do. They are
// SQLite's own tool against statements that are simply expensive. The value limit bounds
// one value; the others bound how many values one statement holds at a time: a result
// row keeps one per column, a function call one per argument, and each term of a
// compound SELECT its own row. The defaults (2000 columns, 1000 arguments, 500 terms)
// multiply the value limit into gigabytes. The schema's widest view has 26 columns and
// its longest compound SELECT four terms.
var queryLimits = []struct {
	id, max int
}{
	{sqlite3.SQLITE_LIMIT_ATTACHED, 0},
	{sqlite3.SQLITE_LIMIT_LENGTH, QueryValueLimit},
	{sqlite3.SQLITE_LIMIT_SQL_LENGTH, QueryStatementLimit},
	{sqlite3.SQLITE_LIMIT_COLUMN, 100},
	{sqlite3.SQLITE_LIMIT_FUNCTION_ARG, 32},
	{sqlite3.SQLITE_LIMIT_COMPOUND_SELECT, 16},
}

// queryDenied are the functions the query connection refuses to compile, because they
// build their result without regard for the value limit and only find out at the end
// that it is too large. The four JSON aggregates grow with every row they are given;
// json_pretty repeats its indentation, and highlight its two markers, as often as the
// text they are given has elements, inside one call that cannot be interrupted. (Every
// other function either checks the limit as it goes or builds at most a small multiple
// of its arguments, which the limits above bound; a test holds the list of functions
// the driver offers to that review.)
var queryDenied = map[string]bool{
	"json_group_array":   true,
	"json_group_object":  true,
	"jsonb_group_array":  true,
	"jsonb_group_object": true,
	"json_pretty":        true,
	"highlight":          true,
}

// FunctionDenied is the error of a statement that calls a function the query connection
// does not offer.
type FunctionDenied struct {
	Name string
}

func (e *FunctionDenied) Error() string {
	return "the function " + e.Name + " is not available on the query connection"
}

// queryDeniedPragmas are the pragmas the query connection refuses to run. A statement
// reaches a pragma that reads as a table-valued function, pragma_NAME, and this one
// answers with the path of the store file. In serve mode that is a path on the
// server's machine (its data directory: by default the home directory, the user's
// name), which is not for whoever holds a token. No other pragma that can be read this
// way names a path; a test of the core reads them all.
var queryDeniedPragmas = map[string]bool{
	"database_list": true,
}

// PragmaDenied is the error of a statement that reads a pragma the query connection
// does not offer. Name is the pragma's own name, without the pragma_ of the function.
type PragmaDenied struct {
	Name string
}

func (e *PragmaDenied) Error() string {
	return "the pragma " + e.Name + " is not available on the query connection"
}

// OpenQuery opens the read-only connection. The store file must exist already.
func OpenQuery(ctx context.Context, path string) (*QueryDB, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, backlog.openError(path, err)
	}
	db, err := sql.Open("sqlite", readOnlyDSN(abs))
	if err != nil {
		return nil, backlog.openError(abs, err)
	}
	db.SetMaxOpenConns(1)
	q := &QueryDB{db: db}
	// Fail now, not on the first query, when the file cannot be opened.
	if err := q.Do(ctx, func(c Queryer) error {
		var n int
		return c.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master`).Scan(&n)
	}); err != nil {
		db.Close()
		return nil, backlog.wrapOpen(ctx, abs, err)
	}
	return q, nil
}

// Do runs fn on the read-only connection. The limits and the list of refused functions
// belong to the physical connection, and database/sql replaces a connection that was
// interrupted (as a query that hits its timeout is), so they are set again on every
// use; it is a handful of integers and one callback. A statement that names a refused
// function fails with a *FunctionDenied, one that reads a refused pragma with a
// *PragmaDenied.
func (q *QueryDB) Do(ctx context.Context, fn func(c Queryer) error) error {
	if ctx.Err() != nil {
		return stoppedError(ctx)
	}
	conn, err := q.db.Conn(ctx)
	if err != nil {
		return beginError(ctx, err)
	}
	defer conn.Close()
	for _, l := range queryLimits {
		if _, err := sqlite.Limit(conn, l.id, l.max); err != nil {
			return Classify(ctx, err)
		}
	}
	denied, deniedPragma := "", ""
	if err := conn.Raw(func(driverConn any) error {
		r, ok := driverConn.(sqlite.AuthorizerRegisterer)
		if !ok {
			return fmt.Errorf("the driver connection %T takes no authorizer", driverConn)
		}
		// SQLite asks while it compiles a statement, once for every function the
		// statement or a view it reads names, by the name the function is registered
		// under, and once for a pragma it reads, by the pragma's name. Everything else
		// is allowed: what a statement may touch is decided by the read-only file and
		// the attach limit, not here.
		return r.RegisterAuthorizer(func(action sqlite.AuthorizerActionCode, pragma, name, _, _ string) sqlite.AuthorizerReturnCode {
			switch {
			case action == sqlite.AuthFunction && queryDenied[strings.ToLower(name)]:
				denied = strings.ToLower(name)
				return sqlite.AuthorizerDeny
			case action == sqlite.AuthPragma && queryDeniedPragmas[strings.ToLower(pragma)]:
				deniedPragma = strings.ToLower(pragma)
				return sqlite.AuthorizerDeny
			}
			return sqlite.AuthorizerOK
		})
	}); err != nil {
		return Classify(ctx, err)
	}
	err = fn(conn)
	switch {
	case err != nil && denied != "":
		return &FunctionDenied{Name: denied}
	case err != nil && deniedPragma != "":
		return &PragmaDenied{Name: deniedPragma}
	}
	return Classify(ctx, err)
}

// Close closes the read-only connection.
func (q *QueryDB) Close() error { return q.db.Close() }

// IsBusy reports whether err is SQLite giving up on a lock held by another connection:
// SQLITE_BUSY in any of its extended forms, or SQLITE_PROTOCOL, which the WAL reports
// after too many failed attempts to start a transaction. The primary result code is the
// low byte of the driver's code; the message text is not reliable (only the plain busy
// code carries its name).
func IsBusy(err error) bool {
	switch primaryCode(err) {
	case sqlite3.SQLITE_BUSY, sqlite3.SQLITE_PROTOCOL:
		return true
	}
	return false
}

// IsReadOnly reports whether err is SQLite refusing a write to a read-only database.
func IsReadOnly(err error) bool {
	return primaryCode(err) == sqlite3.SQLITE_READONLY
}

// IsStatementError reports whether err is SQLite turning a statement down for what it
// says: a syntax error, a table or column that does not exist, a value too large, a
// function that is not allowed. Such an error is the fault of whoever wrote the
// statement, not of the store; the query operation tells its caller so. Like IsBusy, it
// goes by the primary result code, never by the message.
func IsStatementError(err error) bool {
	switch primaryCode(err) {
	case sqlite3.SQLITE_ERROR, sqlite3.SQLITE_TOOBIG, sqlite3.SQLITE_CONSTRAINT, sqlite3.SQLITE_MISMATCH,
		sqlite3.SQLITE_AUTH, sqlite3.SQLITE_RANGE:
		return true
	}
	return false
}

// IsTooBig reports whether err is SQLite refusing a value, a row or a statement larger
// than the connection's limit (see QueryValueLimit).
func IsTooBig(err error) bool {
	return primaryCode(err) == sqlite3.SQLITE_TOOBIG
}

// IsOutOfSpace reports whether err is SQLite running out of memory or of room for its
// temporary files while it ran a statement. On the query connection that is the
// statement asking for more than it may have, not the store failing.
func IsOutOfSpace(err error) bool {
	switch primaryCode(err) {
	case sqlite3.SQLITE_NOMEM, sqlite3.SQLITE_FULL:
		return true
	}
	return false
}

// primaryCode returns the primary result code of an error from SQLite, or -1 when err
// is none.
func primaryCode(err error) int {
	var e *sqlite.Error
	if !errors.As(err, &e) {
		return -1
	}
	return e.Code() & 0xff
}

const retryHint = "run the command again; nothing was changed"

func busyError() *api.Error {
	return api.Errorf(api.CodeUnavailable, "the store is busy: another process held it for more than %s",
		BusyTimeout).Hint(retryHint)
}

// waitedError is busyError for a caller that could not wait as long as BusyTimeout: its
// context ended while it waited for the store.
func waitedError() *api.Error {
	return api.Errorf(api.CodeUnavailable, "the store is busy: it was in use for as long as this command could wait").
		Hint(retryHint)
}

// stoppedError is the error of work that began and was cut short because its context
// ended: a deadline, or a caller that went away.
func stoppedError(ctx context.Context) *api.Error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return api.Errorf(api.CodeUnavailable, "the command ran out of time before it finished").Hint(retryHint)
	}
	return api.Errorf(api.CodeUnavailable, "the command was interrupted before it finished").Hint(retryHint)
}

// beginError classifies a failure to get hold of the store: the connection, which the
// commands of one process share, or the lock that BEGIN takes.
func beginError(ctx context.Context, err error) error {
	if ctx.Err() != nil && !IsBusy(err) {
		var ae *api.Error
		if !errors.As(err, &ae) {
			return waitedError()
		}
	}
	return Classify(ctx, err)
}

// Classify turns the failures a caller can do something about into api errors and
// leaves the rest as they are. Two failures are safe to retry, and are unavailable
// errors: a lock another process held for longer than BusyTimeout, and work cut short
// because ctx is done. With ctx done, any error that is not an api error already counts
// as the second: the driver reports an interrupted statement in several ways, and
// database/sql answers for a transaction it has rolled back itself.
func Classify(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	var ae *api.Error
	if errors.As(err, &ae) {
		return err
	}
	if IsBusy(err) {
		return busyError()
	}
	if ctx != nil && ctx.Err() != nil {
		return stoppedError(ctx)
	}
	// A context of the caller's own making, such as the timer of one statement.
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return api.Errorf(api.CodeUnavailable, "the command was interrupted before it finished").Hint(retryHint)
	}
	return err
}

// wrapOpen is Classify for a store that could not be opened: what is not safe to retry
// names the path and says what to check.
func (f File) wrapOpen(ctx context.Context, path string, err error) error {
	err = Classify(ctx, err)
	var ae *api.Error
	if errors.As(err, &ae) {
		return err
	}
	return f.openError(path, err)
}

func (f File) openError(path string, err error) error {
	e := api.Errorf(api.CodeInternal, "cannot open the %s at %s: %v", f.Noun, path, err)
	switch primaryCode(err) {
	case sqlite3.SQLITE_NOTADB, sqlite3.SQLITE_CORRUPT:
		// The directory is fine; the file is not a store, or no longer a whole one.
		return e.Hint("restore the %s file from a copy, or move it away %s", f.Noun, f.Fresh).
			Hint("or point the data directory somewhere else")
	}
	return e.Hint("check that the directory exists and that this user may write to it")
}

func queryText(ctx context.Context, db *sql.DB, query string) (string, error) {
	var s string
	err := db.QueryRowContext(ctx, query).Scan(&s)
	return s, err
}

func userVersion(ctx context.Context, q Queryer) (int, error) {
	var v int
	err := q.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v)
	return v, err
}
