package loop

import (
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/buffer"
)

func TestSameKeepsEveryDetailInTheOlderOne(t *testing.T) {
	w := newWorld(t)
	note := func(title, why, kind string) int64 {
		e, err := w.agent().Note(ctx, NoteArgs{Title: title, Why: why, Kind: kind})
		if err != nil {
			t.Fatal(err)
		}
		return e.ID
	}
	older := note("The export loses a row", "seen on Monday", "")
	first := w.now
	w.now = w.now.Add(48 * time.Hour)
	e, err := w.agent().Note(ctx, NoteArgs{Title: "Last line missing", Why: "only with 1,000 rows", DoneWhen: "1,000 rows come out"})
	if err != nil {
		t.Fatal(err)
	}
	r, err := w.agent().Same(ctx, e.ID, older)
	if err != nil || !strings.HasPrefix(r.Item.Pointer, same) || r.Joined == nil {
		t.Fatalf("%+v, %v", r, err)
	}
	got, err := w.agent().Show(ctx, older)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"seen on Monday\n", "Last line missing", "only with 1,000 rows", "1,000 rows come out"} {
		if !strings.Contains(got.Why, want) {
			t.Errorf("the older one lacks %q: %s", want, got.Why)
		}
	}
	if !got.NotedAt.After(first) || got.Title != "The export loses a row" {
		t.Errorf("it does not count as noted now: %+v", got)
	}
	if r, err := w.agent().Same(ctx, e.ID, older); err != nil || !r.Already {
		t.Errorf("a repeat: %+v, %v", r, err)
	}
	if again, _ := w.agent().Show(ctx, older); again.Why != got.Why {
		t.Errorf("a repeat says it twice: %s", again.Why)
	}
	if back, err := w.agent().Undo(ctx, e.ID); err != nil || !back.Item.Open() {
		t.Errorf("taken back: %+v, %v", back, err)
	}

	_, err = w.agent().Same(ctx, older, older)
	fails(t, err, api.CodeUsage, "same item twice")
	q := note("Which price?", "two are used", "question")
	_, err = w.agent().Same(ctx, q, older)
	fails(t, err, api.CodeRefused, "waits for a person", "--answer")

	yes := "ana"
	if _, err := w.agent().Buffer.Update(ctx, older, buffer.Change{Approved: &yes}); err != nil {
		t.Fatal(err)
	}
	n := note("The export again", "it lost one", "")
	_, err = w.agent().Same(ctx, n, older)
	fails(t, err, api.CodeRefused, "ana said yes to it as it is", "by itself")

	long := note("Long", strings.Repeat("щ", MaxWhy), "")
	_, err = w.agent().Same(ctx, n, long)
	fails(t, err, api.CodeRefused, "has no room", "keep both")
	if it, _ := w.agent().Show(ctx, n); !it.Open() {
		t.Error("a note that could not be joined is gone")
	}
	if _, err := w.agent().Drop(ctx, long); err != nil {
		t.Fatal(err)
	}
	_, err = w.agent().Same(ctx, n, long)
	fails(t, err, api.CodeConflict, "left the buffer before", "--drop")
}

func TestBeforeIsAboutTheSameFile(t *testing.T) {
	about := func(id int64, title string, files ...string) buffer.Item {
		return buffer.Item{ID: id, Ref: buffer.Ref(id), Title: title, Origin: buffer.Origin{Files: buffer.MakeFiles(files)}}
	}
	items := []buffer.Item{
		about(1, "Invoice mail hides a failed delivery", "mail.py:12"),
		about(2, "Type hints", "mail.py"),
		about(7, "Type hints", "mail.py"),
		about(3, "Invoice mail hides a failed delivery", "form.py"),
		about(4, "Move everything", "mail.py", "a.py", "b.py"),
		about(5, "Old line", "CHANGELOG.md"),
		about(6, "Say what an invoice delivery is", "CHANGELOG.md"),
	}
	refs := func(it buffer.Item) string {
		var out []string
		for _, b := range Before(items, it) {
			out = append(out, b.Ref)
		}
		return strings.Join(out, " ")
	}
	if got := refs(about(9, "Invoice delivery fails unseen", "mail.py:3")); got != "B-1 B-7" {
		t.Errorf("got %s", got)
	}
	if got := refs(about(9, "Invoice delivery fails unseen", "CHANGELOG.md")); got != "B-6" {
		t.Errorf("a file that every change touches: got %s", got)
	}
	if got := refs(about(1, "Errors of the mail", "form.py")); got != "B-3" {
		t.Errorf("got %s", got)
	}
}
