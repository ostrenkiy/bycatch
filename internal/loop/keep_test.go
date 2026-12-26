package loop

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/buffer/buffertest"
	"github.com/ostrenkiy/bycatch/internal/home"
	"github.com/ostrenkiy/bycatch/internal/home/hometest"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

// The homes here are made up: one for each answer a home can give about when an item is
// safe. None is a file or a tracker, and the loop is not told which is which.

// shelf stands in for the files of the repository that an agent writes into by hand.
type shelf struct {
	now  map[string]home.Standing
	text map[string]string // what the files on the caller's branch say
}

func (s *shelf) Trace(file string) string { return "file " + file }
func (s *shelf) Away(_, file, noted string, says func(string) bool) (string, bool) {
	return noted, noted != "" && !says(s.text[file])
}
func (s *shelf) Look(_ context.Context, traces []string) []home.Standing {
	out := make([]home.Standing, len(traces))
	for i, trace := range traces {
		out[i] = s.now[strings.TrimPrefix(trace, "file ")]
	}
	return out
}

// net is a repository whose kinds each go to a home of another sort: a task to one that is
// safe on arrival, a decision to one that is safe later, an idea to one that cannot tell.
type net struct {
	t      *testing.T
	buf    *buffertest.Memory
	rules  *rules.Rules
	now    time.Time
	safe   *hometest.Fake
	later  *hometest.Loose
	unsure *hometest.Fake
	files  *shelf
}

func newNet(t *testing.T) *net {
	w := newWorld(t)
	return &net{t: t, buf: w.buf, rules: w.rules, now: testNow, safe: &hometest.Fake{},
		later:  &hometest.Loose{Now: map[home.Pointer]home.Standing{}},
		unsure: &hometest.Fake{Unsure: true}, files: &shelf{now: map[string]home.Standing{}}}
}

func (n *net) loop() *Loop {
	return &Loop{Rules: n.rules, Buffer: n.buf, Files: n.files, Now: n.now,
		Who: api.Meta{Actor: "claude-code", Kind: api.KindAgent, Session: "sess-a"},
		Homes: func(k rules.Kind) (home.Home, error) {
			switch k.Name {
			case "decision":
				return n.later, nil
			case "idea":
				return n.unsure, nil
			}
			return n.safe, nil
		}}
}

func (n *net) after(d time.Duration) *Loop {
	n.now = testNow.Add(d)
	return n.loop()
}

// sent notes an item of a kind and sends it home.
func (n *net) sent(kind string) Result {
	n.t.Helper()
	l := n.loop()
	e, err := l.Note(ctx, NoteArgs{Title: "Keep v1 until March", Why: "Two customers.", Kind: kind, DoneWhen: "March is over"})
	if err != nil {
		n.t.Fatal(err)
	}
	r, err := l.Send(ctx, e.ID, SendArgs{Owner: "ana"})
	if err != nil {
		n.t.Fatal(err)
	}
	return r
}

// unsorted is what a brief lists.
func (n *net) unsorted(l *Loop) []Entry {
	n.t.Helper()
	s, err := l.State(ctx)
	if err != nil {
		n.t.Fatal(err)
	}
	return s.Unsorted
}

func (n *net) copies() []buffer.Kept {
	n.t.Helper()
	copies, err := n.buf.Kept(ctx)
	if err != nil {
		n.t.Fatal(err)
	}
	return copies
}

const day = 24 * time.Hour

func TestAHomeThatIsSafeOnArrival(t *testing.T) {
	n := newNet(t)
	r := n.sent("task")
	if r.Next != "" || !r.Item.KeptUntil.IsZero() || len(n.copies()) != 0 {
		t.Errorf("nothing is kept of the item, and nothing is left to do: %+v", r)
	}
	if got := n.unsorted(n.after(30 * day)); len(got) != 0 {
		t.Errorf("the brief lists %+v", got)
	}
}

