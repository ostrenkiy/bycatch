package cli

import (
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/brand"
)

// Issue 318: while nobody has chosen where tasks go, a sorted task stays in the buffer. The session
// put it to the person and was asked about it all the same, so the person read the same list twice.
func TestStopAsksNotAgainAboutATaskWithoutAHome(t *testing.T) {
	for name, tc := range map[string]struct {
		reply string
		asked bool
	}{
		"in the list":           {"**" + waitMark + " 1 waits for you**\n1. **7-day bookings get no discount.**", false},
		"in the words of it":    {"By the way, the letter to customers does not escape their name.", false},
		"not named in the text": {"All tests pass.", true},
	} {
		t.Run(name, func(t *testing.T) {
			x := homesRepo(t, "")
			sortOK(t, x, "init", "--tasks", "later")
			sortOK(t, x, "add", "Customer name in the letter is not escaped", "--why", "x")
			sortOK(t, x, "sort", "--ask", "B-1", "--kind", "task", "--owner", "Kim", "--done-when", "it is escaped")
			reply := map[string]any{"last_assistant_message": strings.Repeat("What I did. ", 30) + tc.reply}
			q := toldStop(t, x, reply)
			if tc.asked != strings.HasPrefix(q, brand.Title+`: "Customer name in the letter is not escaped" has no home yet.`) || !tc.asked && q != "" {
				t.Errorf("the question: %q", q)
			}
			if strings.Contains(q, "--told") {
				t.Errorf("it looked back when it noted the task: %q", q)
			}
			if q := toldStop(t, x, toldLong); q != "" {
				t.Errorf("asked in the next turn: %q", q)
			}
		})
	}
}

// What is not sorted at all is asked about, whatever the reply says of it.
func TestStopStillAsksAboutWhatIsNotSorted(t *testing.T) {
	x := homesRepo(t, "")
	sortOK(t, x, "init", "--tasks", "later")
	sortOK(t, x, "add", "Customer name in the letter is not escaped", "--why", "x")
	q := toldStop(t, x, map[string]any{"last_assistant_message": "The customer name in the letter is not escaped."})
	if !strings.Contains(q, "has no home yet") {
		t.Errorf("the question: %q", q)
	}
}
