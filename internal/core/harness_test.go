package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/rank"
	"github.com/ostrenkiy/bycatch/internal/store"
)

// The tests in this package drive the operations through Hub.Dispatch, as the command
// line and the server do, against a store in a temporary directory and a clock that
// only moves when a test moves it.

const testProject = "proj"

// testClock stands still between commands, like the clock file of the acceptance tests.
// Anything the core ordered by time rather than by id would come out wrong under it.
type testClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *testClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

var testEpoch = time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)

// fakeRanker answers the duplicate check and the lesson match with what a test set up,
// so that tests decide what counts as Strong. It records every draft it was asked about.
type fakeRanker struct {
	mu      sync.Mutex
	dups    map[string][]rank.Match // by draft title
	lessons map[string][]int64      // by draft title; "*" matches any
	drafts  []rank.Draft
	since   []time.Time // the closedSince of each duplicate check
	// Set by a test of what the core does when the ranker fails.
	dupErr, lessonErr error
}

func (f *fakeRanker) Duplicates(_ context.Context, _ rank.Queryer, d rank.Draft, since time.Time) ([]rank.Match, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.drafts = append(f.drafts, d)
	f.since = append(f.since, since)
	if f.dupErr != nil {
		return nil, f.dupErr
	}
	return append([]rank.Match(nil), f.dups[d.Title]...), nil
}

func (f *fakeRanker) Lessons(_ context.Context, _ rank.Queryer, d rank.Draft, limit int) ([]int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.lessonErr != nil {
		return nil, f.lessonErr
	}
	ids := f.lessons[d.Title]
	if ids == nil {
		ids = f.lessons["*"]
	}
	if len(ids) > limit {
		ids = ids[:limit]
	}
	return append([]int64(nil), ids...), nil
}

// strong makes the fake ranker report the given tasks as strong matches for a title.
func (f *fakeRanker) strong(title string, tasks ...string) {
	f.match(title, true, tasks...)
}

func (f *fakeRanker) match(title string, strong bool, tasks ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.dups == nil {
		f.dups = map[string][]rank.Match{}
	}
	for i, id := range tasks {
		f.dups[title] = append(f.dups[title], rank.Match{
			TaskID: num(id), Score: 0.9 - 0.1*float64(i), Strong: strong, Reasons: []string{"shared words: test"},
		})
	}
}

type world struct {
	t      testing.TB
	dir    string
	hub    *Hub
	clock  *testClock
	ranker *fakeRanker
}

// newWorld starts a Hub on an empty data directory. Every operation run through it is
// held to DESIGN section 3's cost rules: at most one evaluation of task_urgency and at
// most one pass over the open tasks.
func newWorld(t testing.TB) *world {
	t.Helper()
	w := &world{t: t, dir: t.TempDir(), clock: &testClock{now: testEpoch}, ranker: &fakeRanker{}}
	w.hub = w.newHub()
	t.Cleanup(func() { w.hub.Close() })
	return w
}

// newHub opens another Hub on the same data directory: a second process, as far as the
// store can tell.
func (w *world) newHub() *Hub {
	h := NewHub(Options{DataDir: w.dir, Clock: w.clock, Ranker: w.ranker})
	h.observe = func(op string, cost opCost) {
		if cost.Urgency > 1 || cost.Scans > 1 {
			w.t.Errorf("%s evaluated task_urgency %d times and scanned the open tasks %d times; the limit is once each",
				op, cost.Urgency, cost.Scans)
		}
	}
	return h
}

func (w *world) advance(d time.Duration) { w.clock.advance(d) }

func (w *world) now() time.Time { return w.clock.Now() }

// actor is one caller: an identity as internal/project would resolve it.
type actor struct {
	w    *world
	hub  *Hub
	meta api.Meta
}

func (w *world) agent(session string) *actor {
	return &actor{w: w, hub: w.hub, meta: api.Meta{Actor: "claude-code", Kind: api.KindAgent, Session: session}}
}

func (w *world) codex(session string) *actor {
	return &actor{w: w, hub: w.hub, meta: api.Meta{Actor: "codex", Kind: api.KindAgent, Session: session}}
}

func (w *world) person(name string) *actor {
	return &actor{w: w, hub: w.hub, meta: api.Meta{Actor: name, Kind: api.KindPerson, Session: "wt-" + name}}
}

