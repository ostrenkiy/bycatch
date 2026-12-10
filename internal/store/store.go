package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"github.com/ostrenkiy/tq/internal/api"
)

// BusyTimeout is how long a connection waits for a lock held by another process before
// the operation fails as unavailable. It also bounds the switch to WAL on first open,
// which SQLite's busy handler does not cover.
const BusyTimeout = 10 * time.Second

// optimizeTimeout bounds PRAGMA optimize at close. Refreshing planner statistics is
// opportunistic: a process that is exiting must not queue behind other writers for it.
const optimizeTimeout = 200 * time.Millisecond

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
	db    *sql.DB
	path  string
	wrote atomic.Bool
}

// Open opens the store at path, creating the file, its directory and the schema when
// they are missing. Any number of processes may open the same new file at once: exactly
// one of them creates the schema and the others wait for it.
func Open(ctx context.Context, path string) (*Store, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, openError(path, err)
	}
	// The data directory holds people's task text; it is theirs alone.
	if err := os.MkdirAll(filepath.Dir(abs), 0o700); err != nil {
		return nil, openError(abs, err)
	}
	db, err := sql.Open("sqlite", dsn(abs, false))
	if err != nil {
		return nil, openError(abs, err)
	}
	// One connection: every transaction of this process queues on it, the pragmas in
	// the connection string are the only per-connection state, and there is one page
	// cache.
	db.SetMaxOpenConns(1)
	s := &Store{db: db, path: abs}
	if err := s.ensureWAL(ctx); err != nil {
		db.Close()
		return nil, wrapOpen(abs, err)
	}
	if err := s.migrate(ctx); err != nil {
		db.Close()
		return nil, wrapOpen(abs, err)
	}
	return s, nil
}

// Path is the absolute path of the store file.
func (s *Store) Path() string { return s.path }

// dsn builds the connection string. It is a file: URI so that a directory name with a
// space, '?', '#' or '%' in it survives, and so that mode=ro reaches SQLite (the driver
// drops SQLite's own parameters from a plain file name).
//
// A misspelt key or pragma name is ignored without an error by the driver and by SQLite
// alike; the store's tests read every setting back.
func dsn(abs string, readOnly bool) string {
	q := url.Values{}
	// The driver applies busy_timeout before the other pragmas whatever the order here.
	q.Add("_pragma", fmt.Sprintf("busy_timeout(%d)", BusyTimeout.Milliseconds()))
	if readOnly {
		q.Set("mode", "ro")
	} else {
		q.Add("_pragma", "foreign_keys(1)")
		q.Add("_pragma", "synchronous(NORMAL)")
		// Every transaction that is not opened read-only begins with BEGIN IMMEDIATE:
		// a transaction that reads first and writes later fails under contention
		// without ever consulting the busy timeout.
		q.Set("_txlock", "immediate")
	}
	// Times are bound as unix seconds by the callers, never as time.Time. Should one
	// slip through, this stores it as the same unix seconds instead of the driver's
	// default text, which includes the process-local monotonic clock reading.
	q.Set("_time_integer_format", "unix")
	u := url.URL{Scheme: "file", Path: abs, RawQuery: q.Encode()}
	return u.String()
}

// ensureWAL switches a new file to write-ahead logging. The mode persists in the file,
// so on every later open this is one read. It is not set through the connection string:
// on a new file several processes race for the switch, SQLite reports the loser busy at
// once without calling the busy handler, and the driver would fail the open.
func (s *Store) ensureWAL(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, BusyTimeout)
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
					"the store cannot use write-ahead logging here (journal mode stays %q)", mode).
					Hint("put the data directory on a local disk that this process may lock files on")
			}
		}
		if !IsBusy(err) {
			return err
		}
		select {
		case <-ctx.Done():
			return busyError()
		case <-time.After(delay):
		}
		if delay *= 2; delay > 50*time.Millisecond {
			delay = 50 * time.Millisecond
		}
	}
}

