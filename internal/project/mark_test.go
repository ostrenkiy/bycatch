package project

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

// markReplace takes a repository away and makes another one at the same path, with the same
// project file: what a new clone, or somebody else's repository, looks like there.
func markReplace(t *testing.T, b attachBed) {
	t.Helper()
	if err := os.RemoveAll(b.mine); err != nil {
		t.Fatal(err)
	}
	repoWrite(t, filepath.Join(b.mineRoot, "HEAD"), "ref: refs/heads/main\n")
	repoWrite(t, b.file, "project = \""+attachProject+"\"\n")
}

func markRead(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// Issue 45: a repository made at the path of a deleted, attached one is another repository.
func TestAdmitRefusesANewRepositoryAtAnOldPath(t *testing.T) {
	b := newAttachBed(t)
	if err := Admit(b.data, attachProject, b.file, filepath.Dir(b.file)); err != nil {
		t.Fatal(err)
	}
	b.database(t)
	if err := Admit(b.data, attachProject, b.file, filepath.Dir(b.file)); err != nil {
		t.Fatalf("the repository itself, a second time: %v", err)
	}
	record := b.record(t)
	if record != b.mineRoot+"\n" {
		t.Errorf("the record holds %q: an older version reads every line of it as a path", record)
	}

	markReplace(t, b)
	for i := 0; i < 2; i++ { // a refused command must not make the next one pass
		e := wantError(t, Admit(b.data, attachProject, b.file, filepath.Dir(b.file)), api.CodeRefused)
		if !strings.Contains(e.Message, "is not the one that was attached") {
			t.Errorf("the message: %s", e.Message)
		}
		if len(e.Hints) != 2 || !strings.Contains(e.Hints[0], "a person attaches it by running `"+brand.Cmd("init")+"` in "+b.mine) {
			t.Errorf("the hints: %q", e.Hints)
		}
		wantError(t, AdmitNamed(b.data, attachProject, b.mine), api.CodeRefused)
	}
	if on, err := IsAttached(b.data, attachProject, b.mineRoot); err != nil || on {
		t.Errorf("IsAttached = %v, %v for the new repository", on, err)
	}
	if _, err := os.Lstat(markPath(b.mineRoot)); !os.IsNotExist(err) {
		t.Errorf("a refused command left a mark (%v)", err)
	}

	// The way in is the one of every other clone: a person attaches it.
	if added, err := Attach(b.data, attachProject, b.mineRoot); err != nil || !added {
		t.Fatalf("attaching the new repository: added %v, %v", added, err)
	}
	if err := Admit(b.data, attachProject, b.file, filepath.Dir(b.file)); err != nil {
		t.Errorf("the new repository once attached: %v", err)
	}
	if got := b.record(t); got != record {
		t.Errorf("the path is on the record once: %q", got)
	}
}

// A record from before repositories had marks keeps working, and the first command run in
// the repository marks it.
func TestAdmitMarksARepositoryOfAnOldRecord(t *testing.T) {
	b := newAttachBed(t)
	repoWrite(t, AttachedPath(b.data, attachProject), b.mineRoot+"\n")
	b.database(t)
	if err := Admit(b.data, attachProject, b.file, filepath.Dir(b.file)); err != nil {
		t.Fatalf("a record without marks: %v", err)
	}
	mark := strings.TrimSpace(markRead(t, markPath(b.mineRoot)))
	if got := markRead(t, marksPath(b.data, attachProject)); got != mark+" "+b.mineRoot+"\n" {
		t.Errorf("the marks: %q, want the one of the repository, %s", got, mark)
	}
	if err := Admit(b.data, attachProject, b.file, filepath.Dir(b.file)); err != nil {
		t.Fatal(err)
	}
	if got := markRead(t, marksPath(b.data, attachProject)); strings.Count(got, "\n") != 1 {
		t.Errorf("a second command wrote again: %q", got)
	}
	markReplace(t, b)
	wantError(t, Admit(b.data, attachProject, b.file, filepath.Dir(b.file)), api.CodeRefused)
}

// Where no mark can be written, as in a sandbox that protects .git, the path alone
// decides, as it did before.
func TestAdmitWhereNoMarkCanBeWritten(t *testing.T) {
	b := newAttachBed(t)
	repoWrite(t, filepath.Join(markPath(b.mineRoot), "in the way"), "") // a directory that is not empty
	for i := 0; i < 2; i++ {
		if err := Admit(b.data, attachProject, b.file, filepath.Dir(b.file)); err != nil {
			t.Fatal(err)
		}
		b.database(t)
	}
	if _, err := os.Stat(marksPath(b.data, attachProject)); !os.IsNotExist(err) {
		t.Errorf("a mark that was not written is on record (%v)", err)
	}
}

// One repository has one mark, for all its worktrees and every backlog; one that was left
// half written is replaced. A directory outside git gets none.
func TestMarks(t *testing.T) {
	b := newAttachBed(t)
	repoWrite(t, markPath(b.mineRoot), "")
	if _, err := Attach(b.data, attachProject, b.mineRoot); err != nil {
		t.Fatal(err)
	}
	mark := readMark(b.mineRoot)
	if mark == "" {
		t.Fatal("an empty mark was not replaced")
	}
	if _, err := Attach(b.data, "other-0001", b.mineRoot); err != nil || readMark(b.mineRoot) != mark {
		t.Errorf("a second backlog changed the mark: %v", err)
	}
	wt := filepath.Join(filepath.Dir(b.mine), "myshop-wt")
	repoWorktree(t, b.mineRoot, wt, "wt")
	repoWrite(t, filepath.Join(wt, brand.ProjectFile()), "project = \""+attachProject+"\"\n")
	if err := Admit(b.data, attachProject, filepath.Join(wt, brand.ProjectFile()), filepath.Dir(filepath.Join(wt, brand.ProjectFile()))); err != nil {
		t.Errorf("a worktree: %v", err)
	}

	plain := filepath.Join(filepath.Dir(b.mine), "plain")
	repoWrite(t, filepath.Join(plain, "notes.md"), "")
	if added, err := Attach(b.data, attachProject, plain); err != nil || !added {
		t.Errorf("a directory outside git: %v, %v", added, err)
	}
	if _, err := os.Lstat(markPath(plain)); !os.IsNotExist(err) {
		t.Errorf("a directory outside git was marked (%v)", err)
	}

	// Detaching forgets the mark on record and leaves the one in the repository while
	// another backlog goes by it.
	if removed, err := Detach(b.data, attachProject, b.mineRoot); err != nil || !removed {
		t.Fatalf("Detach: %v, %v", removed, err)
	}
	if got := markRead(t, marksPath(b.data, attachProject)); got != "" {
		t.Errorf("the marks after detaching: %q", got)
	}
	if on, err := IsAttached(b.data, "other-0001", b.mineRoot); err != nil || !on {
		t.Errorf("the other backlog lost the repository: %v, %v", on, err)
	}
	if _, err := Detach(b.data, "other-0001", b.mineRoot); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(markPath(b.mineRoot)); !os.IsNotExist(err) {
		t.Errorf("no backlog goes by the mark any more, and it is still there (%v)", err)
	}
}

// Commands that mark a repository at the same moment agree on one mark.
func TestAdmitManyAtOnceAgreeOnTheMark(t *testing.T) {
	b := newAttachBed(t)
	repoWrite(t, AttachedPath(b.data, attachProject), b.mineRoot+"\n")
	b.database(t)
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := Admit(b.data, attachProject, b.file, filepath.Dir(b.file)); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	mark := readMark(b.mineRoot)
	for _, line := range strings.Split(strings.TrimSpace(markRead(t, marksPath(b.data, attachProject))), "\n") {
		if line != mark+" "+b.mineRoot {
			t.Errorf("on record: %q, in the repository: %s", line, mark)
		}
	}
}
