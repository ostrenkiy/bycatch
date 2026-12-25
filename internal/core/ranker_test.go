package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/rank"
)

// What the core gives the ranker and what it does with the answer, beyond the cases of
// rule8_duplicates_test.go: the 30-day window as a real ranker applies it, and a ranker
// that fails.

// defaultRankerWorld is a world whose Hub has the ranker the binary uses.
func defaultRankerWorld(t *testing.T) *world {
	t.Helper()
	w := newWorld(t)
	w.hub.Close()
	w.hub = NewHub(Options{DataDir: w.dir, Clock: w.clock})
	return w
}

// Rule 8: candidates are live tasks and tasks closed in the last 30 days that were not
// merged away. The core hands the ranker the start of the window; with the ranker the
// binary uses, a report in the very words of a closed task is stopped on day 30 and
// filed on day 31.
func TestRule8WindowWithTheDefaultRanker(t *testing.T) {
	const title = "Fix flaky login test"
	file := func(w *world, a *actor) (*api.AddResult, *api.Error) {
		res, e := call[api.AddResult](a, api.OpAdd, api.AddArgs{Title: title, DoneWhen: []string{"x"}})
		return &res, e
	}
	for _, c := range []struct {
		name    string
		close   func(a *actor, id string)
		after   time.Duration
		stopped bool
	}{
		{"a live task", func(*actor, string) {}, 400 * 24 * time.Hour, true},
		{"done a moment ago", func(a *actor, id string) { a.done(id) }, 0, true},
		{"done 29 days ago", func(a *actor, id string) { a.done(id) }, 29 * 24 * time.Hour, true},
		{"done exactly 30 days ago", func(a *actor, id string) { a.done(id) }, 30 * 24 * time.Hour, true},
		{"done 30 days and a second ago", func(a *actor, id string) { a.done(id) }, 30*24*time.Hour + time.Second, false},
		{"done 31 days ago", func(a *actor, id string) { a.done(id) }, 31 * 24 * time.Hour, false},
		{"canceled 29 days ago", func(a *actor, id string) { a.cancel(id, "not needed") }, 29 * 24 * time.Hour, true},
		{"canceled 31 days ago", func(a *actor, id string) { a.cancel(id, "not needed") }, 31 * 24 * time.Hour, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := defaultRankerWorld(t)
			a := w.agent("s1")
			first, e := file(w, a)
			if e != nil {
				t.Fatalf("the first report: %s", e.Message)
			}
			id := first.Created.ID
			c.close(a, id)
			w.advance(c.after)
			again, e := file(w, w.agent("s2"))
			switch {
			case c.stopped && (e == nil || e.Code != api.CodeCandidates || len(e.Candidates) != 1 || e.Candidates[0].ID != id):
				t.Errorf("the same report again: %+v, %v; want it stopped with %s as the candidate", again.Created, e, id)
			case !c.stopped && (e != nil || again.Created == nil):
				t.Errorf("the same report again: %v; want it filed, the first being closed for more than 30 days", e)
			}
		})
	}

	t.Run("a task merged away is no candidate", func(t *testing.T) {
		w := defaultRankerWorld(t)
		a := w.agent("s1")
		survivor := a.file("Stabilise the authentication suite")
		first, _ := file(w, a)
		merged := first.Created.ID
		a.merge(merged, survivor)
		// The task merged away has the very title and would match; the core drops it.
		// Whether the survivor, which carries the title as an alias, is a strong match
		// is the ranker's business: if the report is stopped, it is stopped by the
		// survivor alone.
		again, e := file(w, w.agent("s2"))
		switch {
		case e == nil:
			if again.Created == nil {
				t.Errorf("the same report again: %+v", again)
			}
		case e.Code != api.CodeCandidates || len(e.Candidates) != 1 || e.Candidates[0].ID != survivor:
			t.Errorf("the same report again: %v with candidates %+v; the task merged away (%s) is none", e, e.Candidates, merged)
		}
	})

	t.Run("the tasks a report names are no candidates", func(t *testing.T) {
		w := defaultRankerWorld(t)
		a := w.agent("s1")
		goal := a.file(title)
		parent := a.file(title, asNew(), withParent(goal))
		blocker := a.file(title, asNew())
		blocked := a.file(title, asNew())
		// Under the parent, with all four named: none of them stops it.
		res := a.add(api.AddArgs{Title: title, DoneWhen: []string{"x"}, Parent: parent, BlockedBy: []string{blocker}, Blocks: []string{blocked}})
		if res.Created == nil {
			t.Fatalf("a report that names every task it resembles: %+v", res)
		}
		// Without naming them, each one does.
		e := fails(a, api.OpAdd, api.AddArgs{Title: title}, api.CodeCandidates)
		if len(e.Candidates) != 3 {
			t.Errorf("%d candidates listed, want the most there can be", len(e.Candidates))
		}
	})
}

