package cli

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/spf13/pflag"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/client"
	"github.com/ostrenkiy/bycatch/internal/clock"
	"github.com/ostrenkiy/bycatch/internal/home"
	"github.com/ostrenkiy/bycatch/internal/home/hometest"
	"github.com/ostrenkiy/bycatch/internal/loop"
	"github.com/ostrenkiy/bycatch/internal/project"
	"github.com/ostrenkiy/bycatch/internal/rules"
	"github.com/ostrenkiy/bycatch/internal/rules/rulestest"
)

// This file is the harness every command's tests use. A test builds a testCLI, tells
// the fake client what a server would answer, runs a command line and looks at the exit
// code, the two streams and the operations the command called:
//
//	withFetch(t)
//	x := newTestCLI(t)
//	x.Fake.reply(opFetch, fetched{Columns: []string{"n"}, Rows: [][]any{{1}}})
//	r := x.run("fetch", "SELECT 1", "--limit", "5")
//	// r.Code, r.Stdout, r.Stderr; x.Fake.Calls[0].Op, x.Fake.Calls[0].Args (JSON)

// fetch is a command for the tests of what all commands share: it asks a server for rows and prints
// them. No real command is as plain. A test that wants it calls withFetch.
const opFetch = "fetch"

type fetched struct {
	Columns []string `json:"columns"`
	Rows    [][]any  `json:"rows"`
}

func withFetch(t *testing.T) {
	registry["fetch"] = &Command{
		Name: "fetch", Summary: "rows from a server", Help: "usage: {cmd} fetch TEXT [--limit N]\n",
		Flags: func(f *pflag.FlagSet) { f.Int("limit", 0, "") },
		Run: func(c *Context) error {
			args := map[string]any{"text": c.Args().Text("text"), "limit": c.Count("limit")}
			if err := c.Err(); err != nil {
				return err
			}
			cfg, err := c.Config()
			if err != nil {
				return err
			}
			cl, err := c.Client(cfg)
			if err != nil {
				return err
			}
			var res fetched
			if err := cl.Call(c.Context(), opFetch, args, &res); err != nil {
				return err
			}
			if c.JSON {
				return c.PrintJSON(res)
			}
			var t table
			t.add(res.Columns...)
			for _, row := range res.Rows {
				cells := make([]string, len(row))
				for i, v := range row {
					cells[i] = fmt.Sprint(v)
				}
				t.add(cells...)
			}
			c.Printf("%s", t.String())
			return nil
		},
	}
	t.Cleanup(func() { delete(registry, "fetch") })
}

// testNow is the time of every test invocation unless a test moves it.
var testNow = time.Date(2026, 1, 5, 14, 10, 0, 0, time.UTC)

// testCLI is the world one command line runs in: a faked environment and working
// directory, a fixed clock, and a fake client in place of a server.
type testCLI struct {
	t *testing.T

	Env   project.Env  // starts with a project and an identity; add or delete freely
	Dir   string       // the working directory, an empty temp dir
	Stdin string       // what the command reads on stdin
	Now   time.Time    // what the clock says
	Host  project.Host // what the machine looks like to identity
	Fake  *fakeClient  // answers operations

	// Opened lists the configurations clients were opened with, in order: the way to
	// check which project and identity a command acted as.
	Opened []*project.Config
	// Client opens a client in place of the fake one, for a test with a server of its own.
	Client func(*project.Config) (client.Client, error)

	// StopAfterLine ends the invocation's context once the command has written a full
	// line to stdout. It is how a test stops a command that runs until interrupted
	// (serve) after it has said that it is ready.
	StopAfterLine bool

	// System is the operating system that what an agent reads is written for; Linux unless a test
	// moves it, so that no test depends on the machine.
	System string

	// Zone is the time zone a calendar day is taken in; UTC unless a test moves it, so
	// that no test depends on where the machine stands.
	Zone *time.Location

	// OnPath is whether a program that is looked for is there, and Interactive whether a person
	// can be asked.
	OnPath, Interactive bool

	// Started is the program on PATH; without it the one that runs is there.
	Started func(context.Context) (path, version string, err error)

	// Newest is what the download page says; without one a test that asks it fails.
	Newest func(context.Context) (string, error)

	// Screen is the width of the terminal that stdout is; 0 is none.
	Screen int

	// RealClient reaches the server that the environment names.
	RealClient bool

	// Browse is the person's browser. Without one a page cannot be opened.
	Browse func(page string) bool

	// CodexHooks is what Codex answers about its hooks. Without one there is no Codex to ask.
	CodexHooks func(ctx context.Context, dir string) (json.RawMessage, error)

	// Real sends to the homes of the list and not to the fakes.
	Real bool

	// Homes are the homes a repository on the loop sends to, by the name the rules file
	// gives the kind of home ("tracker", "markdown"). They are always fakes: no
	// test of this package writes a doc or sends anything.
	Homes map[string]*hometest.Fake
}

