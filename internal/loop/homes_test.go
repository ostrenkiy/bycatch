package loop

import (
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/home"
	"github.com/ostrenkiy/bycatch/internal/home/github"
	"github.com/ostrenkiy/bycatch/internal/home/markdown"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

func (w *world) use(text string) {
	w.t.Helper()
	r, err := rules.Parse(text, "the rules file")
	if err != nil {
		w.t.Fatal(err)
	}
	r.Root = w.rules.Root
	w.rules = r
}

func (w *world) choose(choices ...rules.Choice) {
	w.t.Helper()
	got, err := rules.Fill(rules.Preset(), "the rules file", choices)
	if err != nil {
		w.t.Fatal(err)
	}
	w.use(got.Text)
}

// Until somebody picks a home, the item stays: no failed send, what to ask, and how to go on.
func TestSendWhereNoHomeIsChosen(t *testing.T) {
	w := newWorld(t)
	w.use(rules.Preset())
	it := w.note(w.agent(), "Fix the flaky login test", "task")

	r, err := w.agent().Send(ctx, it.ID, SendArgs{Owner: "ana"})
	if err != nil || r.Undecided == nil || !r.Item.Open() || r.Item.Failure != "" || !r.Item.FailedAt.IsZero() || r.Item.Waits {
		t.Fatalf("sent: %+v, %v", r, err)
	}
	u := *r.Undecided
	if u.Words != "tasks and ideas" || !strings.HasSuffix(u.Question, "?") || u.Record != brand.Cmd("init", "--tasks", "HOME") || u.Then != brand.Cmd("sort", "B-1", "--send", "--done-when", "TEXT") {
		t.Errorf("what is said: %+v", u)
	}
	s, _ := w.agent().State(ctx)
	if len(s.Unsorted) != 1 || len(s.Waiting) != 0 || len(s.Undecided) != 1 || s.Undecided[0].Words != "tasks and ideas" {
		t.Errorf("the buffer: %+v", s)
	}
	// It can still be done, dropped, or recorded where the person has put it.
	if r, err := w.agent().Placed(ctx, it.ID, "https://tracker.example.test/1", SendArgs{DoneWhen: "50 runs pass"}); err != nil || r.Item.Outcome != buffer.Placed {
		t.Errorf("placed: %+v, %v", r, err)
	}

	// Chosen, it goes; and what was said before is remembered.
	it = w.note(w.agent(), "Tune the cache", "task")
	w.agent().Send(ctx, it.ID, SendArgs{Owner: "ana", DoneWhen: "p95 under 200 ms"})
	w.choose(rules.Choice{Kind: "task", Home: github.Adapter.Key})
	if r, err := w.agent().Send(ctx, it.ID, SendArgs{}); err != nil || r.Item.Outcome != buffer.Sent {
		t.Errorf("sent after the choice: %+v, %v", r, err)
	}
}

// The agent's own connector: the send says what to put where, and the address ends it.
func TestSendThroughTheAgent(t *testing.T) {
	w := newWorld(t)
	w.choose(rules.Choice{Kind: "task", Home: rules.HomeAgent, Value: "Linear, team Web"})
	it := w.note(w.agent(), "Fix the flaky login test", "task")
	_, err := w.agent().Send(ctx, it.ID, SendArgs{Owner: "ana"})
	fails(t, err, api.CodeUsage, "B-1 has no done-when")
	_, err = w.agent().Placed(ctx, it.ID, "https://linear.example.test/1", SendArgs{})
	fails(t, err, api.CodeUsage, "B-1 has no done-when")

	r, err := w.agent().Send(ctx, it.ID, SendArgs{DoneWhen: "50 runs pass"})
	if err != nil || r.Handoff == nil || r.Handoff.Place != "Linear, team Web" || r.Item.Owner != "ana" || r.Item.DoneWhen != "50 runs pass" || !r.Item.Open() || len(w.homes) != 0 {
		t.Fatalf("sent: %+v, %v", r, err)
	}
	if r, err := w.agent().Placed(ctx, it.ID, "https://linear.example.test/1", SendArgs{}); err != nil || r.Item.Pointer != "https://linear.example.test/1" {
		t.Errorf("placed: %+v, %v", r, err)
	}

	// The words come from a file that can be a stranger's.
	w.use("[kinds.task]\nhome = \"agent\"\nplace = \"\"\"a\nb" + strings.Repeat("c", 900) + "\"\"\"\n")
	it = w.note(w.agent(), "Another", "task")
	if r, err := w.agent().Send(ctx, it.ID, SendArgs{Owner: "ana"}); err != nil || strings.Contains(r.Handoff.Place, "\n") || len([]rune(r.Handoff.Place)) > 200 {
		t.Errorf("a long place: %+v, %v", r.Handoff, err)
	}
}

// The end of a turn raises a kind without a home once in a session, and a new session or a
// new subject once more.
func TestStopRaisesAMissingHomeOnce(t *testing.T) {
	w := newWorld(t)
	w.use(rules.Preset())
	stop := func(l *Loop) (refs, words string) {
		t.Helper()
		w.now = w.now.Add(time.Minute)
		l.Now = w.now
		ask, err := l.Stop(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range ask.Sort {
			refs += e.Ref + " "
		}
		for _, u := range ask.Undecided {
			words += u.Words + "; "
		}
		return refs, words
	}
	check := func(l *Loop, refs, words string) {
		t.Helper()
		if r, u := stop(l); r != refs || u != words {
			t.Errorf("asked about %q and %q, want %q and %q", r, u, refs, words)
		}
	}
	a := w.agent()
	w.note(a, "one", "task")
	check(a, "B-1 ", "tasks and ideas; ")
	w.note(a, "two", "idea")
	check(a, "", "")
	w.note(a, "three", "task")
	w.note(a, "four", "decision")
	w.note(a, "five")
	check(a, "B-4 B-5 ", "decisions and facts; ")
	b := w.as("claude-code", api.KindAgent, "sess-b")
	w.note(b, "six", "task")
	check(b, "B-6 ", "tasks and ideas; ")
	// Once there is a home, a new item is asked about like any other.
	w.choose(rules.Choice{Kind: "task", Home: github.Adapter.Key})
	a = w.agent()
	w.note(a, "seven", "task")
	check(a, "B-7 ", "")
}

// Where the two ways of not losing an item meet (keep.go). What the agent puts into a home
// itself is kept for 14 days, since Bycatch knows only the address: it never comes back by itself,
// and a person or a session can take it back, whole.
func TestAnItemInAHomeOfTheAgentsKeepsItsCopy(t *testing.T) {
	n := newNet(t)
	w := &world{t: t, buf: n.buf, rules: n.rules, now: testNow}
	w.choose(rules.Choice{Kind: "task", Home: rules.HomeAgent, Value: "Linear, team Web"})
	n.rules = w.rules
	put := func() Result {
		t.Helper()
		l := n.loop()
		e, err := l.Note(ctx, NoteArgs{Title: "Fix the login", Why: "It fails.", Kind: "task"})
		if err != nil {
			t.Fatal(err)
		}
		if r, err := l.Send(ctx, e.ID, SendArgs{Owner: "ana", DoneWhen: "50 runs pass"}); err != nil || r.Handoff == nil || !r.Item.KeptUntil.IsZero() || len(n.copies()) != 0 {
			t.Fatalf("an item that is still in the buffer has no copy: %+v, %v", r, err)
		}
		r, err := l.Placed(ctx, e.ID, "https://linear.example.test/WEB-1", SendArgs{})
		if err != nil || !r.Item.KeptUntil.Equal(testNow.Add(14*day)) {
			t.Fatalf("placed: %+v, %v", r, err)
		}
		return r
	}
	first := put()
	for _, d := range []time.Duration{day, 13 * day} {
		if got := n.unsorted(n.after(d)); len(got) != 0 || len(n.copies()) != 1 {
			t.Errorf("after %v the brief lists %+v; %d copies", d, got, len(n.copies()))
		}
	}
	r, err := n.loop().Undo(ctx, first.Item.ID)
	if err != nil || !r.Item.Open() || r.Item.Title != "Fix the login" || r.Item.Why != "It fails." || r.Item.Owner != "ana" || r.Item.DoneWhen != "50 runs pass" {
		t.Errorf("taken back: %+v, %v", r, err)
	}
	// It can go the same way again with nothing said anew.
	if r, err := n.loop().Send(ctx, first.Item.ID, SendArgs{}); err != nil || r.Handoff == nil {
		t.Errorf("sent again: %+v, %v", r, err)
	}
	n.loop().Placed(ctx, first.Item.ID, "https://linear.example.test/WEB-2", SendArgs{})
	if got := n.unsorted(n.after(30 * day)); len(got) != 0 || len(n.copies()) != 0 {
		t.Errorf("after 30 days: %+v; %d copies", got, len(n.copies()))
	}
}

// An item whose kind has no home was not sent: there is no copy of it, no time runs out for it,
// and it is in the buffer for as long as it takes. A wrong drop of it is undone like any other.
func TestAnUndecidedItemIsNeitherSentNorLost(t *testing.T) {
	n := newNet(t)
	w := &world{t: t, buf: n.buf, rules: n.rules, now: testNow}
	w.use(rules.Preset())
	n.rules = w.rules
	l := n.loop()
	e, err := l.Note(ctx, NoteArgs{Title: "Keep v1", Why: "Two customers.", Kind: "decision"})
	if err != nil {
		t.Fatal(err)
	}
	if r, err := l.Send(ctx, e.ID, SendArgs{Owner: "ana"}); err != nil || r.Undecided == nil || r.Next != "" || r.Item.Outcome != "" || !r.Item.KeptUntil.IsZero() {
		t.Fatalf("sent: %+v, %v", r, err)
	}
	for _, d := range []time.Duration{0, 10 * day, 60 * day} {
		got := n.unsorted(n.after(d))
		if len(got) != 1 || got[0].Title != "Keep v1" || got[0].Back != "" || got[0].Failure != "" || len(n.copies()) != 0 {
			t.Errorf("after %v: %+v; %d copies", d, got, len(n.copies()))
		}
	}
	n.now = testNow
	if _, err := n.loop().Drop(ctx, e.ID); err != nil {
		t.Fatal(err)
	}
	r, err := n.after(day).Undo(ctx, e.ID)
	if err != nil || !r.Item.Open() || r.Item.Title != "Keep v1" || r.Item.Kind != "decision" {
		t.Fatalf("a drop, undone: %+v, %v", r, err)
	}

	// Once a home is chosen the item is kept, or not, as that home says; what was sent there is
	// not taken back, and what got lost there returns. Should its kind have no home by then,
	// it waits for one again.
	w.choose(rules.Choice{Kind: "decision", Home: markdown.Adapter.Key, Value: "docs/decisions.md"})
	n.rules = w.rules
	r, err = n.loop().Send(ctx, e.ID, SendArgs{})
	if err != nil || r.Item.Outcome != buffer.Sent || r.Next == "" || r.Item.KeptUntil.IsZero() || len(n.copies()) != 1 {
		t.Fatalf("sent after the choice: %+v, %v", r, err)
	}
	_, err = n.loop().Undo(ctx, e.ID)
	fails(t, err, api.CodeConflict, "cannot be taken back")
	w.use(rules.Preset())
	undecided := w.rules
	n.later.Now[home.Pointer(r.Item.Pointer)] = home.Lost
	if got := n.unsorted(n.loop()); len(got) != 1 || got[0].Back == "" || got[0].Title != "Keep v1" {
		t.Fatalf("the lost entry: %+v", got)
	}
	n.rules = undecided
	if r, err := n.loop().Send(ctx, e.ID, SendArgs{}); err != nil || r.Undecided == nil || !r.Item.Open() {
		t.Errorf("sent where there is no home any more: %+v, %v", r, err)
	}
}
