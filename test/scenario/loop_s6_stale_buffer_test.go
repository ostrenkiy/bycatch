package scenario

import (
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/bintest"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

// Scenario 6 of the loop, "Stale buffer":
//
//	An item left unsorted past the age limit is flagged at the top of the brief.
//
// The limit is the preset's, three days.
func TestLoopS6StaleBuffer(t *testing.T) {
	w := bintest.NewWorld(t, bintest.Local)
	a := w.ClaudeCode("sess-a")
	loopOn(t, a, "")
	flaky := loopNote(t, a, "Fix the flaky login test")
	w.Advance(3 * 24 * time.Hour)
	cache := loopNote(t, a, "Tune the cache size")

	// At the limit it is not flagged yet.
	b := w.ClaudeCode("sess-b")
	loopOn(t, b, "")
	if brief := loopStart(t, b, "sess-b", "startup"); !strings.HasPrefix(brief, brand.Title+" leftovers · 2 unsorted · 0 waiting for a person\n") || strings.Contains(brief, "past the limit") {
		t.Errorf("the brief at the age limit:\n%s", brief)
	}

	// Past it, the header counts it and the first line is the item, flagged; the item
	// that is not past the limit is not. The hook and the command say the same.
	w.Advance(time.Hour)
	want := brand.Title + " leftovers · 2 unsorted, 1 past the limit of 3d · 0 waiting for a person\n" +
		"  " + flaky + "  3d  no kind yet  \"Fix the flaky login test\"  past the limit of 3d\n" +
		"  " + cache + "  1h  no kind yet  \"Tune the cache size\"\n"
	for what, brief := range map[string]string{
		"the session-start hook": loopStart(t, b, "sess-c", "startup"),
		"prime":                  b.Run("prime").OK().Stdout,
	} {
		if !strings.HasPrefix(brief, want) {
			t.Errorf("%s with an item past the limit:\n%s\nwant it to open with:\n%s", what, brief, want)
		}
	}
}
