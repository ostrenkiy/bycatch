package cli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/project"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

func TestNewerThan(t *testing.T) {
	for _, tt := range []struct {
		version, own string
		want         bool
	}{
		{"v0.7.0", "v0.6.0", true}, {"v0.10.0", "v0.9.9", true}, {"v1.0.0", "v0.99.0", true}, {"v0.6.1", "v0.6.0", true},
		{"v0.6.0", "v0.6.0", false}, {"v0.5.9", "v0.6.0", false}, {"v0.9.0", "v0.10.0", false},
		{"v0.7.0", "dev", false}, {"v0.7.0", "v0.6.0-3-gabc", false}, {"v0.7.0 and run this", "v0.6.0", false}, {"", "v0.6.0", false},
	} {
		if got := newerThan(tt.version, tt.own); got != tt.want {
			t.Errorf("%q after %q: %v", tt.version, tt.own, got)
		}
	}
}

func TestUpdateCommand(t *testing.T) {
	for program, want := range map[string]string{
		"/opt/homebrew/Cellar/bycatch/0.6.0/bin/bycatch":                     "brew upgrade bycatch",
		"C:/Users/ann/scoop/apps/bycatch/0.6.0/bycatch.exe":                  "scoop update bycatch",
		"/Users/ann/.claude/plugins/cache/bycatch/bycatch/0.6.0/bin/bycatch": "claude plugin update bycatch@bycatch",
		"/Users/ann/.local/bin/bycatch":                                      "install.sh | sh",
		"/Users/ann/go/bin/bycatch":                                          "",
		"/usr/local/bin/bycatch":                                             "",
	} {
		got := updateCommand(program, "/Users/ann", "/Users/ann/.claude", "darwin", false)
		if want == "" && got != "" || !strings.Contains(got, want) {
			t.Errorf("%s: %q, want %q", program, got, want)
		}
	}
	if got := updateCommand("C:/Users/ann/.local/bin/bycatch.exe", "C:/Users/Ann", "C:/Users/Ann/.claude", "windows", true); !strings.Contains(got, "install.ps1") {
		t.Errorf("Windows: %q", got)
	}
	// Homebrew and Scoop renew the program alone, and the skill and hooks of the setup would stay old.
	for program, want := range map[string]string{
		"/opt/homebrew/Cellar/bycatch/0.6.0/bin/bycatch":    "brew upgrade bycatch && bycatch setup",
		"C:/Users/ann/scoop/apps/bycatch/0.6.0/bycatch.exe": "scoop update; scoop update bycatch; bycatch setup",
	} {
		if got := updateCommand(program, "/Users/ann", "/Users/ann/.claude", "", true); got != want {
			t.Errorf("%s on a computer that is set up: %q, want %q", program, got, want)
		}
	}
}

