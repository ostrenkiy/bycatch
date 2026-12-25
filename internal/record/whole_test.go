package record

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/project"
)

// All records here are made up.

const at = `"timestamp":"2026-12-03T10:00:00Z"`

func readAll(t *testing.T, harness, text string) []Message {
	t.Helper()
	file := File{Path: write(t, t.TempDir(), "r.jsonl", text), Harness: harness, Session: "by-name"}
	var out []Message
	if err := Read(file, func(m Message) error { out = append(out, m); return nil }); err != nil {
		t.Fatal(err)
	}
	return out
}

func spoken(ms []Message) string {
	var out []string
	for _, m := range ms {
		who := "agent"
		if m.Person {
			who = "person"
		}
		out = append(out, who+": "+m.Text)
	}
	return strings.Join(out, "\n")
}

func TestReadClaudeCode(t *testing.T) {
	user := func(more, content string) string {
		return `{"type":"user",` + at + `,"sessionId":"s-1","cwd":"/work/shop","gitBranch":"fix"` + more + `,"message":{"role":"user","content":` + content + "}}\n"
	}
	agent := func(content string) string {
		return `{"type":"assistant",` + at + `,"sessionId":"s-1","cwd":"/work/shop","message":{"role":"assistant","content":[` + content + "]}}\n"
	}
	long := "The export also drops the last row. I left that alone, tell me if I should fix it."
	got := readAll(t, ClaudeCode, "not JSON\n"+
		`{"type":"summary","summary":"user assistant"}`+"\n"+
		user("", `"Fix the export"`)+
		user("", `[{"type":"text","text":"<system-reminder>be nice</system-reminder>\nAnd the page"},{"type":"image"}]`)+
		user("", `[{"type":"tool_result","content":"secret output"}]`)+
		user("", `[{"type":"tool_result","content":[{"type":"text","text":"more output"}]}]`)+
		user("", `"<command-message>review</command-message>\n<command-name>/review</command-name>\n<command-args>the export</command-args>"`)+
		user("", `"<note>a tag of the person</note> stays"`)+
		user("", `"[Request interrupted by user]"`)+
		user("", `"This session is being continued from a previous conversation that ran out."`)+
		user(`,"isMeta":true`, `"meta"`)+
		user(`,"isSidechain":true`, `"a brief for a subagent"`)+
		user(`,"isCompactSummary":true`, `"a summary"`)+
		agent(`{"type":"thinking","thinking":"hm"},{"type":"text","text":"Fixed."},{"type":"tool_use","name":"Bash","input":{"command":"ls"}}`)+
		agent(`{"type":"tool_use","name":"mcp__chat__post_message","input":{"text":"`+long+`","kind":"result"}}`)+
		agent(`{"type":"tool_use","name":"ExitPlanMode","input":{"plan":"First the export, and the import some other day."}}`)+
		`{"type":"attachment",`+at+`,"sessionId":"s-1","attachment":{"type":"queued_command","commandMode":"prompt","prompt":"and check the date"}}`+"\n"+
		`{"type":"attachment",`+at+`,"sessionId":"s-1","attachment":{"type":"queued_command","commandMode":"task-notification","prompt":"done"}}`)
	want := "person: Fix the export\nperson: And the page\nperson: /review the export\nperson: <note>a tag of the person</note> stays\n" +
		"agent: Fixed.\nagent: " + long + "\nagent: First the export, and the import some other day.\nperson: and check the date"
	if spoken(got) != want {
		t.Fatalf("got\n%s\nwant\n%s", spoken(got), want)
	}
	if m := got[0]; m.Session != "s-1" || m.Dir != "/work/shop" || m.Branch != "fix" || !m.At.Equal(time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)) {
		t.Errorf("%+v", m)
	}
}