func (x *testCLI) newest(ctx context.Context) (string, error) {
	if x.Newest == nil {
		x.t.Error("the download page was asked")
		return "", context.Canceled
	}
	return x.Newest(ctx)
}

func (x *testCLI) zone() *time.Location {
	if x.Zone != nil {
		return x.Zone
	}
	return time.UTC
}

// home returns the fake home of one kind of home, made on first use.
func (x *testCLI) home(name string) *hometest.Fake {
	if x.Homes[name] == nil {
		x.Homes[name] = &hometest.Fake{}
	}
	return x.Homes[name]
}

// onLoop switches the test's repository to the loop: it writes the preset rules file
// into the working directory, which is where the project is taken to be.
func (x *testCLI) onLoop() {
	x.t.Helper()
	if err := os.WriteFile(rules.Path(x.Dir), []byte(rulestest.Chosen()), 0o644); err != nil {
		x.t.Fatal(err)
	}
}

// The identity and project of a default testCLI.
const (
	testProject = "demo"
	testActor   = "tester"
	testSession = "s-1"
)

// Most tests run one hook several times, each as an event of its own.
func init() { hookOnceFor = 0 }

func newTestCLI(t *testing.T) *testCLI {
	t.Helper()
	tmp := t.TempDir()
	return &testCLI{
		t: t,
		Env: project.Env{
			project.EnvProject:   testProject,
			project.EnvActor:     testActor,
			project.EnvActorKind: api.KindAgent,
			project.EnvSession:   testSession,
			project.EnvDataDir:   filepath.Join(tmp, "data"),
			"HOME":               filepath.Join(tmp, "home"),
		},
		Dir:   tmp,
		Now:   testNow,
		Host:  project.Host{Name: "testhost", User: "osuser"},
		Fake:  &fakeClient{},
		Homes: map[string]*hometest.Fake{},
	}
}

// result is what one command line produced.
type result struct {
	Code   int
	Stdout string
	Stderr string
}

// run executes a command line through the same entry point as the binary.
func (x *testCLI) run(args ...string) result {
	x.t.Helper()
	return x.exec(func(a *App, ctx context.Context) int { return a.Run(ctx) }, args)
}

// runCmd executes args against a command that is not in the registry, for tests of the
// framework itself.
func (x *testCLI) runCmd(cmd *Command, args ...string) result {
	x.t.Helper()
	return x.exec(func(a *App, ctx context.Context) int {
		out := newOutput(a.Stdout)
		code := a.runCommand(ctx, cmd, args, out, out.behind(a.Stderr))
		out.flush()
		return code
	}, args)
}

func (x *testCLI) exec(run func(*App, context.Context) int, args []string) result {
	x.t.Helper()
	var stdout, stderr lockedBuffer
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if x.StopAfterLine {
		stdout.onLine = cancel
	}
	code := run(x.app(args, &stdout, &stderr), ctx)
	return result{Code: code, Stdout: stdout.String(), Stderr: stderr.String()}
}

