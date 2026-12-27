package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/project"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

// homesRepo is a new git repository with a remote, or without one.
func homesRepo(t *testing.T, remote string) *testCLI {
	t.Helper()
	x := newTestCLI(t)
	repo := readFixInitRepo(t, x)
	if remote != "" {
		if err := os.WriteFile(filepath.Join(repo, ".git", "config"), []byte("[remote \"origin\"]\n\turl = "+remote+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return x
}

// homesOf reads where the kinds go from the rules file.
func homesOf(t *testing.T, x *testCLI) string {
	t.Helper()
	r, err := rules.Load(x.Dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, name := range []string{"task", "idea", "decision", "fact"} {
		k, _ := r.Kind(name)
		out = append(out, strings.TrimSpace(k.Home+" "+k.Set["path"]+k.Place))
	}
	return strings.Join(out, " | ")
}

const homesNone = "undecided | undecided | undecided | undecided"

func TestInitHomesByFlag(t *testing.T) {
	for name, tc := range map[string]struct {
		args []string
		want string
	}{
		"nothing said":     {nil, homesNone},
		"later":            {[]string{"--tasks", "later", "--decisions", "later"}, homesNone},
		"tasks to GitHub":  {[]string{"--tasks", "github"}, "agent GitHub Issues of this repository | agent GitHub Issues of this repository | undecided | undecided"},
		"tasks to a tool":  {[]string{"--tasks", "Linear, team Web"}, "agent Linear, team Web | agent Linear, team Web | undecided | undecided"},
		"all in files":     {[]string{"--tasks", "files", "--decisions", "files"}, "markdown docs/tasks/ | markdown docs/ideas/ | markdown docs/decisions/ | markdown"},
		"in a folder":      {[]string{"--tasks", "notes/work/", "--decisions", "adr/"}, "markdown notes/work/ | markdown notes/ideas/ | markdown adr/ | markdown"},
		"by kind":          {[]string{"--home", "task=Jira", "--home", "decision=DECISIONS.md"}, "agent Jira | undecided | markdown DECISIONS.md | undecided"},
		"a kind of a pair": {[]string{"--tasks", "github", "--home", "idea=Notion"}, "agent GitHub Issues of this repository | agent Notion | undecided | undecided"},
	} {
		t.Run(name, func(t *testing.T) {
			// At once, and in a repository that is set up already.
			x := homesRepo(t, "")
			if r := x.run(append([]string{"init"}, tc.args...)...); r.Code != api.ExitOK || homesOf(t, x) != tc.want {
				t.Errorf("exit %d, homes %s, want %s\n%s", r.Code, homesOf(t, x), tc.want, r.Stderr)
			}
			y := homesRepo(t, "")
			y.run("init", "--only", "claude")
			before := readFixTree(t, y.Dir)
			r := y.run(append([]string{"init", "--json"}, tc.args...)...)
			if len(tc.args) == 0 {
				return
			}
			var res api.InitResult
			oneJSON(t, r.Stdout, &res)
			if r.Code != api.ExitOK || homesOf(t, y) != tc.want || len(res.Actions) != 1 || res.Actions[0].Path != brand.RulesFile() {
				t.Errorf("afterwards: exit %d, homes %s, want %s; %+v", r.Code, homesOf(t, y), tc.want, res.Actions)
			}
			// Nothing but the rules file is touched: this one is set up for one harness.
			after := readFixTree(t, y.Dir)
			delete(before, brand.RulesFile())
			delete(after, brand.RulesFile())
			if len(after) != len(before) {
				t.Errorf("recording a choice changed other files: %v, before %v", readFixKeys(after), readFixKeys(before))
			}
		})
	}
}

func TestInitHomesErrors(t *testing.T) {
	x := homesRepo(t, "")
	x.run("init", "--tasks", "Linear")
	before := readFixTree(t, x.Dir)
	for says, args := range map[string][]string{
		"a home was chosen before for task, idea": {"--tasks", "github"},
		"does not say which kind goes where":      {"--home", "github"},
		"lesson is not a kind of item":            {"--home", "lesson=github"},
		"given twice":                             {"--home", "fact=files", "--home", "fact=github"},
		"names no Markdown file":                  {"--decisions", "docs/adr"},
		"--tasks is empty":                        {"--tasks", ""},
		"--tasks means nothing with --remove":     {"--remove", "--tasks", "github"},
	} {
		if r := x.run(append([]string{"init"}, args...)...); r.Code == api.ExitOK || !strings.Contains(r.Stderr, says) {
			t.Errorf("%q: exit %d, stderr %q; want %q", args, r.Code, r.Stderr, says)
		}
	}
	if after := readFixTree(t, x.Dir); after[brand.RulesFile()] != before[brand.RulesFile()] || len(after) != len(before) {
		t.Error("a refused run changed the repository")
	}
}

// The dialogue at a terminal. Enter, silence and nonsense all mean later.
func TestInitHomesDialogue(t *testing.T) {
	const github = "agent GitHub Issues of this repository"
	for name, tc := range map[string]struct{ typed, want string }{
		"Enter":             {"\n\n", homesNone},
		"nothing typed":     {"", homesNone},
		"later":             {"later\nlater\n", homesNone},
		"nonsense":          {"docs/adr\ndocs/adr\ndocs/adr\n", homesNone},
		"both":              {"Linear, team Web\nfiles\n", "agent Linear, team Web | agent Linear, team Web | markdown docs/decisions/ | markdown"},
		"a mistake, then":   {"docs/adr\nfiles\n\n", "markdown docs/tasks/ | markdown docs/ideas/ | undecided | undecided"},
		"the second alone":  {"\nfiles\n", "undecided | undecided | markdown docs/decisions/ | markdown"},
		"no newline at end": {"github", github + " | " + github + " | undecided | undecided"},
	} {
		t.Run(name, func(t *testing.T) {
			x := homesRepo(t, "")
			x.Env[project.EnvActorKind] = api.KindPerson
			x.Interactive, x.OnPath, x.Stdin = true, true, tc.typed
			r := x.run("init")
			if r.Code != api.ExitOK || homesOf(t, x) != tc.want {
				t.Errorf("exit %d, homes %s, want %s\n%s", r.Code, homesOf(t, x), tc.want, r.Stderr)
			}
			for _, want := range []string{"Where do your tasks and ideas live", "Press Enter to decide later"} {
				if !strings.Contains(r.Stderr, want) {
					t.Errorf("the dialogue does not say %q:\n%s", want, r.Stderr)
				}
			}
		})
	}
	// Nobody is asked where nobody can answer: an agent, a script, --json, and flags that
	// have said it all.
	for name, set := range map[string]func(x *testCLI) []string{
		"an agent":    func(x *testCLI) []string { x.Interactive = true; return nil },
		"no terminal": func(x *testCLI) []string { x.Env[project.EnvActorKind] = api.KindPerson; return nil },
		"with --json": func(x *testCLI) []string {
			x.Env[project.EnvActorKind], x.Interactive = api.KindPerson, true
			return []string{"--json"}
		},
	} {
		x := homesRepo(t, "")
		x.Stdin = "files\n"
		r := x.run(append([]string{"init"}, set(x)...)...)
		if r.Code != api.ExitOK || r.Stderr != "" || homesOf(t, x) != homesNone {
			t.Errorf("%s: exit %d, homes %s, stderr %q", name, r.Code, homesOf(t, x), r.Stderr)
		}
		if !strings.Contains(r.Stdout, "init --home KIND=HOME") {
			t.Errorf("%s: how to record a choice is not there:\n%s", name, r.Stdout)
		}
	}
}

// A rules file that says where everything goes is not touched, and nothing is asked.
func TestInitHomesLeavesAChosenFile(t *testing.T) {
	x := homesRepo(t, "https://github.com/ana/shop.git")
	x.onLoop()
	x.Env[project.EnvActorKind] = api.KindPerson
	x.Interactive, x.Stdin = true, "a\n"
	before, _ := os.ReadFile(rules.Path(x.Dir))
	r := x.run("init")
	after, _ := os.ReadFile(rules.Path(x.Dir))
	if r.Code != api.ExitOK || r.Stderr != "" || string(after) != string(before) || strings.Contains(r.Stdout, "where things go") || strings.Contains(r.Stdout, "nobody has chosen") {
		t.Errorf("exit %d, stderr %q\n%s", r.Code, r.Stderr, r.Stdout)
	}
}

// The brief and the list say once what has no home, and only where an item is about it.
func TestUndecidedInTheLists(t *testing.T) {
	x := homesRepo(t, "")
	x.run("init", "--project", testProject)
	line := "no home chosen yet for tasks and ideas: " + brand.Cmd("init", "--tasks", "HOME") + " records where a person wants them\n"
	if out := sortOK(t, x, "prime"); strings.Contains(out, "no home chosen") {
		t.Errorf("an empty buffer:\n%s", out)
	}
	sortOK(t, x, "add", "Fix the login", "--why", "it fails", "--kind", "task")
	sortOK(t, x, "add", "Cache it", "--why", "slow", "--kind", "idea")
	for _, cmd := range []string{"prime", "sort"} {
		if out := sortOK(t, x, cmd); strings.Count(out, line) != 1 {
			t.Errorf("%s:\n%s", cmd, out)
		}
	}
	want := "B-1 stays in the buffer: nobody has chosen yet where tasks and ideas go\nAsk the person: "
	if out := sortOK(t, x, "sort", "B-1", "--send", "--owner", "ana", "--done-when", "50 runs pass"); !strings.HasPrefix(out, want) || !strings.HasSuffix(out, "Then send it: "+brand.Cmd("sort", "B-1", "--send")+"\n") {
		t.Errorf("the send:\n%s", out)
	} else if strings.Contains(out, "all their projects") {
		t.Errorf("a repository's own file says nothing about other projects:\n%s", out)
	}
	if out := sortOK(t, x, "sort"); strings.Contains(out, "send failed") {
		t.Errorf("a missing home is no failed send:\n%s", out)
	}
}

// A repository that sent to GitHub itself up to v0.5.1 (issue 208) is set up once more with the same
// answer. That is no other choice, and the file stays byte for byte, so that an older version reads it too.
func TestInitAgainWhereGitHubWasChosen(t *testing.T) {
	x := homesRepo(t, "https://github.com/a/b")
	x.run("init", "--project", testProject)
	path := rules.Path(x.Dir)
	text, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	old := strings.Replace(string(text), "home = \"undecided\"", "home = \"github-issues\"\nlabel = \"triage\"", 2)
	if err := os.WriteFile(path, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	r := x.run("init", "--tasks", "github")
	if r.Code != api.ExitOK || strings.Contains(r.Stdout, "chosen before") || strings.Contains(r.Stdout, "gh ") {
		t.Errorf("exit %d\n%s%s", r.Code, r.Stdout, r.Stderr)
	}
	if now, _ := os.ReadFile(path); string(now) != old {
		t.Errorf("the rules file was changed:\n%s", now)
	}
	sortOK(t, x, "add", "Fix the login", "--why", "It fails.", "--kind", "task")
	out := sortOK(t, x, "sort", "B-1", "--send", "--owner", "ana", "--done-when", "50 runs pass")
	for _, want := range []string{"B-1 goes to: GitHub Issues of this repository\n", "with       the label \"triage\"\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("the send does not say %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "may change this repository") {
		t.Errorf("a home that the repository itself chose is doubted:\n%s", out)
	}
}
