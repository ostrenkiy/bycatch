package inbox

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/buffer"
)

// Notes of a repository that nobody has let in wait, are counted, and go in later in their order.
func TestNotesWaitUntilTheRepositoryIsLetIn(t *testing.T) {
	ctx, dir := context.Background(), HeldDir(t.TempDir(), "/src/site/.git")
	why := api.Errorf(api.CodeRefused, "nobody has let this repository in")
	box := Held(dir, why)
	for i, title := range []string{"first", "second", "third"} {
		_, err := box.Add(ctx, note(title, "s-1"))
		var held *HeldError
		if !errors.As(err, &held) || held.Held != i+1 || !errors.Is(err, why) {
			t.Fatalf("note %d: %v", i+1, err)
		}
	}
	if _, err := box.List(ctx); err == nil {
		t.Error("the inbox was read without a yes")
	}
	if n := HeldNotes(dir); n != 3 {
		t.Fatalf("%d notes wait, want 3", n)
	}

	to := buffer.Open(filepath.Join(t.TempDir(), "inbox.db"))
	defer to.Close()
	if n, err := Release(ctx, dir, to); err != nil || n != 3 {
		t.Fatalf("Release: %d, %v", n, err)
	}
	if n, err := Release(ctx, dir, to); err != nil || n != 0 || HeldNotes(dir) != 0 {
		t.Errorf("a second Release: %d, %v, %d left", n, err, HeldNotes(dir))
	}
	items, err := to.List(ctx)
	if err != nil || len(items) != 3 || items[0].Title != "first" || items[2].Title != "third" {
		t.Errorf("the inbox holds %+v (%v)", items, err)
	}
}

// An inbox that refuses keeps the notes where they are.
func TestNotesStayWhereTheyWaitWhenTheInboxRefuses(t *testing.T) {
	ctx, dir := context.Background(), HeldDir(t.TempDir(), "/src/site/.git")
	why := api.Errorf(api.CodeRefused, "no")
	if _, err := Held(dir, why).Add(ctx, note("first", "s-1")); err == nil {
		t.Fatal("no error")
	}
	if n, err := Release(ctx, dir, New(refusal{why})); err == nil || n != 0 || HeldNotes(dir) != 1 {
		t.Errorf("Release: %d, %v, %d left", n, err, HeldNotes(dir))
	}
}
