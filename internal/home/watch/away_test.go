package watch

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// away is a repository with a main working tree on main and a linked one on weekend, both with the
// file CLAUDE.md. Only what Git keeps about branches is made up here.
func away(t *testing.T) (top, linked string, write func(dir, text string)) {
	t.Helper()
	base := t.TempDir()
	if real, err := filepath.EvalSymlinks(base); err == nil {
		base = real
	}
	top, linked = filepath.Join(base, "boats"), filepath.Join(base, "boats-weekend")
	put := func(text string, parts ...string) {
		t.Helper()
		file := filepath.Join(parts...)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git := filepath.Join(top, ".git")
	for _, dir := range []string{"objects", "refs"} {
		if err := os.MkdirAll(filepath.Join(git, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	put("ref: refs/heads/main\n", git, "HEAD")
	put("ref: refs/heads/weekend\n", git, "worktrees", "w", "HEAD")
	put("../..\n", git, "worktrees", "w", "commondir")
	put(filepath.Join(linked, ".git")+"\n", git, "worktrees", "w", "gitdir")
	put("gitdir: "+filepath.Join(git, "worktrees", "w")+"\n", linked, ".git")
	write = func(dir, text string) { t.Helper(); put(text, dir, "CLAUDE.md") }
	write(top, "Boats.\n")
	write(linked, "Boats.\n")
	return top, linked, write
}

func TestAway(t *testing.T) {
	says := func(text string) bool { return strings.Contains(text, "VAT") }
	look := func(t *testing.T, root, trace, noted, want string) {
		t.Helper()
		branch, away := Files{Root: root}.Away(trace, "CLAUDE.md", noted, says)
		if branch = map[bool]string{true: branch}[away]; branch != want {
			t.Errorf("away on %q, want %q", branch, want)
		}
	}
	t.Run("in a second working tree", func(t *testing.T) {
		top, linked, write := away(t)
		write(linked, "No VAT.\n")
		trace := Files{Root: linked}.Trace("CLAUDE.md")
		look(t, top, trace, "", "weekend")
		look(t, linked, trace, "", "")
		write(top, "No VAT.\n") // merged
		look(t, top, trace, "", "")
	})
	t.Run("put there in other words", func(t *testing.T) {
		top, linked, _ := away(t)
		look(t, top, Files{Root: linked}.Trace("CLAUDE.md"), "", "")
	})
	t.Run("one working tree that goes from branch to branch", func(t *testing.T) {
		top, _, _ := away(t)
		trace := Files{Root: top}.Trace("CLAUDE.md")
		if err := os.WriteFile(filepath.Join(top, ".git", "HEAD"), []byte("ref: refs/heads/guests\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		look(t, top, trace, "", "main")
	})
	t.Run("put there on another machine", func(t *testing.T) {
		top, _, _ := away(t)
		look(t, top, "", "weekend", "weekend")
		look(t, top, "", "main", "")
		look(t, top, "", "", "")
		if err := os.Remove(filepath.Join(top, "CLAUDE.md")); err != nil {
			t.Fatal(err)
		}
		look(t, top, "", "weekend", "weekend")
	})
	t.Run("outside a repository", func(t *testing.T) { look(t, t.TempDir(), "", "weekend", "") })
}
