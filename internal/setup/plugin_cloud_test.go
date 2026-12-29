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
	// A word at the end of a turn made the agent write its whole answer again, although it was told to say nothing.
	if strings.Contains(files["hooks/hooks.json"], "Stop") {
		t.Error(files["hooks/hooks.json"])
	}
}

func TestTheHookOfTheCloudPlugin(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a cloud session runs on Linux")
	}
	dir := t.TempDir()
	script, program := filepath.Join(dir, "cloud.sh"), filepath.Join(dir, "bycatch")
	for path, text := range map[string]string{script: cloudFiles()[cloudHook], program: "#!/bin/sh\n"} {
		if err := os.WriteFile(path, []byte(text), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	run := func(env ...string) string {
		t.Helper()
		cmd := exec.Command("sh", script)
		cmd.Env = append([]string{"PATH=/usr/bin:/bin", "CLAUDE_CODE_REMOTE=true"}, env...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return string(out)
	}
	if out := run(); !strings.Contains(out, "show_net") || !strings.Contains(out, "`git remote get-url origin`") {
		t.Error(out)
	}
	// Only the sign of a project adds to it. Every other session reads what it read before.
	alone, project := run(), run("CLAUDE_CODE_PROJECTS_SESSION=1")
	if strings.Contains(alone, "coordinator") || !strings.HasPrefix(project, alone) || !strings.Contains(project, "If you are the coordinator") {
		t.Errorf("alone:\n%s\nin a project:\n%s", alone, project)
	}
	if out := run("CLAUDE_CODE_PROJECTS_SESSION=0"); out != alone {
		t.Error(out)
	}
	if out := run("CLAUDE_CODE_REMOTE="); out != "" {
		t.Errorf("it speaks on a computer: %s", out)
	}
	// With the program and its server on the machine, the program speaks, also where a proxy holds the key.
	if out := run("PATH="+dir+":/usr/bin:/bin", "BYCATCH_SERVER=https://x"); out != "" {
		t.Errorf("both speak: %s", out)
	}
}
