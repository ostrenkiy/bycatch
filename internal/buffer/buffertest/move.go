package buffertest

import (
	"context"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/buffer"
)

// runMove is the part of the suite about items that come from another buffer.
func runMove(t *testing.T, fresh func(*testing.T) buffer.Buffer, add func(*testing.T, buffer.Buffer, string, string) buffer.Item) {
	ctx := context.Background()
	str := func(s string) *string { return &s }
	yes := true
	until := Start.Add(14 * 24 * time.Hour)
	all := func(t *testing.T, b buffer.Buffer) []buffer.Whole {
		t.Helper()
		w, err := buffer.All(ctx, b)
		if err != nil {
			t.Fatal(err)
		}
		return w
	}
	must := func(t *testing.T, _ buffer.Item, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	// from is a buffer with an item of each sort: 1 answered, 2 waiting for a yes, 3 sorted without
	// a copy, 4 sorted with one, 5 sorted and back.
	from := func(t *testing.T) []buffer.Whole {
		b := fresh(t)
		for _, title := range []string{"answered", "waits", "dropped", "placed", "back"} {
			add(t, b, title, "sess-a")
		}
		it, err := b.Update(ctx, 1, buffer.Change{Kind: str("question"), Owner: str("ana"), DoneWhen: str("it is settled"), To: str("docs/v1.md"), PartOf: str("#7"),
			Answer: str("yes"), Failure: str("no answer"), FailedAt: Start})
		must(t, it, err)
		it, err = b.Update(ctx, 2, buffer.Change{Waits: &yes, Prepared: &yes, Approved: str("ana"),
			Night: &buffer.Night{State: buffer.NightDraft, By: "ana", At: Start, Note: "night/b-2"}})
		must(t, it, err)
		for id, s := range map[int64]buffer.Sorting{
			3: {Outcome: buffer.Dropped, At: Start},
			4: {Outcome: buffer.Placed, Pointer: "docs/v1.md:3", At: Start, Keep: until, Trace: "a trace"},
			5: {Outcome: buffer.Done, At: Start, Keep: until},
		} {
			it, err = b.Sort(ctx, id, s)
			must(t, it, err)
		}
		copies, err := b.Kept(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, k := range copies {
			if k.Item.ID == 5 {
				it, err = b.Restore(ctx, k.ID, "it was not done")
				must(t, it, err)
			}
		}
		got := all(t, b)
		if len(got) != 5 || got[3].Copy == nil || got[4].Copy == nil || got[2].Copy != nil || got[3].Copy.Trace != "" {
			t.Fatalf("all: %+v", got)
		}
		return got
	}
	// same compares two items apart from their number.
	same := func(t *testing.T, got, want buffer.Item) {
		t.Helper()
		got.ID, got.Ref, got.Former = want.ID, want.Ref, want.Former
		if got != want {
			t.Errorf("got  %+v\nwant %+v", got, want)
		}
	}

	t.Run("whole items go into an empty buffer as they are, and once", func(t *testing.T) {
		whole, b := from(t), fresh(t)
		if added, err := b.Put(ctx, whole); err != nil || added != 5 {
			t.Fatalf("%d added, %v", added, err)
		}
		now := all(t, b)
		if len(now) != 5 {
			t.Fatalf("%d items", len(now))
		}
		for i, w := range whole {
			if now[i].Item != w.Item {
				t.Errorf("got  %+v\nwant %+v", now[i].Item, w.Item)
			}
		}
		// What is here goes on; a repeat brings only what is new.
		it, err := b.Update(ctx, 1, buffer.Change{Answer: str("no")})
		must(t, it, err)
		more := append(whole[:5:5], buffer.Whole{Item: buffer.Item{Ref: "B-6", Key: "new", Title: "new", NotedAt: Start}})
		if added, err := b.Put(ctx, more); err != nil || added != 1 {
			t.Errorf("a repeat: %d added, %v", added, err)
		}
		if got := all(t, b); len(got) != 6 || got[0].Item.Answer != "no" || got[5].Item.ID != 6 {
			t.Errorf("after a repeat: %+v", got)
		}
		if next := add(t, b, "next", "sess-a"); next.ID != 7 {
			t.Errorf("the next number is %d", next.ID)
		}
		// The copy came along: an item that was placed by mistake is brought back.
		copies, err := b.Kept(ctx)
		if err != nil || len(copies) != 2 || copies[0].Item.Title != "placed" || !copies[0].Until.Equal(until) || copies[1].Back != "it was not done" {
			t.Fatalf("copies %+v, %v", copies, err)
		}
		if it, err := b.Restore(ctx, copies[0].ID, ""); err != nil || it.Title != "placed" || !it.Open() {
			t.Errorf("restored %+v, %v", it, err)
		}
	})

	t.Run("an item whose number is taken gets another and names the old one", func(t *testing.T) {
		whole, b := from(t), fresh(t)
		add(t, b, "mine", "sess-b")
		add(t, b, "mine too", "sess-b")
		if added, err := b.Put(ctx, whole); err != nil || added != 5 {
			t.Fatalf("%d added, %v", added, err)
		}
		now := map[string]buffer.Item{}
		for _, w := range all(t, b) {
			now[w.Item.Key] = w.Item
		}
		seen := map[int64]bool{1: true, 2: true}
		for _, w := range whole {
			it := now[w.Item.Key]
			same(t, it, w.Item)
			if seen[it.ID] {
				t.Errorf("the number %d is there twice", it.ID)
			}
			seen[it.ID] = true
			if want := map[bool]string{true: "", false: w.Item.Ref}[it.ID == w.Item.ID]; it.Former != want {
				t.Errorf("%s was %s, and former is %q", it.Ref, w.Item.Ref, it.Former)
			}
		}
		if mine, err := b.Get(ctx, 1); err != nil || mine.Title != "mine" {
			t.Errorf("the item that was here: %+v, %v", mine, err)
		}
	})

	t.Run("a number that leaves no room is not kept", func(t *testing.T) {
		b := fresh(t)
		if _, err := b.Put(ctx, []buffer.Whole{{Item: buffer.Item{Ref: "B-9223372036854775807", Key: "k", Title: "x", NotedAt: Start}}}); err != nil {
			t.Fatal(err)
		}
		if it, err := b.Get(ctx, 1); err != nil || it.Former != "B-9223372036854775807" {
			t.Fatalf("%+v, %v", it, err)
		}
		add(t, b, "next", "sess-a")
	})

	t.Run("something that is not whole is refused, and nothing goes in", func(t *testing.T) {
		good := buffer.Whole{Item: buffer.Item{Ref: "B-1", Key: "good", Title: "x", NotedAt: Start}}
		for what, bad := range map[string]buffer.Whole{
			"a state of the night that is none": {Item: buffer.Item{Ref: "B-2", Key: "k", Title: "x", NotedAt: Start, Night: buffer.Night{State: "merged"}}},
			"no key":                            {Item: buffer.Item{Ref: "B-2", Title: "x", NotedAt: Start}},
			"an unknown outcome":                {Item: buffer.Item{Ref: "B-2", Key: "k", NotedAt: Start, Outcome: "lost", SortedAt: Start}},
			"sorted, but not when":              {Item: buffer.Item{Ref: "B-2", Key: "k", NotedAt: Start, Outcome: buffer.Done}},
			"a copy of an open item": {Item: buffer.Item{Ref: "B-2", Key: "k", Title: "x", NotedAt: Start},
				Copy: &buffer.Kept{Until: until, Item: buffer.Item{Ref: "B-2", NotedAt: Start, Outcome: buffer.Done, SortedAt: Start}}},
		} {
			b := fresh(t)
			if _, err := b.Put(ctx, []buffer.Whole{good, bad}); err == nil {
				t.Errorf("%s was taken", what)
			}
			if items, err := b.List(ctx); err != nil || len(items) != 0 {
				t.Errorf("%s: %+v, %v", what, items, err)
			}
		}
		if added, err := fresh(t).Put(ctx, nil); err != nil || added != 0 {
			t.Errorf("nothing: %d, %v", added, err)
		}
	})
}

// Put implements buffer.Buffer. Here an item keeps its number only where it is the next one.
func (m *Memory) Put(_ context.Context, whole []buffer.Whole) (added int, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, w := range whole {
		it, k := w.Item, w.Copy
		if it.Key == "" || !buffer.ValidNight(it.Night.State) || !it.Open() && !buffer.ValidOutcome(it.Outcome) || it.Open() != it.SortedAt.IsZero() ||
			k != nil && (k.Item.SortedAt.IsZero() || (k.Back == "") == it.Open()) {
			return 0, buffer.ErrWhole
		}
	}
	for _, w := range whole {
		id, there := m.keys[w.Item.Key]
		if !there {
			it := w.Item
			id = int64(len(m.items) + 1)
			if ref := buffer.Ref(id); it.Ref != ref {
				it.Former, it.Ref = it.Ref, ref
			}
			it.ID = id
			it.KeptUntil, it.Back = time.Time{}, ""
			if w.Copy != nil {
				m.last++
				k := *w.Copy
				k.ID, k.Item.ID, k.Item.Ref, k.Trace = m.last, id, it.Ref, ""
				m.kept = append(m.kept, k)
				if it.Back = k.Back; it.Back == "" {
					it.KeptUntil = k.Until
				}
			}
			m.items = append(m.items, it)
			m.keys[it.Key] = id
			added++
		}
	}
	return added, nil
}
