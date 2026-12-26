package cli

import (
	"strings"
	"testing"
)

// Issue 318: an agent ran `prime --mine --told` before its last message, left a note unsorted, and the
// hook named the same note again. The person read two messages about it.
func TestStopIsSilentAboutWhatTheSessionJustRead(t *testing.T) {
	x := sortCLI(t)
	sortOK(t, x, "add", "Fix the login test", "--why", "x")
	contains(t, "the look back", sortOK(t, x, "prime", "--mine", "--told"), "Fix the login test")
	if q := toldStop(t, x, toldLong); q != "" {
		t.Errorf("asked about what the session has just read: %q", q)
	}
	sortOK(t, x, "add", "Say which port is taken", "--why", "x")
	q := toldStop(t, x, toldLong)
	if !strings.Contains(q, `"Say which port is taken" has no home yet`) || strings.Contains(q, "login") {
		t.Errorf("a later note is still asked about, and it alone: %q", q)
	}
}

// Without a look back the hook asks as it always did, and `prime --mine --json` changes nothing.
func TestStopAsksWhereNobodyRead(t *testing.T) {
	x := sortCLI(t)
	sortOK(t, x, "add", "Fix the login test", "--why", "x")
	sortOK(t, x, "prime", "--mine", "--json")
	if q := toldStop(t, x, toldLong); !strings.Contains(q, "has no home yet") {
		t.Errorf("the question: %q", q)
	}
}

// Issue 105: agents put wishes of the person into a memory of their own and noted nothing. The start
// of a session and the look back both say that this is no note.
func TestAnOwnMemoryIsNoNote(t *testing.T) {
	x := sortCLI(t)
	contains(t, "the brief", sortOK(t, x, "prime"), leftMemory)
	contains(t, "the look back", sortOK(t, x, "prime", "--mine", "--told"), "stands only in a memory of your own is not noted yet")
}
