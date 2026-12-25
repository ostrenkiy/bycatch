package scenario

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/bintest"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// setupRepository makes a repository beside the actor, with nothing of ours in it, and moves the
// actor there.
func setupRepository(t *testing.T, a *bintest.Actor, name, address string) {
	t.Helper()
	dir := filepath.Join(filepath.Dir(a.Dir), name)
	git := filepath.Join(dir, ".git")
	if err := os.MkdirAll(git, 0o755); err != nil {
		t.Fatal(err)
	}
	config := "[core]\n\tbare = false\n"
	if address != "" {
		config += "[remote \"origin\"]\n\turl = " + address + "\n"
	}
	for file, text := range map[string]string{"HEAD": "ref: refs/heads/main\n", "config": config} {
		if err := os.WriteFile(filepath.Join(git, file), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a.Dir = dir
}

// setupUntouched fails when a working tree holds anything but its .git.
func setupUntouched(t *testing.T, a *bintest.Actor) {
	t.Helper()
	entries, err := os.ReadDir(a.Dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != ".git" {
			t.Errorf("%s was written into the repository %s", e.Name(), filepath.Base(a.Dir))
		}
	}
}

func setupSays(t *testing.T, r bintest.Result, want string, not ...string) {
	t.Helper()
	if !strings.Contains(r.Stdout, want) {
		t.Errorf("want %q:\n%s%s", want, r.Stdout, r.Stderr)
	}
	for _, s := range not {
		if strings.Contains(r.Stdout, s) {
			t.Errorf("not wanted %q:\n%s", s, r.Stdout)
		}
	}
}

// The first day with Bycatch, played through the built binary: one command for the computer, a
// catch in a first repository, a second repository that needs nothing, and everything out again.
func TestSetupOnACleanComputer(t *testing.T) {
	w := bintest.NewWorld(t, bintest.Local)
	a := w.ClaudeCode(attachSession)
	data := filepath.Join(filepath.Dir(w.DataDir), "clean")
	a.Env(project.EnvDataDir, data)
	home := filepath.Join(filepath.Dir(w.ClockFile), "clean-home")
	a.Env("HOME", home)
	settings := filepath.Join(home, ".claude", "settings.json")
	const mine = "{\"model\": \"opus\"}\n"
	if err := os.MkdirAll(filepath.Dir(settings), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settings, []byte(mine), 0o644); err != nil {
		t.Fatal(err)
	}

	// Before: a repository without our files is nobody's business.
	setupRepository(t, a, "site", "https://github.com/ann/site.git")
	if r := attachHook(t, a, "session-start", a.Dir).OK(); r.Stdout != "" {
		t.Errorf("the hook speaks before the setup: %s", r.Stdout)
	}
	if r := a.JSON(nil, "setup", "--here"); r.Err() == nil || r.Err().Code != api.CodeNotFound {
		t.Errorf("setup --here before the setup: exit %d", r.Code)
	}

	setupSays(t, a.Run("setup", "--tasks", "Linear, team Web").OK(), "This computer is set up.")
	setupSays(t, a.Run("setup", "--tasks", "Linear, team Web").OK(), "nothing had to change")

	// The first catch.
	setupSays(t, a.Run("add", "Fix the login test", "--why", "Fails 1 in 10.", "--kind", "task").OK(), "noted")
	setupSays(t, attachHook(t, a, "session-start", a.Dir).OK(), "Fix the login test")
	stop, err := json.Marshal(map[string]any{"session_id": attachSession, "cwd": a.Dir, "hook_event_name": "Stop", "last_assistant_message": "done"})
	if err != nil {
		t.Fatal(err)
	}
	if r := a.RunStdin(string(stop), "hook", "stop", "--harness", project.ActorClaudeCode); !strings.Contains(r.Stdout+r.Stderr, "Fix the login test") {
		t.Errorf("the end of the turn does not ask about the note:\n%s%s", r.Stdout, r.Stderr)
	}
	setupSays(t, a.Run("sort").OK(), "Fix the login test")
	setupUntouched(t, a)

	// A second repository needs nothing and sees nothing of the first.
	setupRepository(t, a, "app", "")
	setupSays(t, attachHook(t, a, "session-start", a.Dir).OK(), "0 unsorted", "login test")
	a.Run("add", "Use UTC", "--why", "Two clocks disagreed.", "--kind", "decision").OK()
	setupUntouched(t, a)

	// Another copy of the first is asked about, once.
	setupRepository(t, a, "site-again", "git@github.com:ann/site.git")
	if r := attachHook(t, a, "session-start", a.Dir).OK(); strings.Contains(r.Stdout, "login test") {
		t.Errorf("a second repository with the address reads the inbox unasked:\n%s", r.Stdout)
	}
	a.Run("setup", "--here").OK()
	setupSays(t, attachHook(t, a, "session-start", a.Dir).OK(), "Fix the login test")
	setupUntouched(t, a)

	// A repository with rules of its own keeps them.
	setupRepository(t, a, "team", "")
	a.Run("init", "--tasks", "files", "--decisions", "files").OK()
	a.Run("add", "Retry the webhook", "--why", "It gave up.", "--kind", "task").OK()
	setupSays(t, a.Run("sort", "B-1", "--send", "--owner", "ann", "--done-when", "it retries").OK(), "docs/tasks/", "Linear")

	// And out again. The notes stay.
	setupSays(t, a.Run("setup", "--remove", "--keep-program").OK(), "is taken out of your settings")
	if text, err := os.ReadFile(settings); err != nil || string(text) != mine {
		t.Errorf("the settings are %q, %v", text, err)
	}
	if _, err := os.Stat(filepath.Join(data, brand.RulesFile())); !os.IsNotExist(err) {
		t.Errorf("the rules are still there: %v", err)
	}
	setupRepository(t, a, "app", "")
	if r := attachHook(t, a, "session-start", a.Dir).OK(); r.Stdout != "" {
		t.Errorf("the hook speaks after --remove: %s", r.Stdout)
	}
	a.Run("setup", "--tasks", "files").OK()
	setupSays(t, attachHook(t, a, "session-start", a.Dir).OK(), "Use UTC")
}

// Tasks to GitHub Issues for the whole computer: each repository has issues of its own, somebody
// else's included. The agent, which makes them, is told to look first whether the person may.
func TestSetupWithTheIssuesOfEachRepository(t *testing.T) {
	w := bintest.NewWorld(t, bintest.Local)
	a := w.ClaudeCode(attachSession)
	a.Env(project.EnvDataDir, filepath.Join(filepath.Dir(w.DataDir), "clean"))
	home := filepath.Join(filepath.Dir(w.ClockFile), "clean-home")
	a.Env("HOME", home)
	if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	const look = "Only if the person may change this repository."
	setupRepository(t, a, "site", "https://github.com/somebody/site.git")
	setupSays(t, a.Run("setup", "--tasks", "github").OK(), "GitHub Issues of each repository")
	a.Run("add", "Fix the login test", "--why", "Fails 1 in 10.", "--kind", "task").OK()
	setupSays(t, a.Run("sort", "B-1", "--send", "--owner", "ann", "--done-when", "it passes").OK(), "B-1", look)
	setupSays(t, a.Run("sort", "B-1", "--yes", "--by", "ann").OK(), "goes to: GitHub Issues of this repository\n"+look)
	setupUntouched(t, a)

	// A repository whose own rules say so has chosen it.
	setupRepository(t, a, "team", "https://github.com/ann/team.git")
	a.Run("init", "--tasks", "github").OK()
	a.Run("add", "Fix the login test", "--why", "Fails 1 in 10.", "--kind", "task").OK()
	setupSays(t, a.Run("sort", "B-1", "--send", "--owner", "ann", "--done-when", "it passes").OK(), "goes to: GitHub Issues of this repository\n", look)
}
