package setup

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ostrenkiy/tq/internal/api"
)

// readOnly makes a directory unwritable for the length of a test, the way a harness
// sandbox presents a path it protects.
func readOnly(t *testing.T, dir string) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("permission bits do not stop root")
	}
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o755) })
}

// DESIGN section 9: when run inside a harness sandbox that protects .claude/, .codex/ or
// .agents/, init says so instead of failing halfway.
func TestProtectedDirectories(t *testing.T) {
	for _, protected := range []string{".claude", ".codex", ".agents"} {
		t.Run("install/"+protected, func(t *testing.T) {
			dir := repo(t, map[string]string{"README.md": "hello\n"})
			if err := os.Mkdir(filepath.Join(dir, protected), 0o755); err != nil {
				t.Fatal(err)
			}
			before := tree(t, dir)
			data := filepath.Join(t.TempDir(), "data")
			readOnly(t, filepath.Join(dir, protected))

			_, err := Install(Options{Root: dir, DataDir: data, Rand: suffix()})
			if err == nil {
				t.Fatal("no error")
			}
			e := apiError(t, err, api.CodeConflict)
			for _, want := range []string{"cannot write " + protected + "/", "permission denied", "harness sandbox protects .claude/, .codex/ and .agents/", "nothing was changed"} {
				if !strings.Contains(e.Message, want) {
					t.Errorf("message does not say %q: %s", want, e.Message)
				}
			}
			if hint := e.Hints[0]; !strings.Contains(hint, "ask a person to run `tq init` in a normal terminal") {
				t.Errorf("hint: %q", hint)
			}
			// Not halfway: the project file and the other harness's files are not there
			// either, and neither is the data directory.
			sameTree(t, "after the failed install", tree(t, dir), before)
			if _, err := os.Stat(data); err == nil {
				t.Error("the data directory was left behind")
			}
		})
	}

	// The same for --remove, on a directory further down, so that files before it in
	// the run have already been deleted when the failure comes: they are put back.
	for _, protected := range []string{".claude/skills/tq", ".codex/rules", ".agents/skills/tq"} {
		t.Run("remove/"+protected, func(t *testing.T) {
			dir := repo(t, map[string]string{".claude/settings.json": claudeSettingsBefore, "AGENTS.md": "# Agents\n"})
			install(t, Options{Root: dir})
			before := tree(t, dir)
			readOnly(t, filepath.Join(dir, protected))

			_, err := Remove(Options{Root: dir})
			if err == nil {
				t.Fatal("no error")
			}
			e := apiError(t, err, api.CodeConflict)
			if !strings.Contains(e.Message, "cannot remove "+protected+"/") || !strings.Contains(e.Message, "nothing was changed") {
				t.Errorf("message: %s", e.Message)
			}
			if hint := e.Hints[0]; !strings.Contains(hint, "`tq init --remove` in a normal terminal") {
				t.Errorf("hint: %q", hint)
			}
			sameTree(t, "after the failed remove", tree(t, dir), before)
		})
	}
}

// A permission problem that is not a sandbox's is reported for what it is.
func TestUnwritableFileOutsideTheProtectedDirectories(t *testing.T) {
	dir := repo(t, map[string]string{"AGENTS.md": "# Agents\n", "sub/keep": ""})
	before := tree(t, dir)
	readOnly(t, dir)
	_, err := Install(Options{Root: dir, Rand: suffix()})
	if err == nil {
		t.Fatal("no error")
	}
	e := apiError(t, err, api.CodeConflict)
	if strings.Contains(e.Message, "sandbox") || !strings.Contains(e.Message, "permission denied") {
		t.Errorf("message: %s", e.Message)
	}
	sameTree(t, "after the failed install", tree(t, dir), before)
}

// A step that fails after others have been made visible undoes them: the tree is the
// one from before the run, whichever step it was.
func TestFailureMidwayIsUndone(t *testing.T) {
	files := map[string]string{
		".claude/settings.json": claudeSettingsBefore,
		".codex/hooks.json":     codexHooksBefore,
		"AGENTS.md":             "# Agents\n",
	}
	real := renameFile
	t.Cleanup(func() { renameFile = real })

	for failAt := 1; failAt <= 7; failAt++ {
		dir := repo(t, files)
		before := tree(t, dir)
		data := filepath.Join(t.TempDir(), "data")
		calls := 0
		renameFile = func(root *os.Root, from, to string) error {
			if calls++; calls == failAt {
				return &os.LinkError{Op: "rename", Old: from, New: to, Err: errors.New("disk fell over")}
			}
			return real(root, from, to)
		}
		_, err := Install(Options{Root: dir, DataDir: data, Rand: suffix()})
		if err == nil {
			t.Fatalf("failing rename %d: no error", failAt)
		}
		e := apiError(t, err, api.CodeInternal)
		if !strings.Contains(e.Message, "disk fell over") || !strings.Contains(e.Message, "nothing was changed") {
			t.Errorf("failing rename %d: message %s", failAt, e.Message)
		}
		sameTree(t, "after a failure at rename "+string(rune('0'+failAt)), tree(t, dir), before)
		if _, err := os.Stat(data); err == nil {
			t.Errorf("failing rename %d: the data directory was left behind", failAt)
		}
	}

	// With every rename working again, the same repository installs.
	renameFile = real
	dir := repo(t, files)
	install(t, Options{Root: dir})
}

// A path that should be a file and is a directory stops the run before anything is written.
func TestDirectoryInTheWay(t *testing.T) {
	dir := repo(t, map[string]string{".codex/hooks.json/keep": ""})
	before := tree(t, dir)
	_, err := Install(Options{Root: dir, Rand: suffix()})
	if err == nil {
		t.Fatal("no error")
	}
	e := apiError(t, err, api.CodeConflict)
	if !strings.Contains(e.Message, "cannot read .codex/hooks.json: is a directory") || !strings.Contains(e.Hints[0], "out of the way") {
		t.Errorf("error: %s / %q", e.Message, e.Hints)
	}
	sameTree(t, "after the failed install", tree(t, dir), before)
}

// A file where one of the harness directories should be is reported as what it is.
func TestFileWhereADirectoryBelongs(t *testing.T) {
	dir := repo(t, map[string]string{".claude": "not a directory\n"})
	before := tree(t, dir)
	_, err := Install(Options{Root: dir, Rand: suffix()})
	if err == nil {
		t.Fatal("no error")
	}
	e := apiError(t, err, api.CodeConflict)
	if !strings.Contains(e.Message, "not a directory") || strings.Contains(e.Message, "sandbox") {
		t.Errorf("message: %s", e.Message)
	}
	sameTree(t, "after the failed install", tree(t, dir), before)
}
