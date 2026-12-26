package cli

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/project"
)

const checkToken = "a-key-that-nobody-may-see-1234567890"

// checkCLI is a computer that is set up and a repository on it, seen from the terminal.
func checkCLI(t *testing.T, args ...string) (x *testCLI, home string) {
	t.Helper()
	x, home = newSetupCLI(t)
	x.Dir = filepath.Join(t.TempDir(), "secret-project")
	if err := os.MkdirAll(filepath.Join(x.Dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	x.Started = func(context.Context) (string, string, error) { return "/usr/bin/x", Version, nil }
	if r := x.run(append([]string{"setup", "--everywhere", "on", "--ask-first", "none"}, args...)...); r.Code != 0 {
		t.Fatalf("setup: exit %d\n%s", r.Code, r.Stderr)
	}
	return x, home
}

// check runs the command and holds it to what it promises whatever it finds: one screen, a next
// step for each problem, no key, and nothing changed.
func (x *testCLI) check(t *testing.T) checkResult {
	t.Helper()
	before := checkTree(t, filepath.Dir(x.Dir), filepath.Dir(x.Env["HOME"]))
	text, asJSON, report := x.run("check"), x.run("check", "--json"), x.run("check", "--report")
	if after := checkTree(t, filepath.Dir(x.Dir), filepath.Dir(x.Env["HOME"])); before != after {
		t.Errorf("the check changed something:\nbefore\n%s\nafter\n%s", before, after)
	}
	var res checkResult
	if err := json.Unmarshal([]byte(asJSON.Stdout), &res); err != nil {
		t.Fatalf("%v\n%s%s", err, asJSON.Stdout, asJSON.Stderr)
	}
	want := api.ExitOK
	if !res.Works {
		want = api.ExitFindings
	}
	for _, r := range []result{text, asJSON, report} {
		if r.Code != want || r.Stderr != "" {
			t.Errorf("exit %d, want %d\n%s", r.Code, want, r.Stderr)
		}
		if strings.Contains(r.Stdout, checkToken) {
			t.Errorf("the key is printed:\n%s", r.Stdout)
		}
	}
	for _, r := range res.Checks {
		if (r.State == checkProblem || r.State == checkUnseen) && r.Next == "" {
			t.Errorf("no next step: %+v", r)
		}
	}
	lines := strings.Split(strings.TrimSpace(text.Stdout), "\n")
	if len(lines) > 24 || !strings.HasPrefix(strings.Join(lines, " "), res.Summary) {
		t.Errorf("%d lines, or not the answer first:\n%s", len(lines), text.Stdout)
	}
	for _, private := range []string{"secret", x.Env["HOME"], "Linear", "127.0.0.1", "/"} {
		if strings.Contains(report.Stdout, private) {
			t.Errorf("the report says %q:\n%s", private, report.Stdout)
		}
	}
	return res
}

// checkTree is every file with its size and time.
func checkTree(t *testing.T, dirs ...string) string {
	t.Helper()
	var b strings.Builder
	for _, dir := range dirs {
		err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			info, err := d.Info()
			if err == nil {
				data, _ := os.ReadFile(p)
				b.WriteString(p + " " + info.ModTime().String() + " " + string(data) + "\n")
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return b.String()
}

func (r checkResult) part(t *testing.T, what string) checked {
	t.Helper()
	for _, c := range r.Checks {
		if c.What == what {
			return c
		}
	}
	t.Fatalf("no part %s in %+v", what, r.Checks)
	return checked{}
}

func TestCheckOnAHealthyComputer(t *testing.T) {
	x, _ := checkCLI(t, "--tasks", "Linear, team Web", "--decisions", "files")
	res := x.check(t)
	if want := "Bycatch works here, as far as can be seen. Not seen: Codex and the home of task and idea."; !res.Works || res.Summary != want {
		t.Errorf("%s, want %s", res.Summary, want)
	}
	for what, want := range map[string]string{
		"Program": checkOK, "Claude Code": checkOK, "Codex": checkUnseen, "Inbox": checkOK, "Task, idea": checkUnseen, "Decision, fact": checkOK,
	} {
		if got := res.part(t, what); got.State != want {
			t.Errorf("%s: %+v, want %s", what, got, want)
		}
	}
	if len(res.Checks) != 6 {
		t.Errorf("%d parts: %+v", len(res.Checks), res.Checks)
	}
}

// In a session whose start ran the hooks they are known to run, for Codex too.
func TestCheckSeesThatTheHooksRan(t *testing.T) {
	for _, tt := range []struct{ env, harness, what string }{
		{"CODEX_THREAD_ID", "codex", "Codex"}, {"CLAUDE_CODE_SESSION_ID", "claude-code", "Claude Code"},
	} {
		x, _ := checkCLI(t)
		x.Env[tt.env] = "s-77"
		if tt.harness == "claude-code" {
			x.Env["CLAUDECODE"] = "1"
		}
		if got := x.check(t).part(t, tt.what); got.Code == "ran" {
			t.Errorf("%s: %+v before any hook ran", tt.what, got)
		}
		in, _ := json.Marshal(map[string]string{"session_id": "s-77", "cwd": x.Dir, "source": "resume"})
		x.Stdin = string(in)
		x.run("hook", "session-start", "--harness", tt.harness)
		if got := x.check(t).part(t, tt.what); got.State != checkOK || got.Code != "ran" {
			t.Errorf("%s: %+v", tt.what, got)
		}
	}
}

// Setups broken on purpose. Each is found, alone, and its next step leads out.
func TestCheckFindsWhatIsBroken(t *testing.T) {
	write := func(t *testing.T, text string, parts ...string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(parts...), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	inboxOf := func(t *testing.T, x *testCLI) string {
		t.Helper()
		if r := x.run("add", "a note", "--why", "it is needed"); r.Code != 0 {
			t.Fatal(r.Stderr)
		}
		found, _ := filepath.Glob(filepath.Join(x.Env[project.EnvDataDir], "*", "buffer.db"))
		if len(found) != 1 {
			t.Fatalf("inboxes: %v", found)
		}
		return found[0]
	}
	for _, tt := range []struct {
		name, what, says, next string
		breaks                 func(t *testing.T, x *testCLI, home string)
	}{
		{"not on PATH", "Program", "not there", "to PATH", func(t *testing.T, x *testCLI, home string) {
			x.Started = func(context.Context) (string, string, error) { return "", "", errors.New("not found") }
		}},
		{"two versions", "Program", "v0.0.1", "update both", func(t *testing.T, x *testCLI, home string) {
			x.Started = func(context.Context) (string, string, error) { return "/old/x", "v0.0.1", nil }
		}},
		{"does not start", "Program", "does not start", "again", func(t *testing.T, x *testCLI, home string) {
			x.Started = func(context.Context) (string, string, error) { return "/old/x", "", errors.New("bad format") }
		}},
		{"hooks deleted", "Claude Code", "settings.json", "bycatch setup", func(t *testing.T, x *testCLI, home string) {
			write(t, "{}\n", home, ".claude", "settings.json")
		}},
		{"settings that cannot be read", "Claude Code", "settings.json", "mend that file", func(t *testing.T, x *testCLI, home string) {
			write(t, "{\"hooks\": {\n", home, ".claude", "settings.json")
		}},
		{"hooks turned off", "Claude Code", "turn off all hooks", "disableAllHooks", func(t *testing.T, x *testCLI, home string) {
			os.MkdirAll(filepath.Join(x.Dir, ".claude"), 0o755)
			write(t, `{"disableAllHooks": true}`, x.Dir, ".claude", "settings.local.json")
		}},
		{"hooks of Codex deleted", "Codex", "hooks.json", "bycatch setup", func(t *testing.T, x *testCLI, home string) {
			if err := os.Remove(filepath.Join(home, ".codex", "hooks.json")); err != nil {
				t.Fatal(err)
			}
		}},
		{"damaged inbox", "Inbox", "not a database", "from a copy", func(t *testing.T, x *testCLI, home string) {
			write(t, strings.Repeat("no database ", 500), inboxOf(t, x))
		}},
		{"rules that cannot be read", "Rules", "", "", func(t *testing.T, x *testCLI, home string) {
			write(t, "[kinds\n", project.ComputerRules(x.Env[project.EnvDataDir]))
		}},
		{"address of a server", "Inbox", "", "", func(t *testing.T, x *testCLI, home string) {
			x.Env[project.EnvServer] = "nonsense"
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			x, home := checkCLI(t)
			tt.breaks(t, x, home)
			res := x.check(t)
			got := res.part(t, tt.what)
			if res.Works || got.State != checkProblem || !strings.Contains(got.Says, tt.says) || !strings.Contains(got.Next, tt.next) {
				t.Errorf("%+v", got)
			}
			for _, r := range res.Checks {
				if r.State == checkProblem && r.What != tt.what {
					t.Errorf("another problem: %+v", r)
				}
			}
		})
	}
}

// GitHub is a place like Linear: only the agent can say whether it reaches it.
func TestCheckLeavesGitHubToTheAgent(t *testing.T) {
	x, _ := checkCLI(t)
	x.run("setup", "--tasks", "github", "--ask-first", "none")
	res := x.check(t)
	if got := res.part(t, "Task, idea"); !res.Works || got.State != checkUnseen || !strings.Contains(got.Says, "GitHub Issues") || !strings.Contains(got.Next, "ask your agent") {
		t.Errorf("%+v", got)
	}
}

func TestCheckWhereNothingIsSetUp(t *testing.T) {
	x, _ := newSetupCLI(t)
	x.Started = func(context.Context) (string, string, error) { return "/usr/bin/x", Version, nil }
	res := x.check(t)
	if got := res.part(t, "Setup"); res.Works || len(res.Checks) != 2 || got.Next != "run `bycatch setup`" {
		t.Errorf("%+v", res)
	}
}

func TestCheckOutsideOfAProject(t *testing.T) {
	x, _ := checkCLI(t)
	x.Dir = t.TempDir()
	if got := x.check(t); !got.Works || got.part(t, "Inbox").State != checkUnseen {
		t.Errorf("%+v", got)
	}
}

// A repository with files of its own is held against `init`, and one harness is enough.
func TestCheckARepositoryWithItsOwnFiles(t *testing.T) {
	x, home := newSetupCLI(t)
	x.Dir = filepath.Join(t.TempDir(), "secret-project")
	os.MkdirAll(filepath.Join(x.Dir, ".git"), 0o755)
	x.Started = func(context.Context) (string, string, error) { return "/usr/bin/x", Version, nil }
	if r := x.run("init", "--only", "claude", "--tasks", "files"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	res := x.check(t)
	if got := res.part(t, "Codex"); !res.Works || res.part(t, "Claude Code").State != checkOK || got.State != checkOpen || !strings.Contains(got.Next, "bycatch init") {
		t.Errorf("%+v\n%s", res, home)
	}
	if err := os.WriteFile(filepath.Join(x.Dir, ".claude", "settings.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := x.check(t).part(t, "Claude Code"); got.State != checkProblem || !strings.Contains(got.Next, "bycatch init") {
		t.Errorf("%+v", got)
	}
}

// letIn is a person's word for the repository, after a look that the server is not asked before it.
func (x *testCLI) letIn(t *testing.T) {
	t.Helper()
	if got := x.check(t).part(t, "Inbox"); got.State != checkProblem || got.Code != string(api.CodeRefused) || !strings.Contains(got.Next, project.LetInCommand()) {
		t.Errorf("before a person's word: %+v", got)
	}
	cfg, err := project.Load(x.Env, x.Dir, project.Host{Name: "h", User: "u"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cfg.LetIn(); err != nil {
		t.Fatal(err)
	}
}

// A server that refuses the key, one that is gone, and one with a repository that nobody let in.
func TestCheckTheServer(t *testing.T) {
	answer := http.StatusUnauthorized
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(answer)
		json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": "unauthorized", "message": "the key is not known"}})
	}))
	x, _ := checkCLI(t)
	x.RealClient = true
	x.Env[project.EnvServer], x.Env[project.EnvToken] = server.URL, checkToken
	x.letIn(t)
	if got := x.check(t).part(t, "Inbox"); got.State != checkProblem || got.Code != string(api.CodeUnauthorized) {
		t.Errorf("a wrong key: %+v", got)
	}
	server.Close()
	if got := x.check(t).part(t, "Inbox"); got.State != checkProblem || got.Code != string(api.CodeUnavailable) {
		t.Errorf("a server that is gone: %+v", got)
	}
	x.Env["CODEX_SANDBOX"] = "seatbelt"
	if got := x.check(t).part(t, "Inbox"); !strings.Contains(got.Next, "outside the sandbox") {
		t.Errorf("in the sandbox: %+v", got)
	}
}

// A computer that is connected to an account: it works, its key was taken back on the account page,
// and the connection cannot be read, which must not look like an inbox on this computer.
func TestCheckTheAccount(t *testing.T) {
	known := true
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !known {
			w.WriteHeader(http.StatusUnauthorized)
			json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": "unauthorized", "message": "the key is not known"}})
			return
		}
		w.Write([]byte(`{"result":{}}`))
	}))
	defer server.Close()
	x, _ := checkCLI(t)
	x.RealClient = true
	delete(x.Env, project.EnvServer)
	data := x.Env[project.EnvDataDir]
	if err := project.WriteLogin(data, project.Login{Server: server.URL, People: server.URL, Key: checkToken, Name: "laptop"}); err != nil {
		t.Fatal(err)
	}
	x.letIn(t)
	if got := x.check(t).part(t, "Inbox"); got.State != checkOK || !strings.Contains(got.Says, "your account") {
		t.Errorf("connected: %+v", got)
	}
	known = false
	if got := x.check(t).part(t, "Inbox"); got.State != checkProblem || !strings.Contains(got.Next, "bycatch login") {
		t.Errorf("the key was taken back: %+v", got)
	}
	if err := os.WriteFile(project.LoginPath(data), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	res := x.check(t)
	if got := res.part(t, "Inbox"); res.Works || got.State != checkProblem || !strings.Contains(got.Next, "bycatch login") {
		t.Errorf("a damaged connection: %+v", got)
	}
}

// Who left an agent out of the setup did so on purpose, and it is not started to be asked (issue 367).
func TestCheckLetsAnAgentBeLeftOut(t *testing.T) {
	for only, left := range map[string]string{"claude": "Codex", "codex": "Claude Code"} {
		x, _ := checkCLI(t, "--only", only)
		x.CodexHooks = func(ctx context.Context, dir string) (json.RawMessage, error) {
			if only == "claude" {
				t.Error("Codex was started")
			}
			return codexAnswers(codexSays("", "trusted"))(ctx, dir)
		}
		res := x.check(t)
		if got := res.part(t, left); !res.Works || got.State != checkOpen || got.Code != "not set up" || got.Next == "" {
			t.Errorf("--only %s: %s\n%+v", only, res.Summary, got)
		}
	}
}

// Codex writes into its folder when it is asked.
func TestCheckDoesNotStartACodexWithoutOurPlugin(t *testing.T) {
	x, home := newSetupCLI(t)
	if err := os.MkdirAll(filepath.Join(home, ".codex"), 0o755); err != nil {
		t.Fatal(err)
	}
	x.CodexHooks = func(context.Context, string) (json.RawMessage, error) {
		t.Error("Codex was started")
		return nil, nil
	}
	x.run("check")
}
