package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/project"
	"github.com/ostrenkiy/bycatch/internal/rules"
	"github.com/ostrenkiy/bycatch/internal/setup"
)

// readFixInitRepo makes the test's working directory the top of a fresh git repository
// of its own and takes the project out of the environment. With a repository boundary
// right here, nothing above the temporary directory (a project file, another
// repository) can change what init does.
func readFixInitRepo(t *testing.T, x *testCLI) string {
	t.Helper()
	repo := filepath.Join(x.Dir, "myrepo")
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	x.Dir = repo
	delete(x.Env, project.EnvProject)
	return repo
}

// readFixInitCore makes the fake answer `prime` the way the core does on a local store:
// the store file of the project is created on first use, and the reply is state.
func readFixInitCore(t *testing.T, x *testCLI, state api.PrimeResult) {
	t.Helper()
	x.Fake.Answer = func(op string, _ json.RawMessage) (any, error) {
		if op != api.OpPrime {
			t.Errorf("init ran %s; the only operation it runs is %s", op, api.OpPrime)
		}
		cfg := x.Opened[len(x.Opened)-1]
		if cfg.Server == "" {
			path := project.StorePath(cfg.DataDir, cfg.Project)
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0o600)
			if err != nil {
				t.Fatal(err)
			}
			f.Close()
		}
		return state, nil
	}
}

// readFixInitPaths are the paths init reports inside the repository, in order.
func readFixInitPaths() []string {
	return []string{
		brand.ProjectFile(),
		".claude/skills/" + brand.SkillName() + "/SKILL.md",
		".claude/settings.json",
		".agents/skills/" + brand.SkillName() + "/SKILL.md",
		".codex/hooks.json",
		".codex/rules/" + brand.Name + ".rules",
		"AGENTS.md",
	}
}

// readFixInitSplit cuts init's text at the line "left for a person:" into the report of
// the paths and the steps under that line.
func readFixInitSplit(t *testing.T, stdout string) (report string, next []string) {
	t.Helper()
	report, rest, found := strings.Cut(stdout, "left for a person:\n")
	if !found {
		return stdout, nil
	}
	for _, line := range strings.Split(strings.TrimSuffix(rest, "\n"), "\n") {
		step, ok := strings.CutPrefix(line, "  - ")
		if !ok {
			t.Errorf("a line under the last section is not a step: %q", line)
		}
		next = append(next, step)
	}
	return report, next
}

