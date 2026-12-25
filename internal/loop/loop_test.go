package loop

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/buffer/buffertest"
	"github.com/ostrenkiy/bycatch/internal/home"
	"github.com/ostrenkiy/bycatch/internal/home/github"
	"github.com/ostrenkiy/bycatch/internal/home/hometest"
	"github.com/ostrenkiy/bycatch/internal/home/markdown"
	"github.com/ostrenkiy/bycatch/internal/rules"
	"github.com/ostrenkiy/bycatch/internal/rules/rulestest"
)

var testNow = time.Date(2026, 12, 22, 14, 10, 0, 0, time.UTC)

// world is a repository on the loop: the preset rules, a buffer in memory, and one home
// for each kind that has an adapter.
type world struct {
	t     *testing.T
	buf   *buffertest.Memory
	homes map[string]*hometest.Fake
	rules *rules.Rules
	now   time.Time
}

func newWorld(t *testing.T) *world {
	t.Helper()
	r, err := rules.Parse(rulestest.Chosen(), "the rules file")
	if err != nil {
		t.Fatal(err)
	}
	r.Root = t.TempDir()
	return &world{t: t, buf: buffertest.NewMemory(), homes: map[string]*hometest.Fake{}, rules: r, now: testNow}
}

// as returns the loop as one caller sees it.
func (w *world) as(actor, kind, session string) *Loop {
	return &Loop{
		Rules:  w.rules,
		Buffer: w.buf,
		Who:    api.Meta{Actor: actor, Kind: kind, Session: session},
		Now:    w.now,
		Homes: func(k rules.Kind) (home.Home, error) {
			if w.homes[k.Home] == nil {
				w.homes[k.Home] = &hometest.Fake{}
			}
			return w.homes[k.Home], nil
		},
	}
}

func (w *world) agent() *Loop  { return w.as("claude-code", api.KindAgent, "sess-a") }
func (w *world) person() *Loop { return w.as("ana", api.KindPerson, "ana-terminal") }

func (w *world) note(l *Loop, title string, kind ...string) Entry {
	w.t.Helper()
	a := NoteArgs{Title: title, Why: "it came up while fixing the login test"}
	if len(kind) > 0 {
		a.Kind = kind[0]
	}
	e, err := l.Note(context.Background(), a)
	if err != nil {
		w.t.Fatalf("note %q: %v", title, err)
	}
	return e.Entry
}

// fails checks that an error is of a class and says certain things.
func fails(t *testing.T, err error, code api.Code, says ...string) *api.Error {
	t.Helper()
	if err == nil {
		t.Fatalf("no error; want one of class %s that says %q", code, says)
	}
	e := api.AsError(err)
	if e.Code != code {
		t.Errorf("the error is of class %s, want %s: %s", e.Code, code, e.Message)
	}
	all := e.Message + "\n" + strings.Join(e.Hints, "\n")
	for _, s := range says {
		if !strings.Contains(all, s) {
			t.Errorf("the error does not say %q:\n%s", s, all)
		}
	}
	// A usage error without a hint of its own gets the command's help as its hint from
	// the command line; every other error says the next step itself.
	if len(e.Hints) == 0 && code != api.CodeUsage {
		t.Errorf("the error has no hint: %s", e.Message)
	}
	for _, h := range e.Hints {
		if strings.Contains(h, "\n") {
			t.Errorf("a hint runs over several lines: %q", h)
		}
	}
	return e
}

var ctx = context.Background()

func TestNote(t *testing.T) {
	w := newWorld(t)
	l := w.agent()
	e, err := l.Note(ctx, NoteArgs{Title: "  Tune the cache size ", Why: "p95 is over budget.\r\nSeen after the deploy.", DoneWhen: "p95 under 200 ms"})
	if err != nil {
		t.Fatal(err)
	}
	if e.Ref != "B-1" || e.Title != "Tune the cache size" || e.Why != "p95 is over budget.\nSeen after the deploy." || e.DoneWhen != "p95 under 200 ms" {
		t.Errorf("the item: %+v", e.Item)
	}
	if e.Actor != "claude-code" || e.Session != "sess-a" || !e.NotedAt.Equal(testNow) || e.Kind != "" || e.Waits || e.Stale || e.AgeSeconds != 0 {
		t.Errorf("who noted it, and when: %+v", e)
	}

	// A kind can be given when the item is noted. One that waits for a person is marked so.
	if e := w.note(l, "Fix the flaky login test", "Task"); e.Kind != "task" || e.Waits {
		t.Errorf("noted as a task: %+v", e.Item)
	}
	if e := w.note(l, "Keep the v1 API, or may it break?", "question"); e.Kind != "question" || !e.Waits {
		t.Errorf("noted as a question: %+v", e.Item)
	}

	// What is not a kind is refused, with what it becomes.
	_, err = l.Note(ctx, NoteArgs{Title: "The token is cached at start-up", Why: "found while debugging", Kind: "lesson"})
	fails(t, err, api.CodeUsage, "lesson is not a kind of item", "a rule, a fact, or a task to add a test", "the kinds are task, question")

	for what, a := range map[string]NoteArgs{
		"the title is empty":            {Title: "  ", Why: "x"},
		"runs over several lines":       {Title: "one\ntwo", Why: "x"},
		"the title is 201 characters":   {Title: strings.Repeat("a", 201), Why: "x"},
		"noted with its reason":         {Title: "Tune the cache size"},
		"the reason is 4001 characters": {Title: "t", Why: strings.Repeat("a", 4001)},
	} {
		if _, err := l.Note(ctx, a); err == nil || api.AsError(err).Code != api.CodeUsage || !strings.Contains(err.Error(), what) {
			t.Errorf("want a usage error that says %q, got %v", what, err)
		}
	}
	if s, _ := l.State(ctx); len(s.Unsorted) != 2 || len(s.Waiting) != 1 {
		t.Errorf("a refused note left something in the buffer: %+v", s)
	}
}

