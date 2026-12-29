package cli

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

const remindStart = "Remind the person of this once"

// remindCLI has a fault that waits for a yes, and a start that says what a new session hears.
func remindCLI(t *testing.T) (*testCLI, func(at time.Time, session string) string) {
	t.Helper()
	x := sortCLI(t)
	x.Now = testNow
	sortOK(t, x, "add", "A second click pays twice", "--why", "Fault: customers who click twice on Pay are charged twice.")
	sortOK(t, x, "sort", "--ask", "B-1", "--kind", "decision", "--owner", "ana")
	return x, func(at time.Time, session string) string {
		t.Helper()
		x.Now = at
		x.Stdin = leftHookInput(t, x, map[string]any{"source": "startup", "session_id": session})
		defer func() { x.Stdin = "" }()
		return sortOK(t, x, "hook", "session-start", "--harness", "claude-code")
	}
}

// remindDays are the days, counted from the note, on which one of three daily sessions reminds.
func remindDays(t *testing.T, start func(time.Time, string) string, from, to int) (days []int) {
	t.Helper()
	for d := from; d <= to; d++ {
		n := 0
		for i, session := range []string{"morning", "noon", "evening"} {
			at := testNow.AddDate(0, 0, d).Add(time.Duration(i) * time.Hour)
			if strings.Contains(start(at, session), remindStart) {
				n++
			}
		}
		if n > 1 {
			t.Errorf("day %d: %d sessions remind", d, n)
		}
		if n > 0 {
			days = append(days, d)
		}
	}
	return days
}

func TestAFaultComesBackUntilThePersonAnswers(t *testing.T) {
	x, start := remindCLI(t)
	if days := remindDays(t, start, 0, 20); !slices.Equal(days, []int{1, 4, 11, 18}) {
		t.Errorf("reminded on the days %v", days)
	}
	out := start(testNow.AddDate(0, 0, 25), "again")
	contains(t, "the reminder", out, remindStart, `"A second click pays twice"`, "customers who click twice on Pay are charged twice.", brand.Cmd("sort", "ID", "--later"))
	if strings.Contains(out[strings.Index(out, remindStart):], "Fault:") || strings.Contains(out, "Offer the person once") {
		t.Errorf("the mark of a fault, or a second offer:\n%s", out)
	}

	// "Later" is quiet for a month, and then it goes on.
	contains(t, "--later", sortOK(t, x, "sort", "B-1", "--later"), "goes on waiting", testNow.AddDate(0, 0, 55).Format(time.DateOnly))
	if days := remindDays(t, start, 26, 63); !slices.Equal(days, []int{55, 62}) {
		t.Errorf("after \"later\" reminded on the days %v", days)
	}
	sortOK(t, x, "sort", "B-1", "--no", "--by", "ana")
	if days := remindDays(t, start, 64, 80); len(days) > 0 {
		t.Errorf("after a no reminded on the days %v", days)
	}
	sortFails(t, x, 6, "does not wait for a person", "sort", "B-1", "--later")
}

// Everything else that waits stays quiet, and a session that only goes on doesn't spend the reminder.
func TestOnlyAFaultIsReminded(t *testing.T) {
	x, start := remindCLI(t)
	sortOK(t, x, "add", "Offer a dark theme", "--why", "Keep: two users asked.")
	sortOK(t, x, "sort", "--ask", "B-2", "--kind", "decision", "--owner", "ana")
	day := testNow.AddDate(0, 0, 1)
	x.Now, x.Stdin = day, leftHookInput(t, x, map[string]any{"source": "resume"})
	if out := sortOK(t, x, "hook", "session-start", "--harness", "claude-code"); strings.Contains(out, remindStart) {
		t.Errorf("a resumed session reminds:\n%s", out)
	}
	out := start(day, "new")
	if part := out[max(0, strings.Index(out, remindStart)):]; !strings.HasPrefix(part, remindStart) || strings.Contains(part, "dark theme") {
		t.Errorf("the reminder:\n%s", part)
	}
	// The offer for the rest leaves the fault out of its count.
	contains(t, "the next session", start(day.Add(time.Hour), "next"), "Name this to the person once", "\"Offer a dark theme\"")
}

// Work goes on past midnight, and another day is not yet a reason then.
func TestNoReminderRightAfterMidnight(t *testing.T) {
	x, start := remindCLI(t)
	x.Zone = time.FixedZone("east", 9*3600) // the note is from 23:10 there
	if out := start(testNow.Add(2*time.Hour), "night"); strings.Contains(out, remindStart) {
		t.Errorf("reminded at one at night:\n%s", out)
	}
	contains(t, "the next morning", start(testNow.Add(10*time.Hour), "morning"), remindStart)
}

// An agent tried to close the file of a task as if it were a note (issue 409).
func TestSortSaysHowATaskInAFileIsClosed(t *testing.T) {
	x := sortCLI(t)
	sortFails(t, x, 2, "change it yourself, as this project closes others", "sort", "--done", "todo/00.md", "--proof", "docs/decisions/5.md")
}

// With six finds of agents on the list a seventh was only told. The person did not answer, and it was gone.
func TestAFaultBeyondTheLimitIsKept(t *testing.T) {
	x := sortCLI(t)
	x.Now = testNow
	writeIn(t, x, brand.RulesFile(), tasksInFolder)
	r, err := rules.Parse(tasksInFolder, "f")
	if err != nil {
		t.Fatal(err)
	}
	ask := brand.Cmd("sort", "--ask")
	contains(t, "the brief", leftNotice, "note a new one too, but let it wait for a yes: "+ask)
	contains(t, "the look back", toldText(r), "or 6 finds are open, note it and it waits")
	sortOK(t, x, "add", "A second click pays twice", "--why", "Fault: customers who click twice on Pay are charged twice.")
	// Nobody has to say yes first here, and it can wait all the same.
	sortOK(t, x, "sort", "--ask", "B-1", "--kind", "task", "--owner", "ana", "--done-when", "one click, one payment")
	x.Now = testNow.AddDate(0, 0, 1)
	x.Stdin = leftHookInput(t, x, map[string]any{"source": "startup", "session_id": "next"})
	defer func() { x.Stdin = "" }()
	contains(t, "the next day", sortOK(t, x, "hook", "session-start", "--harness", "claude-code"), remindStart, "A second click pays twice")
}
