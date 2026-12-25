package markdown

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/home"
)

// What Bycatch writes it can read back, in one file and in a folder: the reason, when it is done, and
// the day. The line with the owner is no part of what is written about the item.
func TestTellReadsBackWhatWasSent(t *testing.T) {
	it := home.Item{Kind: "task", Title: "Pay the bill", Why: "It is due on Monday.\nBo asked.", DoneWhen: "it is paid", NeedsDoneWhen: true, Owner: "ana", Noticed: "Noticed 2026-12-21 on branch `fix/login` (1a2b3c4), in `a/form.go:4`",
		Date: time.Date(2026, 9, 2, 0, 0, 0, 0, time.UTC)}
	for _, place := range []string{"docs/tasks.md", "docs/tasks/"} {
		h := &Home{Root: t.TempDir(), Path: place}
		if got, _, err := h.Tell(ctx); err != nil || len(got) != 0 {
			t.Errorf("%s: before anything is there: %+v, %v", place, got, err)
		}
		p, err := h.Send(ctx, it)
		if err != nil {
			t.Fatal(err)
		}
		got, notes, err := h.Tell(ctx)
		if err != nil || len(got) != 1 || len(notes) != 1 {
			t.Fatalf("%s: %+v, %q, %v", place, got, notes, err)
		}
		g := got[0]
		if g.Title != it.Title || g.Pointer != p || !g.Created.Equal(it.Date) || !g.Updated.IsZero() {
			t.Errorf("%s: %+v", place, g)
		}
		if text := strings.Join(strings.Fields(g.Text), " "); text != "It is due on Monday. Bo asked. Done when: it is paid" {
			t.Errorf("%s: the text is %q", place, text)
		}
		if n, err := h.Unread(ctx); n != 0 || err != nil {
			t.Errorf("%s: %d lines unread, %v", place, n, err)
		}
	}
}

// Files that people wrote have a form of their own.
func TestTellReadsFilesOfPeople(t *testing.T) {
	root := t.TempDir()
	for name, text := range map[string]string{
		"0001-use-go.md":        "# Use Go\n\n## Context\n\nOne file.\n\n## Done when\n\n- [ ] it builds\n",
		"2026-01-02-no-head.md": "Only a text.\n",
		"README.md":             "# Tasks\n",
	} {
		p := filepath.Join(root, "docs", "tasks", name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(root, "docs", "tasks", "old"), 0o755); err != nil {
		t.Fatal(err)
	}
	got, notes, err := (&Home{Root: root, Path: "docs/tasks/"}).Tell(ctx)
	if err != nil || len(got) != 2 || !strings.Contains(strings.Join(notes, "\n"), "1 files or folders in docs/tasks/ were not read") {
		t.Fatalf("%+v, %q, %v", got, notes, err)
	}
	if g := got[0]; g.Title != "2026-01-02-no-head" || g.Text != "Only a text." || g.Created.Year() != 2026 {
		t.Errorf("%+v", g)
	}
	if g := got[1]; g.Title != "Use Go" || !strings.HasPrefix(g.Text, "## Context") || !g.Created.IsZero() {
		t.Errorf("%+v", g)
	}
}
