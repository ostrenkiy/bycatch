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

// The one question is where it works, and what will be changed stands above it. Where tasks go waits for
// the first one. What comes back fits on one screen of 24 lines and 80 columns.
func TestSetupAsksOneQuestion(t *testing.T) {
	for _, tt := range []struct{ name, typed, want string }{
		{"Enter", "\n", "only in projects"},
		{"no answer", "", "only in projects"},
		{"everywhere, after a slip", "yes\n2.\n", "Every Git repository on it has an inbox"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			x, home := newSetupCLI(t)
			x.Stdin, x.OnPath = tt.typed, true
			r := x.run("setup")
			if r.Code != 0 {
				t.Fatalf("exit %d\n%s", r.Code, r.Stderr)
			}
			if n := strings.Count(r.Stderr, "?"); n != 1 || !strings.Contains(r.Stderr, "Where should") {
				t.Errorf("%d questions:\n%s", n, r.Stderr)
			}
			if will, asks := strings.Index(r.Stderr, "will add its hooks"), strings.Index(r.Stderr, "Where should"); will < 0 || asks < will {
				t.Errorf("what is changed does not come first:\n%s", r.Stderr)
			}
			if !strings.Contains(r.Stdout, tt.want) || !strings.Contains(r.Stdout, "you are asked when the first one comes up") {
				t.Errorf("want %q:\n%s", tt.want, r.Stdout)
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

// Where tasks go is asked with the first one, and one answer can hold for every project.
func TestTheFirstTaskAsksWhereTasksGo(t *testing.T) {
	x, home := newSetupCLI(t)
	x.Interactive, x.Host.Terminal = false, false
	sortOK(t, x, "setup")
	places := []string{filepath.Join(home, "app"), filepath.Join(home, "blog")}
	for _, dir := range places {
		if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
			t.Fatal(err)
		}
		x.Dir = dir
		sortOK(t, x, "setup", "--here")
	}
	sortOK(t, x, "add", "Fix the login", "--why", "it fails", "--kind", "task")
	out := sortOK(t, x, "sort", "B-1", "--send", "--owner", "ana", "--done-when", "50 runs pass")
	for _, want := range []string{brand.Cmd("setup", "--here", "--tasks", "HOME") + "\n", "all their projects", ": " + brand.Cmd("setup", "--tasks", "HOME") + "\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q:\n%s", want, out)
		}
	}
	sortOK(t, x, "setup", "--tasks", "Linear, team Web")
	for _, dir := range places {
		x.Dir = dir
		if out := sortOK(t, x, "homes"); !strings.Contains(out, "Linear, team Web") {
			t.Errorf("%s:\n%s", dir, out)
		}
	}
}

// An agent runs it as well. It is asked nothing, waits for nothing, and is told what to ask.
func TestSetupByAnAgent(t *testing.T) {
	x, _ := newSetupCLI(t)
	x.Interactive, x.Host.Terminal = false, false
	r := x.run("setup")
	if r.Code != 0 || r.Stderr != "" || strings.Contains(r.Stdout, "where tasks and ideas go") ||
		!strings.Contains(r.Stdout, "Ask the person for the projects") {
		t.Errorf("exit %d\n%s%s", r.Code, r.Stdout, r.Stderr)
	}
	if r := x.run("setup", "--tasks", "Linear, team Web"); r.Code != 0 || strings.Contains(r.Stdout, "Ask the person where") || !strings.Contains(r.Stdout, "after a person's yes") {
		t.Errorf("with an answer: exit %d\n%s%s", r.Code, r.Stdout, r.Stderr)
	} else if strings.Contains(r.Stdout, brand.Title+" homes") {
		t.Errorf("it names the test of homes, which is gone:\n%s", r.Stdout)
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
