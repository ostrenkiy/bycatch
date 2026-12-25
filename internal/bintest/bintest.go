// Package bintest is the harness for tests that drive the built binary: the acceptance
// scenarios, the concurrency test and the benchmark.
//
// A World is one backlog with a clock the test controls. Actors are identities with
// their own working directories, each holding the same project file, as worktrees of
// one repository would. In Local mode every actor's process opens the store directly;
// in Served mode a server process owns the store and the actors talk to it. A scenario
// is written once and run in both:
//
//	bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
//		a := w.Actor("claude-code", "agent", "sess-a")
//		b := w.Actor("codex", "agent", "sess-b")
//		a.Run("add", "Fix flaky login test", "--done-when", "passes 50 runs").OK()
//		var res api.ClaimResult
//		b.JSON(&res, "claim", "--next").OK()
//		w.Advance(9 * time.Hour)
//	})
//
// A local store is used only from a repository it is attached to (project.Admit), and
// the actors' directories are plain directories, each a repository of its own to that
// rule. So in Local mode the harness attaches every actor when it makes it: it puts the
// actor's directory on the record of the world's store, the way `init` does for a
// clone. That creates the directory of the store, with the record in it, before any
// command has run; the database is still created by the first command that uses it.
// The record is written whatever is there already. A store that a test wrote itself has
// none (internal/seed writes the database alone): the actors can use it all the same,
// whether they were made before it was written or after. Stranger makes the one kind of
// actor that is not attached. The variable that names a project is checked the same way
// inside a git repository and not outside one; the actors' directories are outside any,
// unless the tests keep their temp directory in a checkout. In Served mode nothing is recorded: the server lets in
// whoever holds its token.
//
// Processes get a small, fixed environment, never the test's own: nothing of the
// machine's harness variables, home directory or data directory leaks in. An actor made
// with Actor carries its identity in the tool's own variables; ClaudeCode and Codex make
// actors that carry only what those harnesses set, so the binary detects them itself.
//
// The binary is built once per test process. A package that uses the harness should
// hand its TestMain to Main, which removes the build afterwards:
//
//	func TestMain(m *testing.M) { bintest.Main(m) }
package bintest

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// Mode says how actors reach the store.
type Mode int

const (
	// Local: each process opens the project's SQLite file under the data directory.
	Local Mode = iota
	// Served: one server process owns the data directory; actors use HTTP.
	Served
)

func (m Mode) String() string {
	if m == Served {
		return "served"
	}
	return "local"
}

// Start is what the clock of a new World says: a fixed moment, so that every time a
// scenario sees is the same on every run.
var Start = time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)

// ProjectName is the project every World's project file names. Worlds do not share
// stores, so one name serves them all.
const ProjectName = "testrepo-0a1b"

// runTimeout bounds one command. Commands take milliseconds; a hang should fail the
// test that caused it, not the whole run's deadline.
const runTimeout = 60 * time.Second

// World is one backlog, its clock, and in Served mode its server.
type World struct {
	Mode    Mode
	Project string // the name in every actor's project file

	// DataDir holds the stores: the actors' own in Local mode, the server's in Served
	// mode. It does not exist until the server creates it, or in Local mode until the
	// first actor is made or a Stranger's command uses the store. The world's one
	// store is the file StorePath names, in the directory StoreDir names.
	DataDir string

	// Server and Token are the server's base URL and bearer token in Served mode;
	// both are empty in Local mode.
	Server string
	Token  string

	// ClockFile is the file the clock seam reads. Advance replaces it.
	ClockFile string

	t    testing.TB
	bin  string
	root string

	mu     sync.Mutex
	now    time.Time
	actors int

	// clientData is the data directory of an actor's process in Served mode, where it
	// would put a local store. Only the record of attached repositories is there.
	clientData string
}

// StoreDir is the directory of the world's store, <DataDir>/<Project>: the one place a
// sandbox has to be able to write for this backlog. In Served mode it exists once the
// server has used the store; in Local mode once an actor has been made (the record of
// attached repositories is in it) or a command has used the store.
func (w *World) StoreDir() string { return project.StoreDir(w.DataDir, w.Project) }

// StorePath is the SQLite file of the world's store, inside StoreDir. The core creates
// it on first use, never the harness; a test that seeds or inspects a store directly
// finds it here.
func (w *World) StorePath() string { return project.StorePath(w.DataDir, w.Project) }

// AttachedPath is the record of the repositories the world's local store is attached
// to, inside StoreDir: one line for every actor made with Actor, ClaudeCode or Codex.
func (w *World) AttachedPath() string { return project.AttachedPath(w.DataDir, w.Project) }