// app builds the invocation for one command line.
func (x *testCLI) app(args []string, stdout, stderr io.Writer) *App {
	host := x.Host
	browse := x.Browse
	if browse == nil {
		browse = func(string) bool { return false }
	}
	codex := x.CodexHooks
	if codex == nil {
		codex = func(context.Context, string) (json.RawMessage, error) { return nil, errors.New("no codex") }
	}
	app := &App{
		Browse: browse, CodexHooks: codex,
		Args:   args,
		Stdin:  strings.NewReader(x.Stdin),
		Stdout: stdout,
		Stderr: stderr,
		Env:    x.Env,
		Dir:    x.Dir,
		Clock:  clock.Fixed(x.Now),
		Host:   &host,
		Screen: func() int { return x.Screen },
		Client: func(cfg *project.Config) (client.Client, error) {
			x.Opened = append(x.Opened, cfg)
			if x.Client != nil {
				return x.Client(cfg)
			}
			return x.Fake, nil
		},
		Homes: func(*rules.Rules) loop.Homes {
			return func(k rules.Kind) (home.Home, error) {
				return x.home(k.Home), nil
			}
		},
		Zone:        x.zone(),
		System:      cmp.Or(x.System, "linux"),
		Has:         func(string) bool { return x.OnPath },
		Interactive: func() bool { return x.Interactive },
		Started:     x.Started,
		Newest:      x.newest,
	}
	if x.RealClient {
		app.Client = nil
	}
	if x.Real {
		app.Homes = nil
	}
	return app
}

// running is a command line that has been started and not yet stopped.
type running struct {
	t      *testing.T
	stdout lockedBuffer
	stderr lockedBuffer
	cancel context.CancelFunc
	done   chan int
}

// start runs a command line in the background, for a command that runs until it is
// interrupted. stop interrupts it and returns what it produced.
func (x *testCLI) start(args ...string) *running {
	x.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	r := &running{t: x.t, cancel: cancel, done: make(chan int, 1)}
	app := x.app(args, &r.stdout, &r.stderr)
	go func() { r.done <- app.Run(ctx) }()
	x.t.Cleanup(cancel)
	return r
}

// waitLine waits until stdout holds a complete line and returns it without the newline.
// If the command ends first, the test fails with what it wrote.
func (r *running) waitLine() string {
	r.t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		if line, _, ok := strings.Cut(r.stdout.String(), "\n"); ok {
			return line
		}
		select {
		case code := <-r.done:
			r.done <- code
			if line, _, ok := strings.Cut(r.stdout.String(), "\n"); ok {
				return line
			}
			r.t.Fatalf("the command ended (exit %d) before it printed a line\nstdout: %s\nstderr: %s", code, r.stdout.String(), r.stderr.String())
		case <-time.After(5 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			r.t.Fatalf("no line on stdout after 15s\nstderr: %s", r.stderr.String())
		}
	}
}

// stop interrupts the command and waits for it.
func (r *running) stop() result {
	r.t.Helper()
	r.cancel()
	select {
	case code := <-r.done:
		r.done <- code
		return result{Code: code, Stdout: r.stdout.String(), Stderr: r.stderr.String()}
	case <-time.After(15 * time.Second):
		r.t.Fatalf("the command did not stop within 15s of being interrupted")
		return result{}
	}
}

