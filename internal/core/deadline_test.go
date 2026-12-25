package core

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/store"
)

// Callers pass a context with a deadline: the session hooks give themselves 2.5 to 8
// seconds, and SQLite's busy timeout is 10. Dispatch comes back within about the
// deadline with an unavailable error, which is safe to retry, and nothing written,
// whether it was waiting for the store or running statements.

const (
	shortDeadline = 300 * time.Millisecond
	// "Within about a second", with room for the race detector.
	deadlineSlack = 700 * time.Millisecond
)

// underDeadline runs one operation with a deadline and holds the answer to the rule: an
// unavailable error that is safe to retry and says what to do, no later than a moment
// after the deadline. It returns how long the call took.
func underDeadline(t *testing.T, h *Hub, deadline time.Duration, op string, meta api.Meta, args any) time.Duration {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), deadline)
	defer cancel()
	start := time.Now()
	res, err := h.Dispatch(ctx, testProject, op, meta, raw)
	took := time.Since(start)
	var e *api.Error
	switch {
	case err == nil:
		t.Errorf("%s with a deadline of %v succeeded after %v: %s", op, deadline, took, cut(string(res), 100))
	case !errors.As(err, &e):
		t.Errorf("%s with a deadline of %v: %T %v, want an *api.Error", op, deadline, err, err)
	case e.Code != api.CodeUnavailable || !e.Retryable || len(e.Hints) == 0:
		t.Errorf("%s with a deadline of %v: %s %q (retryable %v, hints %q), want unavailable, safe to retry, with a hint",
			op, deadline, e.Code, e.Message, e.Retryable, e.Hints)
	}
	if limit := deadline + deadlineSlack; took > limit {
		t.Errorf("%s with a deadline of %v came back after %v; within %v is the rule", op, deadline, took, limit)
	}
	return took
}

// holdWriteLock takes the write lock of the test project's store through a connection
// of its own, as another process does, and returns the function that gives it back.
func holdWriteLock(t *testing.T, w *world) (release func()) {
	t.Helper()
	other, err := store.Open(context.Background(), store.Path(w.dir, testProject))
	if err != nil {
		t.Fatal(err)
	}
	locked, done, finished := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		finished <- other.Write(context.Background(), func(store.Tx) error { close(locked); <-done; return nil })
	}()
	<-locked
	released := false
	release = func() {
		if released {
			return
		}
		released = true
		close(done)
		if err := <-finished; err != nil {
			t.Errorf("the lock holder: %v", err)
		}
		other.Close()
	}
	t.Cleanup(release)
	return release
}

// deadlineWorld is a store with something for every kind of operation to do: tasks, a
// claim of the caller's, and (when asked for) a claim that has run out, so that a read
// has a sweep to wait for.
func deadlineWorld(t *testing.T, expired bool) (*world, *actor, string) {
	t.Helper()
	w := newWorld(t)
	a := w.agent("s1")
	task := a.file("task")
	a.file("another")
	if expired {
		ok[api.ClaimResult](w.agent("gone"), api.OpClaim, api.ClaimArgs{Task: task, TTLSeconds: 60})
		w.advance(time.Hour)
	}
	return w, a, task
}

