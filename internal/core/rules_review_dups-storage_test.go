package core

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/store"
)

// Rule 8, questions, digest and prime, and storage, transactions, query and export:
// cases a review of the engine found worth pinning down beside the per-rule tests. Each
// quotes the sentence of SPEC or DESIGN it holds the engine to.

// claimExpiry reads a task's claim expiry straight from the store.
func (w *world) claimExpiry(id string) int {
	return w.count(`SELECT COALESCE(claim_expires, 0) FROM task WHERE id = ?`, num(id))
}

// dispatchRaw runs one operation on a Hub and returns the error as an *api.Error, or
// fails the test if the error is of another type.
func dispatchRaw(t *testing.T, h *Hub, op string, args any) *api.Error {
	t.Helper()
	var raw json.RawMessage
	if args != nil {
		raw, _ = json.Marshal(args)
	}
	_, err := h.Dispatch(context.Background(), testProject, op, api.Meta{Actor: "x", Kind: api.KindAgent, Session: "s"}, raw)
	if err == nil {
		return nil
	}
	var ae *api.Error
	if !errors.As(err, &ae) {
		t.Fatalf("%s returned %T (%v), want *api.Error", op, err, err)
	}
	return ae
}

// DESIGN section 4, rule 8: "A report is scored against a task's title and against each
// of its aliases separately and the best score counts, so folding a report into a task
// never makes the next match weaker."
//
// This runs with the ranker the Hub uses by default, whichever that is: a paraphrase
// that is stopped against a fresh task is still stopped once another report, in other
// words, has been folded into that task.
func TestRule8FoldingAReportKeepsTheNextMatch(t *testing.T) {
	for _, fold := range []bool{false, true} {
		w := newWorld(t)
		h := NewHub(Options{DataDir: w.dir, Clock: w.clock}) // the default ranker
		defer h.Close()
		a := w.agent("a1").on(h)
		task := a.file("Fix flaky login test")
		if fold {
			a.add(api.AddArgs{Title: "Login test fails randomly on CI under load", DupOf: task})
		}
		_, err := call[api.AddResult](w.agent("b2").on(h), api.OpAdd, api.AddArgs{Title: "Flaky login test"})
		if err == nil || err.Code != api.CodeCandidates {
			t.Errorf("report folded into %s first: %v; the paraphrase was not stopped (%v)", task, fold, err)
		}
	}
}

// DESIGN section 5, ask: "If the same text is already open on that task the existing
// question is returned (Already). The caller's claim on the task is parked." SPEC
// scenario 4: "A session parks a task on a question with `bycatch ask`".
//
// When the question was already raised by someone else (here a person), the session
// that holds the task and asks the same thing gets Already, and its claim is parked as
// a new question would park it: event park, which is not a bounce.
func TestAskOfAnOpenQuestionParksTheClaim(t *testing.T) {
	w := newWorld(t)
	a := w.agent("a1")
	task := a.file("Migrate the API")
	a.claim(task)
	ok[api.AskResult](w.person("ann"), api.OpAsk, api.AskArgs{Task: task, Text: "Keep v1 API?"})

	res := ok[api.AskResult](a, api.OpAsk, api.AskArgs{Text: "Keep v1 API?"})
	if !res.Already || res.Parked != task {
		t.Fatalf("ask: %+v", res)
	}
	if holder := w.one(`SELECT COALESCE(claim_session, '') FROM task WHERE id = ?`, num(task)); holder != "" || !res.Released {
		t.Errorf("ask answered Parked=%q Released=%v, and %s is held by %q", res.Parked, res.Released, task, holder)
	}
	if got := w.events(task); got[len(got)-1] != evPark || a.show(task).Task.Bounces != 0 {
		t.Errorf("events %v, bounces %d: want the claim parked, not bounced", got, a.show(task).Task.Bounces)
	}
	if n := w.count(`SELECT count(*) FROM question`); n != 1 {
		t.Errorf("%d questions, want the one that was already open", n)
	}
}

