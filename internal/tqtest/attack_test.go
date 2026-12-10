package tqtest

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ostrenkiy/tq/internal/api"
	"github.com/ostrenkiy/tq/internal/brand"
	"github.com/ostrenkiy/tq/internal/project"
)

// The tests in this file are an attacker's, run against the built binary: each one
// states a rule the binary does not hold yet and FAILS BY DESIGN until it does. They
// are here for the next engineer to watch fail, fix, and fold into the lasting tests.

// DESIGN section 2: the store of a project is <data dir>/<project>/<name>.db, and the
// data directory "is outside every working tree", so that every clone, worktree and
// directory of a project meets in one store. A relative TQ_DATA_DIR is refused for
// that reason. A relative HOME is not: with no TQ_DATA_DIR the data directory is built
// from HOME as it stands, the local client makes it under the directory the command
// runs in, and each directory of the repository gets a store of its own, inside the
// working tree, where `git status` shows it and the next `git add -A` commits it.
func TestAttackRelativeHomePutsTheStoreInTheWorkingTree(t *testing.T) {
	w := NewWorld(t, Local)
	a := w.Actor("ana", "person", "s-1")
	a.Env(project.EnvDataDir, "") // unset: the default data directory, from HOME
	a.Env("HOME", "home")
	a.Env("XDG_DATA_HOME", "")

	top := a.Dir
	sub := filepath.Join(top, "pkg", "deep")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}

	var codes []int
	for _, dir := range []string{top, sub} {
		a.Dir = dir
		r := a.Run("export")
		codes = append(codes, r.Code)
		// Refusing the setting is fine, and is what a relative data directory gets;
		// then it has to be a usage error that names the variable.
		if r.Code == api.ExitUsage && !strings.Contains(r.Stderr, "HOME") {
			t.Errorf("in %s: a usage error that does not name HOME:\n%s", dir, r.Stderr)
		}
	}

	// Whatever the command answered, nothing of a store belongs in the working tree.
	var made []string
	filepath.WalkDir(top, func(path string, d fs.DirEntry, err error) error {
		if err != nil || path == top {
			return nil
		}
		rel, _ := filepath.Rel(top, path)
		if rel == brand.ProjectFile() || rel == "pkg" || rel == filepath.Join("pkg", "deep") {
			return nil
		}
		made = append(made, rel)
		return nil
	})
	if len(made) != 0 {
		t.Errorf("with HOME=home the two commands (exit %v) left %d entries inside the working tree:\n  %s\nthe store of %s is in two places now, one under each directory a command ran in",
			codes, len(made), strings.Join(made, "\n  "), w.Project)
	}
}
