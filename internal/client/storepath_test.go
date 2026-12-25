package client

import (
	"path/filepath"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/project"
	"github.com/ostrenkiy/bycatch/internal/store"
)

// The engine says where a store is with store.Path, the command line with
// project.StorePath: init and --remove print the second, the local client and the
// server open the first. They are two definitions because DESIGN section 1 keeps the
// command line away from the store package and the store package away from the
// configuration; this package may import both, so it checks that they agree.
func TestStorePathsAgree(t *testing.T) {
	dataDirs := []string{t.TempDir(), filepath.Join(t.TempDir(), "data dir", "nested")}
	names := []string{"p", "myrepo-3fa9", "a.b_c-d", "0", "x123456789012345678901234567890123456789012345678901234567890123"}
	for _, dir := range dataDirs {
		for _, name := range names {
			if !store.ValidProject(name) {
				t.Fatalf("%q is not a project name; the test should use valid ones", name)
			}
			if got, want := project.StorePath(dir, name), store.Path(dir, name); got != want {
				t.Errorf("project.StorePath(%q, %q) = %q, store.Path = %q", dir, name, got, want)
			}
		}
	}
}