// newerCLI is a computer that is set up, with a release of ours, and a page that names a newer one.
func newerCLI(t *testing.T) (x *testCLI, asked *int, start func() string) {
	t.Helper()
	was := Version
	Version = "v0.6.0"
	t.Cleanup(func() { Version = was })
	x, home := newSetupCLI(t)
	x.OnPath = true
	if r := x.run("setup", "--everywhere", "on"); r.Code != 0 {
		t.Fatalf("%+v", r)
	}
	x.Interactive, x.Host.Terminal = false, false
	x.Dir = filepath.Join(home, "dev", "app")
	if err := os.MkdirAll(filepath.Join(x.Dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(x.Dir, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	asked = new(int)
	x.Newest = func(context.Context) (string, error) { *asked++; return "v0.7.0", nil }
	return x, asked, func() string {
		t.Helper()
		x.Stdin = readFixHookJSON(t, map[string]any{"session_id": "s", "cwd": x.Dir, "source": "startup"})
		r := x.run("hook", "session-start", "--harness", "claude-code")
		if r.Code != 0 || !strings.Contains(r.Stdout, "unsorted") {
			t.Fatalf("%+v", r)
		}
		return r.Stdout
	}
}

const newerWord = "v0.7.0 is out, and this computer has v0.6.0"

// The page is asked once a day, and the person hears of one version once a week.
func TestNewerWithoutAServer(t *testing.T) {
	x, asked, start := newerCLI(t)
	said := 0
	for day := range 8 {
		for range 3 {
			if strings.Contains(start(), newerWord) {
				said++
			}
		}
		if *asked != day+1 {
			t.Errorf("day %d: asked %d times", day, *asked)
		}
		if want := 1 + day/7; said != want {
			t.Errorf("day %d: said %d times, want %d", day, said, want)
		}
		x.Now = x.Now.Add(24 * time.Hour)
	}
	Version = "v0.7.0"
	x.Now = x.Now.Add(30 * 24 * time.Hour)
	if out := start(); strings.Contains(out, "is out") {
		t.Errorf("after the update:\n%s", out)
	}
}

// The agent of a trial noted the offer as well, and the person was asked twice (issue 307).
func TestNewerIsNoLeftover(t *testing.T) {
	_, _, start := newerCLI(t)
	if out := start(); !strings.Contains(out, newerWord) || !strings.Contains(out, "do not note it") {
		t.Errorf("%s", out)
	}
	if !strings.Contains(toldText(&rules.Rules{}), "not the offer to update") {
		t.Error("the look back takes the offer for a leftover")
	}
}

func TestNewerIsSilent(t *testing.T) {
	for name, change := range map[string]func(*testCLI){
		"in a cloud":        func(x *testCLI) { x.Env[envCloud] = "true" },
		"in CI":             func(x *testCLI) { x.Env["CI"] = "true" },
		"a build of no one": func(*testCLI) { Version = "dev" },
		"switched off": func(x *testCLI) {
			if r := x.run("version", "--notice", "off"); r.Code != 0 {
				x.t.Errorf("%+v", r)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			x, asked, start := newerCLI(t)
			change(x)
			if out := start(); strings.Contains(out, "is out") || *asked != 0 {
				t.Errorf("asked %d times:\n%s", *asked, out)
			}
		})
	}
}

// A page that does not answer is left alone for the day, and the session is told nothing of it.
func TestNewerWithoutAnAnswer(t *testing.T) {
	x, _, start := newerCLI(t)
	n := 0
	x.Newest = func(context.Context) (string, error) { n++; return "", errors.New("no connection") }
	for range 3 {
		if out := start(); strings.Contains(out, "connection") || strings.Contains(out, "is out") {
			t.Errorf("%s", out)
		}
	}
	if n != 1 {
		t.Errorf("asked %d times", n)
	}
}

// With a server its answers bring the version, and the page is not asked.
func TestNewerFromAServer(t *testing.T) {
	x, asked, start := newerCLI(t)
	x.Env[project.EnvServer] = "http://127.0.0.1:7878"
	if r := x.run("setup", "--here"); r.Code != 0 {
		t.Fatalf("%+v", r)
	}
	if out := start(); strings.Contains(out, "is out") {
		t.Errorf("the server said nothing:\n%s", out)
	}
	x.Fake.runs = "v0.7.0"
	if out := start(); !strings.Contains(out, newerWord) {
		t.Errorf("not said:\n%s", out)
	}
	if *asked != 0 {
		t.Errorf("the page was asked %d times", *asked)
	}
}

func TestVersionLatest(t *testing.T) {
	x, _, _ := newerCLI(t)
	if r := x.run("version", "--latest"); r.Code != 0 || !strings.Contains(r.Stdout, "v0.7.0 is out, and this is v0.6.0") {
		t.Errorf("%+v", r)
	}
	if r := x.run("version", "--notice", "maybe"); r.Code == 0 {
		t.Errorf("%+v", r)
	}
	Version = "v0.7.0"
	if r := x.run("version", "--latest"); r.Code != 0 || !strings.Contains(r.Stdout, "is the newest version") {
		t.Errorf("%+v", r)
	}
}
