package project

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// What is read here is what Git writes, so these tests let git write it.

// gitIn runs git in a directory, with nobody's settings.
func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	gitAt(t, time.Now(), dir, args...)
}

// gitAt is gitIn with the time that git writes down.
func gitAt(t *testing.T, at time.Time, dir string, args ...string) {
	t.Helper()
	date := strconv.FormatInt(at.Unix(), 10) + " +0000"
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.invalid", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.invalid",
		"GIT_AUTHOR_DATE="+date, "GIT_COMMITTER_DATE="+date)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

func commit(t *testing.T, dir, file string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, file), []byte(file), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-qm", file)
}

// gitRepo is a repository with one commit on main and one linked worktree on the branch b.
// Both branches were made an hour ago: Git writes whole seconds, so a branch made in the same
// second as a send is taken for one that was made after it.
func gitRepo(t *testing.T) (main, linked string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not on PATH")
	}
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	main, linked = filepath.Join(base, "main"), filepath.Join(base, "trees", "linked")
	if err := os.MkdirAll(main, 0o755); err != nil {
		t.Fatal(err)
	}
	gitIn(t, main, "init", "-q", "-b", "main")
	before := time.Now().Add(-time.Hour)
	gitAt(t, before, main, "commit", "-q", "--allow-empty", "-m", "first")
	gitAt(t, before, main, "worktree", "add", "-q", linked, "-b", "b")
	return main, linked
}

func checkoutOf(t *testing.T, dir string) Checkout {
	t.Helper()
	c, ok := CheckoutOf(dir)
	if !ok {
		t.Fatalf("%s is not read as a working tree", dir)
	}
	return c
}