func TestAHomeThatCannotTell(t *testing.T) {
	n := newNet(t)
	r := n.sent("idea")
	if r.Next != "" || !r.Item.KeptUntil.Equal(testNow.Add(14*day)) || len(n.copies()) != 1 {
		t.Errorf("a copy is kept for 14 days: %+v", r)
	}
	// It never comes back by itself, and its copy goes when the time is up.
	for _, d := range []time.Duration{0, 5 * day, 14*day - time.Second} {
		if got := n.unsorted(n.after(d)); len(got) != 0 || len(n.copies()) != 1 {
			t.Errorf("after %v the brief lists %+v; %d copies", d, got, len(n.copies()))
		}
	}
	if got := n.unsorted(n.after(14 * day)); len(got) != 0 || len(n.copies()) != 0 {
		t.Errorf("after 14 days the brief lists %+v; %d copies", got, len(n.copies()))
	}
	if it, err := n.loop().Show(ctx, r.Item.ID); err != nil || it.Outcome != buffer.Sent || it.Pointer != r.Item.Pointer || !it.KeptUntil.IsZero() {
		t.Errorf("the item is still there, without its copy: %+v, %v", it, err)
	}
}

func TestAHomeThatIsSafeLater(t *testing.T) {
	start := func(t *testing.T) (*net, Result) {
		n := newNet(t)
		r := n.sent("decision")
		if r.Next != "make "+r.Item.Pointer+" safe" || !r.Item.KeptUntil.Equal(testNow.Add(14*day)) || r.Item.Title != "" {
			t.Fatalf("the send says what makes the item safe, and keeps a copy: %+v", r)
		}
		return n, r
	}
	becomes := func(n *net, r Result, s home.Standing) { n.later.Now[home.Pointer(r.Item.Pointer)] = s }
	// back checks that the brief lists the item again, whole and under its id.
	back := func(t *testing.T, n *net, r Result, l *Loop) {
		t.Helper()
		got := n.unsorted(l)
		if len(got) != 1 {
			t.Fatalf("the brief lists %+v, want the item", got)
		}
		it := got[0]
		if it.Ref != r.Item.Ref || it.Title != "Keep v1 until March" || it.Why != "Two customers." || it.Kind != "decision" || it.Owner != "ana" || it.DoneWhen != "March is over" ||
			it.Back != "it was sent to "+r.Item.Pointer+" on 2026-12-22, and is not there any more" {
			t.Errorf("the item came back as %+v", it)
		}
	}
	gone := func(t *testing.T, n *net, l *Loop, copies int) {
		t.Helper()
		if got := n.unsorted(l); len(got) != 0 || len(n.copies()) != copies {
			t.Errorf("the brief lists %+v; %d copies, want %d", got, len(n.copies()), copies)
		}
	}

	t.Run("safe: the copy goes at once", func(t *testing.T) {
		n, r := start(t)
		becomes(n, r, home.Safe)
		gone(t, n, n.after(time.Hour), 0)
	})
	t.Run("it stands: the copy goes after 14 days", func(t *testing.T) {
		n, _ := start(t)
		gone(t, n, n.after(14*day-time.Second), 1)
		gone(t, n, n.after(14*day), 0)
	})
	t.Run("lost: the next brief lists it", func(t *testing.T) {
		n, r := start(t)
		becomes(n, r, home.Lost)
		back(t, n, r, n.after(time.Minute))
	})
	t.Run("lost, and nobody looked for a month", func(t *testing.T) {
		n, r := start(t)
		becomes(n, r, home.Lost)
		back(t, n, r, n.after(30*day))
	})
	t.Run("lost: the item itself says so, without a brief", func(t *testing.T) {
		n, r := start(t)
		becomes(n, r, home.Lost)
		if it, err := n.loop().Show(ctx, r.Item.ID); err != nil || !it.Open() || it.Title == "" {
			t.Errorf("a look at the item: %+v, %v", it, err)
		}
	})
	t.Run("not to be found: it gets the age limit to turn up", func(t *testing.T) {
		n, r := start(t)
		becomes(n, r, home.NotFound)
		gone(t, n, n.after(day), 1)
		gone(t, n, n.after(4*day-time.Second), 1)
		back(t, n, r, n.after(4*day))
	})
	t.Run("not to be found for a while: the time starts anew", func(t *testing.T) {
		n, r := start(t)
		becomes(n, r, home.NotFound)
		gone(t, n, n.after(day), 1)
		becomes(n, r, home.Stands)
		gone(t, n, n.after(2*day), 1)
		becomes(n, r, home.NotFound)
		gone(t, n, n.after(5*day), 1)
		back(t, n, r, n.after(8*day))
	})
	t.Run("not to be found when the 14 days are over: it comes back rather than go", func(t *testing.T) {
		n, r := start(t)
		becomes(n, r, home.NotFound)
		back(t, n, r, n.after(14*day))
	})
	t.Run("nobody can tell: it does not come back", func(t *testing.T) {
		n, r := start(t)
		becomes(n, r, home.CannotTell)
		gone(t, n, n.after(10*day), 1)
		gone(t, n, n.after(14*day), 0)
	})
	t.Run("it turns up after it came back", func(t *testing.T) {
		n, r := start(t)
		becomes(n, r, home.Lost)
		back(t, n, r, n.after(day))
		becomes(n, r, home.Stands)
		gone(t, n, n.after(2*day), 1)
		it, err := n.loop().Show(ctx, r.Item.ID)
		if err != nil || it.Outcome != buffer.Sent || it.Pointer != r.Item.Pointer || !it.SortedAt.Equal(testNow) || !it.KeptUntil.Equal(testNow.Add(14*day)) {
			t.Errorf("it is sorted as it was: %+v, %v", it, err)
		}
		becomes(n, r, home.Safe)
		gone(t, n, n.after(3*day), 0)
	})
	t.Run("it turns up after somebody made it a question: only a person takes that away", func(t *testing.T) {
		n, r := start(t)
		becomes(n, r, home.Lost)
		back(t, n, r, n.after(day))
		if _, err := n.loop().SetKind(ctx, r.Item.ID, "question"); err != nil {
			t.Fatal(err)
		}
		for _, s := range []home.Standing{home.Stands, home.Safe} {
			becomes(n, r, s)
			if s, err := n.after(2 * day).State(ctx); err != nil || len(s.Waiting) != 1 || s.Waiting[0].Title == "" {
				t.Errorf("the question is not in the buffer any more: %+v, %v", s, err)
			}
		}
	})
	t.Run("a second send of an item that turned up makes no second entry", func(t *testing.T) {
		n, r := start(t)
		becomes(n, r, home.Lost)
		back(t, n, r, n.after(day))
		becomes(n, r, home.Safe)
		if again, err := n.loop().Send(ctx, r.Item.ID, SendArgs{}); err != nil || !again.Already || len(n.later.Sent()) != 1 {
			t.Errorf("sent again: %+v, %v; %d entries", again, err, len(n.later.Sent()))
		}
	})
	t.Run("an item that came back is sent with nothing said again", func(t *testing.T) {
		n, r := start(t)
		becomes(n, r, home.Lost)
		back(t, n, r, n.after(day))
		again, err := n.loop().Send(ctx, r.Item.ID, SendArgs{})
		if err != nil || again.Already || again.Item.Back != "" || again.Item.Pointer == r.Item.Pointer || len(n.copies()) != 1 {
			t.Errorf("sent again: %+v, %v", again, err)
		}
	})
	t.Run("the kind goes to another home now", func(t *testing.T) {
		n, r := start(t)
		becomes(n, r, home.Lost)
		n.later = &hometest.Loose{} // it knows nothing of the item
		gone(t, n, n.after(10*day), 1)
	})
	t.Run("the kind is gone from the rules", func(t *testing.T) {
		n, r := start(t)
		becomes(n, r, home.Lost)
		n.rules.Kinds = nil
		gone(t, n, n.after(10*day), 1)
	})
}

