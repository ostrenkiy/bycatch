package loop

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/buffer"
)

// nightWorld is a project whose night shift is on, for two items and an hour.
func nightWorld(t *testing.T) *world {
	w := newWorld(t)
	w.rules.NightItems, w.rules.NightTime = 2, time.Hour
	return w
}

// let notes an item and lets the night shift have it.
func (w *world) let(title string) Entry {
	w.t.Helper()
	e := w.note(w.agent(), title)
	if _, err := w.agent().Let(context.Background(), e.ID, "ana", "the test runs 50 times"); err != nil {
		w.t.Fatal(err)
	}
	return e
}

func (w *world) next(session string) NightTurn {
	w.t.Helper()
	turn, err := w.as("claude-code", api.KindAgent, session).NightNext(context.Background())
	if err != nil {
		w.t.Fatal(err)
	}
	return turn
}

func TestLetTakesAPersonsYesAndADoneWhen(t *testing.T) {
	ctx := context.Background()
	w := nightWorld(t)
	e := w.note(w.agent(), "Fix the retry")
	_, err := w.agent().Let(ctx, e.ID, "ana", "")
	fails(t, err, api.CodeUsage, "nobody is there to ask")
	_, err = w.agent().Let(ctx, e.ID, "", "it retries")
	fails(t, err, api.CodeRefused, "only a person", "--owner NAME")
	if got := w.held(e.ID); got.Night.State != "" || got.DoneWhen != "" {
		t.Errorf("a refusal changed %+v", got)
	}
	res, err := w.person().Let(ctx, e.ID, "", "it retries")
	if err != nil || res.Item.Night != (buffer.Night{State: buffer.NightLet, By: "ana", At: testNow}) || res.Item.DoneWhen != "it retries" {
		t.Errorf("%+v, %v", res.Item, err)
	}

	q := w.note(w.agent(), "Which one?", "question")
	_, err = w.agent().Let(ctx, q.ID, "ana", "x")
	fails(t, err, api.CodeRefused, "waits for an answer")
	_, err = w.agent().Let(ctx, 99, "ana", "x")
	fails(t, err, api.CodeNotFound)

	// A yes to doing it ends the waiting for a yes to filing it.
	p := w.note(w.agent(), "Tidy the menu", "task")
	if res, err := w.agent().Send(ctx, p.ID, SendArgs{Owner: "ana", DoneWhen: "it is tidy", Ask: true}); err != nil || !res.Item.Proposed() {
		t.Fatalf("%+v, %v", res, err)
	}
	if res, err = w.agent().Let(ctx, p.ID, "ana", ""); err != nil || res.Item.Waits || res.Item.Prepared {
		t.Errorf("%+v, %v", res.Item, err)
	}
	if res, err = w.agent().Unlet(ctx, p.ID); err != nil || res.Item.Night != (buffer.Night{}) {
		t.Errorf("taken back: %+v, %v", res.Item.Night, err)
	}
}