// Waiting for the write lock that another connection holds.
func TestDeadlineWhileTheWriteLockIsHeld(t *testing.T) {
	writes := []struct {
		op   string
		args func(task string) any
	}{
		{api.OpAdd, func(string) any { return api.AddArgs{Title: "while locked", DoneWhen: []string{"x"}} }},
		{api.OpClaim, func(string) any { return api.ClaimArgs{Next: true} }},
		{api.OpNote, func(task string) any { return api.NoteArgs{Task: task, Body: "while locked"} }},
		{api.OpDone, func(task string) any { return api.DoneArgs{Task: task, Outcome: "o", Evidence: "e"} }},
		{api.OpSessionStart, func(string) any { return api.SessionStartArgs{Source: "resume"} }},
		{api.OpSessionEnd, func(string) any { return api.SessionEndArgs{Reason: "other"} }},
	}
	reads := []struct {
		op   string
		args func(task string) any
	}{
		{api.OpReady, func(string) any { return api.ReadyArgs{} }},
		{api.OpShow, func(task string) any { return api.ShowArgs{ID: task} }},
		{api.OpPrime, func(string) any { return api.PrimeArgs{} }},
		{api.OpGroom, func(string) any { return api.GroomArgs{} }},
		{api.OpDigest, func(string) any { return api.DigestArgs{} }},
		{api.OpExport, func(string) any { return api.ExportArgs{} }},
		{api.OpQuery, func(string) any { return api.QueryArgs{SQL: "SELECT count(*) FROM tasks"} }},
	}

	if testing.Short() {
		// Every case waits out its deadline; two of each kind show the rule.
		writes, reads = writes[:2], reads[:2]
	}

	t.Run("an operation that writes waits no longer than its deadline", func(t *testing.T) {
		w, a, task := deadlineWorld(t, false)
		before := w.snapshot()
		release := holdWriteLock(t, w)
		for _, c := range writes {
			took := underDeadline(t, w.hub, shortDeadline, c.op, a.meta, c.args(task))
			// It did wait for the lock: the answer is not a refusal made at once.
			if took < shortDeadline-50*time.Millisecond {
				t.Errorf("%s came back after %v, before its deadline of %v", c.op, took, shortDeadline)
			}
		}
		release()
		if after := w.snapshot(); after != before {
			t.Errorf("the operations that ran out of time changed the store:\n%s", diffLines(before, after))
		}
		// Nothing is left half done: the same operations go through now.
		for _, c := range writes {
			raw, _ := json.Marshal(c.args(task))
			if _, err := w.hub.Dispatch(context.Background(), testProject, c.op, a.meta, raw); err != nil {
				t.Errorf("%s after the lock was released: %v", c.op, err)
			}
		}
		checkInvariants(t, w)
	})

	t.Run("an operation that only reads does not wait for the lock at all", func(t *testing.T) {
		w, a, task := deadlineWorld(t, false)
		a.claim(task)
		holdWriteLock(t, w)
		for _, c := range reads {
			raw, _ := json.Marshal(c.args(task))
			ctx, cancel := context.WithTimeout(context.Background(), shortDeadline)
			start := time.Now()
			_, err := w.hub.Dispatch(ctx, testProject, c.op, a.meta, raw)
			cancel()
			if err != nil || time.Since(start) > shortDeadline {
				t.Errorf("%s while another process writes: %v after %v", c.op, err, time.Since(start))
			}
		}
	})

	t.Run("a read that has a claim to sweep first waits no longer than its deadline", func(t *testing.T) {
		w, a, task := deadlineWorld(t, true)
		before := w.snapshot()
		release := holdWriteLock(t, w)
		for _, c := range reads {
			underDeadline(t, w.hub, shortDeadline, c.op, a.meta, c.args(task))
		}
		release()
		if after := w.snapshot(); after != before {
			t.Errorf("the reads that ran out of time changed the store:\n%s", diffLines(before, after))
		}
		// The sweep then happens once, with the first operation that gets through.
		a.ready()
		if n := w.eventCount(task, "expire"); n != 1 {
			t.Errorf("%d expire events", n)
		}
	})

	t.Run("a read by the holder renews its claim first, and waits no longer than its deadline", func(t *testing.T) {
		w, a, task := deadlineWorld(t, false)
		a.claim(task)
		w.advance(time.Hour)
		holdWriteLock(t, w)
		underDeadline(t, w.hub, shortDeadline, api.OpShow, a.meta, api.ShowArgs{ID: task})
	})

	t.Run("without a deadline the wait ends with the busy timeout", func(t *testing.T) {
		if testing.Short() || raceEnabled {
			t.Skip("waits for the busy timeout of ten seconds")
		}
		w, a, _ := deadlineWorld(t, false)
		holdWriteLock(t, w)
		start := time.Now()
		_, err := w.hub.Dispatch(context.Background(), testProject, api.OpAdd, a.meta, json.RawMessage(`{"title":"x"}`))
		took := time.Since(start)
		var e *api.Error
		if !errors.As(err, &e) || e.Code != api.CodeUnavailable || !e.Retryable || !contains(e.Message, "10s") {
			t.Errorf("after the busy timeout: %v", err)
		}
		if took < store.BusyTimeout-time.Second || took > store.BusyTimeout+3*time.Second {
			t.Errorf("gave up after %v; the busy timeout is %v", took, store.BusyTimeout)
		}
	})
}

