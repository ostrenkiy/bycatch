package loop

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/rules"
)

// Issue 38: what a change says for an item that went home, by the address alone.
func TestAnItemSaysHowItsChangeNamesIt(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	l := w.agent()
	if err := os.WriteFile(filepath.Join(w.rules.Root, "TODO.md"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	place := func(kind, where string) Result {
		t.Helper()
		res, err := l.Placed(ctx, w.note(l, "Something to do", kind).ID, where, SendArgs{Owner: "ana", DoneWhen: "it is done"})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	res := place("task", "https://linear.app/acme/issue/ENG-12/something")
	if res.Link == nil || res.Link.Change != "Fixes ENG-12" || !res.Link.Itself {
		t.Errorf("a task in a tracker: %+v", res.Link)
	}
	// Shown again later, it says the same.
	if it, err := l.Show(ctx, res.Item.ID); err != nil || l.Link(it) == nil || *l.Link(it) != *res.Link {
		t.Errorf("shown: %+v, %v", l.Link(it), err)
	}
	if res = place("task", "TODO.md"); res.Link == nil || res.Link.Change != "" {
		t.Errorf("a task in a file: %+v", res.Link)
	}
	if res = place("rule", "TODO.md"); res.Link != nil {
		t.Errorf("a rule in a file ends with no change: %+v", res.Link)
	}
	w.rules.Details = rules.DetailsQuiet
	d, err := l.PlacedDetail(ctx, w.note(l, "Small").ID, "https://linear.app/acme/issue/ENG-12")
	if err != nil || d.Link != nil || l.Link(d.Item) != nil {
		t.Errorf("a detail: %+v, %v", d.Link, err)
	}
	if it := w.held(w.note(l, "Still here", "task").ID); l.Link(it) != nil {
		t.Error("an item in the buffer has a link")
	}
	w.rules.Changes = rules.ChangesOff
	if res = place("task", "https://linear.app/acme/issue/ENG-13"); res.Link != nil {
		t.Errorf("switched off: %+v", res.Link)
	}
}
