package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"go/parser"
	"go/token"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/client"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// Main is the binary's whole behaviour: arguments, streams and environment in, an exit
// code out.
func TestMainEntryPoint(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Main([]string{"version", "--json"}, strings.NewReader(""), &stdout, &stderr, []string{"HOME=/nonexistent", "PATH=/bin"})
	var res api.VersionResult
	oneJSON(t, stdout.String(), &res)
	if code != api.ExitOK || res.Name != brand.Name || res.Version != Version || stderr.Len() != 0 {
		t.Errorf("exit %d, result %+v, stderr %q", code, res, stderr.String())
	}

	stdout.Reset()
	code = Main([]string{"no-such-command"}, strings.NewReader(""), &stdout, &stderr, nil)
	if code != api.ExitUsage || stdout.Len() != 0 || !strings.HasPrefix(stderr.String(), "error: unknown command") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
}

func TestRouting(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		wantCode int
		wantErr  string // on stderr
		wantHint string
	}{
		{"an unknown command names the nearest", []string{"clam"}, api.ExitUsage, `unknown command "clam"`, "the nearest command is " + brand.Cmd("claim")},
		{"an abbreviation", []string{"ver"}, api.ExitUsage, `unknown command "ver"`, brand.Cmd("version")},
		{"an unknown command offers the root help", []string{"frobnicate"}, api.ExitUsage, `unknown command "frobnicate"`, "  try: " + brand.Cmd("--help")},
		{"a flag before the command", []string{"--limit", "5", "query", "x"}, api.ExitUsage, "the command comes first", brand.Cmd("query")},
		{"a flag and no command", []string{"--verbose"}, api.ExitUsage, "unknown flag --verbose before a command", brand.Cmd("--help")},
		{"an empty command", []string{""}, api.ExitUsage, `unknown command ""`, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			x := newTestCLI(t)
			r := x.run(tt.args...)
			if r.Code != tt.wantCode || r.Stdout != "" {
				t.Errorf("exit %d, stdout %q", r.Code, r.Stdout)
			}
			if !strings.Contains(r.Stderr, "error: "+tt.wantErr) || !strings.Contains(r.Stderr, tt.wantHint) {
				t.Errorf("stderr %q; want %q and a hint with %q", r.Stderr, tt.wantErr, tt.wantHint)
			}
			if len(x.Fake.Calls) != 0 {
				t.Errorf("an operation ran")
			}
		})
	}

	t.Run("--json may come before the command", func(t *testing.T) {
		x := newTestCLI(t)
		x.Fake.reply(api.OpQuery, api.QueryResult{Columns: []string{"n"}, Rows: [][]any{{1}}})
		r := x.run("--json", "query", "SELECT 1")
		var res api.QueryResult
		oneJSON(t, r.Stdout, &res)
		if r.Code != api.ExitOK || len(res.Rows) != 1 {
			t.Errorf("exit %d, stdout %q", r.Code, r.Stdout)
		}
	})
}

