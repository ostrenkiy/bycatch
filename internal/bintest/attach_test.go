package bintest

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/loop"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// A local inbox is used only from a repository it is attached to. These tests hold the
// harness to what its package comment says about that, with the built binary.

// noteOne is a leftover for the commands of these tests.
func noteOne() []string {
	return []string{"add", "The login test fails now and then", "--why", "seen twice"}
}

// keeping puts the actor in a repository that keeps leftovers.
func keeping(a *Actor) *Actor {
	a.WriteRules("")
	return a
}

// kept is how many leftovers the actor sees.
func kept(t *testing.T, a *Actor) int {
	t.Helper()
	var s loop.State
	a.JSON(&s, "sort").OK()
	return len(s.Unsorted)
}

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
// world's inbox before any command has run, and the database is still the first
// command's to create.
func TestActorsAreAttached(t *testing.T) {
	w := NewWorld(t, Local)
	if _, err := os.Stat(w.DataDir); !os.IsNotExist(err) {
		t.Fatalf("a new world has a data directory before it has an actor (stat: %v)", err)
	}
	a := keeping(w.Actor("ana", api.KindPerson, "s-a"))
	b := keeping(w.ClaudeCode("s-b"))
	c := keeping(w.Codex("s-c"))
	for what, path := range map[string]string{"the data directory": w.DataDir, "the directory of the inbox": w.StoreDir()} {
		info, err := os.Stat(path)
		if err != nil || !info.IsDir() || (hasPermissionBits && info.Mode().Perm() != 0o700) {
			t.Fatalf("%s: %v, want a directory of mode 700", what, err)
		}
	}
	if info, err := os.Stat(w.AttachedPath()); err != nil || (hasPermissionBits && info.Mode().Perm() != 0o600) {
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
	if err != nil || len(entries) != 2 || entries[1].Name() != "let-in" {
		t.Fatalf("the directory of the inbox holds %v (%v), want the record and whom a person let in", entries, err)
	}

	// Each of them can use the inbox, the one whose command creates it and the others.
	b.Run(noteOne()...).OK()
	if _, err := os.Stat(w.StorePath()); err != nil {
		t.Fatalf("the first command did not create the database: %v", err)
	}
	for _, actor := range []*Actor{a, b, c} {
		if n := kept(t, actor); n != 1 {
			t.Errorf("sort as the actor in %s: %d leftovers, want 1", actor.Dir, n)
		}
	}
	if got := attachRecord(t, w); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("the commands changed the record: %q", got)
	}

	// In served mode nothing is recorded, by the harness or by the server.
	s := NewWorld(t, Served)
	keeping(s.Actor("ana", api.KindPerson, "s-a")).Run(noteOne()...).OK()
	if _, err := os.Stat(s.AttachedPath()); !os.IsNotExist(err) {
		t.Errorf("a served world has a record of attached repositories (stat: %v)", err)
	}
}

// A Stranger is the one actor the harness does not attach: a repository of its own that
// carries the inbox's name.
func TestStranger(t *testing.T) {
	t.Run("local: refused until a person joins it there", func(t *testing.T) {
		w := NewWorld(t, Local)
		a := keeping(w.Actor("ana", api.KindPerson, "s-a"))
		a.Run(noteOne()...).OK()

		s := keeping(w.Stranger("mallory", api.KindAgent, "s-m"))
		if info, err := os.Stat(filepath.Join(s.Dir, ".git")); err != nil || !info.IsDir() {
			t.Fatalf("the stranger's directory is not a repository of its own: %v", err)
		}
		if got := attachRecord(t, w); fmt.Sprint(got) != fmt.Sprint(attachRoots(t, a)) {
			t.Fatalf("the record holds %q, want the one actor made with Actor", got)
		}
		r := s.Run("sort").Exit(api.ExitRefused)
		if r.Stdout != "" || !strings.HasPrefix(r.Stderr, "error: inbox "+w.Project+" on this machine belongs to another repository, and this one has not been attached to it\n") {
			t.Errorf("stdout %q, stderr:\n%s", r.Stdout, r.Stderr)
		}
		e := s.JSON(nil, "sort").Exit(api.ExitRefused).Err()
		if e == nil || e.Code != api.CodeRefused || len(e.Hints) != 2 || !strings.Contains(e.Hints[0], "`"+brand.Cmd("init")+"` in "+s.Dir) {
			t.Fatalf("--json: %+v", e)
		}

		// The variable that names the inbox is not enough inside a repository: a
		// repository's committed harness settings can set it.
		s.Env(project.EnvProject, w.Project)
		named := s.JSON(nil, "sort").Exit(api.ExitRefused).Err()
		if named == nil || named.Code != api.CodeRefused || named.Message != project.EnvProject+" names inbox "+w.Project+", and this repository is not attached to it" || len(named.Hints) != 2 {
			t.Errorf("with %s set, in the stranger's repository: %+v", project.EnvProject, named)
		}
		s.Env(project.EnvProject, "")
		if got := attachRecord(t, w); fmt.Sprint(got) != fmt.Sprint(attachRoots(t, a)) {
			t.Errorf("the record after those: %q", got)
		}

		// The first hint, as written: init, in the stranger's directory. It says whose
		// the inbox is and attaches nothing until it is told to join.
		asked := s.Run("init", "--only", "project").Exit(api.ExitRefused)
		if !strings.Contains(asked.Stderr, attachRoots(t, a)[0]) || !strings.Contains(asked.Stderr, "`"+brand.Cmd("init", "--join")+"`") {
			t.Errorf("init in the stranger's directory:\n%s", asked.Stderr)
		}
		if got := attachRecord(t, w); fmt.Sprint(got) != fmt.Sprint(attachRoots(t, a)) {
			t.Errorf("the record after init without --join: %q", got)
		}
		s.Run("init", "--only", "project", "--join").OK()
		if n := kept(t, s); n != 1 {
			t.Errorf("after init: %d leftovers, want 1", n)
		}
		if got := attachRecord(t, w); len(got) != 2 || got[1] != filepath.Join(s.Dir, ".git") {
			t.Errorf("the record after init holds %q", got)
		}
	})

	t.Run("local: where no inbox exists, the first command creates the inbox", func(t *testing.T) {
		w := NewWorld(t, Local)
		s := keeping(w.Stranger("ana", api.KindPerson, "s-a"))
		if _, err := os.Stat(w.DataDir); !os.IsNotExist(err) {
			t.Fatalf("making a stranger created the data directory (stat: %v)", err)
		}
		s.Run(noteOne()...).OK()
		if got := attachRecord(t, w); len(got) != 1 || got[0] != filepath.Join(s.Dir, ".git") {
			t.Errorf("the record holds %q, want the stranger's git directory", got)
		}
		s.Run("sort").OK()
		// A second stranger comes too late.
		keeping(w.Stranger("mallory", api.KindAgent, "s-m")).Run("sort").Exit(api.ExitRefused)
	})

	t.Run("served: refused", func(t *testing.T) {
		w := NewWorld(t, Served)
		keeping(w.Actor("ana", api.KindPerson, "s-a")).Run(noteOne()...).OK()
		keeping(w.Stranger("mallory", api.KindAgent, "s-m")).Run("sort").Exit(api.ExitRefused)
	})
}

