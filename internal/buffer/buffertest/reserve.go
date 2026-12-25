package buffertest

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/buffer"
)

// runRepeats is the part of the suite about a note that arrives more than once.
func runRepeats(t *testing.T, place func(*testing.T) func() buffer.Buffer) {
	ctx := context.Background()
	keyed := func(title, key string) buffer.Note {
		return buffer.Note{Key: key, Title: title, Why: "it came up", Actor: "claude-code", Session: "sess-a", At: Start}
	}
	fresh := func(t *testing.T) buffer.Buffer {
		b := place(t)()
		t.Cleanup(func() { b.Close() })
		return b
	}
	add := func(t *testing.T, b buffer.Buffer, n buffer.Note) buffer.Item {
		t.Helper()
		it, err := b.Add(ctx, n)
		if err != nil {
			t.Fatalf("add %q: %v", n.Title, err)
		}
		return it
	}
	count := func(t *testing.T, b buffer.Buffer) int {
		t.Helper()
		items, err := b.List(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return len(items)
	}

	t.Run("a note that is repeated stays one item", func(t *testing.T) {
		b := fresh(t)
		first := add(t, b, keyed("Tune the cache size", "k1"))
		kind := "task"
		changed, err := b.Update(ctx, first.ID, buffer.Change{Kind: &kind})
		if err != nil {
			t.Fatal(err)
		}
		// The item comes back as it is now, and nothing of the repeat is written.
		if again := add(t, b, keyed("Another title", "k1")); again != changed {
			t.Errorf("the repeat returns %+v, want the item as it is, %+v", again, changed)
		}
		if other := add(t, b, keyed("Tune the cache size", "k2")); other.ID == first.ID {
			t.Error("another note with the same title was taken for a repeat")
		}
		if n := count(t, b); n != 2 {
			t.Errorf("%d items, want 2", n)
		}
	})

	t.Run("notes without a key are never repeats", func(t *testing.T) {
		b := fresh(t)
		if a, c := add(t, b, keyed("same", "")), add(t, b, keyed("same", "")); a.ID == c.ID {
			t.Errorf("both notes are %s", a.Ref)
		}
	})

	t.Run("a repeat finds an item that was sorted, and one that came back", func(t *testing.T) {
		b := fresh(t)
		it := add(t, b, keyed("Tune the cache size", "k1"))
		sorted, err := b.Sort(ctx, it.ID, buffer.Sorting{Outcome: buffer.Dropped, At: Start, Keep: Start.Add(time.Hour)})
		if err != nil {
			t.Fatal(err)
		}
		if again := add(t, b, keyed("Tune the cache size", "k1")); again != sorted {
			t.Errorf("a repeat after the sort returns %+v, want %+v", again, sorted)
		}
		if n := count(t, b); n != 0 {
			t.Errorf("the repeat put %d items into the buffer", n)
		}
		copies, err := b.Kept(ctx)
		if err != nil || len(copies) != 1 {
			t.Fatalf("copies: %+v, %v", copies, err)
		}
		back, err := b.Restore(ctx, copies[0].ID, "")
		if err != nil {
			t.Fatal(err)
		}
		if again := add(t, b, keyed("Tune the cache size", "k1")); again != back {
			t.Errorf("a repeat after the item came back returns %+v, want %+v", again, back)
		}
	})

	t.Run("a note sent several times at the same moment is one item", func(t *testing.T) {
		open := place(t)
		var wg sync.WaitGroup
		ids := make(chan int64, 8)
		for range 8 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				b := open()
				defer b.Close()
				it, err := b.Add(ctx, keyed("Tune the cache size", "k1"))
				if err != nil {
					t.Errorf("add: %v", err)
				}
				ids <- it.ID
			}()
		}
		wg.Wait()
		close(ids)
		seen := map[int64]bool{}
		for id := range ids {
			seen[id] = true
		}
		b := open()
		defer b.Close()
		if n := count(t, b); len(seen) != 1 || n != 1 {
			t.Errorf("the ids %v and %d items, want one of each", seen, n)
		}
	})
}