func TestUndo(t *testing.T) {
	for outcome, sort := range map[string]func(*Loop, int64) (Result, error){
		buffer.Done:    func(l *Loop, id int64) (Result, error) { return l.Done(ctx, id) },
		buffer.Dropped: func(l *Loop, id int64) (Result, error) { return l.Drop(ctx, id) },
		buffer.Placed: func(l *Loop, id int64) (Result, error) {
			return l.Placed(ctx, id, "https://wiki.example.test/v1", SendArgs{Kind: "rule", Owner: "ana"})
		},
	} {
		t.Run(outcome, func(t *testing.T) {
			n := newNet(t)
			e, err := n.loop().Note(ctx, NoteArgs{Title: "Keep v1 until March", Why: "Two customers."})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := sort(n.loop(), e.ID); err != nil {
				t.Fatal(err)
			}
			_, err = n.loop().Send(ctx, e.ID, SendArgs{Kind: "task", Owner: "ana"})
			fails(t, err, api.CodeConflict, e.Ref+" left the buffer before", "sort "+e.Ref+" --undo brings it back")
			// On its last day it can still be taken back.
			r, err := n.after(14*day-time.Second).Undo(ctx, e.ID)
			if err != nil || r.Already || !r.Item.Open() || r.Item.ID != e.ID || r.Item.Title != e.Title || r.Item.Why != e.Why || r.Item.Back != "" {
				t.Fatalf("undone: %+v, %v", r, err)
			}
			if got := n.unsorted(n.loop()); len(got) != 1 || len(n.copies()) != 0 {
				t.Errorf("the brief lists %+v; %d copies", got, len(n.copies()))
			}
			if r, err := n.loop().Undo(ctx, e.ID); err != nil || !r.Already {
				t.Errorf("undone twice: %+v, %v", r, err)
			}
			if _, err := sort(n.loop(), e.ID); err != nil {
				t.Fatal(err)
			}
			_, err = n.after(28*day).Undo(ctx, e.ID)
			fails(t, err, api.CodeNotFound, "the text of "+e.Ref+" is gone", "a copy is kept for 14 days")
			if it, err := n.loop().Show(ctx, e.ID); err != nil || it.Outcome != outcome {
				t.Errorf("the item is still there: %+v, %v", it, err)
			}
		})
	}

	n := newNet(t)
	r := n.sent("decision")
	_, err := n.loop().Undo(ctx, r.Item.ID)
	fails(t, err, api.CodeConflict, "cannot be taken back: it was sent to")
	_, err = n.loop().Undo(ctx, 99)
	fails(t, err, api.CodeNotFound, "there is no leftover B-99")
}

