package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/oldtracker"
	"github.com/ostrenkiy/bycatch/internal/oldtracker/oldtrackertest"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// `setup` says that every Git repository of the computer has an inbox. One that used the old tracker
// has a project file and no rules, and it has one too.
func TestAnOldTrackerRepositoryHasAnInboxOnAComputerThatIsSetUp(t *testing.T) {
	x, _ := checkCLI(t)
	data := x.Env[project.EnvDataDir]
	oldtrackertest.Put(t, data, "shop")
	if err := os.WriteFile(filepath.Join(x.Dir, brand.ProjectFile()), []byte("project = \"shop\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// A name in a file is no permission: without the record of its repository the inbox stays shut.
	if out := sortOK(t, x, "add", "Too early", "--why", "x"); !strings.Contains(out, "is not attached") {
		t.Errorf("a repository that nobody let in: %s", out)
	}
	root, err := project.RepoRoot(x.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := project.Attach(data, "shop", root); err != nil {
		t.Fatal(err)
	}
	if out := sortOK(t, x, "add", "A new note", "--why", "it came up"); !strings.Contains(out, " noted, unsorted") {
		t.Errorf("add: %s", out)
	}
	if _, err := os.Stat(filepath.Join(project.StoreDir(data, "shop"), "buffer.db")); err != nil {
		t.Errorf("the note is not in the inbox of the name in the project file: %v", err)
	}
	r := x.run("ready")
	if r.Code != api.ExitUsage || !strings.Contains(r.Stderr, "prime --overview") || !strings.Contains(r.Stderr, "3 open tasks") {
		t.Errorf("ready: exit %d\n%s", r.Code, r.Stderr)
	}
	if out := sortOK(t, x, "export"); !strings.Contains(out, "## Open tasks (3)") || !oldtracker.Exported(data, "shop") {
		t.Errorf("export:\n%s", out)
	}
}

// Without the setup it has none, and is not sent to a command that fails there.
func TestAnOldTrackerRepositoryWithoutAnInbox(t *testing.T) {
	x := newTestCLI(t)
	r := x.run("ready")
	if r.Code != api.ExitUsage || strings.Contains(r.Stderr, "--overview") || !strings.Contains(r.Stderr, brand.Cmd("init")) {
		t.Errorf("ready: exit %d\n%s", r.Code, r.Stderr)
	}
}

func TestToNowhere(t *testing.T) {
	null, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer null.Close()
	file, err := os.Create(filepath.Join(t.TempDir(), "tasks.md"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if !toNowhere(null) || toNowhere(file) || toNowhere(&strings.Builder{}) {
		t.Errorf("null %v, file %v", toNowhere(null), toNowhere(file))
	}
}