// The same with the lock held by another process, which is how it happens.
func TestDeadlineWhileAnotherProcessHoldsTheWriteLock(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Skip("cannot find the test binary:", err)
	}
	w, a, task := deadlineWorld(t, false)
	before := w.snapshot()

	cmd := exec.Command(exe, "-test.run=^$")
	cmd.Env = append(os.Environ(), helperLockEnv+"="+w.dir)
	cmd.Stderr = os.Stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	released := false
	release := func() {
		if !released {
			released = true
			stdin.Close()
			if err := cmd.Wait(); err != nil {
				t.Errorf("the process that held the lock: %v", err)
			}
		}
	}
	defer release()
	if line, err := bufio.NewReader(stdout).ReadString('\n'); err != nil || strings.TrimSpace(line) != "locked" {
		t.Fatalf("the other process did not take the lock: %q (%v)", line, err)
	}

	underDeadline(t, w.hub, shortDeadline, api.OpAdd, a.meta, api.AddArgs{Title: "while locked"})
	underDeadline(t, w.hub, shortDeadline, api.OpClaim, a.meta, api.ClaimArgs{Task: task})
	underDeadline(t, w.hub, shortDeadline, api.OpSessionEnd, a.meta, api.SessionEndArgs{})
	// A second Hub, a command of its own, fares the same; so does one whose store is
	// not open yet.
	fresh := w.newHub()
	defer fresh.Close()
	underDeadline(t, fresh, shortDeadline, api.OpAdd, a.meta, api.AddArgs{Title: "while locked"})
	// Reading goes on meanwhile.
	if n := len(a.ready().Tasks); n != 2 {
		t.Errorf("%d ready tasks while the other process holds the lock", n)
	}

	release()
	if after := w.snapshot(); after != before {
		t.Errorf("the operations that ran out of time changed the store:\n%s", diffLines(before, after))
	}
	a.claim(task)
}

