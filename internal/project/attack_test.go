package project

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/ostrenkiy/tq/internal/api"
	"github.com/ostrenkiy/tq/internal/brand"
)

// The tests in this file were written against the change that closed four security
// rules (the server from the environment only, a directory per store, no token in clear
// text, text printed as data). Each one shows a place where a rule, or the reason given
// for it, does not hold yet. THEY FAIL BY DESIGN until the code is fixed: do not weaken
// them, fix what they show.

// The project file is committed and may come from a repository the user does not
// control (DESIGN section 2): that is why it may not name a server. For the same reason
// it may not be something that never ends or never answers. Find follows a symbolic
// link and reads whatever is behind it, whole, into memory: with
//
//	.tq.toml -> /dev/zero
//
// in a repository, every command run in it, the session-start hook included, grows by
// several GiB a second until something kills it (measured on this branch: 15 GiB of
// resident memory after three seconds), and with a link to a named pipe or to /dev/tty
// it waits for ever. The file is read even when the environment names the project, and
// a file in a directory above does the same to every command below it that finds none
// nearer: /tmp is such a directory, and anyone can write there.
//
// A regular file is read and parsed whole as well, whatever its size. Measured with the
// built binary on this branch: 800 KB of nested brackets (`x = [[[[...]]]]`) take 480 MB
// of memory to refuse, and 6 MB of them end the process in the runtime's own words,
// which no recover catches and no writer sanitises:
//
//	runtime: goroutine stack exceeds 1000000000-byte limit
//	fatal error: stack overflow
//
// Git stores such a file in a few KB.
//
// A named pipe stands in for the device here, so that the test stays small: it shows
// both that Find waits on a file that is not a regular one and that it reads without a
// bound. The project file holds one line; a reader that has taken a MiB of it has gone
// wrong. The last case is the regular file: harmless text, so that the test can run,
// and far more of it than a project file has any use for.
func TestAttackProjectFileIsReadWithoutBound(t *testing.T) {
	// linked returns a directory whose project file is a symbolic link to a named pipe,
	// as a clone can bring it, and the path of the pipe.
	linked := func(t *testing.T) (dir, pipe string) {
		t.Helper()
		root := tree(t, map[string]string{"repo/": ""})
		pipe = filepath.Join(root, "pipe")
		if out, err := exec.Command("mkfifo", pipe).CombinedOutput(); err != nil {
			t.Skipf("no named pipes here: %v %s", err, out)
		}
		dir = filepath.Join(root, "repo")
		if err := os.Symlink(pipe, filepath.Join(dir, brand.ProjectFile())); err != nil {
			t.Skipf("no symbolic links here: %v", err)
		}
		return dir, pipe
	}
	// writer opens the pipe for writing without waiting: it succeeds only while a
	// reader holds the pipe open, which is how the test learns that Find went in.
	writer := func(pipe string) *os.File {
		f, err := os.OpenFile(pipe, os.O_WRONLY|syscall.O_NONBLOCK, 0)
		if err != nil {
			return nil
		}
		return f
	}
	find := func(dir string) chan error {
		done := make(chan error, 1)
		go func() {
			_, err := Find(Env{}, dir)
			done <- err
		}()
		return done
	}

	t.Run("a pipe nobody writes to", func(t *testing.T) {
		dir, pipe := linked(t)
		done := find(dir)
		select {
		case err := <-done:
			// Any prompt error with a hint will do: the file is not one to read.
			if e, ok := err.(*api.Error); !ok || len(e.Hints) == 0 {
				t.Errorf("Find = %v, want an error with a hint", err)
			}
		case <-time.After(3 * time.Second):
			// Let the reader go, so that the test binary can end.
			for range 200 {
				if w := writer(pipe); w != nil {
					time.Sleep(50 * time.Millisecond)
					w.Close()
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
			select {
			case <-done:
			case <-time.After(5 * time.Second):
			}
			t.Fatalf("Find was still waiting for the project file after 3s: %s is a link to a named pipe, and a command run in such a repository never returns",
				brand.ProjectFile())
		}
	})

	t.Run("a stream that never ends", func(t *testing.T) {
		dir, pipe := linked(t)
		done := find(dir)

		// Wait until Find either returns or opens the pipe.
		var w *os.File
		deadline := time.Now().Add(5 * time.Second)
		for w == nil {
			select {
			case err := <-done:
				if e, ok := err.(*api.Error); !ok || len(e.Hints) == 0 {
					t.Errorf("Find = %v, want an error with a hint", err)
				}
				return // refused without reading: nothing more to ask
			default:
			}
			if time.Now().After(deadline) {
				t.Fatal("Find neither returned nor opened the project file within 5s")
			}
			if w = writer(pipe); w == nil {
				time.Sleep(5 * time.Millisecond)
			}
		}

		// Feed it what /dev/zero would, and see how much it takes. The feeding stops at
		// 8 MiB whatever happens: the device would not.
		const most, limit = 8 << 20, 1 << 20
		chunk := make([]byte, 64<<10)
		taken, progress := 0, time.Now()
		for taken < most {
			// Where the pipe can be waited on, a write waits for room, two seconds at
			// most; elsewhere it comes back at once when the pipe is full, and is tried
			// again for as long.
			w.SetWriteDeadline(time.Now().Add(2 * time.Second))
			n, err := w.Write(chunk)
			taken += n
			if n > 0 {
				progress = time.Now()
			}
			if errors.Is(err, syscall.EAGAIN) && time.Since(progress) < 2*time.Second {
				time.Sleep(time.Millisecond)
				continue
			}
			if err != nil {
				break // the reader went away, or stopped reading
			}
		}
		w.Close()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Error("Find did not return within 10s of the end of the stream")
		}
		if taken > limit {
			t.Errorf("Find read %d KiB of a project file that does not end, and was still reading when the test stopped feeding it; a link to /dev/zero is read until memory runs out",
				taken>>10)
		}
	})

	t.Run("a regular file far larger than a project file", func(t *testing.T) {
		// Two MiB of comment after the one line that matters. With brackets in place
		// of the comment this size is a GiB of memory, and three times this size is
		// the crash described above.
		content := "project = \"p-1\"\n" + strings.Repeat("# "+strings.Repeat("x", 61)+"\n", 2<<20/64)
		root := tree(t, map[string]string{brand.ProjectFile(): content})
		loc, err := Find(Env{}, root)
		if err == nil {
			t.Fatalf("Find read and parsed a project file of %d KiB and took it: %+v; nothing bounds what a repository can make every command read",
				len(content)>>10, *loc)
		}
		if e, ok := err.(*api.Error); !ok || len(e.Hints) == 0 {
			t.Errorf("Find = %v, want an error with a hint", err)
		}
	})
}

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
