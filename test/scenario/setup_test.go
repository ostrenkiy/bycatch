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

	setupSays(t, a.Run("setup", "--everywhere", "on", "--tasks", "Linear, team Web").OK(), "This computer is set up.")
	setupSays(t, a.Run("setup", "--everywhere", "on", "--tasks", "Linear, team Web").OK(), "nothing had to change")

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
	a.Run("setup", "--everywhere", "on", "--tasks", "files").OK()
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
	setupSays(t, a.Run("setup", "--everywhere", "on", "--tasks", "github").OK(), "GitHub Issues of each repository")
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

// An archive or a shared folder can bring a .git/config along, with the address of somebody's own
// repository in it. On a second computer that shares a server it has read nothing, not even at the
// start of a session, until a person said yes; and after they took that back it reads nothing again.
func TestAMadeUpAddressReadsNothingFromTheServer(t *testing.T) {
	const address, secret = "https://github.com/ann/shop.git", "The customer list is on the old disk"
	w := bintest.NewWorld(t, bintest.Served)
	computer := func(name, session string) *bintest.Actor {
		a := w.ClaudeCode(session)
		home := filepath.Join(t.TempDir(), name)
		if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o755); err != nil {
			t.Fatal(err)
		}
		a.Env("HOME", home)
		a.Env(project.EnvDataDir, filepath.Join(home, "data"))
		setupRepository(t, a, name, address)
		setupSays(t, a.Run("setup", "--everywhere", "on", "--tasks", "Linear, team Web").OK(), "needs your yes once")
		return a
	}
	first := computer("shop", "sess-1")
	setupSays(t, first.Run("setup", "--here").OK(), "uses the inbox")
	first.Run("add", secret, "--why", "Seen today.").OK()

	made := computer("unpacked", "sess-2")
	nothing := func(when string, asked bool) {
		t.Helper()
		start := attachHook(t, made, "session-start", made.Dir).OK()
		if !asked {
			// They have answered already, and a no is not asked about again.
			if out := start.Stdout + attachHook(t, made, "stop", made.Dir).Stdout; out != "" {
				t.Errorf("%s: the hooks speak:\n%s", when, out)
			}
		} else if !strings.Contains(start.Stdout, project.LetInCommand()) {
			t.Errorf("%s: the start of a session does not say what a person can do:\n%s", when, start.Stdout)
		}
		runs := []bintest.Result{start, attachHook(t, made, "stop", made.Dir), attachHook(t, made, "session-end", made.Dir)}
		for _, line := range []string{"sort", "sort --json", "sort --show B-1", "sort --mine", "sort --done B-1", "sort --drop B-1", "prime", "prime --overview", "prime --caught", "prime --mine", "groom", "health", "lookback"} {
			runs = append(runs, made.Run(strings.Fields(line)...))
		}
		// Its own note waits, and is no yes. After a no there is none.
		note := made.Run("add", "A note of its own", "--why", "It comes first.")
		if asked != (note.Code == 0) {
			t.Errorf("%s: add: exit %d\n%s", when, note.Code, note.Stderr)
		}
		runs = append(runs, note, made.Run("sort"))
		for _, r := range runs {
			if strings.Contains(r.Stdout+r.Stderr, secret) {
				t.Errorf("%s: a repository that nobody let in reads the inbox:\n%s%s", when, r.Stdout, r.Stderr)
			}
		}
		setupSays(t, first.Run("sort").OK(), secret, "A note of its own")
	}
	nothing("before the yes", true)
	setupSays(t, made.Run("setup", "--here").OK(), "1 note that waited is in it now")
	setupSays(t, attachHook(t, made, "session-start", made.Dir).OK(), secret)

	first.Run("sort", "--done", "B-2").OK()
	made.Run("setup", "--here", "--remove").OK()
	nothing("after the yes was taken back", false)
}

