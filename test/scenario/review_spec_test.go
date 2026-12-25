package scenario

// Errors say what to do next.
// What a session with no memory meets when it guesses a command or a flag, or copies a
// hint as written.

import (
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/bintest"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

// A guessed command or flag is not answered with the closest spelling: by spelling, `search`
// is nearest `serve`, which opens a port and runs until it is interrupted. The common
// guesses are answered with the name the thing has here; any other guess with the help, and
// a nearest name only for a slip of the hand.
func TestReviewGuessedNamesAreNotSentToUnrelatedWork(t *testing.T) {
	w := bintest.NewWorld(t, bintest.Local)
	a := w.Actor("claude-code", "agent", "sess-review")
	loopOn(t, a, "")
	loopNote(t, a, "Retry uploads on network errors")

	cases := []struct {
		args []string
		want string // what the first hint says to use; "" when only the help is offered
	}{
		{[]string{"search", "uploads"}, brand.Cmd("sort")},
		{[]string{"list", "--limit", "5"}, brand.Cmd("sort")},
		{[]string{"merge", "B-1"}, brand.Cmd("groom")},
		{[]string{"resolve", "B-1"}, brand.Cmd("sort")},
		{[]string{"create", "Retry uploads"}, brand.Cmd("add", "--help")},
		{[]string{"lessons"}, ""},
		{[]string{"add", "Retry uploads", "--acceptance", "survives a dropped connection"}, "--done-when"},
		{[]string{"add", "Retry uploads", "--criteria", "survives a dropped connection"}, "--done-when"},
		{[]string{"add", "Retry uploads", "--description", "uploads fail on flaky wifi"}, "--why"},
		{[]string{"add", "--title", "Retry uploads"}, ""},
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
	// Nothing above noted anything: the inbox still holds the one leftover.
	if s := loopState(t, a); len(s.Unsorted) != 1 {
		t.Errorf("after the guesses the inbox holds %d leftovers, want 1", len(s.Unsorted))
	}
}
