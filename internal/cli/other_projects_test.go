package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/project"
)

// Whoever picked one project is asked a single time whether they want the others too, and only after notes
// went home from it. The question comes with the text for the last message, and not at the start of a
// session: there it came twice in one chat.
func TestTheFirstProjectAsksOnceAboutTheOthers(t *testing.T) {
	const word = "in their other projects too"
	first := func(t *testing.T, repositories ...string) (d desk, look func(name string) string) {
		d = newDesk(t, repositories...)
		d.Env[project.EnvServer], d.Env[project.EnvToken] = "", ""
		if r := d.run("setup", "--everywhere", "off"); r.Code != 0 {
			t.Fatalf("%+v", r)
		}
		d.Interactive, d.Host.Terminal = false, false
		if r := d.run("setup", "--let-in", d.path("app")); r.Code != 0 {
			t.Fatalf("%+v", r)
		}
		return d, func(name string) string {
			t.Helper()
			d.Dir, d.Now = d.path(name), d.Now.Add(time.Hour)
			d.Stdin = readFixHookJSON(t, map[string]any{"session_id": "s", "cwd": d.Dir, "source": "startup"})
			r := d.run("hook", "session-start", "--harness", "claude-code")
			if r.Code != 0 || strings.Contains(r.Stdout, word) {
				t.Fatalf("%+v", r)
			}
			if name != "app" {
				return r.Stdout
			}
			d.Stdin = ""
			d.Env["CLAUDECODE"], d.Env["CLAUDE_CODE_SESSION_ID"] = "1", "s"
			defer func() { delete(d.Env, "CLAUDECODE"); delete(d.Env, "CLAUDE_CODE_SESSION_ID") }()
			if r = d.run("prime", "--mine", "--told"); r.Code != 0 {
				t.Fatalf("%+v", r)
			}
			return r.Stdout
		}
	}
	home := func(d desk, n int) {
		d.t.Helper()
		cfg, err := project.Load(d.Env, d.path("app"), d.Host)
		if err != nil {
			d.t.Fatal(err)
		}
		for range n {
			loopTally(cfg).Home(d.Now)
		}
	}

	d, look := first(t, "app", "blog")
	home(d, othersAfter-1)
	if out := look("app"); strings.Contains(out, word) || out == "" {
		t.Errorf("too early:\n%s", out)
	}
	home(d, 1)
	if out := look("blog"); out != "" {
		t.Errorf("the other project speaks:\n%s", out)
	}
	if out := look("app"); strings.Count(out, word) != 1 || !strings.Contains(out, "do not note it") {
		t.Errorf("no question:\n%s", out)
	}
	if out := look("app"); strings.Contains(out, word) {
		t.Errorf("asked twice:\n%s", out)
	}

	d, look = first(t, "app", "blog", "third")
	home(d, othersAfter)
	d.run("setup", "--let-in", d.path("blog"))
	if out := look("app"); strings.Contains(out, word) {
		t.Errorf("two are picked already:\n%s", out)
	}
	d, look = first(t, "app")
	home(d, othersAfter)
	if out := look("app"); strings.Contains(out, word) {
		t.Errorf("there is no other:\n%s", out)
	}
}

// "Use Bycatch here" has its answer, and the look back would only repeat it. Later turns are asked as usual.
func TestSwitchingOnIsNotLookedBackAt(t *testing.T) {
	d := newDesk(t, "app")
	d.Env[project.EnvServer], d.Env[project.EnvToken] = "", ""
	d.run("setup", "--everywhere", "off")
	d.Interactive, d.Host.Terminal = false, false
	d.Dir, d.Now = d.path("app"), testNow
	d.Env["CLAUDECODE"], d.Env["CLAUDE_CODE_SESSION_ID"] = "1", "s"
	if r := d.run("setup", "--here"); r.Code != 0 {
		t.Fatalf("%+v", r)
	}
	stop := func() string {
		t.Helper()
		d.Stdin = readFixHookJSON(t, map[string]any{"session_id": "s", "cwd": d.Dir, "last_assistant_message": strings.Repeat("It is on. ", 40)})
		r := d.run("hook", "stop", "--harness", "claude-code")
		if r.Code != 0 {
			t.Fatalf("%+v", r)
		}
		return r.Stdout
	}
	if out := stop(); out != "" {
		t.Errorf("asked about its own answer: %s", out)
	}
	d.Now = d.Now.Add(hereRests)
	if out := stop(); !strings.Contains(out, "--told") {
		t.Errorf("a later turn is not asked: %q", out)
	}
}
