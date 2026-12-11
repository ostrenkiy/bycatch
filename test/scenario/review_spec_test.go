package scenario

// Acceptance review against docs/SPEC.md, "Done when" 7: "Errors say what to do next."
// What a session with no memory meets when it guesses a command or a flag, or copies a
// hint as written.

import (
	"fmt"
	"strings"
	"testing"

	"github.com/ostrenkiy/tq/internal/api"
	"github.com/ostrenkiy/tq/internal/brand"
	"github.com/ostrenkiy/tq/internal/tqtest"
)

// A guessed command or flag is not answered with the closest spelling. By spelling,
// `search` is nearest `serve` (which opens a port and runs until interrupted), `list`
// nearest `ask`, `add --acceptance` nearest `--path` (following that files the criterion
// as a path, and the task is never handed out), `done --message` nearest `--help`. The
// common guesses are answered with the name the thing has here; any other guess with the
// help, and a nearest name only for a slip of the hand.
func TestReviewGuessedNamesAreNotSentToUnrelatedWork(t *testing.T) {
	w := tqtest.NewWorld(t, tqtest.Local)
	a := w.Actor("claude-code", "agent", "sess-review")
	a.Run("add", "Retry uploads on network errors", "--done-when", "an upload survives a dropped connection").OK()

	cases := []struct {
		args []string
		want string // what the first hint says to use; "" when only the help is offered
	}{
		{[]string{"search", "uploads"}, brand.Cmd("query", "--help")},
		{[]string{"list", "--limit", "5"}, brand.Cmd("ready")},
		{[]string{"merge", "T-1"}, brand.Cmd("cancel", "DUPLICATE", "--dup-of", "SURVIVOR")},
		{[]string{"resolve", "T-1"}, brand.Cmd("done", "--help")},
		{[]string{"create", "Retry uploads"}, brand.Cmd("add", "--help")},
		{[]string{"lessons"}, ""},
		{[]string{"add", "Retry uploads", "--acceptance", "survives a dropped connection"}, "--done-when"},
		{[]string{"add", "Retry uploads", "--criteria", "survives a dropped connection"}, "--done-when"},
		{[]string{"add", "Retry uploads", "--description", "uploads fail on flaky wifi"}, "--why"},
		{[]string{"add", "--title", "Retry uploads"}, ""},
		{[]string{"done", "T-1", "--message", "works"}, "--outcome"},
	}
	for _, c := range cases {
		t.Run(strings.Join(c.args, " "), func(t *testing.T) {
			r := a.JSON(nil, c.args...).Exit(api.ExitUsage)
			e := r.Err()
			if e == nil {
				t.Fatalf("no error document:\n%s", r.Stdout)
			}
			if len(e.Hints) == 0 {
				t.Fatalf("no hint: %+v", e)
			}
			for _, h := range e.Hints {
				if strings.Contains(h, "nearest") {
					t.Errorf("%s %s: hint %q offers the closest spelling for a guess", brand.Name, strings.Join(c.args, " "), h)
				}
			}
			if c.want != "" && !strings.HasSuffix(e.Hints[0], c.want) {
				t.Errorf("%s %s: the first hint is %q, want it to end in %q", brand.Name, strings.Join(c.args, " "), e.Hints[0], c.want)
			}
			if last := e.Hints[len(e.Hints)-1]; !strings.HasSuffix(last, "--help") {
				t.Errorf("%s %s: the last hint is %q, want the help", brand.Name, strings.Join(c.args, " "), last)
			}
		})
	}
	// Nothing above filed anything: the backlog still holds the one task.
	var queue api.ReadyResult
	a.JSON(&queue, "ready").OK()
	if queue.Total != 1 {
		t.Errorf("after the guesses the queue holds %d tasks, want 1", queue.Total)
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
