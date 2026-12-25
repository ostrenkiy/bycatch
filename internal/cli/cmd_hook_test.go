package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/inbox"
	"github.com/ostrenkiy/bycatch/internal/project"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

// readFixHookProject is the project of the repository a hook test's session works in.
const readFixHookProject = "hooked-1a2b"

// readFixHookRepo makes a repository with a project file beside the test's working
// directory, with its inbox on a server that the fake stands in for, and takes the project out of the environment, so that the project can only
// come from the cwd a hook is told on stdin. It returns a directory inside that
// repository.
func readFixHookRepo(t *testing.T, x *testCLI) string {
	t.Helper()
	delete(x.Env, project.EnvProject)
	repo := filepath.Join(x.Dir, "elsewhere", "repo")
	inside := filepath.Join(repo, "pkg", "deep")
	if err := os.MkdirAll(inside, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		brand.ProjectFile(): fmt.Sprintf("project = %q\n", readFixHookProject),
		brand.RulesFile():   rules.Preset(),
	} {
		if err := os.WriteFile(filepath.Join(repo, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	x.Env[project.EnvServer] = "http://127.0.0.1:7878"
	x.Fake.reply(opEnding, inbox.Reply{End: &buffer.End{}})
	return inside
}

// The operations with which the hooks ask a server for its inbox.
const (
	opKept   = "inbox_kept"
	opList   = "inbox_list"
	opEnding = "inbox_end_session"
)

// readFixHookJSON is a hook's input as a harness sends it: the fields the hook uses
// among others it does not.
func readFixHookJSON(t *testing.T, fields map[string]any) string {
	t.Helper()
	all := map[string]any{
		"hook_event_name": "SessionStart",
		"transcript_path": "/home/ana/.claude/projects/x/session.jsonl",
		"permission_mode": "default",
	}
	for k, v := range fields {
		all[k] = v
	}
	b, err := json.Marshal(all)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// DESIGN section 9: session-start reads the hook JSON on stdin, resolves the project from its cwd,
// asks for the leftovers as the harness and the session it names, and prints the brief.
func TestHookSessionStart(t *testing.T) {
	x := newTestCLI(t)
	cwd := readFixHookRepo(t, x)
	x.Env[project.EnvActorKind] = api.KindPerson // a hook is an agent's, whoever the environment says is calling
	x.Stdin = readFixHookJSON(t, map[string]any{"session_id": readFixSession, "cwd": cwd, "source": "resume"})

	r := x.run("hook", "session-start", "--harness", "claude-code")
	if r.Code != api.ExitOK || r.Stderr != "" {
		t.Fatalf("exit %d, stderr %q", r.Code, r.Stderr)
	}
	if want := brand.Title + " leftovers · 0 unsorted · 0 waiting for a person\n"; !strings.HasPrefix(r.Stdout, want) {
		t.Errorf("stdout:\n%s\nwant it to begin with:\n%s", r.Stdout, want)
	}
	if len(x.Fake.Calls) != 2 || x.Fake.Calls[0].Op != opKept || x.Fake.Calls[1].Op != opList {
		t.Errorf("calls = %+v", x.Fake.Calls)
	}

	// The project is the one cwd belongs to, not the process's own directory; the actor
	// is the harness and the session the one on stdin, not what the environment says.
	cfg := x.Opened[0]
	if cfg.Project != readFixHookProject || cfg.Root != filepath.Dir(filepath.Dir(cwd)) {
		t.Errorf("project %q at %q", cfg.Project, cfg.Root)
	}
	if want := (api.Meta{Actor: "claude-code", Kind: api.KindAgent, Session: readFixSession}); cfg.Meta != want {
		t.Errorf("identity = %+v, want %+v (the environment says %s, %s)", cfg.Meta, want, testActor, testSession)
	}
}

// session-end writes down how the session ended, with the harness's reason, and prints nothing.
func TestHookSessionEnd(t *testing.T) {
	x := newTestCLI(t)
	cwd := readFixHookRepo(t, x)
	x.Stdin = readFixHookJSON(t, map[string]any{"session_id": "019b6c0e-codex-thread", "cwd": cwd, "reason": "prompt_input_exit", "hook_event_name": "SessionEnd"})

	r := x.run("hook", "session-end", "--harness", "codex")
	if r.Code != api.ExitOK || r.Stdout != "" || r.Stderr != "" {
		t.Errorf("exit %d, stdout %q, stderr %q; want exit 0 and nothing printed", r.Code, r.Stdout, r.Stderr)
	}
	if call := x.Fake.only(t); call.Op != opEnding || !strings.Contains(call.Args, `"prompt_input_exit"`) {
		t.Errorf("call = %+v", call)
	}
	if want := (api.Meta{Actor: "codex", Kind: api.KindAgent, Session: "019b6c0e-codex-thread"}); x.Opened[0].Meta != want || x.Opened[0].Project != readFixHookProject {
		t.Errorf("ran as %+v on %q", x.Opened[0].Meta, x.Opened[0].Project)
	}
}

// What stdin leaves out has a sensible stand-in: no cwd means the process's own directory.
func TestHookInputDefaults(t *testing.T) {
	x := newTestCLI(t)
	x.Dir = readFixHookRepo(t, x)
	x.Stdin = `{"session_id":"abc"}`
	if r := x.run("hook", "session-end", "--harness", "claude-code"); r.Code != api.ExitOK || r.Stdout != "" || r.Stderr != "" {
		t.Fatalf("exit %d, stdout %q, stderr %q", r.Code, r.Stdout, r.Stderr)
	}
	if x.Opened[0].Project != readFixHookProject || x.Opened[0].Meta.Session != "abc" {
		t.Errorf("ran as %+v on %q", x.Opened[0].Meta, x.Opened[0].Project)
	}

	// The project in the environment, when there is one, is the project: the hook
	// resolves it the way every command does.
	y := newTestCLI(t)
	cwd := readFixHookRepo(t, y)
	y.Env[project.EnvProject] = testProject
	y.Stdin = "\xef\xbb\xbf \n" + `{"session_id":"abc","cwd":"` + filepath.ToSlash(cwd) + `","source":"startup"}` + "\n"
	if r := y.run("hook", "session-start", "--harness", "codex"); r.Code != api.ExitOK || r.Stderr != "" || !strings.HasPrefix(r.Stdout, brand.Title+" leftovers") {
		t.Fatalf("exit %d, stdout %q, stderr %q", r.Code, r.Stdout, r.Stderr)
	}
	if y.Opened[0].Project != testProject {
		t.Errorf("project = %q, want %q from the environment", y.Opened[0].Project, testProject)
	}
}

// Both hooks exit 0 whatever happens (DESIGN section 9): a harness session must never
// fail because of its inbox. They print nothing when no project file resolves; on a
// failure they print at most one factual line, which for session-start is on stdout,
// where the session can see why it has no state.
func TestHookNeverFails(t *testing.T) {
	busy := api.Errorf(api.CodeUnavailable, "the store is busy:\nanother process holds it").Hint("try again in a moment")
	unavailable := brand.Title + " leftovers unavailable: "
	said := brand.Name + " hook: "

	type setup struct {
		x     *testCLI
		cwd   string // a directory inside a repository with a project file
		plain string // a directory that belongs to no project
	}
	valid := func(s setup) string { return readFixHookJSON(s.x.t, map[string]any{"session_id": "abc", "cwd": s.cwd}) }

	tests := []struct {
		name       string
		args       []string
		stdin      func(s setup) string
		prepare    func(s setup)
		wantStdout string // exact; for session-start failures the one line
		wantStderr string // a prefix of the one line; "" means nothing at all
		wantCalls  int
	}{
		{
			name: "stdin is not JSON", args: []string{"session-start", "--harness", "claude-code"},
			stdin:      func(setup) string { return "session_id=abc cwd=/repo" },
			wantStderr: said + "the hook input on stdin is not JSON: invalid character 's'",
		},
		{
			name: "stdin is not JSON, at session end", args: []string{"session-end", "--harness", "codex"},
			stdin:      func(setup) string { return `{"session_id": "abc", ` },
			wantStderr: said + "the hook input on stdin is not JSON: unexpected end of JSON input",
		},
		{
			name: "stdin is empty", args: []string{"session-start", "--harness", "codex"},
			stdin:      func(setup) string { return " \n" },
			wantStderr: said + "there is no hook input on stdin",
		},
		{
			name: "stdin is JSON of another shape", args: []string{"session-end", "--harness", "claude-code"},
			stdin:      func(setup) string { return `["session_id", "abc"]` },
			wantStderr: said + "the hook input on stdin is not a hook's JSON",
		},
		{
			name: "a session id that is a number", args: []string{"session-start", "--harness", "claude-code"},
			stdin:      func(s setup) string { return `{"session_id": 12, "cwd": "` + filepath.ToSlash(s.cwd) + `"}` },
			wantStderr: said + "the hook input on stdin is not a hook's JSON",
		},
		{
			name: "no project resolves at session start: nothing is printed", args: []string{"session-start", "--harness", "claude-code"},
			stdin: func(s setup) string {
				return readFixHookJSON(s.x.t, map[string]any{"session_id": "abc", "cwd": s.plain, "source": "startup"})
			},
		},
		{
			name: "no project resolves at session end: nothing is printed", args: []string{"session-end", "--harness", "codex"},
			stdin: func(s setup) string {
				return readFixHookJSON(s.x.t, map[string]any{"session_id": "abc", "cwd": s.plain, "reason": "other"})
			},
		},
		{
			name: "no project and no session id: still nothing", args: []string{"session-start", "--harness", "codex"},
			stdin: func(s setup) string { return readFixHookJSON(s.x.t, map[string]any{"cwd": s.plain}) },
		},
		{
			name: "a cwd that does not exist belongs to no project", args: []string{"session-start", "--harness", "codex"},
			stdin: func(s setup) string {
				return readFixHookJSON(s.x.t, map[string]any{"session_id": "abc", "cwd": filepath.Join(s.plain, "gone", "deeper")})
			},
		},
		{
			name: "the store fails at session start: one line on stdout says why", args: []string{"session-start", "--harness", "claude-code"},
			stdin:      valid,
			prepare:    func(s setup) { s.x.Fake.fail(opList, busy) },
			wantStdout: unavailable + "the store is busy: another process holds it\n",
			wantCalls:  2,
		},
		{
			name: "the store fails at session end: one line on stderr", args: []string{"session-end", "--harness", "claude-code"},
			stdin:      valid,
			prepare:    func(s setup) { s.x.Fake.fail(opEnding, busy) },
			wantStderr: said + "the store is busy: another process holds it\n",
			wantCalls:  1,
		},
		{
			name: "the server refuses the token", args: []string{"session-start", "--harness", "codex"},
			stdin: valid,
			prepare: func(s setup) {
				s.x.Fake.fail(opList, api.Errorf(api.CodeUnauthorized, "the server at http://127.0.0.1:7878 refused the request (401 Unauthorized)").Hint("set the token"))
			},
			wantStdout: unavailable + "the server at http://127.0.0.1:7878 refused the request (401 Unauthorized)\n",
			wantCalls:  2,
		},
		{
			name: "an error of another kind", args: []string{"session-start", "--harness", "codex"},
			stdin: valid,
			prepare: func(s setup) {
				s.x.Fake.Answer = func(string, json.RawMessage) (any, error) { return nil, errors.New("disk on fire") }
			},
			wantStdout: unavailable + "disk on fire\n",
			wantCalls:  2,
		},
		{
			name: "the inbox panics", args: []string{"session-end", "--harness", "codex"},
			stdin: valid,
			prepare: func(s setup) {
				s.x.Fake.Answer = func(string, json.RawMessage) (any, error) { panic("index out of range") }
			},
			wantStderr: said + brand.Title + " failed unexpectedly: index out of range\n",
			wantCalls:  1,
		},
		{
			name: "a project file that does not parse, at session start", args: []string{"session-start", "--harness", "claude-code"},
			stdin: valid,
			prepare: func(s setup) {
				file := filepath.Join(filepath.Dir(filepath.Dir(s.cwd)), brand.ProjectFile())
				if err := os.WriteFile(file, []byte("project = \n"), 0o644); err != nil {
					s.x.t.Fatal(err)
				}
			},
			wantStdout: unavailable, // then the file and what is wrong with it
		},
		{
			name: "a project file that does not parse, at session end", args: []string{"session-end", "--harness", "claude-code"},
			stdin: valid,
			prepare: func(s setup) {
				file := filepath.Join(filepath.Dir(filepath.Dir(s.cwd)), brand.ProjectFile())
				if err := os.WriteFile(file, []byte("project = \n"), 0o644); err != nil {
					s.x.t.Fatal(err)
				}
			},
			wantStderr: said,
		},
		{
			name: "no session id at session start", args: []string{"session-start", "--harness", "claude-code"},
			stdin:      func(s setup) string { return readFixHookJSON(s.x.t, map[string]any{"cwd": s.cwd}) },
			wantStdout: unavailable + "the session_id of the hook input is empty\n",
		},
		{
			name: "no session id at session end: nothing is written under a made-up one", args: []string{"session-end", "--harness", "codex"},
			stdin:      func(s setup) string { return readFixHookJSON(s.x.t, map[string]any{"session_id": "  ", "cwd": s.cwd}) },
			wantStderr: said + "the session_id of the hook input is empty\n",
		},
		{
			name: "a session id with a line break in it", args: []string{"session-end", "--harness", "codex"},
			stdin: func(s setup) string {
				return readFixHookJSON(s.x.t, map[string]any{"session_id": "abc\ndef", "cwd": s.cwd})
			},
			wantStderr: said + "the session_id of the hook input is not plain one-line text\n",
		},
		{
			name: "no --harness", args: []string{"session-start"},
			stdin:      valid,
			wantStderr: said + "--harness is missing: it names the harness that runs the hook, such as claude-code or codex\n",
		},
		{
			name: "a harness name with nothing in it", args: []string{"session-end", "--harness", " "},
			stdin:      valid,
			wantStderr: said + "--harness is empty\n",
		},
		{
			name: "a harness name that is not plain text", args: []string{"session-end", "--harness", "co\x1b[1mdex"},
			stdin:      valid,
			wantStderr: said + "--harness is not plain one-line text\n",
		},
		{
			name: "no event", args: []string{"--harness", "codex"},
			stdin:      valid,
			wantStderr: said + "missing event: session-start or file or stop or session-end\n",
		},
		{
			name: "an event that is not a hook", args: []string{"session-pause", "--harness", "codex"},
			stdin:      valid,
			wantStderr: said + `unknown event "session-pause": want session-start or file or stop or session-end` + "\n",
		},
		{
			name: "an argument too many", args: []string{"session-end", "now", "--harness", "codex"},
			stdin:      valid,
			wantStderr: said + `unexpected argument "now"` + "\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			x := newTestCLI(t)
			s := setup{x: x, cwd: readFixHookRepo(t, x), plain: x.Dir}
			if tt.prepare != nil {
				tt.prepare(s)
			}
			x.Stdin = tt.stdin(s)

			r := x.run(append([]string{"hook"}, tt.args...)...)
			if r.Code != api.ExitOK {
				t.Errorf("exit %d, want 0", r.Code)
			}
			switch {
			case tt.wantStdout == unavailable:
				if !strings.HasPrefix(r.Stdout, unavailable) || strings.Count(r.Stdout, "\n") != 1 {
					t.Errorf("stdout = %q, want one line that starts with %q", r.Stdout, unavailable)
				}
			case r.Stdout != tt.wantStdout:
				t.Errorf("stdout = %q, want %q", r.Stdout, tt.wantStdout)
			}
			if !strings.HasPrefix(r.Stderr, tt.wantStderr) || (tt.wantStderr == "") != (r.Stderr == "") {
				t.Errorf("stderr = %q, want %q", r.Stderr, tt.wantStderr)
			}
			if n := strings.Count(r.Stdout+r.Stderr, "\n"); n > 1 {
				t.Errorf("%d lines were printed, want at most one:\n%s%s", n, r.Stdout, r.Stderr)
			}
			if strings.Contains(r.Stdout+r.Stderr, "try:") {
				t.Errorf("the output carries hints: %q %q", r.Stdout, r.Stderr)
			}
			if len(x.Fake.Calls) != tt.wantCalls {
				t.Errorf("%d operations ran, want %d: %+v", len(x.Fake.Calls), tt.wantCalls, x.Fake.Calls)
			}
		})
	}
}

// Nobody reading the hook's output is no reason to fail the session either.
func TestHookExitsZeroWhenStdoutIsClosed(t *testing.T) {
	x := newTestCLI(t)
	cwd := readFixHookRepo(t, x)
	x.Stdin = readFixHookJSON(t, map[string]any{"session_id": "abc", "cwd": cwd})

	var stderr lockedBuffer
	closed := writerFunc(func([]byte) (int, error) { return 0, errors.New("write: broken pipe") })
	code := x.app([]string{"hook", "session-start", "--harness", "claude-code"}, closed, &stderr).Run(context.Background())
	if code != api.ExitOK {
		t.Errorf("exit %d with a closed stdout, want 0; stderr %q", code, stderr.String())
	}
	if len(x.Fake.Calls) != 2 {
		t.Errorf("%d operations ran, want 2", len(x.Fake.Calls))
	}
}

func TestHookReadInput(t *testing.T) {
	budget := 40 * time.Millisecond

	t.Run("a stdin that is never closed does not hold the session up", func(t *testing.T) {
		pr, pw := io.Pipe()
		defer pw.Close()
		ctx, cancel := context.WithTimeout(context.Background(), budget)
		defer cancel()
		start := time.Now()
		_, err := hookReadInput(ctx, pr, budget)
		if err == nil || !strings.Contains(err.Error(), "no hook input arrived on stdin within 40ms") {
			t.Errorf("err = %v", err)
		}
		if took := time.Since(start); took > 5*time.Second {
			t.Errorf("gave up after %v", took)
		}
	})

	t.Run("an interrupt ends the wait", func(t *testing.T) {
		pr, pw := io.Pipe()
		defer pw.Close()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := hookReadInput(ctx, pr, time.Minute); err == nil || !strings.Contains(err.Error(), "interrupted while reading the hook input") {
			t.Errorf("err = %v", err)
		}
	})

	t.Run("input beyond any hook's size is refused", func(t *testing.T) {
		huge := `{"session_id":"abc","padding":"` + strings.Repeat("x", hookMaxInput) + `"}`
		if _, err := hookReadInput(context.Background(), strings.NewReader(huge), time.Minute); err == nil || !strings.Contains(err.Error(), "larger than 1024 KiB") {
			t.Errorf("err = %v", err)
		}
	})

	t.Run("the fields a hook uses, among those it does not", func(t *testing.T) {
		in, err := hookReadInput(context.Background(), strings.NewReader(`{"reason":"clear","session_id":"abc","cwd":"/repo","source":"compact","model":"x","nested":{"cwd":"/other"}}`), time.Minute)
		if want := (hookInput{SessionID: "abc", Cwd: "/repo", Source: "compact", Reason: "clear"}); err != nil || in != want {
			t.Errorf("in = %+v, err = %v", in, err)
		}
	})

	t.Run("every refusal is a usage error with a hint", func(t *testing.T) {
		for _, stdin := range []string{"", "not json", `"abc"`, `{"cwd": 1}`} {
			_, err := hookReadInput(context.Background(), strings.NewReader(stdin), time.Minute)
			if e, ok := err.(*api.Error); !ok || e.Code != api.CodeUsage || len(e.Hints) == 0 {
				t.Errorf("stdin %q: err = %#v", stdin, err)
			}
		}
	})
}

func TestHookSession(t *testing.T) {
	tests := []struct {
		in, want, wantErr string
	}{
		{readFixSession, readFixSession, ""},
		{"  abc \n", "abc", ""},
		{"wt-1a2b3c4d", "wt-1a2b3c4d", ""},
		{"", "", "the session_id of the hook input is empty"},
		{" \t ", "", "the session_id of the hook input is empty"},
		{strings.Repeat("x", 129), "", "longer than 128 bytes"},
		{"abc\x00def", "", "not plain one-line text"},
		{"abc\x1b[0m", "", "not plain one-line text"},
		{"abc\xffdef", "", "not plain one-line text"},
	}
	for _, tt := range tests {
		got, err := hookSession(tt.in)
		switch {
		case tt.wantErr == "" && (err != nil || got != tt.want):
			t.Errorf("hookSession(%q) = %q, %v; want %q", tt.in, got, err, tt.want)
		case tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)):
			t.Errorf("hookSession(%q) = %q, %v; want an error about %q", tt.in, got, err, tt.wantErr)
		}
	}
}

// A hook stops before its harness would kill it (DESIGN section 9: 10 s for session
// start; 5 s in Claude Code and 3 s in Codex for session end), so that it can still say
// why.
func TestHookBudget(t *testing.T) {
	tests := []struct {
		event, harness string
		harnessTimeout time.Duration
	}{
		{hookStart, project.ActorClaudeCode, 10 * time.Second},
		{hookStart, project.ActorCodex, 10 * time.Second},
		{hookEnd, project.ActorClaudeCode, 5 * time.Second},
		{hookEnd, project.ActorCodex, 3 * time.Second},
		{hookEnd, "another-harness", 3 * time.Second}, // unknown: the shortest timeout there is
	}
	for _, tt := range tests {
		if got := hookBudget(tt.event, tt.harness); got <= time.Second || got >= tt.harnessTimeout {
			t.Errorf("hookBudget(%s, %s) = %v, want more than 1s and less than the harness's %v", tt.event, tt.harness, got, tt.harnessTimeout)
		}
	}
}

// A hook that runs out of time says so in the same single line: on stdout for
// session-start, on stderr for session-end.
func TestHookSaysWhenTheInboxDidNotAnswer(t *testing.T) {
	old := hookBudget
	hookBudget = func(string, string) time.Duration { return 120 * time.Millisecond }
	defer func() { hookBudget = old }()

	for _, tt := range []struct {
		event, wantStdout, wantStderr string
	}{
		{hookStart, brand.Title + " leftovers unavailable: the inbox did not answer within 120ms\n", ""},
		{hookEnd, "", brand.Name + " hook: the inbox did not answer within 120ms\n"},
	} {
		x := newTestCLI(t)
		cwd := readFixHookRepo(t, x)
		x.Stdin = readFixHookJSON(t, map[string]any{"session_id": "abc", "cwd": cwd})
		// A client that is still waiting when the budget runs out and then reports, as
		// the real ones do, that its context ended.
		x.Fake.Answer = func(string, json.RawMessage) (any, error) {
			time.Sleep(220 * time.Millisecond)
			return nil, api.Errorf(api.CodeUnavailable, "interrupted while waiting for the server at http://127.0.0.1:7878")
		}
		r := x.run("hook", tt.event, "--harness", "codex")
		if r.Code != api.ExitOK || r.Stdout != tt.wantStdout || r.Stderr != tt.wantStderr {
			t.Errorf("%s: exit %d, stdout %q, stderr %q", tt.event, r.Code, r.Stdout, r.Stderr)
		}
	}
}

// A hook is owed its exit code before it runs, too: when the hook process cannot tell
// its working directory, or the clock seam is broken, the session still sees exit 0
// and at most one line.
func TestHookExitsZeroBeforeItRuns(t *testing.T) {
	input := `{"session_id":"abc","cwd":"/repo","source":"startup"}`
	check := func(t *testing.T, app *App, stdout, stderr *lockedBuffer, want string) {
		t.Helper()
		if code := app.Run(context.Background()); code != api.ExitOK {
			t.Errorf("exit %d, want 0", code)
		}
		if got := stderr.String(); stdout.String() != "" || !strings.HasPrefix(got, brand.Name+" hook: "+want) || strings.Count(got, "\n") != 1 {
			t.Errorf("stdout %q, stderr %q; want one line about %q on stderr", stdout.String(), got, want)
		}
	}

	t.Run("a test clock that cannot be read", func(t *testing.T) {
		for _, event := range []string{hookStart, hookEnd} {
			var stdout, stderr lockedBuffer
			app := &App{
				Args: []string{"hook", event, "--harness", "codex"}, Stdin: strings.NewReader(input),
				Stdout: &stdout, Stderr: &stderr, Dir: t.TempDir(),
				Env: project.Env{project.EnvClockFile: filepath.Join(t.TempDir(), "missing")},
			}
			check(t, app, &stdout, &stderr, "the test clock cannot be read")
		}
	})

	t.Run("a working directory that is gone", func(t *testing.T) {
		gone := filepath.Join(t.TempDir(), "gone")
		if err := os.Mkdir(gone, 0o755); err != nil {
			t.Fatal(err)
		}
		t.Chdir(gone)
		if err := os.Remove(gone); err != nil {
			t.Skipf("cannot remove the working directory on this system: %v", err)
		}
		if _, err := os.Getwd(); err == nil {
			t.Skip("this system still answers for a working directory that was removed")
		}
		var stdout, stderr lockedBuffer
		app := &App{
			Args: []string{"hook", hookEnd, "--harness", "claude-code"}, Stdin: strings.NewReader(input),
			Stdout: &stdout, Stderr: &stderr, Env: project.Env{},
		}
		check(t, app, &stdout, &stderr, "cannot tell the working directory")
	})
}

// TestHookChildProcess is not a test of its own: it is the hook as a process, started
// by TestHookSurvivesClosedStreams with the streams that test gives it.
func TestHookChildProcess(t *testing.T) {
	event := os.Getenv("CLI_TEST_HOOK_EVENT")
	if event == "" {
		t.Skip("runs only as the child process of TestHookSurvivesClosedStreams")
	}
	os.Exit(Main([]string{"hook", event, "--harness", "claude-code"}, os.Stdin, os.Stdout, os.Stderr, os.Environ()))
}

// A harness that has stopped reading a hook's output, or closed it, still gets exit 0:
// a write to a closed pipe would otherwise end the process with a signal, which the
// session sees as a failed hook. This needs a real process and real pipes.
func TestHookSurvivesClosedStreams(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Skipf("cannot find the test binary: %v", err)
	}
	for _, event := range []string{hookStart, hookEnd} {
		t.Run(event, func(t *testing.T) {
			tmp := t.TempDir()
			repo := filepath.Join(tmp, "repo")
			if err := os.Mkdir(repo, 0o755); err != nil {
				t.Fatal(err)
			}
			// A project file that does not parse: both hooks then have a line to say,
			// session-start on stdout and session-end on stderr, whatever the inbox does.
			if err := os.WriteFile(filepath.Join(repo, brand.ProjectFile()), []byte("project = \n"), 0o644); err != nil {
				t.Fatal(err)
			}
			input, err := json.Marshal(map[string]string{"session_id": "abc", "cwd": repo})
			if err != nil {
				t.Fatal(err)
			}

			// Pipes whose reading ends are closed before the hook writes.
			outR, outW, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			errR, errW, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			outR.Close()
			errR.Close()
			defer outW.Close()
			defer errW.Close()

			child := exec.Command(exe, "-test.run=^TestHookChildProcess$")
			child.Dir = repo
			child.Env = []string{
				"CLI_TEST_HOOK_EVENT=" + event,
				"HOME=" + tmp,
				project.EnvDataDir + "=" + filepath.Join(tmp, "data"),
			}
			child.Stdin = strings.NewReader(string(input))
			child.Stdout, child.Stderr = outW, errW
			if err := child.Run(); err != nil {
				t.Errorf("the hook did not exit 0 with its output closed: %v", err)
			}
		})
	}
}

