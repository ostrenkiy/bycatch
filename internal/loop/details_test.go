package loop

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/home"
	"github.com/ostrenkiy/bycatch/internal/home/hometest"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

// quietHome is a home with a place for details, which holds whatever starts with "item".
type quietHome struct {
	hometest.Fake
	lines   []string
	fail    error
	entries []home.Entry
}

func (q *quietHome) Holds(under string) bool { return strings.HasPrefix(under, "item") }

func (q *quietHome) AddDetail(_ context.Context, under string, d home.Detail) (home.Added, error) {
	if q.fail != nil {
		return home.Added{}, q.fail
	}
	q.lines = append(q.lines, under+": "+d.Line())
	return home.Added{Pointer: home.Pointer("fake://" + under + "#details"), Under: "The larger item"}, nil
}

func (q *quietHome) Entries(context.Context) ([]home.Entry, error) { return q.entries, q.fail }

func quietLoop(w *world) (*Loop, *quietHome) {
	q := &quietHome{}
	l := w.agent()
	l.Homes = func(rules.Kind) (home.Home, error) { return q, nil }
	return l, q
}

func TestADetailLeavesTheBufferAndCanBeRaised(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	l, q := quietLoop(w)
	e := w.note(l, "The error says token")
	res, err := l.Under(ctx, e.ID, "item 12", time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if it := res.Item; !res.Detail || it.Outcome != buffer.Placed || it.Pointer != "fake://item 12#details" || res.Under != "The larger item" || it.Title != "" {
		t.Errorf("%+v", res)
	}
	if want := "item 12: 2026-12-22 · The error says token. it came up while fixing the login test"; len(q.lines) != 1 || q.lines[0] != want {
		t.Errorf("the line is %q, want %q", q.lines, want)
	}
	if s, _ := l.State(ctx); len(s.Unsorted) != 0 {
		t.Errorf("the next brief would list %+v", s.Unsorted)
	}
	if again, err := l.Under(ctx, e.ID, "item 12", time.Time{}); err != nil || !again.Already || len(q.lines) != 1 {
		t.Errorf("a second time: %+v, %v, %q", again, err, q.lines)
	}
	back, err := l.Undo(ctx, e.ID)
	if err != nil || back.Item.Title != "The error says token" || !strings.Contains(back.Next, "fake://item 12#details") {
		t.Errorf("raising it: %+v, %v", back, err)
	}
}

func TestADetailThatDoesNotGetThereStays(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	l, q := quietLoop(w)
	e := w.note(l, "The error says token")
	q.fail = home.Unreached("no line to it")
	_, err := l.Under(ctx, e.ID, "item 12", time.Time{})
	fails(t, err, api.CodeUnavailable, "no line to it", "stays in the buffer")
	q.fail = home.Refuse("it is closed for good")
	_, err = l.Under(ctx, e.ID, "item 12", time.Time{})
	fails(t, err, api.CodeConflict, "closed for good")

	// Its place is not known to any home: the agent writes it, and the item waits for that.
	res, err := l.Under(ctx, e.ID, "ENG-12", time.Time{})
	if err != nil || res.Handoff == nil || res.Handoff.Place != "ENG-12" || !strings.Contains(res.Handoff.Line, "The error says token") || !res.Item.Open() {
		t.Errorf("%+v, %v", res, err)
	}
	if s, _ := l.State(ctx); len(s.Unsorted) != 1 {
		t.Errorf("the item is not in the buffer any more: %+v", s)
	}
	// Meanwhile no other session writes the same line.
	other := w.as("codex", api.KindAgent, "sess-b")
	_, err = other.PlacedDetail(ctx, e.ID, "https://linear.app/a/issue/ENG-12")
	fails(t, err, api.CodeUnavailable, "")
	if res, err = l.PlacedDetail(ctx, e.ID, "https://linear.app/a/issue/ENG-12"); err != nil || res.Item.Pointer != "https://linear.app/a/issue/ENG-12#details" {
		t.Errorf("%+v, %v", res, err)
	}
}

// "An agent alone never lowers or drops what a person decided or asked."
func TestAnAgentDoesNotMakeAQuestionADetail(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	l, q := quietLoop(w)
	e := w.note(l, "Keep the v1 API?", "question")
	_, err := l.Under(ctx, e.ID, "item 12", time.Time{})
	fails(t, err, api.CodeRefused, "waits for a person")
	_, err = l.PlacedDetail(ctx, e.ID, "https://example.com/1")
	fails(t, err, api.CodeRefused, "waits for a person")
	if len(q.lines) != 0 {
		t.Errorf("written all the same: %q", q.lines)
	}
}

func TestALongReasonIsNoDetail(t *testing.T) {
	w := newWorld(t)
	l, _ := quietLoop(w)
	e, err := l.Note(context.Background(), NoteArgs{Title: "Long", Why: strings.Repeat("word ", 120)})
	if err != nil {
		t.Fatal(err)
	}
	_, err = l.Under(context.Background(), e.ID, "item 12", time.Time{})
	fails(t, err, api.CodeUsage, "one line")
}

func TestDroppedItemsAreListedForFourteenDays(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	one, two, kept := w.note(w.agent(), "One"), w.note(w.agent(), "Two"), w.note(w.agent(), "Three")
	for _, e := range []Entry{one, two} {
		if _, err := w.agent().Drop(ctx, e.ID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := w.agent().Done(ctx, kept.ID); err != nil {
		t.Fatal(err)
	}
	got, err := w.agent().Dropped(ctx)
	if err != nil || len(got) != 2 || got[0].Title != "Two" || got[1].Why == "" || got[0].KeptUntil.IsZero() {
		t.Errorf("%+v, %v", got, err)
	}
	if _, err := w.agent().Undo(ctx, one.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ = w.agent().Dropped(ctx); len(got) != 1 {
		t.Errorf("after one came back: %+v", got)
	}
	w.now = w.now.Add(KeepFor)
	if got, _ = w.agent().Dropped(ctx); len(got) != 0 {
		t.Errorf("after 14 days: %+v", got)
	}
}

func TestSimilarEntriesAreShown(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	l, q := quietLoop(w)
	q.entries = []home.Entry{
		{Title: "Speed up the build", Pointer: "p1"},
		{Title: "Flaky login tests", Pointer: "p2"},
		{Title: "Login page has no logo", Pointer: "p3"},
	}
	it, _ := l.Show(ctx, w.note(l, "Fix the flaky login test").ID)
	s := l.Similar(ctx, it)
	if s == nil || len(s.Entries) != 2 || s.Entries[0].Pointer != "p2" || s.Entries[1].Pointer != "p3" { // the closest first, and none without a word in common
		t.Errorf("%+v", s)
	}
	if it, _ = l.Show(ctx, w.note(l, "Run the linter", "rule").ID); true {
		if s = l.Similar(ctx, it); len(s.Entries) != 0 || len(s.Unseen) != 1 || s.Unseen[0] != "the instruction file" {
			t.Errorf("a home of the agent's: %+v", s)
		}
	}
	q.fail = home.Unreached("no line to it")
	it, _ = l.Show(ctx, w.note(l, "Fix the flaky login test again", "task").ID)
	if s = l.Similar(ctx, it); len(s.Unseen) != 1 || !strings.Contains(s.Unseen[0], "no line to it") {
		t.Errorf("out of reach: %+v", s)
	}
	// As before, where details have no place of their own: nothing is looked for.
	w.rules.Details = rules.DetailsEntry
	if s = l.Similar(ctx, it); s != nil {
		t.Errorf("%+v", s)
	}
}

// "One that is part of a larger entry ends with a line in both" (issue 40).
func TestAPartAndItsLargerItemNameEachOther(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	l, q := quietLoop(w)
	task := SendArgs{Kind: "task", Owner: "ana", DoneWhen: "it is done", PartOf: "item 12"}
	res, err := l.Send(ctx, w.note(l, "Show the age of a session").ID, task)
	if err != nil {
		t.Fatal(err)
	}
	if got := q.Sent(); len(got) != 1 || got[0].PartOf != "item 12" {
		t.Errorf("the entry does not name the larger one: %+v", got)
	}
	if want := "item 12: 2026-12-22 · Part: Show the age of a session (fake://items/1)"; len(q.lines) != 1 || q.lines[0] != want || res.Back == nil || res.Back.Pointer == "" {
		t.Errorf("the larger item: %q, %+v, want %q", q.lines, res.Back, want)
	}

	// A larger item that no home knows is the agent's to change, and so is one that failed.
	task.PartOf = "12" // which this home does not hold
	if res, err = l.Send(ctx, w.note(l, "Another").ID, task); err != nil || res.Back == nil || res.Back.Pointer != "" || res.Back.Place != "#12" || !strings.Contains(res.Back.Line, "Part: Another") {
		t.Errorf("%+v, %v", res.Back, err)
	}
	// Placed by hand, the entry gets its line back too.
	res, err = l.Placed(ctx, w.note(l, "By hand").ID, "https://example.com/7", SendArgs{Kind: "task", Owner: "ana", DoneWhen: "x", PartOf: "item 12"})
	if err != nil || res.Back == nil || len(q.lines) != 2 || !strings.Contains(q.lines[1], "By hand (https://example.com/7)") {
		t.Errorf("%+v, %v, %q", res.Back, err, q.lines)
	}
	q.fail = home.Refuse("it is closed for good")
	res, err = l.Placed(ctx, w.note(l, "Too late").ID, "https://example.com/8", SendArgs{Kind: "task", Owner: "ana", DoneWhen: "x", PartOf: "item 12"})
	if err != nil || res.Item.Open() || res.Back.Failed == "" || res.Back.Line == "" {
		t.Errorf("a line back that failed: %+v, %v", res, err)
	}
	// Where no details are kept, nothing is written into the larger item.
	q.fail, w.rules.Details = nil, rules.DetailsDrop
	task.PartOf = "item 12"
	if res, err = l.Send(ctx, w.note(l, "Quiet").ID, task); err != nil || res.Back != nil || len(q.lines) != 2 {
		t.Errorf("%+v, %v, %q", res.Back, err, q.lines)
	}
}
