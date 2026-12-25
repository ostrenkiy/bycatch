package project

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/brand"
)

// A variable of the former name counts only where the one of today is not set. An empty one
// is set: whoever switches the server off for a trial must not reach it by the former name.
func TestEnvOfTheFormerName(t *testing.T) {
	const old, today = "TQ_SERVER", "BYCATCH_SERVER"
	tests := []struct {
		name    string
		environ []string
		want    string
		set     bool
	}{
		{"only the former", []string{old + "=https://a"}, "https://a", true},
		{"both", []string{old + "=https://a", today + "=https://b"}, "https://b", true},
		{"both, the other way round", []string{today + "=https://b", old + "=https://a"}, "https://b", true},
		{"switched off under the name of today", []string{old + "=https://a", today + "="}, "", true},
		{"switched off under the former name", []string{old + "="}, "", true},
		{"neither", []string{"TQ_=x", "TQSERVER=x"}, "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, set := EnvFrom(tt.environ)[EnvServer]
			if got != tt.want || set != tt.set {
				t.Errorf("%s = %q, set %v; want %q, %v", EnvServer, got, set, tt.want, tt.set)
			}
		})
	}
}

// Each thing of ours is used under its former name where only that is there, and nothing is
// moved: a program of the former name may still use it.
func TestPlacesOfTheFormerName(t *testing.T) {
	root := t.TempDir()
	env := Env{"HOME": root, "USERPROFILE": root}
	for _, tt := range []struct {
		name          string
		former, today string
		path          func() string
	}{
		{"the project file", ".tq.toml", ".bycatch.toml", func() string { return FileIn(root) }},
		{"the store", "p-1/tq.db", "p-1/bycatch.db", func() string { return StorePath(root, "p-1") }},
		{"the mark", "tq-id", "bycatch-id", func() string { return markPath(root) }},
		{"the data directory on Linux", ".local/share/tq/x", ".local/share/bycatch/x", func() string { return dataDirOf(t, "linux", env) + "/x" }},
		{"the data directory on macOS", "Library/Application Support/tq/x", "Library/Application Support/bycatch/x", func() string { return dataDirOf(t, "darwin", env) + "/x" }},
		{"the data directory on Windows", ".local/share/tq/x", ".local/share/bycatch/x", func() string { return dataDirOf(t, "windows", env) + "/x" }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			at := func(p string) string { return filepath.Join(root, filepath.FromSlash(p)) }
			is := func(when, want string) {
				t.Helper()
				if got := filepath.Clean(tt.path()); got != at(want) {
					t.Errorf("%s it is %s, want %s", when, got, at(want))
				}
			}
			put := func(p string) {
				t.Helper()
				if err := os.MkdirAll(filepath.Dir(at(p)), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(at(p), nil, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			t.Cleanup(func() {
				for _, p := range []string{".local", "Library"} {
					_ = os.RemoveAll(at(p))
				}
			})
			is("with neither", tt.today)
			put(tt.former)
			is("with the former alone", tt.former)
			put(tt.today)
			is("with both", tt.today)
		})
	}
	if brand.Former == brand.Name {
		t.Error("the former name is the name of today")
	}
}

func dataDirOf(t *testing.T, goos string, env Env) string {
	t.Helper()
	dir, err := DataDirOn(goos, env, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}
