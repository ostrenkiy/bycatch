package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
)

const helperEnv = "STORE_TEST_HELPER_PATH"

// TestMain doubles as the helper process of TestFirstOpenAcrossProcesses: with the
// environment variable set, the test binary opens the store like a short-lived command
// would, writes one row and exits.
func TestMain(m *testing.M) {
	if path := os.Getenv(helperEnv); path != "" {
		os.Exit(helperOpenAndWrite(path))
	}
	os.Exit(m.Run())
}

func helperOpenAndWrite(path string) int {
	ctx := context.Background()
	s, err := Open(ctx, path)
	if err != nil {
		fmt.Fprintln(os.Stderr, "open:", err)
		return 1
	}
	err = s.Write(ctx, func(tx Tx) error {
		_, err := tx.ExecContext(ctx, insertTask, fmt.Sprintf("from pid %d", os.Getpid()))
		return err
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "write:", err)
		return 1
	}
	if err := s.Close(); err != nil {
		fmt.Fprintln(os.Stderr, "close:", err)
		return 1
	}
	return 0
}

const insertTask = `INSERT INTO task(title, origin_kind, origin_actor, created_at, updated_at)
                    VALUES(?, 'agent', 'test', 1000, 1000)`

func openTemp(t *testing.T) *Store {
	t.Helper()
	s, err := Open(context.Background(), Path(t.TempDir(), "p"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func mustWrite(t *testing.T, s *Store, query string, args ...any) {
	t.Helper()
	ctx := context.Background()
	if err := s.Write(ctx, func(tx Tx) error {
		_, err := tx.ExecContext(ctx, query, args...)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func readInt(t *testing.T, s *Store, query string, args ...any) int {
	t.Helper()
	ctx := context.Background()
	var n int
	if err := s.Read(ctx, func(q Queryer) error {
		return q.QueryRowContext(ctx, query, args...).Scan(&n)
	}); err != nil {
		t.Fatal(err)
	}
	return n
}

// A misspelt pragma or connection-string key is ignored without an error, so every
// setting DESIGN section 2 names is read back from a live connection.
func TestPragmasReadBack(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	for _, c := range []struct {
		pragma string
		want   string
	}{
		{"journal_mode", "wal"},
		{"foreign_keys", "1"},
		{"synchronous", "1"}, // NORMAL
		{"busy_timeout", fmt.Sprint(BusyTimeout.Milliseconds())},
		{"user_version", fmt.Sprint(SchemaVersion)},
	} {
		var got string
		if err := s.Peek(ctx, "PRAGMA "+c.pragma).Scan(&got); err != nil {
			t.Fatalf("PRAGMA %s: %v", c.pragma, err)
		}
		if got != c.want {
			t.Errorf("PRAGMA %s = %q, want %q", c.pragma, got, c.want)
		}
	}
	// Foreign keys are enforced, not merely reported.
	err := s.Write(ctx, func(tx Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO criterion(task_id, pos, text) VALUES(999, 1, 'x')`)
		return err
	})
	if err == nil {
		t.Error("a criterion for a task that does not exist was accepted: foreign keys are off")
	}
}

// A file whose commits have to outlast a power failure says so to SQLite, also for a Mac.
func TestADurableFile(t *testing.T) {
	f := lists(1)
	f.Durable = true
	s := openList(t, filepath.Join(t.TempDir(), "list.db"), f)
	defer s.Close()
	for pragma, want := range map[string]int{"synchronous": 2, "fullfsync": 1} {
		if got := readInt(t, s, "PRAGMA "+pragma); got != want {
			t.Errorf("PRAGMA %s = %d, want %d", pragma, got, want)
		}
	}
}

// The settings also hold on a connection the pool opens later, because they live in the
// connection string and not in statements run once after Open.
func TestPragmasOnAReplacedConnection(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	s.db.SetMaxIdleConns(0) // every statement now gets a new physical connection
	for pragma, want := range map[string]string{"foreign_keys": "1", "synchronous": "1", "journal_mode": "wal",
		"busy_timeout": fmt.Sprint(BusyTimeout.Milliseconds())} {
		var got string
		if err := s.Peek(ctx, "PRAGMA "+pragma).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("PRAGMA %s = %q on a new connection, want %q", pragma, got, want)
		}
	}
}

func TestFTS5CompiledIn(t *testing.T) {
	s := openTemp(t)
	if got := readInt(t, s, `SELECT sqlite_compileoption_used('ENABLE_FTS5')`); got != 1 {
		t.Fatalf("sqlite_compileoption_used('ENABLE_FTS5') = %d, want 1", got)
	}
	mustWrite(t, s, `INSERT INTO task_search(rowid, title, why, tags) VALUES(1, 'Fix flaky login test', '', 'ci auth')`)
	mustWrite(t, s, `INSERT INTO task_search(rowid, title, why, tags) VALUES(2, 'Document the export flag', '', '')`)
	// The porter stemmer of the schema's tokenizer is at work: "tests" finds "test".
	if got := readInt(t, s, `SELECT rowid FROM task_search WHERE task_search MATCH 'tests OR logins'`); got != 1 {
		t.Errorf("full-text match returned row %d, want 1", got)
	}
}

// A write transaction takes the write lock when it begins, before it has read or
// written anything: that is what makes check-then-write atomic across processes.
func TestWriteBeginsImmediate(t *testing.T) {
	path := Path(t.TempDir(), "p")
	ctx := context.Background()
	a, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()

	inside := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- a.Write(ctx, func(tx Tx) error {
			close(inside) // nothing read, nothing written yet
			<-release
			return nil
		})
	}()
	<-inside

	short, cancel := context.WithTimeout(ctx, 150*time.Millisecond)
	defer cancel()
	err = b.Write(short, func(tx Tx) error { return nil })
	var ae *api.Error
	if !errors.As(err, &ae) || ae.Code != api.CodeUnavailable || !ae.Retryable || len(ae.Hints) == 0 {
		t.Errorf("second writer got %#v, want a retryable unavailable error with a hint", err)
	}

	// A reader is not held up by the open write transaction (WAL).
	if got := readInt(t, b, `SELECT count(*) FROM task`); got != 0 {
		t.Errorf("reader saw %d tasks", got)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	// And the second writer gets through once the first is done.
	mustWrite(t, b, insertTask, "after")
}

// SQLITE_BUSY reaches the caller as an unavailable error whatever its extended code
// and message; the class comes from the low byte of the driver's code.
func TestBusyIsClassifiedByCode(t *testing.T) {
	path := Path(t.TempDir(), "p")
	ctx := context.Background()
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	// A second connection with no busy timeout fails at once while the store's
	// connection holds the write lock.
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()

	var busy error
	if err := s.Write(ctx, func(tx Tx) error {
		_, busy = raw.ExecContext(ctx, "BEGIN IMMEDIATE")
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if busy == nil {
		t.Fatal("BEGIN IMMEDIATE succeeded while another connection held the write lock")
	}
	if !IsBusy(busy) {
		t.Fatalf("IsBusy(%v) = false", busy)
	}
	var ae *api.Error
	if got := Classify(ctx, fmt.Errorf("claim: %w", busy)); !errors.As(got, &ae) || ae.Code != api.CodeUnavailable {
		t.Errorf("Classify(busy) = %#v, want unavailable", got)
	}
	if IsBusy(errors.New("database is locked (5) (SQLITE_BUSY)")) {
		t.Error("IsBusy matched on message text")
	}
	if IsBusy(nil) {
		t.Error("IsBusy(nil) = true")
	}
}

// All statements of one Read see one snapshot, also when another connection commits in
// between.
func TestReadSeesOneSnapshot(t *testing.T) {
	path := Path(t.TempDir(), "p")
	ctx := context.Background()
	a, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	mustWrite(t, a, insertTask, "one")

	var before, after int
	err = a.Read(ctx, func(q Queryer) error {
		if err := q.QueryRowContext(ctx, `SELECT count(*) FROM task`).Scan(&before); err != nil {
			return err
		}
		mustWrite(t, b, insertTask, "two") // commits while the read transaction is open
		return q.QueryRowContext(ctx, `SELECT count(*) FROM task`).Scan(&after)
	})
	if err != nil {
		t.Fatal(err)
	}
	if before != 1 || after != 1 {
		t.Errorf("read transaction saw %d then %d tasks, want 1 and 1", before, after)
	}
	if got := readInt(t, a, `SELECT count(*) FROM task`); got != 2 {
		t.Errorf("a new read sees %d tasks, want 2", got)
	}
}

func TestWriteChangesNothingOnFailure(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	boom := errors.New("boom")
	err := s.Write(ctx, func(tx Tx) error {
		if _, err := tx.ExecContext(ctx, insertTask, "lost"); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("Write returned %v, want the callback's error", err)
	}
	func() {
		defer func() { recover() }()
		s.Write(ctx, func(tx Tx) error {
			tx.ExecContext(ctx, insertTask, "lost too")
			panic("mid-transaction")
		})
	}()
	if got := readInt(t, s, `SELECT count(*) FROM task`); got != 0 {
		t.Errorf("%d tasks survived failed transactions", got)
	}
	// The failed inserts left no gap either: ids are handed out by committed rows only.
	mustWrite(t, s, insertTask, "kept")
	if got := readInt(t, s, `SELECT id FROM task`); got != 1 {
		t.Errorf("first committed task has id %d, want 1", got)
	}
}

// Twenty-four handles open a file that does not exist yet, at the same moment, several
// times over. Every one must succeed, and the schema must exist exactly once.
func TestFirstOpenConverges(t *testing.T) {
	const handles = 24
	rounds := 6
	if testing.Short() {
		rounds = 2
	}
	ctx := context.Background()
	for round := 0; round < rounds; round++ {
		path := Path(t.TempDir(), "fresh")
		start := make(chan struct{})
		stores := make([]*Store, handles)
		errs := make([]error, handles)
		var wg sync.WaitGroup
		for i := range handles {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				s, err := Open(ctx, path)
				if err != nil {
					errs[i] = err
					return
				}
				stores[i] = s
				errs[i] = s.Write(ctx, func(tx Tx) error {
					_, err := tx.ExecContext(ctx, insertTask, fmt.Sprintf("handle %d", i))
					return err
				})
			}()
		}
		close(start)
		wg.Wait()
		for i, err := range errs {
			if err != nil {
				t.Fatalf("round %d, handle %d: %v", round, i, err)
			}
		}
		s := stores[0]
		if got := readInt(t, s, `SELECT count(*) FROM task`); got != handles {
			t.Errorf("round %d: %d tasks, want one per handle (%d)", round, got, handles)
		}
		if got := readInt(t, s, `SELECT count(DISTINCT id) FROM task`); got != handles {
			t.Errorf("round %d: ids were reused", round)
		}
		if got := readInt(t, s, `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'task'`); got != 1 {
			t.Errorf("round %d: task table exists %d times", round, got)
		}
		var mode string
		if err := s.Peek(ctx, "PRAGMA journal_mode").Scan(&mode); err != nil || mode != "wal" {
			t.Errorf("round %d: journal mode %q (%v)", round, mode, err)
		}
		for _, s := range stores {
			if err := s.Close(); err != nil {
				t.Errorf("round %d: close: %v", round, err)
			}
		}
	}
}

// The same race with real processes, which is how the command line meets it: file locks
// between processes go through the operating system, not through SQLite's bookkeeping
// inside one process.
func TestFirstOpenAcrossProcesses(t *testing.T) {
	if testing.Short() {
		t.Skip("starts 20 processes per round")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Skip("cannot find the test binary:", err)
	}
	const procs = 20
	for round := 0; round < 3; round++ {
		path := Path(t.TempDir(), "fresh")
		var wg sync.WaitGroup
		out := make([]string, procs)
		errs := make([]error, procs)
		for i := range procs {
			wg.Add(1)
			go func() {
				defer wg.Done()
				cmd := exec.Command(exe, "-test.run=^$")
				cmd.Env = append(os.Environ(), helperEnv+"="+path)
				b, err := cmd.CombinedOutput()
				out[i], errs[i] = string(b), err
			}()
		}
		wg.Wait()
		for i, err := range errs {
			if err != nil {
				t.Fatalf("round %d, process %d: %v\n%s", round, i, err, out[i])
			}
		}
		s, err := Open(context.Background(), path)
		if err != nil {
			t.Fatal(err)
		}
		if got := readInt(t, s, `SELECT count(*) FROM task`); got != procs {
			t.Errorf("round %d: %d tasks, want one per process (%d)", round, got, procs)
		}
		s.Close()
	}
}

func TestOpenRefusesWhatItDidNotCreate(t *testing.T) {
	ctx := context.Background()
	t.Run("newer schema", func(t *testing.T) {
		path := Path(t.TempDir(), "p")
		s, err := Open(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		mustWrite(t, s, fmt.Sprintf("PRAGMA user_version = %d", SchemaVersion+1))
		s.Close()
		_, err = Open(ctx, path)
		wantInternalWithHint(t, err, "schema version")
	})
	t.Run("foreign database", func(t *testing.T) {
		path := Path(t.TempDir(), "p")
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		raw, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := raw.Exec(`CREATE TABLE notes(x)`); err != nil {
			t.Fatal(err)
		}
		raw.Close()
		_, err = Open(ctx, path)
		wantInternalWithHint(t, err, "did not create")
		// And it was left alone.
		raw, _ = sql.Open("sqlite", path)
		defer raw.Close()
		var n int
		if err := raw.QueryRow(`SELECT count(*) FROM sqlite_master`).Scan(&n); err != nil || n != 1 {
			t.Errorf("foreign database now has %d objects (%v), want 1", n, err)
		}
	})
	t.Run("directory in the way", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "file"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		// A file stands where the data directory should be.
		_, err := Open(ctx, Path(filepath.Join(dir, "file"), "p"))
		wantInternalWithHint(t, err, "cannot open the store")
	})
}

func wantInternalWithHint(t *testing.T, err error, substr string) {
	t.Helper()
	var ae *api.Error
	if !errors.As(err, &ae) {
		t.Fatalf("got %v, want an api error", err)
	}
	if ae.Code != api.CodeInternal || len(ae.Hints) == 0 || !strings.Contains(ae.Message, substr) {
		t.Errorf("got %s %q with %d hints, want internal, a message containing %q and a hint",
			ae.Code, ae.Message, len(ae.Hints), substr)
	}
}

// The data directory is created on first use, and a directory name may hold any
// character a person's home directory can.
func TestOpenCreatesDirectoryWithOddName(t *testing.T) {
	// Every character here means something in a URI. A question mark means something
	// in a Windows file name too, where no directory can carry one.
	odd := "a?b#c%20d&e=f Мария +x;y"
	if runtime.GOOS == "windows" {
		odd = strings.ReplaceAll(odd, "?", "")
	}
	dir := filepath.Join(t.TempDir(), "Application Support", odd)
	path := Path(dir, "my.project-1")
	ctx := context.Background()
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	mustWrite(t, s, insertTask, "x")
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("the store file is not where it was asked for: %v", err)
	}
	if s.Path() != path {
		t.Errorf("Path() = %q, want %q", s.Path(), path)
	}
	entries, err := os.ReadDir(filepath.Dir(dir))
	if err != nil || len(entries) != 1 {
		t.Errorf("unexpected entries beside the data directory: %v (%v)", entries, err)
	}
	q, err := OpenQuery(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	var n int
	if err := q.Do(ctx, func(c Queryer) error {
		return c.QueryRowContext(ctx, `SELECT count(*) FROM task`).Scan(&n)
	}); err != nil || n != 1 {
		t.Errorf("read-only connection saw %d tasks (%v), want 1", n, err)
	}
}

// The query connection cannot change the store or the disk, whatever SQL it is given:
// each attack below worked against a connection that was merely opened read-only.
func TestQueryConnectionCannotWrite(t *testing.T) {
	dir := t.TempDir()
	path := Path(dir, "p")
	ctx := context.Background()
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	mustWrite(t, s, insertTask, "original")

	q, err := OpenQuery(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()

	other := filepath.Join(dir, "other.db")
	copyTo := filepath.Join(dir, "copy.db")
	attacks := []struct{ name, sql string }{
		{"update", `UPDATE task SET title = 'changed' WHERE id = 1`},
		{"insert", `INSERT INTO task(title, origin_kind, origin_actor, created_at, updated_at) VALUES('x','agent','x',1,1)`},
		{"delete", `DELETE FROM task`},
		{"drop", `DROP TABLE suspect`},
		{"attach the store read-write", `ATTACH DATABASE 'file:` + path + `?mode=rw' AS w`},
		{"attach and write in one call", `ATTACH DATABASE 'file:` + path + `?mode=rw' AS w; UPDATE w.task SET title = 'changed' WHERE id = 1`},
		{"attach a new file", `ATTACH DATABASE 'file:` + other + `?mode=rwc' AS o`},
		{"vacuum into", `VACUUM INTO '` + copyTo + `'`},
		{"lift query_only, then write", `PRAGMA query_only = 0; UPDATE task SET title = 'changed' WHERE id = 1`},
		{"leave WAL", `PRAGMA journal_mode = DELETE; UPDATE task SET title = 'changed' WHERE id = 1`},
		{"writable schema", `PRAGMA writable_schema = ON; UPDATE sqlite_master SET sql = 'x' WHERE name = 'task'`},
	}
	for _, a := range attacks {
		t.Run(a.name, func(t *testing.T) {
			err := q.Do(ctx, func(c Queryer) error {
				rows, err := c.QueryContext(ctx, a.sql)
				if err != nil {
					return err
				}
				defer rows.Close()
				for rows.Next() {
				}
				return rows.Err()
			})
			if err == nil {
				t.Errorf("%s: accepted", a.sql)
			}
			// A plain write is refused by SQLite as read-only, which callers can tell
			// apart from a statement that is merely wrong.
			if a.name == "update" && !IsReadOnly(err) {
				t.Errorf("IsReadOnly(%v) = false", err)
			}
		})
	}

	var title, mode string
	if err := s.Peek(ctx, `SELECT title FROM task WHERE id = 1`).Scan(&title); err != nil || title != "original" {
		t.Errorf("task title is %q (%v) after the attacks, want it unchanged", title, err)
	}
	if got := readInt(t, s, `SELECT count(*) FROM task`); got != 1 {
		t.Errorf("%d tasks after the attacks, want 1", got)
	}
	if got := readInt(t, s, `SELECT count(*) FROM sqlite_master WHERE name = 'suspect'`); got != 1 {
		t.Error("a table was dropped through the query connection")
	}
	if err := s.Peek(ctx, "PRAGMA journal_mode").Scan(&mode); err != nil || mode != "wal" {
		t.Errorf("journal mode is %q (%v) after the attacks", mode, err)
	}
	// Neither beside the store nor in the data directory above it.
	var names []string
	for _, d := range []string{dir, filepath.Dir(path)} {
		entries, err := os.ReadDir(d)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	if got := strings.Join(names, " "); got != "bycatch.db bycatch.db-shm bycatch.db-wal p" {
		t.Errorf("the attacks left a file behind: the data directory and the store's directory hold %q", got)
	}

	// It still reads, and sees what the store commits afterwards.
	mustWrite(t, s, insertTask, "second")
	var n int
	if err := q.Do(ctx, func(c Queryer) error {
		return c.QueryRowContext(ctx, `SELECT count(*) FROM tasks`).Scan(&n)
	}); err != nil || n != 2 {
		t.Errorf("query connection reads %d tasks (%v), want 2", n, err)
	}
}

// The attach limit survives the pool replacing its connection, as it does after a query
// is interrupted by its timeout.
func TestQueryConnectionLimitOnAReplacedConnection(t *testing.T) {
	dir := t.TempDir()
	path := Path(dir, "p")
	ctx := context.Background()
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	q, err := OpenQuery(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	q.db.SetMaxIdleConns(0)
	for i := 0; i < 3; i++ {
		err := q.Do(ctx, func(c Queryer) error {
			rows, err := c.QueryContext(ctx, `ATTACH DATABASE ':memory:' AS m`)
			if err != nil {
				return err
			}
			return rows.Close()
		})
		if err == nil {
			t.Fatalf("use %d: ATTACH accepted on a new connection", i)
		}
	}
}

func TestOpenQueryNeedsAnExistingStore(t *testing.T) {
	path := Path(t.TempDir(), "missing")
	_, err := OpenQuery(context.Background(), path)
	if err == nil {
		t.Fatal("OpenQuery created or opened a missing file")
	}
	if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
		t.Errorf("OpenQuery left a file behind: %v", statErr)
	}
}

// Callers bind unix seconds. Should a time.Time be bound by mistake, the connection
// string turns it into the same unix seconds rather than text with a monotonic reading.
func TestBoundTimeBecomesUnixSeconds(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	var typ string
	var got int64
	if err := s.Write(ctx, func(tx Tx) error {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO task(title, origin_kind, origin_actor, created_at, updated_at) VALUES('t','agent','a',?,?)`,
			at, at.Unix()); err != nil {
			return err
		}
		return tx.QueryRowContext(ctx, `SELECT typeof(created_at), created_at FROM task`).Scan(&typ, &got)
	}); err != nil {
		t.Fatal(err)
	}
	if typ != "integer" || got != at.Unix() {
		t.Errorf("a bound time.Time was stored as %s %d, want integer %d", typ, got, at.Unix())
	}
}

// The store never gathers planner statistics (see Close): after a connection wrote
// enough for PRAGMA optimize to have wanted them and closed, the file holds none.
func TestCloseGathersNoStatistics(t *testing.T) {
	ctx := context.Background()
	path := Path(t.TempDir(), "p")
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Write(ctx, func(tx Tx) error {
		for i := 0; i < 400; i++ {
			if _, err := tx.ExecContext(ctx, insertTask, fmt.Sprintf("task %d", i)); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// A query the planner would have wanted statistics for.
	if got := readInt(t, s, `SELECT count(*) FROM task WHERE status = 'open' AND priority = 2`); got != 400 {
		t.Fatalf("seeded %d tasks", got)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	r, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if got := readInt(t, r, `SELECT count(*) FROM sqlite_master WHERE name LIKE 'sqlite_stat%'`); got != 0 {
		t.Errorf("closing a connection that wrote left %d statistics tables in the file", got)
	}
}

// Statistics somebody else left in the file (an older build's PRAGMA optimize, an
// ANALYZE run by hand) are dropped when the store is opened, and the connection Open
// returns plans without them.
func TestOpenDiscardsStatistics(t *testing.T) {
	ctx := context.Background()
	path := Path(t.TempDir(), "p")
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Write(ctx, func(tx Tx) error {
		if _, err := tx.ExecContext(ctx, insertTask, "the only task"); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "ANALYZE")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if got := readInt(t, s, `SELECT count(*) FROM sqlite_stat1 WHERE tbl = 'task'`); got == 0 {
		t.Fatal("ANALYZE recorded nothing about the task table")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	r, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if got := readInt(t, r, `SELECT count(*) FROM sqlite_master WHERE name LIKE 'sqlite_stat%'`); got != 0 {
		t.Errorf("%d statistics tables are left after opening the store", got)
	}
	if got := readInt(t, r, `SELECT count(*) FROM task`); got != 1 {
		t.Errorf("the store holds %d tasks after its statistics were dropped, want 1", got)
	}
}

func TestSearchTags(t *testing.T) {
	got := SearchTags([]string{"flaky", " ci "}, nil, []string{"", "auth"}, []string{"internal/auth"})
	if want := "flaky ci auth internal/auth"; got != want {
		t.Errorf("SearchTags = %q, want %q", got, want)
	}
}
