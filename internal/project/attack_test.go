package project

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/ostrenkiy/tq/internal/api"
	"github.com/ostrenkiy/tq/internal/brand"
)

// The tests in this file were written against the change that closed four security
// rules (the server from the environment only, a directory per store, no token in clear
// text, text printed as data). Each one shows a place where a rule, or the reason given
// for it, does not hold yet. THEY FAIL BY DESIGN until the code is fixed: do not weaken
// them, fix what they show.

// DESIGN section 2: a project's store is <data dir>/<project>/<name>.db, and the data
// directory, in the words of DataDir, "lies outside every working tree because parallel
// sessions work in separate worktrees and must still meet in one store". A relative
// path in the variable is taken against the working directory of each command, not
// against anything that is the same for the whole project. So with the variable set to
// `stores`, a command run in the repository's root and one run in a directory below it
// resolve the same project and open two different stores; the second finds an empty
// backlog, creates sub/stores/<project>/ on its first use, and says nothing. The hook,
// which is told its directory on stdin, can make a third.
//
// This is older than the change and DataDirOn is pinned to it (TestDataDir); it is
// here because the change made "everything agrees on where the store is" a rule.
// Either answer is fine: one store for one project wherever the command runs (Load
// can resolve the path against the project's root), or a refusal that says the path
// has to be absolute.
func TestAttackRelativeDataDirIsOneStorePerProject(t *testing.T) {
	root := tree(t, map[string]string{
		brand.ProjectFile(): `project = "p-1"`,
		"sub/deeper/":       "",
	})
	env := Env{"HOME": "/home/u", EnvActor: "ana", EnvActorKind: "person", EnvSession: "s-1", EnvDataDir: "stores"}
	host := Host{Name: "box"}

	stores := map[string]string{}
	for _, dir := range []string{root, filepath.Join(root, "sub"), filepath.Join(root, "sub", "deeper")} {
		cfg, err := Load(env, dir, host)
		if err != nil {
			// Refusing a relative data directory is an answer too, if it is said well.
			e := wantError(t, err, api.CodeUsage)
			if !strings.Contains(e.Message+strings.Join(e.Hints, " "), EnvDataDir) {
				t.Errorf("the refusal should name %s: %q %q", EnvDataDir, e.Message, e.Hints)
			}
			continue
		}
		if cfg.Project != "p-1" || cfg.Root != root {
			t.Fatalf("Load in %s = project %q, root %q", dir, cfg.Project, cfg.Root)
		}
		stores[StorePath(cfg.DataDir, cfg.Project)] = dir
	}
	if len(stores) > 1 {
		t.Errorf("one project, %d stores, depending on the directory a command runs in:", len(stores))
		for store, dir := range stores {
			t.Errorf("  run in %s: %s", dir, store)
		}
	}
}
