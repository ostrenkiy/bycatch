// Package run is the one package of the binary that starts a process, and only the command line
// imports it. It starts the person's browser (Browse), another copy of this program to ask for its
// version (Version), Codex to ask which hooks a person trusts (CodexHooks), and git to ask what a change holds (Git). Nothing that ships calls a
// model or a tool that items go to.
package run

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"time"

	"github.com/ostrenkiy/bycatch/internal/brand"
)

// Installed reports whether a program is on PATH. It is looked for and not started.
func Installed(program string) bool {
	_, err := exec.LookPath(program)
	return err == nil
}

// Where is the path of the program that a shell would start by this name.
func Where(program string) (string, error) { return exec.LookPath(program) }

// Version asks the program at path, which is another copy of this one, for its version, and returns
// what it prints.
func Version(ctx context.Context, path string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, path, "version", "--json")
	cmd.WaitDelay = 2 * time.Second
	return cmd.Output()
}

// Git asks git in dir and returns its answer. The repository can be somebody else's, so git starts no
// program that its settings name, as far as that can be said for every command, and it fetches nothing.
func Git(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"--no-pager", "-c", "core.fsmonitor=false", "-c", "log.showSignature=false"}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0", "GIT_NO_LAZY_FETCH=1", "GIT_TERMINAL_PROMPT=0")
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	return string(out), err
}

// CodexHooks asks Codex for the hooks it knows in dir and whether a person trusted them, and returns
// its answer to hooks/list. It is the interface that Codex documents for other programs. No session
// starts, and nothing is trusted by asking.
func CodexHooks(ctx context.Context, dir string) (json.RawMessage, error) {
	path, err := codexProgram()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "app-server")
	cmd.WaitDelay = time.Second
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	defer func() {
		in.Close() // it ends by itself then, and what a wrapper script started ends with it
		stop := time.AfterFunc(time.Second, cancel)
		defer stop.Stop()
		cmd.Wait()
	}()
	const asked = 2
	ask := json.NewEncoder(in)
	for _, message := range []map[string]any{
		{"id": 1, "method": "initialize", "params": map[string]any{"clientInfo": map[string]string{"name": brand.Name, "version": "0"}}},
		{"method": "initialized"},
		{"id": asked, "method": "hooks/list", "params": map[string]any{"cwds": []string{dir}}},
	} {
		if err := ask.Encode(message); err != nil {
			return nil, err
		}
	}
	lines := bufio.NewScanner(out)
	lines.Buffer(nil, 4<<20)
	for lines.Scan() {
		var answer struct {
			ID     any             `json:"id"`
			Result json.RawMessage `json:"result"`
		}
		if json.Unmarshal(lines.Bytes(), &answer) != nil || answer.ID != float64(asked) {
			continue // the first answer, or news that nobody asked for
		}
		if answer.Result == nil {
			return nil, errors.New("codex does not list its hooks")
		}
		return answer.Result, nil
	}
	return nil, errors.Join(errors.New("codex ended without an answer"), lines.Err(), ctx.Err())
}

// lookInApp is codexInApp, but for tests: they must not start the Codex of whoever runs them.
var lookInApp = codexInApp

// codexProgram is Codex on PATH, or else the one that its app brings and puts on no PATH. Both read the
// same settings.
func codexProgram() (string, error) {
	path, err := exec.LookPath("codex")
	if err == nil {
		return path, nil
	}
	if path := firstFile(lookInApp()); path != "" {
		return path, nil
	}
	return "", err
}

// firstFile is the first of these paths where a file is, or nothing.
func firstFile(paths []string) string {
	for _, path := range paths {
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			return path
		}
	}
	return ""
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