// Waiting for this process's one connection, which another command of the same process
// is using: the wait of a server's second request.
func TestDeadlineWhileThisProcessUsesTheStore(t *testing.T) {
	w, a, task := deadlineWorld(t, false)
	before := w.snapshot()
	release := holdWriteLock(t, w)
	// The first request waits for the lock, holding the connection, for as long as it
	// may.
	first := make(chan error, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	go func() {
		_, err := w.hub.Dispatch(ctx, testProject, api.OpAdd, a.meta, json.RawMessage(`{"title":"first in line"}`))
		first <- err
	}()
	time.Sleep(50 * time.Millisecond)
	// Those behind it wait no longer than their own deadlines, whatever they are.
	underDeadline(t, w.hub, shortDeadline, api.OpAdd, a.meta, api.AddArgs{Title: "second in line"})
	underDeadline(t, w.hub, shortDeadline, api.OpReady, a.meta, api.ReadyArgs{})
	underDeadline(t, w.hub, shortDeadline, api.OpShow, a.meta, api.ShowArgs{ID: task})
	select {
	case err := <-first:
		t.Fatalf("the first request came back while the lock was held: %v", err)
	default:
	}
	release()
	if err := <-first; err != nil {
		t.Errorf("the first request, once the lock was released: %v", err)
	}
	if got := w.count(`SELECT count(*) FROM task`); got != 3 {
		t.Errorf("%d tasks; want the two there were and the first request's", got)
	}
	_ = before
}

// Running statements: the deadline stops the statement, and what the operation had
// written by then is not kept.
func TestDeadlineWhileStatementsRun(t *testing.T) {
	type none struct{}
	const forever = `WITH RECURSIVE n(x) AS (SELECT 1 UNION ALL SELECT x + 1 FROM n) SELECT count(*) FROM n`
	const write = `INSERT INTO task(title, origin_kind, origin_actor, created_at, updated_at) VALUES('half done', 'agent', 'x', 1, 1)`
	ops["test_slow_write"] = writeOp(func(c *opCtx, _ *none) (*none, error) {
		if err := c.exec(write); err != nil {
			return nil, err
		}
		_, err := c.ints(forever)
		return &none{}, err
	})
	ops["test_slow_read"] = readOp(func(c *opCtx, _ *none) (*none, error) {
		_, err := c.ints(forever)
		return &none{}, err
	}, nil, nil)
	// One that swallows the error of the statement that was stopped, as a careless
	// operation might, and goes on to commit.
	ops["test_late_commit"] = writeOp(func(c *opCtx, _ *none) (*none, error) {
		if err := c.exec(write); err != nil {
			return nil, err
		}
		<-c.ctx.Done()
		time.Sleep(50 * time.Millisecond)
		return &none{}, nil
	})
	// One that has done all its work when the time runs out, and only then returns.
	ops["test_many_writes"] = writeOp(func(c *opCtx, _ *none) (*none, error) {
		for c.ctx.Err() == nil {
			if err := c.exec(write); err != nil {
				return nil, err
			}
		}
		return &none{}, nil
	})
	defer func() {
		for _, op := range []string{"test_slow_write", "test_slow_read", "test_late_commit", "test_many_writes"} {
			delete(ops, op)
		}
	}()

	w, a, _ := deadlineWorld(t, false)
	before := w.snapshot()
	for _, op := range []string{"test_slow_write", "test_slow_read", "test_late_commit", "test_many_writes"} {
		underDeadline(t, w.hub, shortDeadline, op, a.meta, none{})
		if after := w.snapshot(); after != before {
			t.Fatalf("%s ran out of time and changed the store:\n%s", op, diffLines(before, after))
		}
	}
	// The connection that was interrupted is in order, and takes the next write.
	a.file("after the deadlines")
	if got := w.count(`SELECT count(*) FROM task WHERE title = 'half done'`); got != 0 {
		t.Errorf("%d rows of operations that ran out of time were kept", got)
	}

	// query: the caller's deadline is not the statement's fault, so it is unavailable
	// and safe to retry, where the statement's own time limit is a usage error.
	underDeadline(t, w.hub, shortDeadline, api.OpQuery, a.meta, api.QueryArgs{SQL: forever})
	// A second query behind one that is still running waits no longer than its deadline.
	running := make(chan error, 1)
	old := queryTimeout
	queryTimeout = time.Second
	defer func() { queryTimeout = old }()
	go func() {
		_, err := w.hub.Dispatch(context.Background(), testProject, api.OpQuery, a.meta, json.RawMessage(`{"sql":"`+forever+`"}`))
		running <- err
	}()
	time.Sleep(100 * time.Millisecond)
	underDeadline(t, w.hub, shortDeadline, api.OpQuery, a.meta, api.QueryArgs{SQL: "SELECT 1"})
	var e *api.Error
	if err := <-running; !errors.As(err, &e) || e.Code != api.CodeUsage {
		t.Errorf("the statement that ran into the time limit: %v, want a usage error", err)
	}
	if got := cells(a.query(`SELECT count(*) FROM tasks`)); !equal(got, []string{"3"}) {
		t.Errorf("after the deadlines: %v", got)
	}
}

// A deadline that has passed, or a caller that has gone, before the operation began.
func TestDeadlineAlreadyPassed(t *testing.T) {
	w, a, task := deadlineWorld(t, true)
	before := w.snapshot()
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	late, cancel2 := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel2()
	for name, ctx := range map[string]context.Context{"a caller that has gone": gone, "a deadline that has passed": late} {
		for op, args := range map[string]any{
			api.OpAdd:        api.AddArgs{Title: "never"},
			api.OpClaim:      api.ClaimArgs{Next: true},
			api.OpReady:      api.ReadyArgs{},
			api.OpShow:       api.ShowArgs{ID: task},
			api.OpPrime:      api.PrimeArgs{},
			api.OpExport:     api.ExportArgs{},
			api.OpQuery:      api.QueryArgs{SQL: "SELECT 1"},
			api.OpSessionEnd: api.SessionEndArgs{},
		} {
			raw, _ := json.Marshal(args)
			start := time.Now()
			_, err := w.hub.Dispatch(ctx, testProject, op, a.meta, raw)
			var e *api.Error
			if !errors.As(err, &e) || e.Code != api.CodeUnavailable || !e.Retryable || len(e.Hints) == 0 {
				t.Errorf("%s for %s: %v, want an unavailable error that is safe to retry", op, name, err)
			}
			if took := time.Since(start); took > 200*time.Millisecond {
				t.Errorf("%s for %s took %v", op, name, took)
			}
		}
		// A project whose store is not open yet: nothing is created for it.
		_, err := w.hub.Dispatch(ctx, "another", api.OpReady, a.meta, nil)
		var e *api.Error
		if !errors.As(err, &e) || e.Code != api.CodeUnavailable {
			t.Errorf("a store that is not open yet, for %s: %v", name, err)
		}
	}
	if after := w.snapshot(); after != before {
		t.Errorf("the operations changed the store:\n%s", diffLines(before, after))
	}
	// The wording tells the two apart.
	_, err := w.hub.Dispatch(late, testProject, api.OpAdd, a.meta, json.RawMessage(`{"title":"x"}`))
	if !contains(err.Error(), "ran out of time") {
		t.Errorf("for a deadline that has passed: %v", err)
	}
	_, err = w.hub.Dispatch(gone, testProject, api.OpAdd, a.meta, json.RawMessage(`{"title":"x"}`))
	if !contains(err.Error(), "interrupted") {
		t.Errorf("for a caller that has gone: %v", err)
	}
}

// A store that is being opened for the first time can wait on another process for as
// long as the busy timeout. Commands of this process that come meanwhile wait no longer
// than their own deadlines.
func TestDeadlineWhileTheStoreIsBeingOpened(t *testing.T) {
	if testing.Short() {
		t.Skip("waits two seconds for a store that cannot be opened")
	}
	w := newWorld(t)
	a := w.agent("s1")
	path := store.Path(w.dir, testProject)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	// Another process is in the middle of creating the store: it holds the new file
	// exclusively, as the one that creates the schema does.
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	conn, err := raw.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.ExecContext(context.Background(), `BEGIN EXCLUSIVE`); err != nil {
		t.Fatal(err)
	}

	first := make(chan time.Duration, 1)
	go func() {
		first <- underDeadline(t, w.hub, 2*time.Second, api.OpReady, a.meta, api.ReadyArgs{})
	}()
	time.Sleep(50 * time.Millisecond)
	underDeadline(t, w.hub, shortDeadline, api.OpReady, a.meta, api.ReadyArgs{})
	underDeadline(t, w.hub, shortDeadline, api.OpAdd, a.meta, api.AddArgs{Title: "x"})
	select {
	case took := <-first:
		t.Fatalf("the command that was opening the store came back after %v, before those behind it", took)
	default:
	}
	if took := <-first; took < time.Second {
		t.Errorf("the command that was opening the store gave up after %v, before its deadline", took)
	}

	// The other process finishes (here: gives up); the store opens and works.
	if _, err := conn.ExecContext(context.Background(), `ROLLBACK`); err != nil {
		t.Fatal(err)
	}
	conn.Close()
	a.file("after the other process finished")
	if got := len(a.ready().Tasks); got != 1 {
		t.Errorf("%d ready tasks", got)
	}
}
