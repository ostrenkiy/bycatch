package markdown

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/home"
	"github.com/ostrenkiy/bycatch/internal/home/hometest"
)

func TestAFolderHoldsToTheContract(t *testing.T) {
	hometest.Run(t, hometest.Subject{
		New:  func(t *testing.T) home.Home { return &Home{Root: t.TempDir(), Path: "docs/decisions/"} },
		Item: decision,
		Read: func(t *testing.T, h home.Home, p home.Pointer) string { return get(t, h.(*Home).Root, string(p)) },
		Entries: func(t *testing.T, h home.Home) int {
			list, _ := os.ReadDir(filepath.Join(h.(*Home).Root, "docs", "decisions"))
			return len(list)
		},
		Lose: func(t *testing.T, h home.Home, p home.Pointer) {
			if err := os.Remove(filepath.Join(h.(*Home).Root, filepath.FromSlash(string(p)))); err != nil {
				t.Fatal(err)
			}
		},
		Together: Adapter.Together,
	})
}

func TestAFileForEachEntry(t *testing.T) {
	root := t.TempDir()
	h := &Home{Root: root, Path: "docs/decisions/"}
	it := decision()
	it.Why, it.DoneWhen, it.PartOf = "Two customers still send v1 files.\r\n\r\nThe v2 importer rejects them.", "March is over", "docs/plan.md"
	p, err := h.Send(ctx, it)
	if err != nil {
		t.Fatal(err)
	}
	const file = "docs/decisions/2026-12-22-keep-the-v1-importer-until-march"
	want := "# Keep the v1 importer until March\n\n2026-12-22 · Owner: ana\n\n" +
		"Two customers still send v1 files.\n\nThe v2 importer rejects them.\n\nDone when: March is over\n\nPart of docs/plan.md\n"
	if got := get(t, root, file+".md"); got != want || p != file+".md" {
		t.Errorf("%s:\n%s\nwant:\n%s", p, got, want)
	}

	// The same title on the same day: the file that is there stays as it is.
	it.Why = "Another reason."
	if p, err = h.Send(ctx, it); err != nil || p != file+"-2.md" {
		t.Errorf("a second entry of that name: %s, %v", p, err)
	}
	if get(t, root, file+".md") != want {
		t.Error("the first entry was changed")
	}
	if left, _ := os.ReadDir(filepath.Join(root, "docs", "decisions")); len(left) != 2 {
		t.Errorf("the folder holds %v", left)
	}

	// A folder that an item names has to be there; that of the home is made.
	fact := fact()
	fact.To = "docs/facts/"
	if _, err := (&Home{Root: root}).Send(ctx, fact); !home.IsRefused(err) || !strings.Contains(err.Error(), "there is no folder docs/facts") {
		t.Errorf("a folder that is not there: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "docs", "facts")); !os.IsNotExist(err) {
		t.Error("a refused send made a folder")
	}
	fact.To = "docs/decisions/"
	if _, err := (&Home{Root: root}).Send(ctx, fact); err != nil {
		t.Error(err)
	}
}

func TestTheNameOfAFile(t *testing.T) {
	name := func(title string) string {
		it := decision()
		it.Title = title
		return strings.TrimPrefix(nameOf(it), "2026-12-22-")
	}
	for title, want := range map[string]string{
		"Keep v1":                      "keep-v1",
		"  ../../etc/passwd  ":         "etc-passwd",
		`A "b" <c>: d|e?*\f` + "\x00g": "a-b-c-d-e-f-g",
		"CON":                          "con",
		"x.details":                    "x-details",
		"Решение по API":               "решение-по-api",
		"Größe ❤️ der Cafe\u0301s":     "größe-der-cafe\u0301s",
	} {
		if got := name(title); got != want {
			t.Errorf("%q becomes %q, want %q", title, got, want)
		}
	}
	// Titles that begin alike, or have nothing to make a name of, still get names of their own.
	for _, pair := range [][2]string{{strings.Repeat("word ", 40) + "a", strings.Repeat("word ", 40) + "b"}, {strings.Repeat("щ", 200), strings.Repeat("щ", 199)}, {"!!!", "???"}} {
		a, b := name(pair[0]), name(pair[1])
		if a == b || a != name(pair[0]) || len(a) > maxSlug+7 || strings.HasPrefix(a, "-") {
			t.Errorf("%q and %q", a, b)
		}
	}
}

func TestEntriesOfAFolder(t *testing.T) {
	root := t.TempDir()
	h := &Home{Root: root, Path: "docs/decisions/"}
	if got, err := h.Entries(ctx); err != nil || len(got) != 0 {
		t.Errorf("a folder that is not there: %v, %v", got, err)
	}
	p, err := h.Send(ctx, decision())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.AddDetail(ctx, string(p), small("Ben asked.")); err != nil {
		t.Fatal(err)
	}
	put(t, root, "docs/decisions/README.md", "# Decisions\n")
	put(t, root, "docs/decisions/notes.txt", "x")
	put(t, root, "docs/decisions/0007-by-hand.md", "---\nstatus: accepted\n---\n# By hand\n")
	put(t, root, "docs/decisions/0008-no-heading.md", "text\n")
	put(t, root, "docs/decisions/more/0009.md", "# Below\n")
	want := []home.Entry{{Title: decision().Title, Pointer: p},
		{Title: "0008-no-heading", Pointer: "docs/decisions/0008-no-heading.md"}, {Title: "By hand", Pointer: "docs/decisions/0007-by-hand.md"}}
	if got, err := h.Entries(ctx); err != nil || fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("%+v, %v\nwant %+v", got, err, want)
	}
	// The folder below is not looked into, and whoever counts is told of it.
	if n, err := h.Unread(ctx); err != nil || n != 1 {
		t.Errorf("%d unread, %v; want the folder below", n, err)
	}
}

