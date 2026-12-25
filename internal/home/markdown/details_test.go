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

func small(text string) home.Detail { return home.Detail{Text: text, Date: hometest.Day} }

const login = "# Login\n\nHow it works.\n\n## Sessions\n\nThey end after 30 minutes.\n\n## Tokens\n\nIssued by the gateway.\n"

func TestADetailGoesBesideItsDocument(t *testing.T) {
	const first, second = "- 2026-12-22 · The error says token.\n", "- 2026-12-22 · The logo is blurred.\n"
	for name, c := range map[string]struct {
		under, doc    string // what is named, and the document
		wantDoc       string
		details, name string // the file of details after the first one, and what the larger item is called
	}{
		"a document": {"docs/login.md", login,
			login + "\nDetails: [login.details.md](login.details.md)\n", "# Login: details\n\n" + first, ""},
		"a section": {"docs/login.md#Sessions", login,
			strings.Replace(login, "minutes.\n", "minutes.\n\nDetails: [login.details.md](login.details.md)\n", 1), "# Login: details\n\n## Sessions\n\n" + first, "Sessions"},
		"a line in a section": {"docs/login.md:7", login,
			strings.Replace(login, "minutes.\n", "minutes.\n\nDetails: [login.details.md](login.details.md)\n", 1), "# Login: details\n\n## Sessions\n\n" + first, "Sessions"},
		"an entry": {"docs/login.md:4", "# D\n\n- **2026-12-20 · End sessions**\n  The audit.\n  Owner: ana\n- **2026-12-21 · Other**\n  Why.\n",
			"# D\n\n- **2026-12-20 · End sessions**\n  The audit.\n  Owner: ana\n  Details: [login.details.md](login.details.md)\n- **2026-12-21 · Other**\n  Why.\n",
			"# Login: details\n\n## End sessions\n\n" + first, "End sessions"},
		"Windows line endings, and no last one": {"docs/login.md", "# Login\r\n\r\nText.",
			"# Login\r\n\r\nText.\r\n\r\nDetails: [login.details.md](login.details.md)\r\n", "# Login: details\n\n" + first, ""},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			put(t, root, "docs/login.md", c.doc)
			h := &Home{Root: root}
			if !h.Holds(c.under) {
				t.Fatalf("%q is no place of this home", c.under)
			}
			line := strings.Count(c.details, "\n")
			for range 2 { // the second time it is there already
				added, err := h.AddDetail(ctx, c.under, small("The error says token."))
				if err != nil {
					t.Fatal(err)
				}
				if want := fmt.Sprintf("docs/login.details.md:%d", line); string(added.Pointer) != want || added.Under != c.name || added.Trace == "" || !strings.Contains(added.Next, "commit ") {
					t.Errorf("%+v, want %s", added, want)
				}
				if got := get(t, root, "docs/login.md"); got != c.wantDoc {
					t.Errorf("the document:\n%q\nwant\n%q", got, c.wantDoc)
				}
				if got := get(t, root, "docs/login.details.md"); got != c.details {
					t.Errorf("the details:\n%q\nwant\n%q", got, c.details)
				}
			}
			if _, err := h.AddDetail(ctx, c.under, small("The logo is blurred.")); err != nil {
				t.Fatal(err)
			}
			if got := get(t, root, "docs/login.details.md"); got != c.details+second {
				t.Errorf("the details after a second one:\n%q", got)
			}
			if got := get(t, root, "docs/login.md"); got != c.wantDoc {
				t.Errorf("the document got a second link:\n%q", got)
			}
		})
	}
}

// A detail of the document itself does not end up in the last section.
func TestDetailsOfTheWholeStandBeforeTheSections(t *testing.T) {
	got, line, _ := AddDetail("# Login: details\n\n## Sessions\n\n- 2026-12-20 · One.\n", "", small("Two."))
	if want := "# Login: details\n\n- 2026-12-22 · Two.\n\n## Sessions\n\n- 2026-12-20 · One.\n"; got != want || line != 3 {
		t.Errorf("line %d of:\n%s", line, got)
	}
}

