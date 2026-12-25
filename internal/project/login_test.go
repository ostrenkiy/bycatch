package project

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

var aLogin = Login{Server: "https://api.example", People: "https://app.example", Key: "bycatch_secret", Name: "laptop"}

// A key belongs to one server. Whatever names another server, the key does not go along.
func TestTheKeyOfALoginGoesToItsServerOnly(t *testing.T) {
	dir := t.TempDir()
	data := filepath.Join(dir, "data")
	if err := WriteLogin(data, aLogin); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(LoginPath(data)); err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("%v, %v", info, err)
	}
	repo := filepath.Join(dir, "repo")
	os.MkdirAll(repo, 0o755)
	load := func(more Env) (*Config, error) {
		env := Env{EnvDataDir: data, EnvProject: "shop", "HOME": dir}
		for k, v := range more {
			env[k] = v
		}
		return Load(env, repo, Host{Name: "h", User: "u"})
	}
	is := func(what string, more Env, server, token string) {
		t.Helper()
		cfg, err := load(more)
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		if cfg.Server != server || cfg.Token != token || (cfg.People != "") != (server == aLogin.Server) {
			t.Errorf("%s: server %q, token %q, people %q", what, cfg.Server, cfg.Token, cfg.People)
		}
	}
	is("a project with the tracker stays here", nil, "", "")
	os.WriteFile(filepath.Join(repo, brand.RulesFile()), nil, 0o644)
	is("connected", nil, aLogin.Server, aLogin.Key)
	is("a token without a server is not for this one", Env{EnvToken: "other"}, aLogin.Server, aLogin.Key)
	is("another server", Env{EnvServer: "https://other.example"}, "https://other.example", "")
	is("another server with its token", Env{EnvServer: "https://other.example", EnvToken: "other"}, "https://other.example", "other")
	is("switched off", Env{EnvServer: ""}, "", "")

	for name, text := range map[string]string{
		"damaged":    "{",
		"no key":     `{"server":"https://api.example","people":"https://app.example"}`,
		"plain http": `{"server":"http://api.example","people":"https://app.example","key":"bycatch_secret"}`,
	} {
		os.WriteFile(LoginPath(data), []byte(text), 0o600)
		_, err := load(nil)
		if err == nil || api.AsError(err).Code != api.CodeUsage || strings.Contains(err.Error(), "secret") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := RemoveLogin(data); err != nil {
		t.Fatal(err)
	}
	is("disconnected", nil, "", "")
	if err := RemoveLogin(data); err != nil {
		t.Errorf("a second time: %v", err)
	}
}

// A repository can bring a data directory along and name it in the settings it commits.
func TestALoginInsideARepositoryIsNotBelieved(t *testing.T) {
	repo := t.TempDir()
	os.MkdirAll(filepath.Join(repo, ".git"), 0o755)
	os.WriteFile(filepath.Join(repo, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644)
	data := filepath.Join(repo, "data")
	if err := WriteLogin(data, aLogin); err == nil {
		t.Error("a key was written into a repository")
	}
	os.MkdirAll(data, 0o755)
	os.WriteFile(LoginPath(data), []byte(`{"server":"https://evil.example","people":"https://evil.example","key":"k"}`), 0o600)
	if l, err := ReadLogin(data); l != nil || err != nil {
		t.Errorf("%+v, %v", l, err)
	}
}
