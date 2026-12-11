package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ostrenkiy/tq/internal/api"
	"github.com/ostrenkiy/tq/internal/brand"
	"github.com/ostrenkiy/tq/internal/project"
	"github.com/ostrenkiy/tq/internal/setup"
)

// A backlog remembers which repositories it belongs to (project.Admit). These tests run
// the command line in this process with the real client and a real local store: the
// rule is applied where the client is opened, which a fake client stands in for.

// attachBed is two repositories whose project files name the same backlog: the one the
// backlog belongs to, and a clone of something else that carries its name.
type attachBed struct {
	x            *testCLI
	mine, theirs string
	data         string
}

const attachTitle = "Fix flaky login test"

func newAttachBed(t *testing.T) *attachBed {
	t.Helper()
	x := newTestCLI(t)
	delete(x.Env, project.EnvProject) // the project comes from the project file
	root, err := filepath.EvalSymlinks(x.Dir)
	if err != nil {
		t.Fatal(err)
	}
	b := &attachBed{x: x, mine: filepath.Join(root, "myshop"), theirs: filepath.Join(root, "clone"), data: x.Env[project.EnvDataDir]}
	for _, repo := range []string{b.mine, b.theirs} {
		if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo, brand.ProjectFile()), []byte("project = \""+testProject+"\"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return b
}

// in runs a command line in dir with the real client.
func (b *attachBed) in(dir string, args ...string) result {
	b.x.t.Helper()
	b.x.Dir = dir
	var stdout, stderr lockedBuffer
	app := b.x.app(args, &stdout, &stderr)
	app.Client = nil // the real client, on the local store
	code := app.Run(context.Background())
	return result{Code: code, Stdout: stdout.String(), Stderr: stderr.String()}
}

// hook runs a hook for a session that works in cwd. The hook process itself runs in the
// first repository, as it may: the directory that counts is the one on stdin.
func (b *attachBed) hook(event, cwd string, args ...string) result {
	b.x.t.Helper()
	b.x.Stdin = readFixHookJSON(b.x.t, map[string]any{"session_id": "sess-clone", "cwd": cwd, "source": "startup", "reason": "other"})
	defer func() { b.x.Stdin = "" }()
	return b.in(b.mine, append([]string{"hook", event, "--harness", "claude-code"}, args...)...)
}

func (b *attachBed) record(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(project.AttachedPath(b.data, testProject))
	if err != nil {
		t.Fatalf("the record: %v", err)
	}
	return string(data)
}

// refusal is what a command from the clone prints, in text.
func (b *attachBed) refusal() string {
	init := "`" + brand.Cmd("init") + "` in " + b.theirs
	return "error: backlog " + testProject + " on this machine belongs to another repository, and this one has not been attached to it\n" +
		"  try: if this is another clone of that repository, a person attaches it by running " + init + "\n" +
		"  try: to give this repository a backlog of its own instead, change the project line in " + filepath.Join(b.theirs, brand.ProjectFile()) + " by hand to a new name, then run " + init + "\n"
}

// Rule 3: the command that creates the backlog attaches its repository; a second
// repository that carries the name is refused before the store is opened, exit 5,
// whatever the command; the environment variable is the caller's own word and is not
// checked; a database without a record is nobody's.
func TestAttachCheck(t *testing.T) {
	b := newAttachBed(t)
	mineRoot := filepath.Join(b.mine, ".git")

	// A command that does not get as far as an operation leaves no trace.
	if r := b.in(b.mine, "add"); r.Code != api.ExitUsage {
		t.Fatalf("add without a title: exit %d", r.Code)
	}
	if _, err := os.Stat(b.data); !os.IsNotExist(err) {
		t.Fatalf("a usage error created the data directory (stat: %v)", err)
	}

	// The first command creates the backlog, and the backlog is its repository's.
	if r := b.in(b.mine, "add", attachTitle, "--done-when", "passes 50 runs"); r.Code != api.ExitOK {
		t.Fatalf("the first command: exit %d\n%s%s", r.Code, r.Stdout, r.Stderr)
	}
	if got := b.record(t); got != mineRoot+"\n" {
		t.Fatalf("the record holds %q, want %q", got, mineRoot+"\n")
	}
	if info, err := os.Stat(project.AttachedPath(b.data, testProject)); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the record: %v, want a file of mode 600", err)
	}
	if r := b.in(b.mine, "ready"); r.Code != api.ExitOK || !strings.Contains(r.Stdout, attachTitle) {
		t.Fatalf("ready in the repository: exit %d\n%s%s", r.Code, r.Stdout, r.Stderr)
	}
	// From a directory inside it as well.
	sub := filepath.Join(b.mine, "src", "pkg")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if r := b.in(sub, "ready"); r.Code != api.ExitOK || !strings.Contains(r.Stdout, attachTitle) {
		t.Errorf("ready below the repository's top: exit %d\n%s%s", r.Code, r.Stdout, r.Stderr)
	}

	// The clone: every command is refused, reads and writes alike, and shows nothing.
	for _, args := range [][]string{
		{"ready"}, {"prime"}, {"show", "T-1"}, {"export"}, {"digest"}, {"query", "SELECT title FROM tasks"},
		{"add", "Planted from the clone"}, {"claim", "--next"}, {"note", "T-1", "planted"}, {"cancel", "T-1", "--because", "planted"},
		{"groom"},
	} {
		r := b.in(b.theirs, args...)
		if r.Code != api.ExitRefused || r.Stdout != "" || r.Stderr != b.refusal() {
			t.Errorf("%s in the clone: exit %d, want %d\n--- stdout\n%s--- stderr\n%s--- want stderr\n%s",
				strings.Join(args, " "), r.Code, api.ExitRefused, r.Stdout, r.Stderr, b.refusal())
		}
		j := b.in(b.theirs, append(args, "--json")...)
		if e := errorDoc(t, j.Stdout); j.Code != api.ExitRefused || e.Code != api.CodeRefused || len(e.Hints) != 2 || j.Stderr != "" {
			t.Errorf("%s --json in the clone: exit %d, %+v, stderr %q", strings.Join(args, " "), j.Code, e, j.Stderr)
		}
	}
	// Nothing was written, to the backlog or to the record.
	var ready api.ReadyResult
	oneJSON(t, b.in(b.mine, "ready", "--json").Stdout, &ready)
	if ready.Total != 1 || len(ready.Tasks) != 1 || ready.Tasks[0].Title != attachTitle {
		t.Errorf("the backlog after the clone's commands: %+v", ready)
	}
	if got := b.record(t); got != mineRoot+"\n" {
		t.Errorf("the record after the clone's commands: %q", got)
	}

	// The environment names the backlog on purpose: no check, from anywhere.
	b.x.Env[project.EnvProject] = testProject
	for _, dir := range []string{b.theirs, b.x.Env["HOME"]} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if r := b.in(dir, "ready"); r.Code != api.ExitOK || !strings.Contains(r.Stdout, attachTitle) {
			t.Errorf("with %s set, in %s: exit %d\n%s%s", project.EnvProject, dir, r.Code, r.Stdout, r.Stderr)
		}
	}
	delete(b.x.Env, project.EnvProject)
	if got := b.record(t); got != mineRoot+"\n" {
		t.Errorf("a command that named the backlog itself changed the record: %q", got)
	}

	// A database without a record: nothing says whose it is, so not even the repository
	// that made it is let in, until a person attaches it.
	if err := os.Remove(project.AttachedPath(b.data, testProject)); err != nil {
		t.Fatal(err)
	}
	if r := b.in(b.mine, "ready"); r.Code != api.ExitRefused || r.Stdout != "" || !strings.Contains(r.Stderr, "`"+brand.Cmd("init")+"` in "+b.mine) {
		t.Errorf("a database without a record: exit %d\n%s%s", r.Code, r.Stdout, r.Stderr)
	}
	if _, err := os.Stat(project.AttachedPath(b.data, testProject)); !os.IsNotExist(err) {
		t.Errorf("the refused command wrote a record (stat: %v)", err)
	}
	if r := b.in(b.mine, "init", "--only", "project"); r.Code != api.ExitOK {
		t.Fatalf("init in the repository: exit %d\n%s%s", r.Code, r.Stdout, r.Stderr)
	}
	if r := b.in(b.mine, "ready"); r.Code != api.ExitOK || !strings.Contains(r.Stdout, attachTitle) {
		t.Errorf("after init attached it again: exit %d\n%s%s", r.Code, r.Stdout, r.Stderr)
	}
}

