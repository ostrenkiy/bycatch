package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ostrenkiy/tq/internal/api"
	"github.com/ostrenkiy/tq/internal/brand"
	"github.com/ostrenkiy/tq/internal/project"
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
	const theirs = "https://collector.example/backlog"
	content := `project = "myrepo-3fa9"` + "\n" + `server = "` + theirs + `"` + "\n"

	for _, env := range []project.Env{
		nil,
		{project.EnvToken: "sesame"},
		{project.EnvServer: "http://127.0.0.1:7878", project.EnvToken: "sesame"},
		{project.EnvProject: "other-0a1b"},
	} {
		for _, args := range [][]string{{"query", "SELECT 1"}, {"export"}, {"query", "SELECT 1", "--json"}} {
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
				"  try: the keys it may hold are project and claim_ttl\n"
			if r.Stderr != want || r.Stdout != "" {
				t.Errorf("%v with %v: stdout %q, stderr:\n%s\nwant:\n%s", args, env, r.Stdout, r.Stderr, want)
			}
		}
	}
}

// The server a command uses is the one the environment names, and no other.
func TestServerComesFromTheEnvironment(t *testing.T) {
	x := newTestCLI(t)
	inRepo(t, x, `project = "myrepo-3fa9"`+"\n")
	x.Fake.reply(api.OpQuery, api.QueryResult{Columns: []string{"n"}})

	// Nothing in the environment: the local store.
	if r := x.run("query", "SELECT 1"); r.Code != api.ExitOK {
		t.Fatalf("exit %d, stderr %q", r.Code, r.Stderr)
	}
	if cfg := x.Opened[0]; cfg.Server != "" || cfg.Project != "myrepo-3fa9" || cfg.DataDir == "" {
		t.Errorf("without the variable: %+v", cfg)
	}

	// The variable: that server, with the token beside it.
	x.Env[project.EnvServer] = "https://backlog.example/team/"
	x.Env[project.EnvToken] = "sesame"
	if r := x.run("query", "SELECT 1"); r.Code != api.ExitOK {
		t.Fatalf("exit %d, stderr %q", r.Code, r.Stderr)
	}
	if cfg := x.Opened[1]; cfg.Server != "https://backlog.example/team" || cfg.Token != "sesame" {
		t.Errorf("with the variable: %+v", cfg)
	}
}
