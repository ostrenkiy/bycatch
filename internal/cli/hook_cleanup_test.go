package cli

import (
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// The try on a Mac: the hook's question made the agent send the proposal a second time, reworded.
func TestStopIsSilentAfterACleanUp(t *testing.T) {
	x := askedShop(t)
	if r := x.run("groom", "--ask", "g.jsonl", "--show", "9"); r.Code == api.ExitOK {
		t.Fatal("there is no change 9")
	}
	message := map[string]any{"last_assistant_message": sortOK(t, x, "groom", "--ask", "g.jsonl")}
	sortOK(t, x, "add", "Fix the flaky login test", "--why", "it fails about one run in ten")
	other := map[string]any{"session_id": "another-session", "last_assistant_message": toldLong["last_assistant_message"]}
	if q := toldStop(t, x, other); !strings.HasPrefix(q, toldStart) {
		t.Errorf("another session is not asked: %q", q)
	}
	if q := toldStop(t, x, message); q != "" {
		t.Errorf("asked after the proposal:\n%s", q)
	}
	message["last_assistant_message"] = sortOK(t, x, "groom", "--ask", "g.jsonl", "--show", "all")
	if q := toldStop(t, x, message); q != "" {
		t.Errorf("asked after --show:\n%s", q)
	}
	// The next turn asks about what was noted, and not once more about what was told.
	q := toldStop(t, x, toldLong)
	if !strings.Contains(q, "Fix the flaky login test") || strings.Contains(q, "--told") {
		t.Errorf("the turn after it: %q", q)
	}
}

// A list that is not ready is no message, so the turn ends as any other.
func TestStopAsksAfterACleanUpThatIsNotReady(t *testing.T) {
	x := askedShop(t)
	healthWrite(t, x, "half.jsonl", strings.SplitN(askedList, "\n", 2)[0]+"\n"+askedChanges)
	if r := x.run("groom", "--ask", "half.jsonl"); r.Code != api.ExitFindings {
		t.Fatalf("exit %d\n%s", r.Code, r.Stdout)
	}
	if q := toldStop(t, x, toldLong); !strings.HasPrefix(q, toldStart) {
		t.Errorf("not asked: %q", q)
	}
}

func TestStopSaysNothingOfAPreparedCleanUp(t *testing.T) {
	x := askedShop(t)
	sortOK(t, x, "groom", "--prepared", "g.jsonl")
	if q := toldStop(t, x, toldLong); q != "" {
		t.Errorf("the run that prepared it is asked:\n%s", q)
	}
	// The next session shows it.
	x.Env[project.EnvSession] = "the-next-session"
	next := map[string]any{"session_id": "the-next-session", "last_assistant_message": sortOK(t, x, "sort", "B-1")}
	if q := toldStop(t, x, next); q != "" {
		t.Errorf("the session that shows it is asked:\n%s", q)
	}
}
