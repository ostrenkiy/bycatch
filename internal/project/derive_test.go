package project

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

// derivedBed is a computer that is set up as a whole, with no server.
type derivedBed struct {
	t          *testing.T
	root, data string
}

func newDerivedBed(t *testing.T, files map[string]string) derivedBed {
	t.Helper()
	b := derivedBed{t: t, root: repoTree(t, files)}
	b.data = filepath.Join(b.root, "home", "data")
	b.setUp(b.data)
	return b
}

func (b derivedBed) setUp(data string) {
	b.t.Helper()
	if err := MarkComputer(data); err != nil {
		b.t.Fatal(err)
	}
	repoWrite(b.t, filepath.Join(data, brand.RulesFile()), "")
}

func (b derivedBed) find(dir string) (*Config, error) {
	return Load(Env{EnvDataDir: b.data, "HOME": filepath.Join(b.root, "home")}, filepath.Join(b.root, filepath.FromSlash(dir)), Host{Name: "h", User: "u"})
}

func (b derivedBed) load(dir string) *Config {
	b.t.Helper()
	cfg, err := b.find(dir)
	if err != nil {
		b.t.Fatalf("%s: %v", dir, err)
	}
	return cfg
}

func (b derivedBed) use(dir string) string {
	b.t.Helper()
	cfg := b.load(dir)
	if _, err := cfg.LetIn(); err != nil {
		b.t.Fatalf("%s: %v", dir, err)
	}
	return cfg.Project
}

func (b derivedBed) move(from, to string) {
	b.t.Helper()
	if err := os.Rename(filepath.Join(b.root, from), filepath.Join(b.root, to)); err != nil {
		b.t.Fatal(err)
	}
}

const headFile = "ref: refs/heads/main\n"

func TestARepositoryWithoutFilesHasAnInbox(t *testing.T) {
	b := newDerivedBed(t, map[string]string{
		"site/.git/HEAD": headFile, "site/.git/config": origin("git@github.com:Ann/Site.git"), "site/src/deep/": "",
		"plain/.git/HEAD": headFile, "plain/.git/config": "[core]\n\tbare = false\n",
		"no-repository/": "",
	})
	site := b.load("site")
	if !site.Derived || !strings.HasPrefix(site.Project, "site-") || site.Allowed() != nil {
		t.Errorf("site: %+v, allowed: %v", site, site.Allowed())
	}
	if deep := b.load("site/src/deep"); deep.Project != site.Project {
		t.Errorf("a folder in it has the inbox %s and not %s", deep.Project, site.Project)
	}
	if plain := b.load("plain"); !strings.HasPrefix(plain.Project, "plain-") {
		t.Errorf("without an address: %s", plain.Project)
	}
	if _, err := b.find("no-repository"); api.AsError(err).Code != api.CodeNotFound {
		t.Errorf("outside a repository: %v", err)
	}
	for _, dir := range []string{"site", "plain"} {
		if entries, _ := os.ReadDir(filepath.Join(b.root, dir)); len(entries) > 2 {
			t.Errorf("something was written into %s: %v", dir, entries)
		}
	}
}

// With no setup of the computer nothing changes for a repository without files.
func TestARepositoryHasNoInboxOnAComputerThatIsNotSetUp(t *testing.T) {
	b := newDerivedBed(t, map[string]string{"site/.git/HEAD": headFile})
	b.data = filepath.Join(b.root, "home", "other")
	if _, err := b.find("site"); api.AsError(err).Code != api.CodeNotFound {
		t.Errorf("got %v", err)
	}
	// Nor does a data directory that a repository brings along set one up.
	b.data = filepath.Join(b.root, "site", "data")
	b.setUp(b.data)
	if _, err := b.find("site"); api.AsError(err).Code != api.CodeNotFound {
		t.Errorf("a data directory in the repository: %v", err)
	}
}

// Every spelling of an address is one repository, on every computer.
func TestTheAddressMakesTheName(t *testing.T) {
	files := map[string]string{}
	for i, address := range []string{"https://github.com/ann/site.git", "git@github.com:ann/site.git", "https://ann:key@github.com/Ann/Site/"} {
		dir := string(rune('a' + i))
		files[dir+"/.git/HEAD"], files[dir+"/.git/config"] = headFile, origin(address)
	}
	files["fork/.git/HEAD"], files["fork/.git/config"] = headFile, origin("https://github.com/bob/site.git")
	b := newDerivedBed(t, files)
	other := newDerivedBed(t, files)
	want := b.load("a").Project
	for _, dir := range []string{"a", "b", "c"} {
		if got, there := b.load(dir).Project, other.load(dir).Project; got != want || there != want {
			t.Errorf("%s: %s here and %s on another computer, want %s", dir, got, there, want)
		}
	}
	if fork := b.load("fork").Project; fork == want {
		t.Error("a fork has the inbox of the original")
	}
	if strings.Contains(want, "key") || strings.Contains(want, "ann") {
		t.Errorf("the name says more than the repository's own: %s", want)
	}
}