// DESIGN section 2, Transactions: "An operation that only reads ... opens a short write
// transaction only when there is something to sweep or renew." That transaction is
// committed ahead of the read, so a read operation is refused for its arguments before
// it: a show the core refuses as a usage error does not move the claim's expiry, and a
// digest refused the same way writes no expire event. An operation that fails writes
// nothing at all.
func TestARefusedReadWritesNothing(t *testing.T) {
	w := newWorld(t)
	a := w.agent("a1")
	task := a.file("Refactor the session code")
	a.claim(task)
	w.advance(7 * time.Hour)
	before := w.claimExpiry(task)
	fails(a, api.OpShow, api.ShowArgs{ID: task, Notes: -5}, api.CodeUsage)
	if got := w.claimExpiry(task); got != before {
		t.Errorf("a show refused as a usage error moved the claim's expiry from %d to %d", before, got)
	}

	other := w.agent("b2")
	second := other.file("Expires meanwhile")
	other.claim(second)
	w.advance(9 * time.Hour)
	events := w.count(`SELECT count(*) FROM event`)
	fails(a, api.OpDigest, api.DigestArgs{SinceSeconds: -1}, api.CodeUsage)
	if got := w.count(`SELECT count(*) FROM event`); got != events {
		t.Errorf("a digest refused as a usage error logged %d events: %q", got-events,
			w.rows(`SELECT op, summary FROM event WHERE id > ?`, events))
	}
}

// A file at the store's path that some other program created is refused with a clear
// error, and left as it was found: Open looks whose file it is before it switches the
// journal to WAL (DESIGN section 2, Store), a setting that is stored in the file and
// that the other program may not expect.
func TestAForeignDatabaseIsRefusedUntouched(t *testing.T) {
	dir := t.TempDir()
	path := store.Path(dir, testProject)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`PRAGMA journal_mode=DELETE; CREATE TABLE notes(x); INSERT INTO notes VALUES('mine')`); err != nil {
		t.Fatal(err)
	}
	db.Close()

	h := NewHub(Options{DataDir: dir, Clock: &testClock{now: testEpoch}, Ranker: &fakeRanker{}})
	ae := dispatchRaw(t, h, api.OpReady, nil)
	h.Close()
	if ae == nil || !strings.Contains(ae.Message, "did not create") {
		t.Fatalf("a foreign database was not refused: %v", ae)
	}
	db, _ = sql.Open("sqlite", path)
	defer db.Close()
	var mode string
	if err := db.QueryRow(`PRAGMA journal_mode`).Scan(&mode); err != nil {
		t.Fatal(err)
	}
	if mode != "delete" {
		t.Errorf("refused, but the foreign database's journal mode was changed from delete to %q", mode)
	}
}

// SPEC "Done when" 7: "Errors say what to do next." A store file that is not a database
// (truncated, overwritten, or some other file at the path) gets the hint to move it
// away or restore it, not the hint for a permission problem, which would change nothing.
func TestNotADatabaseHint(t *testing.T) {
	dir := t.TempDir()
	path := store.Path(dir, testProject)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, bytes.Repeat([]byte("not a database\n"), 400), 0o600); err != nil {
		t.Fatal(err)
	}
	h := NewHub(Options{DataDir: dir, Clock: &testClock{now: testEpoch}, Ranker: &fakeRanker{}})
	defer h.Close()
	ae := dispatchRaw(t, h, api.OpReady, nil)
	if ae == nil {
		t.Fatal("a file that is not a database was opened")
	}
	for _, hint := range ae.Hints {
		if strings.Contains(hint, "move") || strings.Contains(hint, "restore") {
			return
		}
	}
	t.Errorf("%s: %s\n  hints %q: none says to move the file away or restore it", ae.Code, ae.Message, ae.Hints)
}

