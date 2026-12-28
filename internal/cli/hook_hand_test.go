package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/brand"
)

// Issue 411: a session that was asked at its end wrote the same answer twice. It gets the question beside its
// first tool, and the end of the turn is quiet then.
func TestTheQuestionComesWithTheFirstTool(t *testing.T) {
	x := sortCLI(t)
	run := map[string]any{"command": "go test"}
	if got := fileHook(t, x, "s-1", "Bash", run, map[string]any{"agent_id": "h-1"}); got != "" {
		t.Errorf("a helper is asked: %s", got)
	}
	got := fileHook(t, x, "s-1", "Bash", run, nil)
	if got != handText || !strings.Contains(got, brand.Cmd("prime", "--mine", "--told")) || len(got) > 750 {
		t.Errorf("the first tool, %d characters: %s", len(got), got)
	}
	if got := fileHook(t, x, "s-1", "Bash", run, nil); got != "" {
		t.Errorf("asked a second time: %s", got)
	}
	end := map[string]any{"session_id": "s-1", "last_assistant_message": toldLong["last_assistant_message"]}
	if q := toldStop(t, x, end); q != "" {
		t.Errorf("asked again at the end of the turn: %s", q)
	}

	// What it noted and did not sort is still named there.
	x.Env["BYCATCH_SESSION"] = "s-1"
	sortOK(t, x, "add", "Fix the flaky login test", "--why", "it fails about one run in ten")
	if q := toldStop(t, x, end); !strings.Contains(q, "has no home yet") || strings.Contains(q, "--told") {
		t.Errorf("with a note: %q", q)
	}

	// Hours later it is asked again.
	x.Now = testNow.Add(toldAgain)
	defer func(d time.Duration) { hookOnceFor = d }(hookOnceFor)
	hookOnceFor = 0
	if got := fileHook(t, x, "s-1", "Bash", run, nil); got != handText {
		t.Errorf("after hours: %q", got)
	}
}

func TestASessionWithoutTheQuestionIsAskedAtTheEnd(t *testing.T) {
	x := sortCLI(t)
	// It used no tool that the hook sees.
	if q := toldStop(t, x, toldLong); !strings.HasPrefix(q, toldStart) {
		t.Errorf("without a tool: %q", q)
	}
	// Asked at the end, it gets no second question with its next tool.
	session := x.Env["BYCATCH_SESSION"]
	x.Stdin = leftHookInput(t, x, map[string]any{"hook_event_name": "PostToolUse"})
	if got := sortOK(t, x, "hook", "file", "--harness", "claude-code"); got != "" {
		t.Errorf("asked twice (%s): %s", session, got)
	}
	// Codex runs the hook only after a change, and keeps the question at the end.
	x.Stdin = leftHookInput(t, x, map[string]any{"session_id": "in-codex", "hook_event_name": "PostToolUse"})
	if got := sortOK(t, x, "hook", "file", "--harness", "codex"); got != "" {
		t.Errorf("Codex: %s", got)
	}
	if q := toldStop(t, x, map[string]any{"session_id": "in-codex", "last_assistant_message": toldLong["last_assistant_message"]}); !strings.HasPrefix(q, toldStart) {
		t.Errorf("Codex at the end: %q", q)
	}
}

// A session that has grown long since then is asked at the end as before: the question is far away.
func TestALongSessionIsAskedAtTheEndToo(t *testing.T) {
	x := sortCLI(t)
	record := filepath.Join(t.TempDir(), "s.jsonl")
	size := func(n int64) map[string]any {
		if err := os.WriteFile(record, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Truncate(record, n); err != nil {
			t.Fatal(err)
		}
		return map[string]any{"session_id": "s-1", "transcript_path": record, "last_assistant_message": toldLong["last_assistant_message"]}
	}
	if got := fileHook(t, x, "s-1", "Bash", nil, size(1000)); got != handText {
		t.Fatalf("the first tool: %q", got)
	}
	if q := toldStop(t, x, size(toldRecord)); q != "" {
		t.Errorf("still short: %q", q)
	}
	if q := toldStop(t, x, size(1000+toldRecord)); !strings.HasPrefix(q, toldStart) {
		t.Errorf("long: %q", q)
	}
}

func TestTheQuestionNeedsTheRule(t *testing.T) {
	x := sortCLI(t)
	file := filepath.Join(x.Dir, brand.RulesFile())
	text, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(strings.Replace(string(text), "ask_told = true", "ask_told = false", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := fileHook(t, x, "s-1", "Bash", nil, nil); got != "" {
		t.Errorf("asked although it is switched off: %s", got)
	}
}
