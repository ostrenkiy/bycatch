package loop

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/buffer"
)

func TestCaughtCountsWhatWasNotedAndWhatLeft(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	add := func(kind string, noted time.Duration, outcome string, sorted time.Duration, waits bool) {
		t.Helper()
		it, err := w.buf.Add(ctx, buffer.Note{Title: "x", Why: "y", Kind: kind, Waits: waits, Actor: "a", Session: "s", At: w.now.Add(-noted)})
		if err != nil || outcome == "" {
			return
		}
		if _, err := w.buf.Sort(ctx, it.ID, buffer.Sorting{Outcome: outcome, Pointer: "at " + outcome, At: w.now.Add(-sorted)}); err != nil {
			t.Fatal(err)
		}
	}
	const day = 24 * time.Hour
	add("task", 30*day, buffer.Sent, 20*day, false) // before
	add("task", 30*day, buffer.Sent, 2*day, false)  // older, left in it
	add("idea", 30*day, buffer.Dropped, day, false)
	add("task", 30*day, "", 0, false) // older, still there
	add("task", 7*day, buffer.Sent, day, false)
	add("task", 3*day, buffer.Placed, day, false)
	add("decision", 3*day, buffer.Placed, day, false)
	add("", 2*day, buffer.Done, day, false)
	add("", 2*day, buffer.Dropped, day, false)
	add("question", day, "", 0, true)

	got, err := w.person().Caught(ctx, w.now.Add(-7*day), func(p string) string { return p })
	want := Caught{
		Since: w.now.Add(-7 * day), Until: w.now,
		Noted: 6, Kinds: []Many{{"", 2}, {"task", 2}, {"decision", 1}, {"question", 1}},
		Now:    Fate{Home: 3, Done: 1, Dropped: 1, Open: 1},
		Older:  Fate{Home: 1, Dropped: 1},
		Places: []Many{{"at placed", 2}, {"at sent", 2}},
		Open:   2, Waits: 1,
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("Caught = %+v, %v\nwant     %+v", got, err, want)
	}
}

// One answer of the inbox holds a part only.
func TestCaughtReadsOn(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	for range buffer.FindMost + 5 {
		if _, err := w.buf.Add(ctx, buffer.Note{Title: "x", Why: "y", Actor: "a", Session: "s", At: w.now}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := w.person().Caught(ctx, w.now.Add(-time.Hour), func(string) string { return "" })
	if err != nil || got.Noted != buffer.FindMost+5 || got.Open != got.Noted {
		t.Errorf("%+v, %v", got, err)
	}
}
