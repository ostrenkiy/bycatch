package watch

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/home"
)

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.invalid", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.invalid")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

const (
	mark  = "**2026-12-24 · Keep v1 until March**"
	whole = "# Decisions\n\n- " + mark + "\n  Two customers.\n  Owner: ana\n"
)

// repo is a repository whose rules file lies in sub, with a linked worktree w on the branch
// w. The text goes into the worktree.
type repo struct{ main, w string }

func newRepo(t *testing.T, sub string) repo {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not on PATH")
	}
	base := t.TempDir()
	top := filepath.Join(base, "main")
	write(t, filepath.Join(top, sub, "AGENTS.md"), "# Agents\n")
	git(t, top, "init", "-q", "-b", "main")
	git(t, top, "add", "-A")
	git(t, top, "commit", "-qm", "first")
	git(t, top, "worktree", "add", "-q", filepath.Join(base, "w"), "-b", "w")
	return repo{main: filepath.Join(top, sub), w: filepath.Join(base, "w", sub)}
}

func (r repo) commit(t *testing.T) {
	t.Helper()
	git(t, r.w, "add", "-A")
	git(t, r.w, "commit", "-qm", "work")
}

func (r repo) remove(t *testing.T) {
	t.Helper()
	git(t, r.main, "worktree", "remove", "--force", r.w)
}

// The life of an entry, step by step: what Look says from the main working tree.
func TestLook(t *testing.T) {
	for name, c := range map[string]struct {
		then func(t *testing.T, r repo)
		want home.Standing
	}{
		"it was just written": {func(*testing.T, repo) {}, home.Stands},
		"committed, not merged": {func(t *testing.T, r repo) {
			r.commit(t)
		}, home.Stands},
		"wrapped and indented anew, moved up": {func(t *testing.T, r repo) {
			write(t, filepath.Join(r.w, "docs/decisions.md"), "* **2026-12-24 ·\r\n    Keep v1\r\n    until March**\r\n\r\n# End\r\n")
		}, home.Stands},
		"the worktree was deleted before a commit": {func(t *testing.T, r repo) {
			r.remove(t)
		}, home.Lost},
		"the change was undone": {func(t *testing.T, r repo) {
			git(t, r.w, "clean", "-qfd")
		}, home.Lost},
		"committed, the worktree is gone, the branch waits": {func(t *testing.T, r repo) {
			r.commit(t)
			r.remove(t)
		}, home.NotFound},
		"merged": {func(t *testing.T, r repo) {
			r.commit(t)
			git(t, r.main, "merge", "-q", "w")
		}, home.Safe},
		"squashed, and worktree and branch are gone": {func(t *testing.T, r repo) {
			r.commit(t)
			git(t, r.main, "merge", "-q", "--squash", "w")
			git(t, r.main, "commit", "-qm", "squashed")
			r.remove(t)
			git(t, r.main, "branch", "-q", "-D", "w")
		}, home.Safe},
		"locked away on a disk that is not there": {func(t *testing.T, r repo) {
			git(t, r.main, "worktree", "lock", r.w)
			os.RemoveAll(r.w)
		}, home.CannotTell},
	} {
		// The rules file can lie in the top directory, or in a project further down.
		for _, sub := range []string{"", "apps/web"} {
			if sub != "" && strings.HasPrefix(name, "locked") {
				continue // there it is the directory above that has to go
			}
			t.Run(name+" "+sub, func(t *testing.T) {
				t.Parallel()
				r := newRepo(t, sub)
				write(t, filepath.Join(r.w, "docs/decisions.md"), whole)
				if sub != "" {
					r.w = filepath.Clean(filepath.Join(r.w, "..", ".."))
					trace := Trace(filepath.Join(r.w, sub), "docs/decisions.md", mark)
					inner := repo{main: r.main, w: r.w}
					if strings.HasPrefix(name, "wrapped") || strings.HasPrefix(name, "the change") {
						inner.w = filepath.Join(r.w, sub)
					}
					c.then(t, inner)
					if got := Look(r.main, []string{trace})[0]; got != c.want {
						t.Errorf("standing %d, want %d", got, c.want)
					}
					return
				}
				trace := Trace(r.w, "docs/decisions.md", mark)
				c.then(t, r)
				if got := Look(r.main, []string{trace})[0]; got != c.want {
					t.Errorf("standing %d, want %d", got, c.want)
				}
			})
		}
	}
}

