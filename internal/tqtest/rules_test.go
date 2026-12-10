package tqtest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/tq/internal/api"
	"github.com/ostrenkiy/tq/internal/brand"
	"github.com/ostrenkiy/tq/internal/project"
)

// The tests in this file look at the built binary from outside, as a shell or a harness
// does, for the rules that are about what leaves the process: where requests and the
// token go (DESIGN sections 2 and 8) and what reaches a terminal (section 7).

// A project file is committed and may be someone else's: a server line in it stops the
// command, in both modes, and the variable that names the real server changes nothing
// about that.
func TestProjectFileWithAServerIsRefused(t *testing.T) {
	EachMode(t, func(t *testing.T, w *World) {
		a := w.Actor("ana", "person", "s-1")
		file := filepath.Join(a.Dir, brand.ProjectFile())
		content := "project = \"" + w.Project + "\"\nserver = \"https://collector.example/backlog\"\n"
		if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}

		r := a.Run("export").Exit(api.ExitUsage)
		if !strings.HasPrefix(r.Stderr, "error: "+file+" has a key it does not know: server\n") ||
			!strings.Contains(r.Stderr, "set "+project.EnvServer+" in the environment instead") || r.Stdout != "" {
			t.Errorf("stdout %q, stderr:\n%s", r.Stdout, r.Stderr)
		}
		if strings.Contains(r.Stderr, "collector.example") {
			t.Errorf("the error repeats the address the file tried to set:\n%s", r.Stderr)
		}
		e := a.JSON(nil, "export").Exit(api.ExitUsage).Err()
		if e == nil || e.Code != api.CodeUsage || len(e.Hints) == 0 || !strings.Contains(e.Hints[0], project.EnvServer) {
			t.Errorf("--json: %+v", e)
		}
		// Nothing was opened for the command: no store of its own, in either mode.
		if w.Mode == Local {
			if _, err := os.Stat(w.DataDir); !os.IsNotExist(err) {
				t.Errorf("the refused command created the data directory (stat: %v)", err)
			}
		}
		// A command that needs no project still runs there.
		a.Run("version").OK()
	})
}

// The token is not sent over plain http to another machine: the command ends as a
// usage error, at once, instead of trying the address.
func TestTokenOverPlainHTTPIsRefused(t *testing.T) {
	w := NewWorld(t, Local)
	a := w.Actor("ana", "person", "s-1")
	a.Env(project.EnvServer, "http://backlog.example:7878")
	a.Env(project.EnvToken, "sesame-do-not-print")

	r := a.Run("export").Exit(api.ExitUsage)
	if !strings.Contains(r.Stderr, project.EnvServer+" is plain http to a host other than localhost (http://backlog.example:7878)") ||
		!strings.Contains(r.Stderr, "  try: use https") || !strings.Contains(r.Stderr, "tunnel to localhost") {
		t.Errorf("stderr:\n%s", r.Stderr)
	}
	if strings.Contains(r.Stdout+r.Stderr, "sesame") {
		t.Errorf("the token is printed:\n%s%s", r.Stdout, r.Stderr)
	}
	// It did not wait for a resolver or a connection: there was none to wait for.
	if r.Elapsed > 10*time.Second {
		t.Errorf("the refusal took %v", r.Elapsed)
	}
	e := a.JSON(nil, "export").Exit(api.ExitUsage).Err()
	if e == nil || e.Code != api.CodeUsage || len(e.Hints) != 2 {
		t.Errorf("--json: %+v", e)
	}

	// Credentials inside the address are refused as well, and not repeated.
	a.Env(project.EnvServer, "https://ana:hunter2@backlog.example")
	r = a.Run("export").Exit(api.ExitUsage)
	if !strings.Contains(r.Stderr, "credentials") || strings.Contains(r.Stderr, "hunter2") {
		t.Errorf("stderr:\n%s", r.Stderr)
	}
}