// Spec, "Done when" 5: init sets up a fresh repo for Claude Code and for Codex, is safe
// to run twice, and init --remove undoes it. Here through the command: each path with
// what was done to it, then what a person still has to do; the second run changes no
// byte; the removal says where the store remains.
func TestInitTwiceThenRemove(t *testing.T) {
	x := newTestCLI(t)
	repo := readFixInitRepo(t, x)
	dataDir := x.Env[project.EnvDataDir]
	store := project.StorePath(dataDir, "myrepo")
	readFixInitCore(t, x, api.PrimeResult{})
	rulesNote := "           lets Codex run the everyday `" + brand.Name + "` commands, and only those, outside its sandbox without asking; `" + brand.Cmd("init", "--no-allow") + "` sets up without it\n"
	// The test's data directory is not a default one, so setup reports the project's
	// directory in it with a note on the sandbox.
	dirNote := "           the sandbox entries in .claude/settings.json name the default data directories and do not cover a store that was moved here: with the Claude Code sandbox on, a command can write this directory only once it is in sandbox.filesystem.allowWrite of your own settings\n"
	paths := readFixInitPaths()
	// init attaches the repository to the backlog's store: one more line, which names
	// the record and the repository's identity, the real path of its git directory.
	attached := project.AttachedPath(dataDir, "myrepo")
	identity, err := filepath.EvalSymlinks(filepath.Join(repo, ".git"))
	if err != nil {
		t.Fatal(err)
	}
	report := func(action, storeAction, storeNote string) string {
		var b strings.Builder
		b.WriteString("project myrepo, root " + repo + "\n")
		for _, p := range paths {
			b.WriteString(padRight(action, 9) + "  " + p + "\n")
			if strings.HasSuffix(p, ".rules") {
				b.WriteString(rulesNote)
			}
		}
		b.WriteString(padRight(action, 9) + "  " + project.StoreDir(dataDir, "myrepo") + "\n" + dirNote)
		b.WriteString(padRight(action, 9) + "  " + attached + "\n           this repository (" + identity + ") is attached to backlog myrepo\n")
		b.WriteString(padRight(storeAction, 9) + "  " + store + "\n           " + storeNote + "\n")
		return b.String()
	}

	// First run: everything is created, the store included.
	first := x.run("init", "--tracker", "--project", "myrepo")
	if first.Code != api.ExitOK || first.Stderr != "" {
		t.Fatalf("init: exit %d, stderr %q\n%s", first.Code, first.Stderr, first.Stdout)
	}
	got, next := readFixInitSplit(t, first.Stdout)
	if want := report("created", "created", "the store of backlog myrepo, new and empty"); got != want {
		t.Errorf("first run:\n%s\nwant:\n%s", got, want)
	}
	// What a person still has to do: trust the folder in Claude Code; in Codex trust
	// the project and review the two hooks in /hooks.
	steps := strings.Join(next, "\n")
	if len(next) < 3 || !strings.HasPrefix(next[0], "Commit the files above") ||
		!regexp.MustCompile(`(?m)^Claude Code: .*trust the folder`).MatchString(steps) ||
		!regexp.MustCompile(`(?m)^Codex: trust the project, .*review the two hooks with /hooks`).MatchString(steps) {
		t.Errorf("the steps left for a person:\n%s", steps)
	}

	tree := readFixTree(t, repo)
	for _, p := range paths {
		if _, ok := tree[p]; !ok {
			t.Errorf("%s was reported as created and is not there", p)
		}
	}
	if len(tree) != len(paths) {
		t.Errorf("the repository holds %d files, want the %d that were reported: %v", len(tree), len(paths), readFixKeys(tree))
	}
	if !strings.Contains(tree[brand.ProjectFile()], `project = "myrepo"`) {
		t.Errorf("the project file:\n%s", tree[brand.ProjectFile()])
	}
	if _, err := os.Stat(store); err != nil {
		t.Errorf("the store was not created: %v", err)
	}
	// The store was opened once, with the operation a session starts with, as the
	// caller and on the project the new file names.
	if call := x.Fake.only(t); call.Op != api.OpPrime || call.Args != "{}" {
		t.Errorf("call = %+v", call)
	}
	if cfg := x.Opened[0]; cfg.Project != "myrepo" || cfg.Root != repo || cfg.DataDir != dataDir || cfg.Meta.Actor != testActor || cfg.Meta.Session != testSession {
		t.Errorf("the store was opened as %+v", cfg)
	}

	// Second run, without --tracker: the repository stays with the tracker, every path is
	// unchanged and no byte differs.
	second := x.run("init")
	if second.Code != api.ExitOK || second.Stderr != "" {
		t.Fatalf("second init: exit %d, stderr %q", second.Code, second.Stderr)
	}
	got, next = readFixInitSplit(t, second.Stdout)
	if want := report("unchanged", "unchanged", "the store of backlog myrepo holds no live tasks and no open questions"); got != want {
		t.Errorf("second run:\n%s\nwant:\n%s", got, want)
	}
	if strings.Contains(strings.Join(next, "\n"), "Commit") {
		t.Errorf("nothing changed, yet a commit is asked for:\n%s", strings.Join(next, "\n"))
	}
	if again := readFixTree(t, repo); !reflect.DeepEqual(again, tree) {
		t.Errorf("the second run changed the repository:\n before %v\n after  %v", readFixKeys(tree), readFixKeys(again))
	}

	// Removal: what was taken out, and where the store remains.
	removed := x.run("init", "--remove")
	if removed.Code != api.ExitOK || removed.Stderr != "" {
		t.Fatalf("init --remove: exit %d, stderr %q", removed.Code, removed.Stderr)
	}
	var want strings.Builder
	want.WriteString("project myrepo, root " + repo + "\n")
	for _, p := range paths {
		want.WriteString("removed    " + p + "\n")
	}
	want.WriteString("removed    " + attached + "\n           this repository (" + identity + ") is no longer attached to backlog myrepo\n")
	want.WriteString("unchanged  " + store + "\n           the store of backlog myrepo stays: --remove takes out the setup, never the work\n")
	got, next = readFixInitSplit(t, removed.Stdout)
	if got != want.String() {
		t.Errorf("removal:\n%s\nwant:\n%s", got, want.String())
	}
	if steps := strings.Join(next, "\n"); !strings.Contains(steps, "was not deleted") || !strings.Contains(steps, brand.Cmd("init", "--project", "myrepo", "--tracker")) {
		t.Errorf("the removal should say that the backlog is kept and how to attach to it again:\n%s", steps)
	}
	if left := readFixTree(t, repo); len(left) != 0 {
		t.Errorf("the removal left files behind: %v", readFixKeys(left))
	}
	for _, dir := range []string{".claude", ".codex", ".agents"} {
		if _, err := os.Stat(filepath.Join(repo, dir)); !os.IsNotExist(err) {
			t.Errorf("the removal left the directory %s behind", dir)
		}
	}
	if _, err := os.Stat(store); err != nil {
		t.Errorf("the removal touched the store: %v", err)
	}
	if len(x.Fake.Calls) != 2 {
		t.Errorf("%d operations ran over two inits and a removal, want 2: the removal opens no store", len(x.Fake.Calls))
	}

	// Removing again finds nothing, and says so the same way.
	again := x.run("init", "--remove")
	if again.Code != api.ExitOK || again.Stderr != "" || !strings.HasPrefix(again.Stdout, "root "+repo+"\nunchanged  "+brand.ProjectFile()+"\n") || strings.Contains(again.Stdout, "removed") {
		t.Errorf("second removal: exit %d, stderr %q\n%s", again.Code, again.Stderr, again.Stdout)
	}
}

func readFixKeys(m map[string]string) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

