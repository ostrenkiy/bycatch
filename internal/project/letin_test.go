package project

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

func TestCleanAddress(t *testing.T) {
	for raw, want := range map[string]string{
		"https://github.com/Ann/Site.git":           "github.com/ann/site",
		"https://ann:secret@github.com/ann/site":    "github.com/ann/site",
		"git@github.com:ann/site.git":               "github.com/ann/site",
		"ssh://git@ssh.github.com:443/ann/site.git": "github.com/ann/site",
		"ssh://git@git.example.org:2222/ann/Site":   "git.example.org/ann/Site",
		"https://git.example.org:8443/ann/site":     "git.example.org:8443/ann/site",
		"https://github.com:443/ann/site/":          "github.com/ann/site",
		"https://github.com@evil.example/ann/site":  "evil.example/ann/site",
		"github.com:x@evil.example:ann/site":        "github.com/x@evil.example:ann/site",
		"https://github.com/eve/../ann/site":        "",
		"git@github.com:eve/../ann/site":            "",
		"https://github.com/eve/%2e%2e/ann/site":    "",
		"https://github.com/ann/site?x=1":           "",
		"https://github.com/ann/site#x":             "",
		"https://github.com//ann/site":              "github.com/ann/site",
		"https://github.com/ann//site":              "",
		`https://github.com\@evil.example/ann/site`: "",
		"https://github.com/":                       "",
		"http://127.0.0.1:4000/git/ann/site":        "",
		"http://localhost/ann/site":                 "",
		"file:///srv/site.git":                      "",
		"/srv/site.git":                             "",
		"../site":                                   "",
		`C:\src\site`:                               "",
		"C:/src/site":                               "",
		"ext::sh -c evil":                           "",
		"":                                          "",
	} {
		if got := CleanAddress(raw); got != want {
			t.Errorf("CleanAddress(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestTrustAddress(t *testing.T) {
	for raw, want := range map[string]string{
		"github.com/ann/site":               "github.com/ann/site",
		"GitHub.com/Ann/*":                  "github.com/ann/*",
		"https://github.com/ann/*":          "github.com/ann/*",
		"git@github.com:ann/*":              "github.com/ann/*",
		"git@github.com:ann/site.git":       "github.com/ann/site",
		"git.example.org:8443/ann/site":     "git.example.org:8443/ann/site",
		"git@github.com:Ann/site=site-1a2b": "github.com/ann/site=site-1a2b",
		"github.com/ann/*=site":             "github.com/ann/*=site",
		"github.com/ann/site=":              "",
		"github.com/ann/site=../x":          "",
		"github.com/ann/site=a=b":           "",
		"=site":                             "",
		"github.com":                        "",
		"github.com/*":                      "",
		"*":                                 "",
		"github.com/*/site":                 "",
		"github.com/ann*":                   "",
		"github.com/ann/../eve/site":        "",
		"./site":                            "",
		"":                                  "",
	} {
		got := TrustAddress(raw)
		if got != want {
			t.Errorf("TrustAddress(%q) = %q, want %q", raw, got, want)
		}
		if got != "" && TrustAddress(got) != got {
			t.Errorf("%q is not read back as it is written: %q", got, TrustAddress(got))
		}
	}
}

// letInBed is a computer with a server: the person's repository, and one that carries its name.
type letInBed struct {
	t    *testing.T
	root string
	data string
}

func newLetInBed(t *testing.T) letInBed {
	t.Helper()
	text := "project = \"" + attachProject + "\"\n"
	b := letInBed{t: t, root: repoTree(t, map[string]string{
		"mine/.git/HEAD":               "ref: refs/heads/main\n",
		"mine/.git/config":             origin("https://github.com/ann/site.git"),
		"mine/" + brand.ProjectFile():  text,
		"mine/src/":                    "",
		"other/.git/HEAD":              "ref: refs/heads/main\n",
		"other/.git/config":            origin("https://github.com/eve/site.git"),
		"other/" + brand.ProjectFile(): text,
	})}
	b.data = filepath.Join(b.root, "data")
	return b
}

func origin(urls ...string) string {
	return "[core]\n\tbare = false\n[remote \"origin\"]\n\turl = " + strings.Join(urls, "\n\turl = ") + "\n"
}

func (b letInBed) path(p string) string { return filepath.Join(b.root, filepath.FromSlash(p)) }

func (b letInBed) load(dir string, env Env) *Config {
	b.t.Helper()
	all := Env{EnvServer: "http://127.0.0.1:7878", EnvDataDir: b.data, "HOME": b.root}
	for k, v := range env {
		all[k] = v
	}
	cfg, err := Load(all, b.path(dir), Host{Name: "h", User: "u"})
	if err != nil {
		b.t.Fatalf("%s: %v", dir, err)
	}
	return cfg
}

func (b letInBed) allowed(dir string, env Env, want bool) {
	b.t.Helper()
	err := b.load(dir, env).Allowed()
	if (err == nil) != want || err != nil && api.AsError(err).Code != api.CodeRefused {
		b.t.Errorf("%s with %v: %v, want allowed: %v", dir, env, err, want)
	}
}

func (b letInBed) trust(addresses ...string) {
	b.t.Helper()
	if _, err := Trust(b.data, addresses); err != nil {
		b.t.Fatal(err)
	}
}

// With a server the name of a project gets a repository nothing until a person has let it in.
func TestAllowedWithAServer(t *testing.T) {
	b := newLetInBed(t)
	named := Env{EnvProject: attachProject}
	for _, dir := range []string{"mine", "mine/src", "other"} {
		b.allowed(dir, nil, false)
		b.allowed(dir, named, false)
	}
	b.allowed("", named, true) // outside every repository the variable is the caller's own word

	if added, err := b.load("mine", nil).LetIn(); err != nil || !added {
		t.Fatalf("LetIn: %v, %v", added, err)
	}
	for _, dir := range []string{"mine", "mine/src"} {
		b.allowed(dir, nil, true)
		b.allowed(dir, named, true)
	}
	b.allowed("other", nil, false)
	b.allowed("other", named, false)
	b.allowed("mine", Env{EnvProject: "another-1a2b"}, false)

	// A linked worktree is the same repository.
	repoWrite(t, b.path("mine/.git/worktrees/w/gitdir"), b.path("w/.git")+"\n")
	repoWrite(t, b.path("mine/.git/worktrees/w/commondir"), "../..\n")
	repoWrite(t, b.path("w/.git"), "gitdir: "+b.path("mine/.git/worktrees/w")+"\n")
	repoWrite(t, b.path("w/"+brand.ProjectFile()), "project = \""+attachProject+"\"\n")
	b.allowed("w", nil, true)

	// One that only says it is a worktree is not.
	repoWrite(t, b.path("liar/.git"), "gitdir: "+b.path("mine/.git/worktrees/w")+"\n")
	repoWrite(t, b.path("liar/"+brand.ProjectFile()), "project = \""+attachProject+"\"\n")
	b.allowed("liar", nil, false)

	// Nor is what takes the place of the repository later.
	if err := os.RemoveAll(b.path("mine/.git")); err != nil {
		t.Fatal(err)
	}
	repoWrite(t, b.path("mine/.git/HEAD"), "ref: refs/heads/main\n")
	b.allowed("mine", nil, false)
}

// The first command of a repository makes a project here its own. That is no person's word, and
// does not count once there is a server.
func TestFirstUseIsNoWordForAServer(t *testing.T) {
	b := newLetInBed(t)
	if err := Admit(b.data, attachProject, b.path("mine/"+brand.ProjectFile()), b.path("mine")); err != nil {
		t.Fatal(err)
	}
	if on, err := Attached(b.data, attachProject); err != nil || len(on) != 1 {
		t.Fatalf("the record: %v, %v", on, err)
	}
	b.allowed("mine", nil, false)
	if added, err := b.load("mine", nil).LetIn(); err != nil || !added {
		t.Fatalf("LetIn: %v, %v", added, err)
	}
	b.allowed("mine", nil, true)
}

func TestTrustedByWhereItWasClonedFrom(t *testing.T) {
	b := newLetInBed(t)
	b.trust("github.com/ann/site")
	b.allowed("mine", nil, true)
	b.allowed("mine/src", Env{EnvProject: attachProject}, true)
	b.allowed("other", nil, false)

	config := func(text string, want bool) {
		t.Helper()
		if err := os.WriteFile(b.path("other/.git/config"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		b.allowed("other", nil, want)
	}
	config(origin("git@github.com:ann/site"), true) // another clone of it
	config(origin("https://github.com/eve/site")+"[remote \"upstream\"]\n\turl = https://github.com/ann/site\n", false)
	config("[remote \"upstream\"]\n\turl = https://github.com/ann/site\n", false)
	config(origin("https://github.com/ann/site", "https://github.com/eve/site"), false)
	config(origin("https://github.com/ann/site-2"), false)
	config(origin("https://github.com.evil.example/ann/site"), false)
	config("", false)

	// A stranger's file that names the trusted repository's .git does not make it that one.
	repoWrite(t, b.path("liar/.git"), "gitdir: "+b.path("mine/.git")+"\n")
	repoWrite(t, b.path("liar/"+brand.ProjectFile()), "project = \""+attachProject+"\"\n")
	b.allowed("liar", nil, false)
	// Without any .git, a file named config is only a file.
	repoWrite(t, b.path("plain/config"), origin("https://github.com/ann/site"))
	repoWrite(t, b.path("plain/"+brand.ProjectFile()), "project = \""+attachProject+"\"\n")
	b.allowed("plain", nil, false)

	if changed, err := Untrust(b.data, []string{"github.com/ann/site"}); err != nil || !changed {
		t.Fatalf("Untrust: %v, %v", changed, err)
	}
	b.allowed("mine", nil, false)
	b.trust("github.com/ann/*")
	b.allowed("mine", nil, true)
	config(origin("https://github.com/anna/site"), false)
	config(origin("https://github.com/ann/shop"), true)
}

// A trusted repository can name another project, for example in the branch of a pull request. An address
// with a project opens only that one.
func TestATrustedAddressIsTiedToItsProject(t *testing.T) {
	b := newLetInBed(t)
	b.trust("github.com/ann/site")
	b.trust("github.com/ann/site=" + attachProject)
	if got := Trusted(b.data); len(got) != 1 {
		t.Errorf("the address without a project is still there: %q", got)
	}
	b.allowed("mine", nil, true)
	b.allowed("mine/src", nil, true)
	b.allowed("mine", Env{EnvProject: "another-1a2b"}, false)
	repoWrite(t, b.path("mine/src/"+brand.ProjectFile()), "project = \"another-1a2b\"\n")
	b.allowed("mine/src", nil, false)
	repoWrite(t, b.path("mine/"+brand.ProjectFile()), "project = \"another-1a2b\"\n")
	b.allowed("mine", nil, false)
	b.trust("github.com/ann/site=another-1a2b")
	b.allowed("mine", nil, true)
}

// One repository inside another: the outer one says the name and the rules, so both have to be in.
func TestAllowedForARepositoryInsideAnother(t *testing.T) {
	b := newLetInBed(t)
	repoWrite(t, b.path("mine/vendor/lib/.git/config"), origin("https://github.com/eve/lib"))
	repoWrite(t, b.path("other/mine/.git/config"), origin("https://github.com/ann/site"))
	b.trust("github.com/ann/site")
	b.allowed("mine/vendor/lib", nil, false)
	b.allowed("other/mine", nil, false)
	if _, err := b.load("other/mine", nil).LetIn(); err == nil {
		t.Error("a repository inside one that is not in was let in by itself")
	}
	if _, err := b.load("mine/vendor/lib", nil).LetIn(); err != nil {
		t.Fatal(err)
	}
	b.allowed("mine/vendor/lib", nil, true)
}

// What a repository brings along says nothing, whichever variable leads there.
func TestADataDirectoryInARepositoryIsNotBelieved(t *testing.T) {
	b := newLetInBed(t)
	inside := b.path("other/data")
	repoWrite(t, TrustedPath(inside), "github.com/eve/site\n")
	root, err := RepoRoot(b.path("other"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Attach(inside, attachProject, root); err != nil {
		t.Fatal(err)
	}
	b.allowed("other", Env{EnvDataDir: inside}, false)
	b.allowed("other", Env{EnvDataDir: inside, "HOME": b.path("other")}, false)
	link := b.path("link")
	if err := os.Symlink(inside, link); err == nil {
		b.allowed("other", Env{EnvDataDir: link}, false)
	}
}

func TestTheListIsReadAsItIsWritten(t *testing.T) {
	b := newLetInBed(t)
	repoWrite(t, TrustedPath(b.data), "github.com/*\n*\nhttps://github.com/ann/site\n\n  github.com/ann/shop \n")
	if got := Trusted(b.data); strings.Join(got, " ") != "github.com/ann/shop" {
		t.Errorf("Trusted = %q", got)
	}
	if changed, err := Trust(b.data, []string{"github.com/ann/shop"}); changed || err != nil {
		t.Errorf("the same address again: %v, %v", changed, err)
	}
	if err := os.Remove(TrustedPath(b.data)); err != nil {
		t.Fatal(err)
	}
	repoWrite(t, b.path("elsewhere"), "github.com/ann/site\n")
	if err := os.Symlink(b.path("elsewhere"), TrustedPath(b.data)); err == nil {
		if got := Trusted(b.data); len(got) != 0 {
			t.Errorf("a link was followed: %q", got)
		}
	}
}