// NewWorld makes a fresh backlog for one test. Everything it creates lives under the
// test's temporary directory, and a server it starts is stopped when the test ends.
func NewWorld(t testing.TB, mode Mode) *World {
	t.Helper()
	return newWorld(t, mode, true)
}

// NewSharedWorld is NewWorld in Served mode with a server that shares the inbox of
// leftovers too (serve --inbox). Its actors are on one machine until a test gives one a
// data directory of its own (project.EnvDataDir).
func NewSharedWorld(t testing.TB) *World {
	t.Helper()
	return newWorld(t, Served, true, "--inbox")
}

// newWorld is NewWorld with the choice of whether a served world's server runs query
// (serve --allow-query). The scenarios use query in both modes, so NewWorld allows it.
func newWorld(t testing.TB, mode Mode, allowQuery bool, flags ...string) *World {
	t.Helper()
	root := t.TempDir()
	// The temp dir may be reached through a symlink (/var and /private/var on macOS);
	// resolve it so paths the binary prints compare equal to paths the test builds.
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	}
	w := &World{
		Mode:      mode,
		Project:   ProjectName,
		DataDir:   filepath.Join(root, "data"),
		ClockFile: filepath.Join(root, "clock"),
		t:         t,
		bin:       Binary(t),
		root:      root,
		now:       Start,
	}
	for _, dir := range []string{"home", "tmp", "actors"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatalf("%s: %v", brand.Name, err)
		}
	}
	w.writeClock()
	if mode == Served {
		w.clientData = filepath.Join(root, "client-data")
		w.startServer(allowQuery, flags...)
	}
	return w
}

// EachMode runs fn twice, as subtests "local" and "served", each with a World of its own.
func EachMode(t *testing.T, fn func(t *testing.T, w *World)) {
	t.Helper()
	for _, mode := range []Mode{Local, Served} {
		t.Run(mode.String(), func(t *testing.T) {
			fn(t, NewWorld(t, mode))
		})
	}
}

// Now is what the world's clock says.
func (w *World) Now() time.Time {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.now
}

// Advance moves the clock forward. Every process started afterwards sees the new time,
// and so does a running server, which reads the clock on every request.
func (w *World) Advance(d time.Duration) {
	w.t.Helper()
	w.mu.Lock()
	defer w.mu.Unlock()
	w.now = w.now.Add(d)
	w.writeClock()
}

// writeClock replaces the clock file by write-and-rename, so a reader sees the old time
// or the new one and never half a number.
func (w *World) writeClock() {
	w.t.Helper()
	tmp := w.ClockFile + ".next"
	if err := os.WriteFile(tmp, []byte(strconv.FormatInt(w.now.Unix(), 10)+"\n"), 0o644); err != nil {
		w.t.Fatalf("writing the clock: %v", err)
	}
	if err := os.Rename(tmp, w.ClockFile); err != nil {
		w.t.Fatalf("replacing the clock: %v", err)
	}
}

// baseEnv is the whole environment of a process the harness starts, before identity.
func (w *World) baseEnv() map[string]string {
	env := map[string]string{
		"PATH":               os.Getenv("PATH"),
		"HOME":               filepath.Join(w.root, "home"),
		"TMPDIR":             filepath.Join(w.root, "tmp"),
		project.EnvClockFile: w.ClockFile,
	}
	// Windows names the temporary directory in TMP and TEMP, and with neither set it
	// falls back to the Windows directory. It has no USERPROFILE here on purpose: the
	// program then takes HOME for the home directory, as the tests set it.
	if runtime.GOOS == "windows" {
		env["TMP"], env["TEMP"] = env["TMPDIR"], env["TMPDIR"]
	}
	return env
}

// ---------------------------------------------------------------------------------------
// Actors
// ---------------------------------------------------------------------------------------

// Actor is one identity working in one directory.
type Actor struct {
	// Dir is the actor's working directory. It holds the project file and nothing else;
	// a Stranger's also holds an empty .git directory.
	Dir string

	w  *World
	mu sync.Mutex
	// env is the actor's full environment: the world's, the identity and whatever Env added.
	env map[string]string
}

// Actor returns a new actor with the given identity and a working directory of its own.
// Two actors with the same identity are two checkouts used by one session.
func (w *World) Actor(name, kind, session string) *Actor {
	w.t.Helper()
	return w.newActor(name, map[string]string{
		project.EnvActor:     name,
		project.EnvActorKind: kind,
		project.EnvSession:   session,
	})
}

// ClaudeCode returns an actor whose commands look the way Claude Code runs them: no
// identity variables of the tool's own, only the harness's marker and session id. The
// binary has to work out who is calling, as it does in a real session.
func (w *World) ClaudeCode(session string) *Actor {
	w.t.Helper()
	return w.newActor(project.ActorClaudeCode, map[string]string{
		"CLAUDE_CODE_CHILD_SESSION": "1",
		"CLAUDE_CODE_SESSION_ID":    session,
	})
}

