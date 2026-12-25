package project

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
)

// repoTree is tree for the tests of RepoRoot. They need a place that is not inside a
// git repository already; a temp directory is one unless the tests themselves were told
// to keep theirs in a checkout.
func repoTree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := tree(t, files)
	if above := gitCommonDir(filepath.Dir(root)); above != "" {
		t.Skipf("the temp directory is inside a git repository (%s): these tests need a place outside any", above)
	}
	return root
}

func repoRoot(t *testing.T, dir string) string {
	t.Helper()
	root, err := RepoRoot(dir)
	if err != nil {
		t.Fatalf("RepoRoot(%s): %v", dir, err)
	}
	return root
}

func repoWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// repoWorktree writes by hand what `git worktree add` leaves: the `.git` file of the
// working tree, and in the repository the worktree's git directory with the way to the
// common directory and the way back to that file.
func repoWorktree(t *testing.T, common, worktree, id string) {
	t.Helper()
	gitDir := filepath.Join(common, "worktrees", id)
	repoWrite(t, filepath.Join(worktree, ".git"), "gitdir: "+gitDir+"\n")
	repoWrite(t, filepath.Join(gitDir, "commondir"), "../..\n")
	repoWrite(t, filepath.Join(gitDir, "gitdir"), filepath.Join(worktree, ".git")+"\n")
}

// Rule 1 of the attachment: the identity of a repository is the real path of its git
// common directory, the same from every directory and every worktree of it.
func TestRepoRoot(t *testing.T) {
	root := repoTree(t, map[string]string{
		"repo/.git/HEAD":       "ref: refs/heads/main\n",
		"repo/a/b/c/":          "",
		"plain/deep/down/":     "",
		"wt/src/pkg/":          "",
		"elsewhere/wt-rel/x/":  "",
		"bare.git/HEAD":        "ref: refs/heads/main\n",
		"of-bare/":             "",
		"links/":               "",
		"repo/.git/worktrees/": "",
	})
	common := filepath.Join(root, "repo", ".git")
	repoWorktree(t, common, filepath.Join(root, "wt"), "wt")
	// The same with relative paths, as git writes them with worktree.useRelativePaths:
	// the `.git` file's against the working tree, the way back against the git directory.
	rel := filepath.Join(root, "elsewhere", "wt-rel")
	repoWrite(t, filepath.Join(rel, ".git"), "gitdir: ../../repo/.git/worktrees/wt-rel\n")
	repoWrite(t, filepath.Join(common, "worktrees", "wt-rel", "commondir"), "../..\n")
	repoWrite(t, filepath.Join(common, "worktrees", "wt-rel", "gitdir"), "../../../../elsewhere/wt-rel/.git\n")
	// A bare repository has worktrees and no working tree of its own.
	repoWorktree(t, filepath.Join(root, "bare.git"), filepath.Join(root, "of-bare"), "of-bare")

	for name, target := range map[string]string{"to-repo": "repo", "to-wt": "wt", "to-plain": "plain"} {
		if err := os.Symlink(filepath.Join(root, target), filepath.Join(root, "links", name)); err != nil {
			t.Fatal(err)
		}
	}

	tests := []struct {
		name string
		dir  string
		want string
	}{
		{"a plain repository: its .git directory", "repo", "repo/.git"},
		{"a directory deep inside it", "repo/a/b/c", "repo/.git"},
		{"a linked worktree: the repository's common directory", "wt", "repo/.git"},
		{"a directory inside the worktree", "wt/src/pkg", "repo/.git"},
		{"a worktree linked by relative paths", "elsewhere/wt-rel/x", "repo/.git"},
		{"a worktree of a bare repository", "of-bare", "bare.git"},
		{"the repository through a symbolic link", "links/to-repo", "repo/.git"},
		{"a directory of it through a symbolic link", "links/to-repo/a/b", "repo/.git"},
		{"the worktree through a symbolic link", "links/to-wt/src", "repo/.git"},
		{"no git at all: the directory itself", "plain/deep/down", "plain/deep/down"},
		{"no git at all, through a symbolic link: the real directory", "links/to-plain/deep", "plain/deep"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := repoRoot(t, filepath.Join(root, filepath.FromSlash(tt.dir)))
			if want := filepath.Join(root, filepath.FromSlash(tt.want)); got != want {
				t.Errorf("RepoRoot = %s\nwant       %s", got, want)
			}
		})
	}

	// RepoAbove is the same question asked from a working directory, with one answer
	// more: in no repository at all.
	for _, tt := range tests {
		dir := filepath.Join(root, filepath.FromSlash(tt.dir))
		got, inside, err := RepoAbove(dir)
		if strings.HasPrefix(tt.name, "no git at all") {
			if err != nil || inside || got != "" {
				t.Errorf("RepoAbove(%s) = %q, inside %v, %v; want outside any repository", dir, got, inside, err)
			}
			continue
		}
		if want := filepath.Join(root, filepath.FromSlash(tt.want)); err != nil || !inside || got != want {
			t.Errorf("RepoAbove(%s) = %q, inside %v, %v; want %s", dir, got, inside, err, want)
		}
	}
	if _, _, err := RepoAbove("repo"); err == nil {
		t.Error("a relative working directory was given an answer")
	}

	// A path that is not clean is the same directory.
	if got := repoRoot(t, filepath.Join(root, "repo", "a")+string(filepath.Separator)+".."+string(filepath.Separator)+"a"); got != common {
		t.Errorf("an unclean path: %s", got)
	}
	// A relative path is the caller's mistake: it would be another directory wherever
	// the command runs.
	if _, err := RepoRoot("repo"); err == nil {
		t.Error("a relative directory was given an identity")
	}
}

