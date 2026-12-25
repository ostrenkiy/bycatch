package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/project"
)

func TestSetupRefusesWhatDoesNotGoTogether(t *testing.T) {
	for _, args := range [][]string{{"setup", "--apart"}, {"setup", "--keep-program"}, {"setup", "--remove", "--tasks", "files"}, {"setup", "--here", "--only", "codex"}, {"setup", "--here", "--trust", "git.example.org/ann/site"}, {"setup", "--trust", "git.example.org"}, {"setup", "--trust", "*"}, {"setup", "here"}} {
		if r := newTestCLI(t).run(args...); r.Code != api.ExitUsage || !strings.Contains(r.Stderr, "try: ") {
			t.Errorf("%v: exit %d, %q", args, r.Code, r.Stderr)
		}
	}
}

func TestSetupTrust(t *testing.T) {
	x := newTestCLI(t)
	list := func(args ...string) []string {
		t.Helper()
		var res struct{ Trusted []string }
		r := x.run(append([]string{"setup", "--json"}, args...)...)
		oneJSON(t, r.Stdout, &res)
		return res.Trusted
	}
	if got := list("--trust", "git@git.example.org:ann/site.git", "--trust", "git.example.org/bob/*"); strings.Join(got, " ") != "git.example.org/ann/site git.example.org/bob/*" {
		t.Errorf("trusted: %q", got)
	}
	if got := list("--trust", "https://git.example.org/ann/site", "--remove"); strings.Join(got, " ") != "git.example.org/bob/*" {
		t.Errorf("after one is taken back: %q", got)
	}
	if got := list("--trust", "git.example.org/bob/*", "--remove"); len(got) != 0 {
		t.Errorf("after all are taken back: %q", got)
	}
}

// A repository may bring settings of its own. A data directory in it is no person's word.
func TestSetupInADataDirectoryOfTheRepository(t *testing.T) {
	x := newTestCLI(t)
	repo := readFixInitRepo(t, x)
	x.Env[project.EnvDataDir] = filepath.Join(repo, "data")
	if r := x.run("setup", "--trust", "git.example.org/ann/site"); r.Code != api.ExitUsage {
		t.Errorf("--trust: exit %d\n%s%s", r.Code, r.Stdout, r.Stderr)
	}
	if err := os.WriteFile(filepath.Join(repo, brand.ProjectFile()), []byte("project = \"p\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if r := x.run("setup", "--here"); r.Code != api.ExitUsage {
		t.Errorf("--here: exit %d\n%s%s", r.Code, r.Stdout, r.Stderr)
	}
}
