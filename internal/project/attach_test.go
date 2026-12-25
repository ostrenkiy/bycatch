package project

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

// attachBed is a data directory and two repositories, each with a project file that
// names the same backlog: the user's own, and somebody else's that carries the name.
type attachBed struct {
	data            string // the data directory; not there until something creates it
	mine, theirs    string // the two repositories
	file, theirFile string // their project files
	mineRoot        string // the identity of the first: its .git directory
}

const attachProject = "myshop-3fa9"

func newAttachBed(t *testing.T) attachBed {
	t.Helper()
	text := "project = \"" + attachProject + "\"\n"
	root := repoTree(t, map[string]string{
		"myshop/.git/HEAD":              "ref: refs/heads/main\n",
		"myshop/" + brand.ProjectFile(): text,
		"myshop/src/":                   "",
		"clone/.git/HEAD":               "ref: refs/heads/main\n",
		"clone/" + brand.ProjectFile():  text,
	})
	return attachBed{
		data:      filepath.Join(root, "data"),
		mine:      filepath.Join(root, "myshop"),
		theirs:    filepath.Join(root, "clone"),
		file:      filepath.Join(root, "myshop", brand.ProjectFile()),
		theirFile: filepath.Join(root, "clone", brand.ProjectFile()),
		mineRoot:  filepath.Join(root, "myshop", ".git"),
	}
}

// database puts a file where the store's database is. Admit opens nothing: that the
// file is there is all it asks.
func (b attachBed) database(t *testing.T) {
	t.Helper()
	repoWrite(t, StorePath(b.data, attachProject), "SQLite format 3\x00")
}

func (b attachBed) record(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(AttachedPath(b.data, attachProject))
	if err != nil {
		t.Fatalf("the record: %v", err)
	}
	return string(data)
}

func attachMode(t *testing.T, path string) os.FileMode {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Mode().Perm()
}

