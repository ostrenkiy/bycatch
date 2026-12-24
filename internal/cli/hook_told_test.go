package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ostrenkiy/tq/internal/api"
	"github.com/ostrenkiy/tq/internal/brand"
	"github.com/ostrenkiy/tq/internal/rules"
)

// Issue 109: two ideas stood only in a reply. The person did not answer, and the stop hook said
// nothing, because it knew only what was in the buffer.

// toldStop is the end of a turn, and returns the question the session gets, or "".
func toldStop(t *testing.T, x *testCLI, more map[string]any) string {
	t.Helper()
	fields := map[string]any{"hook_event_name": "Stop", "stop_hook_active": false}
	for k, v := range more {
		fields[k] = v
	}
	x.Stdin = leftHookInput(t, x, fields)
	r := x.run("hook", "stop", "--harness", "codex")
	if r.Code != api.ExitOK || r.Stderr != "" {
		t.Fatalf("hook stop: exit %d, stderr %q", r.Code, r.Stderr)
	}
	if r.Stdout == "" {
		return ""
	}
	var doc map[string]string
	oneJSON(t, r.Stdout, &doc)
	if doc["decision"] != "block" {
		t.Fatalf("the hook's answer: %s", r.Stdout)
	}
	return doc["reason"]
}

var toldLong = map[string]any{"last_assistant_message": strings.Repeat("Two ideas exist only on the page. ", 10)}

const toldStart = "One question, once in a session."

func TestStopAsksOnceWhatWasOnlyTold(t *testing.T) {
	x := sortCLI(t)
	if q := toldStop(t, x, map[string]any{"last_assistant_message": "Done.", "transcript_path": nil}); q != "" {
		t.Errorf("asked after a short reply:\n%s", q)
	}
	active := map[string]any{"stop_hook_active": true, "last_assistant_message": toldLong["last_assistant_message"]}
	if q := toldStop(t, x, active); q != "" {
		t.Errorf("asked while the session goes on at a stop hook's word:\n%s", q)
	}

	// The buffer does not exist yet: nobody noted anything, which is the case that matters.
	q := toldStop(t, x, toldLong)
	if !strings.HasPrefix(q, toldStart) || !strings.Contains(q, brand.Cmd("sort", "ID", "--ask")) {
		t.Fatalf("the question:\n%s", q)
	}
	if _, err := os.Stat(sortBufferFile(x)); !os.IsNotExist(err) {
		t.Error("the question made the buffer's file")
	}
	if q := toldStop(t, x, toldLong); q != "" {
		t.Errorf("asked a second time:\n%s", q)
	}
	other := map[string]any{"session_id": "another-session", "last_assistant_message": toldLong["last_assistant_message"]}
	if q := toldStop(t, x, other); !strings.HasPrefix(q, toldStart) {
		t.Errorf("another session is not asked: %q", q)
	}
}

// A session that noted one thing can have told of four more.
func TestStopAsksBothQuestionsAtOnce(t *testing.T) {
	x := sortCLI(t)
	sortOK(t, x, "add", "Fix the flaky login test", "--why", "it fails about one run in ten")
	q := toldStop(t, x, toldLong)
	if !strings.HasPrefix(q, "This session noted 1 leftover") || !strings.Contains(q, "\n\n"+toldStart) {
		t.Errorf("the questions:\n%s", q)
	}
	if q := toldStop(t, x, toldLong); q != "" {
		t.Errorf("asked again:\n%s", q)
	}
}

