package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/setup"
)

// The generator writes what setup.PluginFiles returns, says what it did, changes nothing
// the second time, and clears out of the plugin directory what is no longer generated.
func TestWritePlugin(t *testing.T) {
	root := t.TempDir()
	stale := filepath.Join(root, setup.PluginDir, "skills", "old-name", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(stale), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stale, []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	keep := filepath.Join(root, "README.md")
	if err := os.WriteFile(keep, []byte("not generated\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var out strings.Builder
	if err := writePlugin(root, &out); err != nil {
		t.Fatal(err)
	}
	for _, f := range setup.PluginFiles() {
		got, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(f.Path)))
		if err != nil || string(got) != f.Content {
			t.Errorf("%s was not written as generated (%v)", f.Path, err)
		}
		if !strings.Contains(out.String(), "wrote     "+f.Path+"\n") {
			t.Errorf("no report for %s:\n%s", f.Path, out.String())
		}
	}
	if _, err := os.Stat(filepath.Dir(stale)); err == nil {
		t.Error("a file that is no longer generated was left in the plugin directory")
	}
	if !strings.Contains(out.String(), "removed   plugin/skills/old-name/SKILL.md\n") {
		t.Errorf("the removal was not reported:\n%s", out.String())
	}
	if _, err := os.Stat(keep); err != nil {
		t.Error("a file outside the plugin directory was touched")
	}

	out.Reset()
	if err := writePlugin(root, &out); err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if !strings.HasPrefix(line, "unchanged ") {
			t.Errorf("second run: %q", line)
		}
	}
}

func TestModuleRoot(t *testing.T) {
	root, err := moduleRoot()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Errorf("moduleRoot() = %s, which has no go.mod", root)
	}
}
