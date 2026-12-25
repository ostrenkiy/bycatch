package buffertest

import (
	"context"
	"errors"
	"slices"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/buffer"
)

// runKept is the part of the suite about the copies of sorted items.
func runKept(t *testing.T, fresh func(*testing.T) buffer.Buffer, add func(*testing.T, buffer.Buffer, string, string) buffer.Item) {
	ctx := context.Background()
	str := func(s string) *string { return &s }
	until := Start.Add(14 * 24 * time.Hour)
	copies := func(t *testing.T, b buffer.Buffer) []buffer.Kept {
		t.Helper()
		out, err := b.Kept(ctx)
		if err != nil {
			t.Fatalf("kept: %v", err)
		}
		return out
	}
	// sorted is an item with every part of its text, sorted with a copy kept.
	sorted := func(t *testing.T, b buffer.Buffer) (was, now buffer.Item) {
		t.Helper()
		it := add(t, b, "Keep v1 until March", "sess-a")
		was, err := b.Update(ctx, it.ID, buffer.Change{Kind: str("decision"), Owner: str("ana"), DoneWhen: str("March is over"),
			To: str("docs/v1.md"), Answer: str("yes"), Failure: str("no answer"), FailedAt: Start})
		if err != nil {
			t.Fatal(err)
		}
		now, err = b.Sort(ctx, it.ID, buffer.Sorting{Outcome: buffer.Sent, Pointer: "docs/v1.md:3", At: Start.Add(time.Hour), Keep: until, Trace: "a trace"})
		if err != nil {
			t.Fatal(err)
		}
		return was, now
	}

	t.Run("a sort keeps a copy only where it says so", func(t *testing.T) {
		b := fresh(t)
		it := add(t, b, "Tune the cache size", "sess-a")
		if got, err := b.Sort(ctx, it.ID, buffer.Sorting{Outcome: buffer.Dropped, At: Start}); err != nil || !got.KeptUntil.IsZero() {
			t.Errorf("sorted without a copy: %+v, %v", got, err)
		}
		if got := copies(t, b); len(got) != 0 {
			t.Errorf("copies: %+v", got)
		}
		was, now := sorted(t, b)
		if now.Open() || now.Title != "" || now.Why != "" || now.DoneWhen != "" || now.To != "" || now.Answer != "" || !now.KeptUntil.Equal(until) || now.Back != "" {
			t.Errorf("an item whose text is kept is sorted like any other, and says until when: %+v", now)
		}
		if again, err := b.Get(ctx, now.ID); err != nil || again != now {
			t.Errorf("get: %+v, %v; want %+v", again, err, now)
		}
		got := copies(t, b)
		if len(got) != 1 {
			t.Fatalf("copies: %+v", got)
		}
		want := was
		want.Failure, want.FailedAt = "", time.Time{}
		want.Outcome, want.Pointer, want.SortedAt = buffer.Sent, "docs/v1.md:3", Start.Add(time.Hour)
		if k := got[0]; k.Item != want || k.Trace != "a trace" || !k.Until.Equal(until) || !k.Missed.IsZero() || k.Back != "" || k.ID == 0 {
			t.Errorf("the copy is %+v\nwant the item %+v", k, want)
		}
	})

	t.Run("erasing a copy leaves the item", func(t *testing.T) {
		b := fresh(t)
		_, now := sorted(t, b)
		k := copies(t, b)[0]
		if err := b.Erase(ctx, k.ID); err != nil {
			t.Fatal(err)
		}
		now.KeptUntil = time.Time{}
		if got, err := b.Get(ctx, now.ID); err != nil || got != now {
			t.Errorf("the item: %+v, %v; want %+v", got, err, now)
		}
		if got := copies(t, b); len(got) != 0 {
			t.Errorf("copies: %+v", got)
		}
		if err := b.Erase(ctx, k.ID); !errors.Is(err, buffer.ErrNotKept) {
			t.Errorf("erased twice: %v, want ErrNotKept", err)
		}
		if _, err := b.Restore(ctx, k.ID, ""); !errors.Is(err, buffer.ErrNotKept) {
			t.Errorf("restored after it was erased: %v, want ErrNotKept", err)
		}
	})

	t.Run("a copy that is restored is the item again, under its id", func(t *testing.T) {
		b := fresh(t)
		was, _ := sorted(t, b)
		was.Failure, was.FailedAt = "", time.Time{}
		got, err := b.Restore(ctx, copies(t, b)[0].ID, "")
		if err != nil || got != was {
			t.Fatalf("restored: %+v, %v; want %+v", got, err, was)
		}
		if list, err := b.List(ctx); err != nil || len(list) != 1 || list[0] != was {
			t.Errorf("the list: %+v, %v", list, err)
		}
		if got := copies(t, b); len(got) != 0 {
			t.Errorf("copies: %+v", got)
		}
	})

	t.Run("an item that comes back says why until it is sorted again", func(t *testing.T) {
		b := fresh(t)
		was, now := sorted(t, b)
		k := copies(t, b)[0]
		was.Failure, was.FailedAt, was.Back = "", time.Time{}, "it is not there any more"
		if got, err := b.Restore(ctx, k.ID, was.Back); err != nil || got != was {
			t.Fatalf("restored: %+v, %v; want %+v", got, err, was)
		}
		left := copies(t, b)
		if len(left) != 1 || left[0].Back != was.Back || left[0].Trace != "a trace" || left[0].Item.Title != "" || left[0].Item.Pointer != "docs/v1.md:3" ||
			left[0].Item.Outcome != buffer.Sent || !left[0].Item.SortedAt.Equal(now.SortedAt) {
			t.Errorf("what is left of the copy: %+v", left)
		}
		if _, err := b.Restore(ctx, k.ID, "again"); !errors.Is(err, buffer.ErrNotKept) {
			t.Errorf("restored twice: %v, want ErrNotKept", err)
		}
		if err := b.Missed(ctx, k.ID, Start); !errors.Is(err, buffer.ErrNotKept) {
			t.Errorf("missed after it came back: %v, want ErrNotKept", err)
		}
		got, err := b.Sort(ctx, was.ID, buffer.Sorting{Outcome: buffer.Done, At: Start})
		if err != nil || got.Back != "" || !got.KeptUntil.IsZero() {
			t.Errorf("sorted again: %+v, %v", got, err)
		}
		if got := copies(t, b); len(got) != 0 {
			t.Errorf("copies after the second sort: %+v", got)
		}
	})

	t.Run("a sort that nobody asked for leaves what waits for a person", func(t *testing.T) {
		b := fresh(t)
		it := add(t, b, "Keep v1?", "sess-a")
		waits := true
		was, err := b.Update(ctx, it.ID, buffer.Change{Waits: &waits})
		if err != nil {
			t.Fatal(err)
		}
		s := buffer.Sorting{Outcome: buffer.Sent, At: Start, NotWaiting: true, Keep: until}
		if _, err := b.Sort(ctx, it.ID, s); !errors.Is(err, buffer.ErrWaits) {
			t.Errorf("sorted: %v, want ErrWaits", err)
		}
		if got, err := b.Get(ctx, it.ID); err != nil || got != was || len(copies(t, b)) != 0 {
			t.Errorf("the item: %+v, %v", got, err)
		}
		waits = false
		if _, err := b.Update(ctx, it.ID, buffer.Change{Waits: &waits}); err != nil {
			t.Fatal(err)
		}
		if got, err := b.Sort(ctx, it.ID, s); err != nil || got.Open() {
			t.Errorf("an item that does not wait: %+v, %v", got, err)
		}
	})

	t.Run("a copy remembers when its item was missed", func(t *testing.T) {
		b := fresh(t)
		sorted(t, b)
		k := copies(t, b)[0]
		at := Start.Add(3 * time.Hour)
		if err := b.Missed(ctx, k.ID, at); err != nil {
			t.Fatal(err)
		}
		if got := copies(t, b)[0]; !got.Missed.Equal(at) {
			t.Errorf("missed at %v, want %v", got.Missed, at)
		}
		if err := b.Missed(ctx, k.ID, time.Time{}); err != nil {
			t.Fatal(err)
		}
		if got := copies(t, b)[0]; !got.Missed.IsZero() {
			t.Errorf("found again, and missed at %v", got.Missed)
		}
	})

	t.Run("the id of an earlier copy does nothing to a later one", func(t *testing.T) {
		b := fresh(t)
		was, _ := sorted(t, b)
		old := copies(t, b)[0]
		if _, err := b.Restore(ctx, old.ID, ""); err != nil {
			t.Fatal(err)
		}
		if _, err := b.Sort(ctx, was.ID, buffer.Sorting{Outcome: buffer.Dropped, At: Start, Keep: until}); err != nil {
			t.Fatal(err)
		}
		if err := b.Erase(ctx, old.ID); !errors.Is(err, buffer.ErrNotKept) {
			t.Errorf("erase by the old id: %v, want ErrNotKept", err)
		}
		if _, err := b.Restore(ctx, old.ID, "x"); !errors.Is(err, buffer.ErrNotKept) {
			t.Errorf("restore by the old id: %v, want ErrNotKept", err)
		}
		if got := copies(t, b); len(got) != 1 || got[0].Item.Title != was.Title || got[0].ID == old.ID {
			t.Errorf("the later copy: %+v", got)
		}
	})

	t.Run("of many that restore one copy, one does", func(t *testing.T) {
		b := fresh(t)
		sorted(t, b)
		k := copies(t, b)[0]
		var wg sync.WaitGroup
		errs := make([]error, 8)
		for i := range errs {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, errs[i] = b.Restore(ctx, k.ID, "gone")
			}()
		}
		wg.Wait()
		done := 0
		for _, err := range errs {
			if err == nil {
				done++
			} else if !errors.Is(err, buffer.ErrNotKept) {
				t.Errorf("restore: %v", err)
			}
		}
		if done != 1 {
			t.Errorf("%d restored it, want one", done)
		}
	})
}

