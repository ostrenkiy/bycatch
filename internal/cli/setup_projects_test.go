package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/project"
	"github.com/ostrenkiy/bycatch/internal/setup"
)

// What a person types, and which of four repositories that lets in. A word that was not meant as a
// yes, or can be read in two ways, lets none in.
func TestSetupPicked(t *testing.T) {
	for typed, want := range map[string][]int{
		"":                         {},
		"no":                       {},
		"none":                     {},
		"yes":                      {1, 2, 3, 4},
		"All.":                     {1, 2, 3, 4},
		"yes to all":               {1, 2, 3, 4},
		"yes to all but 3":         {1, 2, 4},
		"Yes, to all except 1, 4.": {2, 3},
		"all but 2 and 3":          {1, 4},
		"1 2":                      {1, 2},
		"yes to 3":                 {3},
		"4":                        {4},

		"5": nil, "0": nil, "-1": nil, "1-3": nil, "maybe": nil, "all 3": nil, "yes to all but": nil,
		"but 3": nil, "yes but no": nil, "1 but 2": nil, "all but mine": nil, "not 3": nil, "no 3": nil, "to": nil,
		"yes to all but no": nil, "1 all but 2": nil,
	} {
		picked, ok := setupPicked(typed, 4)
		if ok != (want != nil) {
			t.Errorf("%q: understood %v", typed, ok)
			continue
		}
		got := []int{}
		for i := 1; i <= 4; i++ {
			if picked[i] {
				got = append(got, i)
			}
		}
		if ok && !slices.Equal(got, want) {
			t.Errorf("%q lets in %v, want %v", typed, got, want)
		}
	}
}

// desk is a computer with a server, whose person trusts some repositories in their agents.
type desk struct {
	*testCLI
	home string
}

func newDesk(t *testing.T, repositories ...string) desk {
	x, home := newSetupCLI(t)
	x.OnPath = true
	d := desk{x, home}
	trusted := map[string]any{home: map[string]any{"hasTrustDialogAccepted": true}}
	codex := ""
	for i, name := range repositories {
		dir := d.repository(name)
		if i%2 == 0 {
			trusted[filepath.ToSlash(dir)] = map[string]any{"hasTrustDialogAccepted": true}
		} else {
			codex += fmt.Sprintf("[projects.%q]\ntrust_level = \"trusted\"\n", dir)
		}
	}
	trusted[filepath.ToSlash(d.repository("opened-once"))] = map[string]any{"hasTrustDialogAccepted": false}
	trusted[filepath.Join(home, "gone")] = map[string]any{"hasTrustDialogAccepted": true}
	data, err := json.Marshal(map[string]any{"projects": trusted})
	if err != nil {
		t.Fatal(err)
	}
	d.write(filepath.Join(home, ".claude.json"), string(data))
	d.write(filepath.Join(home, ".codex", "config.toml"), codex)
	if r := x.run("setup", "--everywhere", "on", "--ask-first", "none"); r.Code != 0 {
		t.Fatalf("%+v", r)
	}
	x.Env[project.EnvServer], x.Env[project.EnvToken] = "https://inbox.example", "secret"
	return d
}

func (d desk) write(path, text string) {
	d.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		d.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		d.t.Fatal(err)
	}
}

func (d desk) path(name string) string { return filepath.Join(d.home, "dev", name) }

func (d desk) repository(name string) string {
	d.write(filepath.Join(d.path(name), ".git", "HEAD"), "ref: refs/heads/main\n")
	d.write(filepath.Join(d.path(name), ".git", "config"), "[remote \"origin\"]\n\turl = git@github.com:ann/"+name+".git\n")
	return d.path(name)
}

// waiting is what the list has, by the names of the folders.
func (d desk) waiting() []string {
	d.t.Helper()
	r := d.run("setup", "--projects", "--json")
	var got struct {
		Server   string
		Projects []waitingProject
	}
	if err := json.Unmarshal([]byte(r.Stdout), &got); err != nil || r.Code != 0 || got.Projects == nil {
		d.t.Fatalf("%v: %+v", err, r)
	}
	names := []string{}
	for _, p := range got.Projects {
		names = append(names, filepath.Base(p.Path))
		if p.Address != "github.com/ann/"+filepath.Base(p.Path) || got.Server != d.Env[project.EnvServer] {
			d.t.Errorf("%+v on %s", p, got.Server)
		}
	}
	slices.Sort(names)
	return names
}

func (d desk) waits(want ...string) {
	d.t.Helper()
	if got := d.waiting(); !reflect.DeepEqual(got, append([]string{}, want...)) {
		d.t.Errorf("%q wait, want %q", got, want)
	}
}