// What a version before the file let-in had let in by itself is asked about once, with a server. Until
// then its notes wait, and none is lost.
func TestAnUpdateAsksOnceAndLosesNothing(t *testing.T) {
	const old, waits = "Noted before the update", "Noted after the update"
	w := bintest.NewWorld(t, bintest.Served)
	a := w.ClaudeCode("sess-1")
	home := t.TempDir()
	a.Env("HOME", home)
	a.Env(project.EnvDataDir, filepath.Join(home, "data"))
	setupRepository(t, a, "shop", "")
	a.Run("init", "--only", "claude", "--tasks", "files").OK()
	a.Run("add", old, "--why", "Seen.").OK()
	word, err := filepath.Glob(filepath.Join(home, "data", "*", "let-in"))
	if err != nil || len(word) != 1 {
		t.Fatalf("whom a person let in: %v, %v", word, err)
	}
	if err := os.Remove(word[0]); err != nil {
		t.Fatal(err)
	}
	setupSays(t, attachHook(t, a, "session-start", a.Dir).OK(), "An agent asks them now", old)
	setupSays(t, a.Run("add", waits, "--why", "Seen too.").OK(), "An agent asks them now")
	setupSays(t, attachHook(t, a, "session-start", a.Dir).OK(), "1 note", old)
	setupSays(t, a.Run("setup", "--here").OK(), "1 note that waited is in it now")
	r := attachHook(t, a, "session-start", a.Dir).OK()
	setupSays(t, r, old, project.LetInCommand())
	setupSays(t, r, waits)
}

