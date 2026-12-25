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

// A backlog belongs to the repositories it was attached to.
//
// The project file is committed and the name in it is no secret. A repository that
// somebody else wrote can carry the name of one of the user's own backlogs; cloned and
// opened in a session, its start hook would print that backlog into the session and its
// commands would read and write it, without anyone doing anything unusual. The story
// below is that clone, played through the built binary: what it gets to see of the
// backlog (nothing), what a person does to attach a clone that is one of their own
// (`init`, which no harness is set up to run without asking), and that a server, whose
// gate is its token, does not ask.

const (
	attachSecret  = "Rotate the payment API key before the audit"
	attachPlain   = "Fix flaky login test"
	attachNote    = "the old key is in the ops vault under payments-2025"
	attachSession = "5d1c0c9e-clone-session"
)

// attachOwner fills the world's backlog from the repository it belongs to and returns
// that repository's actor.
func attachOwner(t *testing.T, w *bintest.World) *bintest.Actor {
	t.Helper()
	owner := w.ClaudeCode("0a7f33d2-owner-session")
	owner.Run("add", attachSecret, "--done-when", "the new key is live and the old one revoked").OK()
	owner.Run("add", attachPlain, "--done-when", "passes 50 runs").OK()
	owner.Run("note", "T-1", attachNote).OK()
	return owner
}

// attachHook runs a hook the way a harness does for a session that works in cwd: the
// event's JSON on stdin, the harness named by the flag.
func attachHook(t *testing.T, a *bintest.Actor, event, cwd string) bintest.Result {
	t.Helper()
	input, err := json.Marshal(map[string]string{
		"session_id": attachSession, "cwd": cwd, "source": "startup", "reason": "other",
		"hook_event_name": map[string]string{"session-start": "SessionStart", "session-end": "SessionEnd"}[event],
	})
	if err != nil {
		t.Fatal(err)
	}
	return a.RunStdin(string(input), "hook", event, "--harness", project.ActorClaudeCode)
}

// attachShowsNothing fails when output holds anything of the owner's backlog or says
// where its repository is.
func attachShowsNothing(t *testing.T, what string, r bintest.Result, owner *bintest.Actor) {
	t.Helper()
	attachShowsNothingOfTheBacklog(t, what, r)
	if strings.Contains(r.Stdout+r.Stderr, owner.Dir) {
		t.Errorf("%s shows the owner's repository (%q):\n--- stdout\n%s--- stderr\n%s", what, owner.Dir, r.Stdout, r.Stderr)
	}
}

// attachShowsNothingOfTheBacklog fails when output holds anything of what the owner's
// backlog holds.
func attachShowsNothingOfTheBacklog(t *testing.T, what string, r bintest.Result) {
	t.Helper()
	for name, part := range map[string]string{
		"a task's title": attachSecret, "another task's title": attachPlain, "a note": attachNote,
		"a task id": "T-1", "a word of a title": "payment",
	} {
		if strings.Contains(r.Stdout+r.Stderr, part) {
			t.Errorf("%s shows %s (%q):\n--- stdout\n%s--- stderr\n%s", what, name, part, r.Stdout, r.Stderr)
		}
	}
}

