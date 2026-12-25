//go:build unix

package setup

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
)

// within fails the test when f takes longer than a read of an ordinary file ever would:
// a pipe that init opened would keep it waiting for a writer that never comes.
func within(t *testing.T, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		f()
	}()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("init is still running: it opened something that is not a file")
	}
}

// A path of init's can hold something that is neither a file, a directory nor a link,
// such as a named pipe out of an unpacked archive. It is never opened: where init would
// write, the run stops and says what is in the way; behind a link, the link is not
// followed. A removal has nothing to take out of such a thing, so it says what stands
// there and goes on.
func TestThingsThatAreNotFiles(t *testing.T) {
	for _, p := range []string{".bycatch.toml", "AGENTS.md", ".claude/settings.json", ".codex/rules/bycatch.rules"} {
		t.Run("at "+p, func(t *testing.T) {
			dir := repo(t, map[string]string{"README.md": "hello\n"})
			write(t, dir, filepath.Dir(p)+"/keep", "", 0o644)
			if err := syscall.Mkfifo(filepath.Join(dir, filepath.FromSlash(p)), 0o644); err != nil {
				t.Skipf("cannot make a named pipe here: %v", err)
			}
			before := listing(t, dir)
			var installErr, removeErr error
			var removed api.InitResult
			within(t, func() {
				_, installErr = Install(Options{Root: dir, Rand: suffix()})
				removed, removeErr = Remove(Options{Root: dir})
			})
			if installErr == nil || removeErr != nil {
				t.Fatalf("install: %v, remove: %v; want the install to stop at the pipe and the removal to pass it", installErr, removeErr)
			}
			e := apiError(t, installErr, api.CodeConflict)
			if !strings.Contains(e.Message, "cannot read "+p+": is not a regular file") || !strings.Contains(e.Hints[0], "out of the way") {
				t.Errorf("error: %s / %q", e.Message, e.Hints)
			}
			if a := action(t, removed, p); a.Action != ActionUnchanged || !strings.Contains(a.Note, "something that is neither a file nor a directory stands at this path") {
				t.Errorf("remove reports %s as %+v", p, a)
			}
			if after := listing(t, dir); after != before {
				t.Errorf("after the refused runs the tree is\n%s\nbefore it was\n%s", after, before)
			}
		})
	}

	t.Run("behind a link", func(t *testing.T) {
		top, dir := world(t)
		if err := syscall.Mkfifo(filepath.Join(dir, "pipe.md"), 0o644); err != nil {
			t.Skipf("cannot make a named pipe here: %v", err)
		}
		link(t, dir, "pipe.md", "AGENTS.md")
		before := listing(t, top)
		var installed, removed api.InitResult
		var installErr, removeErr error
		within(t, func() {
			installed, installErr = Install(Options{Root: dir, Rand: suffix()})
			removed, removeErr = Remove(Options{Root: dir})
		})
		if installErr != nil || removeErr != nil {
			t.Fatalf("install: %v, remove: %v", installErr, removeErr)
		}
		if a := action(t, installed, "AGENTS.md"); a.Action != ActionSkipped || !strings.Contains(a.Note, "it leads to pipe.md, which is not a regular file") {
			t.Errorf("AGENTS.md reported as %+v", a)
		}
		if err := os.Remove(filepath.Join(dir, ".bycatch.rules.toml")); err != nil { // it stays
			t.Error(err)
		}
		if a := action(t, removed, "AGENTS.md"); a.Action != ActionSkipped {
			t.Errorf("remove reports AGENTS.md as %+v", a)
		}
		if after := listing(t, top); after != before {
			t.Errorf("after install and remove the tree is\n%s\nbefore it was\n%s", after, before)
		}
	})
}

// listing names everything under a directory with its kind, without opening anything: a
// tree that holds a pipe cannot be read the way tree reads one.
func listing(t *testing.T, dir string) string {
	t.Helper()
	var b strings.Builder
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		b.WriteString(d.Type().String() + " " + filepath.ToSlash(rel) + "\n")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.String()
}
