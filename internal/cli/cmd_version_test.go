package cli

import (
	"strconv"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/buffer"
)

func TestVersion(t *testing.T) {
	old := Version
	Version = "1.2.3"
	defer func() { Version = old }()

	x := newTestCLI(t)
	x.Env = map[string]string{} // no project, no identity, no home: version needs none of them

	r := x.run("version")
	if want := brand.Name + " 1.2.3 (inbox format " + strconv.Itoa(buffer.SchemaVersion) + ")\n"; r.Code != api.ExitOK || r.Stdout != want || r.Stderr != "" {
		t.Errorf("version: exit %d, stdout %q, stderr %q; want %q", r.Code, r.Stdout, r.Stderr, want)
	}
	if alias := x.run("--version"); alias != r {
		t.Errorf("--version = %+v, want the same as version", alias)
	}

	var res api.VersionResult
	r = x.run("version", "--json")
	oneJSON(t, r.Stdout, &res)
	if want := (api.VersionResult{Name: brand.Name, Version: "1.2.3", Schema: buffer.SchemaVersion}); res != want || r.Code != api.ExitOK {
		t.Errorf("version --json = %+v, want %+v", res, want)
	}

	if r := x.run("version", "extra"); r.Code != api.ExitUsage {
		t.Errorf("version with an argument: exit %d, want usage", r.Code)
	}
	if len(x.Fake.Calls) != 0 || len(x.Opened) != 0 {
		t.Errorf("version touched the inbox")
	}
}

func TestVersionDefaultsToDev(t *testing.T) {
	if Version != "dev" {
		t.Errorf("Version = %q in a test build; the linker sets it only in a release build", Version)
	}
}