// A ranker that fails does not turn into an error nobody can act on, and does not take
// more down than the check it was asked for.
func TestRule8WhenTheRankerFails(t *testing.T) {
	w := newWorld(t)
	a := w.agent("s1")
	existing := a.file("Fix flaky login test")
	broken := errors.New(`fts5: syntax error near "\x1b["`)
	w.ranker.dupErr = broken
	before := w.snapshot()

	// Without --new nothing is created, and the error says what failed and what to do,
	// the step that keeps the guard first.
	raw, _ := json.Marshal(api.AddArgs{Title: "Login test fails randomly", Why: "1 run in 10", DoneWhen: []string{"x"}})
	_, err := w.hub.Dispatch(context.Background(), testProject, api.OpAdd, a.meta, raw)
	var e *api.Error
	if !errors.As(err, &e) {
		t.Fatalf("add with a failing ranker: %v", err)
	}
	if e.Code != api.CodeInternal || e.Retryable || !contains(e.Message, "nothing was created") || !contains(e.Message, "duplicate check failed") ||
		!contains(e.Message, "fts5: syntax error") || !isOneLine(e.Message) {
		t.Errorf("error %s %q", e.Code, e.Message)
	}
	if len(e.Hints) != 3 || !contains(e.Hints[0], "bycatch query") || !contains(e.Hints[1], "--new") || !contains(e.Hints[2], "report this message") {
		t.Errorf("hints %q", e.Hints)
	}
	if after := w.snapshot(); after != before {
		t.Errorf("the add that failed changed the store:\n%s", diffLines(before, after))
	}

	// With --new the report is filed, unchecked, and the result says so.
	res := a.add(api.AddArgs{Title: "Login test fails randomly", DoneWhen: []string{"x"}, New: true})
	if res.Created == nil || len(res.Similar) != 0 || len(res.Hints) != 1 || !contains(res.Hints[0], "without a duplicate check") ||
		!contains(res.Hints[0], "fts5: syntax error") || !isOneLine(res.Hints[0]) {
		t.Errorf("add --new with a failing ranker: %+v", res)
	}
	if n := w.count(`SELECT count(*) FROM suspect`); n != 0 {
		t.Errorf("%d suspect rows without a check", n)
	}
	// --dup-of asks the ranker nothing.
	if res := a.add(api.AddArgs{Title: "Login is flaky", DupOf: existing}); res.Noted == nil {
		t.Errorf("add --dup-of with a failing ranker: %+v", res)
	}

	// A ranker that was cut short by the caller's deadline, or by a busy store, is that
	// and nothing else: safe to retry.
	for name, cause := range map[string]error{
		"a deadline":             fmt.Errorf("rank: %w", context.DeadlineExceeded),
		"a caller that has gone": fmt.Errorf("rank: %w", context.Canceled),
	} {
		w.ranker.dupErr = cause
		_, err := w.hub.Dispatch(context.Background(), testProject, api.OpAdd, a.meta, raw)
		if !errors.As(err, &e) || e.Code != api.CodeUnavailable || !e.Retryable || len(e.Hints) == 0 {
			t.Errorf("a ranker stopped by %s: %v, want an unavailable error", name, err)
		}
	}
	w.ranker.dupErr = nil
	if res := a.add(api.AddArgs{Title: "Something else entirely", DoneWhen: []string{"x"}}); res.Created == nil || len(res.Hints) != 0 {
		t.Errorf("add once the ranker works again: %+v", res)
	}
}