// A `.git` that is not what git writes is not followed: the identity falls back to the
// directory of the project file. That is the safe side, since a repository under an
// identity of its own is attached to nothing. The first `.git` on the way up decides.
func TestRepoRootOfAMalformedGit(t *testing.T) {
	type bed struct {
		root, dir, git string // the temp root, the directory asked about, its .git
		victim         string // the common directory of somebody else's repository
		victimWT       string // that repository's real worktree, with its git directory
	}
	big := "gitdir: " + strings.Repeat("a/", maxGitFileBytes/2) + "x\n"
	tests := []struct {
		name string
		make func(t *testing.T, b bed)
	}{
		{"an empty file", func(t *testing.T, b bed) { repoWrite(t, b.git, "") }},
		{"a file that says something else", func(t *testing.T, b bed) { repoWrite(t, b.git, "not a git file\n") }},
		{"gitdir without a path", func(t *testing.T, b bed) { repoWrite(t, b.git, "gitdir: \n") }},
		{"gitdir without the space", func(t *testing.T, b bed) { repoWrite(t, b.git, "gitdir:"+b.victim+"\n") }},
		{"a path that leads nowhere", func(t *testing.T, b bed) { repoWrite(t, b.git, "gitdir: "+filepath.Join(b.root, "gone")+"\n") }},
		{"more than one line", func(t *testing.T, b bed) {
			repoWorktree(t, b.victim, b.dir, "x")
			repoWrite(t, b.git, "gitdir: "+filepath.Join(b.victim, "worktrees", "x")+"\nand more\n")
		}},
		{"a NUL in the path", func(t *testing.T, b bed) { repoWrite(t, b.git, "gitdir: "+b.victim+"\x00\n") }},
		{"a file larger than a path can be", func(t *testing.T, b bed) { repoWrite(t, b.git, big) }},
		{"a git directory without commondir, as a submodule has", func(t *testing.T, b bed) {
			mod := filepath.Join(b.victim, "modules", "sub")
			repoWrite(t, filepath.Join(mod, "HEAD"), "ref: refs/heads/main\n")
			repoWrite(t, b.git, "gitdir: "+mod+"\n")
		}},
		{"a commondir that leads nowhere", func(t *testing.T, b bed) {
			repoWorktree(t, b.victim, b.dir, "x")
			repoWrite(t, filepath.Join(b.victim, "worktrees", "x", "commondir"), "../../../gone\n")
		}},
		{"a commondir that names a file", func(t *testing.T, b bed) {
			repoWorktree(t, b.victim, b.dir, "x")
			repoWrite(t, filepath.Join(b.victim, "worktrees", "x", "commondir"), "../../HEAD\n")
		}},
		// The claims. A `.git` file is one line that an archive can carry, and each of
		// these points it at the repository a backlog belongs to.
		{"a claim on another repository's git directory", func(t *testing.T, b bed) { repoWrite(t, b.git, "gitdir: "+b.victim+"\n") }},
		{"a claim on another repository's worktree: the way back names that worktree", func(t *testing.T, b bed) {
			repoWrite(t, b.git, "gitdir: "+filepath.Join(b.victim, "worktrees", "real")+"\n")
		}},
		{"a worktree's git directory without the way back", func(t *testing.T, b bed) {
			repoWorktree(t, b.victim, b.dir, "x")
			if err := os.Remove(filepath.Join(b.victim, "worktrees", "x", "gitdir")); err != nil {
				t.Fatal(err)
			}
		}},
		{"a symbolic link to another repository's git directory", func(t *testing.T, b bed) {
			if err := os.Symlink(b.victim, b.git); err != nil {
				t.Fatal(err)
			}
		}},
		{"a symbolic link to another worktree's .git file", func(t *testing.T, b bed) {
			if err := os.Symlink(filepath.Join(b.victimWT, ".git"), b.git); err != nil {
				t.Fatal(err)
			}
		}},
		{"a named pipe, which is not opened", func(t *testing.T, b bed) {
			if runtime.GOOS == "windows" {
				t.Skip("Windows has no named pipe that is a file in a directory; mkfifo from Git for Windows makes something else")
			}
			if out, err := exec.Command("mkfifo", b.git).CombinedOutput(); err != nil {
				t.Skipf("no named pipes here: %v %s", err, out)
			}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := repoTree(t, map[string]string{
				"victim/.git/HEAD": "ref: refs/heads/main\n",
				"victim-wt/":       "",
				"clone/sub/dir/":   "",
			})
			b := bed{
				root:     root,
				dir:      filepath.Join(root, "clone"),
				git:      filepath.Join(root, "clone", ".git"),
				victim:   filepath.Join(root, "victim", ".git"),
				victimWT: filepath.Join(root, "victim-wt"),
			}
			repoWorktree(t, b.victim, b.victimWT, "real")
			if got := repoRoot(t, b.victimWT); got != b.victim {
				t.Fatalf("the bed's own worktree resolves to %s, want %s", got, b.victim)
			}
			tt.make(t, b)

			for _, dir := range []string{b.dir, filepath.Join(b.dir, "sub", "dir")} {
				if got := repoRoot(t, dir); got != dir {
					t.Errorf("RepoRoot(%s) = %s, want the directory itself", dir, got)
				}
				// From a working directory it is a repository all the same, never the
				// one that was claimed: the top of this working tree.
				if got, inside, err := RepoAbove(dir); err != nil || !inside || got != b.dir {
					t.Errorf("RepoAbove(%s) = %q, inside %v, %v; want the top of the working tree %s", dir, got, inside, err, b.dir)
				}
			}
		})
	}

	// The first `.git` decides. A repository further up merely contains this one, and
	// its identity is not handed to what was unpacked inside it.
	root := repoTree(t, map[string]string{
		"outer/.git/HEAD":       "ref: refs/heads/main\n",
		"outer/vendor/inner/x/": "",
	})
	inner := filepath.Join(root, "outer", "vendor", "inner")
	repoWrite(t, filepath.Join(inner, ".git"), "gitdir: /nowhere\n")
	if got := repoRoot(t, filepath.Join(inner, "x")); got != filepath.Join(inner, "x") {
		t.Errorf("below a malformed .git inside another repository: %s, want the directory itself", got)
	}
	if got, want := repoRoot(t, filepath.Join(root, "outer", "vendor")), filepath.Join(root, "outer", ".git"); got != want {
		t.Errorf("beside it, in the outer repository: %s, want %s", got, want)
	}
}