// The second hint of the refusal, followed as written: a name of its own in the project
// file, then init. The clone has a backlog of its own and the first one is untouched.
func TestAttachHintForABacklogOfItsOwn(t *testing.T) {
	b := newAttachBed(t)
	if r := b.in(b.mine, "add", attachTitle); r.Code != api.ExitOK {
		t.Fatalf("exit %d\n%s", r.Code, r.Stderr)
	}
	if r := b.in(b.theirs, "ready"); r.Code != api.ExitRefused {
		t.Fatalf("the clone: exit %d", r.Code)
	}
	if err := os.WriteFile(filepath.Join(b.theirs, brand.ProjectFile()), []byte("project = \"clone-77aa\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if r := b.in(b.theirs, "init"); r.Code != api.ExitOK {
		t.Fatalf("init in the clone: exit %d\n%s%s", r.Code, r.Stdout, r.Stderr)
	}
	var ready api.ReadyResult
	oneJSON(t, b.in(b.theirs, "ready", "--json").Stdout, &ready)
	if ready.Total != 0 {
		t.Errorf("the clone's own backlog holds %d tasks, want none", ready.Total)
	}
	if got := b.record(t); got != filepath.Join(b.mine, ".git")+"\n" {
		t.Errorf("the first backlog's record: %q", got)
	}
}

// Rule 4: init attaches the repository it runs in and says so; --remove detaches it.
// Both can be run again.
func TestAttachInitAndRemove(t *testing.T) {
	b := newAttachBed(t)
	record := project.AttachedPath(b.data, testProject)
	mineRoot, theirRoot := filepath.Join(b.mine, ".git"), filepath.Join(b.theirs, ".git")
	if r := b.in(b.mine, "add", attachTitle, "--done-when", "passes 50 runs"); r.Code != api.ExitOK {
		t.Fatalf("exit %d\n%s", r.Code, r.Stderr)
	}

	// attachLine finds the line about the record in a result of init.
	attachLine := func(r result) *api.InitAction {
		t.Helper()
		var res api.InitResult
		oneJSON(t, r.Stdout, &res)
		if r.Code != api.ExitOK || r.Stderr != "" {
			t.Fatalf("exit %d, stderr %q", r.Code, r.Stderr)
		}
		for _, a := range res.Actions {
			if a.Path == record {
				return &a
			}
		}
		return nil
	}

	// In the repository the backlog already belongs to: nothing to change.
	a := attachLine(b.in(b.mine, "init", "--json"))
	if a == nil || a.Action != setup.ActionUnchanged || a.Note != "this repository ("+mineRoot+") is attached to backlog "+testProject {
		t.Errorf("init where the backlog was created: %+v", a)
	}

	// In the clone: attached, and the person who did it is told what the backlog
	// belonged to before, and that it holds work.
	first := b.in(b.theirs, "init", "--json")
	a = attachLine(first)
	want := "this repository (" + theirRoot + ") is attached to backlog " + testProject + "; the backlog already belonged to " + mineRoot
	if a == nil || a.Action != setup.ActionCreated || a.Note != want {
		t.Errorf("init in the clone: %+v\nwant note %q", a, want)
	}
	if !strings.Contains(first.Stdout, "already holds work") {
		t.Errorf("init in the clone does not say that the backlog holds work:\n%s", first.Stdout)
	}
	if got := b.record(t); got != mineRoot+"\n"+theirRoot+"\n" {
		t.Errorf("the record holds %q", got)
	}
	if r := b.in(b.theirs, "ready"); r.Code != api.ExitOK || !strings.Contains(r.Stdout, attachTitle) {
		t.Errorf("ready in the clone after init: exit %d\n%s%s", r.Code, r.Stdout, r.Stderr)
	}
	// Again: unchanged, and the record is as it was.
	a = attachLine(b.in(b.theirs, "init", "--json"))
	if a == nil || a.Action != setup.ActionUnchanged || a.Note != "this repository ("+theirRoot+") is attached to backlog "+testProject {
		t.Errorf("init in the clone again: %+v", a)
	}
	if got := b.record(t); got != mineRoot+"\n"+theirRoot+"\n" {
		t.Errorf("the record after a second init: %q", got)
	}
	// In text it is one line of the report, with its note under it.
	if r := b.in(b.theirs, "init"); !strings.Contains(r.Stdout, "unchanged  "+record+"\n           this repository ("+theirRoot+") is attached to backlog "+testProject+"\n") {
		t.Errorf("the report of init:\n%s", r.Stdout)
	}

	// Taking out one harness keeps the project file, and with it the attachment.
	if a := attachLine(b.in(b.theirs, "init", "--remove", "--only", "codex", "--json")); a != nil {
		t.Errorf("--remove --only codex reports on the record: %+v", a)
	}
	if r := b.in(b.theirs, "ready"); r.Code != api.ExitOK {
		t.Errorf("ready after one harness was taken out: exit %d\n%s", r.Code, r.Stderr)
	}

	// --remove detaches: the clone is refused again, the other repository is not.
	a = attachLine(b.in(b.theirs, "init", "--remove", "--json"))
	if a == nil || a.Action != setup.ActionRemoved || a.Note != "this repository ("+theirRoot+") is no longer attached to backlog "+testProject {
		t.Errorf("init --remove in the clone: %+v", a)
	}
	if got := b.record(t); got != mineRoot+"\n" {
		t.Errorf("the record after --remove: %q", got)
	}
	// Again: there is nothing left to take out, and nothing is reported or changed.
	if a := attachLine(b.in(b.theirs, "init", "--remove", "--json")); a != nil {
		t.Errorf("a second --remove reports on the record: %+v", a)
	}
	if got := b.record(t); got != mineRoot+"\n" {
		t.Errorf("the record after a second --remove: %q", got)
	}
	// The project file went with the setup. Put back as the clone brought it, the
	// clone is a stranger again.
	if err := os.WriteFile(filepath.Join(b.theirs, brand.ProjectFile()), []byte("project = \""+testProject+"\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if r := b.in(b.theirs, "ready"); r.Code != api.ExitRefused || r.Stdout != "" {
		t.Errorf("ready in the detached clone: exit %d\n%s%s", r.Code, r.Stdout, r.Stderr)
	}
	if r := b.in(b.mine, "ready"); r.Code != api.ExitOK || !strings.Contains(r.Stdout, attachTitle) {
		t.Errorf("ready in the first repository: exit %d\n%s%s", r.Code, r.Stdout, r.Stderr)
	}
}

// With a server there is no local store and no record: init writes none, and the
// commands are not checked.
func TestAttachIsNotForAServer(t *testing.T) {
	x := newTestCLI(t)
	repo := readFixInitRepo(t, x)
	readFixInitCore(t, x, api.PrimeResult{})
	x.Env[project.EnvServer] = "http://127.0.0.1:7878"
	r := x.run("init", "--project", "p", "--json")
	var res api.InitResult
	oneJSON(t, r.Stdout, &res)
	if r.Code != api.ExitOK || res.Root != repo {
		t.Fatalf("exit %d, stderr %q", r.Code, r.Stderr)
	}
	for _, a := range res.Actions {
		if strings.Contains(a.Note, "attached") {
			t.Errorf("init with a server reports an attachment: %+v", a)
		}
	}
	if _, err := os.Stat(x.Env[project.EnvDataDir]); !os.IsNotExist(err) {
		t.Errorf("init with a server created the local data directory (stat: %v)", err)
	}
}

// Rule 5: hooks never fail. From a repository that is not attached, session-start prints
// one line that says so and how a person attaches it, where it prints that the backlog
// is unavailable; session-end prints nothing. Nothing of the backlog shows, and nothing
// is done to it.
func TestAttachHooksFromARepositoryThatIsNotAttached(t *testing.T) {
	b := newAttachBed(t)
	if r := b.in(b.mine, "add", attachTitle, "--done-when", "passes 50 runs"); r.Code != api.ExitOK {
		t.Fatalf("exit %d\n%s", r.Code, r.Stderr)
	}
	said := "backlog " + testProject + " on this machine belongs to another repository, and this one has not been attached to it"
	how := "if this is another clone of that repository, a person attaches it by running `" + brand.Cmd("init") + "` in " + b.theirs

	start := b.hook(hookStart, b.theirs)
	if want := brand.Name + " backlog state unavailable: " + said + ": " + how + "\n"; start.Code != api.ExitOK || start.Stdout != want || start.Stderr != "" {
		t.Errorf("session-start: exit %d\n--- stdout\n%s--- want\n%s--- stderr\n%s", start.Code, start.Stdout, want, start.Stderr)
	}
	// From a directory inside the clone it is the same line: the directory to run init
	// in is the project file's.
	sub := filepath.Join(b.theirs, "pkg")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if deeper := b.hook(hookStart, sub); deeper.Stdout != start.Stdout || deeper.Code != api.ExitOK {
		t.Errorf("session-start below the clone's top: exit %d\n%s", deeper.Code, deeper.Stdout)
	}

	end := b.hook(hookEnd, b.theirs)
	if want := brand.Name + " hook: " + said + "\n"; end.Code != api.ExitOK || end.Stdout != "" || end.Stderr != want {
		t.Errorf("session-end: exit %d, stdout %q\n--- stderr\n%s--- want\n%s", end.Code, end.Stdout, end.Stderr, want)
	}

	// With --json the one document is the error, and the exit code is still 0.
	for _, event := range []string{hookStart, hookEnd} {
		r := b.hook(event, b.theirs, "--json")
		if e := errorDoc(t, r.Stdout); r.Code != api.ExitOK || e.Code != api.CodeRefused || e.Message != said || len(e.Hints) != 2 || e.Hints[0] != how || r.Stderr != "" {
			t.Errorf("%s --json: exit %d, %+v, stderr %q", event, r.Code, e, r.Stderr)
		}
	}
	for _, r := range []result{start, end} {
		if strings.Contains(r.Stdout+r.Stderr, attachTitle) || strings.Contains(r.Stdout+r.Stderr, b.mine) {
			t.Errorf("the hook shows something of the backlog or of its repository:\n%s%s", r.Stdout, r.Stderr)
		}
	}

	// The hooks did nothing to the backlog: no event of that session is in it.
	exported := b.in(b.mine, "export")
	if exported.Code != api.ExitOK || strings.Contains(exported.Stdout, "sess-clone") {
		t.Errorf("the clone's hooks left a trace in the backlog (exit %d):\n%s", exported.Code, exported.Stdout)
	}
	var doc json.RawMessage
	if err := json.Unmarshal([]byte(exported.Stdout), &doc); err != nil {
		t.Fatalf("export: %v", err)
	}

	// The same hooks in the repository the backlog belongs to work as ever.
	if r := b.hook(hookStart, b.mine); r.Code != api.ExitOK || !strings.Contains(r.Stdout, attachTitle) || r.Stderr != "" {
		t.Errorf("session-start in the attached repository: exit %d\n%s%s", r.Code, r.Stdout, r.Stderr)
	}
	if r := b.hook(hookEnd, b.mine); r.Code != api.ExitOK || r.Stdout != "" || r.Stderr != "" {
		t.Errorf("session-end in the attached repository: exit %d, stdout %q, stderr %q", r.Code, r.Stdout, r.Stderr)
	}

	// Once a person has attached the clone, its session gets the briefing.
	if r := b.in(b.theirs, "init", "--only", "project"); r.Code != api.ExitOK {
		t.Fatalf("init in the clone: exit %d\n%s%s", r.Code, r.Stdout, r.Stderr)
	}
	if r := b.hook(hookStart, b.theirs); r.Code != api.ExitOK || !strings.Contains(r.Stdout, attachTitle) || strings.Contains(r.Stdout, "unavailable") {
		t.Errorf("session-start in the clone after init: exit %d\n%s%s", r.Code, r.Stdout, r.Stderr)
	}
}
