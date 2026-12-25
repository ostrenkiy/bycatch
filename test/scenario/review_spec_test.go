package scenario

// Acceptance review against docs/SPEC.md, "Done when" 7: "Errors say what to do next."
// What a session with no memory meets when it guesses a command or a flag, or copies a
// hint as written.

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/bintest"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

// A guessed command or flag is not answered with the closest spelling. By spelling,
// `search` is nearest `serve` (which opens a port and runs until interrupted), `list`
// nearest `ask`, `add --acceptance` nearest `--path` (following that files the criterion
// as a path, and the task is never handed out), `done --message` nearest `--help`. The
// common guesses are answered with the name the thing has here; any other guess with the
// help, and a nearest name only for a slip of the hand.
func TestReviewGuessedNamesAreNotSentToUnrelatedWork(t *testing.T) {
	w := bintest.NewWorld(t, bintest.Local)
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

// A hint that names a task names one of this backlog's tasks, or a blank that cannot be
// mistaken for one. With nothing held, `note TEXT` hints `bycatch note T "..."`: an example id
// such as T-41 would, in a backlog that has a T-41 and run as written, put the note on a
// task nobody mentioned.
func TestReviewHintNamesARealUnrelatedTask(t *testing.T) {
	w := bintest.NewWorld(t, bintest.Local)
	a := w.Actor("claude-code", "agent", "sess-review")
	for i := 1; i <= 41; i++ {
		a.Run("add", fmt.Sprintf("Filler job %d zeta%d", i, i), "--new", "--done-when", "done").OK()
	}
	exampleID := regexp.MustCompile(`\b[TQL]-[0-9]+\b`)
	for _, args := range [][]string{
		{"note", "bisected to commit 4e1f"},
		{"note", "--handoff", "stopped at the parser"},
	} {
		r := a.JSON(nil, args...).Exit(api.ExitUsage)
		e := r.Err()
		if e == nil {
			t.Fatalf("%v: no error document:\n%s", args, r.Stdout)
		}
		named := false
		for _, h := range e.Hints {
			if id := exampleID.FindString(h); id != "" {
				t.Errorf("%v: hint %q names %s, which in this backlog is a task nobody mentioned", args, h, id)
			}
			named = named || strings.Contains(h, brand.Cmd(args[0], "T", `"..."`))
		}
		if !named {
			t.Errorf("%v: no hint shows the command with the task to fill in: %q", args, e.Hints)
		}
	}
}
