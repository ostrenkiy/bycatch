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

// newSetupCLI is a person at the terminal of a computer with both harnesses and nothing of ours.
func newSetupCLI(t *testing.T) (x *testCLI, home string) {
	t.Helper()
	x = newTestCLI(t)
	home = x.Env["HOME"]
	x.Env = project.Env{"HOME": home, project.EnvDataDir: x.Env[project.EnvDataDir]}
	x.Interactive, x.Host.Terminal = true, true
	for _, dir := range []string{".claude", ".codex"} {
		if err := os.MkdirAll(filepath.Join(home, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return x, home
}

// The install line ends here on a computer without an agent, and the program is on no PATH then.
func TestSetupWithoutAnAgentNamesACommandThatWorks(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	x, home := newSetupCLI(t)
	for _, dir := range []string{".claude", ".codex"} {
		if err := os.Remove(filepath.Join(home, dir)); err != nil {
			t.Fatal(err)
		}
	}
	if r := x.run("setup"); r.Code != api.ExitNotFound || !strings.Contains(r.Stderr, exe) {
		t.Errorf("exit %d, want the path of the program:\n%s%s", r.Code, r.Stdout, r.Stderr)
	}
}

// The question, the answers people type, and where things then go. What comes back fits on one
// screen of 24 lines and 80 columns.
func TestSetupAsksOneQuestion(t *testing.T) {
	const undecided = "task, idea, decision, fact"
	for _, tt := range []struct {
		name, typed string
		want, not   string
	}{
		{"Enter", "\n", undecided, ""},
		{"the first", "1\n", undecided, ""},
		{"no answer", "", undecided, ""},
		{"the issues of each project", "2\n", "task, idea      GitHub Issues of each repository", undecided},
		{"files", "3\n", "a file of its own in docs/tasks/", undecided},
		{"a tool", "Linear, team Web\n", "Linear, team Web", undecided},
		{"a slip first", "yes\n9\n2.\n", "task, idea      GitHub Issues of each repository", undecided},
	} {
		t.Run(tt.name, func(t *testing.T) {
			x, home := newSetupCLI(t)
			x.Stdin, x.OnPath = tt.typed, true
			r := x.run("setup")
			if r.Code != 0 {
				t.Fatalf("exit %d\n%s", r.Code, r.Stderr)
			}
			if n := strings.Count(r.Stderr, "First: "); n != 1 {
				t.Errorf("%d questions:\n%s", n, r.Stderr)
			}
			if !strings.Contains(r.Stdout, tt.want) || tt.not != "" && strings.Contains(r.Stdout, tt.not) {
				t.Errorf("want %q and not %q:\n%s", tt.want, tt.not, r.Stdout)
			}
			if !strings.Contains(strings.Join(strings.Fields(r.Stdout), " "), "Look back at my old sessions with Bycatch") {
				t.Errorf("nothing says that there is a look back:\n%s", r.Stdout)
			}
			if n := strings.Count(strings.TrimSpace(r.Stdout), "\n") + 1; n > 24 {
				t.Errorf("%d lines:\n%s", n, r.Stdout)
			}
			for _, line := range strings.Split(strings.ReplaceAll(r.Stdout+r.Stderr, x.Env[project.EnvDataDir], "~/data"), "\n") {
				// A path that is long by itself stays in one piece, on a line of its own.
				if len(line) > 86 && len(strings.Fields(line)) > 1 {
					t.Errorf("%d columns: %s", len(line), line)
				}
			}
			if _, err := os.Stat(filepath.Join(home, ".claude", "settings.json")); err != nil {
				t.Error(err)
			}
		})
	}
}

// An agent runs it as well. It is asked nothing, waits for nothing, and is told what to ask.
func TestSetupByAnAgent(t *testing.T) {
	x, _ := newSetupCLI(t)
	x.Interactive, x.Host.Terminal = false, false
	r := x.run("setup")
	if r.Code != 0 || r.Stderr != "" || !strings.Contains(r.Stdout, "Ask the person where tasks and ideas go") ||
		!strings.Contains(r.Stdout, "Ask the person for the projects") {
		t.Errorf("exit %d\n%s%s", r.Code, r.Stdout, r.Stderr)
	}
	if r := x.run("setup", "--tasks", "Linear, team Web"); r.Code != 0 || strings.Contains(r.Stdout, "Ask the person where") || !strings.Contains(r.Stdout, "after a person's yes") {
		t.Errorf("with an answer: exit %d\n%s%s", r.Code, r.Stdout, r.Stderr)
	}
	r = x.run("setup", "--remove", "--keep-program")
	if r.Code != 0 || !strings.Contains(r.Stdout, "is taken out of your settings") {
		t.Errorf("--remove: exit %d\n%s%s", r.Code, r.Stdout, r.Stderr)
	}
	if _, err := os.Stat(x.Env[project.EnvDataDir]); !os.IsNotExist(err) {
		t.Errorf("the empty data directory is still there: %v", err)
	}
	if r := x.run("setup", "--remove", "--keep-program"); r.Code != 0 || !strings.Contains(r.Stdout, "nothing had to be taken out") {
		t.Errorf("--remove again: exit %d\n%s%s", r.Code, r.Stdout, r.Stderr)
	}
}

func TestSetupWithoutAnAgent(t *testing.T) {
	x := newTestCLI(t)
	if r := x.run("setup"); r.Code == 0 || !strings.Contains(r.Stderr, "  try: ") {
		t.Errorf("exit %d\n%s%s", r.Code, r.Stdout, r.Stderr)
	}
}