// Without an address the name holds for this path on this computer alone.
func TestAPathMakesANameOfItsOwn(t *testing.T) {
	files := map[string]string{"a/site/.git/HEAD": headFile, "b/site/.git/HEAD": headFile}
	b := newDerivedBed(t, files)
	if one, two := b.load("a/site").Project, b.load("b/site").Project; one == two {
		t.Errorf("two repositories share %s", one)
	}
}

// A second repository with an address is asked about as long as the first is there. An archive
// can bring an address along.
func TestASecondCopyIsAskedAbout(t *testing.T) {
	b := newDerivedBed(t, map[string]string{
		"one/.git/HEAD": headFile, "one/.git/config": origin("https://github.com/ann/site.git"),
		"two/.git/HEAD": headFile, "two/.git/config": origin("https://github.com/ann/site.git"),
	})
	name := b.use("one")
	two := b.load("two")
	err := two.Allowed()
	if e := api.AsError(err); e == nil || e.Code != api.CodeRefused || !strings.Contains(strings.Join(e.Hints, "\n"), "--apart") {
		t.Fatalf("the second copy: %v", err)
	}
	// The notes outlive the first one, so its place is not free when it is gone.
	b.move("one", "elsewhere")
	if err := os.RemoveAll(filepath.Join(b.root, "elsewhere")); err != nil {
		t.Fatal(err)
	}
	b.refused("the second copy, with the first gone", b.load("two"), LetInCommand())
	apart, err := NameApart(b.data, two.Root)
	if err != nil || apart == name {
		t.Errorf("apart: %s, %v", apart, err)
	}
	if got := b.use("two"); got != name {
		t.Errorf("let in, it has %s and not %s", got, name)
	}
	if err := b.load("two").Allowed(); err != nil {
		t.Errorf("after it was let in: %v", err)
	}
}

func TestTheInboxStaysWithTheRepository(t *testing.T) {
	b := newDerivedBed(t, map[string]string{"site/.git/HEAD": headFile, "site/.git/config": origin("https://github.com/ann/site.git")})
	name := b.use("site")

	// Another address.
	repoWrite(t, filepath.Join(b.root, "site", ".git", "config"), origin("https://github.com/ann/renamed.git"))
	if got := b.load("site").Project; got != name {
		t.Errorf("with another address: %s, want %s", got, name)
	}
	// Another place.
	b.move("site", "moved")
	if got := b.load("moved").Project; got != name {
		t.Errorf("moved: %s, want %s", got, name)
	}
	// What comes to the old place is another repository.
	repoWrite(t, filepath.Join(b.root, "site", ".git", "HEAD"), headFile)
	if got := b.load("site").Project; got == name {
		t.Error("a new repository at the old place has the inbox of the one before")
	}
}

func (b derivedBed) served(dir string) *Config {
	b.t.Helper()
	cfg, err := Load(Env{EnvDataDir: b.data, "HOME": filepath.Join(b.root, "home"), EnvServer: "http://127.0.0.1:7878", EnvToken: strings.Repeat("k", 32)},
		filepath.Join(b.root, filepath.FromSlash(dir)), Host{Name: "h", User: "u"})
	if err != nil {
		b.t.Fatalf("%s: %v", dir, err)
	}
	return cfg
}

func (b derivedBed) refused(what string, cfg *Config, hint string) {
	b.t.Helper()
	if e := api.AsError(cfg.Allowed()); e == nil || e.Code != api.CodeRefused || !strings.Contains(strings.Join(e.Hints, "\n"), hint) {
		b.t.Errorf("%s: %v, want a refusal that says %q", what, e, hint)
	}
}

// With a server the inbox of a name can hold what other computers noted, and an address can be made
// up. So a repository without files of ours takes a person's word there, and nothing else is one.
func TestWithAServerARepositoryWithoutFilesTakesAWord(t *testing.T) {
	b := newDerivedBed(t, map[string]string{
		"site/.git/HEAD": headFile, "site/.git/config": origin("https://github.com/ann/site.git"), "bare/.git/HEAD": headFile,
	})
	for _, dir := range []string{"site", "bare"} {
		b.refused(dir, b.served(dir), LetInCommand())
		// It was used here without a server: its first note is no word for one.
		if cfg := b.load(dir); cfg.Allowed() != nil || cfg.KeepInbox() != nil {
			t.Fatalf("%s is not in without a server", dir)
		}
		b.refused(dir+" after its first note", b.served(dir), LetInCommand())
		if added, err := b.served(dir).LetIn(); err != nil || !added {
			t.Errorf("%s: let in: %v, %v", dir, added, err)
		}
		if err := b.served(dir).Allowed(); err != nil {
			t.Errorf("%s after the word: %v", dir, err)
		}
		if err := b.served(dir).KeepInbox(); err != nil {
			t.Error(err)
		}
		if err := b.served(dir).Allowed(); err != nil {
			t.Errorf("%s: a note took the word back: %v", dir, err)
		}
	}
	// The address of a trusted one says enough, with its project or without.
	b = newDerivedBed(t, map[string]string{"site/.git/HEAD": headFile, "site/.git/config": origin("https://github.com/ann/site.git")})
	if _, err := Trust(b.data, []string{"github.com/ann/site=" + b.load("site").Project}); err != nil {
		t.Fatal(err)
	}
	if err := b.served("site").Allowed(); err != nil {
		t.Errorf("trusted by its address: %v", err)
	}
}

