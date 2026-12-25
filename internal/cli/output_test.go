package cli

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

// The --json contract (DESIGN section 7, "Output"): stdout carries exactly one JSON
// document, the result or {"error":{…}}, and nothing else. Checked for every command
// in the registry, whatever it does with an empty command line.
func TestJSONContractForEveryCommand(t *testing.T) {
	for _, cmd := range commands() {
		t.Run(cmd.Name, func(t *testing.T) {
			x := newTestCLI(t)
			args := []string{cmd.Name, "--json"}
			if cmd.Name == "serve" {
				// The one command that runs until it is told to stop: let it say that
				// it is ready, on a port of its own, then stop it.
				args = append(args, "--addr", "127.0.0.1:0")
				x.Env[brand.Env("SERVE_TOKENS")] = "token-for-the-test"
				x.StopAfterLine = true
			}
			r := x.run(args...)
			var doc map[string]json.RawMessage
			oneJSON(t, r.Stdout, &doc)
			if r.Code == api.ExitOK {
				if doc["error"] != nil && cmd.NeverFail {
					// A command that never fails its caller exits 0 and still reports
					// what went wrong as the one document.
					if e := errorDoc(t, r.Stdout); e.Code == "" || e.Message == "" {
						t.Errorf("the error document lacks a class or a message: %s", r.Stdout)
					}
					return
				}
				if doc["error"] != nil {
					t.Errorf("exit 0 with an error document: %s", r.Stdout)
				}
				return
			}
			if r.Code == api.ExitFindings {
				if doc["error"] != nil {
					t.Errorf("findings with an error document: %s", r.Stdout)
				}
				return
			}
			e := errorDoc(t, r.Stdout)
			if e.Code == "" || e.Message == "" || len(e.Hints) == 0 {
				t.Errorf("the error document lacks a class, a message or a hint: %s", r.Stdout)
			}
			if r.Code != e.Code.ExitCode() {
				t.Errorf("exit %d does not match class %s", r.Code, e.Code)
			}
			if r.Stderr != "" {
				t.Errorf("stderr should be empty when the error is the JSON document, got %q", r.Stderr)
			}
		})
	}
}

// The same, for a command line that fails before the command runs.
func TestJSONContractForEarlyFailures(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want api.Code
	}{
		{"an unknown command", []string{"clam", "--json"}, api.CodeUsage},
		{"an unknown flag before --json", []string{"query", "--bogus", "x", "--json"}, api.CodeUsage},
		{"an unknown flag after --json", []string{"query", "--json", "--bogus"}, api.CodeUsage},
		{"a value of the wrong type", []string{"query", "x", "--limit", "many", "--json"}, api.CodeUsage},
		{"a missing positional", []string{"query", "--json"}, api.CodeUsage},
		{"a flag in front of the command", []string{"--bogus", "query", "--json"}, api.CodeUsage},
		{"--json in front of the command", []string{"--json", "query"}, api.CodeUsage},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			x := newTestCLI(t)
			r := x.run(tt.args...)
			e := errorDoc(t, r.Stdout)
			if e.Code != tt.want || r.Code != tt.want.ExitCode() || len(e.Hints) == 0 {
				t.Errorf("exit %d, error %+v", r.Code, e)
			}
			if r.Stderr != "" {
				t.Errorf("stderr = %q, want nothing", r.Stderr)
			}
		})
	}

	t.Run("no project", func(t *testing.T) {
		x := newTestCLI(t)
		delete(x.Env, brand.Env("PROJECT"))
		r := x.run("query", "SELECT 1", "--json")
		e := errorDoc(t, r.Stdout)
		if e.Code != api.CodeNotFound || r.Code != api.ExitNotFound || len(e.Hints) != 3 {
			t.Errorf("exit %d, error %+v", r.Code, e)
		}
	})
}