// copyAt finds a copy whose text is still its own.
func (m *Memory) copyAt(id int64) (int, error) {
	i := slices.IndexFunc(m.kept, func(k buffer.Kept) bool { return k.ID == id && k.Back == "" })
	if i < 0 {
		return 0, buffer.ErrNotKept
	}
	return i, nil
}

// Kept implements buffer.Buffer.
func (m *Memory) Kept(context.Context) ([]buffer.Kept, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := slices.Clone(m.kept)
	for i := range out {
		// The parts that a change of the item can reach are the item's.
		it := m.items[out[i].Item.ID-1]
		k := &out[i].Item
		k.Kind, k.Waits, k.Owner, k.AskedAt = it.Kind, it.Waits, it.Owner, it.AskedAt
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Item.ID < out[j].Item.ID })
	return out, nil
}

// Missed implements buffer.Buffer.
func (m *Memory) Missed(_ context.Context, copy int64, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	i, err := m.copyAt(copy)
	if err == nil {
		m.kept[i].Missed = second(at)
	}
	return err
}

// Restore implements buffer.Buffer.
func (m *Memory) Restore(_ context.Context, copy int64, back string) (buffer.Item, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	i, err := m.copyAt(copy)
	if err != nil {
		return buffer.Item{}, err
	}
	k := &m.kept[i]
	it := &m.items[k.Item.ID-1]
	it.Title, it.Why, it.DoneWhen, it.To, it.Answer = k.Item.Title, k.Item.Why, k.Item.DoneWhen, k.Item.To, k.Item.Answer
	it.Origin.Lines, it.Sealed = k.Item.Origin.Lines, k.Item.Sealed
	it.Outcome, it.Pointer, it.SortedAt, it.FailedAt = "", "", time.Time{}, time.Time{}
	it.KeptUntil, it.Back = time.Time{}, back
	k.Back = back
	k.Item.Title, k.Item.Why, k.Item.DoneWhen, k.Item.To, k.Item.Answer = "", "", "", "", ""
	k.Item.Origin.Lines, k.Item.Sealed = "", ""
	restored := *it
	if back == "" {
		m.kept = slices.Delete(m.kept, i, i+1)
	}
	return restored, nil
}

// Erase implements buffer.Buffer.
func (m *Memory) Erase(_ context.Context, copy int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	i := slices.IndexFunc(m.kept, func(k buffer.Kept) bool { return k.ID == copy })
	if i < 0 {
		return buffer.ErrNotKept
	}
	id := m.kept[i].Item.ID
	m.kept = slices.Delete(m.kept, i, i+1)
	m.items[id-1].KeptUntil, m.items[id-1].Back = time.Time{}, ""
	return nil
}