func TestCheckoutOf(t *testing.T) {
	main, linked := gitRepo(t)
	m, l := checkoutOf(t, main), checkoutOf(t, linked)
	if m.Top != main || m.Common != filepath.Join(main, ".git") || m.GitDir != m.Common || m.Branch != "refs/heads/main" || !isObjectName(m.Tip) || m.Log == 0 {
		t.Errorf("the main working tree: %+v", m)
	}
	if l.Top != linked || l.Common != m.Common || l.GitDir != filepath.Join(m.Common, "worktrees", "linked") || l.Branch != "refs/heads/b" || l.Tip != m.Tip {
		t.Errorf("the linked one: %+v", l)
	}
	if err := os.MkdirAll(filepath.Join(linked, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := checkoutOf(t, filepath.Join(linked, "sub")); got != l {
		t.Errorf("from a directory inside: %+v, want %+v", got, l)
	}
	if got := Checkouts(m.Common); !slices.Equal(got, []string{main, linked}) {
		t.Errorf("the working trees: %q", got)
	}
	gitIn(t, main, "pack-refs", "--all")
	if got := checkoutOf(t, linked); got.Tip != m.Tip {
		t.Errorf("with packed refs the tip is %q, want %q", got.Tip, m.Tip)
	}
	gitIn(t, linked, "checkout", "-q", "--detach")
	if got := checkoutOf(t, linked); got.Branch != "" || got.Tip != m.Tip {
		t.Errorf("on no branch: %+v", got)
	}
	if _, ok := CheckoutOf(t.TempDir()); ok {
		t.Error("a directory outside any repository is read as a working tree")
	}
}

func TestPresence(t *testing.T) {
	is := func(t *testing.T, c Checkout, want Presence) {
		t.Helper()
		if got := c.Presence(); got != want {
			t.Errorf("presence %d, want %d", got, want)
		}
	}
	t.Run("removed with git", func(t *testing.T) {
		main, linked := gitRepo(t)
		c := checkoutOf(t, linked)
		is(t, c, Present)
		gitIn(t, main, "worktree", "remove", "--force", linked)
		is(t, c, Removed)
	})
	t.Run("deleted by hand", func(t *testing.T) {
		_, linked := gitRepo(t)
		c := checkoutOf(t, linked)
		os.RemoveAll(linked)
		is(t, c, Removed)
	})
	t.Run("away with the directory it stood in", func(t *testing.T) {
		_, linked := gitRepo(t)
		c := checkoutOf(t, linked)
		os.RemoveAll(filepath.Dir(linked))
		is(t, c, Unreachable)
	})
	t.Run("locked, as a tree on a disk that comes and goes", func(t *testing.T) {
		main, linked := gitRepo(t)
		c := checkoutOf(t, linked)
		gitIn(t, main, "worktree", "lock", linked)
		os.RemoveAll(linked)
		is(t, c, Unreachable)
	})
	t.Run("the whole repository away", func(t *testing.T) {
		main, linked := gitRepo(t)
		m, l := checkoutOf(t, main), checkoutOf(t, linked)
		os.RemoveAll(filepath.Dir(main))
		is(t, m, Unreachable)
		is(t, l, Unreachable)
	})
}

func TestMayHaveCommitted(t *testing.T) {
	for name, c := range map[string]struct {
		in   string // where the text was put: the main or the linked working tree
		then func(t *testing.T, main, linked string)
		want bool
	}{
		"nothing happened": {"main", func(*testing.T, string, string) {}, false},
		"committed on the branch": {"linked", func(t *testing.T, _, linked string) {
			commit(t, linked, "x")
		}, true},
		"committed, and the tree and the branch are gone": {"linked", func(t *testing.T, main, linked string) {
			commit(t, linked, "x")
			gitIn(t, main, "worktree", "remove", linked)
			gitIn(t, main, "branch", "-q", "-D", "b")
		}, true},
		"the tree is gone and its branch stands where it stood": {"linked", func(t *testing.T, main, linked string) {
			gitIn(t, main, "worktree", "remove", "--force", linked)
		}, false},
		"others commit meanwhile, on branches they had": {"linked", func(t *testing.T, main, linked string) {
			gitIn(t, main, "worktree", "remove", "--force", linked)
			commit(t, main, "x")
		}, false},
		// AGENTS.md of many repositories: on the default branch, branch first.
		"committed on a branch that was made for it, then back": {"main", func(t *testing.T, main, _ string) {
			gitIn(t, main, "switch", "-q", "-c", "feature")
			commit(t, main, "x")
			gitIn(t, main, "switch", "-q", "main")
		}, true},
		"the same in a tree that is gone": {"linked", func(t *testing.T, main, linked string) {
			gitIn(t, linked, "switch", "-q", "-c", "feature")
			commit(t, linked, "x")
			gitIn(t, main, "worktree", "remove", linked)
		}, true},
		"switched to another branch and back": {"main", func(t *testing.T, main, _ string) {
			gitIn(t, main, "branch", "other")
			gitIn(t, main, "switch", "-q", "other")
			gitIn(t, main, "switch", "-q", "main")
		}, false},
		"the change was undone": {"main", func(t *testing.T, main, _ string) {
			gitIn(t, main, "reset", "-q", "--hard")
		}, false},
		"the reflog is gone": {"main", func(t *testing.T, main, _ string) {
			os.RemoveAll(filepath.Join(main, ".git", "logs"))
		}, true},
		"on no branch, and the tree is gone": {"detached", func(t *testing.T, main, linked string) {
			gitIn(t, main, "worktree", "remove", "--force", linked)
		}, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			main, linked := gitRepo(t)
			dir := linked
			if c.in == "main" {
				dir = main
			}
			if c.in == "detached" {
				gitIn(t, linked, "checkout", "-q", "--detach")
			}
			was, at := checkoutOf(t, dir), time.Now()
			c.then(t, main, linked)
			if got := was.MayHaveCommitted(at); got != c.want {
				t.Errorf("may have committed: %v, want %v", got, c.want)
			}
		})
	}
}

// A repository whose refs are in a form this program does not read gives no certain answer.
func TestATipThatCannotBeRead(t *testing.T) {
	main, _ := gitRepo(t)
	if err := os.WriteFile(filepath.Join(main, ".git", "HEAD"), []byte("ref: refs/heads/.invalid\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	c := checkoutOf(t, main)
	if c.Tip != "" || !c.MayHaveCommitted(time.Now()) {
		t.Errorf("%+v is taken for a tree where nothing was committed", c)
	}
	for _, ref := range []string{"refs/heads/../../../x", "refs/tags/v1", "refs/heads/"} {
		if got := refTip(c.Common, ref); got != "" {
			t.Errorf("refTip(%q) = %q", ref, got)
		}
	}
}