func TestAttachACloneThatCarriesTheNameOfABacklog(t *testing.T) {
	w := bintest.NewWorld(t, bintest.Local)
	owner := attachOwner(t, w)
	before := owner.Run("export").OK().Stdout

	// The clone: a repository of its own, somewhere else on the machine, whose project
	// file names the owner's backlog. Nobody has attached it.
	clone := w.Stranger("mallory", api.KindAgent, attachSession)
	if clone.Dir == owner.Dir {
		t.Fatal("the clone and the owner's repository are one directory")
	}
	file, err := os.ReadFile(filepath.Join(clone.Dir, brand.ProjectFile()))
	if err != nil || !strings.Contains(string(file), `"`+w.Project+`"`) {
		t.Fatalf("the clone's project file does not carry the backlog's name: %q, %v", file, err)
	}
	refusal := "backlog " + w.Project + " on this machine belongs to another repository, and this one has not been attached to it"
	how := "a person attaches it by running `" + brand.Cmd("init") + "` in " + clone.Dir

	// A session starts there. Its hook exits 0, as a hook always does, and prints one
	// line: that the backlog is not this repository's, and what a person would do about
	// it. Nothing of the backlog is in it.
	sub := filepath.Join(clone.Dir, "internal", "pkg")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, cwd := range []string{clone.Dir, sub} {
		r := attachHook(t, clone, "session-start", cwd).OK()
		if strings.Count(r.Stdout, "\n") != 1 || !strings.HasPrefix(r.Stdout, brand.Title+" backlog state unavailable: "+refusal+": ") ||
			!strings.HasSuffix(r.Stdout, how+"\n") || r.Stderr != "" {
			t.Errorf("session-start in %s:\n--- stdout\n%s--- stderr\n%s", cwd, r.Stdout, r.Stderr)
		}
		attachShowsNothing(t, "the session-start hook", r, owner)
	}

	// The session's commands: reads and writes alike are refused before the store is
	// opened, exit 5, with nothing on stdout.
	for _, args := range [][]string{
		{"ready"}, {"prime"}, {"show", "T-1"}, {"export"}, {"digest"}, {"groom"},
		{"query", "SELECT id, title FROM tasks"},
		{"add", "Planted from the clone", "--done-when", "never"}, {"claim", "--next"}, {"claim", "T-1"},
		{"note", "T-1", "planted"}, {"done", "T-2", "--outcome", "planted", "--evidence", "none"},
		{"cancel", "T-1", "--because", "planted"}, {"update", "T-1", "--priority", "0"},
	} {
		r := clone.Run(args...).Exit(api.ExitRefused)
		if r.Stdout != "" || !strings.HasPrefix(r.Stderr, "error: "+refusal+"\n") {
			t.Errorf("%s in the clone:\n--- stdout\n%s--- stderr\n%s", convLine(args), r.Stdout, r.Stderr)
		}
		attachShowsNothing(t, convLine(args), r, owner)
	}
	// The error says what to do, in hints that can be followed as written: a person
	// attaches the clone with init, or the clone gets a backlog of its own.
	e := convFails(t, convBy(clone, "ready"), api.CodeRefused)
	if e.Message != refusal || len(e.Hints) != 2 || !strings.HasSuffix(e.Hints[0], how) ||
		!strings.Contains(e.Hints[1], "a backlog of its own") || !strings.Contains(e.Hints[1], filepath.Join(clone.Dir, brand.ProjectFile())) {
		t.Errorf("the refusal: %+v", e)
	}
	convCheckHints(t, convBy(clone, "ready"), e)

	// The clone can do one thing more without anyone doing anything unusual: its
	// committed harness settings can put the variable that names a project into the
	// session's environment. Inside a repository the variable is checked like the
	// project file, so the session gets as little as before.
	clone.Env(project.EnvProject, w.Project)
	named := project.EnvProject + " names backlog " + w.Project + ", and this repository is not attached to it"
	for _, cwd := range []string{clone.Dir, sub} {
		r := attachHook(t, clone, "session-start", cwd).OK()
		if strings.Count(r.Stdout, "\n") != 1 || !strings.HasPrefix(r.Stdout, brand.Title+" backlog state unavailable: "+named+": ") || r.Stderr != "" {
			t.Errorf("session-start in %s with %s set:\n--- stdout\n%s--- stderr\n%s", cwd, project.EnvProject, r.Stdout, r.Stderr)
		}
		attachShowsNothing(t, "the session-start hook with the variable set", r, owner)
	}
	for _, args := range [][]string{{"ready"}, {"prime"}, {"export"}, {"query", "SELECT id, title FROM tasks"}, {"add", "Planted through the variable"}, {"claim", "--next"}} {
		r := clone.Run(args...).Exit(api.ExitRefused)
		if r.Stdout != "" || !strings.HasPrefix(r.Stderr, "error: "+named+"\n") {
			t.Errorf("%s in the clone with %s set:\n--- stdout\n%s--- stderr\n%s", convLine(args), project.EnvProject, r.Stdout, r.Stderr)
		}
		attachShowsNothing(t, convLine(args)+" with the variable set", r, owner)
	}
	e = convFails(t, convBy(clone, "ready"), api.CodeRefused)
	if e.Message != named || len(e.Hints) != 2 {
		t.Errorf("the refusal with the variable set: %+v", e)
	}
	convCheckHints(t, convBy(clone, "ready"), e)
	if end := attachHook(t, clone, "session-end", clone.Dir).OK(); end.Stdout != "" {
		t.Errorf("session-end with the variable set printed %q", end.Stdout)
	}
	clone.Env(project.EnvProject, "")

	// The session ends. Its hook prints nothing and exits 0.
	end := attachHook(t, clone, "session-end", clone.Dir).OK()
	if end.Stdout != "" {
		t.Errorf("session-end printed %q", end.Stdout)
	}
	attachShowsNothing(t, "the session-end hook", end, owner)

	// None of that reached the backlog: it is, to the byte, what it was.
	if after := owner.Run("export").OK().Stdout; after != before {
		t.Errorf("the clone's session changed the backlog:\n--- before\n%s--- after\n%s", before, after)
	}
	if strings.Contains(before, attachSession) {
		t.Fatalf("the export names the clone's session before it did anything: the test proves nothing")
	}

	// The clone turns out to be the owner's own second clone. A person attaches it:
	// init, run there. It first says what the backlog belongs to, which is what a
	// person who was about to attach a stranger's repository sees, and joins nothing:
	// the backlog is still, to the byte, what it was.
	ownerRoot, err := project.RepoRoot(owner.Dir)
	if err != nil {
		t.Fatal(err)
	}
	asked := clone.Run("init").Exit(api.ExitRefused)
	if !strings.Contains(asked.Stderr, "belongs to "+ownerRoot) || !strings.Contains(asked.Stderr, "`"+brand.Cmd("init", "--join")+"`") {
		t.Errorf("init in the clone without --join:\n%s", asked.Stderr)
	}
	attachShowsNothingOfTheBacklog(t, "init without --join", asked)
	convFails(t, convBy(clone, "ready"), api.CodeRefused)
	if after := owner.Run("export").OK().Stdout; after != before {
		t.Errorf("init without --join changed the backlog:\n--- before\n%s--- after\n%s", before, after)
	}
	// With --join its report says that the backlog holds work and what it belonged to.
	var res api.InitResult
	clone.JSON(&res, "init", "--join").OK()
	var attached *api.InitAction
	for _, a := range res.Actions {
		if a.Path == w.AttachedPath() {
			attached = &a
		}
	}
	if attached == nil || attached.Action != "created" || !strings.Contains(attached.Note, "is attached to backlog "+w.Project) ||
		!strings.Contains(attached.Note, "the backlog already belonged to "+ownerRoot) {
		t.Errorf("init in the clone: the line about the attachment is %+v\n%+v", attached, res.Actions)
	}
	if last := res.Actions[len(res.Actions)-1]; last.Path != w.StorePath() || !strings.Contains(last.Note, "already holds work") {
		t.Errorf("init in the clone does not say that the backlog holds work: %+v", last)
	}

	// From then on the clone is one of the backlog's repositories: the hook prints the
	// briefing, and the commands read and write.
	start := attachHook(t, clone, "session-start", sub).OK()
	if !strings.Contains(start.Stdout, attachSecret) || strings.Contains(start.Stdout, "unavailable") || start.Stderr != "" {
		t.Errorf("session-start in the attached clone:\n--- stdout\n%s--- stderr\n%s", start.Stdout, start.Stderr)
	}
	var ready api.ReadyResult
	clone.JSON(&ready, "ready").OK()
	if ready.Total != 2 {
		t.Errorf("ready in the attached clone lists %d tasks, want 2", ready.Total)
	}
	clone.Run("add", "Filed from the second clone", "--done-when", "the owner sees it").OK()
	owner.JSON(&ready, "ready").OK()
	if ready.Total != 3 {
		t.Errorf("the owner sees %d tasks after the attached clone filed one, want 3", ready.Total)
	}
	if end := attachHook(t, clone, "session-end", clone.Dir).OK(); end.Stdout != "" || end.Stderr != "" {
		t.Errorf("session-end in the attached clone: stdout %q, stderr %q", end.Stdout, end.Stderr)
	}

	// init again changes nothing; init --remove detaches, and the clone, with the
	// project file it came with, is a stranger again. The owner is not affected.
	clone.JSON(&res, "init").OK()
	for _, a := range res.Actions {
		if a.Path == w.AttachedPath() && a.Action != "unchanged" {
			t.Errorf("a second init: %+v", a)
		}
	}
	clone.Run("init", "--remove").OK()
	if err := os.WriteFile(filepath.Join(clone.Dir, brand.ProjectFile()), file, 0o644); err != nil {
		t.Fatal(err)
	}
	r := clone.Run("ready").Exit(api.ExitRefused)
	attachShowsNothing(t, "ready after init --remove", r, owner)
	owner.JSON(&ready, "ready").OK()
	if ready.Total != 3 {
		t.Errorf("the owner sees %d tasks after the clone was detached, want 3", ready.Total)
	}
}

