package scenario

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/bintest"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/loop"
)

// Scenario 9 of the loop, "Kind with no adapter yet":
//
//	The agent sorts a rule. bycatch writes nothing itself. The agent adds the rule to the
//	instruction file and records the path, and the item leaves the buffer with that
//	pointer.
func TestLoopS9NoAdapter(t *testing.T) {
	w := bintest.NewWorld(t, bintest.Local)
	a := w.ClaudeCode("sess-a")
	loopOn(t, a, "")
	files := func() string {
		t.Helper()
		entries, err := os.ReadDir(a.Dir)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		return strings.Join(names, " ")
	}
	before := files()
	rule := loopNote(t, a, "Run the linter before a commit")

	// A send says where a rule goes, what to put there and how to go on; and nothing is
	// written.
	r := a.Run("sort", rule, "--send", "--kind", "rule", "--owner", "ana").OK()
	for _, want := range []string{rule + " goes to: the instruction file", "Run the linter before a commit", loopWhy, brand.Cmd("sort", rule, "--placed", "ADDRESS")} {
		if !strings.Contains(r.Stdout, want) {
			t.Errorf("the send of a rule does not say %q:\n%s", want, r.Stdout)
		}
	}
	if after := files(); after != before {
		t.Errorf("the send of a rule changed the files of the repository: %s, before: %s", after, before)
	}

	// The agent writes it, then records where.
	const instructions = "# Agents\n\n- Run the linter before a commit.\n"
	agents := filepath.Join(a.Dir, "AGENTS.md")
	if err := os.WriteFile(agents, []byte(instructions), 0o644); err != nil {
		t.Fatal(err)
	}
	a.Run("sort", rule, "--placed", "AGENTS.md", "--owner", "ana").OK()
	if got, err := os.ReadFile(agents); err != nil || string(got) != instructions {
		t.Errorf("--placed changed the instruction file (%v):\n%s", err, got)
	}

	// The item has left the buffer, and the pointer is what is kept of it.
	if s := loopState(t, a); len(s.Unsorted)+len(s.Waiting) != 0 {
		t.Errorf("the buffer after the rule was placed: %+v", s)
	}
	var kept loop.Result
	a.JSON(&kept, "sort", rule).OK()
	if it := kept.Item; it.Outcome != buffer.Placed || it.Pointer != "AGENTS.md" || it.Kind != "rule" || it.Owner != "ana" || it.Title != "" {
		t.Errorf("what is kept of the rule: %+v", it)
	}
}