// migrate creates the schema in a new file. The version is read again inside the
// immediate transaction, so of any number of processes opening a new file at once
// exactly one creates the schema; the others wait on the write lock and then see it.
func (s *Store) migrate(ctx context.Context) error {
	if v, err := userVersion(ctx, s.db); err == nil && v == SchemaVersion {
		return nil
	}
	return s.Write(ctx, func(tx Tx) error {
		v, err := userVersion(ctx, tx)
		if err != nil {
			return err
		}
		switch {
		case v == SchemaVersion:
			return nil
		case v > SchemaVersion:
			return api.Errorf(api.CodeInternal,
				"the store has schema version %d and this program knows version %d", v, SchemaVersion).
				Hint("use the newer version of the program that last wrote this store")
		case v != 0:
			return api.Errorf(api.CodeInternal, "the store has schema version %d, which no release wrote", v).
				Hint("restore the store file from a copy, or move it away to start a new backlog")
		}
		var objects int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master`).Scan(&objects); err != nil {
			return err
		}
		if objects != 0 {
			return api.Errorf(api.CodeInternal, "the file is a database that this program did not create").
				Hint("move the file away, or point the data directory somewhere else")
		}
		if _, err := tx.ExecContext(ctx, Schema); err != nil {
			return fmt.Errorf("create schema: %w", err)
		}
		_, err = tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", SchemaVersion))
		return err
	})
}

// Write runs fn inside one immediate transaction and commits when fn returns nil. Every
// operation that changes the store does all of its reading and writing in one call, so
// that what it checked still holds when it writes. A failure, also a panic, changes
// nothing. Waiting longer than BusyTimeout for another writer is an unavailable error.
func (s *Store) Write(ctx context.Context, fn func(tx Tx) error) (err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return wrap(err)
	}
	done := false
	defer func() {
		if !done {
			tx.Rollback()
		}
	}()
	if err := fn(tx); err != nil {
		return wrap(err)
	}
	done = true
	if err := tx.Commit(); err != nil {
		return wrap(err)
	}
	s.wrote.Store(true)
	return nil
}

// Read runs fn inside one deferred transaction, so all of its statements see the same
// snapshot of the store. fn gets a Queryer and must not write: the driver's read-only
// option only makes the BEGIN deferred, and a write through such a transaction fails
// under contention instead of waiting.
func (s *Store) Read(ctx context.Context, fn func(q Queryer) error) error {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return wrap(err)
	}
	defer tx.Rollback()
	return wrap(fn(tx))
}

// Peek runs one cheap read outside any transaction. Operations use it to decide whether
// a write transaction is worth opening; whatever it reports is checked again inside one.
func (s *Store) Peek(ctx context.Context, query string, args ...any) *sql.Row {
	return s.db.QueryRowContext(ctx, query, args...)
}

// Close closes the connection. A connection that wrote first lets SQLite refresh the
// statistics its query planner uses, as SQLite advises for short-lived connections.
func (s *Store) Close() error {
	if s.wrote.Load() {
		ctx, cancel := context.WithTimeout(context.Background(), optimizeTimeout)
		_, _ = s.db.ExecContext(ctx, "PRAGMA optimize")
		cancel()
	}
	return s.db.Close()
}

// QueryDB is a second, read-only connection to a store file for statements the tool did
// not write itself (the query operation). The file is opened with mode=ro, so SQLite
// refuses every write to it, and the connection may attach no other database, which
// closes the remaining ways to reach a file: ATTACH and VACUUM INTO.
type QueryDB struct {
	db *sql.DB
}

// OpenQuery opens the read-only connection. The store file must exist already.
func OpenQuery(ctx context.Context, path string) (*QueryDB, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, openError(path, err)
	}
	db, err := sql.Open("sqlite", dsn(abs, true))
	if err != nil {
		return nil, openError(abs, err)
	}
	db.SetMaxOpenConns(1)
	q := &QueryDB{db: db}
	// Fail now, not on the first query, when the file cannot be opened.
	if err := q.Do(ctx, func(c Queryer) error {
		var n int
		return c.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master`).Scan(&n)
	}); err != nil {
		db.Close()
		return nil, wrapOpen(abs, err)
	}
	return q, nil
}

// Do runs fn on the read-only connection. The attach limit belongs to the physical
// connection, and database/sql replaces a connection that was interrupted (as a query
// that hits its timeout is), so the limit is set again on every use; it is one integer.
func (q *QueryDB) Do(ctx context.Context, fn func(c Queryer) error) error {
	conn, err := q.db.Conn(ctx)
	if err != nil {
		return wrap(err)
	}
	defer conn.Close()
	if _, err := sqlite.Limit(conn, sqlite3.SQLITE_LIMIT_ATTACHED, 0); err != nil {
		return wrap(err)
	}
	return wrap(fn(conn))
}

// Close closes the read-only connection.
func (q *QueryDB) Close() error { return q.db.Close() }

// IsBusy reports whether err is SQLite giving up on a lock held by another connection:
// SQLITE_BUSY in any of its extended forms, or SQLITE_PROTOCOL, which the WAL reports
// after too many failed attempts to start a transaction. The primary result code is the
// low byte of the driver's code; the message text is not reliable (only the plain busy
// code carries its name).
func IsBusy(err error) bool {
	var e *sqlite.Error
	if !errors.As(err, &e) {
		return false
	}
	switch e.Code() & 0xff {
	case sqlite3.SQLITE_BUSY, sqlite3.SQLITE_PROTOCOL:
		return true
	}
	return false
}

// IsReadOnly reports whether err is SQLite refusing a write to a read-only database.
func IsReadOnly(err error) bool {
	var e *sqlite.Error
	return errors.As(err, &e) && e.Code()&0xff == sqlite3.SQLITE_READONLY
}

// IsStatementError reports whether err is SQLite turning a statement down for what it
// says: a syntax error, a table or column that does not exist, a value too large, a
// function that is not allowed. Such an error is the fault of whoever wrote the
// statement, not of the store; the query operation tells its caller so. Like IsBusy, it
// goes by the primary result code, never by the message.
func IsStatementError(err error) bool {
	var e *sqlite.Error
	if !errors.As(err, &e) {
		return false
	}
	switch e.Code() & 0xff {
	case sqlite3.SQLITE_ERROR, sqlite3.SQLITE_TOOBIG, sqlite3.SQLITE_CONSTRAINT, sqlite3.SQLITE_MISMATCH,
		sqlite3.SQLITE_AUTH, sqlite3.SQLITE_RANGE:
		return true
	}
	return false
}

func busyError() *api.Error {
	return api.Errorf(api.CodeUnavailable, "the store is busy: another process held it for more than %s",
		BusyTimeout).Hint("run the command again; nothing was changed")
}

// wrap turns the failures a caller can do something about into api errors and leaves
// the rest as they are.
func wrap(err error) error {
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
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return api.Errorf(api.CodeUnavailable, "the operation was interrupted before it finished").
			Hint("run the command again; nothing was changed")
	}
	return err
}

func wrapOpen(path string, err error) error {
	err = wrap(err)
	var ae *api.Error
	if errors.As(err, &ae) {
		return err
	}
	return openError(path, err)
}

func openError(path string, err error) error {
	return api.Errorf(api.CodeInternal, "cannot open the store at %s: %v", path, err).
		Hint("check that the directory exists and that this user may write to it")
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
