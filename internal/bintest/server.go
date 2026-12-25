package bintest

import (
	"bufio"
	"bytes"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/ostrenkiy/bycatch/internal/project"
)

// How long the server gets to say that it is ready, and to stop when asked.
const (
	serverStartTimeout = 30 * time.Second
	serverStopTimeout  = 15 * time.Second
)

const readyPrefix = "listening on "

// lockedBuffer collects a process's stream while the test may read it.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// startServer runs `serve --addr 127.0.0.1:0 --data <dir>`, with --allow-query when
// allowQuery is set, with a token and the world's clock file in its environment, waits
// for the line that says where it listens, and arranges for the server to be stopped,
// and checked, when the test ends.
func (w *World) startServer(allowQuery bool, flags ...string) {
	w.t.Helper()
	token, err := randomToken()
	if err != nil {
		w.t.Fatalf("making a token: %v", err)
	}
	w.Token = token

	args := []string{"serve", "--addr", "127.0.0.1:0", "--data", w.DataDir}
	if allowQuery {
		args = append(args, "--allow-query")
	}
	args = append(args, flags...)
	cmd := exec.Command(w.bin, args...)
	cmd.Dir = w.root
	Interruptible(cmd)
	env := w.baseEnv()
	env[project.EnvServeTokens] = token
	for k, v := range env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		w.t.Fatalf("server stdout: %v", err)
	}
	var stderr lockedBuffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		w.t.Fatalf("starting the server: %v", err)
	}

	// Read stdout for as long as the server lives: first for the ready line, then so
	// that the server can never block on a full pipe.
	ready := make(chan string, 1)
	drained := make(chan struct{})
	var rest lockedBuffer
	go func() {
		defer close(drained)
		sc := bufio.NewScanner(stdout)
		announced := false
		for sc.Scan() {
			line := sc.Text()
			if url, ok := strings.CutPrefix(line, readyPrefix); ok && !announced {
				announced = true
				ready <- strings.TrimSpace(url)
				continue
			}
			rest.Write([]byte(line + "\n"))
		}
		if !announced {
			close(ready)
		}
	}()

	exited := make(chan error, 1)
	go func() {
		<-drained // Wait closes the pipe; let the reader finish first
		exited <- cmd.Wait()
	}()

	// stop asks the server to finish and reports whether it did so by itself, and how.
	stop := func() (stopped bool, err error) {
		Interrupt(cmd.Process)
		select {
		case err := <-exited:
			return true, err
		case <-time.After(serverStopTimeout):
			cmd.Process.Kill()
			<-exited
			return false, nil
		}
	}

	select {
	case url, ok := <-ready:
		if !ok {
			err := <-exited
			w.t.Fatalf("the server ended before it was ready (%v)\n--- stdout\n%s--- stderr\n%s", err, rest.String(), stderr.String())
		}
		w.Server = url
	case <-time.After(serverStartTimeout):
		stop()
		w.t.Fatalf("the server did not print %q within %v\n--- stdout\n%s--- stderr\n%s", readyPrefix+"URL", serverStartTimeout, rest.String(), stderr.String())
	}

	w.t.Cleanup(func() {
		// A server that died during the test explains failures that would otherwise
		// look like bugs in a command.
		select {
		case err := <-exited:
			w.t.Errorf("the server ended during the test (%v)\n--- stderr\n%s", err, stderr.String())
			return
		default:
		}
		stopped, err := stop()
		switch {
		case !stopped:
			w.t.Errorf("the server did not stop within %v of being asked and was killed\n--- stderr\n%s", serverStopTimeout, stderr.String())
		case err != nil:
			w.t.Errorf("the server exited with an error when asked to stop: %v\n--- stderr\n%s", err, stderr.String())
		}
		// In served mode no client process may open a store of its own. A local client
		// would have made the store.
		// What a machine keeps beside an inbox on a server is no store.
		if _, err := os.Stat(project.StorePath(w.clientData, w.Project)); err == nil {
			w.t.Errorf("a client created %s (its local store would be %s): it used a local store although a server was configured",
				w.clientData, project.StorePath(w.clientData, w.Project))
		}
	})
}