// The error of an operation arrives in the JSON document whole: class, message, hints,
// candidates.
func TestJSONErrorDocumentIsTheError(t *testing.T) {
	filed := time.Date(2026, 1, 5, 12, 10, 0, 0, time.UTC)
	want := &api.Error{
		Code:    api.CodeCandidates,
		Message: "likely match, nothing created yet",
		Hints:   []string{"rerun with --dup-of T-41", "rerun with --new"},
		Candidates: []api.Candidate{
			{ID: "T-41", Title: "Fix <flaky> login test & co", Status: "open", State: "ready", Score: 0.8, Actor: "claude-code", Session: "a3f2", FiledAt: filed},
		},
	}
	x := newTestCLI(t)
	x.Fake.fail(api.OpQuery, want)
	r := x.run("query", "SELECT 1", "--json")
	got := errorDoc(t, r.Stdout)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("error document = %+v\nwant             %+v", got, want)
	}
	if r.Code != api.ExitCandidates || r.Stderr != "" {
		t.Errorf("exit %d, stderr %q", r.Code, r.Stderr)
	}
	// Readable as it is: no < for "<".
	if !strings.Contains(r.Stdout, "Fix <flaky> login test & co") {
		t.Errorf("the document escapes HTML characters: %s", r.Stdout)
	}
}

// With --json nothing but the document reaches stdout, whatever the command writes.
func TestJSONModeKeepsTextOffStdout(t *testing.T) {
	chatty := func(run func(c *Context) error) *Command {
		return &Command{Name: "chatty", Help: "usage: {cmd} chatty", Run: run}
	}
	type doc struct {
		N int `json:"n"`
	}

	t.Run("text written to Stdout is dropped", func(t *testing.T) {
		x := newTestCLI(t)
		r := x.runCmd(chatty(func(c *Context) error {
			c.Printf("working on it\n")
			c.Println("still working")
			c.Hints([]string{"a follow-up"})
			if err := c.PrintJSON(doc{1}); err != nil {
				return err
			}
			c.Printf("done\n")
			return nil
		}), "--json")
		if r.Code != api.ExitOK || r.Stdout != `{"n":1}`+"\n" {
			t.Errorf("exit %d, stdout %q", r.Code, r.Stdout)
		}
	})

	t.Run("the same command prints its text without --json", func(t *testing.T) {
		x := newTestCLI(t)
		r := x.runCmd(chatty(func(c *Context) error {
			c.Printf("working on it\n")
			c.Hints([]string{"a follow-up"})
			return nil
		}))
		if r.Code != api.ExitOK || r.Stdout != "working on it\n  try: a follow-up\n" {
			t.Errorf("exit %d, stdout %q", r.Code, r.Stdout)
		}
	})

	t.Run("a second document is refused", func(t *testing.T) {
		x := newTestCLI(t)
		r := x.runCmd(chatty(func(c *Context) error {
			if err := c.PrintJSON(doc{1}); err != nil {
				return err
			}
			return c.PrintJSON(doc{2})
		}), "--json")
		if r.Stdout != `{"n":1}`+"\n" {
			t.Errorf("stdout = %q, want the first document only", r.Stdout)
		}
		if r.Code != api.ExitFailure || !strings.Contains(r.Stderr, "second JSON document") {
			t.Errorf("exit %d, stderr %q", r.Code, r.Stderr)
		}
	})

	t.Run("an error after the result goes to stderr", func(t *testing.T) {
		x := newTestCLI(t)
		r := x.runCmd(chatty(func(c *Context) error {
			if err := c.PrintJSON(doc{1}); err != nil {
				return err
			}
			return api.Errorf(api.CodeConflict, "too late").Hint("do something else")
		}), "--json")
		if r.Stdout != `{"n":1}`+"\n" || r.Code != api.ExitConflict {
			t.Errorf("exit %d, stdout %q", r.Code, r.Stdout)
		}
		if r.Stderr != "error: too late\n  try: do something else\n" {
			t.Errorf("stderr = %q", r.Stderr)
		}
	})

	t.Run("a result and an exit code", func(t *testing.T) {
		x := newTestCLI(t)
		r := x.runCmd(chatty(func(c *Context) error {
			if err := c.PrintJSON(doc{3}); err != nil {
				return err
			}
			return Exit(api.ExitFindings)
		}), "--json")
		if r.Code != api.ExitFindings || r.Stdout != `{"n":3}`+"\n" || r.Stderr != "" {
			t.Errorf("exit %d, stdout %q, stderr %q", r.Code, r.Stdout, r.Stderr)
		}
	})

	t.Run("a result that cannot be encoded", func(t *testing.T) {
		x := newTestCLI(t)
		r := x.runCmd(chatty(func(c *Context) error {
			return c.PrintJSON(map[string]any{"f": func() {}})
		}), "--json")
		e := errorDoc(t, r.Stdout)
		if e.Code != api.CodeInternal || r.Code != api.ExitFailure {
			t.Errorf("exit %d, error %+v", r.Code, e)
		}
	})
}

