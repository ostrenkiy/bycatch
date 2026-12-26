package setup

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func cloudFiles() map[string]string {
	out := map[string]string{}
	for _, f := range CloudPlugin("1.2.3", "https://api.example/mcp") {
		out[f.Path] = f.Content
	}
	return out
}

// claude.ai refuses a plugin with a bin/ folder, and a key in it would go to everybody.
func TestTheCloudPluginBringsNoProgram(t *testing.T) {
	files := cloudFiles()
	for path := range files {
		if strings.HasPrefix(path, "bin/") || strings.HasPrefix(path, "lib/") {
			t.Error(path)
		}
	}
	for _, path := range []string{".claude-plugin/plugin.json", ".mcp.json", "hooks/hooks.json"} {
		if !json.Valid([]byte(files[path])) {
			t.Errorf("%s: %s", path, files[path])
		}
	}
	if !strings.Contains(files[".mcp.json"], `"url": "https://api.example/mcp"`) {
		t.Error(files[".mcp.json"])
	}
	for path, text := range files {
		if strings.Contains(text, CloudIsUsed) != (path == cloudHook) {
			t.Errorf("%s: the hook would take this text for the word of the connector", path)
		}
	}
}

func TestTheHooksOfTheCloudPlugin(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a cloud session runs on Linux")
	}
	dir := t.TempDir()
	script, record := filepath.Join(dir, "cloud.sh"), filepath.Join(dir, "record.jsonl")
	write := func(path, text string) {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(script, cloudFiles()[cloudHook])
	write(record, "used: "+CloudIsUsed+"\n")
	run := func(event string, in map[string]any, env ...string) string {
		t.Helper()
		data, _ := json.Marshal(in)
		cmd := exec.Command("sh", script, event)
		cmd.Env = append([]string{"PATH=/usr/bin:/bin", "TMPDIR=" + dir, "CLAUDE_CODE_REMOTE=true"}, env...)
		cmd.Stdin = strings.NewReader(string(data))
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return string(out)
	}
	stop := func(session string, more map[string]any) map[string]any {
		in := map[string]any{"session_id": session, "transcript_path": record, "stop_hook_active": false, "last_assistant_message": strings.Repeat("What I \"did\". ", 80)}
		for k, v := range more {
			in[k] = v
		}
		return in
	}

	if out := run("start", nil); !strings.Contains(out, "show_net") {
		t.Error(out)
	}
	for _, event := range []string{"start", "stop"} {
		if out := run(event, stop("home", nil), "CLAUDE_CODE_REMOTE="); out != "" {
			t.Errorf("%s speaks on a computer: %s", event, out)
		}
	}

	var said struct {
		Output struct {
			Event   string `json:"hookEventName"`
			Context string `json:"additionalContext"`
		} `json:"hookSpecificOutput"`
		Decision, Reason string
	}
	out := run("stop", stop("a", nil))
	if err := json.Unmarshal([]byte(out), &said); err != nil || said.Output.Event != "Stop" || !strings.Contains(said.Output.Context, `"Before your last message"`) {
		t.Errorf("%v: %s", err, out)
	}
	if !strings.Contains(cloudFiles()["skills/bycatch/SKILL.md"], "## Before your last message") {
		t.Error("the skill has no such part")
	}
	if out := run("stop", stop("a", nil)); out != "" {
		t.Errorf("asked twice: %s", out)
	}
	for what, more := range map[string]map[string]any{
		"goes on already": {"stop_hook_active": true},
		"a short answer":  {"last_assistant_message": "Done."},
		"no record":       {"transcript_path": filepath.Join(dir, "none")},
		"no session":      {"session_id": ""},
	} {
		if out := run("stop", stop("b", more)); out != "" {
			t.Errorf("%s: %s", what, out)
		}
	}
	write(record, strings.Repeat("x", 600_000)+"\n")
	if out := run("stop", stop("b", nil)); out != "" {
		t.Errorf("the repository does not use it: %s", out)
	}
	write(record, strings.Repeat("x", 600_000)+CloudIsUsed+"\n")
	out = run("stop", stop("b", map[string]any{"last_assistant_message": ""}))
	if err := json.Unmarshal([]byte(out), &said); err != nil || said.Decision != "block" || said.Reason == "" {
		t.Errorf("a turn without a reply: %v: %s", err, out)
	}

	// With the program and its server on the machine, the program speaks, also where a proxy holds the key.
	write(filepath.Join(dir, "bycatch"), "#!/bin/sh\n")
	os.Chmod(filepath.Join(dir, "bycatch"), 0o700)
	if out := run("start", nil, "PATH="+dir+":/usr/bin:/bin", "BYCATCH_SERVER=https://x"); out != "" {
		t.Errorf("both speak: %s", out)
	}
}