// A record that names other repositories counts before the database exists: a stranger
// does not get to be the command that creates the inbox. And a database whose record
// is gone is said to have none, not to be somebody else's.
func TestTheRecordCountsWithoutADatabase(t *testing.T) {
	w := NewWorld(t, Local)
	a := keeping(w.Actor("ana", api.KindPerson, "s-a"))
	s := keeping(w.Stranger("mallory", api.KindAgent, "s-m"))
	before := attachRecord(t, w)

	e := s.JSON(nil, "sort").Exit(api.ExitRefused).Err()
	if e == nil || !strings.Contains(e.Message, "belongs to another repository") {
		t.Errorf("a stranger, with a record and no database: %+v", e)
	}
	if _, err := os.Stat(w.StorePath()); !os.IsNotExist(err) {
		t.Fatalf("the refused command created the database (stat: %v)", err)
	}
	if got := attachRecord(t, w); fmt.Sprint(got) != fmt.Sprint(before) {
		t.Errorf("the refused command changed the record: %q", got)
	}
	a.Run(noteOne()...).OK()
	s.Run("sort").Exit(api.ExitRefused)

	// The record goes missing: the inbox is as one made before inboxes kept a record.
	if err := os.Remove(w.AttachedPath()); err != nil {
		t.Fatal(err)
	}
	for _, actor := range []*Actor{a, s} {
		e := actor.JSON(nil, "sort").Exit(api.ExitRefused).Err()
		if e == nil || e.Code != api.CodeRefused || !strings.Contains(e.Message, "has no record of its repositories yet") || strings.Contains(e.Message, "another repository") ||
			len(e.Hints) != 2 || !strings.Contains(e.Hints[0], "`"+brand.Cmd("init")+"` in "+actor.Dir+" once") {
			t.Errorf("a database without a record, in %s: %+v", actor.Dir, e)
		}
	}
	// A person runs init once in its repository.
	a.Run("init", "--only", "project").OK()
	a.Run("sort").OK()
	s.Run("sort").Exit(api.ExitRefused)
}

// Twenty processes run the first command of an inbox at once, from one repository:
// all of them succeed.
func TestTwentyFirstCommandsFromOneRepository(t *testing.T) {
	const n = 20
	w := NewWorld(t, Local)
	s := keeping(w.Stranger("ana", api.KindPerson, "s-a"))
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
			results[i] = s.Run("add", fmt.Sprintf("First command number %d", i), "--why", "the first of many")
		}()
	}
	close(start)
	wg.Wait()
	for i, r := range results {
		if r.Code != api.ExitOK {
			t.Errorf("command %d: exit %d\n%s", i, r.Code, r.Stderr)
		}
	}
	if got := kept(t, s); got != n {
		t.Errorf("the inbox holds %d leftovers, want %d", got, n)
	}
	// However many of them wrote it, the record names the one repository, in whole lines.
	for _, line := range attachRecord(t, w) {
		if line != filepath.Join(s.Dir, ".git") {
			t.Errorf("the record holds %q, want only %s", line, filepath.Join(s.Dir, ".git"))
		}
	}
	keeping(w.Stranger("mallory", api.KindAgent, "s-m")).Run("sort").Exit(api.ExitRefused)
}
