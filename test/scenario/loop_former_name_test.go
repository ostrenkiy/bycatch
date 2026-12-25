package scenario

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/bintest"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// The product had another name up to v0.4.0. Whoever installs it under the name of today
// finds the notes made before, in a repository that nobody has touched and in one that `init`
// has brought over; and the data stays where the former program looks for it as well.
func TestLoopFormerName(t *testing.T) {
	w := bintest.NewWorld(t, bintest.Local)
	a := w.ClaudeCode("sess-a")
	loopOn(t, a, "")
	first := loopNote(t, a, "Noted before the rename")

	// The same as the former program leaves it: its data directory below the home directory,
	// its names in the repository.
	home := t.TempDir()
	data := filepath.Join(home, ".local", "share", brand.Former)
	for _, move := range [][2]string{
		{w.DataDir, data},
		{filepath.Join(a.Dir, brand.ProjectFile()), filepath.Join(a.Dir, brand.FormerProjectFile())},
		{filepath.Join(a.Dir, brand.RulesFile()), filepath.Join(a.Dir, brand.FormerRulesFile())},
	} {
		if err := os.MkdirAll(filepath.Dir(move[1]), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(move[0], move[1]); err != nil {
			t.Fatal(err)
		}
	}
	a.Env(project.EnvDataDir, "")
	a.Env("HOME", home)
	a.Env("XDG_DATA_HOME", filepath.Join(home, ".local", "share")) // on macOS it is ignored, so:
	if err := os.MkdirAll(filepath.Join(home, "Library"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(home, ".local", "share"), filepath.Join(home, "Library", "Application Support")); err != nil {
		t.Logf("no link for macOS: %v", err)
	}

	holds := func(when string, ids ...string) {
		t.Helper()
		out := a.Run("sort").OK().Stdout
		for _, id := range ids {
			if !strings.Contains(out, id+" ") {
				t.Errorf("%s the inbox does not hold %s:\n%s", when, id, out)
			}
		}
		if _, err := os.Stat(filepath.Join(filepath.Dir(data), brand.DataDirName())); err == nil {
			t.Errorf("%s there is a second data directory", when)
		}
	}
	holds("in an untouched repository", first)
	second := loopNote(t, a, "Noted after the rename")
	holds("in an untouched repository", first, second)

	a.Run("init").OK()
	if _, err := os.Stat(filepath.Join(a.Dir, brand.FormerRulesFile())); err == nil {
		t.Errorf("init left %s", brand.FormerRulesFile())
	}
	holds("after init", first, second)
}
