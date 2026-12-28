package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

// fileHook is a tool that another session has just used. It returns what that session is told.
func fileHook(t *testing.T, x *testCLI, session, tool string, input, more map[string]any) string {
	t.Helper()
	fields := map[string]any{"session_id": session, "hook_event_name": "PostToolUse", "tool_name": tool, "tool_input": input}
	for k, v := range more {
		fields[k] = v
	}
	x.Stdin = leftHookInput(t, x, fields)
	r := x.run("hook", "file", "--harness", "claude-code")
	if r.Code != api.ExitOK || r.Stderr != "" {
		t.Fatalf("hook file: exit %d, stderr %q", r.Code, r.Stderr)
	}
	if r.Stdout == "" {
		return ""
	}
	var doc struct {
		Out struct{ HookEventName, AdditionalContext string } `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal([]byte(r.Stdout), &doc); err != nil || doc.Out.HookEventName != "PostToolUse" {
		t.Fatalf("the answer: %v\n%s", err, r.Stdout)
	}
	return doc.Out.AdditionalContext
}

func TestALongSessionIsReminded(t *testing.T) {
	x := sortCLI(t)
	record := filepath.Join(t.TempDir(), "s.jsonl")
	after := func(session string, size int64, more map[string]any) string {
		t.Helper()
		if err := os.WriteFile(record, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Truncate(record, size); err != nil {
			t.Fatal(err)
		}
		fields := map[string]any{"transcript_path": record}
		for k, v := range more {
			fields[k] = v
		}
		return fileHook(t, x, session, "Bash", map[string]any{"command": "go test"}, fields)
	}
	if got := after("s-1", 1000, nil); got != handText {
		t.Errorf("the first tool: %s", got)
	}
	if got := after("s-1", remindEvery-1, nil); got != "" {
		t.Errorf("a short session: %s", got)
	}
	if got := after("s-1", remindEvery, map[string]any{"agent_id": "h-1"}); got != "" {
		t.Errorf("a helper: %s", got)
	}
	if got := after("s-1", remindEvery, nil); !strings.Contains(got, brand.Cmd("add", "TITLE", "--why", "TEXT")) || len(got) > 450 {
		t.Errorf("%d characters: %s", len(got), got)
	}
	if got := after("s-1", 2*remindEvery-1, nil); got != "" {
		t.Errorf("too soon: %s", got)
	}
	if got := after("s-1", 2*remindEvery, nil); got == "" {
		t.Error("not reminded again")
	}
	if got := after("s-2", remindEvery, nil); got == "" {
		t.Error("another session is not reminded")
	}
}