// Exit codes (DESIGN section 7): 0 ok, 1 failure, 2 usage, 3 not found, 4 candidates,
// 5 refused, 6 conflict; 7 is `groom --check` and comes from Exit.
func TestExitCodes(t *testing.T) {
	tests := []struct {
		code api.Code
		want int
	}{
		{api.CodeInternal, 1},
		{api.CodeUnauthorized, 1},
		{api.CodeUnavailable, 1},
		{api.CodeUsage, 2},
		{api.CodeNotFound, 3},
		{api.CodeCandidates, 4},
		{api.CodeRefused, 5},
		{api.CodeConflict, 6},
		{api.Code("from-a-newer-server"), 1},
	}
	for _, tt := range tests {
		t.Run(string(tt.code), func(t *testing.T) {
			for _, json := range []bool{false, true} {
				x := newTestCLI(t)
				x.Fake.fail(api.OpQuery, api.Errorf(tt.code, "it went like this").Hint("do that next"))
				args := []string{"query", "SELECT 1"}
				if json {
					args = append(args, "--json")
				}
				r := x.run(args...)
				if r.Code != tt.want {
					t.Errorf("json=%v: exit %d, want %d", json, r.Code, tt.want)
				}
				if json {
					if e := errorDoc(t, r.Stdout); e.Code != tt.code {
						t.Errorf("error document class = %s", e.Code)
					}
					continue
				}
				if r.Stdout != "" {
					t.Errorf("stdout = %q, want nothing", r.Stdout)
				}
				if !strings.HasPrefix(r.Stderr, "error: it went like this\n  try: do that next\n") {
					t.Errorf("stderr = %q", r.Stderr)
				}
			}
		})
	}

	plain := func(run func(c *Context) error) *Command {
		return &Command{Name: "plain", Help: "usage: {cmd} plain", Run: run}
	}
	t.Run("success", func(t *testing.T) {
		r := newTestCLI(t).runCmd(plain(func(c *Context) error { c.Println("fine"); return nil }))
		if r.Code != 0 || r.Stdout != "fine\n" || r.Stderr != "" {
			t.Errorf("%+v", r)
		}
	})
	t.Run("Exit sets the code and prints nothing", func(t *testing.T) {
		r := newTestCLI(t).runCmd(plain(func(c *Context) error { c.Println("3 findings"); return Exit(7) }))
		if r.Code != 7 || r.Stdout != "3 findings\n" || r.Stderr != "" {
			t.Errorf("%+v", r)
		}
		if api.ExitFindings != 7 {
			t.Errorf("ExitFindings = %d", api.ExitFindings)
		}
	})
	t.Run("an error that is not an api.Error is a failure with a hint", func(t *testing.T) {
		r := newTestCLI(t).runCmd(plain(func(c *Context) error { return errors.New("disk on fire") }))
		if r.Code != 1 || !strings.HasPrefix(r.Stderr, "error: disk on fire\n  try: ") {
			t.Errorf("%+v", r)
		}
	})
}