func TestANightHasItsLimits(t *testing.T) {
	ctx := context.Background()
	w := nightWorld(t)
	if turn := w.next("n1"); turn.Item != nil || turn.Began || !strings.Contains(turn.Stop, "nobody let") {
		t.Errorf("nothing was let: %+v", turn)
	}
	a, b, c := w.let("One"), w.let("Two"), w.let("Three")
	w.note(w.agent(), "Not let")

	turn := w.next("n1")
	if turn.Item == nil || turn.Item.ID != a.ID || turn.No != 1 || !turn.Until.Equal(testNow.Add(time.Hour)) {
		t.Fatalf("the first: %+v", turn)
	}
	// One at a time, whoever asks.
	if again := w.next("n2"); again.Item != nil || !strings.Contains(again.Stop, "one at a time") {
		t.Errorf("while one is at work: %+v", again)
	}
	_, err := w.agent().Let(ctx, a.ID, "ana", "")
	fails(t, err, api.CodeConflict, "is working on")
	_, err = w.agent().NightSaid(ctx, b.ID, buffer.NightDraft, "night/b-2", "")
	fails(t, err, api.CodeConflict, "no night shift has taken")
	_, err = w.agent().NightSaid(ctx, a.ID, buffer.NightDraft, "I did it", "")
	fails(t, err, api.CodeUsage, "no place where a draft can be")

	w.now = testNow.Add(20 * time.Minute)
	res, err := w.agent().NightSaid(ctx, a.ID, buffer.NightDraft, "https://example.com/1", "")
	if err != nil || res.Item.Night != (buffer.Night{State: buffer.NightDraft, By: "ana", At: testNow, Note: "https://example.com/1"}) {
		t.Errorf("%+v, %v", res.Item.Night, err)
	}
	if turn = w.next("n1"); turn.Item == nil || turn.Item.ID != b.ID || turn.No != 2 || !turn.Until.Equal(testNow.Add(time.Hour)) {
		t.Fatalf("the second: %+v", turn)
	}
	if _, err = w.agent().NightSaid(ctx, b.ID, buffer.NightFailed, "the tests need a key", ""); err != nil {
		t.Fatal(err)
	}
	if turn = w.next("n1"); turn.Item != nil || !turn.Began || !strings.Contains(turn.Stop, "2 items, and that is the limit") {
		t.Errorf("after two: %+v", turn)
	}

	// What failed is not tried again before a person says so once more.
	w.now = testNow.Add(24 * time.Hour)
	if turn = w.next("n3"); turn.Item == nil || turn.Item.ID != c.ID || turn.No != 1 {
		t.Fatalf("the next night: %+v", turn)
	}
	// Its run dies. The time of the night is over, and the item is not taken once more.
	w.now = w.now.Add(61 * time.Minute)
	if turn = w.next("n4"); turn.Item != nil || !strings.Contains(turn.Stop, "time of this night is over") {
		t.Errorf("after the time: %+v", turn)
	}
	items, _ := w.buf.List(ctx)
	n := w.agent().Nights(items)
	if len(n.Drafts) != 1 || len(n.Failed) != 2 || n.Failed[1].ID != c.ID || len(n.Works)+len(n.Let) != 0 {
		t.Errorf("in the morning: %+v", n)
	}
	w.now = w.now.Add(24 * time.Hour)
	if turn = w.next("n5"); turn.Item != nil {
		t.Errorf("it was taken again: %+v", turn)
	}

	w.let("Four")
	w.rules.NightItems = 0
	if turn = w.next("n6"); turn.Item != nil || !strings.Contains(turn.Stop, "switched off") {
		t.Errorf("switched off: %+v", turn)
	}
}

// "Two runs at once never take the same item", in a file as two processes use it.
func TestTwoRunsNeverTakeTheSameItem(t *testing.T) {
	ctx := context.Background()
	w := nightWorld(t)
	w.rules.NightItems = 3
	path := filepath.Join(t.TempDir(), buffer.FileName)
	open := func(session string) *Loop {
		l := w.as("claude-code", api.KindAgent, session)
		l.Buffer = buffer.Open(path)
		t.Cleanup(func() { l.Buffer.Close() })
		return l
	}
	l := open("day")
	for _, title := range []string{"One", "Two", "Three"} {
		e, err := l.Note(ctx, NoteArgs{Title: title, Why: "x", DoneWhen: "it runs"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := l.Let(ctx, e.ID, "ana", ""); err != nil {
			t.Fatal(err)
		}
	}
	var wg sync.WaitGroup
	got := make(chan int64, 8)
	for i := range 8 {
		run := open("run-" + string(rune('a'+i)))
		wg.Go(func() {
			turn, err := run.NightNext(ctx)
			if err != nil {
				t.Error(err)
			} else if turn.Item != nil {
				got <- turn.Item.ID
			}
		})
	}
	wg.Wait()
	close(got)
	seen := map[int64]bool{}
	for id := range got {
		if seen[id] {
			t.Errorf("%s was taken twice", buffer.Ref(id))
		}
		seen[id] = true
	}
	if len(seen) == 0 {
		t.Error("nobody took one")
	}
}

// The end of a turn does not ask about what a person gave to the night.
func TestStopLeavesOutWhatTheNightHas(t *testing.T) {
	w := nightWorld(t)
	w.let("One")
	other := w.note(w.agent(), "Two")
	ask, err := w.agent().Stop(context.Background())
	if err != nil || len(ask.Sort) != 1 || ask.Sort[0].ID != other.ID {
		t.Errorf("%+v, %v", ask.Sort, err)
	}
}
