package scenario

import (
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/bintest"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

// Scenario 7 of the loop, "Compaction":
//
//	After the context is compacted, the brief is printed again, so the agent still
//	knows what is unsorted.
//
// Claude Code runs the session-start hook once more then, for the same session, with the
// source compact.
func TestLoopS7Compaction(t *testing.T) {
	w := bintest.NewWorld(t, bintest.Local)
	a := w.ClaudeCode("sess-a")
	loopOn(t, a, "")
	first := loopStart(t, a, "sess-a", "startup")
	if !strings.HasPrefix(first, brand.Title+" leftovers · 0 unsorted · 0 waiting for a person\n") {
		t.Errorf("the brief at the start of the session:\n%s", first)
	}

	flaky := loopNote(t, a, "Fix the flaky login test")
	helper := loopNote(t, a, "Rename the login helper")
	a.Run("sort", helper, "--done").OK()
	w.Advance(40 * time.Minute)

	// The brief is the state of now, not the text from the start of the session, and it
	// is whole. The tracker holds nothing, so there is no block of it.
	want := brand.Title + " leftovers · 1 unsorted · 0 waiting for a person\n" +
		"  " + flaky + "  40m  no kind yet  \"Fix the flaky login test\"\n"
	brief := loopStart(t, a, "sess-a", "compact")
	// The one line that may name a backlog says how to clean one up.
	_, tidy, _ := strings.Cut(brief, "Asked to clean up a backlog")
	tidy, _, _ = strings.Cut(tidy, "\n")
	rest := strings.Replace(brief, "Asked to clean up a backlog"+tidy, "", 1)
	if tidy == "" || !strings.HasPrefix(brief, want) || !strings.Contains(brief, brand.Cmd("add", "TITLE")) || strings.Contains(rest, "backlog") {
		t.Errorf("the brief after the compaction:\n%s\nwant it to open with:\n%s", brief, want)
	}
}