// Every error has at least one hint (DESIGN section 7): the framework adds one where a
// command or the core brought none, and a usage error ends with the command's help.
func TestEveryErrorGetsAHint(t *testing.T) {
	cmd := registry["query"]
	help := brand.Cmd("query", "--help")
	for _, code := range []api.Code{api.CodeInternal, api.CodeUsage, api.CodeNotFound, api.CodeCandidates, api.CodeRefused, api.CodeConflict, api.CodeUnauthorized, api.CodeUnavailable} {
		bare := api.Errorf(code, "bare")
		for _, helpful := range []bool{true, false} {
			got := complete(bare, cmd, helpful)
			if len(got.Hints) == 0 {
				t.Errorf("%s: no hint was added", code)
			}
			for _, h := range got.Hints {
				if strings.Contains(h, "|") {
					t.Errorf("%s: a hint joins alternatives with |: %q", code, h)
				}
			}
		}
		if len(bare.Hints) != 0 {
			t.Errorf("%s: complete changed the error it was given", code)
		}
		if got := complete(bare, nil, true); len(got.Hints) == 0 {
			t.Errorf("%s without a command: no hint was added", code)
		}
	}

	own := api.Errorf(api.CodeConflict, "held").Hint("first").Hint("second")
	if got := complete(own, cmd, true); !reflect.DeepEqual(got.Hints, []string{"first", "second"}) {
		t.Errorf("hints of an error that has its own were changed: %q", got.Hints)
	}
	usage := api.Errorf(api.CodeUsage, "missing text").Hint("specific")
	if got := complete(usage, cmd, true); !reflect.DeepEqual(got.Hints, []string{"specific", help}) {
		t.Errorf("usage hints = %q, want the specific one and then the help", got.Hints)
	}
	if got := complete(complete(usage, cmd, true), cmd, true); len(got.Hints) != 2 {
		t.Errorf("the help hint was added twice: %q", got.Hints)
	}
	if got := complete(usage, cmd, false); !reflect.DeepEqual(got.Hints, []string{"specific"}) {
		t.Errorf("a configuration error got the command's help: %q", got.Hints)
	}
}

// A problem with the environment or the project file is not about how the command was
// typed: its hints stop at what fixes it.
func TestConfigurationErrorsDoNotPointAtTheCommandHelp(t *testing.T) {
	x := newTestCLI(t)
	x.Env[brand.Env("ACTOR_KIND")] = "robot"
	r := x.run("query", "SELECT 1")
	want := "error: " + brand.Env("ACTOR_KIND") + ` is "robot"` + "\n  try: set it to person or agent, or unset it to let the tool work it out\n"
	if r.Code != api.ExitUsage || r.Stderr != want {
		t.Errorf("exit %d, stderr:\n%s\nwant:\n%s", r.Code, r.Stderr, want)
	}
	if len(x.Fake.Calls) != 0 {
		t.Errorf("the operation ran")
	}
}

// The text shape of the `add` answer when it created nothing (exit 4, on stderr).
func TestCandidatesShape(t *testing.T) {
	now := testNow
	closed := now.Add(-3 * 24 * time.Hour)
	e := &api.Error{
		Code:    api.CodeCandidates,
		Message: "likely match, nothing created yet",
		Hints:   []string{"rerun with --dup-of T-41"},
		Candidates: []api.Candidate{
			{ID: "T-41", Title: "Fix flaky login test", Status: "open", State: "ready", Actor: "claude-code", Session: "a3f2", FiledAt: now.Add(-2 * time.Hour)},
			{ID: "T-38", Title: "Stabilise auth tests", Status: "done", State: "done", Actor: "codex", FiledAt: now.Add(-10 * 24 * time.Hour), Outcome: "pinned the clock in auth tests", ClosedAt: &closed},
			{ID: "T-30", Title: "Login flakes", Status: "canceled", State: "canceled", Actor: "ana", FiledAt: now.Add(-20 * 24 * time.Hour), Reason: "not reproducible", ClosedAt: &closed},
		},
	}
	x := newTestCLI(t)
	x.Fake.fail(api.OpQuery, e)
	r := x.run("query", "SELECT 1")
	want := `? likely match, nothing created yet
  T-41 open "Fix flaky login test"
       filed 2h ago by claude-code, session a3f2
  T-38 done 3d ago "Stabilise auth tests" — outcome: pinned the clock in auth tests
       if it is back: ` + brand.Cmd("reopen", "T-38", "--because", `"..."`) + `
  T-30 canceled 3d ago "Login flakes" — reason: not reproducible
  choose: rerun with --dup-of T-41 | --related T-41 | --new
`
	if r.Stderr != want {
		t.Errorf("stderr:\n%s\nwant:\n%s", r.Stderr, want)
	}
	if r.Code != api.ExitCandidates || r.Stdout != "" {
		t.Errorf("exit %d, stdout %q", r.Code, r.Stdout)
	}

	t.Run("the choices name the first match a report can be folded into", func(t *testing.T) {
		var b strings.Builder
		only := *e
		only.Candidates = e.Candidates[2:] // the canceled one alone
		writeCandidates(&b, &only, now)
		if !strings.HasSuffix(b.String(), "  choose: rerun with --new\n") {
			t.Errorf("got:\n%s", b.String())
		}
		b.Reset()
		only.Candidates = []api.Candidate{e.Candidates[2], e.Candidates[1]}
		writeCandidates(&b, &only, now)
		if !strings.HasSuffix(b.String(), "  choose: rerun with --dup-of T-38 | --related T-38 | --new\n") {
			t.Errorf("got:\n%s", b.String())
		}
	})

	t.Run("a candidates error without candidates prints like any error", func(t *testing.T) {
		var b strings.Builder
		writeError(&b, &api.Error{Code: api.CodeCandidates, Message: "odd", Hints: []string{"h"}}, now)
		if b.String() != "error: odd\n  try: h\n" {
			t.Errorf("got %q", b.String())
		}
	})
}