// The record keeps one identity to a line, so one with a line break in it is refused,
// whether it is the repository's path or the directory's own.
func TestRepoRootWithALineBreakIsRefused(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no line breaks in file names")
	}
	root := repoTree(t, map[string]string{"plain/": ""})
	for _, name := range []string{"two\nlines", "carriage\rreturn"} {
		for _, git := range []bool{false, true} {
			dir := filepath.Join(root, name)
			if git {
				dir = filepath.Join(root, "repo", name)
				if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
					t.Skipf("cannot make a directory with a line break in its name: %v", err)
				}
			} else if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Skipf("cannot make a directory with a line break in its name: %v", err)
			}
			_, err := RepoRoot(dir)
			e := wantError(t, err, api.CodeRefused)
			if strings.ContainsAny(e.Message, "\n\r") || len(e.Hints) == 0 {
				t.Errorf("the refusal has to stay on one line and say what to do: %q %q", e.Message, e.Hints)
			}
		}
	}
}

// The same with a repository and a worktree that git made.
func TestRepoRootWithRealGit(t *testing.T) {
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git is not on PATH")
	}
	root := repoTree(t, map[string]string{"main/src/": "", "home/": ""})
	main := filepath.Join(root, "main")
	run := func(dir string, args ...string) string {
		t.Helper()
		cmd := exec.Command(git, args...)
		cmd.Dir = dir
		// This machine's git configuration stays out of it.
		cmd.Env = []string{
			"PATH=" + os.Getenv("PATH"), "HOME=" + filepath.Join(root, "home"),
			"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull,
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.invalid",
			"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.invalid",
		}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run(main, "init", "-q")
	run(main, "commit", "-q", "--allow-empty", "-m", "first")
	run(main, "worktree", "add", "-q", "-b", "side", filepath.Join(root, "side"))
	if err := os.MkdirAll(filepath.Join(root, "side", "pkg", "deep"), 0o755); err != nil {
		t.Fatal(err)
	}

	// What git itself calls the common directory, from the worktree.
	said := run(filepath.Join(root, "side"), "rev-parse", "--git-common-dir")
	if !filepath.IsAbs(said) {
		said = filepath.Join(root, "side", said)
	}
	want, err := filepath.EvalSymlinks(said)
	if err != nil {
		t.Fatal(err)
	}
	if want != filepath.Join(main, ".git") {
		t.Fatalf("git names %s as the common directory, the test expects %s", want, filepath.Join(main, ".git"))
	}
	for _, dir := range []string{main, filepath.Join(main, "src"), filepath.Join(root, "side"), filepath.Join(root, "side", "pkg", "deep")} {
		if got := repoRoot(t, dir); got != want {
			t.Errorf("RepoRoot(%s) = %s, want %s", dir, got, want)
		}
	}

	// A worktree that git moved is still the same repository.
	run(main, "worktree", "move", filepath.Join(root, "side"), filepath.Join(root, "moved"))
	if got := repoRoot(t, filepath.Join(root, "moved", "pkg")); got != want {
		t.Errorf("after git worktree move: %s, want %s", got, want)
	}
	// A second repository is another one.
	other := filepath.Join(root, "other")
	if err := os.Mkdir(other, 0o755); err != nil {
		t.Fatal(err)
	}
	run(other, "init", "-q")
	if got := repoRoot(t, other); got == want || got != filepath.Join(other, ".git") {
		t.Errorf("a second repository: %s", got)
	}
}

