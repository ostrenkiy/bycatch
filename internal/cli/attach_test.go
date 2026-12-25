package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/project"
	"github.com/ostrenkiy/bycatch/internal/setup"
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
	// Windows reports every file as 0666: it has no permission bits to look at.
	if info, err := os.Stat(project.AttachedPath(b.data, testProject)); err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o600) {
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

	// The variable that names the backlog. Outside any git repository it is the
	// caller's own word: no check. Inside one it is not enough, since a repository's
	// committed harness settings can set it: the clone is refused as before, in words
	// that say what named the backlog, and the attached repository goes on.
	b.x.Env[project.EnvProject] = testProject
	outside := b.x.Env["HOME"]
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{outside, b.mine, sub} {
		if r := b.in(dir, "ready"); r.Code != api.ExitOK || !strings.Contains(r.Stdout, attachTitle) {
			t.Errorf("with %s set, in %s: exit %d\n%s%s", project.EnvProject, dir, r.Code, r.Stdout, r.Stderr)
		}
	}
	named := "error: " + project.EnvProject + " names backlog " + testProject + ", and this repository is not attached to it\n" +
		"  try: run the command from a directory outside any git repository: there " + project.EnvProject + " is not checked\n" +
		"  try: or run it in a repository the backlog is attached to\n"
	for _, args := range [][]string{{"ready"}, {"export"}, {"add", "Planted from the clone"}, {"query", "SELECT title FROM tasks"}} {
		r := b.in(b.theirs, args...)
		if r.Code != api.ExitRefused || r.Stdout != "" || r.Stderr != named {
			t.Errorf("with %s set, %s in the clone: exit %d, want %d\n--- stdout\n%s--- stderr\n%s--- want stderr\n%s",
				project.EnvProject, strings.Join(args, " "), r.Code, api.ExitRefused, r.Stdout, r.Stderr, named)
		}
	}
	// The hooks follow the same rule, and still never fail.
	start := b.hook(hookStart, b.theirs)
	if want := brand.Title + " backlog state unavailable: " + project.EnvProject + " names backlog " + testProject + ", and this repository is not attached to it: " +
		"run the command from a directory outside any git repository: there " + project.EnvProject + " is not checked\n"; start.Code != api.ExitOK || start.Stdout != want || start.Stderr != "" {
		t.Errorf("session-start in the clone with %s set: exit %d\n--- stdout\n%s--- want\n%s--- stderr\n%s", project.EnvProject, start.Code, start.Stdout, want, start.Stderr)
	}
	if end := b.hook(hookEnd, b.theirs); end.Code != api.ExitOK || end.Stdout != "" || strings.Contains(end.Stderr, attachTitle) {
		t.Errorf("session-end in the clone with %s set: exit %d, stdout %q, stderr %q", project.EnvProject, end.Code, end.Stdout, end.Stderr)
	}
	delete(b.x.Env, project.EnvProject)
	oneJSON(t, b.in(b.mine, "ready", "--json").Stdout, &ready)
	if ready.Total != 1 {
		t.Errorf("the backlog after the clone named it through the environment: %+v", ready)
	}
	if got := b.record(t); got != mineRoot+"\n" {
		t.Errorf("commands that named the backlog through the environment changed the record: %q", got)
	}

	// The record counts without the database: with the database gone, the clone does
	// not get to create the backlog anew and attach itself.
	stores, err := filepath.Glob(project.StorePath(b.data, testProject) + "*")
	if err != nil || len(stores) == 0 {
		t.Fatalf("the store's files: %v, %v", stores, err)
	}
	for _, f := range stores {
		if err := os.Remove(f); err != nil {
			t.Fatal(err)
		}
	}
	if r := b.in(b.theirs, "ready"); r.Code != api.ExitRefused || r.Stdout != "" || r.Stderr != b.refusal() {
		t.Errorf("the clone, with a record and no database: exit %d\n%s%s", r.Code, r.Stdout, r.Stderr)
	}
	if _, err := os.Stat(project.StorePath(b.data, testProject)); !os.IsNotExist(err) {
		t.Errorf("the refused command created a database (stat: %v)", err)
	}
	if got := b.record(t); got != mineRoot+"\n" {
		t.Errorf("the record after that: %q", got)
	}
	if r := b.in(b.mine, "add", attachTitle, "--done-when", "passes 50 runs"); r.Code != api.ExitOK {
		t.Fatalf("the repository on the record, creating the database again: exit %d\n%s%s", r.Code, r.Stdout, r.Stderr)
	}

	// A database without a record: nothing says whose it is, so not even the repository
	// that made it is let in, until a person attaches it.
	if err := os.Remove(project.AttachedPath(b.data, testProject)); err != nil {
		t.Fatal(err)
	}
	// It is not said to be another repository's: most likely it is this one's, from
	// before backlogs kept a record.
	noRecord := "error: backlog " + testProject + " on this machine has no record of its repositories yet, so this one is not attached to it\n" +
		"  try: if this is the backlog's repository, a person attaches it by running `" + brand.Cmd("init") + "` in " + b.mine + " once\n" +
		"  try: to give this repository a backlog of its own instead, change the project line in " + filepath.Join(b.mine, brand.ProjectFile()) + " by hand to a new name, then run `" + brand.Cmd("init") + "` in " + b.mine + "\n"
	if r := b.in(b.mine, "ready"); r.Code != api.ExitRefused || r.Stdout != "" || r.Stderr != noRecord {
		t.Errorf("a database without a record: exit %d\n--- stdout\n%s--- stderr\n%s--- want stderr\n%s", r.Code, r.Stdout, r.Stderr, noRecord)
	}
	if r := b.hook(hookStart, b.mine); r.Code != api.ExitOK || r.Stderr != "" ||
		r.Stdout != brand.Title+" backlog state unavailable: backlog "+testProject+" on this machine has no record of its repositories yet, so this one is not attached to it: "+
			"if this is the backlog's repository, a person attaches it by running `"+brand.Cmd("init")+"` in "+b.mine+" once\n" {
		t.Errorf("session-start on a database without a record: exit %d\n%s%s", r.Code, r.Stdout, r.Stderr)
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

// init opens the store it has just attached, whatever the variable says: the variable is
// set aside for init's own project, and the repository is on that project's record.
func TestAttachInitWithTheVariableSet(t *testing.T) {
	b := newAttachBed(t)
	if r := b.in(b.mine, "add", attachTitle, "--done-when", "passes 50 runs"); r.Code != api.ExitOK {
		t.Fatalf("exit %d\n%s", r.Code, r.Stderr)
	}
	for _, name := range []string{"some-other-backlog", testProject} {
		b.x.Env[project.EnvProject] = name
		r := b.in(b.theirs, "init", "--only", "project", "--join", "--json")
		var res api.InitResult
		oneJSON(t, r.Stdout, &res)
		last := res.Actions[len(res.Actions)-1]
		if r.Code != api.ExitOK || r.Stderr != "" || res.Project != testProject || last.Path != project.StorePath(b.data, testProject) ||
			last.Action == setup.ActionSkipped || !strings.Contains(last.Note, "already holds work") {
			t.Errorf("init with %s=%s: exit %d, stderr %q, the store's line %+v", project.EnvProject, name, r.Code, r.Stderr, last)
		}
		// The remark about the variable says what it now means inside a repository.
		remark := strings.Join(res.Next, "\n")
		if said := strings.Contains(remark, "refused unless that backlog is attached to the repository as well"); said != (name != testProject) {
			t.Errorf("init with %s=%s: the steps left for a person:\n%s", project.EnvProject, name, remark)
		}
	}
	// The clone is attached now, so the variable naming that backlog works in it; one
	// that names a backlog nobody made yet is a first use, as a project file's would be.
	if r := b.in(b.theirs, "ready"); r.Code != api.ExitOK || !strings.Contains(r.Stdout, attachTitle) {
		t.Errorf("ready in the attached clone with the variable set: exit %d\n%s%s", r.Code, r.Stdout, r.Stderr)
	}
	b.x.Env[project.EnvProject] = "some-other-backlog"
	if r := b.in(b.theirs, "ready"); r.Code != api.ExitOK {
		t.Errorf("a first use through the variable: exit %d\n%s%s", r.Code, r.Stdout, r.Stderr)
	}
	if data, err := os.ReadFile(project.AttachedPath(b.data, "some-other-backlog")); err != nil || string(data) != filepath.Join(b.theirs, ".git")+"\n" {
		t.Errorf("the record of the backlog the variable created: %q, %v", data, err)
	}
	if r := b.in(b.mine, "ready"); r.Code != api.ExitRefused {
		t.Errorf("another repository naming that backlog through the variable: exit %d\n%s%s", r.Code, r.Stdout, r.Stderr)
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
// Both can be run again. A backlog that belongs to other repositories is joined only
// with --join: without it init names them, which no other command does, and stops.
func TestAttachInitAndRemove(t *testing.T) {
	b := newAttachBed(t)
	record := project.AttachedPath(b.data, testProject)
	mineRoot, theirRoot := filepath.Join(b.mine, ".git"), filepath.Join(b.theirs, ".git")
	if r := b.in(b.mine, "add", attachTitle, "--done-when", "passes 50 runs"); r.Code != api.ExitOK {
		t.Fatalf("exit %d\n%s", r.Code, r.Stderr)
	}

	// In the repository the backlog already belongs to: nothing to change.
	a := attachLine(t, b.in(b.mine, "init", "--json"))
	if a == nil || a.Action != setup.ActionUnchanged || a.Note != "this repository ("+mineRoot+") is attached to backlog "+testProject {
		t.Errorf("init where the backlog was created: %+v", a)
	}

	// In the clone, as the refusal's hint says: init. It names the repository the
	// backlog belongs to, attaches nothing and does not open the store; the files are
	// written, and the way on is in the first hint.
	asked := b.in(b.theirs, "init")
	wantAsked := "error: backlog " + testProject + " on this machine belongs to " + mineRoot + ", and this repository (" + theirRoot + ") is attached to it only with --join\n" +
		"  try: if this is another clone of a repository named there: `" + brand.Cmd("init", "--join") + "`\n" +
		"  try: if it is not, give this repository a backlog of its own: change the project line in " + filepath.Join(b.theirs, brand.ProjectFile()) + " by hand to a new name, then run `" + brand.Cmd("init") + "`\n"
	if asked.Code != api.ExitRefused || asked.Stderr != wantAsked {
		t.Errorf("init in the clone without --join: exit %d\n--- stderr\n%s--- want\n%s", asked.Code, asked.Stderr, wantAsked)
	}
	if !strings.Contains(asked.Stdout, "skipped    "+record+"\n           this repository is not attached to backlog "+testProject+", which belongs to "+mineRoot+"\n") ||
		strings.Contains(asked.Stdout, project.StorePath(b.data, testProject)) || strings.Contains(asked.Stdout, "holds") {
		t.Errorf("the report of init without --join:\n%s", asked.Stdout)
	}
	if got := b.record(t); got != mineRoot+"\n" {
		t.Errorf("init without --join changed the record: %q", got)
	}
	if r := b.in(b.theirs, "ready"); r.Code != api.ExitRefused || r.Stdout != "" {
		t.Errorf("ready in the clone after init without --join: exit %d\n%s%s", r.Code, r.Stdout, r.Stderr)
	}
	if j := b.in(b.theirs, "init", "--json"); j.Code != api.ExitRefused || !strings.Contains(j.Stdout, jsonText(t, mineRoot)) {
		t.Errorf("init --json in the clone without --join: exit %d\n%s%s", j.Code, j.Stdout, j.Stderr)
	}
	// --join means nothing where there is nobody to join, or nothing to attach.
	if r := b.in(b.mine, "init", "--join"); r.Code != api.ExitOK || b.record(t) != mineRoot+"\n" {
		t.Errorf("init --join where the backlog was created: exit %d, record %q\n%s", r.Code, b.record(t), r.Stderr)
	}
	if r := b.in(b.theirs, "init", "--remove", "--join"); r.Code != api.ExitUsage {
		t.Errorf("init --remove --join: exit %d, want %d", r.Code, api.ExitUsage)
	}

	// With --join: attached, and the person who did it is told what the backlog
	// belonged to before, and that it holds work.
	first := b.in(b.theirs, "init", "--join", "--json")
	a = attachLine(t, first)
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
	a = attachLine(t, b.in(b.theirs, "init", "--json"))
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
	if a := attachLine(t, b.in(b.theirs, "init", "--remove", "--only", "codex", "--json")); a != nil {
		t.Errorf("--remove --only codex reports on the record: %+v", a)
	}
	if r := b.in(b.theirs, "ready"); r.Code != api.ExitOK {
		t.Errorf("ready after one harness was taken out: exit %d\n%s", r.Code, r.Stderr)
	}

	// --remove detaches: the clone is refused again, the other repository is not.
	a = attachLine(t, b.in(b.theirs, "init", "--remove", "--json"))
	if a == nil || a.Action != setup.ActionRemoved || a.Note != "this repository ("+theirRoot+") is no longer attached to backlog "+testProject {
		t.Errorf("init --remove in the clone: %+v", a)
	}
	if got := b.record(t); got != mineRoot+"\n" {
		t.Errorf("the record after --remove: %q", got)
	}
	// Again: there is nothing left to take out, and nothing is reported or changed.
	if a := attachLine(t, b.in(b.theirs, "init", "--remove", "--json")); a != nil {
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

// With a server the record is kept here all the same, and nothing else is: the token is in the
// environment of every session, so it does not say which repository may use the project.
func TestAttachWithAServer(t *testing.T) {
	x := newTestCLI(t)
	readFixInitRepo(t, x)
	readFixInitCore(t, x, api.PrimeResult{})
	x.Env[project.EnvServer] = "http://127.0.0.1:7878"
	r := x.run("init", "--project", "p", "--json")
	var res api.InitResult
	oneJSON(t, r.Stdout, &res)
	if a := attachLine(t, r); r.Code != api.ExitOK || a == nil || a.Action != "created" {
		t.Fatalf("exit %d, stderr %q, attachment %+v", r.Code, r.Stderr, a)
	}
	data := x.Env[project.EnvDataDir]
	if _, err := os.Stat(project.StorePath(data, "p")); !os.IsNotExist(err) {
		t.Errorf("init with a server created a local store (stat: %v)", err)
	}
	r = x.run("init", "--remove", "--json")
	if a := attachLine(t, r); r.Code != api.ExitOK || a == nil || a.Action != "removed" {
		t.Errorf("--remove: exit %d, stderr %q, attachment %+v", r.Code, r.Stderr, a)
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
	if want := brand.Title + " backlog state unavailable: " + said + ": " + how + "\n"; start.Code != api.ExitOK || start.Stdout != want || start.Stderr != "" {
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
	if r := b.in(b.theirs, "init", "--only", "project", "--join"); r.Code != api.ExitOK {
		t.Fatalf("init in the clone: exit %d\n%s%s", r.Code, r.Stdout, r.Stderr)
	}
	if r := b.hook(hookStart, b.theirs); r.Code != api.ExitOK || !strings.Contains(r.Stdout, attachTitle) || strings.Contains(r.Stdout, "unavailable") {
		t.Errorf("session-start in the clone after init: exit %d\n%s%s", r.Code, r.Stdout, r.Stderr)
	}
}

// A repository made at the path of a deleted one does not get its backlog (issue 45): the
// everyday commands refuse it, `init` says what happened, and `init --join` lets it in.
func TestAttachANewRepositoryAtAnOldPath(t *testing.T) {
	b := newAttachBed(t)
	git := filepath.Join(b.mine, ".git")
	gitInit := func() {
		t.Helper()
		if err := os.RemoveAll(git); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(git, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(git, "HEAD"), []byte("ref: refs/heads/main\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gitInit()
	if r := b.in(b.mine, "add", attachTitle, "--done-when", "passes 50 runs"); r.Code != api.ExitOK {
		t.Fatalf("exit %d\n%s", r.Code, r.Stderr)
	}
	gitInit()

	r := b.in(b.mine, "ready")
	if r.Code != api.ExitRefused || r.Stdout != "" || !strings.Contains(r.Stderr, "is not the one that was attached to backlog "+testProject) {
		t.Errorf("ready in the new repository: exit %d\n%s%s", r.Code, r.Stdout, r.Stderr)
	}
	r = b.in(b.mine, "init")
	if r.Code != api.ExitRefused || !strings.Contains(r.Stderr, "was replaced by another one, which is attached only with --join") || strings.Contains(r.Stdout, "holds") {
		t.Errorf("init without --join: exit %d\n%s%s", r.Code, r.Stdout, r.Stderr)
	}
	if r := b.in(b.mine, "init", "--join"); r.Code != api.ExitOK {
		t.Fatalf("init --join: exit %d\n%s", r.Code, r.Stderr)
	}
	if r := b.in(b.mine, "ready"); r.Code != api.ExitOK || !strings.Contains(r.Stdout, attachTitle) {
		t.Errorf("ready once attached: exit %d\n%s%s", r.Code, r.Stdout, r.Stderr)
	}
}

// A repository inside an attached one that has no project file of its own finds the outer
// one, and does not get its backlog (issue 44). `init --join` in it is the way in for a
// wanted submodule: it attaches and writes nothing; `init --remove` is the way out.
func TestAttachARepositoryInsideAnother(t *testing.T) {
	for name, git := range map[string]func(t *testing.T, dir string){
		"a clone": func(t *testing.T, dir string) {
			attachWrite(t, filepath.Join(dir, ".git", "HEAD"), "ref: refs/heads/main\n")
		},
		"a submodule": func(t *testing.T, dir string) {
			attachWrite(t, filepath.Join(dir, ".git"), "gitdir: ../../.git/modules/lib\n")
		},
	} {
		t.Run(name, func(t *testing.T) {
			b := newAttachBed(t)
			inner := filepath.Join(b.mine, "vendor", "lib")
			git(t, inner)
			record := project.AttachedPath(b.data, testProject)

			// The first command there creates nothing, not even for the outer repository.
			if r := b.in(inner, "ready"); r.Code != api.ExitRefused {
				t.Errorf("the first command: exit %d\n%s%s", r.Code, r.Stdout, r.Stderr)
			}
			if _, err := os.Stat(record); !os.IsNotExist(err) {
				t.Errorf("a refused command wrote the record (%v)", err)
			}
			if r := b.in(inner, "init", "--join"); r.Code != api.ExitRefused || !strings.Contains(r.Stderr, "is not attached to backlog "+testProject+" itself") {
				t.Errorf("joining before the outer repository is attached: exit %d\n%s", r.Code, r.Stderr)
			}
			if r := b.in(b.mine, "add", attachTitle, "--done-when", "passes 50 runs"); r.Code != api.ExitOK {
				t.Fatalf("exit %d\n%s", r.Code, r.Stderr)
			}

			sub := filepath.Join(inner, "pkg")
			if err := os.Mkdir(sub, 0o755); err != nil {
				t.Fatal(err)
			}
			for _, dir := range []string{inner, sub} {
				r := b.in(dir, "ready")
				if r.Code != api.ExitRefused || r.Stdout != "" || !strings.Contains(r.Stderr, "this repository lies inside another one") ||
					!strings.Contains(r.Stderr, "`"+brand.Cmd("init", "--join")+"` in it") {
					t.Errorf("ready in %s: exit %d\n%s%s", dir, r.Code, r.Stdout, r.Stderr)
				}
				// health looks for the project file by itself, and is held to the same.
				for _, args := range [][]string{{"health"}, {"health", dir}} {
					from := dir
					if len(args) > 1 {
						from = b.mine
					}
					if r := b.in(from, args...); r.Code != api.ExitRefused || r.Stdout != "" || !strings.Contains(r.Stderr, "this repository lies inside another one") {
						t.Errorf("%v for %s: exit %d\n%s%s", args, dir, r.Code, r.Stdout, r.Stderr)
					}
				}
				if r := b.hook(hookStart, dir); r.Code != api.ExitOK || strings.Contains(r.Stdout, attachTitle) || !strings.Contains(r.Stdout, "unavailable") {
					t.Errorf("session-start in %s: exit %d\n%s%s", dir, r.Code, r.Stdout, r.Stderr)
				}
			}
			// A directory of the outer repository is as before.
			if r := b.in(filepath.Join(b.mine, "vendor"), "ready"); r.Code != api.ExitOK || !strings.Contains(r.Stdout, attachTitle) {
				t.Errorf("ready beside it: exit %d\n%s%s", r.Code, r.Stdout, r.Stderr)
			}

			if r := b.in(sub, "init", "--join"); r.Code != api.ExitOK || !strings.Contains(r.Stdout, "is attached to backlog "+testProject) {
				t.Fatalf("init --join: exit %d\n%s%s", r.Code, r.Stdout, r.Stderr)
			}
			for _, dir := range []string{inner, sub} {
				entries, err := os.ReadDir(dir)
				if err != nil || dir == sub && len(entries) != 0 || dir == inner && len(entries) != 2 {
					t.Errorf("init --join wrote into %s: %v, %v", dir, entries, err)
				}
				if r := b.in(dir, "ready"); r.Code != api.ExitOK || !strings.Contains(r.Stdout, attachTitle) {
					t.Errorf("ready in %s once attached: exit %d\n%s%s", dir, r.Code, r.Stdout, r.Stderr)
				}
			}

			if r := b.in(inner, "init", "--remove"); r.Code != api.ExitOK || !strings.Contains(r.Stdout, "no longer attached") {
				t.Errorf("init --remove: exit %d\n%s%s", r.Code, r.Stdout, r.Stderr)
			}
			if r := b.in(inner, "ready"); r.Code != api.ExitRefused {
				t.Errorf("ready once detached: exit %d\n%s%s", r.Code, r.Stdout, r.Stderr)
			}
			if r := b.in(b.mine, "ready"); r.Code != api.ExitOK {
				t.Errorf("ready in the outer repository: exit %d\n%s", r.Code, r.Stderr)
			}
		})
	}
}

func attachWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// attachLine finds the line about the record in a result of init.
func attachLine(t *testing.T, r result) *api.InitAction {
	t.Helper()
	var res api.InitResult
	oneJSON(t, r.Stdout, &res)
	if r.Code != api.ExitOK || r.Stderr != "" {
		t.Fatalf("exit %d, stderr %q", r.Code, r.Stderr)
	}
	for _, a := range res.Actions {
		if filepath.Base(a.Path) == filepath.Base(project.AttachedPath("data", "p")) {
			return &a
		}
	}
	return nil
}