// lockedBuffer collects a stream. A command that serves writes from more than one
// goroutine, and a test may read while it runs.
type lockedBuffer struct {
	mu     sync.Mutex
	buf    bytes.Buffer
	onLine func() // called once, when the first complete line has been written
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	n, err := b.buf.Write(p)
	if b.onLine != nil && bytes.Contains(p, []byte("\n")) {
		b.onLine()
		b.onLine = nil
	}
	return n, err
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// fakeCall is one operation a command asked for.
type fakeCall struct {
	Op   string
	Args string // the arguments as JSON, exactly as the server would receive them
}

// fakeClient stands in for a server. Like the real client it carries arguments and
// results as JSON, so a command sees what it would see in production: a typed result
// decoded from JSON, or an *api.Error.
type fakeClient struct {
	Calls  []fakeCall
	Closed int
	runs   string // the version that the server says it runs

	// Answer, when set, decides every reply. Otherwise replies come from reply and
	// fail, and an operation with neither answers with an empty object.
	Answer func(op string, args json.RawMessage) (any, error)

	replies map[string]any
	errors  map[string]error
}

func (f *fakeClient) Version() string { return f.runs }

// reply makes op answer with result (any value that marshals to JSON).
func (f *fakeClient) reply(op string, result any) {
	if f.replies == nil {
		f.replies = map[string]any{}
	}
	f.replies[op] = result
}

// fail makes op fail with err.
func (f *fakeClient) fail(op string, err error) {
	if f.errors == nil {
		f.errors = map[string]error{}
	}
	f.errors[op] = err
}

// Call implements client.Client.
func (f *fakeClient) Call(_ context.Context, op string, args, result any) error {
	raw, err := encodeJSON(args, "")
	if err != nil {
		return api.Errorf(api.CodeInternal, "the test could not encode the arguments: %v", err)
	}
	raw = bytes.TrimSpace(raw)
	if string(raw) == "null" {
		raw = []byte("{}") // as the real clients send nil arguments
	}
	f.Calls = append(f.Calls, fakeCall{Op: op, Args: string(raw)})

	var answer any = map[string]any{}
	switch {
	case f.Answer != nil:
		if answer, err = f.Answer(op, raw); err != nil {
			return api.AsError(err)
		}
	case f.errors[op] != nil:
		return api.AsError(f.errors[op])
	case f.replies[op] != nil:
		answer = f.replies[op]
	}
	if result == nil {
		return nil
	}
	encoded, err := json.Marshal(answer)
	if err != nil {
		return api.Errorf(api.CodeInternal, "the test could not encode the reply: %v", err)
	}
	dec := json.NewDecoder(bytes.NewReader(encoded))
	dec.UseNumber()
	if err := dec.Decode(result); err != nil {
		return api.Errorf(api.CodeInternal, "the reply does not fit the result of %s: %v", op, err)
	}
	return nil
}

// Close implements client.Client.
func (f *fakeClient) Close() error { f.Closed++; return nil }

// only returns the single call a command made, failing the test if there was not
// exactly one.
func (f *fakeClient) only(t *testing.T) fakeCall {
	t.Helper()
	if len(f.Calls) != 1 {
		t.Fatalf("the command made %d calls, want 1: %+v", len(f.Calls), f.Calls)
	}
	return f.Calls[0]
}

// decodeArgs reads a call's arguments into v.
func (c fakeCall) decodeArgs(t *testing.T, v any) {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(c.Args))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		t.Fatalf("the arguments of %s do not fit %T: %v\n%s", c.Op, v, err, c.Args)
	}
}

// oneJSON checks that s is exactly one JSON document on one line, as --json promises,
// and decodes it into v.
func oneJSON(t *testing.T, s string, v any) {
	t.Helper()
	if !strings.HasSuffix(s, "\n") || strings.Count(s, "\n") != 1 {
		t.Fatalf("stdout should be one line ending in a newline, got %q", s)
	}
	dec := json.NewDecoder(strings.NewReader(s))
	dec.UseNumber()
	if err := dec.Decode(v); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, s)
	}
	if _, err := dec.Token(); err != io.EOF {
		t.Fatalf("stdout holds more than one JSON document: %s", s)
	}
}

// errorDoc decodes the {"error":{…}} document of a failed --json run.
func errorDoc(t *testing.T, stdout string) *api.Error {
	t.Helper()
	var doc map[string]json.RawMessage
	oneJSON(t, stdout, &doc)
	if len(doc) != 1 || doc["error"] == nil {
		t.Fatalf("stdout is not an error document: %s", stdout)
	}
	var e api.Error
	if err := json.Unmarshal(doc["error"], &e); err != nil {
		t.Fatalf("the error document does not decode: %v", err)
	}
	return &e
}