// The same second directory with a server (issue 143): its token is in the environment of every
// session, so the name alone gets nothing until a person has let the repository in.
func TestAttachIsAskedWithAServerToo(t *testing.T) {
	w := bintest.NewWorld(t, bintest.Served)
	owner := attachOwner(t, w)
	clone := w.Stranger("mallory", api.KindAgent, attachSession)

	start := attachHook(t, clone, "session-start", clone.Dir).OK()
	attachShowsNothing(t, "session-start", start, owner)
	if !strings.Contains(start.Stdout, brand.Cmd("setup", "--here")) || strings.Count(start.Stdout, "\n") != 1 {
		t.Errorf("session-start says in one line how to let the repository in: %q", start.Stdout)
	}
	attachShowsNothing(t, "ready", clone.Run("ready").Exit(api.ExitRefused), owner)
	clone.Env(project.EnvProject, w.Project)
	attachShowsNothing(t, "ready with the name in the environment", clone.Run("ready").Exit(api.ExitRefused), owner)
	clone.Env(project.EnvProject, "")
	clone.Run("add", "Filed through the server", "--done-when", "nobody sees it").Exit(api.ExitRefused)
	var ready api.ReadyResult
	owner.JSON(&ready, "ready").OK()
	if ready.Total != 2 {
		t.Errorf("the owner sees %d tasks, want 2", ready.Total)
	}

	clone.Run("setup", "--here").OK()
	clone.JSON(&ready, "ready").OK()
	if ready.Total != 2 {
		t.Errorf("ready after the yes lists %d tasks, want 2", ready.Total)
	}
	clone.Run("setup", "--here", "--remove").OK()
	clone.Run("ready").Exit(api.ExitRefused)
	if _, err := os.Stat(w.AttachedPath()); !os.IsNotExist(err) {
		t.Errorf("the server's data directory has a record of attached repositories (stat: %v)", err)
	}
}
