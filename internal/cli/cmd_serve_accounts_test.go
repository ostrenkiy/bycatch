package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/project"
)

func TestServeAccountsRefusesWhatDoesNotBelong(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "service.toml")
	os.WriteFile(file, []byte("people = \"https://app.example\"\nprograms = \"https://api.example\"\ngithub_id = \"id\"\n"), 0o600)
	x := newTestCLI(t)
	x.Env[project.EnvDataDir] = filepath.Join(dir, "data")
	for _, c := range []struct {
		args []string
		says string
	}{
		{[]string{"--accounts", file, "--inbox"}, "takes no --inbox"},
		{[]string{"--accounts", file, "--token-file", "x"}, "takes no --token-file"},
		{[]string{"--accounts", file}, "github_secret is missing"},
		{[]string{"--accounts", file + "x"}, "cannot be used"},
		{[]string{"--try"}, "takes no default"},
		{[]string{"--try", "--data", dir}, "there is no accounts.db"},
	} {
		r := x.run(append([]string{"serve"}, c.args...)...)
		if r.Code == 0 || !strings.Contains(r.Stderr, c.says) {
			t.Errorf("%v: %+v", c.args, r)
		}
	}
	if r := x.run("serve", "--invite", "@Anna"); r.Code != 0 || !strings.Contains(r.Stdout, "30 days") {
		t.Errorf("%+v", r)
	}
	if r := x.run("serve", "--try", "--data", filepath.Join(dir, "data")); r.Code != 0 || !strings.Contains(r.Stdout, "everything opens: 0 accounts") {
		t.Errorf("%+v", r)
	}
}
