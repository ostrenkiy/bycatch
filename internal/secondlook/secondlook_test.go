package secondlook

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/home/run"
)

// repo is a repository on main with a remote, one commit there, and a way to run git in it.
func repo(t *testing.T, remote bool) (string, func(args ...string)) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not on PATH")
	}
	base := t.TempDir()
	dir := filepath.Join(base, "work")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1",
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.invalid", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.invalid")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
		}
	}
	git("init", "-q", "-b", "main")
	write(t, dir, "a.go", 1)
	git("add", "-A")
	git("commit", "-qm", "first", "--date=2026-01-01T00:00:00Z")
	if remote {
		git("init", "-q", "--bare", filepath.Join(base, "remote.git"))
		git("remote", "add", "origin", filepath.Join(base, "remote.git"))
		git("push", "-q", "-u", "origin", "main")
	}
	return dir, git
}

func write(t *testing.T, dir, file string, lines int) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, file), []byte(strings.Repeat("x\n", lines)), 0o644); err != nil {
		t.Fatal(err)
	}
}

func of(t *testing.T, dir string) Change {
	t.Helper()
	c, ok := Of(context.Background(), run.Git, dir)
	if !ok {
		t.Fatal("no change found")
	}
	return c
}

func TestABranchIsReadFromWhereItLeftMain(t *testing.T) {
	dir, git := repo(t, true)
	if c, ok := Of(context.Background(), run.Git, dir); ok {
		t.Errorf("a first commit alone is a change: %+v", c)
	}
	git("checkout", "-q", "-b", "feat/x")
	if _, ok := Of(context.Background(), run.Git, dir); ok {
		t.Error("a branch without a commit is a change")
	}
	write(t, dir, "b.go", 30)
	write(t, dir, "notes.md", 500)
	write(t, dir, "package-lock.json", 500)
	git("add", "-A")
	git("commit", "-qm", "work", "--date=2026-02-01T00:00:00Z")
	c := of(t, dir)
	if c.Branch != "feat/x" || c.Main || c.Pushed || c.Lines != 30 || c.Onto != "origin/main" || !c.Remote {
		t.Errorf("before the push: %+v", c)
	}
	git("push", "-q", "origin", "feat/x")
	began := c.Began
	if c = of(t, dir); !c.Pushed || began == "" {
		t.Errorf("after the push: %+v", c)
	}
	// A file that moved is no new code, and the branch stays the same one after a rebase.
	git("checkout", "-q", "main")
	write(t, dir, "c.go", 90)
	git("add", "-A")
	git("commit", "-qm", "other work")
	git("push", "-q")
	git("checkout", "-q", "feat/x")
	git("mv", "a.go", "moved.go")
	git("commit", "-qm", "move")
	git("rebase", "-q", "main")
	if c = of(t, dir); c.Pushed || c.Lines != 30 || c.Began != began {
		t.Errorf("after a rebase: %+v, began %s", c, began)
	}
	git("checkout", "-q", "--detach")
	if _, ok := Of(context.Background(), run.Git, dir); ok {
		t.Error("a change without a branch")
	}
}

func TestTheMainBranchIsReadFromItsLastPush(t *testing.T) {
	dir, git := repo(t, true)
	for _, file := range []string{"b.go", "c.go"} {
		write(t, dir, file, 15)
		git("add", "-A")
		git("commit", "-qm", file)
	}
	git("push", "-q")
	if c := of(t, dir); !c.Main || !c.Pushed || c.Lines != 30 || c.Onto != "" {
		t.Errorf("two commits in one push: %+v", c)
	}
	dir, git = repo(t, false)
	write(t, dir, "b.go", 15)
	git("add", "-A")
	git("commit", "-qm", "b")
	if c := of(t, dir); !c.Main || c.Pushed || c.Remote || c.Lines != 15 {
		t.Errorf("without a remote: %+v", c)
	}
	if _, ok := Of(context.Background(), run.Git, t.TempDir()); ok {
		t.Error("a folder that is no repository has a change")
	}
}
