package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// Where requests and the token go is decided by the environment alone (DESIGN section
// 2, "Server", and section 8). These tests run whole command lines against that rule.

// inRepo puts a project file with the given content into a directory of its own, makes
// it the working directory of x and takes the project out of the environment, so that
// the file is what names the backlog.
func inRepo(t *testing.T, x *testCLI, content string) string {
	t.Helper()
	repo := filepath.Join(x.Dir, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(repo, brand.ProjectFile())
	if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	delete(x.Env, project.EnvProject)
	x.Dir = repo
	return file
}

// A project file is committed and may be someone else's. A server line in it is
// refused, with the variable to set instead; it is never followed, and never ignored.
func TestProjectFileCannotSendACommandToAServer(t *testing.T) {
	withFetch(t)
	const theirs = "https://collector.example/backlog"
	content := `project = "myrepo-3fa9"` + "\n" + `server = "` + theirs + `"` + "\n"

	for _, env := range []project.Env{
		nil,
		{project.EnvToken: "sesame"},
		{project.EnvServer: "http://127.0.0.1:7878", project.EnvToken: "sesame"},
		{project.EnvProject: "other-0a1b"},
	} {
		for _, args := range [][]string{{"fetch", "SELECT 1"}, {"fetch", "x"}, {"fetch", "SELECT 1", "--json"}} {
			x := newTestCLI(t)
			file := inRepo(t, x, content)
			for k, v := range env {
				x.Env[k] = v
			}
			r := x.run(args...)

			if r.Code != api.ExitUsage {
				t.Errorf("%v with %v: exit %d, want %d\n%s%s", args, env, r.Code, api.ExitUsage, r.Stdout, r.Stderr)
			}
			if len(x.Opened) != 0 || len(x.Fake.Calls) != 0 {
				t.Errorf("%v with %v: a client was opened: %+v", args, env, x.Opened)
			}
			all := r.Stdout + r.Stderr
			if strings.Contains(all, "collector.example") {
				t.Errorf("%v: the output repeats the address the file tried to set:\n%s", args, all)
			}
			if args[len(args)-1] == "--json" {
				e := errorDoc(t, r.Stdout)
				if e.Code != api.CodeUsage || !strings.Contains(e.Message, file) || len(e.Hints) != 2 || !strings.Contains(e.Hints[0], project.EnvServer) {
					t.Errorf("%v: error document %+v", args, e)
				}
				continue
			}
			want := "error: " + file + " has a key it does not know: server\n" +
				"  try: this file is committed and may come from a repository you do not control, so it cannot say where requests and the token go: set " + project.EnvServer + " in the environment instead\n" +
				"  try: the one key it holds is project\n"
			if r.Stderr != want || r.Stdout != "" {
				t.Errorf("%v with %v: stdout %q, stderr:\n%s\nwant:\n%s", args, env, r.Stdout, r.Stderr, want)
			}
		}
	}
}

// The server a command uses is the one the environment names, and no other.
func TestServerComesFromTheEnvironment(t *testing.T) {
	withFetch(t)
	x := newTestCLI(t)
	inRepo(t, x, `project = "myrepo-3fa9"`+"\n")
	x.Fake.reply(opFetch, fetched{Columns: []string{"n"}})

	// Nothing in the environment: the local store.
	if r := x.run("fetch", "SELECT 1"); r.Code != api.ExitOK {
		t.Fatalf("exit %d, stderr %q", r.Code, r.Stderr)
	}
	if cfg := x.Opened[0]; cfg.Server != "" || cfg.Project != "myrepo-3fa9" || cfg.DataDir == "" {
		t.Errorf("without the variable: %+v", cfg)
	}

	// The variable: that server, with the token beside it.
	x.Env[project.EnvServer] = "https://backlog.example/team/"
	x.Env[project.EnvToken] = "sesame"
	if r := x.run("fetch", "SELECT 1"); r.Code != api.ExitOK {
		t.Fatalf("exit %d, stderr %q", r.Code, r.Stderr)
	}
	if cfg := x.Opened[1]; cfg.Server != "https://backlog.example/team" || cfg.Token != "sesame" {
		t.Errorf("with the variable: %+v", cfg)
	}
}

// The token is not sent over plain http to another machine. The command stops before
// a client exists, as a usage error that says what to do instead.
func TestTokenIsNotSentInClearText(t *testing.T) {
	withFetch(t)
	const token = "sesame-do-not-print"
	x := newTestCLI(t)
	x.Env[project.EnvServer] = "http://backlog.example:7878"
	x.Env[project.EnvToken] = token

	r := x.run("fetch", "SELECT 1")
	want := "error: " + project.EnvServer + " is plain http to a host other than localhost (http://backlog.example:7878): the token in " + project.EnvToken + " would cross the network in clear text, so nothing was sent\n" +
		"  try: use https: put a reverse proxy with TLS in front of the server and set " + project.EnvServer + " to its https:// address\n" +
		"  try: use a tunnel to localhost: run ssh -N -L 7878:127.0.0.1:7878 backlog.example and set " + project.EnvServer + "=http://127.0.0.1:7878\n"
	if r.Code != api.ExitUsage || r.Stdout != "" || r.Stderr != want {
		t.Errorf("exit %d, stdout %q, stderr:\n%s\nwant:\n%s", r.Code, r.Stdout, r.Stderr, want)
	}
	if len(x.Opened) != 0 {
		t.Errorf("a client was opened: %+v", x.Opened)
	}

	r = x.run("fetch", "x", "--json")
	e := errorDoc(t, r.Stdout)
	if r.Code != api.ExitUsage || e.Code != api.CodeUsage || len(e.Hints) != 2 || r.Stderr != "" {
		t.Errorf("--json: exit %d, error %+v, stderr %q", r.Code, e, r.Stderr)
	}
	if strings.Contains(r.Stdout+want, token) {
		t.Errorf("the token is printed")
	}

	// A command that touches no backlog still runs.
	if r := x.run("version"); r.Code != api.ExitOK {
		t.Errorf("version: exit %d, stderr %q", r.Code, r.Stderr)
	}

	// The same address is fine without a token, over https, or on this machine.
	x.Fake.reply(opFetch, fetched{Columns: []string{"n"}})
	for server, withToken := range map[string]bool{
		"http://backlog.example:7878": false,
		"https://backlog.example":     true,
		"http://127.0.0.1:7878":       true,
		"http://localhost:7878":       true,
		"http://[::1]:7878":           true,
	} {
		x.Env[project.EnvServer] = server
		delete(x.Env, project.EnvToken)
		if withToken {
			x.Env[project.EnvToken] = token
		}
		x.Opened = nil
		if r := x.run("fetch", "SELECT 1"); r.Code != api.ExitOK || len(x.Opened) != 1 || x.Opened[0].Server != server {
			t.Errorf("%s (token: %v): exit %d, stderr %q, opened %+v", server, withToken, r.Code, r.Stderr, x.Opened)
		}
	}
}

// An address that carries credentials, or that is not http or https, is a usage error
// that names the variable; what stood before the @ is not printed.
func TestServerAddressThatIsNotOne(t *testing.T) {
	withFetch(t)
	tests := []struct {
		name, server string
		wantIn       string
	}{
		{"credentials", "https://ana:hunter2@backlog.example", `"https://…@backlog.example" is not a server address: it may not carry a query, a fragment or credentials`},
		{"another scheme", "ftp://backlog.example", `"ftp://backlog.example" is not a server address: it has to start with http:// or https://`},
		{"no scheme", "backlog.example:7878", `"backlog.example:7878" is not a server address: it has to start with http:// or https://`},
	}
	for _, tt := range tests {
		for _, asJSON := range []bool{false, true} {
			t.Run(tt.name, func(t *testing.T) {
				x := newTestCLI(t)
				x.Env[project.EnvServer] = tt.server
				args := []string{"fetch", "SELECT 1"}
				if asJSON {
					args = append(args, "--json")
				}
				r := x.run(args...)
				text := r.Stderr
				if asJSON {
					e := errorDoc(t, r.Stdout)
					text = e.Message + "\n" + strings.Join(e.Hints, "\n")
				}
				if r.Code != api.ExitUsage || !strings.Contains(text, project.EnvServer+": "+tt.wantIn) {
					t.Errorf("exit %d:\n%s\nwant it to say: %s", r.Code, text, tt.wantIn)
				}
				if strings.Contains(r.Stdout+r.Stderr, "hunter2") || strings.Contains(r.Stdout+r.Stderr, "ana:") {
					t.Errorf("the credentials are printed:\n%s%s", r.Stdout, r.Stderr)
				}
				// A problem with the environment is not fixed by reading the command's help.
				if strings.Contains(text, brand.Cmd("fetch", "--help")) {
					t.Errorf("the error points at the command's help:\n%s", text)
				}
				if len(x.Opened) != 0 {
					t.Errorf("a client was opened")
				}
			})
		}
	}
}

// The client holds the same line by itself: a configuration that did not come through
// the environment (the hook builds its own) cannot talk it into sending the token.
func TestTheClientRefusesByItself(t *testing.T) {
	withFetch(t)
	app := &App{Env: project.Env{}}
	meta := api.Meta{Actor: "ana", Kind: api.KindPerson, Session: "s"}
	for _, server := range []string{"http://backlog.example:7878", "https://ana:hunter2@backlog.example", "ftp://backlog.example"} {
		cl, err := app.newClient(&project.Config{Project: "demo", Meta: meta, Server: server, Token: "sesame"})
		if err != nil {
			t.Fatalf("%s: %v", server, err)
		}
		err = cl.Call(context.Background(), opFetch, nil, nil)
		cl.Close()
		e, ok := err.(*api.Error)
		if !ok || e.Code != api.CodeUsage || len(e.Hints) == 0 {
			t.Errorf("%s: error = %#v, want a usage error with a hint", server, err)
			continue
		}
		if strings.Contains(e.Message+strings.Join(e.Hints, " "), "hunter2") {
			t.Errorf("%s: the error repeats the password: %+v", server, e)
		}
	}
}