// Scenario 6 of the handoff: "An item left unsorted past the age limit is flagged at the
// top of the brief." And the plan's open point, settled: a question is not unsorted and
// is never flagged.
func TestStatePutsStaleFirstAndKeepsQuestionsApart(t *testing.T) {
	w := newWorld(t)
	w.note(w.agent(), "old one")
	w.note(w.agent(), "old question", "question")
	w.now = testNow.Add(2 * 24 * time.Hour)
	w.note(w.agent(), "newer")
	w.now = testNow.Add(3*24*time.Hour + time.Minute) // "old one" is just past three days
	w.note(w.agent(), "newest")

	s, err := w.agent().State(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range s.Unsorted {
		got = append(got, e.Title)
	}
	if strings.Join(got, ", ") != "old one, newer, newest" || !s.Unsorted[0].Stale || s.Unsorted[1].Stale || s.Stale != 1 {
		t.Errorf("unsorted: %v, stale %d", got, s.Stale)
	}
	if len(s.Waiting) != 1 || s.Waiting[0].Title != "old question" || s.Waiting[0].Stale {
		t.Errorf("waiting: %+v", s.Waiting)
	}
	if s.AgeLimit() != 3*24*time.Hour || s.Unsorted[0].Age() != 3*24*time.Hour+time.Minute {
		t.Errorf("age limit %v, age of the oldest %v", s.AgeLimit(), s.Unsorted[0].Age())
	}

	// A stale item that lies behind a fresh one still comes first.
	w2 := newWorld(t)
	w2.now = testNow
	w2.note(w2.agent(), "a")
	w2.now = testNow.Add(4 * 24 * time.Hour)
	if s, _ := w2.agent().State(ctx); len(s.Unsorted) != 1 || !s.Unsorted[0].Stale {
		t.Errorf("an item of four days: %+v", s.Unsorted)
	}
}

func TestDoneAndDrop(t *testing.T) {
	w := newWorld(t)
	l := w.agent()
	one, two := w.note(l, "one"), w.note(l, "two")

	r, err := l.Done(ctx, one.ID)
	if err != nil || r.Already || r.Item.Outcome != buffer.Done || !r.Item.SortedAt.Equal(testNow) || r.Item.Title != "" {
		t.Fatalf("done: %+v, %v", r, err)
	}
	// Safe to retry: the same again changes nothing and says so.
	if r, err := l.Done(ctx, one.ID); err != nil || !r.Already {
		t.Errorf("done twice: %+v, %v", r, err)
	}
	// Another outcome for an item that is gone is a contradiction.
	_, err = l.Drop(ctx, one.ID)
	fails(t, err, api.CodeConflict, "B-1 left the buffer before: it was done on 2026-12-22")

	if r, err := l.Drop(ctx, two.ID); err != nil || r.Item.Outcome != buffer.Dropped {
		t.Errorf("drop: %+v, %v", r, err)
	}
	if r, err := l.Drop(ctx, two.ID); err != nil || !r.Already {
		t.Errorf("drop twice: %+v, %v", r, err)
	}
	_, err = l.Done(ctx, 99)
	fails(t, err, api.CodeNotFound, "there is no leftover B-99")
	if s, _ := l.State(ctx); len(s.Unsorted) != 0 {
		t.Errorf("the buffer is not empty: %+v", s.Unsorted)
	}
}

// "Done when" 9 of the handoff: "Sending an item home without a kind, an owner, a reason
// and a date is refused with a message that says what is missing."
func TestSendSaysWhatIsMissing(t *testing.T) {
	w := newWorld(t)
	l := w.agent()
	it := w.note(l, "Fix the flaky login test")

	_, err := l.Send(ctx, it.ID, SendArgs{Owner: "ana"})
	fails(t, err, api.CodeUsage, "B-1 has no kind yet", "--kind", "task, question, idea, decision, rule, procedure, fact and plan")

	_, err = l.Send(ctx, it.ID, SendArgs{Kind: "problem", Owner: "ana"})
	fails(t, err, api.CodeUsage, "problem is not a kind of item", "a task, a question, or a decision to accept it")

	// A task has to say who owns it and when it is done; both are named at once.
	_, err = l.Send(ctx, it.ID, SendArgs{Kind: "task"})
	fails(t, err, api.CodeUsage, "B-1 has no owner and done-when", "--owner NAME", "--done-when TEXT")

	// What was said is kept: the kind need not be repeated.
	_, err = l.Send(ctx, it.ID, SendArgs{Owner: "ana"})
	fails(t, err, api.CodeUsage, "B-1 has no done-when")
	_, err = l.Send(ctx, it.ID, SendArgs{DoneWhen: "50 runs pass"})
	if err != nil {
		t.Fatalf("with everything said over three calls: %v", err)
	}
	if len(w.homes[github.Adapter.Key].Sent()) != 1 {
		t.Error("nothing was sent")
	}
	for _, name := range []string{markdown.Adapter.Key} {
		if w.homes[name] != nil {
			t.Errorf("a task went to the home %s", name)
		}
	}
}

// Scenario 1: an item is sent "with an owner and reason"; the buffer keeps the pointer.
func TestSendGoesToTheHomeOfTheKind(t *testing.T) {
	w := newWorld(t)
	l := w.agent()
	task := w.note(l, "Fix the flaky login test")
	decision := w.note(l, "Keep the v1 importer until March", "decision")

	r, err := l.Send(ctx, task.ID, SendArgs{Kind: "task", Owner: "ana", DoneWhen: "50 runs pass"})
	if err != nil {
		t.Fatal(err)
	}
	if r.Already || r.Item.Outcome != buffer.Sent || r.Item.Pointer != "fake://items/1" || r.Item.Kind != "task" || r.Item.Owner != "ana" || r.Item.Title != "" {
		t.Errorf("the sent item: %+v", r.Item)
	}
	sent := w.homes[github.Adapter.Key].Sent()
	want := home.Item{
		Kind: "task", Title: "Fix the flaky login test", Why: "it came up while fixing the login test", Owner: "ana",
		Noted: testNow, Date: testNow, DoneWhen: "50 runs pass", NeedsDoneWhen: true,
	}
	if len(sent) != 1 || sent[0] != want {
		t.Errorf("the tracker got %+v\nwant            %+v", sent, want)
	}

	// The date is the day of sorting unless one is given.
	day := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	if _, err := l.Send(ctx, decision.ID, SendArgs{Owner: "ana", Date: day}); err != nil {
		t.Fatal(err)
	}
	if got := w.homes[markdown.Adapter.Key].Sent(); len(got) != 1 || got[0].Kind != "decision" || !got[0].Date.Equal(day) || got[0].NeedsDoneWhen {
		t.Errorf("the decisions file got %+v", got)
	}

	// Sending again is safe, and says where the item went.
	if r, err := l.Send(ctx, task.ID, SendArgs{}); err != nil || !r.Already || r.Item.Pointer != "fake://items/1" {
		t.Errorf("a second send: %+v, %v", r, err)
	}
	if n := len(w.homes[github.Adapter.Key].Sent()); n != 1 {
		t.Errorf("a second send made %d entries", n)
	}
	_, err = l.Drop(ctx, task.ID)
	fails(t, err, api.CodeConflict, "it was sent to fake://items/1 on 2026-12-22")
	if s, _ := l.State(ctx); len(s.Unsorted) != 0 {
		t.Errorf("the buffer after both sends: %+v", s.Unsorted)
	}
}

// Scenario 4: "GitHub cannot be reached. The send fails with a clear message, the item
// stays in the buffer marked as failed to send, and nothing is lost."
func TestSendToAHomeThatCannotBeReached(t *testing.T) {
	w := newWorld(t)
	l := w.agent()
	it := w.note(l, "Fix the flaky login test")
	w.homes[github.Adapter.Key] = &hometest.Fake{Fail: home.Unreached("gh could not connect to api.github.com").Hint("check the network")}

	_, err := l.Send(ctx, it.ID, SendArgs{Kind: "task", Owner: "ana", DoneWhen: "50 runs pass"})
	e := fails(t, err, api.CodeUnavailable, "the home of a task could not be reached", "gh could not connect to api.github.com",
		"B-1 stays in the buffer, marked as failed to send", "check the network", "sort B-1 --send")
	if e.Code.ExitCode() != api.ExitFailure {
		t.Errorf("exit code %d", e.Code.ExitCode())
	}
	s, _ := l.State(ctx)
	if len(s.Unsorted) != 1 {
		t.Fatalf("the item is not in the buffer: %+v", s)
	}
	got := s.Unsorted[0]
	if got.Title != it.Title || got.Why != it.Why || got.Failure != "gh could not connect to api.github.com" || !got.FailedAt.Equal(testNow) {
		t.Errorf("the item after the failed send: %+v", got.Item)
	}
	if got.Kind != "task" || got.Owner != "ana" || got.DoneWhen != "50 runs pass" {
		t.Errorf("what the send said is not remembered: %+v", got.Item)
	}

	// The home is back: the send is repeated with nothing said again.
	w.homes[github.Adapter.Key] = &hometest.Fake{}
	if r, err := l.Send(ctx, it.ID, SendArgs{}); err != nil || r.Item.Outcome != buffer.Sent {
		t.Errorf("the repeated send: %+v, %v", r, err)
	}
	if sent := w.homes[github.Adapter.Key].Sent(); len(sent) != 1 || sent[0].Owner != "ana" || sent[0].DoneWhen != "50 runs pass" {
		t.Errorf("the tracker got %+v", sent)
	}
}

func TestSendThatTheHomeRefuses(t *testing.T) {
	w := newWorld(t)
	l := w.agent()
	fact := w.note(l, "The token is cached at start-up", "fact")
	w.homes[markdown.Adapter.Key] = &hometest.Fake{Fail: home.Refuse("a fact goes to a doc that is named when it is sorted, and none was named")}

	_, err := l.Send(ctx, fact.ID, SendArgs{Owner: "ana"})
	fails(t, err, api.CodeConflict, "the home of a fact did not take B-1", "none was named", "it stays in the buffer", "sort B-1 --send --to FILE")
	if s, _ := l.State(ctx); len(s.Unsorted) != 1 || s.Unsorted[0].Failure == "" {
		t.Errorf("the item after the refusal: %+v", s.Unsorted)
	}

	// A doc that is no path in the repository is refused before any home is asked.
	_, err = l.Send(ctx, fact.ID, SendArgs{Owner: "ana", To: "../outside.md"})
	fails(t, err, api.CodeUsage, "--to", "leaves the repository")

	// With a doc named, the item carries it to the home.
	w.homes[markdown.Adapter.Key] = &hometest.Fake{}
	if _, err := l.Send(ctx, fact.ID, SendArgs{To: "docs/auth.md#Tokens"}); err != nil {
		t.Fatal(err)
	}
	if sent := w.homes[markdown.Adapter.Key].Sent(); len(sent) != 1 || sent[0].To != "docs/auth.md#Tokens" {
		t.Errorf("the doc home got %+v", sent)
	}
}

// The handoff's table: a question "stays in the buffer until a person answers"; a rule,
// a procedure or a plan has "no adapter yet. The agent places the item itself and
// records where it went".
func TestSendOfAKindThatHasNoAdapter(t *testing.T) {
	w := newWorld(t)
	l := w.agent()
	q := w.note(l, "Keep the v1 API, or may it break?")
	rule := w.note(l, "Run the linter before every commit")

	r, err := l.Send(ctx, q.ID, SendArgs{Kind: "question"})
	if err != nil || !r.Waits || !r.Item.Open() || !r.Item.Waits || r.Item.Kind != "question" {
		t.Fatalf("a question, sent: %+v, %v", r, err)
	}
	if s, _ := l.State(ctx); len(s.Waiting) != 1 || len(s.Unsorted) != 1 {
		t.Errorf("after the question: %+v", s)
	}

	_, err = l.Send(ctx, rule.ID, SendArgs{Kind: "rule"})
	fails(t, err, api.CodeUsage, "B-2 has no owner")
	r, err = l.Send(ctx, rule.ID, SendArgs{Owner: "ana"})
	if err != nil || r.Handoff == nil || r.Handoff.Place != "the instruction file" || r.Handoff.Record != brand.Cmd("sort", "B-2", "--placed", "ADDRESS", "--owner", `"ana"`) || !r.Item.Open() || r.Item.Failure != "" {
		t.Errorf("a rule, sent: %+v, %v", r, err)
	}
	if len(w.homes) != 0 {
		t.Errorf("a home was asked: %v", w.homes)
	}
}

// Scenario 9: "The agent sorts a rule. Bycatch writes nothing itself. The agent adds the rule
// to the instruction file and records the path, and the item leaves the buffer with
// that pointer."
func TestPlaced(t *testing.T) {
	w := newWorld(t)
	l := w.agent()
	rule := w.note(l, "Run the linter before every commit")
	if err := os.WriteFile(filepath.Join(w.rules.Root, "AGENTS.md"), []byte("# Agents\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := l.Placed(ctx, rule.ID, "AGENTS.md", SendArgs{})
	fails(t, err, api.CodeUsage, "B-1 has no kind yet")
	_, err = l.Placed(ctx, rule.ID, "AGENTS.md", SendArgs{Kind: "rule"})
	fails(t, err, api.CodeUsage, "B-1 has no owner", "--owner NAME")
	_, err = l.Placed(ctx, rule.ID, "CLAUDE.md", SendArgs{Owner: "ana"})
	fails(t, err, api.CodeNotFound, "there is no file CLAUDE.md in the repository")
	_, err = l.Placed(ctx, rule.ID, " ", SendArgs{Owner: "ana"})
	fails(t, err, api.CodeUsage, "--placed is empty")

	r, err := l.Placed(ctx, rule.ID, "AGENTS.md", SendArgs{})
	if err != nil || r.Item.Outcome != buffer.Placed || r.Item.Pointer != "AGENTS.md" || r.Item.Kind != "rule" || r.Item.Owner != "ana" {
		t.Fatalf("placed: %+v, %v", r, err)
	}
	if len(w.homes) != 0 {
		t.Errorf("a home was asked: %v", w.homes)
	}
	if r, err := l.Placed(ctx, rule.ID, "AGENTS.md", SendArgs{}); err != nil || !r.Already {
		t.Errorf("placed twice: %+v, %v", r, err)
	}
	_, err = l.Placed(ctx, rule.ID, "docs/other.md", SendArgs{})
	fails(t, err, api.CodeConflict, "it was placed in AGENTS.md")

	// An address is taken at its word, a section of a file by its file, and a task that
	// was put somewhere by hand says when it is done, as every kept task does.
	for where, kind := range map[string]string{"https://wiki.example.test/howto": "procedure", "AGENTS.md#Rules": "rule", "AGENTS.md": "task"} {
		it := w.note(l, "one for "+where)
		if r, err := l.Placed(ctx, it.ID, where, SendArgs{Kind: kind, Owner: "ana", DoneWhen: "it is there"}); err != nil || r.Item.Pointer != where {
			t.Errorf("placed in %s: %+v, %v", where, r, err)
		}
	}
	q := w.note(l, "Keep v1?", "question")
	_, err = w.person().Placed(ctx, q.ID, "AGENTS.md", SendArgs{Owner: "ana"})
	fails(t, err, api.CodeUsage, "a question is placed nowhere", "--answer")
	// An agent is told whose word it takes, and how to pass it on (issue 15).
	_, err = l.Placed(ctx, q.ID, "AGENTS.md", SendArgs{Owner: "ana"})
	fails(t, err, api.CodeRefused, q.Ref+" waits for a person", "sort "+q.Ref+` --answer "..." --owner NAME`)
}

// The plan's open point, settled: a person answers a question with the same command,
// and the answer puts the item back among the leftovers, to be sorted as what it became.
func TestAnswer(t *testing.T) {
	w := newWorld(t)
	agent := w.agent()
	q := w.note(agent, "Keep the v1 API, or may it break?", "question")
	plain := w.note(agent, "Tune the cache size")

	_, err := agent.Answer(ctx, q.ID, "Keep v1 until March", "")
	fails(t, err, api.CodeRefused, "the answer has to be a person's", "--owner NAME")
	_, err = w.person().Answer(ctx, plain.ID, "yes", "")
	fails(t, err, api.CodeUsage, "B-2 does not wait for an answer")
	_, err = w.person().Answer(ctx, q.ID, "  ", "")
	fails(t, err, api.CodeUsage, "the answer is empty")

	r, err := w.person().Answer(ctx, q.ID, "Keep v1 until March", "")
	if err != nil {
		t.Fatal(err)
	}
	it := r.Item
	if !it.Open() || it.Waits || it.Kind != "" || it.Answer != "Keep v1 until March" || it.Owner != "ana" || it.Title != q.Title || !it.AskedAt.IsZero() {
		t.Errorf("the answered item: %+v", it)
	}
	s, _ := agent.State(ctx)
	if len(s.Waiting) != 0 || len(s.Unsorted) != 2 {
		t.Fatalf("after the answer: %+v", s)
	}
	_, err = w.person().Answer(ctx, q.ID, "again", "")
	fails(t, err, api.CodeUsage, "does not wait for an answer")

	// The next session sorts it as the decision it became; the answer goes home with it.
	if _, err := agent.Send(ctx, q.ID, SendArgs{Kind: "decision"}); err != nil {
		t.Fatal(err)
	}
	sent := w.homes[markdown.Adapter.Key].Sent()
	if len(sent) != 1 || sent[0].Owner != "ana" || !strings.Contains(sent[0].Why, "Answer: Keep v1 until March") || !strings.Contains(sent[0].Why, q.Why) {
		t.Errorf("the decisions file got %+v", sent)
	}

	// An agent passes a person's answer on by naming the person.
	q2 := w.note(agent, "Drop Go 1.26?", "question")
	if r, err := agent.Answer(ctx, q2.ID, "yes", "lin"); err != nil || r.Item.Owner != "lin" {
		t.Errorf("an answer passed on: %+v, %v", r, err)
	}
}

// listed notes a question as the agent's session and ends the turn: the session has been
// told to put it to the person.
func (w *world) listed(title string) Entry {
	w.t.Helper()
	q := w.note(w.agent(), title, "question")
	if ask, err := w.agent().Stop(ctx); err != nil || len(ask.Waiting) != 1 || ask.Waiting[0].ID != q.ID {
		w.t.Fatalf("the end of the turn does not list the question alone: %+v, %v", ask, err)
	}
	return q
}

// held reads an item as the buffer holds it.
func (w *world) held(id int64) buffer.Item {
	w.t.Helper()
	it, err := w.buf.Get(ctx, id)
	if err != nil {
		w.t.Fatal(err)
	}
	return it
}

// takeAway are the ways to take a question away from the person it waits for, by the
// command line of each. left is how the item has left the buffer where the way is open,
// and "" where it stays there as something else.
var takeAway = map[string]struct {
	do   func(l *Loop, id int64) (Result, error)
	left string
}{
	"--done": {func(l *Loop, id int64) (Result, error) { return l.Done(ctx, id) }, buffer.Done},
	"--drop": {func(l *Loop, id int64) (Result, error) { return l.Drop(ctx, id) }, buffer.Dropped},
	"--send --kind decision --owner ana": {func(l *Loop, id int64) (Result, error) {
		return l.Send(ctx, id, SendArgs{Kind: "decision", Owner: "ana"})
	}, buffer.Sent},
	"--placed URL --kind rule --owner ana": {func(l *Loop, id int64) (Result, error) {
		return l.Placed(ctx, id, "https://wiki.example.test/rules", SendArgs{Kind: "rule", Owner: "ana"})
	}, buffer.Placed},
	"--kind idea": {func(l *Loop, id int64) (Result, error) { return l.SetKind(ctx, id, "idea") }, ""},
}

// passOn is the hint that every refusal gives: how an agent passes a person's word on.
const passOn = `sort B-1 --answer "..." --owner NAME`

// Issue 15: a question is something only a person can settle, and a session could settle it
// alone. It closed it, filed it as a decision under the person's name, or called it an idea
// and dropped it. An agent has one way on now, to pass the person's word on.
func TestAnAgentCannotTakeAQuestionAway(t *testing.T) {
	for way, take := range takeAway {
		t.Run(way, func(t *testing.T) {
			w := newWorld(t)
			q := w.listed("May we drop Windows 10?")
			before := w.held(q.ID)

			_, err := take.do(w.agent(), q.ID)
			fails(t, err, api.CodeRefused, "B-1 waits for a person", "ask the person", passOn)
			// A refusal changes nothing: the text is there, and so is the waiting.
			if after := w.held(q.ID); after != before {
				t.Errorf("the refusal changed the question:\n%+v\nbefore:\n%+v", after, before)
			}
			if len(w.homes) != 0 {
				t.Errorf("a home was asked: %v", w.homes)
			}

			// With the person's word the item is a leftover, and the same call goes through.
			if _, err := w.agent().Answer(ctx, q.ID, "Yes, after March", "ana"); err != nil {
				t.Fatal(err)
			}
			if r, err := take.do(w.agent(), q.ID); err != nil || r.Waits || r.Item.Outcome != take.left {
				t.Errorf("after the answer was passed on: %+v, %v", r, err)
			}
		})
	}
}

// What a send was told is kept with the item even when the send fails, the kind included.
// So a send that lacks its owner ended the waiting on the way to its usage error, and a drop
// went through after it.
func TestAFailedSendDoesNotEndTheWaiting(t *testing.T) {
	w := newWorld(t)
	q := w.listed("May we drop Windows 10?")
	_, err := w.agent().Send(ctx, q.ID, SendArgs{Kind: "task"})
	fails(t, err, api.CodeRefused, "B-1 waits for a person", passOn)
	if it := w.held(q.ID); !it.Waits || it.Kind != "question" {
		t.Errorf("after the send the question is %+v", it)
	}
	_, err = w.agent().Drop(ctx, q.ID)
	fails(t, err, api.CodeRefused, passOn)
}

// A person is not refused: what they do with a question is their word on it.
func TestAPersonMaySettleAQuestionInAnyWay(t *testing.T) {
	for way, take := range takeAway {
		t.Run(way, func(t *testing.T) {
			w := newWorld(t)
			q := w.listed("May we drop Windows 10?")
			r, err := take.do(w.person(), q.ID)
			if err != nil || r.Waits || r.Item.Waits && take.left == "" || r.Item.Outcome != take.left {
				t.Fatalf("a person: %+v, %v", r, err)
			}
			if take.left == "" {
				// It waits for nobody any more, so an agent may drop it like any leftover.
				if r, err := w.agent().Drop(ctx, q.ID); err != nil || r.Item.Outcome != buffer.Dropped {
					t.Errorf("an agent drops what a person made an idea: %+v, %v", r, err)
				}
			}
		})
	}
}

// A kind given by mistake can be corrected, by the session that noted the item, until the end
// of a turn lists it and for ten minutes at most.
func TestASlipIsCorrectedUntilTheQuestionIsListed(t *testing.T) {
	w := newWorld(t)
	other := w.as("claude-code", api.KindAgent, "sess-b")
	slip := w.note(w.agent(), "Fix the flaky login test", "question")

	// Another session cannot do it. A session that was killed is never asked about what it
	// noted, so the list alone would leave its questions open to every later session.
	_, err := other.SetKind(ctx, slip.ID, "task")
	fails(t, err, api.CodeRefused, "B-1 waits for a person", "the session that noted it", passOn)
	// A correction is a step of its own: nothing leaves on the way.
	_, err = w.agent().Send(ctx, slip.ID, SendArgs{Kind: "task", Owner: "ana", DoneWhen: "50 runs pass"})
	fails(t, err, api.CodeRefused, passOn)
	_, err = w.agent().Drop(ctx, slip.ID)
	fails(t, err, api.CodeRefused, passOn)

	r, err := w.agent().SetKind(ctx, slip.ID, "task")
	if err != nil || r.Waits || r.Item.Waits || r.Item.Kind != "task" {
		t.Fatalf("the session corrects its slip: %+v, %v", r, err)
	}
	// The end of the turn then lists it as the leftover it is.
	if ask, err := w.agent().Stop(ctx); err != nil || len(ask.Sort) != 1 || len(ask.Waiting) != 0 {
		t.Errorf("after the correction the turn ends with %+v, %v", ask, err)
	}

	// Towards a person every session may correct a kind, at any time.
	r, err = other.SetKind(ctx, slip.ID, "question")
	if err != nil || !r.Waits || !r.Item.Waits {
		t.Fatalf("another session makes it a question: %+v, %v", r, err)
	}
	// And from there it is the person's: the list of the turn has come and gone.
	_, err = w.agent().SetKind(ctx, slip.ID, "task")
	fails(t, err, api.CodeRefused, "B-1 waits for a person", passOn)
}

// The list does not always come, or not soon: Codex has no hook that asks, and what a session
// notes while it goes on at the hook's word is listed a turn later. So the clock ends it too.
func TestASlipIsCorrectedWithinTenMinutes(t *testing.T) {
	w := newWorld(t)
	w.note(w.agent(), "Fix the flaky login test", "question")
	w.note(w.agent(), "Tune the cache size", "question")
	w.now = testNow.Add(10*time.Minute - time.Second)
	if r, err := w.agent().SetKind(ctx, 1, "task"); err != nil || r.Item.Waits {
		t.Errorf("a second before the ten minutes are over: %+v, %v", r, err)
	}
	w.now = testNow.Add(10 * time.Minute)
	_, err := w.agent().SetKind(ctx, 2, "task")
	fails(t, err, api.CodeRefused, "B-2 waits for a person", "for ten minutes at most", `sort B-2 --answer "..." --owner NAME`)
}

// Once a person has answered, the item is no slip of the session any more. An answer makes it
// news for its session again, and when the person then opens the question once more, that is
// their word too.
func TestAQuestionThatIsOpenedAgainIsNoSlip(t *testing.T) {
	w := newWorld(t)
	q := w.listed("May we drop Windows 10?")
	if _, err := w.agent().Answer(ctx, q.ID, "Yes, after March", "ana"); err != nil {
		t.Fatal(err)
	}
	if r, err := w.person().SetKind(ctx, q.ID, "question"); err != nil || !r.Item.Waits || !r.Item.AskedAt.IsZero() {
		t.Fatalf("the person opens it again: %+v, %v", r, err)
	}
	_, err := w.agent().SetKind(ctx, q.ID, "idea")
	fails(t, err, api.CodeRefused, "B-1 waits for a person", passOn)
}

// An item waits because it was noted so, whatever the rules file says by now: the file lies in
// the repository, where a session can edit it.
func TestAQuestionWaitsWhateverTheRulesSayNow(t *testing.T) {
	w := newWorld(t)
	q := w.listed("May we drop Windows 10?")
	r, err := rules.Parse("[kinds.question]\nhome = \"github-issues\"\n", "the rules file")
	if err != nil {
		t.Fatal(err)
	}
	w.rules = r
	_, err = w.agent().Send(ctx, q.ID, SendArgs{Owner: "ana"})
	fails(t, err, api.CodeRefused, "B-1 waits for a person", passOn)
	_, err = w.agent().Drop(ctx, q.ID)
	fails(t, err, api.CodeRefused, "B-1 waits for a person", passOn)
	if len(w.homes) != 0 {
		t.Errorf("a home was asked: %v", w.homes)
	}
}

// It is the waiting that is protected, not the word "question": the rules file names the
// kinds, and one that waits for a person may give way to another that does.
func TestAQuestionMayBecomeAnotherKindThatWaits(t *testing.T) {
	w := newWorld(t)
	r, err := rules.Parse("[kinds.ask]\nhome = \"buffer\"\n[kinds.approval]\nhome = \"buffer\"\n[kinds.task]\nhome = \"github-issues\"\n", "the rules file")
	if err != nil {
		t.Fatal(err)
	}
	w.rules = r
	q := w.note(w.agent(), "May we drop Windows 10?", "ask")
	w.agent().Stop(ctx)
	if r, err := w.agent().SetKind(ctx, q.ID, "approval"); err != nil || !r.Waits || r.Item.Kind != "approval" {
		t.Errorf("from one kind that waits to another: %+v, %v", r, err)
	}
	_, err = w.agent().SetKind(ctx, q.ID, "task")
	fails(t, err, api.CodeRefused, passOn)
	_, err = w.agent().Drop(ctx, q.ID)
	fails(t, err, api.CodeRefused, passOn)
}

func TestSetKind(t *testing.T) {
	w := newWorld(t)
	l := w.agent()
	it := w.note(l, "Keep the v1 API, or may it break?")
	r, err := l.SetKind(ctx, it.ID, "question")
	if err != nil || !r.Waits || !r.Item.Waits || r.Item.Kind != "question" {
		t.Fatalf("set to a question: %+v, %v", r, err)
	}
	// Within the turn that noted it the session can change its mind, and the waiting ends.
	r, err = l.SetKind(ctx, it.ID, "idea")
	if err != nil || r.Waits || r.Item.Waits || r.Item.Kind != "idea" {
		t.Errorf("set to an idea: %+v, %v", r, err)
	}
	_, err = l.SetKind(ctx, it.ID, "blocker")
	fails(t, err, api.CodeUsage, "blocker is not a kind of item")
	l.Drop(ctx, it.ID)
	_, err = l.SetKind(ctx, it.ID, "idea")
	fails(t, err, api.CodeConflict, "it was dropped")
}

// Scenario 8: "The Stop hook never asks twice in a row for the same items."
func TestStopAsksOnce(t *testing.T) {
	w := newWorld(t)
	a, b := w.agent(), w.as("codex", api.KindAgent, "sess-b")
	if ask, err := a.Stop(ctx); err != nil || !ask.Empty() {
		t.Fatalf("a session that noted nothing is asked: %+v, %v", ask, err)
	}
	w.note(a, "one")
	w.note(a, "a question", "question")
	w.note(b, "theirs")

	ask, err := a.Stop(ctx)
	if err != nil || len(ask.Sort) != 1 || ask.Sort[0].Title != "one" || len(ask.Waiting) != 1 || ask.Waiting[0].Title != "a question" {
		t.Fatalf("the first stop: %+v, %v", ask, err)
	}
	if again, _ := a.Stop(ctx); !again.Empty() {
		t.Errorf("the second stop asks again: %+v", again)
	}
	w.note(a, "two")
	if next, _ := a.Stop(ctx); len(next.Sort) != 1 || next.Sort[0].Title != "two" || len(next.Waiting) != 0 {
		t.Errorf("after one more item: %+v", next)
	}

	// The threshold of the rules file: asked only once that many are new.
	w.rules.AskAfter = 2
	w.note(a, "three")
	if ask, _ := a.Stop(ctx); !ask.Empty() {
		t.Errorf("one new item under a threshold of two: %+v", ask)
	}
	w.note(a, "four")
	if ask, _ := a.Stop(ctx); len(ask.Sort) != 2 {
		t.Errorf("two new items under a threshold of two: %+v", ask)
	}
}

func TestSessionEnd(t *testing.T) {
	w := newWorld(t)
	a := w.agent()
	w.note(a, "one")
	done := w.note(a, "two")
	a.Done(ctx, done.ID)
	e, err := a.SessionEnd(ctx, "prompt_input_exit\n")
	if err != nil || e.Left != 1 || e.Session != "sess-a" || e.Actor != "claude-code" || e.Reason != "prompt_input_exit" || !e.At.Equal(testNow) {
		t.Errorf("the record: %+v, %v", e, err)
	}
	if ends, _ := w.buf.Ends(ctx); len(ends) != 1 {
		t.Errorf("records: %+v", ends)
	}
}