// Rule 2: the record is a text file next to the database, one attached repository to a
// line, made with its directory and private to the user, and only ever appended to.
func TestAttachWritesTheRecord(t *testing.T) {
	b := newAttachBed(t)
	path := AttachedPath(b.data, attachProject)
	if want := filepath.Join(b.data, attachProject, "attached"); path != want {
		t.Fatalf("AttachedPath = %s, want %s", path, want)
	}
	if filepath.Dir(path) != filepath.Dir(StorePath(b.data, attachProject)) {
		t.Fatalf("the record %s is not next to the database %s", path, StorePath(b.data, attachProject))
	}
	if roots, err := Attached(b.data, attachProject); err != nil || len(roots) != 0 {
		t.Fatalf("a project without a record: %v, %v", roots, err)
	}

	added, err := Attach(b.data, attachProject, abs("/repos/one/.git"))
	if err != nil || !added {
		t.Fatalf("the first attachment: added %v, %v", added, err)
	}
	// Windows reports one mode for every file whatever was asked, so there is none to look at.
	if runtime.GOOS != "windows" {
		for what, p := range map[string]string{"the data directory": b.data, "the directory of the store": filepath.Dir(path)} {
			if mode := attachMode(t, p); mode != 0o700 {
				t.Errorf("%s has mode %o, want 700", what, mode)
			}
		}
		if mode := attachMode(t, path); mode != 0o600 {
			t.Errorf("the record has mode %o, want 600", mode)
		}
	}
	if got := b.record(t); got != abs("/repos/one/.git")+"\n" {
		t.Errorf("the record holds %q", got)
	}
	// No database appeared: the record is not the store.
	if _, err := os.Stat(StorePath(b.data, attachProject)); !os.IsNotExist(err) {
		t.Errorf("attaching created the database (stat: %v)", err)
	}

	// Again: nothing changes.
	if added, err := Attach(b.data, attachProject, abs("/repos/one/.git")); err != nil || added {
		t.Errorf("the same attachment again: added %v, %v", added, err)
	}
	// Another repository is another line, after the first. A path may hold spaces and
	// anything else that is not a line break.
	second := abs("/repos/the second one/with\ttab/.git")
	if added, err := Attach(b.data, attachProject, second); err != nil || !added {
		t.Errorf("a second repository: added %v, %v", added, err)
	}
	if got, want := b.record(t), abs("/repos/one/.git")+"\n"+second+"\n"; got != want {
		t.Errorf("the record holds %q, want %q", got, want)
	}
	roots, err := Attached(b.data, attachProject)
	if err != nil || !reflect.DeepEqual(roots, []string{abs("/repos/one/.git"), second}) {
		t.Errorf("Attached = %q, %v", roots, err)
	}

	// A record whose last line somebody left without its end is not run together with
	// the next one.
	if err := os.WriteFile(path, []byte(abs("/by/hand")), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Attach(b.data, attachProject, abs("/repos/one/.git")); err != nil {
		t.Fatal(err)
	}
	if got, want := b.record(t), abs("/by/hand")+"\n"+abs("/repos/one/.git")+"\n"; got != want {
		t.Errorf("after a line without its end: %q, want %q", got, want)
	}
}

// A root with a line break in it would be two lines of the record, the second of them
// whatever its author chose: it is refused, and nothing is written.
func TestAttachRefusesALineBreak(t *testing.T) {
	b := newAttachBed(t)
	for _, root := range []string{"/repos/one\n/repos/victim/.git", "/repos/one\r", "\n", "", "relative/path"} {
		added, err := Attach(b.data, attachProject, root)
		if err == nil || added {
			t.Errorf("Attach(%q): added %v, %v", root, added, err)
			continue
		}
		if strings.ContainsAny(root, "\n\r") {
			e := wantError(t, err, api.CodeRefused)
			if e.Code.ExitCode() != api.ExitRefused || strings.ContainsAny(e.Message, "\n\r") {
				t.Errorf("Attach(%q): %+v", root, e)
			}
		}
	}
	if _, err := os.Stat(b.data); !os.IsNotExist(err) {
		t.Errorf("a refused attachment created the data directory (stat: %v)", err)
	}
}

// Detach takes one repository off the record, rewrites the rest as they were, and does
// nothing where there is nothing to take.
func TestDetach(t *testing.T) {
	b := newAttachBed(t)
	// Nothing there at all: no error, and nothing created.
	if removed, err := Detach(b.data, attachProject, abs("/repos/one/.git")); err != nil || removed {
		t.Errorf("detaching from a project without a record: removed %v, %v", removed, err)
	}
	if _, err := os.Stat(b.data); !os.IsNotExist(err) {
		t.Errorf("detaching created the data directory (stat: %v)", err)
	}

	for _, root := range []string{abs("/repos/one/.git"), abs("/repos/two/.git"), abs("/repos/three/.git")} {
		if _, err := Attach(b.data, attachProject, root); err != nil {
			t.Fatal(err)
		}
	}
	b.database(t)
	if removed, err := Detach(b.data, attachProject, abs("/repos/two/.git")); err != nil || !removed {
		t.Fatalf("Detach: removed %v, %v", removed, err)
	}
	if got, want := b.record(t), abs("/repos/one/.git")+"\n"+abs("/repos/three/.git")+"\n"; got != want {
		t.Errorf("the record holds %q, want %q", got, want)
	}
	if mode := attachMode(t, AttachedPath(b.data, attachProject)); runtime.GOOS != "windows" && mode != 0o600 { // Windows has no permission bits to look at
		t.Errorf("the rewritten record has mode %o, want 600", mode)
	}
	// Again: it is not on the record, and the record is as it was.
	if removed, err := Detach(b.data, attachProject, abs("/repos/two/.git")); err != nil || removed {
		t.Errorf("the same detachment again: removed %v, %v", removed, err)
	}
	// The last ones: the record stays, empty, and the store is not touched.
	for _, root := range []string{abs("/repos/one/.git"), abs("/repos/three/.git")} {
		if removed, err := Detach(b.data, attachProject, root); err != nil || !removed {
			t.Errorf("Detach(%s): removed %v, %v", root, removed, err)
		}
	}
	if got := b.record(t); got != "" {
		t.Errorf("the record holds %q, want it empty", got)
	}
	entries, err := os.ReadDir(filepath.Dir(AttachedPath(b.data, attachProject)))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if !reflect.DeepEqual(names, []string{"attached", StoreFile(), letInFile}) {
		t.Errorf("the directory of the store holds %v, want the record, whom a person let in, and the database alone", names)
	}
}

// Rule 3, the check before the store is opened.
func TestAdmit(t *testing.T) {
	t.Run("the command that creates the backlog attaches its repository", func(t *testing.T) {
		b := newAttachBed(t)
		if err := Admit(b.data, attachProject, b.file, filepath.Dir(b.file)); err != nil {
			t.Fatalf("the first command: %v", err)
		}
		if got := b.record(t); got != b.mineRoot+"\n" {
			t.Errorf("the record holds %q, want the repository's git directory %s", got, b.mineRoot)
		}
		// It opened nothing: the database is the core's to create.
		if _, err := os.Stat(StorePath(b.data, attachProject)); !os.IsNotExist(err) {
			t.Errorf("the check created the database (stat: %v)", err)
		}
		b.database(t)

		// From then on the repository is let through, from any directory and worktree
		// of it, and the record stays as it is.
		wt := filepath.Join(filepath.Dir(b.mine), "myshop-wt")
		repoWorktree(t, b.mineRoot, wt, "wt")
		repoWrite(t, filepath.Join(wt, brand.ProjectFile()), "project = \""+attachProject+"\"\n")
		for _, file := range []string{b.file, filepath.Join(wt, brand.ProjectFile())} {
			if err := Admit(b.data, attachProject, file, filepath.Dir(file)); err != nil {
				t.Errorf("Admit(%s): %v", file, err)
			}
		}
		if got := b.record(t); got != b.mineRoot+"\n" {
			t.Errorf("the record changed: %q", got)
		}
	})

	t.Run("a second repository is refused, and its hints can be followed", func(t *testing.T) {
		b := newAttachBed(t)
		if err := Admit(b.data, attachProject, b.file, filepath.Dir(b.file)); err != nil {
			t.Fatal(err)
		}
		b.database(t)
		before := b.record(t)

		e := wantError(t, Admit(b.data, attachProject, b.theirFile, filepath.Dir(b.theirFile)), api.CodeRefused)
		if e.Code.ExitCode() != 5 {
			t.Errorf("exit code %d, want 5", e.Code.ExitCode())
		}
		for _, part := range []string{"backlog " + attachProject + " on this machine belongs to another repository", "this one has not been attached to it"} {
			if !strings.Contains(e.Message, part) {
				t.Errorf("the message %q does not say %q", e.Message, part)
			}
		}
		// Nothing of the backlog's own repository is given away, and nothing was written.
		if strings.Contains(e.Message+strings.Join(e.Hints, " "), b.mine) {
			t.Errorf("the refusal names the repository the backlog belongs to: %+v", e)
		}
		if got := b.record(t); got != before {
			t.Errorf("a refused command changed the record: %q", got)
		}
		if len(e.Hints) != 2 {
			t.Fatalf("hints = %q, want two: attach this clone, or give it a backlog of its own", e.Hints)
		}
		init := "`" + brand.Cmd("init") + "` in " + b.theirs
		if !strings.Contains(e.Hints[0], "a person attaches it by running "+init) {
			t.Errorf("the first hint %q does not say that a person runs %s", e.Hints[0], init)
		}
		if !strings.Contains(e.Hints[1], "a backlog of its own") || !strings.Contains(e.Hints[1], "change the project line in "+b.theirFile) || !strings.HasSuffix(e.Hints[1], "then run "+init) {
			t.Errorf("the second hint %q does not say how this repository gets a backlog of its own", e.Hints[1])
		}
		for _, hint := range e.Hints {
			if strings.Contains(hint, "\n") {
				t.Errorf("a hint is one line: %q", hint)
			}
		}

		// The second hint, followed: with a name of its own the repository creates its
		// own backlog, and the first one is as it was.
		if err := Admit(b.data, "clone-77aa", b.theirFile, filepath.Dir(b.theirFile)); err != nil {
			t.Errorf("under a name of its own: %v", err)
		}
		if got := b.record(t); got != before {
			t.Errorf("the first backlog's record changed: %q", got)
		}
		// The first hint, followed: what init does is Attach.
		root, err := RepoRoot(b.theirs)
		if err != nil {
			t.Fatal(err)
		}
		if added, err := Attach(b.data, attachProject, root); err != nil || !added {
			t.Fatalf("attaching the clone: added %v, %v", added, err)
		}
		if err := Admit(b.data, attachProject, b.theirFile, filepath.Dir(b.theirFile)); err != nil {
			t.Errorf("after it was attached: %v", err)
		}
		// And detached again, it is refused again.
		if removed, err := Detach(b.data, attachProject, root); err != nil || !removed {
			t.Fatalf("detaching the clone: removed %v, %v", removed, err)
		}
		wantError(t, Admit(b.data, attachProject, b.theirFile, filepath.Dir(b.theirFile)), api.CodeRefused)
		if err := Admit(b.data, attachProject, b.file, filepath.Dir(b.file)); err != nil {
			t.Errorf("the first repository after the clone came and went: %v", err)
		}
	})

	t.Run("a database without a record is refused, in words of its own", func(t *testing.T) {
		b := newAttachBed(t)
		b.database(t)
		init := "`" + brand.Cmd("init") + "` in " + b.mine
		check := func(what string) {
			t.Helper()
			e := wantError(t, Admit(b.data, attachProject, b.file, filepath.Dir(b.file)), api.CodeRefused)
			if e.Code.ExitCode() != 5 {
				t.Errorf("%s: exit code %d, want 5", what, e.Code.ExitCode())
			}
			// Nothing says that it is somebody else's: a store from before backlogs
			// kept a record, or one that was copied here, is most likely the caller's.
			if !strings.Contains(e.Message, "backlog "+attachProject+" on this machine has no record of its repositories yet") || strings.Contains(e.Message, "another repository") {
				t.Errorf("%s: the message is %q", what, e.Message)
			}
			if len(e.Hints) != 2 || !strings.Contains(e.Hints[0], "a person attaches it by running "+init+" once") || !strings.Contains(e.Hints[1], "a backlog of its own") {
				t.Errorf("%s: the hints are %q", what, e.Hints)
			}
		}
		check("no record")
		if _, err := os.Stat(AttachedPath(b.data, attachProject)); !os.IsNotExist(err) {
			t.Errorf("the refused command wrote a record (stat: %v)", err)
		}
		// The same with a record that names nobody.
		repoWrite(t, AttachedPath(b.data, attachProject), "")
		check("an empty record")
		repoWrite(t, AttachedPath(b.data, attachProject), "\n\n")
		check("a record of empty lines")
		// What the hint says a person does, init, is Attach: then the repository is in.
		if _, err := Attach(b.data, attachProject, b.mineRoot); err != nil {
			t.Fatal(err)
		}
		if err := Admit(b.data, attachProject, b.file, filepath.Dir(b.file)); err != nil {
			t.Errorf("after it was attached: %v", err)
		}
		// And the clone is told that the backlog is another repository's, as ever.
		e := wantError(t, Admit(b.data, attachProject, b.theirFile, filepath.Dir(b.theirFile)), api.CodeRefused)
		if !strings.Contains(e.Message, "belongs to another repository") {
			t.Errorf("the clone, once a record is there: %q", e.Message)
		}
	})

	t.Run("a record that names other repositories counts without a database", func(t *testing.T) {
		b := newAttachBed(t)
		// The record is there and the database is not: init was interrupted, or the
		// database was deleted to start over. The backlog is still its repository's.
		if _, err := Attach(b.data, attachProject, b.mineRoot); err != nil {
			t.Fatal(err)
		}
		before := b.record(t)
		e := wantError(t, Admit(b.data, attachProject, b.theirFile, filepath.Dir(b.theirFile)), api.CodeRefused)
		if !strings.Contains(e.Message, "belongs to another repository") {
			t.Errorf("the message is %q", e.Message)
		}
		if got := b.record(t); got != before {
			t.Errorf("the refused command changed the record: %q", got)
		}
		if _, err := os.Stat(StorePath(b.data, attachProject)); !os.IsNotExist(err) {
			t.Errorf("a database appeared (stat: %v)", err)
		}
		// The repository on the record goes on, and creates the database.
		if err := Admit(b.data, attachProject, b.file, filepath.Dir(b.file)); err != nil {
			t.Errorf("the repository on the record: %v", err)
		}
		// A record that names nobody is no record: with no database either, this is
		// a first use.
		for _, empty := range []string{"", "\n"} {
			repoWrite(t, AttachedPath(b.data, attachProject), empty)
			if err := Admit(b.data, attachProject, b.theirFile, filepath.Dir(b.theirFile)); err != nil {
				t.Errorf("a first use with the record %q: %v", empty, err)
			}
			if roots, err := Attached(b.data, attachProject); err != nil || len(roots) != 1 || roots[0] != filepath.Join(b.theirs, ".git") {
				t.Errorf("the record after a first use: %q, %v", roots, err)
			}
		}
	})

	t.Run("a record that cannot be read lets nobody in", func(t *testing.T) {
		b := newAttachBed(t)
		b.database(t)
		if err := os.Mkdir(AttachedPath(b.data, attachProject), 0o700); err != nil {
			t.Fatal(err)
		}
		e := wantError(t, Admit(b.data, attachProject, b.file, filepath.Dir(b.file)), api.CodeInternal)
		if !strings.Contains(e.Message, AttachedPath(b.data, attachProject)) || len(e.Hints) == 0 {
			t.Errorf("the error should name the record and say what it is: %+v", e)
		}
	})

	t.Run("a longer path does not match a shorter one on the record", func(t *testing.T) {
		b := newAttachBed(t)
		// The record names a prefix of the clone's identity, and a path that only has it
		// as a part.
		root, err := RepoRoot(b.theirs)
		if err != nil {
			t.Fatal(err)
		}
		b.database(t)
		repoWrite(t, AttachedPath(b.data, attachProject), filepath.Dir(root)+"\n"+root+"x\n "+root+"\n")
		wantError(t, Admit(b.data, attachProject, b.theirFile, filepath.Dir(b.theirFile)), api.CodeRefused)
	})

	t.Run("a directory outside git is its own repository", func(t *testing.T) {
		root := repoTree(t, map[string]string{
			"one/" + brand.ProjectFile(): "project = \"" + attachProject + "\"\n",
			"two/" + brand.ProjectFile(): "project = \"" + attachProject + "\"\n",
		})
		data := filepath.Join(root, "data")
		one, two := filepath.Join(root, "one", brand.ProjectFile()), filepath.Join(root, "two", brand.ProjectFile())
		if err := Admit(data, attachProject, one, filepath.Dir(one)); err != nil {
			t.Fatal(err)
		}
		repoWrite(t, StorePath(data, attachProject), "SQLite format 3\x00")
		if err := Admit(data, attachProject, one, filepath.Dir(one)); err != nil {
			t.Errorf("the directory that created the backlog: %v", err)
		}
		wantError(t, Admit(data, attachProject, two, filepath.Dir(two)), api.CodeRefused)
	})
}

// The variable that names a project is the caller's own word outside any git repository
// and is checked inside one: what a harness puts into a session's environment can come
// from settings the repository commits.
func TestAdmitNamed(t *testing.T) {
	b := newAttachBed(t)
	outside := filepath.Join(filepath.Dir(b.mine), "elsewhere", "deep")
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}

	// Outside any repository nothing is asked and nothing is written, whatever is there.
	if err := AdmitNamed(b.data, attachProject, outside); err != nil {
		t.Fatalf("outside any repository, nothing there yet: %v", err)
	}
	if _, err := os.Stat(b.data); !os.IsNotExist(err) {
		t.Errorf("a caller outside any repository had something written for it (stat: %v)", err)
	}

	// Inside one, a first use attaches the repository, as it does for a project file.
	if err := AdmitNamed(b.data, attachProject, filepath.Join(b.mine, "src")); err != nil {
		t.Fatalf("a first use inside a repository: %v", err)
	}
	if got := b.record(t); got != b.mineRoot+"\n" {
		t.Errorf("the record holds %q, want %q", got, b.mineRoot+"\n")
	}
	b.database(t)

	// The attached repository, from any directory and worktree of it; and anywhere
	// outside a repository.
	wt := filepath.Join(filepath.Dir(b.mine), "myshop-wt")
	repoWorktree(t, b.mineRoot, wt, "wt")
	for _, dir := range []string{b.mine, filepath.Join(b.mine, "src"), wt, outside} {
		if err := AdmitNamed(b.data, attachProject, dir); err != nil {
			t.Errorf("AdmitNamed in %s: %v", dir, err)
		}
	}

	// The clone: the variable is not enough.
	sub := filepath.Join(b.theirs, "pkg")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{b.theirs, sub} {
		e := wantError(t, AdmitNamed(b.data, attachProject, dir), api.CodeRefused)
		if e.Code.ExitCode() != 5 || e.Message != EnvProject+" names backlog "+attachProject+", and this repository is not attached to it" {
			t.Errorf("in %s: exit %d, %q", dir, e.Code.ExitCode(), e.Message)
		}
		if len(e.Hints) != 2 || !strings.Contains(e.Hints[0], "from a directory outside any git repository") || !strings.Contains(e.Hints[1], "in a repository the backlog is attached to") {
			t.Errorf("in %s: the hints are %q", dir, e.Hints)
		}
		if strings.Contains(e.Message+strings.Join(e.Hints, " "), b.mine) {
			t.Errorf("the refusal names the repository the backlog belongs to: %+v", e)
		}
	}
	if got := b.record(t); got != b.mineRoot+"\n" {
		t.Errorf("the refused commands changed the record: %q", got)
	}
	// Without the database as well: the record says whose the backlog is.
	if err := os.Remove(StorePath(b.data, attachProject)); err != nil {
		t.Fatal(err)
	}
	wantError(t, AdmitNamed(b.data, attachProject, b.theirs), api.CodeRefused)
	b.database(t)

	// A database without a record: in words of its own here too.
	if err := os.Remove(AttachedPath(b.data, attachProject)); err != nil {
		t.Fatal(err)
	}
	e := wantError(t, AdmitNamed(b.data, attachProject, b.mine), api.CodeRefused)
	if !strings.Contains(e.Message, "has no record of its repositories yet") || !strings.Contains(e.Message, EnvProject) || strings.Contains(e.Message, "another repository") ||
		!strings.Contains(e.Hints[0], "`"+brand.Cmd("init")+"` once there") {
		t.Errorf("a database without a record: %+v", e)
	}
	if err := AdmitNamed(b.data, attachProject, outside); err != nil {
		t.Errorf("outside any repository, a database without a record: %v", err)
	}

	// A `.git` that cannot be followed is still a repository to be inside of: its
	// identity is the top of that working tree, from every directory below it, which is
	// what init attaches there.
	odd := filepath.Join(filepath.Dir(b.mine), "odd")
	repoWrite(t, filepath.Join(odd, ".git"), "gitdir: /nowhere\n")
	if err := os.MkdirAll(filepath.Join(odd, "a", "b"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Attach(b.data, attachProject, b.mineRoot); err != nil {
		t.Fatal(err)
	}
	wantError(t, AdmitNamed(b.data, attachProject, filepath.Join(odd, "a", "b")), api.CodeRefused)
	top, err := RepoRoot(odd)
	if err != nil || top != odd {
		t.Fatalf("RepoRoot(%s) = %s, %v", odd, top, err)
	}
	if _, err := Attach(b.data, attachProject, top); err != nil {
		t.Fatal(err)
	}
	if err := AdmitNamed(b.data, attachProject, filepath.Join(odd, "a", "b")); err != nil {
		t.Errorf("below the top of an attached working tree whose .git is not followed: %v", err)
	}
}

// A file system that ignores case has more than one real path for a directory. A
// repository that is on the record under another spelling of its path is still that
// repository.
func TestAdmitUnderAnotherSpellingOfThePath(t *testing.T) {
	b := newAttachBed(t)
	other := filepath.Join(filepath.Dir(b.mine), "MYSHOP", ".git")
	if _, err := os.Stat(other); err != nil {
		t.Skip("this file system tells upper case from lower case")
	}
	if _, err := Attach(b.data, attachProject, other); err != nil {
		t.Fatal(err)
	}
	b.database(t)
	if err := Admit(b.data, attachProject, b.file, filepath.Dir(b.file)); err != nil {
		t.Errorf("attached as %s, asked as %s: %v", other, b.mineRoot, err)
	}
	wantError(t, Admit(b.data, attachProject, b.theirFile, filepath.Dir(b.theirFile)), api.CodeRefused)
	if removed, err := Detach(b.data, attachProject, b.mineRoot); err != nil || !removed {
		t.Errorf("detaching under the other spelling: removed %v, %v", removed, err)
	}
}

// The narrow case of the test below, every time: another first command writes the record and
// creates the store after this one has read the record and before it looks for the store. A
// command of the same repository goes on, and one of another repository is told whose the
// backlog is.
func TestAdmitWhileAnotherFirstCommandCreatesTheStore(t *testing.T) {
	for _, tt := range []struct {
		name    string
		file    func(b attachBed) string
		refused string
	}{
		{"of the same repository", func(b attachBed) string { return b.file }, ""},
		{"of another repository", func(b attachBed) string { return b.theirFile }, "belongs to another repository"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			b := newAttachBed(t)
			t.Cleanup(func() { admitBetween = func() {} })
			admitBetween = func() {
				admitBetween = func() {}
				if err := Admit(b.data, attachProject, b.file, filepath.Dir(b.file)); err != nil {
					t.Fatalf("the other command: %v", err)
				}
				if err := os.WriteFile(StorePath(b.data, attachProject), nil, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			err := Admit(b.data, attachProject, tt.file(b), filepath.Dir(tt.file(b)))
			switch {
			case tt.refused == "" && err != nil:
				t.Errorf("Admit = %v, want the command to go on", err)
			case tt.refused != "" && (err == nil || !strings.Contains(err.Error(), tt.refused)):
				t.Errorf("Admit = %v, want a refusal that says %q", err, tt.refused)
			}
		})
	}
}

// Twenty first commands at once, from the worktrees of one repository: every one of
// them is the command that creates the backlog, or finds its repository on the record.
func TestAdmitTwentyFirstCommandsAtOnce(t *testing.T) {
	b := newAttachBed(t)
	const n = 20
	files := make([]string, n)
	for i := range files {
		files[i] = b.file
		if i%2 == 1 {
			id := "wt" + string(rune('a'+i))
			wt := filepath.Join(filepath.Dir(b.mine), id)
			repoWorktree(t, b.mineRoot, wt, id)
			files[i] = filepath.Join(wt, brand.ProjectFile())
			repoWrite(t, files[i], "project = \""+attachProject+"\"\n")
		}
	}
	var (
		wg    sync.WaitGroup
		start = make(chan struct{})
		errs  = make([]error, n)
	)
	for i := range files {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			// What a command does: the check, then the store, which the first of them
			// creates.
			if errs[i] = Admit(b.data, attachProject, files[i], filepath.Dir(files[i])); errs[i] == nil {
				f, err := os.OpenFile(StorePath(b.data, attachProject), os.O_CREATE|os.O_WRONLY, 0o600)
				if err == nil {
					err = f.Close()
				}
				errs[i] = err
			}
		}()
	}
	close(start)
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("command %d of %d: %v", i+1, n, err)
		}
	}
	// However many of them wrote it, the record says one thing.
	roots, err := Attached(b.data, attachProject)
	if err != nil || len(roots) == 0 {
		t.Fatalf("Attached = %q, %v", roots, err)
	}
	for _, root := range roots {
		if root != b.mineRoot {
			t.Errorf("the record holds %q, want only %s", root, b.mineRoot)
		}
	}
	if strings.Count(b.record(t), "\n") != len(roots) {
		t.Errorf("the record has a line that is not whole: %q", b.record(t))
	}
	// And the clone that comes after them is still refused.
	wantError(t, Admit(b.data, attachProject, b.theirFile, filepath.Dir(b.theirFile)), api.CodeRefused)
}