// The addresses of the remotes are read from the repository's configuration, from any of its
// worktrees, and from remotes alone.
func TestGitRemotes(t *testing.T) {
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git is not on PATH")
	}
	root := t.TempDir()
	main, side := filepath.Join(root, "main"), filepath.Join(root, "side")
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command(git, append([]string{"-C", main, "-c", "user.name=t", "-c", "user.email=t@example.test"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	if err := os.Mkdir(main, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := GitRemotes(main); got != nil {
		t.Errorf("without a repository: %q", got)
	}
	run("init", "-q")
	if got := GitRemotes(main); got != nil {
		t.Errorf("without a remote: %q", got)
	}
	run("remote", "add", "origin", "git@example.test:ana/shop.git")
	run("remote", "add", "other", "https://ana:secret@git.example.test/shop")
	run("config", "branch.main.url", "not-a-remote")
	run("commit", "-q", "--allow-empty", "-m", "first")
	run("worktree", "add", "-q", "-b", "side", side)
	want := []string{"git@example.test:ana/shop.git", "https://ana:secret@git.example.test/shop"}
	for _, dir := range []string{main, side} {
		if got := GitRemotes(dir); !slices.Equal(got, want) {
			t.Errorf("in %s: %q, want %q", dir, got, want)
		}
	}
}