// Codex is ClaudeCode for a Codex session.
func (w *World) Codex(session string) *Actor {
	w.t.Helper()
	return w.newActor(project.ActorCodex, map[string]string{
		"CODEX_SESSION_ID": session,
	})
}

// Stranger returns an actor like Actor's, except that it is a repository the world's
// store is not attached to: a directory with the same project file and a .git directory
// of its own, which the harness does not record. It is what a clone of somebody else's
// repository is that carries this backlog's name. In Local mode its commands are refused
// (exit 5) once the store exists or the world has an attached actor, until `init` is
// run in its directory, and naming the project through the environment does not get it
// past that; in a world with neither, its first command creates the backlog and
// attaches it by doing so. In Served mode its commands are refused in every case.
func (w *World) Stranger(name, kind, session string) *Actor {
	w.t.Helper()
	return w.makeActor(name, map[string]string{
		project.EnvActor:     name,
		project.EnvActorKind: kind,
		project.EnvSession:   session,
	}, false)
}

// newActor makes the directory and the environment of an actor; identity is the part of
// the environment that says who it is. The actor is attached to the world's store.
func (w *World) newActor(name string, identity map[string]string) *Actor {
	w.t.Helper()
	return w.makeActor(name, identity, true)
}

// makeActor is newActor with the choice of whether the actor is attached.
func (w *World) makeActor(name string, identity map[string]string, attach bool) *Actor {
	w.t.Helper()
	w.mu.Lock()
	w.actors++
	n := w.actors
	w.mu.Unlock()

	dir := filepath.Join(w.root, "actors", fmt.Sprintf("%02d-%s", n, safeName(name)))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		w.t.Fatalf("actor directory: %v", err)
	}
	content := fmt.Sprintf("project = %q\n", w.Project)
	if err := os.WriteFile(filepath.Join(dir, brand.ProjectFile()), []byte(content), 0o644); err != nil {
		w.t.Fatalf("project file: %v", err)
	}
	switch {
	case !attach:
		// A repository of its own wherever the tests run, inside a checkout included:
		// its identity is this directory, never one further up that the other actors
		// may share.
		if err := os.Mkdir(filepath.Join(dir, ".git"), 0o755); err != nil {
			w.t.Fatalf("the stranger's git directory: %v", err)
		}
	default:
		// The identity is worked out the way the binary does it, so the two agree
		// wherever the tests run.
		data := w.DataDir
		if w.Mode == Served {
			data = w.clientData // the record is kept on the actor's side
		}
		root, err := project.RepoRoot(dir)
		if err == nil {
			_, err = project.Attach(data, w.Project, root)
		}
		if err != nil {
			w.t.Fatalf("attaching the actor's directory to the store: %v", err)
		}
	}

	env := w.baseEnv()
	for k, v := range identity {
		env[k] = v
	}
	if w.Mode == Served {
		env[project.EnvServer] = w.Server
		env[project.EnvToken] = w.Token
		env[project.EnvDataDir] = w.clientData
	} else {
		env[project.EnvDataDir] = w.DataDir
	}
	return &Actor{Dir: dir, w: w, env: env}
}

// Env sets one variable in the actor's environment for the commands that follow. An
// empty value unsets it: use that to drop the identity variables and let the binary
// detect a harness from its own variables instead.
func (a *Actor) Env(key, value string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if value == "" {
		delete(a.env, key)
		return
	}
	a.env[key] = value
}

// Run runs one command line as the actor and returns what it produced. It is safe to
// call from several goroutines at once.
func (a *Actor) Run(args ...string) Result {
	a.w.t.Helper()
	return a.run("", args)
}

// RunStdin is Run with stdin connected to the given text.
func (a *Actor) RunStdin(stdin string, args ...string) Result {
	a.w.t.Helper()
	return a.run(stdin, args)
}

// JSON runs the command line with --json added. Whatever the exit code, stdout has to
// be exactly one JSON document, which is what --json promises; a successful result is
// decoded into v (pass nil to skip that). For a failure, look at Result.Err.
func (a *Actor) JSON(v any, args ...string) Result {
	a.w.t.Helper()
	r := a.run("", append(append([]string(nil), args...), "--json"))
	if !r.started {
		return r
	}
	var doc json.RawMessage
	if err := decodeOne(r.Stdout, &doc); err != nil {
		a.w.t.Errorf("%s: stdout of a --json run is not one JSON document: %v\n%s", r.cmdline(), err, r.dump())
		return r
	}
	if r.Code == api.ExitOK && v != nil {
		if err := decodeOne(r.Stdout, v); err != nil {
			a.w.t.Errorf("%s: the result does not decode into %T: %v\n%s", r.cmdline(), v, err, r.dump())
		}
	}
	return r
}

