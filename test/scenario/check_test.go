package scenario

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/bintest"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// "Is it working?", asked through the built binary: before the setup, after it, in a session whose
// hooks ran, and with something broken. The next step that it names is then taken.
func TestCheckOnACleanComputer(t *testing.T) {
	w := bintest.NewWorld(t, bintest.Local)
	a := w.ClaudeCode(attachSession)
	a.Env(project.EnvDataDir, filepath.Join(filepath.Dir(w.DataDir), "clean"))
	home := filepath.Join(filepath.Dir(w.ClockFile), "clean-home")
	a.Env("HOME", home)
	a.Env("PATH", filepath.Dir(bintest.Binary(t))+string(filepath.ListSeparator)+os.Getenv("PATH"))
	if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	setupRepository(t, a, "first", "https://github.com/ann/first.git")

	check := func(code int, want string, not ...string) {
		t.Helper()
		r := a.Run("check")
		if r.Code != code {
			t.Errorf("exit %d, want %d", r.Code, code)
		}
		setupSays(t, r, want, not...)
	}
	check(api.ExitFindings, "Next: run `bycatch setup`")
	if r := a.Run("setup", "--everywhere", "on", "--only", "claude", "--decisions", "files"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	check(0, "Bycatch works here.\n", "ran when this session started")

	in, _ := json.Marshal(map[string]string{"session_id": attachSession, "cwd": a.Dir, "source": "startup", "hook_event_name": "SessionStart"})
	if r := a.RunStdin(string(in), "hook", "session-start", "--harness", "claude-code"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	check(0, "ran when this session started")

	if err := os.Remove(filepath.Join(home, ".claude", "skills", "bycatch", "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	check(api.ExitFindings, "Bycatch has 1 problem here: Claude Code.")
	a.Run("setup", "--only", "claude")
	check(0, "Bycatch works here.\n")

	if runtime.GOOS != "windows" {
		a.Env("PATH", "/nowhere")
		check(api.ExitFindings, "Bycatch has 1 problem here: Program.")
	}

	r := a.Run("check", "--bogus", "--json")
	if r.Code != api.ExitUsage || !strings.Contains(r.Stdout, `"error"`) {
		t.Errorf("exit %d\n%s", r.Code, r.Stdout)
	}
}