// The flags of DESIGN section 7, each seen in what ends up in the repository.
func TestInitFlags(t *testing.T) {
	claude := []string{".claude/skills/" + brand.SkillName() + "/SKILL.md", ".claude/settings.json"}
	codex := []string{".agents/skills/" + brand.SkillName() + "/SKILL.md", ".codex/hooks.json", ".codex/rules/" + brand.Name + ".rules", "AGENTS.md"}
	withFile := func(paths ...[]string) []string {
		out := []string{brand.ProjectFile(), brand.RulesFile()}
		for _, p := range paths {
			out = append(out, p...)
		}
		return out
	}

	tests := []struct {
		name      string
		args      []string
		wantFiles []string
		check     func(t *testing.T, x *testCLI, res api.InitResult, tree map[string]string)
	}{
		{
			name: "no flags: both harnesses, a name from the directory and four hex digits", args: nil,
			wantFiles: withFile(claude, codex),
			check: func(t *testing.T, x *testCLI, res api.InitResult, tree map[string]string) {
				if !regexp.MustCompile(`^myrepo-[0-9a-f]{4}$`).MatchString(res.Project) {
					t.Errorf("project = %q, want myrepo-<4 hex digits>", res.Project)
				}
				if !strings.Contains(tree[brand.ProjectFile()], `project = "`+res.Project+`"`) || x.Opened[0].Project != res.Project {
					t.Errorf("the file and the store do not agree on %q:\n%s\nopened %q", res.Project, tree[brand.ProjectFile()], x.Opened[0].Project)
				}
				if !strings.Contains(tree[".claude/settings.json"], "Bash("+brand.Name+" prime *)") {
					t.Errorf("the allow rule is missing:\n%s", tree[".claude/settings.json"])
				}
			},
		},
		{
			name: "--project names the backlog", args: []string{"--project", "shared-backlog"},
			wantFiles: withFile(claude, codex),
			check: func(t *testing.T, x *testCLI, res api.InitResult, tree map[string]string) {
				if res.Project != "shared-backlog" || !strings.Contains(tree[brand.ProjectFile()], `project = "shared-backlog"`) || x.Opened[0].Project != "shared-backlog" {
					t.Errorf("project %q, opened %q, file:\n%s", res.Project, x.Opened[0].Project, tree[brand.ProjectFile()])
				}
			},
		},
		{
			name: "--only claude", args: []string{"--only", "claude", "--project=p"},
			wantFiles: withFile(claude),
		},
		{
			name: "--only codex", args: []string{"--project", "p", "--only=codex"},
			wantFiles: withFile(codex),
		},
		{
			name: "--no-allow leaves out what lets the command run without a prompt", args: []string{"--no-allow", "--project", "p"},
			wantFiles: withFile(claude, codex[:2], codex[3:]),
			check: func(t *testing.T, x *testCLI, res api.InitResult, tree map[string]string) {
				settings := tree[".claude/settings.json"]
				if strings.Contains(settings, "permissions") || strings.Contains(settings, "sandbox") || !strings.Contains(settings, "SessionStart") {
					t.Errorf("settings with --no-allow:\n%s", settings)
				}
			},
		},
	}
	tests = append(tests, struct {
		name      string
		args      []string
		wantFiles []string
		check     func(t *testing.T, x *testCLI, res api.InitResult, tree map[string]string)
	}{
		name: "--tracker leaves out the rules file", args: []string{"--tracker", "--project", "p"},
		wantFiles: readFixInitPaths(),
	})
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			x := newTestCLI(t)
			repo := readFixInitRepo(t, x)
			readFixInitCore(t, x, api.PrimeResult{})
			r := x.run(append([]string{"init", "--json"}, tt.args...)...)
			var res api.InitResult
			oneJSON(t, r.Stdout, &res)
			if r.Code != api.ExitOK || r.Stderr != "" {
				t.Fatalf("exit %d, stderr %q\n%s", r.Code, r.Stderr, r.Stdout)
			}
			tree := readFixTree(t, repo)
			if got := readFixKeys(tree); !readFixSameSet(got, tt.wantFiles) {
				t.Errorf("files in the repository:\n got  %v\n want %v", got, tt.wantFiles)
			}
			if res.Root != repo || len(res.Next) == 0 {
				t.Errorf("root %q, next %q", res.Root, res.Next)
			}
			if tt.check != nil {
				tt.check(t, x, res, tree)
			}
		})
	}
}

func readFixSameSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	seen := map[string]bool{}
	for _, v := range a {
		seen[v] = true
	}
	for _, v := range b {
		if !seen[v] {
			return false
		}
	}
	return true
}

