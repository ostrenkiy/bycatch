package loop

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
)

func refs(lists ...[]Entry) (out []string) {
	for _, list := range lists {
		for _, e := range list {
			out = append(out, e.Ref)
		}
	}
	return out
}

func TestTheNewestAreInViewAndTheRestSleep(t *testing.T) {
	w := newWorld(t)
	add := func(title string, kind ...string) Entry {
		w.now = w.now.Add(time.Hour)
		return w.note(w.agent(), title, kind...)
	}
	question := add("Keep the old API?", "question")
	unanswered := add("Drop the old theme?", "question")
	for i := range 40 {
		add(fmt.Sprintf("leftover %d", i))
	}
	newest := add("Is the logo final?", "question")
	if _, err := w.person().Answer(ctx, question.ID, "Until March", ""); err != nil {
		t.Fatal(err)
	}

	next := w.as("claude-code", api.KindAgent, "sess-b")
	all, err := next.State(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(refs(all.Unsorted, all.Waiting, all.Proposed)); n != 43 || all.Asleep != 0 {
		t.Fatalf("the state has %d items and %d asleep: it leaves none out", n, all.Asleep)
	}
	s := next.InView(all)
	if n := len(refs(s.Unsorted, s.Waiting, s.Proposed)); n != 20 || s.Asleep != 23 {
		t.Errorf("%d in view and %d asleep", n, s.Asleep)
	}
	if s.Unsorted[0].ID != question.ID || s.Unsorted[1].Title != "leftover 39" {
		t.Errorf("what a person answered comes first, then the newest: %v", refs(s.Unsorted))
	}
	if len(s.Waiting) != 1 || s.Waiting[0].ID != newest.ID {
		t.Errorf("an old question sleeps too: %v", refs(s.Waiting))
	}
	if len(all.Unsorted) != 41 {
		t.Errorf("the list it was made from has %d items left", len(all.Unsorted))
	}
	if kept := next.InView(all, unanswered.Ref); !slices.Contains(refs(kept.Waiting), unanswered.Ref) || kept.Asleep != 23 {
		t.Errorf("what the caller wants kept sleeps: %v", refs(kept.Waiting))
	}

	// What a session noted itself does not go to sleep under its hands.
	if own := w.agent().InView(all); own.Asleep != 0 {
		t.Errorf("%d of the session's own items sleep", own.Asleep)
	}
	w.rules.InView = 0
	if s := next.InView(all); s.Asleep != 0 {
		t.Errorf("in_view = 0 shows all, and %d sleep", s.Asleep)
	}
}

func TestOnlyWhatIsLateInViewCounts(t *testing.T) {
	w := newWorld(t)
	w.rules.InView = 3
	for range 5 {
		w.note(w.agent(), "old")
	}
	w.now = w.now.Add(10 * 24 * time.Hour)
	w.note(w.agent(), "new")
	next := w.as("claude-code", api.KindAgent, "sess-b")
	all, _ := next.State(ctx)
	if s := next.InView(all); all.Stale != 5 || s.Stale != 2 || s.Asleep != 3 {
		t.Errorf("%d late in all, %d in view, %d asleep", all.Stale, s.Stale, s.Asleep)
	}
}

func TestWhatWasAdvisedToLeaveOutSleepsFirst(t *testing.T) {
	w := newWorld(t)
	w.rules.InView = 2
	add := func(title, why string) Entry {
		w.now = w.now.Add(time.Hour)
		e, err := w.agent().Prepare(ctx, title, why)
		if err != nil {
			t.Fatal(err)
		}
		return e.Entry
	}
	a := add("Offer a dark theme", "Keep: two users asked")
	b := add("Two buttons say the same", "Leave out: the form goes away")
	c := add("Print an invoice", "Keep: asked for each week")
	next := w.as("claude-code", api.KindAgent, "sess-b")
	all, _ := next.State(ctx)
	if got := refs(all.Waiting); !slices.Equal(got, []string{c.Ref, a.Ref, b.Ref}) {
		t.Errorf("the order: %v", got)
	}
	if s := next.InView(all); slices.Contains(refs(s.Waiting), b.Ref) || s.Asleep != 1 {
		t.Errorf("in view: %v", refs(s.Waiting))
	}

	// A person's yes to all is for the prepared ones they were shown.
	var last Entry
	for i := range 4 {
		w.now = w.now.Add(time.Hour)
		last = w.note(w.agent(), fmt.Sprintf("Task %d", i))
		if _, err := w.agent().Send(ctx, last.ID, SendArgs{Kind: "task", Owner: "ana", DoneWhen: "it is there", Ask: true}); err != nil {
			t.Fatal(err)
		}
	}
	ids, err := w.person().Proposals(ctx)
	if err != nil || len(ids) != 2 || ids[0] != last.ID {
		t.Errorf("a yes to all is for %v, %v", ids, err)
	}
}
