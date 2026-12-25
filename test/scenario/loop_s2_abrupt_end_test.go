package scenario

import (
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/bintest"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

// Scenario 2 of the loop, "Abrupt end":
//
//	The agent notes two leftovers and the terminal is killed. The next session's brief
//	lists both as unsorted, with their age.
//
// A killed terminal runs no hook: neither the one at the end of the turn nor the one at
// the end of the session.
func TestLoopS2AbruptEnd(t *testing.T) {
	w := bintest.NewWorld(t, bintest.Local)
	a := w.ClaudeCode("sess-a")
	loopOn(t, a, "")
	loopStart(t, a, "sess-a", "startup")
	flaky := loopNote(t, a, "Fix the flaky login test")
	w.Advance(20 * time.Hour)
	cache := loopNote(t, a, "Tune the cache size", "--kind", "task")

	w.Advance(5 * time.Hour)
	b := w.ClaudeCode("sess-b")
	loopOn(t, b, "")
	want := brand.Title + " leftovers · 2 unsorted · 0 waiting for a person\n" +
		"  " + flaky + "  1d  no kind yet  \"Fix the flaky login test\"\n" +
		"  " + cache + "  5h  task         \"Tune the cache size\"\n"
	if brief := loopStart(t, b, "sess-b", "startup"); !strings.HasPrefix(brief, want) {
		t.Errorf("the next session's brief:\n%s\nwant it to open with:\n%s", brief, want)
	}
	// It can sort what the other session left.
	b.Run("sort", flaky, "--done").OK()
	if s := loopState(t, b); len(s.Unsorted) != 1 || s.Unsorted[0].Ref != cache || s.Unsorted[0].Session != "sess-a" {
		t.Errorf("the buffer after the next session sorted one: %+v", s.Unsorted)
	}
}
