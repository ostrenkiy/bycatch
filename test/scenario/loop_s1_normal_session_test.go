package scenario

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/tq/internal/brand"
	"github.com/ostrenkiy/tq/internal/tqtest"
)

// Scenario 1 of the loop, "Normal session":
//
//	The agent notes three leftovers. Asked once at the end of the turn, it does one,
//	sends one to GitHub Issues with an owner and reason, and drops one. The buffer is
//	empty and the next brief shows nothing unsorted.
func TestLoopS1NormalSession(t *testing.T) {
	w := tqtest.NewWorld(t, tqtest.Local)
	a := w.ClaudeCode("sess-a")
	loopOn(t, a, "")
	gh := loopGhFor(t, a)
	loopStart(t, a, "sess-a", "startup")

	helper := loopNote(t, a, "Rename the login helper")
	flaky := loopNote(t, a, "Fix the flaky login test")
	tool := loopNote(t, a, "Look into another build tool")

	// Asked once, about all three.
	asked := loopStop(t, a, "sess-a", false)
	if !strings.HasPrefix(asked, "This session noted 3 leftovers that are not sorted yet.") {
		t.Errorf("the end of the turn:\n%s", asked)
	}
	for _, id := range []string{helper, flaky, tool} {
		if !strings.Contains(asked, id+" ") {
			t.Errorf("the question does not name %s:\n%s", id, asked)
		}
	}

	// It does one, ...
	if out := a.Run("sort", helper, "--done").OK().Stdout; out != "+ "+helper+" done\n" {
		t.Errorf("--done prints %q", out)
	}

	// ... sends one, from the directory it happens to work in, ...
	root := a.Dir
	a.Dir = filepath.Join(root, "internal", "login")
	if err := os.MkdirAll(a.Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	sent := gh.send(a, "sort", flaky, "--send", "--kind", "task", "--owner", "ana", "--done-when", "50 runs pass").OK()
	a.Dir = root
	const issue = "https://github.com/example/repo/issues/1"
	if first, rest, _ := strings.Cut(sent.Stdout, "\n"); first != "+ "+flaky+" sent to "+issue || !strings.Contains(rest, `says "Closes #1"`) {
		t.Errorf("--send prints %q", sent.Stdout)
	}
	// The issue has the owner, the reason and the day. gh ran in the root of the
	// repository, which is how it knows whose issue it is.
	body := loopWhy + "\n\n**Done when**\n\n50 runs pass\n\nOwner: ana · sorted " + loopDay(w) + " · kind: task\n"
	want := []string{"issue", "create", "--title=Fix the flaky login test", "--body=" + body}
	if calls := gh.calls(); len(calls) != 1 || !slices.Equal(calls[0].Args, want) || calls[0].URL != issue || !loopSameFile(calls[0].Dir, root) {
		t.Errorf("gh was called with\n%q\nwant one call, in %s, with\n%q", calls, root, want)
	}

	// ... and drops one.
	if out := a.Run("sort", tool, "--drop").OK().Stdout; out != "+ "+tool+" dropped\n" {
		t.Errorf("--drop prints %q", out)
	}

	// The buffer is empty. The session is not asked again, neither at the end of the
	// turn that the question made it go on with nor at the end of the next one.
	header := brand.Name + " leftovers · 0 unsorted · 0 waiting for a person\n"
	if out := a.Run("sort").OK().Stdout; out != header+"the buffer is empty\n" {
		t.Errorf("the buffer after sorting all three:\n%s", out)
	}
	for _, active := range []bool{true, false} {
		if again := loopStop(t, a, "sess-a", active); again != "" {
			t.Errorf("asked again, with stop_hook_active %v:\n%s", active, again)
		}
	}
	if end := loopEnd(t, w, a, "sess-a", "prompt_input_exit"); end.Left != 0 {
		t.Errorf("the record of the session's end: %+v", end)
	}

	// The next brief shows nothing unsorted.
	w.Advance(time.Hour)
	b := w.ClaudeCode("sess-b")
	loopOn(t, b, "")
	brief := loopStart(t, b, "sess-b", "startup")
	if !strings.HasPrefix(brief, header) || strings.Contains(brief, "login") || strings.Contains(brief, "build tool") {
		t.Errorf("the next brief:\n%s", brief)
	}
}