// hook takes --json like every other command: one document, or {"error":{…}} on a failure; the exit
// code is 0 whatever happens.
func TestHookJSON(t *testing.T) {
	hookIn := func(x *testCLI, cwd string) string {
		return readFixHookJSON(t, map[string]any{"session_id": "abc", "cwd": cwd})
	}
	t.Run("session-start prints what the inbox holds", func(t *testing.T) {
		x := newTestCLI(t)
		cwd := readFixHookRepo(t, x)
		x.Stdin = hookIn(x, cwd)
		r := x.run("hook", "session-start", "--harness", "codex", "--json")
		var got startResult
		oneJSON(t, r.Stdout, &got)
		if r.Code != api.ExitOK || r.Stderr != "" {
			t.Errorf("exit %d, stderr %q", r.Code, r.Stderr)
		}
		if got.Leftovers == nil || got.End != nil {
			t.Errorf("the document does not hold the leftovers: %s", r.Stdout)
		}
	})
	t.Run("session-end prints its result", func(t *testing.T) {
		x := newTestCLI(t)
		cwd := readFixHookRepo(t, x)
		x.Stdin = hookIn(x, cwd)
		r := x.run("hook", "session-end", "--harness", "codex", "--json")
		var doc map[string]json.RawMessage
		oneJSON(t, r.Stdout, &doc)
		if r.Code != api.ExitOK || doc["error"] != nil || r.Stderr != "" {
			t.Errorf("exit %d, stdout %s, stderr %q", r.Code, r.Stdout, r.Stderr)
		}
		if c := x.Fake.only(t); c.Op != opEnding {
			t.Errorf("ran %s", c.Op)
		}
	})
	t.Run("a failure is the error document, exit 0", func(t *testing.T) {
		x := newTestCLI(t)
		cwd := readFixHookRepo(t, x)
		x.Fake.fail(opList, api.Errorf(api.CodeUnavailable, "the store is busy").Hint("try again"))
		x.Stdin = hookIn(x, cwd)
		r := x.run("hook", "session-start", "--harness", "codex", "--json")
		if r.Code != api.ExitOK {
			t.Errorf("exit %d, want 0", r.Code)
		}
		if e := errorDoc(t, r.Stdout); e.Code != api.CodeUnavailable {
			t.Errorf("error class %s, want unavailable", e.Code)
		}
	})
	t.Run("no project is the error document, exit 0", func(t *testing.T) {
		x := newTestCLI(t)
		readFixHookRepo(t, x)
		x.Stdin = hookIn(x, x.Dir)
		r := x.run("hook", "session-start", "--harness", "codex", "--json")
		if r.Code != api.ExitOK {
			t.Errorf("exit %d, want 0", r.Code)
		}
		if e := errorDoc(t, r.Stdout); e.Code != api.CodeNotFound {
			t.Errorf("error class %s, want not_found", e.Code)
		}
		if len(x.Fake.Calls) != 0 {
			t.Errorf("an operation ran: %+v", x.Fake.Calls)
		}
	})
}