func (a *Actor) run(stdin string, args []string) Result {
	a.w.t.Helper()
	a.mu.Lock()
	env := make([]string, 0, len(a.env))
	for k, v := range a.env {
		env = append(env, k+"="+v)
	}
	a.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), runTimeout)
	defer cancel()
	if len(args) > 0 && args[0] == "hook" {
		// A second hook with the same input is a second event here, and not a copy of the
		// first that is to stay silent.
		os.RemoveAll(filepath.Join(a.data(), hookClaims))
	}
	cmd := exec.CommandContext(ctx, a.w.bin, args...)
	cmd.Dir = a.Dir
	cmd.Env = env
	cmd.Stdin = strings.NewReader(stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr

	r := Result{t: a.w.t, args: args, started: true}
	begin := time.Now()
	err := cmd.Run()
	r.Elapsed = time.Since(begin)
	r.Stdout, r.Stderr = stdout.String(), stderr.String()

	var exit *exec.ExitError
	switch {
	case err == nil:
		r.Code = 0
	case ctx.Err() != nil:
		r.Code, r.started = -1, false
		a.w.t.Errorf("%s: no result after %v; the process was killed\n%s", r.cmdline(), runTimeout, r.dump())
	case errors.As(err, &exit) && exit.ExitCode() >= 0:
		r.Code = exit.ExitCode()
	default:
		// The process could not be started, or a signal ended it.
		r.Code, r.started = -1, false
		a.w.t.Errorf("%s: %v\n%s", r.cmdline(), err, r.dump())
	}
	return r
}

// hookClaims is the directory in the data directory where hooks of one event agree on who acts.
const hookClaims = ".hooks"

func (a *Actor) data() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.env[project.EnvDataDir]
}

func safeName(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "actor"
	}
	return b.String()
}

// ---------------------------------------------------------------------------------------
// Results
// ---------------------------------------------------------------------------------------

// Result is what one command line produced.
type Result struct {
	Code    int // the exit code; -1 when the process did not run to an exit
	Stdout  string
	Stderr  string
	Elapsed time.Duration // wall time of the process, start to exit

	t       testing.TB
	args    []string
	started bool
}

// OK fails the test unless the command exited 0. It returns the result, for chaining.
// Like every method that fails the test, call it from the test's own goroutine.
func (r Result) OK() Result {
	r.t.Helper()
	return r.Exit(api.ExitOK)
}

// Exit fails the test unless the command exited with code.
func (r Result) Exit(code int) Result {
	r.t.Helper()
	if r.Code != code {
		r.t.Fatalf("%s: exit %d, want %d\n%s", r.cmdline(), r.Code, code, r.dump())
	}
	return r
}

// JSON decodes stdout, which has to be exactly one JSON document, into v. It fails the
// test otherwise.
func (r Result) JSON(v any) {
	r.t.Helper()
	if err := r.Decode(v); err != nil {
		r.t.Fatalf("%s: %v\n%s", r.cmdline(), err, r.dump())
	}
}

// Decode is JSON without failing the test: for use from other goroutines.
func (r Result) Decode(v any) error {
	return decodeOne(r.Stdout, v)
}

// Err returns the error of a failed --json run, the {"error":{…}} document on stdout,
// or nil when stdout holds no such document.
func (r Result) Err() *api.Error {
	var doc api.Response
	if decodeOne(r.Stdout, &doc) != nil || doc.Error == nil || doc.Error.Code == "" {
		return nil
	}
	return doc.Error
}

func (r Result) cmdline() string {
	return brand.Cmd(shellArgs(r.args)...)
}

func (r Result) dump() string {
	return fmt.Sprintf("--- stdout\n%s--- stderr\n%s", r.Stdout, r.Stderr)
}

// shellArgs quotes arguments for a failure message, so that it can be pasted into a shell.
func shellArgs(in []string) []string {
	out := make([]string, len(in))
	for i, a := range in {
		if a == "" || strings.ContainsAny(a, " \t\n\"'\\$`*?[]{}()<>|&;#~!") {
			a = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
		}
		out[i] = a
	}
	return out
}

// decodeOne reads exactly one JSON document from s.
func decodeOne(s string, v any) error {
	dec := json.NewDecoder(strings.NewReader(s))
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("stdout is not JSON: %w", err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return errors.New("stdout holds more than one JSON document")
	}
	return nil
}

func randomToken() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}
