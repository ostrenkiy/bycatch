package scenario

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/bintest"
	"github.com/ostrenkiy/bycatch/internal/loop"
)

// Issue 40: "One session's leftovers end as an own entry, a detail under an existing item, and
// a dropped item, and the next brief does not list the detail. The detail is found by opening its
// item and by the home's own search, with a file as home and with a tracker as home. A dropped
// item can be listed and brought back."
func TestLoopEachLeftoverHasItsWeight(t *testing.T) {
	w := bintest.NewWorld(t, bintest.Local)
	a := w.ClaudeCode("sess-a")
	loopOn(t, a, "")
	read := func(name string) string {
		t.Helper()
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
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
	// In a tracker the agent adds the line itself, and records where.
	line := func(title string) string { return "- " + loopDay(w) + " · " + title + ". " + loopWhy + "\n" }
	if out := a.Run("sort", inTracker, "--under", loopIssue).OK().Stdout; !strings.Contains(out, inTracker+" is a detail of: "+loopIssue+"\n") || !strings.Contains(out, line("The login error after a day says token")) {
		t.Errorf("a detail for a tracker says\n%s", out)
	}
	a.Run("sort", inTracker, "--placed", loopIssue, "--detail").OK()
	a.Run("sort", status, "--drop").OK()

	// Whoever opens the larger item finds the detail, or the way to it.
	if doc := read(filepath.Join(a.Dir, "docs", "decisions.md")); !strings.Contains(doc, "  Details: [decisions.details.md](decisions.details.md)\n") {
		t.Errorf("the decision does not lead to its details:\n%s", doc)
	}
	if got := read(filepath.Join(a.Dir, "docs", "decisions.details.md")); !strings.Contains(got, "## End a session after 30 minutes\n\n"+line("The audit counts from the last click")) {
		t.Errorf("the file of details:\n%s", got)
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
	w := bintest.NewWorld(t, bintest.Local)
	a := w.ClaudeCode("sess-a")
	loopOn(t, a, "")
	same := loopNote(t, a, "Keep people signed in")
	part := loopNote(t, a, "Refresh the token in the background", "--kind", "task")
	inFile := loopNote(t, a, "Tokens live in the cookie", "--kind", "decision")
	asked := loopStop(t, a, "sess-a", false)
	for _, want := range []string{"what it is for, under two or three names", "add to it", "--part-of PLACE"} {
		if !strings.Contains(asked, want) {
			t.Errorf("the end of the turn does not say %q:\n%s", want, asked)
		}
	}

	if out := a.Run("sort", same, "--under", "12").OK().Stdout; !strings.Contains(out, same+" is a detail of: ") || !strings.Contains(out, "Keep people signed in. "+loopWhy) {
		t.Errorf("a detail of an issue says\n%s", out)
	}
	a.Run("sort", same, "--placed", loopIssue, "--detail").OK()
	out := a.Run("sort", part, "--send", "--owner", "ana", "--done-when", "it lasts a week", "--part-of", loopIssue).OK().Stdout
	if !strings.Contains(out, loopIssue) || !strings.Contains(out, "part of") {
		t.Errorf("the send of a part does not name the larger issue:\n%s", out)
	}
	out = a.Run("sort", part, "--placed", "https://github.com/example/repo/issues/13", "--part-of", loopIssue).OK().Stdout
	if want := "Part: Refresh the token in the background (https://github.com/example/repo/issues/13)"; !strings.Contains(out, want) {
		t.Errorf("the agent is not told the line for the larger issue, %q:\n%s", want, out)
	}

	// Between two homes: a decision in a file that is part of an issue.
	out = a.Run("sort", inFile, "--send", "--owner", "ana", "--part-of", loopIssue).OK().Stdout
	doc, err := os.ReadFile(filepath.Join(a.Dir, "docs", "decisions.md"))
	if err != nil || !strings.Contains(string(doc), "  Part of "+loopIssue+"\n") {
		t.Errorf("the decision (%v):\n%s", err, doc)
	}
	if !strings.Contains(out, "Part: Tokens live in the cookie (docs/decisions.md:3)") {
		t.Errorf("the agent is not told the line for the larger issue:\n%s", out)
	}
}