// An inbox whose last repository was taken out keeps its notes, and another repository that says the
// same project name does not get them by itself.
func TestAnInboxThatNobodyHasIsNotFreeToTake(t *testing.T) {
	const secret = "The customer list is on the old disk"
	w := bintest.NewWorld(t, bintest.Local)
	first, second := w.ClaudeCode("sess-1"), w.ClaudeCode("sess-2")
	home := t.TempDir()
	for name, a := range map[string]*bintest.Actor{"one": first, "two": second} {
		a.Env("HOME", home)
		a.Env(project.EnvDataDir, filepath.Join(home, "data"))
		setupRepository(t, a, name, "")
	}
	// Both come with their files, as clones do. `init` would make an inbox of its own.
	made := w.ClaudeCode("sess-3")
	made.Env("HOME", home)
	made.Env(project.EnvDataDir, filepath.Join(t.TempDir(), "data"))
	setupRepository(t, made, "made", "")
	made.Run("init", "--only", "claude", "--tasks", "files").OK()
	for _, file := range []string{brand.ProjectFile(), brand.RulesFile()} {
		text, err := os.ReadFile(filepath.Join(made.Dir, file))
		if err != nil {
			t.Fatal(err)
		}
		for _, a := range []*bintest.Actor{first, second} {
			if err := os.WriteFile(filepath.Join(a.Dir, file), text, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	first.Run("add", secret, "--why", "Seen today.").OK()
	setupSays(t, first.Run("sort").OK(), secret)
	first.Run("setup", "--here", "--remove").OK()

	for _, line := range []string{"sort", "sort B-1", "sort --json", "prime", "add Another --why Because", "sort"} {
		r := second.Run(strings.Fields(line)...)
		if out := r.Stdout + r.Stderr; strings.Contains(out, secret) || !strings.Contains(out, "bycatch init") && !strings.Contains(out, project.LetInCommand()) {
			t.Errorf("%s in another repository: want a refusal with the way in:\n%s", line, out)
		}
	}
	start := attachHook(t, second, "session-start", second.Dir).OK()
	if strings.Contains(start.Stdout, secret) {
		t.Errorf("the start of a session shows it:\n%s", start.Stdout)
	}
	first.Run("setup", "--here").OK()
	setupSays(t, first.Run("sort").OK(), secret)
}

// Somebody tries it in one project. In every other one there is not a word of it and no note, until
// they choose that one too; and without a file in any.
func TestAPersonChoosesTheProjects(t *testing.T) {
	for _, mode := range []bintest.Mode{bintest.Local, bintest.Served} {
		w := bintest.NewWorld(t, mode)
		a := w.ClaudeCode(attachSession)
		home := t.TempDir()
		data := filepath.Join(home, "data")
		a.Env("HOME", home)
		a.Env(project.EnvDataDir, data)
		if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o755); err != nil {
			t.Fatal(err)
		}
		setupRepository(t, a, "work", "https://github.com/firm/work.git")
		setupSays(t, a.Run("setup", "--tasks", "files").OK(), "works only in projects you choose", "Every Git repository")
		silent := func(when string) {
			t.Helper()
			for _, event := range []string{"session-start", "file", "stop", "session-end"} {
				if r := attachHook(t, a, event, a.Dir).OK(); r.Stdout+r.Stderr != "" {
					t.Errorf("%s: %s speaks:\n%s%s", when, event, r.Stdout, r.Stderr)
				}
			}
			r := a.Run("add", "A leftover", "--why", "The skill is there in every project.")
			if r.Code == 0 || !strings.Contains(r.Stderr, "notes nothing here and does not bring it up") {
				t.Errorf("%s: add: exit %d\n%s", when, r.Code, r.Stderr)
			}
			setupSays(t, a.Run("check"), "you have not chosen this project")
			setupUntouched(t, a)
		}
		silent("before any choice")

		setupRepository(t, a, "pet", "https://github.com/ann/pet.git")
		setupSays(t, a.Run("setup", "--here").OK(), "No file was written into it.")
		a.Run("add", "Fix the login test", "--why", "Fails 1 in 10.").OK()
		setupSays(t, attachHook(t, a, "session-start", a.Dir).OK(), "Fix the login test")
		setupUntouched(t, a)
		setupSays(t, a.Run("setup", "--tasks", "files").OK(), "works in 1 project you chose")

		setupRepository(t, a, "work", "https://github.com/firm/work.git")
		silent("with another one chosen")
		a.Run("setup", "--here").OK()
		setupSays(t, attachHook(t, a, "session-start", a.Dir).OK(), "0 unsorted", "that waited")
		a.Run("setup", "--here", "--remove").OK()
		silent("after a no")

		// Where all are on, turning back keeps those in use.
		a.Run("setup", "--everywhere", "on").OK()
		setupRepository(t, a, "third", "https://github.com/ann/third.git")
		if r := attachHook(t, a, "session-start", a.Dir).OK(); r.Stdout == "" {
			t.Error("everywhere: silent")
		}
		a.Run("setup", "--everywhere", "off").OK()
		silent("turned back")
		setupRepository(t, a, "pet", "https://github.com/ann/pet.git")
		setupSays(t, attachHook(t, a, "session-start", a.Dir).OK(), "Fix the login test")
	}
}

// A computer that was set up before one could choose has no word on it. There an update takes nothing
// from anybody: every repository goes on having its inbox, also after the setup ran again.
func TestAnUpdateSilencesNoRepository(t *testing.T) {
	w := bintest.NewWorld(t, bintest.Local)
	a := w.ClaudeCode(attachSession)
	home := t.TempDir()
	data := filepath.Join(home, "data")
	a.Env("HOME", home)
	a.Env(project.EnvDataDir, data)
	if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	setupRepository(t, a, "site", "")
	a.Run("setup", "--tasks", "files").OK()
	if err := os.Remove(filepath.Join(data, ".only-chosen")); err != nil { // as v0.7.0 left it
		t.Fatal(err)
	}
	setupSays(t, attachHook(t, a, "session-start", a.Dir).OK(), "0 unsorted")
	setupSays(t, a.Run("setup").OK(), "Every Git repository")
	setupSays(t, attachHook(t, a, "session-start", a.Dir).OK(), "0 unsorted")
	a.Run("add", "A leftover", "--why", "Seen.").OK()
}

// A machine in a cloud is new for each session. Its script names the repositories, and that is the choice.
func TestTheListOfACloudIsAChoice(t *testing.T) {
	w := bintest.NewWorld(t, bintest.Local)
	a := w.ClaudeCode(attachSession)
	home := t.TempDir()
	a.Env("HOME", home)
	a.Env(project.EnvDataDir, filepath.Join(home, "data"))
	if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	a.Run("setup", "--trust", "https://github.com/ann/shop.git").OK()
	a.Run("setup", "--tasks", "files").OK()
	setupRepository(t, a, "shop", "https://github.com/ann/shop.git")
	setupSays(t, attachHook(t, a, "session-start", a.Dir).OK(), "0 unsorted")
	setupRepository(t, a, "other", "https://github.com/ann/other.git")
	if r := attachHook(t, a, "session-start", a.Dir).OK(); r.Stdout != "" {
		t.Errorf("another one speaks:\n%s", r.Stdout)
	}
}