// on returns the same caller talking to another Hub.
func (a *actor) on(h *Hub) *actor {
	b := *a
	b.hub = h
	return &b
}

// call runs one operation and decodes its result. The error, if any, is the *api.Error
// Dispatch returned; anything else fails the test, because Dispatch promises that type.
func call[R any](a *actor, op string, args any) (R, *api.Error) {
	a.w.t.Helper()
	var out R
	raw, err := json.Marshal(args)
	if err != nil {
		a.w.t.Fatalf("marshal %s arguments: %v", op, err)
	}
	res, err := a.hub.Dispatch(context.Background(), testProject, op, a.meta, raw)
	if err != nil {
		var ae *api.Error
		if !errors.As(err, &ae) {
			a.w.t.Fatalf("%s returned %T (%v), want *api.Error", op, err, err)
		}
		checkError(a.w.t, op, ae)
		return out, ae
	}
	dec := json.NewDecoder(strings.NewReader(string(res)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&out); err != nil {
		a.w.t.Fatalf("%s result does not decode into %T: %v\n%s", op, out, err, res)
	}
	return out, nil
}

// checkError holds every error to what DESIGN section 7 promises: a class, a message, at
// least one hint, no hint that joins alternatives with "|", and Retryable only for
// unavailable.
func checkError(t testing.TB, op string, e *api.Error) {
	t.Helper()
	if e.Code == "" || e.Message == "" {
		t.Errorf("%s: error without class or message: %#v", op, e)
	}
	if len(e.Hints) == 0 {
		t.Errorf("%s: error %q (%s) has no hint", op, e.Message, e.Code)
	}
	for _, h := range e.Hints {
		if strings.TrimSpace(h) == "" || strings.Contains(h, " | ") {
			t.Errorf("%s: bad hint %q on %q", op, h, e.Message)
		}
	}
	if e.Retryable != (e.Code == api.CodeUnavailable) {
		t.Errorf("%s: Retryable = %v on a %s error", op, e.Retryable, e.Code)
	}
	if e.Code == api.CodeInternal {
		t.Errorf("%s: internal error: %s", op, e.Message)
	}
}

// ok runs an operation that must succeed.
func ok[R any](a *actor, op string, args any) R {
	a.w.t.Helper()
	out, err := call[R](a, op, args)
	if err != nil {
		a.w.t.Fatalf("%s %s failed: %s (%s)\n  hints: %s", a.meta.Session, op, err.Message, err.Code, strings.Join(err.Hints, "\n         "))
	}
	return out
}

// fails runs an operation that must fail with the given class and returns the error.
func fails(a *actor, op string, args any, want api.Code) *api.Error {
	a.w.t.Helper()
	_, err := call[json.RawMessage](a, op, args)
	if err == nil {
		a.w.t.Fatalf("%s %s succeeded, want a %s error", a.meta.Session, op, want)
	}
	if err.Code != want {
		a.w.t.Fatalf("%s %s failed with %s (%s), want %s", a.meta.Session, op, err.Code, err.Message, want)
	}
	return err
}

// Shorthands for the operations, so that test tables read like the command line.

func (a *actor) add(args api.AddArgs) api.AddResult {
	a.w.t.Helper()
	return ok[api.AddResult](a, api.OpAdd, args)
}

// file creates a ready task (one criterion) and returns its id.
func (a *actor) file(title string, more ...func(*api.AddArgs)) string {
	a.w.t.Helper()
	args := api.AddArgs{Title: title, DoneWhen: []string{title + " works"}}
	for _, f := range more {
		f(&args)
	}
	res := a.add(args)
	if res.Created == nil {
		a.w.t.Fatalf("add %q created nothing: %+v", title, res)
	}
	return res.Created.ID
}

func withParent(id string) func(*api.AddArgs)     { return func(a *api.AddArgs) { a.Parent = id } }
func withPriority(p int) func(*api.AddArgs)       { return func(a *api.AddArgs) { a.Priority = &p } }
func blocking(ids ...string) func(*api.AddArgs)   { return func(a *api.AddArgs) { a.Blocks = ids } }
func blockedBy(ids ...string) func(*api.AddArgs)  { return func(a *api.AddArgs) { a.BlockedBy = ids } }
func withLabels(l ...string) func(*api.AddArgs)   { return func(a *api.AddArgs) { a.Labels = l } }
func withoutCriteria() func(*api.AddArgs)         { return func(a *api.AddArgs) { a.DoneWhen = nil } }
func withWhy(why string) func(*api.AddArgs)       { return func(a *api.AddArgs) { a.Why = why } }
func filedFor(person string) func(*api.AddArgs)   { return func(a *api.AddArgs) { a.For = person } }
func withKeywords(k ...string) func(*api.AddArgs) { return func(a *api.AddArgs) { a.Keywords = k } }
func withPaths(p ...string) func(*api.AddArgs)    { return func(a *api.AddArgs) { a.Paths = p } }
func relatedTo(ids ...string) func(*api.AddArgs)  { return func(a *api.AddArgs) { a.Related = ids } }
func asNew() func(*api.AddArgs)                   { return func(a *api.AddArgs) { a.New = true } }
func whileOn(id string) func(*api.AddArgs)        { return func(a *api.AddArgs) { a.While = id } }
func withDoneWhen(c ...string) func(*api.AddArgs) { return func(a *api.AddArgs) { a.DoneWhen = c } }

func (a *actor) claim(task string) api.ClaimResult {
	a.w.t.Helper()
	return ok[api.ClaimResult](a, api.OpClaim, api.ClaimArgs{Task: task})
}

func (a *actor) next() api.ClaimResult {
	a.w.t.Helper()
	return ok[api.ClaimResult](a, api.OpClaim, api.ClaimArgs{Next: true})
}

// nextID claims the next task and returns its id, or "" when nothing was handed out.
func (a *actor) nextID() string {
	a.w.t.Helper()
	res := a.next()
	if !res.Claimed {
		return ""
	}
	return res.Brief.Task.ID
}

func (a *actor) show(id string) api.Brief {
	a.w.t.Helper()
	res := ok[api.ShowResult](a, api.OpShow, api.ShowArgs{ID: id})
	if res.Brief == nil {
		a.w.t.Fatalf("show %s returned no brief", id)
	}
	return *res.Brief
}

func (a *actor) note(task, body string) api.NoteResult {
	a.w.t.Helper()
	return ok[api.NoteResult](a, api.OpNote, api.NoteArgs{Task: task, Body: body})
}

func (a *actor) handoff(task, body string) api.NoteResult {
	a.w.t.Helper()
	return ok[api.NoteResult](a, api.OpNote, api.NoteArgs{Task: task, Kind: api.NoteHandoff, Body: body})
}

func (a *actor) release(task string) api.UpdateResult {
	a.w.t.Helper()
	return ok[api.UpdateResult](a, api.OpUpdate, api.UpdateArgs{Task: task, Release: true})
}

func (a *actor) update(args api.UpdateArgs) api.UpdateResult {
	a.w.t.Helper()
	return ok[api.UpdateResult](a, api.OpUpdate, args)
}

func (a *actor) done(task string) api.DoneResult {
	a.w.t.Helper()
	return ok[api.DoneResult](a, api.OpDone, api.DoneArgs{Task: task, Outcome: task + " works", Evidence: "ran it"})
}

func (a *actor) reopen(task, because string) api.ReopenResult {
	a.w.t.Helper()
	return ok[api.ReopenResult](a, api.OpReopen, api.ReopenArgs{Task: task, Because: because})
}

func (a *actor) cancel(task, reason string) api.CancelResult {
	a.w.t.Helper()
	return ok[api.CancelResult](a, api.OpCancel, api.CancelArgs{Task: task, Reason: reason})
}

func (a *actor) merge(task, into string) api.CancelResult {
	a.w.t.Helper()
	return ok[api.CancelResult](a, api.OpCancel, api.CancelArgs{Task: task, DupOf: into})
}

func (a *actor) ask(task, text string) api.AskResult {
	a.w.t.Helper()
	return ok[api.AskResult](a, api.OpAsk, api.AskArgs{Task: task, Text: text})
}

func (a *actor) answer(q, text string) api.AnswerResult {
	a.w.t.Helper()
	return ok[api.AnswerResult](a, api.OpAnswer, api.AnswerArgs{Question: q, Text: text})
}

func (a *actor) ready() api.ReadyResult {
	a.w.t.Helper()
	return ok[api.ReadyResult](a, api.OpReady, api.ReadyArgs{Limit: 1000})
}

func (a *actor) endSession() api.SessionEndResult {
	a.w.t.Helper()
	return ok[api.SessionEndResult](a, api.OpSessionEnd, api.SessionEndArgs{Reason: "other"})
}

// state returns the derived state of a task as show reports it.
func (a *actor) state(id string) string {
	a.w.t.Helper()
	return a.show(id).Task.State
}

// readyIDs returns the ids of the ready queue in hand-out order.
func (a *actor) readyIDs() []string {
	a.w.t.Helper()
	var ids []string
	for _, s := range a.ready().Tasks {
		ids = append(ids, s.ID)
	}
	return ids
}

// ---------------------------------------------------------------------------------------
// Looking at the store directly
// ---------------------------------------------------------------------------------------

func (w *world) store() *store.Store {
	w.t.Helper()
	p, err := w.hub.open(context.Background(), testProject)
	if err != nil {
		w.t.Fatal(err)
	}
	return p.st
}

// rows runs a query and returns each row as its columns joined with "|".
func (w *world) rows(query string, args ...any) []string {
	w.t.Helper()
	ctx := context.Background()
	var out []string
	err := w.store().Read(ctx, func(q store.Queryer) error {
		rows, err := q.QueryContext(ctx, query, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		cols, err := rows.Columns()
		if err != nil {
			return err
		}
		for rows.Next() {
			vals := make([]any, len(cols))
			ptrs := make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				return err
			}
			parts := make([]string, len(vals))
			for i, v := range vals {
				switch x := v.(type) {
				case nil:
					parts[i] = "NULL"
				case []byte:
					parts[i] = string(x)
				default:
					parts[i] = fmt.Sprint(x)
				}
			}
			out = append(out, strings.Join(parts, "|"))
		}
		return rows.Err()
	})
	if err != nil {
		w.t.Fatalf("%s: %v", query, err)
	}
	return out
}

// one returns the single value a query yields, as text.
func (w *world) one(query string, args ...any) string {
	w.t.Helper()
	rows := w.rows(query, args...)
	if len(rows) != 1 {
		w.t.Fatalf("%s returned %d rows, want 1: %v", query, len(rows), rows)
	}
	return rows[0]
}

// count returns the integer a query yields.
func (w *world) count(query string, args ...any) int {
	w.t.Helper()
	var n int
	if _, err := fmt.Sscan(w.one(query, args...), &n); err != nil {
		w.t.Fatalf("%s: %v", query, err)
	}
	return n
}

// exec changes the store behind the operations' back, for tests that need a state no
// operation produces.
func (w *world) exec(query string, args ...any) {
	w.t.Helper()
	ctx := context.Background()
	if err := w.store().Write(ctx, func(tx store.Tx) error {
		_, err := tx.ExecContext(ctx, query, args...)
		return err
	}); err != nil {
		w.t.Fatalf("%s: %v", query, err)
	}
}

// events returns the ops of a task's events, oldest first.
func (w *world) events(task string) []string {
	w.t.Helper()
	return w.rows(`SELECT op FROM event WHERE task_id = ? ORDER BY id`, num(task))
}

// eventCount counts a task's events of one op.
func (w *world) eventCount(task, op string) int {
	w.t.Helper()
	return w.count(`SELECT count(*) FROM event WHERE task_id = ? AND op = ?`, num(task), op)
}

// num turns "T-41", "Q-7" or "L-3" into its number.
func num(id string) int64 {
	_, n, err := api.ParseID(id, 0)
	if err != nil {
		panic(err)
	}
	return n
}

func ids(list []api.TaskSummary) []string {
	var out []string
	for _, s := range list {
		out = append(out, s.ID)
	}
	return out
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func hasHint(e *api.Error, substr string) bool {
	for _, h := range e.Hints {
		if strings.Contains(h, substr) {
			return true
		}
	}
	return false
}

// hintIndex returns the position of the first hint containing substr, or -1.
func hintIndex(e *api.Error, substr string) int {
	for i, h := range e.Hints {
		if strings.Contains(h, substr) {
			return i
		}
	}
	return -1
}

func contains(s, substr string) bool { return strings.Contains(s, substr) }

func jsonUnmarshal(data []byte, into any) error { return json.Unmarshal(data, into) }
