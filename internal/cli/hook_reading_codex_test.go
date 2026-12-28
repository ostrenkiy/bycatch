package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// In Codex as well "What comes first?" is answered once. The lines have the forms of its versions so far.
func TestStopIsSilentAfterAQuestionInCodex(t *testing.T) {
	line := func(kind string, payload map[string]any) string {
		return readFixHookJSON(t, map[string]any{"timestamp": "2026-12-26T12:00:00Z", "type": kind, "payload": payload})
	}
	args := func(v any) string {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	asks := line("event_msg", map[string]any{"type": "user_message", "message": "What comes first?"})
	// Since Codex 0.180 at the latest, in the terminal and in the app
	newer := line("event_msg", map[string]any{"type": "item_completed", "item": map[string]any{"type": "UserMessage", "id": "1",
		"content": []map[string]any{{"type": "text", "text": "What comes first?", "text_elements": []string{}}}}})
	ran := line("event_msg", map[string]any{"type": "item_completed", "item": map[string]any{"type": "CommandExecution", "command": []string{"bash", "-c", "bycatch sort"}}})
	exec := func(cmd string) string {
		return line("response_item", map[string]any{"type": "function_call", "name": "exec_command", "arguments": args(map[string]any{"cmd": cmd})})
	}
	shell := func(cmd string) string {
		return line("response_item", map[string]any{"type": "function_call", "name": "shell", "arguments": args(map[string]any{"command": []string{"bash", "-lc", cmd}})})
	}
	local := func(cmd string) string {
		return line("response_item", map[string]any{"type": "local_shell_call", "action": map[string]any{"type": "exec", "command": []string{"bash", "-lc", cmd}}})
	}
	code := func(js string) string {
		return line("response_item", map[string]any{"type": "custom_tool_call", "name": "exec", "input": js})
	}
	output := line("response_item", map[string]any{"type": "function_call_output", "output": "ok"})
	patch := line("response_item", map[string]any{"type": "custom_tool_call", "name": "apply_patch", "input": "*** Begin Patch\n*** End Patch"})
	says := line("event_msg", map[string]any{"type": "agent_message", "message": "Fix the discount first."})

	x := sortCLI(t)
	file := filepath.Join(t.TempDir(), "rollout.jsonl")
	turn := func(lines ...string) string {
		t.Helper()
		if err := os.WriteFile(file, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		return toldStop(t, x, map[string]any{"last_assistant_message": toldLong["last_assistant_message"], "transcript_path": file})
	}
	for _, lines := range [][]string{
		{asks, exec("bycatch sort"), output, exec("cat cart.py"), output, says},
		{asks, exec("sed -n '1,120p' .agents/skills/bycatch/SKILL.md"), output, exec("bycatch sort --all && git log -5"), output, exec("cat cart.py"), output, says},
		{asks, shell("bycatch sort; git status --short"), output, shell("cat cart.py"), output, says},
		{asks, local("bycatch prime --overview"), output, local("cat cart.py"), output, says},
		{asks, code(`const r = await tools.exec_command({cmd: "bycatch sort", workdir: "/a/b"}); text(r.output)`), output, code(`text(await tools.exec_command({"cmd": 'cat cart.py'}))`), output, says},
		{asks, code("const [a, b] = await Promise.all([tools.exec_command({cmd: `bycatch sort`}), tools.exec_command({cmd: \"cat \\\"a b.py\\\"\"})])"), output, says},
		{asks, exec("bycatch check"), output, says},
		{newer, exec("bycatch sort"), ran, output, exec("cat cart.py"), output, says},
		{asks, says},
		{newer, says},
		{newer, exec("cat cart.py"), output, says, newer, exec("bycatch check"), output, says},
	} {
		if q := turn(lines...); q != "" {
			t.Errorf("asked %q after %s", q, lines)
		}
	}
	for _, lines := range [][]string{
		{asks, exec("cat cart.py"), output, exec("bycatch sort"), output, says},
		{asks, exec("bycatch sort"), output, patch, output, says},
		{asks, code(`await tools.exec_command({cmd: "bycatch sort"})`), output, code(`await tools.apply_patch("*** Begin Patch")`), output, says},
		{asks, exec("bycatch sort"), output, exec("apply_patch <<'E'\n*** Begin Patch\nE"), output, says},
		{asks, code(`const c = "bycatch " + "sort"; await tools.exec_command({cmd: c})`), output, says},
		{asks, exec("bycatch sort"), output, says, asks, exec("cat cart.py"), output, says},
		{newer, exec("bycatch sort"), ran, output, says, newer, exec("cat cart.py"), output, says},
		{exec("bycatch sort"), output, says}, // the start of the turn is not there
	} {
		x = sortCLI(t)
		if q := turn(lines...); !strings.HasPrefix(q, toldStart) {
			t.Errorf("not asked after %s", lines)
		}
	}
}
