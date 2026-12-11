package tqtest

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/ostrenkiy/tq/internal/api"
	"github.com/ostrenkiy/tq/internal/brand"
	"github.com/ostrenkiy/tq/internal/project"
)

// A local store is used only from a repository it is attached to. These tests hold the
// harness to what its package comment says about that, with the built binary.

func attachRecord(t *testing.T, w *World) []string {
	t.Helper()
	data, err := os.ReadFile(w.AttachedPath())
	if err != nil {
		t.Fatalf("the record: %v", err)
	}
	if len(data) > 0 && data[len(data)-1] != '\n' {
		t.Fatalf("the record's last line is not whole: %q", data)
	}
	return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
}

// attachRoots is what the record holds for actors made in this order: the identity of
// each one's directory, as the binary works it out. That is the directory itself,
// unless the tests keep their temp directory inside a checkout: then it is that
// checkout's for all of them, once.
func attachRoots(t *testing.T, actors ...*Actor) []string {
	t.Helper()
	var roots []string
	for _, a := range actors {
		root, err := project.RepoRoot(a.Dir)
		if err != nil {
			t.Fatal(err)
		}
		if len(roots) == 0 || roots[len(roots)-1] != root {
			roots = append(roots, root)
		}
	}
	return roots
}

// Every actor is attached when it is made: its directory is on the record of the
// world's store before any command has run, and the database is still the first
// command's to create.
func TestActorsAreAttached(t *testing.T) {
	w := NewWorld(t, Local)
	if _, err := os.Stat(w.DataDir); !os.IsNotExist(err) {
		t.Fatalf("a new world has a data directory before it has an actor (stat: %v)", err)
	}
	a := w.Actor("ana", api.KindPerson, "s-a")
	b := w.ClaudeCode("s-b")
	c := w.Codex("s-c")
	for what, path := range map[string]string{"the data directory": w.DataDir, "the directory of the store": w.StoreDir()} {
		info, err := os.Stat(path)
		if err != nil || !info.IsDir() || info.Mode().Perm() != 0o700 {
			t.Fatalf("%s: %v, want a directory of mode 700", what, err)
		}
	}
	if info, err := os.Stat(w.AttachedPath()); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("the record: %v, want a file of mode 600", err)
	}
	want := attachRoots(t, a, b, c)
	if fmt.Sprint(attachRecord(t, w)) != fmt.Sprint(want) {
		t.Errorf("the record holds %q, want the actors' directories %q", attachRecord(t, w), want)
	}
	if _, err := os.Stat(w.StorePath()); !os.IsNotExist(err) {
		t.Fatalf("the harness created the database (stat: %v)", err)
	}
	entries, err := os.ReadDir(w.StoreDir())
	if err != nil || len(entries) != 1 {
		t.Fatalf("the directory of the store holds %v (%v), want the record alone", entries, err)
	}

	// Each of them can use the store, the one whose command creates it and the others.
	b.Run("add", "Fix flaky login test", "--done-when", "passes 50 runs").OK()
	if _, err := os.Stat(w.StorePath()); err != nil {
		t.Fatalf("the first command did not create the database: %v", err)
	}
	for _, actor := range []*Actor{a, b, c} {
		var res api.ReadyResult
		actor.JSON(&res, "ready").OK()
		if res.Total != 1 {
			t.Errorf("ready as the actor in %s: %d tasks, want 1", actor.Dir, res.Total)
		}
	}
	if got := attachRecord(t, w); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("the commands changed the record: %q", got)
	}

	// In served mode nothing is recorded, by the harness or by the server.
	s := NewWorld(t, Served)
	s.Actor("ana", api.KindPerson, "s-a").Run("add", "Fix flaky login test").OK()
	if _, err := os.Stat(s.AttachedPath()); !os.IsNotExist(err) {
		t.Errorf("a served world has a record of attached repositories (stat: %v)", err)
	}
}

// A store that was written without a record, as internal/seed writes one for the
// benchmark, can be used by the world's actors: by those made after it was written, and
// by those made before.
func TestActorsCanUseAStoreWithoutARecord(t *testing.T) {
	// seeded makes the world's store the way a seeding does: by naming the project,
	// from no repository at all, which records nothing.
	seeded := func(w *World) {
		t.Helper()
		seeder := w.Stranger("seed", api.KindAgent, "seed")
		seeder.Env(project.EnvProject, w.Project)
		seeder.Run("add", "Seeded task", "--done-when", "it is there").OK()
		if _, err := os.Stat(w.StorePath()); err != nil {
			t.Fatalf("the seeding left no store: %v", err)
		}
	}
	sees := func(a *Actor) {
		t.Helper()
		var res api.ReadyResult
		a.JSON(&res, "ready").OK()
		if res.Total != 1 || res.Tasks[0].Title != "Seeded task" {
			t.Errorf("the actor in %s sees %+v, want the seeded task", a.Dir, res.Tasks)
		}
	}

	t.Run("actors made after the store was written", func(t *testing.T) {
		w := NewWorld(t, Local)
		seeded(w)
		if _, err := os.Stat(w.AttachedPath()); !os.IsNotExist(err) {
			t.Fatalf("the seeding wrote a record (stat: %v): this test needs a store without one", err)
		}
		sees(w.Actor("ana", api.KindPerson, "s-a"))
		sees(w.ClaudeCode("s-b"))
	})
	t.Run("actors made before the store was written", func(t *testing.T) {
		w := NewWorld(t, Local)
		a := w.Actor("ana", api.KindPerson, "s-a")
		seeded(w)
		sees(a)
		if got := attachRecord(t, w); fmt.Sprint(got) != fmt.Sprint(attachRoots(t, a)) {
			t.Errorf("the record holds %q, want the one actor made with Actor", got)
		}
	})
}