// A stopped add writes nothing, not even the renewal of the claim it was filed from
// (DESIGN rule 2: "`add` renews the task it was filed from").
func TestRule8StoppedAddDoesNotRenew(t *testing.T) {
	w := newWorld(t)
	a := w.agent("a1")
	held := a.file("Refactor the session code")
	a.claim(held)
	other := a.file("Fix flaky login test")
	w.advance(7 * time.Hour)
	before := w.claimExpiry(held)
	w.ranker.strong(loginReport, other)
	fails(a, api.OpAdd, api.AddArgs{Title: loginReport}, api.CodeCandidates)
	if got := w.claimExpiry(held); got != before {
		t.Errorf("claim expiry moved from %d to %d after an add that created nothing", before, got)
	}
}

// DESIGN section 6: "Renewals are not logged"; repeats answered Already log nothing.
func TestRepeatsLogNothing(t *testing.T) {
	w := newWorld(t)
	a := w.agent("a1")
	p := w.person("ann")
	x := a.file("claimed twice", withLabels("x"))
	a.claim(x)
	y := a.file("canceled twice")
	a.cancel(y, "not needed")
	z := a.file("done twice")
	a.claim(z)
	a.done(z)
	q := ok[api.AskResult](a, api.OpAsk, api.AskArgs{Text: "general?", General: true}).Question.ID
	p.answer(q, "yes")
	q2 := ok[api.AskResult](a, api.OpAsk, api.AskArgs{Text: "other?", General: true}).Question.ID
	ok[api.AnswerResult](a, api.OpAnswer, api.AnswerArgs{Question: q2, Withdraw: true})
	ok[api.AskResult](a, api.OpAsk, api.AskArgs{Text: "third?", General: true})
	idle := w.agent("idle")
	title := "claimed twice"
	for _, step := range []struct {
		name string
		run  func()
	}{
		{"claim again", func() { a.claim(x) }},
		{"update to the same title", func() { a.update(api.UpdateArgs{Task: x, Title: &title}) }},
		{"add a label it has", func() { a.update(api.UpdateArgs{Task: x, AddLabels: []string{"x"}}) }},
		{"drop a label it lacks", func() { a.update(api.UpdateArgs{Task: x, DropLabels: []string{"nope"}}) }},
		{"cancel again", func() { a.cancel(y, "not needed") }},
		{"done again", func() { a.done(z) }},
		{"answer again", func() { p.answer(q, "yes") }},
		{"withdraw again", func() { ok[api.AnswerResult](a, api.OpAnswer, api.AnswerArgs{Question: q2, Withdraw: true}) }},
		{"ask again", func() { ok[api.AskResult](a, api.OpAsk, api.AskArgs{Text: "third?", General: true}) }},
		{"session end holding nothing", func() { idle.endSession() }},
		{"session start holding nothing", func() {
			ok[api.PrimeResult](idle, api.OpSessionStart, api.SessionStartArgs{Source: "resume"})
		}},
	} {
		n := w.count(`SELECT count(*) FROM event`)
		step.run()
		if got := w.count(`SELECT count(*) FROM event`); got != n {
			t.Errorf("%s logged %d events: %q", step.name, got-n, w.rows(`SELECT op, summary FROM event WHERE id > ?`, n))
		}
	}
}

// DESIGN rule 2: the expire event is "attributed to actor `bycatch` with the old holder's
// session, summary "claim by <session> expired after <ttl> without a write"".
func TestExpireEventFields(t *testing.T) {
	w := newWorld(t)
	a := w.agent("a3f2c0de")
	x := a.file("expires")
	a.claim(x)
	w.advance(8*time.Hour + time.Second)
	w.agent("b").ready()
	got := w.rows(`SELECT actor, session, summary FROM event WHERE op = 'expire'`)
	want := "bycatch|a3f2c0de|claim by a3f2c0de expired after 8h without a write"
	if len(got) != 1 || got[0] != want {
		t.Errorf("expire events %q, want [%q]", got, want)
	}
}

