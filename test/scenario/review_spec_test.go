package scenario

// Acceptance review against docs/SPEC.md, "Done when" 7: "Errors say what to do next."
// These tests fail by design: they record what a session with no memory meets when it
// guesses a command or a flag, or copies a hint as written.

import (
	"fmt"
	"strings"
	"testing"

	"github.com/ostrenkiy/tq/internal/api"
	"github.com/ostrenkiy/tq/internal/brand"
	"github.com/ostrenkiy/tq/internal/tqtest"
)

// A guessed command or flag is answered with "the nearest command/flag is ...", picked by
// spelling alone. For the guesses a memoryless caller makes most, the pick is unrelated
// work: `tq search` is pointed at `tq serve` (which opens a port and runs until
// interrupted), `tq list` at `tq ask`, `add --acceptance` at `--path` (following it files
// the criterion as a path and the task is never handed out), `add --description` at
// `--json`, `done --message` at `--help`.
func TestReviewNearestGuessPointsAtUnrelatedWork(t *testing.T) {
	w := tqtest.NewWorld(t, tqtest.Local)
	a := w.Actor("claude-code", "agent", "sess-review")
	a.Run("add", "Retry uploads on network errors", "--done-when", "an upload survives a dropped connection").OK()

	cases := []struct {
		args  []string
		wrong string // the suggestion that leads somewhere else
	}{
		{[]string{"search", "uploads"}, "the nearest command is " + brand.Cmd("serve")},
		{[]string{"list", "--limit", "5"}, "the nearest command is " + brand.Cmd("ask")},
		{[]string{"merge", "T-1"}, "the nearest command is " + brand.Cmd("serve")},
		{[]string{"add", "Retry uploads", "--acceptance", "survives a dropped connection"}, "the nearest flag is --path"},
		{[]string{"add", "Retry uploads", "--description", "uploads fail on flaky wifi"}, "the nearest flag is --json"},
		{[]string{"add", "--title", "Retry uploads"}, "the nearest flag is --while"},
		{[]string{"done", "T-1", "--message", "works"}, "the nearest flag is --help"},
	}
	for _, c := range cases {
		t.Run(strings.Join(c.args, " "), func(t *testing.T) {
			r := a.JSON(nil, c.args...).Exit(api.ExitUsage)
			e := r.Err()
			if e == nil {
				t.Fatalf("no error document:\n%s", r.Stdout)
			}
			for _, h := range e.Hints {
				if strings.Contains(h, c.wrong) {
					t.Errorf("%s %s: hint %q points at unrelated work", brand.Name, strings.Join(c.args, " "), h)
				}
			}
		})
	}
}

// A hint that names a task should name one of this backlog's tasks, or a placeholder that
// cannot be mistaken for one. With nothing held, `note TEXT` hints `tq note T-41 "..."`; in
// a backlog that has a T-41, run as written, it puts the note on an unrelated task.
func TestReviewHintNamesARealUnrelatedTask(t *testing.T) {
	w := tqtest.NewWorld(t, tqtest.Local)
	a := w.Actor("claude-code", "agent", "sess-review")
	for i := 1; i <= 41; i++ {
		a.Run("add", fmt.Sprintf("Filler job %d zeta%d", i, i), "--new", "--done-when", "done").OK()
	}
	r := a.JSON(nil, "note", "bisected to commit 4e1f").Exit(api.ExitUsage)
	e := r.Err()
	if e == nil {
		t.Fatalf("no error document:\n%s", r.Stdout)
	}
	for _, h := range e.Hints {
		if strings.Contains(h, brand.Cmd("note", "T-41")) {
			t.Errorf("hint %q names T-41, which in this backlog is %q, a task nobody mentioned", h, "Filler job 41 zeta41")
		}
	}
}