// Lessons are an aid: a ranker that cannot name any costs a brief its lessons, and no
// operation its result.
func TestBriefsWhenTheLessonRankerFails(t *testing.T) {
	w := newWorld(t)
	a := w.agent("s1")
	task := a.file("Fix flaky login test")
	other := a.file("Another task")
	lesson := ok[api.NoteResult](a, api.OpNote, api.NoteArgs{Kind: api.NoteLesson, LessonKind: api.LessonGotcha, Body: "Pin the clock."})
	w.ranker.lessons = map[string][]int64{"*": {lesson.NoteID}}
	if got := a.show(task).Lessons; len(got) != 1 {
		t.Fatalf("lessons with a working ranker: %+v", got)
	}

	w.ranker.lessonErr = errors.New("lesson_search: malformed MATCH expression")
	if b := a.show(task); len(b.Lessons) != 0 || b.Task.ID != task {
		t.Errorf("show with a failing ranker: lessons %+v", b.Lessons)
	}
	if res := a.claim(task); !res.Claimed || len(res.Brief.Lessons) != 0 {
		t.Errorf("claim with a failing ranker: %+v", res)
	}
	if res := a.next(); !res.Claimed || res.Brief.Task.ID != other {
		t.Errorf("claim --next with a failing ranker: %+v", res)
	}
	if res := ok[api.PrimeResult](a, api.OpPrime, api.PrimeArgs{}); len(res.Claims) != 2 || len(res.Lessons) != 0 {
		t.Errorf("prime with a failing ranker: %d claims, lessons %+v", len(res.Claims), res.Lessons)
	}
	if res := ok[api.PrimeResult](a, api.OpSessionStart, api.SessionStartArgs{Source: "resume"}); len(res.Claims) != 2 {
		t.Errorf("session_start with a failing ranker: %d claims", len(res.Claims))
	}

	// The store being busy, or the caller's time running out, is passed on as it is
	// from any other statement.
	w.ranker.lessonErr = fmt.Errorf("rank: %w", context.DeadlineExceeded)
	fails(a, api.OpShow, api.ShowArgs{ID: task}, api.CodeUnavailable)

	w.ranker.lessonErr = nil
	if got := a.show(task).Lessons; len(got) != 1 {
		t.Errorf("lessons once the ranker works again: %+v", got)
	}
}

// The ranker reads through the transaction of the operation that asks: it sees the
// store as the operation sees it, the full-text rows and the tag table alike, and what
// it is given cannot write.
func TestRankerReadsTheOperationsOwnSnapshot(t *testing.T) {
	w := newWorld(t)
	w.hub.Close()
	probe := &probeRanker{}
	w.hub = NewHub(Options{DataDir: w.dir, Clock: w.clock, Ranker: probe})
	a := w.agent("s1")
	survivor := a.file("Fix flaky login test", withKeywords("auth"))
	dup := a.file("Login test fails randomly")
	a.merge(dup, survivor)
	a.add(api.AddArgs{Title: "Login is flaky again", DupOf: survivor, Keywords: []string{"again"}})

	a.file("A third report")
	if probe.err != nil {
		t.Fatal(probe.err)
	}
	// Aliases are tag rows of kind alias, and the full-text row of the survivor has them.
	if want := []string{"Login is flaky again", "Login test fails randomly"}; !equal(probe.aliases, want) {
		t.Errorf("aliases the ranker read from the tag table: %q, want %q", probe.aliases, want)
	}
	if want := "again auth Login is flaky again Login test fails randomly"; probe.tags != want {
		t.Errorf("the tags the ranker read from task_search: %q, want %q", probe.tags, want)
	}
	// The phrase is the title of the task merged away and, since the merge, an alias of
	// the survivor: a full-text query finds both rows, and the core drops the first.
	if probe.matched != 2 {
		t.Errorf("a full-text query for the alias matched %d rows, want the survivor and the task merged away", probe.matched)
	}
}

// probeRanker is a ranker that looks at what the core hands it.
type probeRanker struct {
	aliases []string
	tags    string
	matched int
	err     error
}

func (p *probeRanker) Duplicates(ctx context.Context, q rank.Queryer, d rank.Draft, _ time.Time) ([]rank.Match, error) {
	if d.Title != "A third report" {
		return nil, nil
	}
	rows, err := q.QueryContext(ctx, `SELECT value FROM tag WHERE task_id = 1 AND kind = 'alias' ORDER BY value`)
	if err != nil {
		p.err = err
		return nil, nil
	}
	defer rows.Close()
	for rows.Next() {
		var v string
		if p.err = rows.Scan(&v); p.err != nil {
			return nil, nil
		}
		p.aliases = append(p.aliases, v)
	}
	if p.err = q.QueryRowContext(ctx, `SELECT tags FROM task_search WHERE rowid = 1`).Scan(&p.tags); p.err != nil {
		return nil, nil
	}
	p.err = q.QueryRowContext(ctx, `SELECT count(*) FROM task_search WHERE task_search MATCH '"fails randomly"'`).Scan(&p.matched)
	return nil, nil
}

func (p *probeRanker) Lessons(context.Context, rank.Queryer, rank.Draft, int) ([]int64, error) {
	return nil, nil
}
