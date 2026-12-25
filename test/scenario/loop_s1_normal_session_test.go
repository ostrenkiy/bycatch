package scenario

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/bintest"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

// Scenario 1 of the loop, "Normal session":
//
//	The agent notes three leftovers. Asked once at the end of the turn, it does one,
//	sends one to GitHub Issues with an owner and reason, and drops one. The buffer is
//	empty and the next brief shows nothing unsorted.
//
// The issue is the agent's to make (issue 208). Bycatch hands it what the issue has to say.
func TestLoopS1NormalSession(t *testing.T) {
	w := bintest.NewWorld(t, bintest.Local)
	a := w.ClaudeCode("sess-a")
	loopOn(t, a, "")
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
	if out := a.Run("sort", helper, "--done").OK().Stdout; !strings.HasPrefix(out, "+ "+helper+" done\n") {
		t.Errorf("--done prints %q", out)
	}

	// ... sends one, from the directory it happens to work in, ...
	root := a.Dir
	a.Dir = filepath.Join(root, "internal", "login")
	if err := os.MkdirAll(a.Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	sent := a.Run("sort", flaky, "--send", "--kind", "task", "--owner", "ana", "--done-when", "50 runs pass").OK()
	a.Dir = root
	for _, want := range []string{flaky + " goes to: GitHub Issues of this repository\n", "Fix the flaky login test\n", loopWhy + "\n", "50 runs pass\n", "ana\n"} {
		if !strings.Contains(sent.Stdout, want) {
			t.Errorf("the send does not hand over %q:\n%s", want, sent.Stdout)
		}
	}
	if placed := a.Run("sort", flaky, "--placed", loopIssue).OK().Stdout; !strings.HasPrefix(placed, "+ "+flaky+" placed in "+loopIssue+"\n") || !strings.Contains(placed, `says "Closes example/repo#12"`) {
		t.Errorf("--placed prints %q", placed)
	}

	// ... and drops one.
	if out := a.Run("sort", tool, "--drop").OK().Stdout; out != "+ "+tool+" dropped\n" {
		t.Errorf("--drop prints %q", out)
	}

	// The buffer is empty. The session is not asked again, neither at the end of the
	// turn that the question made it go on with nor at the end of the next one.
	header := brand.Title + " leftovers · 0 unsorted · 0 waiting for a person\n"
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