func TestSetupProjectsAtATerminal(t *testing.T) {
	d := newDesk(t, "app", "blog", "shop")
	d.waits("app", "blog", "shop")
	d.waits("app", "blog", "shop") // looking lets nothing in

	d.Stdin = "\n"
	if r := d.run("setup", "--projects"); r.Code != 0 || !strings.Contains(r.Stdout, "No repository was let in") ||
		!strings.Contains(r.Stderr, "~/dev/app") || !strings.Contains(r.Stderr, "github.com/ann/app") || strings.Contains(r.Stderr, "opened-once") {
		t.Errorf("%+v", r)
	}
	d.waits("app", "blog", "shop")

	d.Stdin = "sure\nyes to all but 2\n"
	r := d.run("setup", "--projects")
	if r.Code != 0 || !strings.Contains(r.Stdout, "2 repositories use their inbox now") || !strings.Contains(r.Stderr, "Type \"yes\"") {
		t.Errorf("%+v", r)
	}
	d.waits("blog")

	// A person's no is not asked about again. Their yes by name ends it.
	d.Dir = d.path("blog")
	if r := d.run("setup", "--here", "--remove"); r.Code != 0 {
		t.Fatalf("%+v", r)
	}
	d.waits()
	if r := d.run("setup", "--let-in", "~/dev/blog"); r.Code != 0 || !strings.Contains(r.Stdout, "1 repository uses its inbox now") {
		t.Errorf("%+v", r)
	}
	if r := d.run("sort"); r.Code != 0 {
		t.Errorf("%+v", r)
	}
	if r := d.run("setup", "--projects"); !strings.Contains(r.Stdout, "No repository waits") {
		t.Errorf("%+v", r)
	}
}

// An agent gets the list and the command, and is asked nothing. It names paths, so a list that has
// changed since the person saw it lets nothing else in.
func TestSetupProjectsByAnAgent(t *testing.T) {
	d := newDesk(t, "app", "blog")
	d.Interactive, d.Host.Terminal = false, false
	r := d.run("setup", "--projects")
	if r.Code != 0 || r.Stderr != "" || !strings.Contains(r.Stdout, "--let-in") || !strings.Contains(r.Stdout, "~/dev/blog") {
		t.Errorf("%+v", r)
	}
	d.waits("app", "blog")

	r = d.run("setup", "--let-in", d.path("app"), "--let-in", d.path("nowhere"))
	if r.Code != api.ExitNotFound || !strings.Contains(r.Stderr, "nowhere") {
		t.Errorf("%+v", r)
	}
	d.waits("app", "blog") // a path that is wrong stops it before anything
	if r := d.run("setup", "--let-in", d.path("app"), "--json"); r.Code != 0 || !strings.Contains(r.Stdout, `"let_in"`) {
		t.Errorf("%+v", r)
	}
	d.waits("blog")
}

// A repository of somebody else that names the project of another one is shown as what it is.
func TestSetupProjectsShowsWhoSharesAnInbox(t *testing.T) {
	d := newDesk(t, "app", "stranger")
	for _, name := range []string{"app", "stranger"} {
		d.write(filepath.Join(d.path(name), ".bycatch.toml"), "project = \"app\"\n")
	}
	d.Dir = d.path("app")
	if r := d.run("setup", "--here"); r.Code != 0 {
		t.Fatalf("%+v", r)
	}
	d.Stdin = "\n"
	if r := d.run("setup", "--projects"); !strings.Contains(r.Stderr, "the same inbox as ~/dev/app") || !strings.Contains(r.Stderr, "somebody else") {
		t.Errorf("%+v", r)
	}
}

// Where the session names a project itself, that is not taken for the others.
func TestSetupProjectsPassesOverTheProjectOfTheSession(t *testing.T) {
	d := newDesk(t, "app", "blog")
	d.Env[project.EnvProject] = "demo"
	d.Stdin = "yes\n"
	if r := d.run("setup", "--projects"); r.Code != 0 || strings.Contains(r.Stdout+r.Stderr, "demo") {
		t.Errorf("%+v", r)
	}
	d.waits()
}

func TestSetupProjectsWithoutAServer(t *testing.T) {
	d := newDesk(t, "app")
	d.Env[project.EnvServer] = ""
	if r := d.run("setup", "--projects"); r.Code != 0 || !strings.Contains(r.Stdout, "no repository has to be let in") {
		t.Errorf("%+v", r)
	}
}

// The setup at a terminal asks where tasks go, and then this, on the same input.
func TestSetupAndLoginAskForTheRepositories(t *testing.T) {
	d := newDesk(t, "app", "blog")
	d.Stdin = "\nyes to all but 1\n"
	r := d.run("setup")
	if r.Code != 0 || !strings.Contains(r.Stdout, "1 repository uses its inbox now") {
		t.Errorf("%+v", r)
	}
	if left := d.waiting(); len(left) != 1 {
		t.Errorf("%q wait", left)
	}

	p := newPeople(t)
	delete(d.Env, project.EnvServer)
	delete(d.Env, project.EnvToken)
	d.Browse, d.Stdin = yes(t), "yes\n"
	if r := d.run("login", p.URL); r.Code != 0 || !strings.Contains(r.Stdout, "1 repository uses its inbox now") {
		t.Errorf("%+v", r)
	}
}

