// Package run starts the programs that homes work through. It is the one package of the binary
// that starts a process, and only the command line imports it: it hands a runner to the home
// that it is about to send to. Nothing that ships calls a model or the network by itself; what a
// program does is the program's. The other thing it can start is the person's browser (Browse).
package run

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/ostrenkiy/bycatch/internal/home"
)

// For returns a runner for one program, the one that a home's entry in the list declares. It
// runs no other, whatever it is asked for.
func For(program string) home.Runner { return runner{only: program} }

// Installed reports whether a program is on PATH. It is looked for and not started.
func Installed(program string) bool {
	_, err := exec.LookPath(program)
	return err == nil
}

// Where is the path of the program that a shell would start by this name.
func Where(program string) (string, error) { return exec.LookPath(program) }

type runner struct{ only string }

func (r runner) Has(program string) bool { return program == r.only && Installed(program) }

func (r runner) Run(ctx context.Context, c home.Call) (home.Ran, error) {
	if c.Program != r.only {
		return home.Ran{}, fmt.Errorf("%s may not be started for this home", c.Program)
	}
	path, err := exec.LookPath(c.Program)
	if err != nil {
		return home.Ran{}, err
	}
	cmd := exec.CommandContext(ctx, path, c.Args...)
	cmd.Dir = c.Dir
	cmd.Env = append(os.Environ(), c.Env...)
	if c.Stdin != "" {
		cmd.Stdin = strings.NewReader(c.Stdin)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.WaitDelay = 2 * time.Second

	err = cmd.Run()
	out := home.Ran{Stdout: stdout.String(), Stderr: stderr.String()}
	var ended *exec.ExitError
	if errors.As(err, &ended) {
		out.Exit, err = ended.ExitCode(), nil // -1 where it was killed
	}
	return out, err
}

// Browse opens a page in the person's browser, with what the system has for that. It reports
// whether that was started; what the person sees is not known.
func Browse(page string) bool {
	name, args := opener(runtime.GOOS)
	if _, err := exec.LookPath(name); err != nil {
		return false
	}
	cmd := exec.Command(name, append(args, page)...)
	if cmd.Start() != nil {
		return false
	}
	ended := make(chan error, 1)
	go func() { ended <- cmd.Wait() }()
	select {
	case err := <-ended:
		return err == nil
	case <-time.After(3 * time.Second): // some stay as long as the browser is open
		return true
	}
}

// opener is no shell anywhere: a shell would read the & of an address as its own.
func opener(goos string) (name string, args []string) {
	switch goos {
	case "windows":
		return "rundll32", []string{"url.dll,FileProtocolHandler"}
	case "darwin":
		return "open", nil
	}
	return "xdg-open", nil
}