func TestReadCodex(t *testing.T) {
	message := func(role, kind, text string) string {
		return `{` + at + `,"type":"response_item","payload":{"type":"message","role":"` + role + `","content":[{"type":"` + kind + `","text":"` + text + `"}]}}` + "\n"
	}
	meta := func(id, source string) string {
		return `{` + at + `,"type":"session_meta","payload":{"id":"` + id + `","cwd":"/work/shop","source":` + source + `,"git":{"branch":"main"}}}` + "\n"
	}
	talk := message("developer", "input_text", "be careful") +
		message("user", "input_text", "# AGENTS.md instructions for /work/shop") +
		message("user", "input_text", "<environment_context>x</environment_context>") +
		`{` + at + `,"type":"event_msg","payload":{"type":"user_message","message":"Fix the login"}}` + "\n" +
		message("user", "input_text", "Fix the login") +
		`{` + at + `,"type":"turn_context","payload":{"cwd":"/work/shop/web"}}` + "\n" +
		`{` + at + `,"type":"response_item","payload":{"type":"function_call_output","output":"assistant user"}}` + "\n" +
		message("assistant", "output_text", "Done. The logout is broken too.")
	got := readAll(t, Codex, meta("own", `"cli"`)+meta("parent", `"cli"`)+talk)
	if want := "person: Fix the login\nagent: Done. The logout is broken too."; spoken(got) != want {
		t.Fatalf("got\n%s\nwant\n%s", spoken(got), want)
	}
	if got[0].Session != "own" || got[0].Dir != "/work/shop" || got[0].Branch != "main" || got[1].Dir != "/work/shop/web" {
		t.Errorf("%+v", got)
	}
	if got := readAll(t, Codex, meta("sub", `{"subagent":{"thread_spawn":{"parent_thread_id":"own","depth":1}}}`)+talk); len(got) != 0 {
		t.Errorf("a subagent's record gives %+v", got)
	}
}

func TestReadStopsAndPassesLongLines(t *testing.T) {
	line := func(s string) string { return `{"type":"user","message":{"content":"` + s + `"}}` + "\n" }
	text := line("one") + line(strings.Repeat("x", maxLine)) + line("two")
	if got := spoken(readAll(t, ClaudeCode, text)); got != "person: one\nperson: two" {
		t.Errorf("%.200s", got)
	}
	n := 0
	err := Read(File{Path: write(t, t.TempDir(), "r.jsonl", text), Harness: ClaudeCode}, func(Message) error { n++; return Stop })
	if err != nil || n != 1 {
		t.Errorf("%d messages, %v", n, err)
	}
	if Read(File{Path: filepath.Join(t.TempDir(), "gone")}, nil) == nil {
		t.Error("a record that is gone gives no error")
	}
}

func TestChanged(t *testing.T) {
	home := t.TempDir()
	const id = "0199b7c4-0000-7800-8aa1-bbab2a035a53"
	write(t, home, ".claude/projects/-work-shop/s-1.jsonl", "")
	write(t, home, ".claude/projects/-work-shop/s-1/subagents/agent-1.jsonl", "")
	write(t, home, ".claude/projects/-work-shop/agent-2.jsonl", "")
	write(t, home, ".claude/projects/-work-shop/notes.txt", "")
	old := write(t, home, ".claude/projects/-work-shop/old.jsonl", "")
	write(t, home, ".codex/sessions/2026/12/25/rollout-2026-12-25T10-00-00-"+id+".jsonl", "")
	write(t, home, ".codex/archived_sessions/rollout-2026-12-01T10-00-00-"+id[:35]+"4.jsonl", "")
	since := time.Now().Add(-time.Hour)
	if err := os.Chtimes(old, since.Add(-time.Hour), since.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	files, unread := Changed(Places(project.EnvFrom([]string{"HOME=" + home, "USERPROFILE=" + home})), since)
	var got []string
	for _, f := range files {
		got = append(got, f.Harness+" "+f.Session)
	}
	if want := "claude-code s-1,codex " + id[:35] + "4,codex " + id; strings.Join(got, ",") != want || unread != 0 {
		t.Errorf("%v, %d unread, want %s", got, unread, want)
	}
	if files, unread := Changed(Places(project.EnvFrom(nil)), since); files != nil || unread != 0 {
		t.Errorf("without a home: %v, %d", files, unread)
	}
}