// Another repository at the place of one that had an inbox, with the same address, is asked about,
// whether the first one was deleted or only taken out.
func TestAnotherRepositoryAtTheSamePlaceIsAskedAbout(t *testing.T) {
	address := origin("https://github.com/ann/site.git")
	for name, away := range map[string]func(derivedBed){
		"after a person's word": func(b derivedBed) { b.use("site") },
		"after a first note": func(b derivedBed) {
			if err := b.load("site").KeepInbox(); err != nil {
				b.t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			b := newDerivedBed(t, map[string]string{"site/.git/HEAD": headFile, "site/.git/config": address})
			away(b)
			was := b.load("site").Project
			if err := os.RemoveAll(filepath.Join(b.root, "site")); err != nil {
				t.Fatal(err)
			}
			repoWrite(t, filepath.Join(b.root, "site/.git/HEAD"), headFile)
			repoWrite(t, filepath.Join(b.root, "site/.git/config"), address)
			b.refused("without a server", b.load("site"), LetInCommand())
			b.refused("without a server", b.load("site"), "--apart")
			b.refused("with a server", b.served("site"), LetInCommand())
			if apart, err := NameApart(b.data, b.load("site").Root); err != nil || apart == was {
				t.Errorf("apart: %s, %v", apart, err)
			}
			if b.use("site") != was {
				t.Error("let in, it has another inbox")
			}
			for _, cfg := range []*Config{b.load("site"), b.served("site")} {
				if err := cfg.Allowed(); err != nil {
					t.Errorf("after the word: %v", err)
				}
			}
		})
	}
	b := newDerivedBed(t, map[string]string{
		"site/.git/HEAD": headFile, "site/.git/config": address, "other/.git/HEAD": headFile, "other/.git/config": address,
	})
	b.use("site")
	if _, err := b.load("site").TakeOut(); err != nil {
		t.Fatal(err)
	}
	b.refused("another one, after the first was taken out", b.load("other"), LetInCommand())
}

// The versions before the file let-in put a repository on the record without a person's word, and
// kept no difference. Such a record is enough on this computer, and no word for a server.
func TestWhatAnOlderVersionLetInIsAskedAboutOnce(t *testing.T) {
	b := newDerivedBed(t, map[string]string{
		"bare/.git/HEAD": headFile, "file/.git/HEAD": headFile, "file/" + brand.ProjectFile(): "project = \"file-1234\"\n",
	})
	for _, dir := range []string{"bare", "file"} {
		b.use(dir)
		if err := os.Remove(letInPath(b.data, b.load(dir).Project)); err != nil {
			t.Fatal(err)
		}
		if err := b.load(dir).Allowed(); err != nil {
			t.Errorf("%s without a server: %v", dir, err)
		}
		b.refused(dir, b.served(dir), LetInCommand())
		if added, err := b.served(dir).LetIn(); err != nil || !added {
			t.Errorf("%s: %v, %v", dir, added, err)
		}
		if err := b.served(dir).Allowed(); err != nil {
			t.Errorf("%s, after the word: %v", dir, err)
		}
	}
}

// What a person took off its inbox stays off until they say otherwise.
func TestATakenOutRepositoryStaysOut(t *testing.T) {
	kinds := map[string]map[string]string{
		"address": {"site/.git/HEAD": headFile, "site/.git/config": origin("https://github.com/ann/site.git")},
		"path":    {"site/.git/HEAD": headFile},
		"file":    {"site/.git/HEAD": headFile, "site/" + brand.ProjectFile(): "project = \"site-1234\"\n"},
	}
	for name, load := range map[string]func(derivedBed) *Config{
		"without a server": func(b derivedBed) *Config { return b.load("site") },
		"with a server":    func(b derivedBed) *Config { return b.served("site") },
	} {
		for kind, files := range kinds {
			for _, used := range []bool{true, false} {
				what := fmt.Sprintf("%s, %s, used %v", name, kind, used)
				b := newDerivedBed(t, files)
				if used {
					b.use("site")
				}
				if was, err := load(b).TakeOut(); err != nil || was != (used || name == "without a server") {
					t.Errorf("%s: it was in: %v, %v", what, was, err)
				}
				b.refused(what, load(b), LetInCommand())
				if was, err := load(b).TakeOut(); err != nil || was {
					t.Errorf("%s: taken out twice: %v, %v", what, was, err)
				}
				b.move("site", "moved")
				b.refused(what+", moved", b.load("moved"), LetInCommand())
				b.move("moved", "site")
				b.use("site")
				if err := load(b).Allowed(); err != nil {
					t.Errorf("%s, let in again: %v", what, err)
				}
			}
		}
	}
}