// A Stranger is the one actor the harness does not attach: a repository of its own that
// carries the backlog's name.
func TestStranger(t *testing.T) {
	t.Run("local: refused until init is run there", func(t *testing.T) {
		w := NewWorld(t, Local)
		a := w.Actor("ana", api.KindPerson, "s-a")
		a.Run("add", "Fix flaky login test", "--done-when", "passes 50 runs").OK()

		s := w.Stranger("mallory", api.KindAgent, "s-m")
		if info, err := os.Stat(filepath.Join(s.Dir, ".git")); err != nil || !info.IsDir() {
			t.Fatalf("the stranger's directory is not a repository of its own: %v", err)
		}
		if got := attachRecord(t, w); fmt.Sprint(got) != fmt.Sprint(attachRoots(t, a)) {
			t.Fatalf("the record holds %q, want the one actor made with Actor", got)
		}
		r := s.Run("ready").Exit(api.ExitRefused)
		if r.Stdout != "" || !strings.HasPrefix(r.Stderr, "error: backlog "+w.Project+" on this machine belongs to another repository, and this one has not been attached to it\n") {
			t.Errorf("stdout %q, stderr:\n%s", r.Stdout, r.Stderr)
		}
		e := s.JSON(nil, "ready").Exit(api.ExitRefused).Err()
		if e == nil || e.Code != api.CodeRefused || len(e.Hints) != 2 || !strings.Contains(e.Hints[0], "`"+brand.Cmd("init")+"` in "+s.Dir) {
			t.Fatalf("--json: %+v", e)
		}

		// The environment variable names the backlog on purpose: no check.
		s.Env(project.EnvProject, w.Project)
		var res api.ReadyResult
		s.JSON(&res, "ready").OK()
		if res.Total != 1 {
			t.Errorf("with %s set: %d tasks, want 1", project.EnvProject, res.Total)
		}
		s.Env(project.EnvProject, "")
		s.Run("ready").Exit(api.ExitRefused)

		// The first hint, as written: init, in the stranger's directory.
		s.Run("init", "--only", "project").OK()
		s.JSON(&res, "ready").OK()
		if res.Total != 1 {
			t.Errorf("after init: %d tasks, want 1", res.Total)
		}
		if got := attachRecord(t, w); len(got) != 2 || got[1] != filepath.Join(s.Dir, ".git") {
			t.Errorf("the record after init holds %q", got)
		}
	})

	t.Run("local: where no store exists, the first command creates the backlog", func(t *testing.T) {
		w := NewWorld(t, Local)
		s := w.Stranger("ana", api.KindPerson, "s-a")
		if _, err := os.Stat(w.DataDir); !os.IsNotExist(err) {
			t.Fatalf("making a stranger created the data directory (stat: %v)", err)
		}
		s.Run("add", "Fix flaky login test").OK()
		if got := attachRecord(t, w); len(got) != 1 || got[0] != filepath.Join(s.Dir, ".git") {
			t.Errorf("the record holds %q, want the stranger's git directory", got)
		}
		s.Run("ready").OK()
		// A second stranger comes too late.
		w.Stranger("mallory", api.KindAgent, "s-m").Run("ready").Exit(api.ExitRefused)
	})

	t.Run("served: no check", func(t *testing.T) {
		w := NewWorld(t, Served)
		w.Actor("ana", api.KindPerson, "s-a").Run("add", "Fix flaky login test", "--done-when", "passes 50 runs").OK()
		var res api.ReadyResult
		w.Stranger("mallory", api.KindAgent, "s-m").JSON(&res, "ready").OK()
		if res.Total != 1 {
			t.Errorf("a stranger with the server's token sees %d tasks, want 1", res.Total)
		}
	})
}

// Twenty processes run the first command of a backlog at once, from one repository:
// all of them succeed.
func TestTwentyFirstCommandsFromOneRepository(t *testing.T) {
	const n = 20
	w := NewWorld(t, Local)
	s := w.Stranger("ana", api.KindPerson, "s-a")
	if _, err := os.Stat(w.DataDir); !os.IsNotExist(err) {
		t.Fatalf("the world has a data directory before its first command (stat: %v)", err)
	}

	results := make([]Result, n)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range results {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			results[i] = s.Run("add", fmt.Sprintf("First command number %d", i), "--new")
		}()
	}
	close(start)
	wg.Wait()
	for i, r := range results {
		if r.Code != api.ExitOK {
			t.Errorf("command %d: exit %d\n%s", i, r.Code, r.Stderr)
		}
	}
	var res api.QueryResult
	s.JSON(&res, "query", "SELECT count(*) FROM tasks").OK()
	if len(res.Rows) != 1 || fmt.Sprint(res.Rows[0][0]) != fmt.Sprint(n) {
		t.Errorf("the backlog holds %v tasks, want %d", res.Rows, n)
	}
	// However many of them wrote it, the record names the one repository, in whole lines.
	for _, line := range attachRecord(t, w) {
		if line != filepath.Join(s.Dir, ".git") {
			t.Errorf("the record holds %q, want only %s", line, filepath.Join(s.Dir, ".git"))
		}
	}
	w.Stranger("mallory", api.KindAgent, "s-m").Run("ready").Exit(api.ExitRefused)
}
