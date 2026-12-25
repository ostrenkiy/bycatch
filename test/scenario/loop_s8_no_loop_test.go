package scenario

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/bintest"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// Scenario 8 of the loop, "No loop":
//
//	The Stop hook never asks twice in a row for the same items.
func TestLoopS8NoLoop(t *testing.T) {
	w := bintest.NewWorld(t, bintest.Local)
	a := w.ClaudeCode("sess-a")
	loopOn(t, a, "")
	asks := func(when, asked, about string, not ...string) {
		t.Helper()
		if about == "" {
			if asked != "" {
				t.Errorf("%s the session is asked:\n%s", when, asked)
			}
			return
		}
		if !strings.Contains(asked, about) {
			t.Errorf("%s the session is not asked about %s:\n%s", when, about, asked)
		}
		for _, id := range not {
			if strings.Contains(asked, id) {
				t.Errorf("%s the session is asked about %s a second time:\n%s", when, id, asked)
			}
		}
	}

	flaky := "Fix the flaky login test"
	loopNote(t, a, flaky)
	asks("at the end of the first turn", loopStopLine(t, a, "sess-a", false), flaky)

	// The session leaves the item where it is and goes on, as the hook told it to, and
	// notes another. While it goes on at the hook's word it is not asked about anything.
	cache := "Tune the cache size"
	loopNote(t, a, cache)
	asks("when it stops after having been asked", loopStopLine(t, a, "sess-a", true), "")

	// At the end of the next turn it is asked about the new item, and not about the old.
	asks("at the end of the second turn", loopStopLine(t, a, "sess-a", false), cache, flaky)
	asks("at the end of the third turn", loopStopLine(t, a, "sess-a", false), "")
	// Nor does a compaction, or coming back to the session, start it over.
	for _, source := range []string{"compact", "resume"} {
		loopStart(t, a, "sess-a", source)
		asks("after "+source, loopStopLine(t, a, "sess-a", false), "")
	}

	// Two hooks for one event, as with the plugin in a repository that `init` has set up
	// as well, are processes that start at the same moment. One of them asks.
	helper := "Rename the login helper"
	loopNote(t, a, helper)
	input := loopStopFields(false)
	input["session_id"], input["cwd"] = "sess-a", a.Dir
	stdin, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	results := make([]bintest.Result, 8)
	var wg sync.WaitGroup
	for i := range results {
		wg.Go(func() {
			results[i] = a.RunStdin(string(stdin), "hook", "stop", "--harness", project.ActorClaudeCode)
		})
	}
	wg.Wait()
	asked := 0
	for _, r := range results {
		if reason := loopAsked(t, r.OK().Stdout); reason != "" {
			asked++
			asks("by one of several hooks", reason, helper, flaky, cache)
		}
		if r.Stderr != "" {
			t.Errorf("one of several hooks: %s", convDump(r))
		}
	}
	if asked != 1 {
		t.Errorf("%d hooks at the same moment asked %d times, want once", len(results), asked)
	}

	// Everything is still in the buffer: asking is all the hook does.
	if s := loopState(t, a); len(s.Unsorted) != 3 {
		t.Errorf("the buffer after all the stops: %+v", s.Unsorted)
	}
}