// runReserved is the part of the suite about reserving an item. The buffer's own clock says
// when a reservation runs out, so the tests of that wait for a very short one.
func runReserved(t *testing.T, place func(*testing.T) func() buffer.Buffer, add func(*testing.T, buffer.Buffer, string, string) buffer.Item) {
	ctx := context.Background()
	kind := "task"
	fresh := func(t *testing.T) (buffer.Buffer, buffer.Item) {
		b := place(t)()
		t.Cleanup(func() { b.Close() })
		return b, add(t, b, "Tune the cache size", "sess-a")
	}
	reserve := func(t *testing.T, b buffer.Buffer, id int64, holder string, d time.Duration) buffer.Item {
		t.Helper()
		it, err := b.Reserve(ctx, id, holder, d)
		if err != nil {
			t.Fatalf("reserve for %s: %v", holder, err)
		}
		return it
	}
	drop := func(b buffer.Buffer, id int64, holder string) error {
		_, err := b.Sort(ctx, id, buffer.Sorting{Outcome: buffer.Dropped, At: Start, Holder: holder})
		return err
	}
	change := func(b buffer.Buffer, id int64, holder string) error {
		_, err := b.Update(ctx, id, buffer.Change{Kind: &kind, Holder: holder})
		return err
	}
	taken := func(t *testing.T, what string, err error) {
		t.Helper()
		var held *buffer.ReservedError
		if !errors.As(err, &held) {
			t.Fatalf("%s: %v, want a *ReservedError", what, err)
		}
		if left := time.Until(held.Until); left <= 0 || left > time.Minute+time.Second {
			t.Errorf("%s: reserved until %v, which is %v from now; want up to a minute", what, held.Until, left)
		}
	}
	// ranOut waits until a reservation of a millisecond is over.
	ranOut := func() { time.Sleep(20 * time.Millisecond) }

	t.Run("only the holder changes or sorts a reserved item", func(t *testing.T) {
		b, it := fresh(t)
		if got := reserve(t, b, it.ID, "a", time.Minute); got != it {
			t.Errorf("reserve returns %+v, want the item, %+v", got, it)
		}
		_, err := b.Reserve(ctx, it.ID, "b", time.Minute)
		taken(t, "reserve by another", err)
		taken(t, "update by another", change(b, it.ID, "b"))
		taken(t, "update by nobody in particular", change(b, it.ID, ""))
		taken(t, "sort by another", drop(b, it.ID, "b"))
		taken(t, "sort by nobody in particular", drop(b, it.ID, ""))
		if now, err := b.Get(ctx, it.ID); err != nil || now != it {
			t.Errorf("the item was changed: %+v, %v", now, err)
		}
		reserve(t, b, it.ID, "a", time.Minute) // the holder may reserve it again
		if err := change(b, it.ID, "a"); err != nil {
			t.Errorf("update by the holder: %v", err)
		}
		if err := drop(b, it.ID, "a"); err != nil {
			t.Errorf("sort by the holder: %v", err)
		}
	})

	t.Run("a reservation is for one item, and does not hide it", func(t *testing.T) {
		b, it := fresh(t)
		other := add(t, b, "Pin the clock", "sess-a")
		reserve(t, b, it.ID, "a", time.Minute)
		if err := drop(b, other.ID, ""); err != nil {
			t.Errorf("sort of another item: %v", err)
		}
		if items, err := b.List(ctx); err != nil || len(items) != 1 || items[0] != it {
			t.Errorf("list: %+v, %v", items, err)
		}
		if asked, err := b.Ask(ctx, "sess-a", 1, Start); err != nil || len(asked) != 1 {
			t.Errorf("ask: %+v, %v", asked, err)
		}
	})

	t.Run("a released item is free, and only its holder releases it", func(t *testing.T) {
		b, it := fresh(t)
		reserve(t, b, it.ID, "a", time.Minute)
		if err := b.Release(ctx, it.ID, "b"); err != nil {
			t.Errorf("release by another: %v", err)
		}
		taken(t, "sort after another released it", drop(b, it.ID, "b"))
		if err := b.Release(ctx, it.ID, "a"); err != nil {
			t.Fatal(err)
		}
		if err := drop(b, it.ID, ""); err != nil {
			t.Errorf("sort after the release: %v", err)
		}
	})

	t.Run("a reservation that ran out stops nobody, its old holder included", func(t *testing.T) {
		b, it := fresh(t)
		reserve(t, b, it.ID, "a", time.Millisecond)
		ranOut()
		if err := change(b, it.ID, ""); err != nil {
			t.Errorf("update by somebody: %v", err)
		}
		if err := drop(b, it.ID, "a"); err != nil {
			t.Errorf("sort by the old holder: %v", err)
		}
	})

	t.Run("once another holds the item, the old holder is anybody", func(t *testing.T) {
		b, it := fresh(t)
		reserve(t, b, it.ID, "a", time.Millisecond)
		ranOut()
		reserve(t, b, it.ID, "b", time.Minute)
		taken(t, "sort by the old holder", drop(b, it.ID, "a"))
		if err := b.Release(ctx, it.ID, "a"); err != nil {
			t.Errorf("release by the old holder: %v", err)
		}
		taken(t, "sort after the old holder released it", drop(b, it.ID, ""))
	})

	t.Run("sorting ends the reservation, also for an item that comes back", func(t *testing.T) {
		b, it := fresh(t)
		reserve(t, b, it.ID, "a", time.Minute)
		if _, err := b.Sort(ctx, it.ID, buffer.Sorting{Outcome: buffer.Dropped, At: Start, Holder: "a", Keep: Start.Add(time.Hour)}); err != nil {
			t.Fatal(err)
		}
		var sorted *buffer.SortedError
		if _, err := b.Reserve(ctx, it.ID, "b", time.Minute); !errors.As(err, &sorted) || sorted.Item.Outcome != buffer.Dropped {
			t.Errorf("reserve after the sort: %v, want a *SortedError", err)
		}
		copies, err := b.Kept(ctx)
		if err != nil || len(copies) != 1 {
			t.Fatalf("copies: %+v, %v", copies, err)
		}
		if _, err := b.Restore(ctx, copies[0].ID, ""); err != nil {
			t.Fatal(err)
		}
		reserve(t, b, it.ID, "b", time.Minute)
	})

	t.Run("what is not there cannot be reserved", func(t *testing.T) {
		empty := place(t)()
		defer empty.Close()
		b, it := fresh(t)
		for what, try := range map[string]struct {
			b  buffer.Buffer
			id int64
		}{"no buffer": {empty, 1}, "no item": {b, it.ID + 1}} {
			if _, err := try.b.Reserve(ctx, try.id, "a", time.Minute); !errors.Is(err, buffer.ErrNotFound) {
				t.Errorf("%s: reserve: %v, want ErrNotFound", what, err)
			}
			if err := try.b.Release(ctx, try.id, "a"); err != nil {
				t.Errorf("%s: release: %v", what, err)
			}
		}
		if _, err := b.Reserve(ctx, it.ID, "", time.Minute); !errors.Is(err, buffer.ErrHolder) {
			t.Errorf("reserve without a holder: %v, want ErrHolder", err)
		}
	})

	t.Run("of many who reserve an item at the same moment, one gets it", func(t *testing.T) {
		open := place(t)
		first := open()
		it := add(t, first, "Tune the cache size", "sess-a")
		first.Close()
		var wg sync.WaitGroup
		errs := make(chan error, 8)
		for _, holder := range []string{"a", "b", "c", "d", "e", "f", "g", "h"} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				b := open()
				defer b.Close()
				_, err := b.Reserve(ctx, it.ID, holder, time.Minute)
				errs <- err
			}()
		}
		wg.Wait()
		close(errs)
		got := 0
		for err := range errs {
			if err == nil {
				got++
				continue
			}
			taken(t, "reserve at the same moment", err)
		}
		if got != 1 {
			t.Errorf("%d holders got the item, want 1", got)
		}
	})
}