// A command that must never fail a harness session exits 0 whatever happens, with at
// most one line on stderr.
func TestNeverFail(t *testing.T) {
	hook := func(run func(c *Context) error) *Command {
		return &Command{Name: "hook", Help: "usage: {cmd} hook", NeverFail: true, Run: run}
	}
	tests := []struct {
		name string
		args []string
		run  func(c *Context) error
	}{
		{"an error", nil, func(c *Context) error {
			return api.Errorf(api.CodeUnavailable, "the store\nis busy").Hint("a").Hint("b")
		}},
		{"an exit code", nil, func(c *Context) error { return Exit(3) }},
		{"an unknown flag", []string{"--json"}, func(c *Context) error { return nil }},
		{"a left-over argument", []string{"what"}, func(c *Context) error { return c.Err() }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newTestCLI(t).runCmd(hook(tt.run), tt.args...)
			if r.Code != api.ExitOK {
				t.Errorf("exit %d, want 0", r.Code)
			}
			if r.Stdout != "" {
				t.Errorf("stdout = %q, want nothing", r.Stdout)
			}
			if n := strings.Count(r.Stderr, "\n"); n > 1 {
				t.Errorf("stderr has %d lines, want at most one: %q", n, r.Stderr)
			}
			if strings.Contains(r.Stderr, "try:") {
				t.Errorf("stderr carries hints: %q", r.Stderr)
			}
		})
	}
}

// Text written to stdout before a diagnostic on stderr appears before it.
func TestStderrComesAfterEarlierStdout(t *testing.T) {
	var events []string
	record := func(name string) writerFunc {
		return func(p []byte) (int, error) {
			events = append(events, name+":"+string(p))
			return len(p), nil
		}
	}
	app := &App{Stdout: record("out"), Stderr: record("err"), Env: map[string]string{}, Dir: t.TempDir()}
	out := newOutput(app.Stdout)
	cmd := &Command{Name: "order", Help: "usage: {cmd} order", Run: func(c *Context) error {
		c.Printf("row 1\n")
		c.Printf("row 2\n")
		c.Stderr.Write([]byte("more rows exist\n"))
		c.Printf("after\n")
		return nil
	}}
	code := app.runCommand(t.Context(), cmd, nil, out, out.behind(app.Stderr))
	out.flush()
	want := []string{"out:row 1\nrow 2\n", "err:more rows exist\n", "out:after\n"}
	if code != 0 || !reflect.DeepEqual(events, want) {
		t.Errorf("exit %d, writes %q\nwant %q", code, events, want)
	}
}

type writerFunc func(p []byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }
