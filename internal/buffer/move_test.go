package buffer_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/buffer"
)

// More items than one page of Find, into a buffer that has some: only the numbers that are taken
// change.
func TestMoveKeepsEveryNumberThatIsFree(t *testing.T) {
	from, to := buffer.Open(newPath(t)), buffer.Open(newPath(t))
	defer from.Close()
	defer to.Close()
	note := func(b buffer.Buffer, title string) {
		if _, err := b.Add(t.Context(), buffer.Note{Title: title, Actor: "a", Session: "s", At: time.Unix(1.8e9, 0)}); err != nil {
			t.Fatal(err)
		}
	}
	const many, mine = buffer.FindMost + 30, 3
	for i := 1; i <= many; i++ {
		note(from, fmt.Sprint(i))
	}
	for range mine {
		note(to, "mine")
	}
	for round, want := range []int{many, 0} {
		all, err := buffer.All(t.Context(), from)
		if err != nil || len(all) != many {
			t.Fatalf("%d items, %v", len(all), err)
		}
		if added, err := buffer.PutAll(t.Context(), all, to); err != nil || added != want {
			t.Fatalf("round %d: %d added, %v", round, added, err)
		}
	}
	items, err := to.List(t.Context())
	if err != nil || len(items) != many+mine {
		t.Fatalf("%d items, %v", len(items), err)
	}
	for _, it := range items {
		switch {
		case it.ID <= mine:
			if it.Title != "mine" {
				t.Errorf("%s: %q", it.Ref, it.Title)
			}
		case it.ID <= many:
			if it.Title != fmt.Sprint(it.ID) || it.Former != "" {
				t.Errorf("%s: %q, former %q", it.Ref, it.Title, it.Former)
			}
		default:
			if it.Former != "B-"+it.Title {
				t.Errorf("%s: %q, former %q", it.Ref, it.Title, it.Former)
			}
		}
	}
}
