package buffertest

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/buffer"
)

// runNight is the part of the suite about the night shift.
func runNight(t *testing.T, fresh func(t *testing.T) buffer.Buffer) {
	ctx := context.Background()
	let := buffer.Night{State: buffer.NightLet, By: "ana", At: Start}
	noted := func(t *testing.T, b buffer.Buffer) buffer.Item {
		t.Helper()
		it, err := b.Add(ctx, buffer.Note{Title: "one", Why: "x", DoneWhen: "it runs", Actor: "a", Session: "s", At: Start})
		if err != nil || it.Night != (buffer.Night{}) {
			t.Fatalf("%+v, %v", it, err)
		}
		if it, err = b.Update(ctx, it.ID, buffer.Change{Night: &let}); err != nil || it.Night != let {
			t.Fatalf("let: %+v, %v", it.Night, err)
		}
		return it
	}

	t.Run("the night shift is kept with the item, and leaves with the sort", func(t *testing.T) {
		b := fresh(t)
		it := noted(t, b)
		draft := buffer.Night{State: buffer.NightDraft, By: "ana", At: Start.Add(time.Hour), Note: "https://example.com/1"}
		if it, err := b.Update(ctx, it.ID, buffer.Change{Night: &draft}); err != nil || it.Night != draft {
			t.Errorf("draft: %+v, %v", it.Night, err)
		}
		same := "it runs twice"
		if it, err := b.Update(ctx, it.ID, buffer.Change{DoneWhen: &same}); err != nil || it.Night != draft {
			t.Errorf("a draft went with another done-when: %+v, %v", it.Night, err)
		}
		it, err := b.Sort(ctx, it.ID, buffer.Sorting{Outcome: buffer.Done, At: Start, Keep: Start.Add(time.Hour)})
		if err != nil || it.Night != (buffer.Night{}) {
			t.Errorf("sorted: %+v, %v", it.Night, err)
		}
		copies, _ := b.Kept(ctx)
		if len(copies) != 1 {
			t.Fatalf("%d copies", len(copies))
		}
		if it, err = b.Restore(ctx, copies[0].ID, "gone"); err != nil || it.Night != (buffer.Night{}) {
			t.Errorf("brought back: %+v, %v", it.Night, err)
		}
	})

	t.Run("a yes for the night is to the item as it was", func(t *testing.T) {
		b := fresh(t)
		it := noted(t, b)
		same, other, owner := "it runs", "all of it is deleted", "ben"
		for _, ch := range []buffer.Change{{Owner: &owner}, {DoneWhen: &same}} {
			if it, err := b.Update(ctx, it.ID, ch); err != nil || it.Night != let {
				t.Errorf("%+v: %+v, %v", ch, it.Night, err)
			}
		}
		if it, err := b.Update(ctx, it.ID, buffer.Change{DoneWhen: &other}); err != nil || it.Night != (buffer.Night{}) {
			t.Errorf("another done-when: %+v, %v", it.Night, err)
		}
		// Whoever answers later may have said "no, leave it".
		it, no := noted(t, b), "no, leave it"
		if it, err := b.Update(ctx, it.ID, buffer.Change{Answer: &no}); err != nil || it.Night != (buffer.Night{}) {
			t.Errorf("an answer: %+v, %v", it.Night, err)
		}
	})

	t.Run("a state that is none is refused", func(t *testing.T) {
		b := fresh(t)
		it := noted(t, b)
		if _, err := b.Update(ctx, it.ID, buffer.Change{Night: &buffer.Night{State: "merged"}}); err == nil {
			t.Error("it was taken")
		}
		if it, err := b.Update(ctx, it.ID, buffer.Change{Night: &buffer.Night{}}); err != nil || it.Night != (buffer.Night{}) {
			t.Errorf("taken back: %+v, %v", it.Night, err)
		}
	})

	t.Run("whoever holds the item is the only one to take it", func(t *testing.T) {
		b := fresh(t)
		it := noted(t, b)
		if _, err := b.Reserve(ctx, it.ID, "one", time.Minute); err != nil {
			t.Fatal(err)
		}
		taken := buffer.Night{State: buffer.NightTaken, By: "ana", At: Start}
		var held *buffer.ReservedError
		if _, err := b.Update(ctx, it.ID, buffer.Change{Night: &taken, Holder: "two"}); !errors.As(err, &held) {
			t.Errorf("another run: %v", err)
		}
		if it, err := b.Update(ctx, it.ID, buffer.Change{Night: &taken, Holder: "one"}); err != nil || it.Night != taken {
			t.Errorf("its holder: %+v, %v", it.Night, err)
		}
	})
}