// In a project's thread the reply goes out through a tool and the last message is short. The size
// of the record then says that the session did some work.
func TestStopAsksAfterMuchWorkWithAShortLastMessage(t *testing.T) {
	x := sortCLI(t)
	record := filepath.Join(t.TempDir(), "session.jsonl")
	in := map[string]any{"last_assistant_message": "I posted it.", "transcript_path": record}
	if q := toldStop(t, x, in); q != "" {
		t.Errorf("asked without a record:\n%s", q)
	}
	if err := os.WriteFile(record, make([]byte, toldRecord-1), 0o600); err != nil {
		t.Fatal(err)
	}
	if q := toldStop(t, x, in); q != "" {
		t.Errorf("asked after little work:\n%s", q)
	}
	if err := os.WriteFile(record, make([]byte, toldRecord), 0o600); err != nil {
		t.Fatal(err)
	}
	if q := toldStop(t, x, in); !strings.HasPrefix(q, toldStart) {
		t.Errorf("not asked after much work: %q", q)
	}
}

// A short session that sends its reply through a tool is asked too: the two ideas of issue 109 went
// out that way.
func TestStopAsksAfterAReplyThroughATool(t *testing.T) {
	x := sortCLI(t)
	record := filepath.Join(t.TempDir(), "session.jsonl")
	in := map[string]any{"last_assistant_message": "I posted it.", "transcript_path": record}
	long := strings.Repeat("Two ideas exist only on the page. ", 10)
	use := func(kind, tool, text string) string {
		return readFixHookJSON(t, map[string]any{"type": kind, "message": map[string]any{"content": []any{
			map[string]any{"type": "tool_use", "name": tool, "input": map[string]any{"text": text, "n": 1}},
		}}}) + "\n"
	}
	write := func(lines ...string) {
		t.Helper()
		if err := os.WriteFile(record, []byte(strings.Join(lines, "")), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	other := []string{
		"not JSON\n", `{"type":"assistant","message":{"content":"text"}}` + "\n", `{"type":"assistant","message":7}` + "\n",
		use("assistant", "Write", long), use("assistant", "mcp__docs__read", long),
		use("assistant", "mcp__chat__post_message", "Done."), use("user", "mcp__chat__post_message", long),
	}
	write(other...)
	if q := toldStop(t, x, in); q != "" {
		t.Errorf("asked although no longer reply went out:\n%s", q)
	}
	write(append(other, use("assistant", "mcp__chat__post_message", long))...)
	if q := toldStop(t, x, in); !strings.HasPrefix(q, toldStart) {
		t.Errorf("not asked after a reply through a tool: %q", q)
	}
}

func TestStopAsksWhatWasToldOnlyWhereTheRulesSaySo(t *testing.T) {
	x := sortCLI(t)
	file := rules.Path(x.Dir)
	text, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(text), "\n") {
		if strings.HasPrefix(line, "ask_told") {
			text = []byte(strings.Replace(string(text), line+"\n", "", 1))
		}
	}
	if err := os.WriteFile(file, text, 0o644); err != nil {
		t.Fatal(err)
	}
	if q := toldStop(t, x, toldLong); q != "" {
		t.Errorf("a rules file from before the setting asks:\n%s", q)
	}
}

// The advice stands where a person or a new session meets the item.
func TestAdviceStandsBesideWhatWaits(t *testing.T) {
	x := sortCLI(t)
	sortOK(t, x, "add", "Check stock in the database", "--why", "Keep: two buyers can get the last one", "--kind", "task")
	sortOK(t, x, "sort", "B-1", "--ask", "--owner", "Dana", "--done-when", "the last one is sold once")
	sortOK(t, x, "add", "Rename the cache", "--why", "Leave out: a matter of taste", "--kind", "task")
	sortOK(t, x, "sort", "B-2", "--ask", "--owner", "Dana", "--done-when", "it has a new name")
	sortOK(t, x, "add", "Not prepared", "--why", "Keep: no advice yet for a person")

	x.Stdin = leftHookInput(t, x, map[string]any{"source": "startup", "session_id": "a-new-session"})
	brief := x.run("hook", "session-start", "--harness", "claude-code").Stdout
	for name, text := range map[string]string{"the brief": brief, "sort": sortOK(t, x, "sort")} {
		if strings.Count(text, "advice: keep") != 1 || strings.Count(text, "advice: leave out") != 1 {
			t.Errorf("%s:\n%s", name, text)
		}
	}
}