// On macOS the folder for temporary files is reached through a link, and a home directory can be too.
func TestSetupShortFollowsALinkToTheHome(t *testing.T) {
	real, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "home")
	if err := os.Symlink(real, link); err != nil {
		t.Skip(err) // Windows asks for a right of its own
	}
	for _, p := range []string{filepath.Join(real, "dev", "app"), filepath.Join(link, "dev", "app")} {
		if got := setupShort(setup.Computer{Home: link}, p); got != "~/dev/app" {
			t.Errorf("%s: %s", p, got)
		}
	}
}

// The start of a session in a repository that waits names the list, and that looking lets nothing in: two
// agents in a trial did not find it, and then did not dare to run it (issue 307).
func TestSessionStartNamesTheList(t *testing.T) {
	d := newDesk(t, "app", "blog")
	cfg, err := project.Load(d.Env, d.path("app"), d.Host)
	if err != nil {
		t.Fatal(err)
	}
	line := leftUnavailable(cfg.WouldAllow(), 1)
	for _, want := range []string{"`bycatch setup --here` in ", "`bycatch setup --projects` lists all repositories that wait. Run by an agent it lets none in", "1 note waits"} {
		if !strings.Contains(line, want) {
			t.Errorf("no %q in %s", want, line)
		}
	}
	if r := d.run("setup", "--help"); !strings.Contains(r.Stdout, "lets none in without your yes") {
		t.Errorf("%s", r.Stdout)
	}
}

// The first setup at a terminal: where tasks go, then in which projects it works, with those that Claude Code
// and Codex know.
func TestSetupAsksInWhichProjectsItWorks(t *testing.T) {
	d := newDesk(t, "app", "blog", "work")
	d.Env[project.EnvServer], d.Env[project.EnvToken] = "", ""
	if r := d.run("setup", "--remove", "--keep-program"); r.Code != 0 {
		t.Fatalf("%+v", r)
	}
	d.Dir, d.Stdin = d.home, "\n\nall but 3\n"
	r := d.run("setup")
	if r.Code != 0 || !strings.Contains(r.Stderr, "It is off in these 3:") || !strings.Contains(r.Stderr, "~/dev/work") || strings.Contains(r.Stderr, "server") {
		t.Fatalf("%+v", r)
	}
	// What is left to do comes after the last answer, and counts it.
	if in, next := strings.Index(r.Stdout, "works in 2 more projects"), strings.Index(r.Stdout, "\nNext\n"); in < 0 || next < in ||
		!strings.Contains(r.Stdout, "works in 2 projects you chose") || strings.Contains(r.Stdout, "inbox app") {
		t.Errorf("the end of the setup:\n%s", r.Stdout)
	}
	if r := d.run("setup", "--json"); !strings.Contains(r.Stdout, `"only_chosen":true`) || !strings.Contains(r.Stdout, "blog") || strings.Contains(r.Stdout, "work") {
		t.Errorf("chosen: %+v", r)
	}
	if left := d.waiting(); len(left) != 1 || !strings.HasPrefix(left[0], "work") {
		t.Errorf("not chosen: %q", left)
	}
	block, err := os.ReadFile(filepath.Join(d.home, ".codex", "AGENTS.md"))
	if err != nil || !strings.Contains(string(block), "do not mention it") || strings.Contains(string(block), "every Git repository") {
		t.Errorf("what Codex reads in every project: %v\n%s", err, block)
	}
	// The other answer, on a computer that starts anew. Nothing is asked about single projects then.
	d.run("setup", "--remove", "--keep-program")
	d.Stdin = "\nyes\n2\n"
	if r := d.run("setup"); r.Code != 0 || !strings.Contains(r.Stderr, "Type 1 or 2.") || !strings.Contains(r.Stdout, "Every Git repository on it has an inbox.") || strings.Contains(r.Stderr, "~/dev/work") {
		t.Errorf("everywhere: %+v", r)
	}
	if r := d.run("setup"); strings.Contains(r.Stderr, "Where should") {
		t.Errorf("asked a second time: %+v", r)
	}
	if r := d.run("setup", "--everywhere", "maybe"); r.Code != api.ExitUsage {
		t.Errorf("%+v", r)
	}
}

// Of many projects the ones in use come first. Git's own files say so, whatever agent somebody has.
func TestSetupListsTheProjectsInUseFirst(t *testing.T) {
	d := newDesk(t, "app", "blog", "shop")
	d.Now = time.Now()
	for name, days := range map[string]int{"app": 40, "blog": 3} {
		at := d.Now.Add(-time.Duration(days) * 24 * time.Hour)
		if err := os.Chtimes(filepath.Join(d.path(name), ".git", "HEAD"), at, at); err != nil {
			t.Fatal(err)
		}
	}
	d.Stdin = "\n"
	r := d.run("setup", "--projects")
	shop, blog, app := strings.Index(r.Stderr, "~/dev/shop"), strings.Index(r.Stderr, "~/dev/blog"), strings.Index(r.Stderr, "~/dev/app")
	if shop < 0 || blog < shop || app < blog {
		t.Errorf("%s", r.Stderr)
	}
}