// A command acts as the project and the identity the environment and the working
// directory give it, and its client is closed when it returns.
func TestCommandsUseTheResolvedConfiguration(t *testing.T) {
	x := newTestCLI(t)
	delete(x.Env, project.EnvProject)
	x.Env[project.EnvClaimTTL] = "90m"
	x.Env[project.EnvWebhookURL] = "http://127.0.0.1:9/hook"
	sub := filepath.Join(x.Dir, "repo", "pkg", "deep")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(x.Dir, "repo", brand.ProjectFile())
	if err := os.WriteFile(file, []byte(`project = "myrepo-3fa9"`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	x.Dir = sub

	x.Fake.reply(api.OpQuery, api.QueryResult{Columns: []string{"n"}})
	if r := x.run("query", "SELECT 1"); r.Code != api.ExitOK {
		t.Fatalf("exit %d, stderr %q", r.Code, r.Stderr)
	}
	if len(x.Opened) != 1 {
		t.Fatalf("%d clients were opened, want 1", len(x.Opened))
	}
	cfg := x.Opened[0]
	if cfg.Project != "myrepo-3fa9" || cfg.Root != filepath.Dir(file) || cfg.File != file {
		t.Errorf("project %q, root %q, file %q", cfg.Project, cfg.Root, cfg.File)
	}
	if want := (api.Meta{Actor: testActor, Kind: api.KindAgent, Session: testSession}); cfg.Meta != want {
		t.Errorf("identity = %+v, want %+v", cfg.Meta, want)
	}
	if cfg.ClaimTTL.String() != "1h30m0s" || cfg.WebhookURL != "http://127.0.0.1:9/hook" || cfg.Server != "" {
		t.Errorf("ttl %v, webhook %q, server %q", cfg.ClaimTTL, cfg.WebhookURL, cfg.Server)
	}
	if x.Fake.Closed != 1 {
		t.Errorf("the client was closed %d times, want once", x.Fake.Closed)
	}
}

// A command can act for another directory and identity than its own: the harness hook
// is told both on stdin.
func TestClientForAnotherConfiguration(t *testing.T) {
	x := newTestCLI(t)
	other := &project.Config{Project: "elsewhere", Meta: api.Meta{Actor: "codex", Kind: api.KindAgent, Session: "from-stdin"}}
	hookLike := &Command{Name: "hooklike", Help: "usage: {cmd} hooklike", Run: func(c *Context) error {
		cl, err := c.Client(other)
		if err != nil {
			return err
		}
		return cl.Call(c.Context(), api.OpSessionEnd, api.SessionEndArgs{Reason: "other"}, &api.SessionEndResult{})
	}}
	if r := x.runCmd(hookLike); r.Code != api.ExitOK {
		t.Fatalf("exit %d, stderr %q", r.Code, r.Stderr)
	}
	if len(x.Opened) != 1 || x.Opened[0] != other {
		t.Errorf("clients opened with %+v", x.Opened)
	}
	if call := x.Fake.only(t); call.Op != api.OpSessionEnd || call.Args != `{"reason":"other"}` {
		t.Errorf("call = %+v", call)
	}
	if x.Fake.Closed != 1 {
		t.Errorf("the client was closed %d times, want once", x.Fake.Closed)
	}
}

// ConfigAt resolves another directory's project with this invocation's environment.
func TestConfigAt(t *testing.T) {
	x := newTestCLI(t)
	delete(x.Env, project.EnvProject)
	other := filepath.Join(x.Dir, "other-checkout", "sub")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(x.Dir, "other-checkout", brand.ProjectFile())
	if err := os.WriteFile(file, []byte(`project = "other-77aa"`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var here, there, relative *project.Config
	var hereErr, thereErr, relErr error
	cmd := &Command{Name: "where", Help: "usage: {cmd} where", Run: func(c *Context) error {
		here, hereErr = c.Config()
		there, thereErr = c.ConfigAt(other)
		relative, relErr = c.ConfigAt("other-checkout")
		return nil
	}}
	if r := x.runCmd(cmd); r.Code != api.ExitOK {
		t.Fatalf("exit %d", r.Code)
	}
	if e, ok := hereErr.(*api.Error); !ok || e.Code != api.CodeNotFound || here != nil {
		t.Errorf("the command's own directory has no project: got %+v, %v", here, hereErr)
	}
	if thereErr != nil || there.Project != "other-77aa" || there.Root != filepath.Dir(file) || there.Meta.Session != testSession {
		t.Errorf("ConfigAt(absolute) = %+v, %v", there, thereErr)
	}
	if relErr != nil || relative.Project != "other-77aa" {
		t.Errorf("ConfigAt(relative) = %+v, %v", relative, relErr)
	}
}

// Without an injected client the configuration picks the transport: the local store,
// or the server it names.
func TestDefaultClientFollowsTheConfiguration(t *testing.T) {
	meta := api.Meta{Actor: "ana", Kind: api.KindPerson, Session: "s"}
	app := &App{Env: project.Env{}}

	local, err := app.newClient(&project.Config{Project: "demo", Meta: meta, DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer local.Close()
	if _, ok := local.(*client.Local); !ok {
		t.Errorf("no server configured: client is %T, want *client.Local", local)
	}

	remote, err := app.newClient(&project.Config{Project: "demo", Meta: meta, Server: "http://127.0.0.1:1", Token: "t"})
	if err != nil {
		t.Fatal(err)
	}
	defer remote.Close()
	if _, ok := remote.(*client.HTTP); !ok {
		t.Errorf("a server configured: client is %T, want *client.HTTP", remote)
	}
}

// The whole path to a server, in one process: environment, configuration, HTTP client,
// bearer token, envelope, result, text.
func TestCommandThroughAServer(t *testing.T) {
	var got struct {
		path, auth string
		body       api.Request
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.path, got.auth = r.URL.Path, r.Header.Get("Authorization")
		json.NewDecoder(r.Body).Decode(&got.body)
		if strings.Contains(string(got.body.Args), "boom") {
			w.WriteHeader(http.StatusConflict)
			io.WriteString(w, `{"error":{"code":"conflict","message":"not now","hints":["later"]}}`)
			return
		}
		io.WriteString(w, `{"result":{"columns":["n"],"rows":[[7]]}}`)
	}))
	defer srv.Close()

	x := newTestCLI(t)
	x.Env[project.EnvServer] = srv.URL
	x.Env[project.EnvToken] = "sesame"
	run := func(args ...string) result {
		var stdout, stderr lockedBuffer
		app := x.app(args, &stdout, &stderr)
		app.Client = nil // the real client
		code := app.Run(context.Background())
		return result{Code: code, Stdout: stdout.String(), Stderr: stderr.String()}
	}

	r := run("query", "SELECT 7 AS n")
	if r.Code != api.ExitOK || r.Stdout != "n\n7\n" || r.Stderr != "" {
		t.Errorf("exit %d, stdout %q, stderr %q", r.Code, r.Stdout, r.Stderr)
	}
	if got.path != "/v1/"+testProject+"/query" || got.auth != "Bearer sesame" {
		t.Errorf("request: %s, Authorization %q", got.path, got.auth)
	}
	if want := (api.Meta{Actor: testActor, Kind: api.KindAgent, Session: testSession}); got.body.Meta != want || string(got.body.Args) != `{"sql":"SELECT 7 AS n"}` {
		t.Errorf("envelope: %+v %s", got.body.Meta, got.body.Args)
	}

	r = run("query", "boom")
	if r.Code != api.ExitConflict || r.Stdout != "" || r.Stderr != "error: not now\n  try: later\n" {
		t.Errorf("an error from the server: exit %d, stdout %q, stderr %q", r.Code, r.Stdout, r.Stderr)
	}

	// The data directory is not touched when a server is used.
	if _, err := os.Stat(x.Env[project.EnvDataDir]); !os.IsNotExist(err) {
		t.Errorf("the local data directory was created although a server is configured")
	}
}

// A panic in a command is a bug, but the caller still gets a readable error, a hint and
// exit 1; in --json mode, the error document.
func TestPanicIsReportedAsAnError(t *testing.T) {
	registry["boom"] = &Command{Name: "boom", Help: "usage: {cmd} boom", Run: func(c *Context) error {
		c.Printf("partial output\n")
		var m map[string]int
		m["x"] = 1 // panics
		return nil
	}}
	defer delete(registry, "boom")

	x := newTestCLI(t)
	r := x.run("boom")
	if r.Code != api.ExitFailure || !strings.Contains(r.Stderr, "error: "+brand.Title+" failed unexpectedly: assignment to entry in nil map") || !strings.Contains(r.Stderr, "  try: ") {
		t.Errorf("exit %d, stderr %q", r.Code, r.Stderr)
	}
	if strings.Contains(r.Stderr, "goroutine") {
		t.Errorf("a stack trace was printed without being asked for:\n%s", r.Stderr)
	}

	r = x.run("boom", "--json")
	if e := errorDoc(t, r.Stdout); e.Code != api.CodeInternal || r.Code != api.ExitFailure || len(e.Hints) == 0 {
		t.Errorf("exit %d, error %+v", r.Code, e)
	}

	x.Env[brand.Env("DEBUG")] = "1"
	if r = x.run("boom"); !strings.Contains(r.Stderr, "goroutine") {
		t.Errorf("with the debug variable set the stack should be printed:\n%s", r.Stderr)
	}
}

// A test clock that is named but cannot be read is a hard error, never a fall back to
// the wall clock, and it says which file.
func TestBrokenTestClockIsAHardError(t *testing.T) {
	dir := t.TempDir()
	garbage := filepath.Join(dir, "garbage")
	if err := os.WriteFile(garbage, []byte("half past nine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, path := range map[string]string{"missing": filepath.Join(dir, "missing"), "garbage": garbage} {
		for _, args := range [][]string{{"version"}, {"query", "SELECT 1"}, {"query", "SELECT 1", "--json"}} {
			var stdout, stderr bytes.Buffer
			app := &App{
				Args: args, Stdout: &stdout, Stderr: &stderr, Dir: dir,
				Env: project.Env{project.EnvClockFile: path, project.EnvProject: "demo", project.EnvDataDir: filepath.Join(dir, "data"), project.EnvActor: "ana"},
			}
			code := app.Run(context.Background())
			text := stdout.String() + stderr.String()
			// A JSON document spells the backslashes of a Windows path doubled.
			spelled := path
			if args[len(args)-1] == "--json" {
				spelled = jsonText(t, path)
			}
			if code != api.ExitUsage || !strings.Contains(text, "the test clock cannot be read") || !strings.Contains(text, spelled) || !strings.Contains(text, project.EnvClockFile) {
				t.Errorf("%s clock, %v: exit %d\n%s", name, args, code, text)
			}
			if strings.Contains(text, "goroutine") {
				t.Errorf("%s clock, %v: a stack trace was printed\n%s", name, args, text)
			}
		}
	}
}

// Output that cannot be written is a failure, not a silent success.
func TestStdoutThatCannotBeWritten(t *testing.T) {
	var stderr bytes.Buffer
	app := &App{
		Args:   []string{"version"},
		Stdout: writerFunc(func(p []byte) (int, error) { return 0, errors.New("pipe closed") }),
		Stderr: &stderr,
		Env:    project.Env{},
		Dir:    t.TempDir(),
	}
	if code := app.Run(context.Background()); code != api.ExitFailure || !strings.Contains(stderr.String(), "cannot write the output: pipe closed") {
		t.Errorf("exit %d, stderr %q", code, stderr.String())
	}
}

// The working directory defaults to the process's own.
func TestWorkingDirectoryDefault(t *testing.T) {
	var seen string
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	// An absolute path needs a drive letter on Windows; the root of the working
	// directory's volume is absolute on every platform.
	absFile := filepath.Join(filepath.VolumeName(wd)+string(filepath.Separator), "abs", "file")
	registry["where"] = &Command{Name: "where", Help: "usage: {cmd} where", Run: func(c *Context) error {
		seen = c.Dir
		c.Printf("%s|%s\n", c.Path("rel/file"), c.Path(absFile))
		return nil
	}}
	defer delete(registry, "where")

	var stdout bytes.Buffer
	app := &App{Args: []string{"where"}, Stdout: &stdout, Stderr: io.Discard, Env: project.Env{}}
	if code := app.Run(context.Background()); code != api.ExitOK || seen != wd {
		t.Errorf("exit %d, Dir %q, want %q", code, seen, wd)
	}
	if want := filepath.Join(wd, "rel", "file") + "|" + absFile + "\n"; stdout.String() != want {
		t.Errorf("Path: %q, want %q", stdout.String(), want)
	}
}

// Dependency rules of DESIGN section 1 for this package: the command line never imports
// the core or the store (the local client owns that), and only the digest push touches
// the network.
func TestImportRules(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no Go files found in the package directory")
	}
	module := "github.com/ostrenkiy/" + brand.Name
	fset := token.NewFileSet()
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range f.Imports {
			path, _ := strconv.Unquote(imp.Path.Value)
			switch {
			case path == module+"/internal/core" || path == module+"/internal/store":
				t.Errorf("%s imports %s: the command line reaches the core only through a client", name, path)
			case (path == "net" || path == "net/http") && name != "cmd_digest.go":
				t.Errorf("%s imports %s: only the digest push (cmd_digest.go) touches the network from here", name, path)
			}
		}
	}
}

// homeNotSet is what the data directory's error says when no home directory is set: it
// names the variable the running platform looks for.
func homeNotSet() string {
	_, variable := project.HomeDirOn(runtime.GOOS, project.Env{})
	return variable + " is not set"
}

// jsonText is s as a JSON document spells it inside a string.
func jsonText(t *testing.T, s string) string {
	t.Helper()
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return string(b[1 : len(b)-1])
}
