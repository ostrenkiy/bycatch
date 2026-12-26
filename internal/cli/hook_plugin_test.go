package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The program is there, the plugin of Codex is there, and nobody ran the setup.
func TestThePluginOffersTheSetup(t *testing.T) {
	x, _ := newSetupCLI(t)
	x.Dir = filepath.Join(t.TempDir(), "shop")
	if err := os.MkdirAll(filepath.Join(x.Dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	hook := func(event string) string {
		t.Helper()
		x.Stdin = leftHookInput(t, x, map[string]any{"source": "startup"})
		r := x.run("hook", event, "--harness", "codex")
		if r.Code != 0 || r.Stderr != "" {
			t.Fatalf("hook %s: exit %d\n%s", event, r.Code, r.Stderr)
		}
		return r.Stdout
	}
	if got := hook("session-start"); got != "" {
		t.Errorf("without the plugin: %q", got)
	}
	x.Env[envPluginRoot], x.Env[envPluginData] = "/plugin", filepath.Join(t.TempDir(), "data")
	if got := hook("stop"); got != "" {
		t.Errorf("the end of a turn: %q", got)
	}
	if got := hook("session-start"); !strings.Contains(got, "bycatch:setup") || strings.Count(got, "\n") != 2 {
		t.Errorf("the offer: %q", got)
	}
	if got := hook("session-start"); got != "" {
		t.Errorf("a second time: %q", got)
	}
	x.Now = testNow.Add(pluginAgain + time.Minute)
	if got := hook("session-start"); got == "" {
		t.Error("nothing after a week")
	}
	x.Now = x.Now.Add(pluginAgain + time.Minute)
	if r := x.run("setup", "--ask-first", "none"); r.Code != 0 {
		t.Fatalf("setup: %s", r.Stderr)
	}
	if got := hook("session-start"); strings.Contains(got, "bycatch:setup") {
		t.Errorf("after the setup: %q", got)
	}
	// It works only in the projects they pick now. In no other one, and in no folder without Git, the
	// plugin offers anything again.
	x.Now = x.Now.Add(pluginAgain + time.Minute)
	if got := hook("session-start"); got != "" {
		t.Errorf("in a project they did not pick: %q", got)
	}
	x.Dir = t.TempDir()
	if got := hook("session-start"); got != "" {
		t.Errorf("in a folder without Git: %q", got)
	}
}
