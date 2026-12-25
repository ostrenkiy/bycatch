package cli

import (
	"os"
	"path/filepath"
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

// In one run of six the agent only said that a proposal is ready, and nobody saw it.
func TestStopAsksForACleanUpThatWasNotSent(t *testing.T) {
	x := askedShop(t)
	ready := map[string]any{"last_assistant_message": "The clean-up is ready for your approval."}
	ask := func() { t.Helper(); sortOK(t, x, "groom", "--ask", "g.jsonl") }
	silent := func(when string, in map[string]any) {
		t.Helper()
		if q := toldStop(t, x, in); q != "" {
			t.Errorf("%s:\n%s", when, q)
		}
	}
	ask()
	if q := toldStop(t, x, ready); !strings.Contains(q, "does not have the clean-up in it") || !strings.Contains(q, "groom --ask FILE") {
		t.Errorf("not asked for it: %q", q)
	}
	// It prints the message again on the way. That is no reason to ask at the end of a later turn.
	ask()
	silent("asked twice", map[string]any{"stop_hook_active": true, "last_assistant_message": ready["last_assistant_message"]})
	silent("the turn after it", ready)

	ask()
	silent("put into another language", map[string]any{"last_assistant_message": "**Aufräumen: 4 vorher**\n\n1. **A**\n2. **B**\n3. **C**\n\nAntworte einfach."})
	ask()
	sortOK(t, x, "groom", "--count", "g.jsonl", "--yes", "1,2")
	silent("the person has answered", ready)
	sortOK(t, x, "groom", "--ask", "g.jsonl", "--show", "3")
	silent("read for itself", ready)
	ask()
	silent("a harness that does not tell the message", map[string]any{"last_assistant_message": ""})

	// In a project's thread the message goes out through a tool.
	record := filepath.Join(t.TempDir(), "session.jsonl")
	post := func(text string) map[string]any {
		t.Helper()
		line := readFixHookJSON(t, map[string]any{"type": "assistant", "message": map[string]any{"content": []any{
			map[string]any{"type": "tool_use", "name": "mcp__chat__post_message", "input": map[string]any{"text": text}}}}})
		if err := os.WriteFile(record, []byte(line+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		return map[string]any{"last_assistant_message": "I posted it.", "transcript_path": record}
	}
	silent("posted", post(sortOK(t, x, "groom", "--ask", "g.jsonl")))
	ask()
	if q := toldStop(t, x, post("It is ready.")); !strings.Contains(q, "does not have the clean-up in it") {
		t.Errorf("posted without it: %q", q)
	}
}