func TestNoLinkLeadsAnEntryOutOfItsFolder(t *testing.T) {
	root := t.TempDir()
	put(t, root, ".git/hooks/pre-commit", "#!/bin/sh\n")
	if err := os.Symlink(filepath.Join(root, ".git", "hooks"), filepath.Join(root, "linked")); err != nil {
		t.Skipf("this system does not let the test make a symbolic link: %v", err)
	}
	h := &Home{Root: root, Path: "linked/"}
	if _, err := h.Send(ctx, decision()); !home.IsRefused(err) || !strings.Contains(err.Error(), "linked is a symbolic link") {
		t.Errorf("a folder that is a link: %v", err)
	}
	if got, err := h.Entries(ctx); err != nil || len(got) != 0 {
		t.Errorf("a linked folder was looked through: %v, %v", got, err)
	}
	// A link in the place of the file is something of that name: the entry goes beside it.
	put(t, root, "docs/x", "")
	if err := os.Symlink(filepath.Join(root, ".git", "hooks", "pre-commit"), filepath.Join(root, "docs", nameOf(decision())+".md")); err != nil {
		t.Skip(err)
	}
	p, err := (&Home{Root: root, Path: "docs/"}).Send(ctx, decision())
	if err != nil || !strings.HasSuffix(string(p), "-2.md") || get(t, root, ".git/hooks/pre-commit") != "#!/bin/sh\n" {
		t.Errorf("%s, %v", p, err)
	}
}

// Sessions in one working tree that send the same title at the same moment all get a file.
func TestTheSameNameAtTheSameMoment(t *testing.T) {
	root := t.TempDir()
	const writers = 12
	at := make([]home.Pointer, writers)
	var wg sync.WaitGroup
	for i := range writers {
		wg.Go(func() {
			it := decision()
			it.Why = fmt.Sprintf("Reason %d.", i)
			var err error
			if at[i], err = (&Home{Root: root, Path: "docs/decisions/"}).Send(ctx, it); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	for i, p := range at {
		if p != "" && !strings.Contains(get(t, root, string(p)), fmt.Sprintf("Reason %d.\n", i)) {
			t.Errorf("%s does not hold entry %d", p, i)
		}
	}
}