// After writing, init makes sure the store exists by calling prime, and says whether
// the backlog already holds work.
func TestInitSaysWhatTheStoreHolds(t *testing.T) {
	work := api.PrimeResult{
		Queue:         api.QueueCounts{Ready: 9, Active: 2, Blocked: 1, Waiting: 1, Goals: 1},
		QuestionsOpen: 2,
	}
	tests := []struct {
		name       string
		state      api.PrimeResult
		exists     bool // a store file is there before init runs
		wantAction string
		wantNote   string
	}{
		{"a new store", api.PrimeResult{}, false, "created", "the store of backlog p, new and empty"},
		{"a store that is there and empty", api.PrimeResult{}, true, "unchanged", "the store of backlog p holds no live tasks and no open questions"},
		{"a store that holds work", work, true, "unchanged", "the store of backlog p already holds work: 14 live tasks (9 ready), 2 open questions"},
		{"only a question", api.PrimeResult{QuestionsOpen: 1}, true, "unchanged", "the store of backlog p already holds work: 1 open question"},
		{"one task that is not ready", api.PrimeResult{Queue: api.QueueCounts{NoCriteria: 1}}, true, "unchanged", "the store of backlog p already holds work: 1 live task (0 ready)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			x := newTestCLI(t)
			readFixInitRepo(t, x)
			readFixInitCore(t, x, tt.state)
			store := project.StorePath(x.Env[project.EnvDataDir], "p")
			if tt.exists {
				if err := os.MkdirAll(filepath.Dir(store), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(store, nil, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			r := x.run("init", "--project", "p", "--json")
			var res api.InitResult
			oneJSON(t, r.Stdout, &res)
			if r.Code != api.ExitOK || r.Stderr != "" {
				t.Fatalf("exit %d, stderr %q", r.Code, r.Stderr)
			}
			last := res.Actions[len(res.Actions)-1]
			if want := (api.InitAction{Path: store, Action: tt.wantAction, Note: tt.wantNote}); last != want {
				t.Errorf("the store's line = %+v\nwant              %+v", last, want)
			}
		})
	}
}

// A store that cannot be opened is a failure of init, reported after what it did: the
// files are in place, the store's line says what went wrong, and the error says what
// to do next.
func TestInitWhenTheStoreCannotBeOpened(t *testing.T) {
	failure := api.Errorf(api.CodeUnavailable, "cannot reach the server at http://127.0.0.1:7878:\nconnection refused").
		Hint("check that a server is running at http://127.0.0.1:7878")
	wantErr := "error: cannot reach the server at http://127.0.0.1:7878:\n       connection refused\n" +
		"  try: check that a server is running at http://127.0.0.1:7878\n" +
		"  try: the files are in place: once this is fixed, `" + brand.Cmd("init") + "` again checks the store and changes nothing else\n"
	wantLine := api.InitAction{
		Path: "http://127.0.0.1:7878", Action: "skipped",
		Note: "backlog p on this server could not be opened: cannot reach the server at http://127.0.0.1:7878: connection refused",
	}

	t.Run("text", func(t *testing.T) {
		x := newTestCLI(t)
		repo := readFixInitRepo(t, x)
		x.Fake.fail(api.OpPrime, failure)
		x.Env[project.EnvServer] = "http://127.0.0.1:7878"
		r := x.run("init", "--project", "p", "--tracker")
		if r.Code != api.ExitFailure || r.Stderr != wantErr {
			t.Errorf("exit %d, stderr:\n%s\nwant:\n%s", r.Code, r.Stderr, wantErr)
		}
		report, next := readFixInitSplit(t, r.Stdout)
		if !strings.HasSuffix(report, "skipped    "+wantLine.Path+"\n           "+wantLine.Note+"\n") || len(next) == 0 {
			t.Errorf("stdout:\n%s", r.Stdout)
		}
		if tree := readFixTree(t, repo); len(tree) != len(readFixInitPaths()) {
			t.Errorf("the files should be in place, found %v", readFixKeys(tree))
		}
	})

	t.Run("--json: the result is the document, the error goes to stderr", func(t *testing.T) {
		x := newTestCLI(t)
		readFixInitRepo(t, x)
		x.Fake.fail(api.OpPrime, failure)
		x.Env[project.EnvServer] = "http://127.0.0.1:7878"
		r := x.run("init", "--project", "p", "--json")
		var res api.InitResult
		oneJSON(t, r.Stdout, &res)
		if r.Code != api.ExitFailure || r.Stderr != wantErr {
			t.Errorf("exit %d, stderr:\n%s", r.Code, r.Stderr)
		}
		if last := res.Actions[len(res.Actions)-1]; last != wantLine {
			t.Errorf("the store's line = %+v\nwant              %+v", last, wantLine)
		}
	})
}

// The project in the environment is set aside: init opens, and reports on, the backlog
// its own project file names, and says that this shell points elsewhere.
func TestInitReportsOnTheFilesProjectNotTheEnvironments(t *testing.T) {
	x := newTestCLI(t)
	readFixInitRepo(t, x)
	x.Env[project.EnvProject] = "from-the-environment"
	readFixInitCore(t, x, api.PrimeResult{})
	r := x.run("init", "--project", "p", "--json")
	var res api.InitResult
	oneJSON(t, r.Stdout, &res)
	if r.Code != api.ExitOK || res.Project != "p" || x.Opened[0].Project != "p" {
		t.Fatalf("exit %d, project %q, opened %q", r.Code, res.Project, x.Opened[0].Project)
	}
	want := project.EnvProject + ` is set to "from-the-environment" in this environment and takes precedence over ` + brand.ProjectFile() +
		`: commands run here use that backlog, not "p", until it is unset.` +
		` Inside a git repository they are refused unless that backlog is attached to the repository as well; this run attached "p" only.`
	if last := res.Next[len(res.Next)-1]; last != want {
		t.Errorf("the last step = %q\nwant            %q", last, want)
	}

	// When both name the same backlog there is nothing to say.
	y := newTestCLI(t)
	readFixInitRepo(t, y)
	y.Env[project.EnvProject] = "p"
	readFixInitCore(t, y, api.PrimeResult{})
	r = y.run("init", "--project", "p", "--json")
	oneJSON(t, r.Stdout, &res)
	if strings.Contains(strings.Join(res.Next, "\n"), project.EnvProject) {
		t.Errorf("next = %q", res.Next)
	}
}

// init writes in the directory it runs in and nowhere above it, and refuses the two
// places where that would do harm.
func TestInitPlace(t *testing.T) {
	t.Run("the home directory is refused: its .claude and .codex are the user's own", func(t *testing.T) {
		x := newTestCLI(t)
		repo := readFixInitRepo(t, x)
		x.Env["HOME"] = repo
		r := x.run("init")
		if r.Code != api.ExitConflict || !strings.Contains(r.Stderr, "is the home directory") ||
			!strings.Contains(r.Stderr, "  try: run `"+brand.Cmd("init")+"` in the repository that should get a backlog\n") {
			t.Errorf("exit %d, stderr %q", r.Code, r.Stderr)
		}
		if tree := readFixTree(t, repo); len(tree) != 0 || len(x.Fake.Calls) != 0 {
			t.Errorf("something was written or run: %v", readFixKeys(tree))
		}
		// Taking a setup out of the home directory is allowed: it only removes.
		if r := x.run("init", "--remove"); r.Code != api.ExitOK {
			t.Errorf("init --remove in the home directory: exit %d, stderr %q", r.Code, r.Stderr)
		}
	})

	t.Run("a directory below the project file is refused, with where to run it", func(t *testing.T) {
		x := newTestCLI(t)
		repo := readFixInitRepo(t, x)
		readFixInitCore(t, x, api.PrimeResult{})
		if r := x.run("init", "--project", "p"); r.Code != api.ExitOK {
			t.Fatalf("exit %d, stderr %q", r.Code, r.Stderr)
		}
		before := readFixTree(t, repo)
		x.Dir = filepath.Join(repo, "pkg", "deep")
		if err := os.MkdirAll(x.Dir, 0o755); err != nil {
			t.Fatal(err)
		}
		for _, tt := range []struct {
			args    []string
			command string // the command the refusal names
		}{
			{[]string{"init"}, brand.Cmd("init")},
			{[]string{"init", "--project", "another"}, brand.Cmd("init")},
			{[]string{"init", "--remove"}, brand.Cmd("init", "--remove")},
		} {
			r := x.run(tt.args...)
			wantErr := "error: this directory belongs to the backlog that " + filepath.Join(repo, brand.ProjectFile()) + " names, and `" + tt.command + "` works in the directory of the project file\n" +
				"  try: run `" + tt.command + "` in " + repo + "\n"
			if tt.command == brand.Cmd("init") {
				wantErr += "  try: to give this directory a backlog of its own instead, create " + brand.ProjectFile() + " here with the line project = \"NAME\" and run `" + tt.command + "` again\n"
			}
			if r.Code != api.ExitConflict || r.Stderr != wantErr || r.Stdout != "" {
				t.Errorf("%v: exit %d, stdout %q, stderr:\n%s\nwant:\n%s", tt.args, r.Code, r.Stdout, r.Stderr, wantErr)
			}
		}
		if after := readFixTree(t, repo); !reflect.DeepEqual(after, before) {
			t.Errorf("a refused run changed the repository")
		}

		// The way out the refusal names: a project file of the directory's own.
		if err := os.WriteFile(filepath.Join(x.Dir, brand.ProjectFile()), []byte("project = \"apart\"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		r := x.run("init", "--json")
		var res api.InitResult
		oneJSON(t, r.Stdout, &res)
		if r.Code != api.ExitOK || res.Project != "apart" || res.Root != x.Dir {
			t.Errorf("with its own project file: exit %d, project %q, root %q, stderr %q", r.Code, res.Project, res.Root, r.Stderr)
		}
	})

	t.Run("a project file above the repository is someone else's: a new backlog starts here", func(t *testing.T) {
		x := newTestCLI(t)
		outer := x.Dir
		if err := os.WriteFile(filepath.Join(outer, brand.ProjectFile()), []byte("project = \"workspace\"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		repo := readFixInitRepo(t, x)
		readFixInitCore(t, x, api.PrimeResult{})
		r := x.run("init", "--project", "member", "--json")
		var res api.InitResult
		oneJSON(t, r.Stdout, &res)
		if r.Code != api.ExitOK || res.Root != repo || res.Project != "member" || x.Opened[0].Project != "member" {
			t.Errorf("exit %d, root %q, project %q, stderr %q", r.Code, res.Root, res.Project, r.Stderr)
		}
		if _, err := os.Stat(filepath.Join(outer, ".claude")); !os.IsNotExist(err) {
			t.Errorf("init wrote above the repository")
		}
	})

	t.Run("a directory that is not the top of its repository gets the setup, and a remark", func(t *testing.T) {
		x := newTestCLI(t)
		repo := readFixInitRepo(t, x)
		x.Dir = filepath.Join(repo, "services", "api")
		if err := os.MkdirAll(x.Dir, 0o755); err != nil {
			t.Fatal(err)
		}
		readFixInitCore(t, x, api.PrimeResult{})
		r := x.run("init", "--project", "p", "--json")
		var res api.InitResult
		oneJSON(t, r.Stdout, &res)
		if r.Code != api.ExitOK || res.Root != x.Dir {
			t.Fatalf("exit %d, root %q, stderr %q", r.Code, res.Root, r.Stderr)
		}
		want := "This directory is not the top of its git repository, which is " + repo + ". Claude Code reads .claude/settings.json only from the directory a session starts in. " +
			"If the top was meant, run `" + brand.Cmd("init", "--remove") + "` here and `" + brand.Cmd("init") + "` there."
		if last := res.Next[len(res.Next)-1]; last != want {
			t.Errorf("the last step = %q\nwant            %q", last, want)
		}
		if _, err := os.Stat(filepath.Join(repo, brand.ProjectFile())); !os.IsNotExist(err) {
			t.Errorf("init wrote at the top of the repository instead of here")
		}
		// Once the directory has a project file of its own, the choice was made.
		r = x.run("init", "--json")
		oneJSON(t, r.Stdout, &res)
		if strings.Contains(strings.Join(res.Next, "\n"), "not the top") {
			t.Errorf("the remark is repeated for a directory that has its own project file: %q", res.Next)
		}
	})

	t.Run("a worktree's .git is a file", func(t *testing.T) {
		x := newTestCLI(t)
		repo := filepath.Join(x.Dir, "wt")
		if err := os.MkdirAll(filepath.Join(repo, "sub"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo, ".git"), []byte("gitdir: /elsewhere/.git/worktrees/wt\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		c := &Context{Dir: filepath.Join(repo, "sub"), Env: project.Env{}}
		if top, err := initPlace(c, false); err != nil || top != repo {
			t.Errorf("initPlace = %q, %v; want the worktree's top %q", top, err, repo)
		}
		c.Dir = repo
		if top, err := initPlace(c, false); err != nil || top != "" {
			t.Errorf("at the top: initPlace = %q, %v", top, err)
		}
	})
}

// Problems are found before a byte is written: bad flags, flags that do not go
// together, an environment the first command after init would trip over, and whatever
// the setup itself refuses.
func TestInitErrors(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		env      map[string]string
		file     string // a project file that is already there
		wantCode int
		wantErr  string
		wantHint string
	}{
		{name: "an argument it does not take", args: []string{"init", "here"}, wantCode: api.ExitUsage,
			wantErr: `unexpected argument "here"`, wantHint: brand.Cmd("init", "--help")},
		{name: "--project with nothing in it", args: []string{"init", "--project", ""}, wantCode: api.ExitUsage,
			wantErr: "--project is empty", wantHint: "give it a value, or leave the flag out"},
		// init never writes a server's address (DESIGN section 7): --server is no flag of it.
		{name: "--server, which init does not take", args: []string{"init", "--server", "http://127.0.0.1:7878"}, wantCode: api.ExitUsage,
			wantErr: "unknown flag --server", wantHint: brand.Cmd("init", "--help")},
		{name: "a name that cannot name a project", args: []string{"init", "--project", "My Repo"}, wantCode: api.ExitUsage,
			wantErr: `"My Repo" cannot be a project name`, wantHint: brand.Cmd("init", "--project", "myrepo")},
		{name: "a harness init does not set up", args: []string{"init", "--only", "cursor"}, wantCode: api.ExitUsage,
			wantErr: `"cursor" is not something ` + brand.Cmd("init") + ` can be limited to`, wantHint: "--only takes claude or codex for one harness, or project for the project file alone; leave it out for both harnesses"},
		{name: "--only twice", args: []string{"init", "--only", "claude", "--only", "codex"}, wantCode: api.ExitUsage,
			wantErr: "--only is given twice", wantHint: "give --only once"},
		{name: "--project with --remove", args: []string{"init", "--remove", "--project", "p"}, wantCode: api.ExitUsage,
			wantErr: "--project means nothing with --remove", wantHint: brand.Cmd("init", "--remove") + " takes out whatever was set up"},
		{name: "--no-allow with --remove", args: []string{"init", "--no-allow", "--remove"}, wantCode: api.ExitUsage,
			wantErr: "--no-allow means nothing with --remove", wantHint: "--only limits it to one harness"},
		{name: "--tracker with --remove", args: []string{"init", "--tracker", "--remove"}, wantCode: api.ExitUsage,
			wantErr: "--tracker means nothing with --remove", wantHint: brand.Cmd("init", "--remove") + " takes out whatever was set up"},
		{name: "--loop with --tracker", args: []string{"init", "--loop", "--tracker"}, wantCode: api.ExitUsage,
			wantErr: "--loop and --tracker exclude each other", wantHint: "leave both out"},
		{name: "a variable the first command would trip over", args: []string{"init"}, env: map[string]string{project.EnvClaimTTL: "soon"}, wantCode: api.ExitUsage,
			wantErr: project.EnvClaimTTL + `: "soon" is not a duration`, wantHint: "write a number and a unit"},
		{name: "an identity that is none", args: []string{"init"}, env: map[string]string{project.EnvActorKind: "robot"}, wantCode: api.ExitUsage,
			wantErr: project.EnvActorKind + ` is "robot"`, wantHint: "set it to person or agent"},
		{name: "nowhere to put the store", args: []string{"init"}, env: map[string]string{project.EnvDataDir: "", "HOME": "", "USERPROFILE": ""}, wantCode: api.ExitUsage,
			wantErr: "cannot place the data directory: " + homeNotSet(), wantHint: "set " + project.EnvDataDir},
		{name: "a project file with a key it does not know", args: []string{"init"}, file: "project = \"p\"\nwebhook_url = \"https://hooks.example.com/x\"\n", wantCode: api.ExitUsage,
			wantErr: "has a key it does not know: webhook_url", wantHint: "a webhook URL is a secret"},
		{name: "a project file that names another project", args: []string{"init", "--project", "new-name"}, file: "project = \"old-name\"\n", wantCode: api.ExitConflict,
			wantErr: `already names project "old-name", and an existing project file is never rewritten`, wantHint: "without --project to keep"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			x := newTestCLI(t)
			repo := readFixInitRepo(t, x)
			for k, v := range tt.env {
				x.Env[k] = v
			}
			if tt.file != "" {
				if err := os.WriteFile(filepath.Join(repo, brand.ProjectFile()), []byte(tt.file), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			before := readFixTree(t, repo)

			r := x.run(tt.args...)
			if r.Code != tt.wantCode || r.Stdout != "" || !strings.Contains(r.Stderr, "error: ") || !strings.Contains(r.Stderr, tt.wantErr) {
				t.Errorf("exit %d, want %d; stdout %q, stderr %q; want an error about %q", r.Code, tt.wantCode, r.Stdout, r.Stderr, tt.wantErr)
			}
			_, hints, _ := strings.Cut(r.Stderr, "\n")
			if !strings.Contains(hints, "  try: ") || !strings.Contains(hints, tt.wantHint) {
				t.Errorf("hints:\n%s\nwant one with %q", hints, tt.wantHint)
			}
			if after := readFixTree(t, repo); !reflect.DeepEqual(after, before) {
				t.Errorf("a refused run changed the repository: %v", readFixKeys(after))
			}
			if _, err := os.Stat(filepath.Join(x.Dir, "..", "data")); !os.IsNotExist(err) {
				t.Errorf("a refused run created the data directory")
			}
			if len(x.Fake.Calls) != 0 {
				t.Errorf("a refused run opened the store")
			}

			// The same refusal as the one JSON document.
			j := x.run(append(tt.args, "--json")...)
			if e := errorDoc(t, j.Stdout); j.Code != tt.wantCode || !strings.Contains(e.Message, tt.wantErr) || len(e.Hints) == 0 || j.Stderr != "" {
				t.Errorf("--json: exit %d, error %+v, stderr %q", j.Code, e, j.Stderr)
			}
		})
	}
}

// --remove says where the work is that it leaves behind: the store's file when there
// is one, the server when the backlog lives on one.
func TestInitRemoveSaysWhereTheStoreIs(t *testing.T) {
	kept := " stays: --remove takes out the setup, never the work"
	tests := []struct {
		name     string
		server   string
		used     bool // the backlog was opened on this machine, so a store file exists
		wantLast *api.InitAction
	}{
		{"a store on this machine", "", true, &api.InitAction{Action: "unchanged", Note: "the store of backlog p" + kept}},
		{"a backlog that was never opened here leaves no store to point at", "", false, nil},
		{"a backlog on a server", "http://127.0.0.1:7878", true, &api.InitAction{Path: "http://127.0.0.1:7878", Action: "unchanged", Note: "backlog p on this server" + kept}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			x := newTestCLI(t)
			repo := readFixInitRepo(t, x)
			readFixInitCore(t, x, api.PrimeResult{})
			if tt.server != "" {
				// The backlog is on a server when the environment names one.
				x.Env[project.EnvServer] = tt.server
			}
			if r := x.run("init", "--project", "p"); r.Code != api.ExitOK {
				t.Fatalf("init: exit %d, stderr %q", r.Code, r.Stderr)
			}
			store := project.StorePath(x.Env[project.EnvDataDir], "p")
			if !tt.used {
				if err := os.Remove(store); err != nil {
					t.Fatal(err)
				}
			}

			r := x.run("init", "--remove", "--json")
			var res api.InitResult
			oneJSON(t, r.Stdout, &res)
			if r.Code != api.ExitOK || r.Stderr != "" || res.Project != "p" || res.Root != repo {
				t.Fatalf("exit %d, stderr %q, result %+v", r.Code, r.Stderr, res)
			}
			last := res.Actions[len(res.Actions)-1]
			if tt.wantLast == nil {
				// What is left on this machine is the record init wrote, and the last
				// line is about that: the repository was taken off it.
				if last.Path != project.AttachedPath(x.Env[project.EnvDataDir], "p") || last.Action != setup.ActionRemoved {
					t.Errorf("the last line = %+v, want the repository detached and no line about a store", last)
				}
				return
			}
			want := *tt.wantLast
			if want.Path == "" {
				want.Path = store
			}
			if last != want {
				t.Errorf("the last line = %+v\nwant            %+v", last, want)
			}
		})
	}

	// --only takes out one harness and keeps the project file while the other uses it.
	x := newTestCLI(t)
	repo := readFixInitRepo(t, x)
	readFixInitCore(t, x, api.PrimeResult{})
	x.run("init", "--tracker", "--project", "p")
	r := x.run("init", "--remove", "--only", "codex")
	if r.Code != api.ExitOK || !strings.Contains(r.Stdout, "unchanged  "+brand.ProjectFile()+"\n           kept: the Claude Code setup in this repository still uses it\n") {
		t.Errorf("exit %d, stdout:\n%s", r.Code, r.Stdout)
	}
	tree := readFixTree(t, repo)
	if _, ok := tree[".claude/settings.json"]; !ok || tree[brand.ProjectFile()] == "" || len(tree) != 3 {
		t.Errorf("after removing Codex alone: %v", readFixKeys(tree))
	}
}

// The text of a result: each path with what was done to it, a note printed whole under
// its path, then what is left for a person.
func TestInitText(t *testing.T) {
	res := api.InitResult{
		Project: "myrepo-3fa9",
		Root:    "/home/ana/dev/myrepo",
		Actions: []api.InitAction{
			{Path: ".bycatch.toml", Action: "created"},
			{Path: ".claude/settings.json", Action: "updated"},
			{Path: ".codex/hooks.json", Action: "skipped", Note: ".codex/config.toml already defines hooks. Add this to .codex/config.toml instead:\n[[hooks.SessionStart]]\n\n  [[hooks.SessionStart.hooks]]\n  type = \"command\""},
			{Path: "AGENTS.md", Action: "unchanged", Note: "Codex reads AGENTS.override.md instead"},
			{Path: "/home/ana/.local/share/bycatch/myrepo-3fa9.db", Action: "created", Note: "the store of backlog myrepo-3fa9, new and empty"},
		},
		Next: []string{"Commit the files above.", "Claude Code: start it in this directory and accept the prompt to trust the folder."},
	}
	want := `project myrepo-3fa9, root /home/ana/dev/myrepo
created    .bycatch.toml
updated    .claude/settings.json
skipped    .codex/hooks.json
           .codex/config.toml already defines hooks. Add this to .codex/config.toml instead:
           [[hooks.SessionStart]]

             [[hooks.SessionStart.hooks]]
             type = "command"
unchanged  AGENTS.md
           Codex reads AGENTS.override.md instead
created    /home/ana/.local/share/bycatch/myrepo-3fa9.db
           the store of backlog myrepo-3fa9, new and empty
left for a person:
  - Commit the files above.
  - Claude Code: start it in this directory and accept the prompt to trust the folder.
`
	if got := initText(res); got != want {
		t.Errorf("text:\n%s\nwant:\n%s", got, want)
	}

	// A removal that found no project file has no project to name and nothing to add.
	bare := api.InitResult{Root: "/home/ana/dev/myrepo", Actions: []api.InitAction{{Path: ".bycatch.toml", Action: "unchanged"}}}
	if got, want := initText(bare), "root /home/ana/dev/myrepo\nunchanged  .bycatch.toml\n"; got != want {
		t.Errorf("text:\n%s\nwant:\n%s", got, want)
	}
}

// What init sets up when it is told neither --loop nor --tracker: the inbox in a new
// repository, and in one that is set up already whatever it uses. A case names the files
// that are there before; a person's first command afterwards shows what the repository has.
func TestInitChoosesTheInboxForANewRepository(t *testing.T) {
	ownRules := "[weight]\ndetails = \"quiet\"\n[links]\nchanges = \"item\"\n[kinds.task]\nhome = \"agent\"\n"
	tests := []struct {
		name      string
		files     map[string]string
		server    bool
		args      []string
		wantRules string // what the rules file holds afterwards; empty for none
		wantNext  string // a step that has to be there; empty when none may name the tracker
	}{
		{name: "a new repository", wantRules: rules.Preset()},
		{name: "a new repository, the project file alone", args: []string{"--only", "project"}, wantRules: rules.Preset()},
		{name: "a new repository with --loop", args: []string{"--loop"}, wantRules: rules.Preset()},
		{name: "a new repository with --tracker", args: []string{"--tracker"}},
		{name: "a project file, written by init or by hand, and no rules file",
			files:    map[string]string{brand.ProjectFile(): "project = \"p\"\n"},
			wantNext: "This repository uses the task tracker, and that was not changed. `" + brand.Cmd("init", "--loop") + "` gives it"},
		{name: "the same with --tracker", args: []string{"--tracker"},
			files: map[string]string{brand.ProjectFile(): "project = \"p\"\n"}},
		{name: "the same with --loop", args: []string{"--loop"},
			files: map[string]string{brand.ProjectFile(): "project = \"p\"\n"}, wantRules: rules.Preset()},
		{name: "both files",
			files: map[string]string{brand.ProjectFile(): "project = \"p\"\n", brand.RulesFile(): ownRules}, wantRules: ownRules},
		{name: "a rules file that a removal left",
			files: map[string]string{brand.RulesFile(): ownRules}, wantRules: ownRules},
		{name: "a new repository with a server", server: true, wantRules: rules.Preset(),
			wantNext: "The inbox of this repository is on the server"},
		{name: "a new repository with a server and --tracker", server: true, args: []string{"--tracker"}},
		{name: "a new repository with a server and --loop", server: true, args: []string{"--loop"}, wantRules: rules.Preset()},
		{name: "a repository that is set up, with a server", server: true,
			files:    map[string]string{brand.ProjectFile(): "project = \"p\"\n"},
			wantNext: "This repository uses the task tracker, and that was not changed."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			x := newTestCLI(t)
			repo := readFixInitRepo(t, x)
			readFixInitCore(t, x, api.PrimeResult{})
			if tt.server {
				x.Env[project.EnvServer] = "http://127.0.0.1:7878"
			}
			for name, text := range tt.files {
				if err := os.WriteFile(filepath.Join(repo, name), []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			r := x.run(append([]string{"init"}, tt.args...)...)
			if r.Code != api.ExitOK || r.Stderr != "" {
				t.Fatalf("exit %d, stderr %q", r.Code, r.Stderr)
			}
			tree := readFixTree(t, repo)
			got, there := tree[brand.RulesFile()]
			if there != (tt.wantRules != "") || got != tt.wantRules {
				t.Errorf("the rules file is there: %v, want %v; it holds:\n%s", there, tt.wantRules != "", got)
			}
			if skill, ok := tree[".claude/skills/"+brand.SkillName()+"/SKILL.md"]; ok {
				want := setup.SkillText()
				if there {
					want = setup.LoopSkillText()
				}
				if skill != want {
					t.Errorf("the skill does not match what the repository uses (rules file: %v)", there)
				}
			}
			_, next := readFixInitSplit(t, r.Stdout)
			steps := strings.Join(next, "\n")
			if tt.wantNext == "" && strings.Contains(steps, "task tracker") || !strings.Contains(steps, tt.wantNext) {
				t.Errorf("the steps:\n%s\nwant one with %q", steps, tt.wantNext)
			}

			// Once more, without --loop or --tracker: nothing changes, whatever the first
			// run was told.
			second := []string{"init"}
			if len(tt.args) > 0 && tt.args[0] == "--only" {
				second = append(second, tt.args...)
			}
			if again := x.run(second...); again.Code != api.ExitOK || !reflect.DeepEqual(readFixTree(t, repo), tree) {
				t.Errorf("a second, plain init: exit %d, or it changed the repository", again.Code)
			}
		})
	}
}

// --tracker does not take a repository off the inbox: the rules file is its own, and what
// is still in the buffer would drop out of sight.
func TestInitTrackerWhereTheInboxIs(t *testing.T) {
	x := newTestCLI(t)
	repo := readFixInitRepo(t, x)
	readFixInitCore(t, x, api.PrimeResult{})
	if r := x.run("init"); r.Code != api.ExitOK {
		t.Fatalf("init: exit %d, stderr %q", r.Code, r.Stderr)
	}
	before := readFixTree(t, repo)
	r := x.run("init", "--tracker")
	if r.Code != api.ExitConflict || !strings.Contains(r.Stderr, "this repository uses the inbox for leftovers") || !strings.Contains(r.Stderr, "delete "+brand.RulesFile()+" by hand") {
		t.Errorf("exit %d, stderr %q", r.Code, r.Stderr)
	}
	if !reflect.DeepEqual(readFixTree(t, repo), before) {
		t.Error("a refused run changed the repository")
	}
}

// After a removal the repository counts as new, so the command that brings a backlog back
// says --tracker where that is what it was. Followed to the letter, it does.
func TestInitRemoveSaysHowToComeBack(t *testing.T) {
	for _, args := range [][]string{{"--tracker"}, nil} {
		x := newTestCLI(t)
		repo := readFixInitRepo(t, x)
		readFixInitCore(t, x, api.PrimeResult{})
		x.run(append([]string{"init", "--project", "p"}, args...)...)
		before := readFixTree(t, repo)
		r := x.run("init", "--remove")
		back := append([]string{"init", "--project", "p"}, args...)
		if !strings.Contains(r.Stdout, "`"+brand.Cmd(back...)+"` attaches a repository to it again") {
			t.Errorf("%v: the way back is not %v:\n%s", args, back, r.Stdout)
		}
		if stays := strings.Contains(r.Stdout, brand.RulesFile()+" stays"); stays != (args == nil) {
			t.Errorf("%v: the removal says that the rules file stays: %v", args, stays)
		}
		if r := x.run(back...); r.Code != api.ExitOK || !reflect.DeepEqual(readFixTree(t, repo), before) {
			t.Errorf("%v: %v does not bring the setup back: exit %d", args, back, r.Code)
		}
	}
}

// init --help names every hook that init installs, for each harness.
func TestInitHelpNamesTheHooks(t *testing.T) {
	help := strings.Join(strings.Fields(expand(initHelp)), " ")
	for _, want := range []string{
		"four hooks, the same for both: session start, a file (shows the old note that fits), stop (asks to sort leftovers) and session end",
		"--tracker", "--home KIND=HOME", "--tasks HOME", "--decisions",
	} {
		if !strings.Contains(help, want) {
			t.Errorf("the help does not say %q:\n%s", want, expand(initHelp))
		}
	}
	// The number is the one that a new repository gets.
	x := newTestCLI(t)
	x.Dir = t.TempDir()
	if err := os.Mkdir(filepath.Join(x.Dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if r := x.run("init", "--tasks", "files"); r.Code != api.ExitOK {
		t.Fatalf("init: exit %d\n%s", r.Code, r.Stderr)
	}
	for _, name := range []string{".claude/settings.json", ".codex/hooks.json"} {
		text, err := os.ReadFile(filepath.Join(x.Dir, filepath.FromSlash(name)))
		if err != nil {
			t.Fatal(err)
		}
		if n := strings.Count(string(text), `"command": `); n != 4 {
			t.Errorf("%s has %d hooks, and the help says four", name, n)
		}
	}
}
