package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/project"
)

// Whoever picked one project is asked a single time whether they want the others too, and only after notes
// went home from it.
func TestTheFirstProjectAsksOnceAboutTheOthers(t *testing.T) {
	const word = "in their other projects too"
	first := func(t *testing.T, repositories ...string) (d desk, start func(name string) string) {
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
			if r.Code != 0 {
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

	d, start := first(t, "app", "blog")
	home(d, othersAfter-1)
	if out := start("app"); strings.Contains(out, word) || out == "" {
		t.Errorf("too early:\n%s", out)
	}
	home(d, 1)
	if out := start("blog"); out != "" {
		t.Errorf("the other project speaks:\n%s", out)
	}
	if out := start("app"); strings.Count(out, word) != 1 || !strings.Contains(out, "do not note it") {
		t.Errorf("no question:\n%s", out)
	}
	if out := start("app"); strings.Contains(out, word) {
		t.Errorf("asked twice:\n%s", out)
	}

	d, start = first(t, "app", "blog", "third")
	home(d, othersAfter)
	d.run("setup", "--let-in", d.path("blog"))
	if out := start("app"); strings.Contains(out, word) {
		t.Errorf("two are picked already:\n%s", out)
	}
	d, start = first(t, "app")
	home(d, othersAfter)
	if out := start("app"); strings.Contains(out, word) {
		t.Errorf("there is no other:\n%s", out)
	}
}
