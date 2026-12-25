package buffertest

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/buffer"
)

// runOrigin is the part of the suite about where a note came from, the keys of items, and Find.
func runOrigin(t *testing.T, fresh func(t *testing.T) buffer.Buffer) {
	ctx := context.Background()
	from := buffer.Origin{
		Branch: "fix/login", Commit: "3f2a1bc9d8e7f6a5b4c3d2e1f0a9b8c7d6e5f4a3",
		Files:   buffer.MakeFiles([]string{"internal/login/form.go:42", "docs/größe.md"}),
		Session: "sess-old", At: Start.Add(-48 * time.Hour), Lines: "said: the cookie is dropped\n42  return nil",
	}
	add := func(t *testing.T, b buffer.Buffer, title string, o buffer.Origin, at time.Time) buffer.Item {
		t.Helper()
		it, err := b.Add(ctx, buffer.Note{Title: title, Why: "x", Actor: "a", Session: "s", At: at, Origin: o})
		if err != nil {
			t.Fatal(err)
		}
		return it
	}

	t.Run("where a note came from outlives the sort, but for the lines", func(t *testing.T) {
		b := fresh(t)
		it := add(t, b, "one", from, Start)
		if it.Origin != from {
			t.Fatalf("noted: %+v, want %+v", it.Origin, from)
		}
		bare := from
		bare.Lines = ""
		got, err := b.Sort(ctx, it.ID, buffer.Sorting{Outcome: buffer.Dropped, At: Start, Keep: Start.Add(time.Hour)})
		if err != nil || got.Origin != bare {
			t.Errorf("sorted: %+v, %v; want %+v", got.Origin, err, bare)
		}
		copies, err := b.Kept(ctx)
		if err != nil || len(copies) != 1 || copies[0].Item.Origin != from {
			t.Fatalf("the copy: %+v, %v", copies, err)
		}
		if got, err = b.Restore(ctx, copies[0].ID, "gone"); err != nil || got.Origin != from {
			t.Errorf("brought back: %+v, %v", got.Origin, err)
		}
		if copies, _ = b.Kept(ctx); len(copies) != 1 || copies[0].Item.Origin != bare {
			t.Errorf("what is left of the copy: %+v", copies)
		}
	})

	t.Run("a locked note stands beside open ones, and its text leaves with the sort", func(t *testing.T) {
		b := fresh(t)
		add(t, b, "open", buffer.Origin{}, Start)
		it, err := b.Add(ctx, buffer.Note{Title: "Locked note", Actor: "a", Session: "s", At: Start, Sealed: "v1:abc"})
		if err != nil || !it.Locked() || it.Sealed != "v1:abc" {
			t.Fatalf("%+v, %v", it, err)
		}
		if items, _ := b.List(ctx); len(items) != 2 || items[0].Locked() || !items[1].Locked() {
			t.Errorf("the list: %+v", items)
		}
		if it, err = b.Sort(ctx, it.ID, buffer.Sorting{Outcome: buffer.Dropped, At: Start, Keep: Start.Add(time.Hour)}); err != nil || it.Sealed != "" {
			t.Errorf("sorted: %+v, %v", it, err)
		}
		copies, _ := b.Kept(ctx)
		if len(copies) != 1 || copies[0].Item.Sealed != "v1:abc" {
			t.Fatalf("the copy: %+v", copies)
		}
		if it, err = b.Restore(ctx, copies[0].ID, ""); err != nil || it.Sealed != "v1:abc" {
			t.Errorf("brought back: %+v, %v", it, err)
		}
	})

	t.Run("every item has a key of its own, which outlives the text", func(t *testing.T) {
		b := fresh(t)
		one, two := add(t, b, "one", buffer.Origin{}, Start), add(t, b, "one", buffer.Origin{}, Start)
		if one.Key == "" || one.Key == two.Key {
			t.Errorf("the keys %q and %q", one.Key, two.Key)
		}
		three, err := b.Add(ctx, buffer.Note{Key: "k3", Former: "B-1", Title: "three", Actor: "a", Session: "s", At: Start})
		if err != nil || three.Key != "k3" || three.Former != "B-1" {
			t.Errorf("%+v, %v", three, err)
		}
		if got, err := b.Sort(ctx, three.ID, buffer.Sorting{Outcome: buffer.Done, At: Start}); err != nil || got.Key != "k3" || got.Former != "B-1" {
			t.Errorf("sorted: %+v, %v", got, err)
		}
	})

	t.Run("an answer says when it arrived", func(t *testing.T) {
		b := fresh(t)
		it := add(t, b, "one", buffer.Origin{}, Start)
		kind, yes := "task", "yes"
		if it, _ = b.Update(ctx, it.ID, buffer.Change{Kind: &kind}); !it.AnsweredAt.IsZero() {
			t.Errorf("a kind is no answer: %v", it.AnsweredAt)
		}
		if it, _ = b.Update(ctx, it.ID, buffer.Change{Answer: &yes}); time.Since(it.AnsweredAt).Abs() > time.Minute {
			t.Errorf("answered at %v", it.AnsweredAt)
		}
	})

	t.Run("find looks at open and sorted items, by branch and by time", func(t *testing.T) {
		b := fresh(t)
		if _, err := b.Find(ctx, buffer.Filter{Limit: 3}); !errors.Is(err, buffer.ErrFilter) {
			t.Errorf("without a limit to go by: %v, want ErrFilter", err)
		}
		if items, err := b.Find(ctx, buffer.Filter{Branch: "fix/login"}); err != nil || len(items) != 0 {
			t.Errorf("in an empty buffer: %v, %v", items, err)
		}
		day := 24 * time.Hour
		add(t, b, "1 old, open", from, Start)
		add(t, b, "2 old, sorted late", buffer.Origin{Branch: "main"}, Start)
		add(t, b, "3 new", from, Start.Add(5*day))
		if _, err := b.Sort(ctx, 2, buffer.Sorting{Outcome: buffer.Sent, Pointer: "x", At: Start.Add(4 * day)}); err != nil {
			t.Fatal(err)
		}
		if _, err := b.Sort(ctx, 1, buffer.Sorting{Outcome: buffer.Sent, Pointer: "y", At: Start.Add(day)}); err != nil {
			t.Fatal(err)
		}
		for _, one := range []struct {
			f    buffer.Filter
			want []int64
		}{
			{buffer.Filter{Branch: "fix/login"}, []int64{1, 3}},
			{buffer.Filter{Branch: "fix/login", Limit: 1}, []int64{1}},
			{buffer.Filter{Branch: "fix/login", After: 1}, []int64{3}},
			{buffer.Filter{Since: Start.Add(4 * day)}, []int64{2, 3}},
			{buffer.Filter{Since: Start.Add(4 * day), Branch: "main"}, []int64{2}},
			{buffer.Filter{Since: Start, Limit: -1}, []int64{1, 2, 3}},
			{buffer.Filter{Branch: "fix"}, nil},
		} {
			items, err := b.Find(ctx, one.f)
			var ids []int64
			for _, it := range items {
				ids = append(ids, it.ID)
			}
			if err != nil || len(ids) != len(one.want) {
				t.Errorf("%+v finds %v, %v; want %v", one.f, ids, err, one.want)
				continue
			}
			for i := range ids {
				if ids[i] != one.want[i] {
					t.Errorf("%+v finds %v, want %v", one.f, ids, one.want)
				}
			}
		}
	})
}