// What an agent put into a file of the repository by hand comes back when the file got lost
// with it; what it put anywhere else never does.
func TestAnItemPlacedByHand(t *testing.T) {
	n := newNet(t)
	place := func(where string) Entry {
		t.Helper()
		l := n.loop()
		e, err := l.Note(ctx, NoteArgs{Title: "In " + where, Why: "x", Kind: "rule"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := l.Placed(ctx, e.ID, where, SendArgs{Owner: "ana"}); err != nil {
			t.Fatal(err)
		}
		return e.Entry
	}
	if err := os.WriteFile(filepath.Join(n.rules.Root, "AGENTS.md"), []byte("# Agents\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	n.files.now["AGENTS.md"] = home.Stands
	place("https://wiki.example.test/v1")
	file := place("AGENTS.md#Rules")
	if got := n.unsorted(n.after(day)); len(got) != 0 {
		t.Errorf("the brief lists %+v", got)
	}
	n.files.now["AGENTS.md"] = home.Lost
	got := n.unsorted(n.after(2 * day))
	if len(got) != 1 || got[0].Ref != file.Ref || got[0].Back != "it was placed in AGENTS.md#Rules on 2026-12-22, and is not there any more" {
		t.Errorf("the brief lists %+v, want %s", got, file.Ref)
	}
}

// A hand-placed item is looked for whatever its kind is by now. One that came back and was made
// a question does not leave because its file turned up: only a person's word takes it out.
func TestAPlacedItemThatBecameAQuestionStays(t *testing.T) {
	n := newNet(t)
	if err := os.WriteFile(filepath.Join(n.rules.Root, "AGENTS.md"), []byte("# Agents\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	e, err := n.loop().Note(ctx, NoteArgs{Title: "Run the linter", Why: "x", Kind: "rule"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := n.loop().Placed(ctx, e.ID, "AGENTS.md", SendArgs{Owner: "ana"}); err != nil {
		t.Fatal(err)
	}
	n.files.now["AGENTS.md"] = home.Lost
	if got := n.unsorted(n.after(day)); len(got) != 1 {
		t.Fatalf("the brief lists %+v", got)
	}
	if _, err := n.loop().SetKind(ctx, e.ID, "question"); err != nil {
		t.Fatal(err)
	}
	n.files.now["AGENTS.md"] = home.Stands
	if s, err := n.after(2 * day).State(ctx); err != nil || len(s.Waiting) != 1 || s.Waiting[0].Title != "Run the linter" {
		t.Errorf("the question is not in the buffer any more: %+v, %v", s, err)
	}
}

// broken is a buffer whose copies cannot be read.
type broken struct{ *buffertest.Memory }

func (broken) Kept(context.Context) ([]buffer.Kept, error) { return nil, context.DeadlineExceeded }

// The brief does not fail for the copies.
func TestTheBriefDoesWithoutTheCopies(t *testing.T) {
	n := newNet(t)
	n.sent("decision")
	l := n.loop()
	if _, err := l.Note(ctx, NoteArgs{Title: "One", Why: "x"}); err != nil {
		t.Fatal(err)
	}
	l.Buffer = broken{n.buf}
	if s, err := l.State(ctx); err != nil || len(s.Unsorted) != 1 {
		t.Errorf("%+v, %v", s, err)
	}
}