// A detail without a larger item goes to a file of details for its topic, which may be new.
func TestAFileOfDetailsNeedsNoDocument(t *testing.T) {
	root := t.TempDir()
	h := &Home{Root: root}
	if _, err := h.AddDetail(ctx, "docs/release.details.md", small("The tag needs a v.")); err != nil {
		t.Fatal(err)
	}
	if got := get(t, root, "docs/release.details.md"); got != "# Release: details\n\n- 2026-12-22 · The tag needs a v.\n" {
		t.Errorf("%q", got)
	}
}

func TestADetailThatHasNoPlace(t *testing.T) {
	root := t.TempDir()
	put(t, root, "docs/login.md", login)
	put(t, root, "AGENTS.md", "# Agents\n")
	h := &Home{Root: root}
	for under, says := range map[string]string{
		"AGENTS.md":           "instruction file",
		"docs/none.md":        "there is no file",
		"docs/login.md#None":  "no heading",
		"docs/login.md:99":    "no line 99",
		".github/x.md":        "hidden",
		"docs/x.details.md:3": "file of details",
	} {
		if !h.Holds(under) {
			t.Errorf("%q is not taken for a document", under)
		}
		if _, err := h.AddDetail(ctx, under, small("x")); !home.IsRefused(err) || !strings.Contains(err.Error(), says) {
			t.Errorf("%s: %v, want a refusal that says %q", under, err, says)
		}
	}
	for _, under := range []string{"12", "../a.md", "/a.md", "https://example.com/a.md", "main.go", "Linear, ENG-12"} {
		if h.Holds(under) {
			t.Errorf("%q is taken for a document of the repository", under)
		}
	}
	if got := get(t, root, "docs/login.md"); got != login {
		t.Errorf("the document changed:\n%s", got)
	}
}

func TestDetailsOfManySessionsAllArrive(t *testing.T) {
	root := t.TempDir()
	put(t, root, "docs/login.md", login)
	var wg sync.WaitGroup
	for i := range 12 {
		wg.Go(func() {
			if _, err := (&Home{Root: root}).AddDetail(ctx, "docs/login.md#Tokens", small(fmt.Sprintf("Number %d.", i))); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if got := get(t, root, "docs/login.details.md"); strings.Count(got, "· Number ") != 12 {
		t.Errorf("%s", got)
	}
	if got := get(t, root, "docs/login.md"); strings.Count(got, "](login.details.md)") != 1 {
		t.Errorf("%s", got)
	}
}

func TestEntriesOfAFile(t *testing.T) {
	root := t.TempDir()
	h := &Home{Root: root, Path: "docs/ideas.md"}
	if got, err := h.Entries(ctx); err != nil || len(got) != 0 {
		t.Errorf("a file that is not there: %v, %v", got, err)
	}
	p, err := h.Send(ctx, decision())
	if err != nil {
		t.Fatal(err)
	}
	if got, err := h.Entries(ctx); err != nil || len(got) != 1 || got[0] != (home.Entry{Title: decision().Title, Pointer: p}) {
		t.Errorf("%+v, %v", got, err)
	}
}

// Issue 43: a count of what is there may miss nothing silently. A title that is wrapped is an
// entry like any other, and what is written in another form is at least counted.
func TestEntriesMissNothingSilently(t *testing.T) {
	root := t.TempDir()
	text := strings.Join([]string{
		"# Tasks", "",
		"- **2026-09-02 · A title that goes on",
		"  over a second line**",
		"  Owner: sam",
		"  - a part of it",
		"- **One line**",
		"- [ ] a checkbox",
		"- plain",
		"1. numbered",
		"- **never closed",
		"- plain again", "",
		"| id | what |", "| --- | --- |", "| 1 | a row |", "| 2 | another |", "",
	}, "\n")
	if err := os.WriteFile(filepath.Join(root, "t.md"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	h := &Home{Root: root, Path: "t.md"}
	got, err := h.Entries(ctx)
	if err != nil || len(got) != 2 || got[0] != (home.Entry{Title: "A title that goes on over a second line", Pointer: "t.md:3"}) || got[1].Title != "One line" {
		t.Errorf("entries %+v, %v", got, err)
	}
	if n, err := h.Unread(ctx); err != nil || n != 7 {
		t.Errorf("%d lines unread, %v; want 5 items and 2 rows", n, err)
	}
}