// A process killed (SIGKILL) while it holds the write lock does not stop the next caller.
func TestKilledWriterReleasesTheStore(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a process")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Skip(err)
	}
	w := newWorld(t)
	a := w.agent("a1")
	x := a.file("after the crash")
	cmd := exec.Command(exe, "-test.run=^$")
	cmd.Env = append(os.Environ(), helperLockEnv+"="+w.dir)
	stdin, _ := cmd.StdinPipe()
	defer stdin.Close()
	stdout, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if line, err := bufio.NewReader(stdout).ReadString('\n'); err != nil || strings.TrimSpace(line) != "locked" {
		t.Fatalf("the other process did not take the lock: %q (%v)", line, err)
	}
	cmd.Process.Kill()
	cmd.Wait()
	start := time.Now()
	a.claim(x)
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("the claim after the kill took %v", d)
	}
}

// A store that cannot be written is an error with a class and a hint, not a panic.
func TestReadOnlyStore(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root writes anywhere")
	}
	w := newWorld(t)
	w.agent("a1").file("one")
	w.hub.Close()
	dir := filepath.Dir(store.Path(w.dir, testProject))
	files, _ := filepath.Glob(filepath.Join(dir, "*"))
	for _, f := range files {
		os.Chmod(f, 0o400)
	}
	os.Chmod(dir, 0o500)
	t.Cleanup(func() { os.Chmod(dir, 0o700) })
	h := w.newHub()
	defer h.Close()
	for _, op := range []string{api.OpAdd, api.OpReady} {
		var args any
		if op == api.OpAdd {
			args = api.AddArgs{Title: "two", New: true}
		}
		ae := dispatchRaw(t, h, op, args)
		if ae == nil && op == api.OpReady && runtime.GOOS == "windows" {
			// Windows closes the files to writing and ignores the mode of the
			// directory, so a read still gets the files it needs beside the store.
			continue
		}
		if ae == nil || ae.Code == "" || len(ae.Hints) == 0 {
			t.Errorf("%s on a read-only store: %+v", op, ae)
		}
	}
}

// DESIGN section 5, query: "exactly one statement"; comments, quotes and a trailing
// semicolon do not make a second one.
func TestQueryShapes(t *testing.T) {
	w := newWorld(t)
	a := w.agent("a1")
	a.file("one")
	for _, sql := range []string{
		"SELECT 1;", "SELECT 1;  ", "/* c */ SELECT 1", "-- c\nSELECT 1", "SELECT ';' AS x", "SELECT 1 -- ; x",
		"  select 1", "VALUES (1)", `SELECT "id" FROM tasks`, "SELECT 1 /* ; */", "WITH x AS (SELECT 1) SELECT * FROM x",
	} {
		if _, err := call[api.QueryResult](a, api.OpQuery, api.QueryArgs{SQL: sql}); err != nil {
			t.Errorf("%q: %s %s", sql, err.Code, err.Message)
		}
	}
}

// Prime: identical state gives identical bytes.
func TestPrimeBytesAreStable(t *testing.T) {
	w := newWorld(t)
	a := w.agent("a1")
	for _, title := range []string{"one", "two", "three", "four", "five", "six"} {
		a.file(title)
	}
	x := a.file("held")
	a.claim(x)
	a.note(x, "progress")
	ok[api.AskResult](a, api.OpAsk, api.AskArgs{Text: "general?", General: true})
	var prev []byte
	for i := 0; i < 5; i++ {
		raw, err := a.hub.Dispatch(context.Background(), testProject, api.OpPrime, a.meta, nil)
		if err != nil {
			t.Fatal(err)
		}
		if prev != nil && !bytes.Equal(prev, raw) {
			t.Fatalf("prime differs on the same state:\n%s\n%s", prev, raw)
		}
		prev = raw
	}
}