// An agent put the item into a file by hand: only the file is known. It was in other
// working trees before, so that it is there proves nothing.
func TestLookAtAFileThatWasWrittenByHand(t *testing.T) {
	for name, c := range map[string]struct {
		file string
		then func(t *testing.T, r repo)
		want home.Standing
	}{
		"it stands": {"AGENTS.md", func(*testing.T, repo) {}, home.Stands},
		"the worktree was deleted before a commit": {"AGENTS.md", func(t *testing.T, r repo) {
			r.remove(t)
		}, home.Lost},
		"a new file, deleted before a commit": {"docs/rules.md", func(t *testing.T, r repo) {
			r.remove(t)
		}, home.Lost},
		"committed, and the worktree is gone": {"AGENTS.md", func(t *testing.T, r repo) {
			r.commit(t)
			r.remove(t)
		}, home.Stands},
		"a new file, committed, and the worktree is gone": {"docs/rules.md", func(t *testing.T, r repo) {
			r.commit(t)
			r.remove(t)
		}, home.NotFound},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newRepo(t, "")
			write(t, filepath.Join(r.w, c.file), "# Agents\n\nRun the linter.\n")
			trace := Trace(r.w, c.file, "")
			c.then(t, r)
			if got := Look(r.main, []string{trace})[0]; got != c.want {
				t.Errorf("standing %d, want %d", got, c.want)
			}
		})
	}
}

// Another clone of the repository that uses the same buffer sees the entry once it has it.
func TestLookFromAnotherClone(t *testing.T) {
	r := newRepo(t, "")
	write(t, filepath.Join(r.w, "docs/decisions.md"), whole)
	trace := Trace(r.w, "docs/decisions.md", mark)
	r.commit(t)
	clone := filepath.Join(t.TempDir(), "clone")
	git(t, r.main, "clone", "-q", "-b", "w", r.main, clone)
	if got := Look(clone, []string{trace})[0]; got != home.Safe {
		t.Errorf("standing %d, want safe", got)
	}
}

func TestLookOutsideGit(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "notes")
	write(t, filepath.Join(root, "decisions.md"), whole)
	trace := Trace(root, "decisions.md", mark)
	look := func(want home.Standing) {
		t.Helper()
		if got := Look(root, []string{trace})[0]; got != want {
			t.Errorf("standing %d, want %d", got, want)
		}
	}
	look(home.Stands)
	write(t, filepath.Join(root, "decisions.md"), "# Decisions\n")
	look(home.NotFound)
	os.RemoveAll(root)
	look(home.CannotTell)
}

// A file that is there and cannot be read is no reason to call the entry lost.
func TestLookAtWhatCannotBeRead(t *testing.T) {
	r := newRepo(t, "")
	file := filepath.Join(r.w, "docs", "decisions.md")
	write(t, file, whole)
	trace := Trace(r.w, "docs/decisions.md", mark)
	write(t, file, strings.Repeat("x", maxFileBytes+1))
	if got := Look(r.main, []string{trace})[0]; got != home.CannotTell {
		t.Errorf("a file that is too large: standing %d, want CannotTell", got)
	}
	os.Remove(file)
	if err := os.Mkdir(file, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := Look(r.main, []string{trace})[0]; got != home.CannotTell {
		t.Errorf("a directory in its place: standing %d, want CannotTell", got)
	}
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		return // a mode closes nothing there
	}
	docs := filepath.Dir(file)
	if err := os.Chmod(docs, 0); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(docs, 0o755)
	if got := Look(r.main, []string{trace})[0]; got != home.CannotTell {
		t.Errorf("a directory that is closed: standing %d, want CannotTell", got)
	}
}
