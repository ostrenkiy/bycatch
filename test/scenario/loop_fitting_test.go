package scenario

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/bintest"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// "In a scratch project with at least ten unsorted leftovers, a session whose task touches one of
// them is shown that one, with its reason, before it finishes. A session whose task touches none of
// them is shown none." (issue 104)
func TestTheOneNoteThatFits(t *testing.T) {
	names := []string{"install.sh", "net/upload.go", "net/retry.go", "web/menu.ts", "web/theme.css", "db/schema.sql", "db/copy.go", "docs/guide.md", "mail/send.py", "mail/list.py"}
	files := func(a *bintest.Actor) {
		for _, name := range append(names, "web/other.ts") {
			p := filepath.Join(a.Dir, name)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte("x\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	changes := func(t *testing.T, a *bintest.Actor, session, name string) string {
		t.Helper()
		in, _ := json.Marshal(map[string]any{"session_id": session, "cwd": a.Dir, "tool_name": "Edit", "tool_input": map[string]any{"file_path": filepath.Join(a.Dir, name)}})
		res := a.RunStdin(string(in), "hook", "file", "--harness", project.ActorClaudeCode).OK()
		if res.Stderr != "" {
			t.Errorf("stderr: %s", res.Stderr)
		}
		return res.Stdout
	}

	t.Run("on one computer", func(t *testing.T) {
		w := bintest.NewWorld(t, bintest.Local)
		a := w.ClaudeCode("sess-old")
		loopOn(t, a, "")
		files(a)
		for _, name := range names {
			a.Run("add", "Something about "+filepath.Base(name), "--why", "seen in "+name).OK()
		}
		if got := changes(t, a, "sess-none", "web/other.ts"); got != "" {
			t.Errorf("a task that touches none of them: %s", got)
		}
		if got := changes(t, a, "sess-one", "db/copy.go"); !strings.Contains(got, "B-7") || !strings.Contains(got, "seen in db/copy.go") {
			t.Errorf("a task that touches the seventh: %s", got)
		}
	})

	t.Run("over a server that goes away", func(t *testing.T) {
		w := bintest.NewWorld(t, bintest.Served)
		r := newRoad(t, w.Server)
		cloud, desk := machine(t, w, r, "cloud", "sess-c"), machine(t, w, r, "desk", "sess-d")
		files(cloud)
		for _, name := range names {
			cloud.Run("add", "Something about "+filepath.Base(name), "--why", "seen in "+name).OK()
		}
		files(desk)
		if got := changes(t, desk, "sess-1", "db/copy.go"); !strings.Contains(got, "B-7") {
			t.Errorf("the other computer: %s", got)
		}
		// Sorted since the list was fetched: the note is looked up before it is shown.
		cloud.Run("sort", "B-1", "--done").OK()
		if got := changes(t, desk, "sess-2", "install.sh"); got != "" {
			t.Errorf("a note that is sorted: %s", got)
		}
		r.close()
		if got := changes(t, desk, "sess-3", "mail/send.py"); got != "" {
			t.Errorf("without the server: %s", got)
		}
		r.open()
		if got := changes(t, desk, "sess-3", "mail/send.py"); !strings.Contains(got, "B-9") {
			t.Errorf("when it is back: %s", got)
		}
	})

	// No repository has a file of ours, and the session started in the folder above them.
	t.Run("on a computer that is set up as a whole", func(t *testing.T) {
		w := bintest.NewWorld(t, bintest.Local)
		a := w.ClaudeCode("sess-old")
		top := filepath.Dir(w.ClockFile)
		a.Env(project.EnvDataDir, filepath.Join(top, "clean"))
		a.Env("HOME", filepath.Join(top, "clean-home"))
		if err := os.MkdirAll(filepath.Join(top, "clean-home", ".claude"), 0o755); err != nil {
			t.Fatal(err)
		}
		a.Run("setup", "--everywhere", "on", "--tasks", "files").OK()
		setupRepository(t, a, "site", "")
		files(a)
		a.Run("add", "Something about copy.go", "--why", "seen in db/copy.go").OK()
		setupRepository(t, a, "app", "")
		files(a)
		if got := changes(t, a, "sess-1", "db/copy.go"); got != "" {
			t.Errorf("the same path in another repository: %s", got)
		}
		site := filepath.Join(filepath.Dir(a.Dir), "site")
		in, _ := json.Marshal(map[string]any{"session_id": "sess-2", "cwd": filepath.Dir(a.Dir), "tool_name": "Edit", "tool_input": map[string]any{"file_path": filepath.Join(site, "db/copy.go")}})
		if got := a.RunStdin(string(in), "hook", "file", "--harness", project.ActorClaudeCode, "--below").OK().Stdout; !strings.Contains(got, "in site (") || !strings.Contains(got, "seen in db/copy.go") {
			t.Errorf("from above: %s", got)
		}
	})
}
