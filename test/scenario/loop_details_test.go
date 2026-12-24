package scenario

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ostrenkiy/tq/internal/loop"
	"github.com/ostrenkiy/tq/internal/tqtest"
)

// Issue 40: "One session's leftovers end as an own entry, a detail under an existing item, and
// a dropped item, and the next brief does not list the detail. The detail is found by opening its
// item and by the home's own search, with a file as home and with a tracker as home. A dropped
// item can be listed and brought back."
func TestLoopEachLeftoverHasItsWeight(t *testing.T) {
	w := tqtest.NewWorld(t, tqtest.Local)
	a := w.ClaudeCode("sess-a")
	gh := loopGhFor(t, a)
	loopOn(t, a, "")
	read := func(name string) string {
		t.Helper()
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	if err := os.WriteFile(filepath.Join(gh.state, loopGhBody), []byte("It should not be needed.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	entry := loopNote(t, a, "End a session after 30 minutes", "--kind", "decision")
	inFile := loopNote(t, a, "The audit counts from the last click")
	inTracker := loopNote(t, a, "The login error after a day says token")
	status := loopNote(t, a, "All tests pass")

	asked := loopStop(t, a, "sess-a", false)
	for _, want := range []string{"by its weight", "--under PLACE", "Name in your reply what you dropped"} {
		if !strings.Contains(asked, want) {
			t.Errorf("the end of the turn does not say %q:\n%s", want, asked)
		}
	}

	var res loop.Result
	a.JSON(&res, "sort", entry, "--send", "--owner", "ana").OK()
	// Under the entry, named by the pointer that the send gave.
	r := a.Run("sort", inFile, "--under", res.Item.Pointer).OK()
	if want := `+ ` + inFile + ` is a detail in docs/decisions.details.md:5, under "End a session after 30 minutes"`; !strings.Contains(r.Stdout, want) {
		t.Errorf("a detail in a file says\n%s\nwant\n%s", r.Stdout, want)
	}
	// The larger item in the tracker is found by looking, and named by its address.
	look := a.Run("sort", inTracker).OK().Stdout
	if !strings.Contains(look, "https://github.com/example/repo/issues/900") {
		t.Errorf("the look at an item shows no similar entry:\n%s", look)
	}
	a.Run("sort", inTracker, "--under", "https://github.com/example/repo/issues/900").OK()
	a.Run("sort", status, "--drop").OK()

	// Whoever opens the larger item finds the detail, or the way to it.
	if doc := read(filepath.Join(a.Dir, "docs", "decisions.md")); !strings.Contains(doc, "  Details: [decisions.details.md](decisions.details.md)\n") {
		t.Errorf("the decision does not lead to its details:\n%s", doc)
	}
	line := func(title string) string { return "- " + loopDay(w) + " · " + title + ". " + loopWhy + "\n" }
	if got := read(filepath.Join(a.Dir, "docs", "decisions.details.md")); !strings.Contains(got, "## End a session after 30 minutes\n\n"+line("The audit counts from the last click")) {
		t.Errorf("the file of details:\n%s", got)
	}
	if got, want := read(filepath.Join(gh.state, loopGhBody)), "It should not be needed.\n\n## Details\n\n"+line("The login error after a day says token"); got != want {
		t.Errorf("the description of the issue:\n%s\nwant:\n%s", got, want)
	}

	// The next brief lists none of the four, and what was dropped comes back when asked for.
	if brief := loopStart(t, a, "sess-b", "startup"); !strings.Contains(brief, "0 unsorted") || strings.Contains(brief, "audit") {
		t.Errorf("the next brief:\n%s", brief)
	}
	if out := a.Run("sort", "--dropped").OK().Stdout; !strings.Contains(out, "All tests pass") || strings.Contains(out, "audit") {
		t.Errorf("the dropped items:\n%s", out)
	}
	a.Run("sort", status, "--undo").OK()
	if s := loopState(t, a); len(s.Unsorted) != 1 || s.Unsorted[0].Title != "All tests pass" {
		t.Errorf("after the undo: %+v", s.Unsorted)
	}
}

// Issue 40: "An item that serves the same purpose as an existing entry under another name is added
// there, and one that is part of a larger entry ends with a line in both." The agent finds them.
func TestLoopOnePurposeOnePlace(t *testing.T) {
	w := tqtest.NewWorld(t, tqtest.Local)
	a := w.ClaudeCode("sess-a")
	gh := loopGhFor(t, a)
	loopOn(t, a, "")
	body := filepath.Join(gh.state, loopGhBody)
	if err := os.WriteFile(body, []byte("It should not be needed.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	same := loopNote(t, a, "Keep people signed in")
	part := loopNote(t, a, "Refresh the token in the background", "--kind", "task")
	inFile := loopNote(t, a, "Tokens live in the cookie", "--kind", "decision")
	asked := loopStop(t, a, "sess-a", false)
	for _, want := range []string{"what it is for, under two or three names", "add to it", "--part-of PLACE"} {
		if !strings.Contains(asked, want) {
			t.Errorf("the end of the turn does not say %q:\n%s", want, asked)
		}
	}

	a.Run("sort", same, "--under", "900").OK()
	out := a.Run("sort", part, "--send", "--owner", "ana", "--done-when", "it lasts a week", "--part-of", "900").OK().Stdout
	if !strings.Contains(out, "#900 names it now, in https://github.com/example/repo/issues/900#details") {
		t.Errorf("the send of a part says\n%s", out)
	}
	got, err := os.ReadFile(body)
	if err != nil {
		t.Fatal(err)
	}
	day := loopDay(w)
	// The stand-in numbers an issue by the call that made it.
	var made string
	for _, c := range gh.calls() {
		if c.URL != "" {
			made = c.URL
			if text := strings.Join(c.Args, "\n"); !strings.Contains(text, "\n\nPart of #900\n") {
				t.Errorf("the new issue does not name the larger one:\n%s", text)
			}
		}
	}
	if want := "It should not be needed.\n\n## Details\n\n- " + day + " · Keep people signed in. " + loopWhy + "\n- " + day + " · Part: Refresh the token in the background (" + made + ")\n"; string(got) != want {
		t.Errorf("the larger issue:\n%s\nwant:\n%s", got, want)
	}

	// Between two homes: a decision in a file that is part of an issue.
	a.Run("sort", inFile, "--send", "--owner", "ana", "--part-of", "https://github.com/example/repo/issues/900").OK()
	doc, err := os.ReadFile(filepath.Join(a.Dir, "docs", "decisions.md"))
	if err != nil || !strings.Contains(string(doc), "  Part of https://github.com/example/repo/issues/900\n") {
		t.Errorf("the decision (%v):\n%s", err, doc)
	}
	if got, _ = os.ReadFile(body); !strings.Contains(string(got), "Part: Tokens live in the cookie (docs/decisions.md:3)\n") {
		t.Errorf("the larger issue:\n%s", got)
	}
}
