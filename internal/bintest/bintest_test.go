package bintest

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/project"
)

func TestMain(m *testing.M) { Main(m) }

// The harness tests itself with `version`, the one command that never reaches the
// core, and with facts that hold whatever the core does.
func TestVersionInBothModes(t *testing.T) {
	EachMode(t, func(t *testing.T, w *World) {
		a := w.Actor("claude-code", "agent", "sess-a")

		r := a.Run("version").OK()
		if !strings.HasPrefix(r.Stdout, brand.Name+" ") || !strings.Contains(r.Stdout, "(schema ") || r.Stderr != "" {
			t.Errorf("version: stdout %q, stderr %q", r.Stdout, r.Stderr)
		}
		if r.Elapsed <= 0 {
			t.Errorf("Elapsed = %v", r.Elapsed)
		}

		var res api.VersionResult
		a.JSON(&res, "version").OK()
		if res.Name != brand.Name || res.Version == "" || res.Schema < 1 {
			t.Errorf("version --json = %+v", res)
		}

		var again api.VersionResult
		a.Run("version", "--json").OK().JSON(&again)
		if again != res {
			t.Errorf("Result.JSON decoded %+v, Actor.JSON %+v", again, res)
		}
	})
}

func TestWorldLayout(t *testing.T) {
	EachMode(t, func(t *testing.T, w *World) {
		a := w.Actor("claude-code", "agent", "sess-a")
		b := w.Actor("codex", "agent", "sess-b")
		twin := w.Actor("claude-code", "agent", "sess-a")

		// Each actor has a working directory of its own, holding the same project file.
		if a.Dir == b.Dir || a.Dir == twin.Dir {
			t.Fatalf("actors share a directory: %s %s %s", a.Dir, b.Dir, twin.Dir)
		}
		var contents []string
		for _, actor := range []*Actor{a, b, twin} {
			entries, err := os.ReadDir(actor.Dir)
			if err != nil || len(entries) != 1 || entries[0].Name() != brand.ProjectFile() {
				t.Fatalf("%s should hold the project file and nothing else: %v %v", actor.Dir, entries, err)
			}
			f, err := project.ReadFile(filepath.Join(actor.Dir, brand.ProjectFile()))
			if err != nil || f.Project != w.Project {
				t.Fatalf("project file of %s: %+v, %v", actor.Dir, f, err)
			}
			data, _ := os.ReadFile(filepath.Join(actor.Dir, brand.ProjectFile()))
			contents = append(contents, string(data))
			// The file names the backlog and nothing else. Where the backlog lives, the
			// server above all, is in the actor's environment (DESIGN section 2).
			if want := fmt.Sprintf("project = %q\n", w.Project); string(data) != want {
				t.Errorf("project file of %s is %q, want %q", actor.Dir, data, want)
			}
			if got := actor.env[project.EnvServer]; got != w.Server {
				t.Errorf("%s in the environment of %s is %q, want %q", project.EnvServer, actor.Dir, got, w.Server)
			}
		}
		if contents[0] != contents[1] || contents[1] != contents[2] {
			t.Errorf("the project files differ: %q", contents)
		}
		if w.Project != ProjectName || !project.ValidName(w.Project) {
			t.Errorf("Project = %q", w.Project)
		}

		// The project is found through that file: the variable is left unset. Whatever
		// the core answers, a command run in an actor's directory does not fail for want
		// of a project; without the file it does.
		if r := a.Run("export"); r.Code == api.ExitNotFound {
			t.Errorf("a command in an actor's directory found no project:\n%s", r.Stderr)
		}
		if err := os.Remove(filepath.Join(b.Dir, brand.ProjectFile())); err != nil {
			t.Fatal(err)
		}
		r := b.Run("export").Exit(api.ExitNotFound)
		if !strings.Contains(r.Stderr, project.EnvProject+" (not set)") || !strings.Contains(r.Stderr, b.Dir) {
			t.Errorf("without the project file the error should say where it looked:\n%s", r.Stderr)
		}

		switch w.Mode {
		case Local:
			if w.Server != "" || w.Token != "" {
				t.Errorf("a local world has a server: %q", w.Server)
			}
		case Served:
			if !strings.HasPrefix(w.Server, "http://127.0.0.1:") || len(w.Token) < 16 {
				t.Errorf("Server = %q, Token of %d characters", w.Server, len(w.Token))
			}
		}
	})
}

// DESIGN section 2: the store of a project is <data dir>/<project>/<name>.db, a
// directory of its own per project. Whoever hands the core its data directory makes
// that directory, private to the user: the command's own process in local mode, the
// server in served mode.
func TestStoreLayout(t *testing.T) {
	EachMode(t, func(t *testing.T, w *World) {
		if want := filepath.Join(w.DataDir, w.Project); w.StoreDir() != want {
			t.Errorf("StoreDir = %q, want %q", w.StoreDir(), want)
		}
		if want := filepath.Join(w.DataDir, w.Project, brand.Name+".db"); w.StorePath() != want {
			t.Errorf("StorePath = %q, want %q", w.StorePath(), want)
		}

		// An actor the harness has not attached, so that in local mode nothing of the
		// store is there before a command: its first command creates the backlog.
		a := w.Stranger("ana", "person", "s-1")
		// A command that never reaches the core leaves no trace of a store.
		a.Run("version").OK()
		a.Run("query", "--help").OK()
		if _, err := os.Stat(w.StoreDir()); !os.IsNotExist(err) {
			t.Fatalf("the directory of the store exists before any operation ran (stat: %v)", err)
		}

		// One that does finds the directory in place, whatever the core then answers.
		if w.Mode == Served {
			a = w.Actor("ben", "person", "s-2") // a stranger's command does not reach the server
		}
		a.Run("export")
		for what, path := range map[string]string{"the data directory": w.DataDir, "the directory of the store": w.StoreDir()} {
			info, err := os.Stat(path)
			if err != nil || !info.IsDir() {
				t.Fatalf("%s %s was not created: %v", what, path, err)
			}
			if perm := info.Mode().Perm(); hasPermissionBits && perm != 0o700 {
				t.Errorf("%s has mode %o, want 700", what, perm)
			}
		}
		// The data directory holds one directory per project and no store beside them.
		entries, err := os.ReadDir(w.DataDir)
		if err != nil || len(entries) != 1 || entries[0].Name() != w.Project || !entries[0].IsDir() {
			t.Errorf("the data directory holds %v (%v), want the directory %s alone", entries, err, w.Project)
		}
		// Whatever the store directory holds, it is the store: the file StorePath names
		// and what SQLite keeps beside it. A local store has one file more, the record
		// of the repositories it is attached to; a server's has none.
		inside, err := os.ReadDir(w.StoreDir())
		if err != nil {
			t.Fatal(err)
		}
		record := false
		for _, e := range inside {
			if e.Name() == filepath.Base(w.AttachedPath()) {
				record = true
				continue
			}
			if e.Name() == "first-use" && w.Mode == Local {
				continue // who came first, and by no person's word
			}
			if !strings.HasPrefix(e.Name(), filepath.Base(w.StorePath())) {
				t.Errorf("the directory of the store holds %s, which is not the store", e.Name())
			}
		}
		if record != (w.Mode == Local) {
			t.Errorf("a record of attached repositories in the %s store's directory: %v", w.Mode, record)
		}
		if w.Mode == Local {
			if info, err := os.Stat(w.AttachedPath()); err != nil {
				t.Errorf("the record: %v", err)
			} else if perm := info.Mode().Perm(); hasPermissionBits && perm != 0o600 {
				t.Errorf("the record has mode %o, want 600", perm)
			}
		}
		if w.Mode == Served {
			if _, err := os.Stat(project.StorePath(w.clientData, w.Project)); !os.IsNotExist(err) {
				t.Errorf("the client made a store of its own although a server is used (stat: %v)", err)
			}
		}
	})
}

// The same command gives the same exit code in both modes. While the core is a stub
// that is the same failure; with the real core it is the same success.
func TestModesAgree(t *testing.T) {
	type outcome struct {
		code  int
		class api.Code
	}
	got := map[Mode]outcome{}
	EachMode(t, func(t *testing.T, w *World) {
		a := w.Actor("ana", "person", "s-1")
		var res api.ExportResult
		r := a.JSON(&res, "export")
		o := outcome{code: r.Code}
		if e := r.Err(); e != nil {
			o.class = e.Code
			if len(e.Hints) == 0 {
				t.Errorf("the error has no hint: %+v", e)
			}
		} else {
			r.OK()
			// With a working core the dump is stamped by the world's clock, in the CLI
			// process and in the server process alike.
			if !res.ExportedAt.Equal(w.Now()) {
				t.Errorf("exported_at = %v, want the world's clock %v", res.ExportedAt, w.Now())
			}
			if res.Project != w.Project {
				t.Errorf("exported project %q, want %q", res.Project, w.Project)
			}
		}
		got[w.Mode] = o
	})
	if got[Local] != got[Served] {
		t.Errorf("export: local %+v, served %+v", got[Local], got[Served])
	}
}

func TestServedWorld(t *testing.T) {
	w := NewWorld(t, Served)

	resp, err := http.Get(w.Server + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || string(body) != "ok\n" {
		t.Errorf("healthz = %d %q", resp.StatusCode, body)
	}

	post := func(token string) int {
		req, _ := http.NewRequest(http.MethodPost, w.Server+"/v1/"+w.Project+"/export",
			strings.NewReader(`{"meta":{"actor":"ana","kind":"person","session":"s"},"args":{}}`))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		io.Copy(io.Discard, resp.Body)
		return resp.StatusCode
	}
	if got := post(""); got != http.StatusUnauthorized {
		t.Errorf("no token: status %d, want 401", got)
	}
	if got := post("not-the-token"); got != http.StatusUnauthorized {
		t.Errorf("a wrong token: status %d, want 401", got)
	}
	if got := post(w.Token); got == http.StatusUnauthorized || got == http.StatusForbidden {
		t.Errorf("the world's token: status %d, want it accepted", got)
	}

	// An actor's command reaches that server: with a wrong token it is refused there,
	// which a process using a local store would never be.
	a := w.Actor("ana", "person", "s-1")
	a.Env(project.EnvToken, "not-the-token")
	r := a.JSON(nil, "export").Exit(api.ExitFailure)
	if e := r.Err(); e == nil || e.Code != api.CodeUnauthorized {
		t.Errorf("with a wrong token: %+v\n%s", e, r.Stdout)
	}
	// The server owns the data directory and has created it.
	if info, err := os.Stat(w.DataDir); err != nil || !info.IsDir() {
		t.Errorf("the server's data directory: %v", err)
	}
}

func TestAdvance(t *testing.T) {
	EachMode(t, func(t *testing.T, w *World) {
		read := func() time.Time {
			data, err := os.ReadFile(w.ClockFile)
			if err != nil {
				t.Fatal(err)
			}
			n, err := strconv.ParseInt(strings.TrimSpace(string(data)), 10, 64)
			if err != nil {
				t.Fatalf("the clock file holds %q", data)
			}
			return time.Unix(n, 0).UTC()
		}
		if !w.Now().Equal(Start) || !read().Equal(Start) {
			t.Fatalf("a new world's clock says %v (file %v), want %v", w.Now(), read(), Start)
		}
		w.Advance(9 * time.Hour)
		w.Advance(30 * time.Minute)
		want := Start.Add(9*time.Hour + 30*time.Minute)
		if !w.Now().Equal(want) || !read().Equal(want) {
			t.Errorf("after Advance the clock says %v (file %v), want %v", w.Now(), read(), want)
		}
		// Replaced by rename: no half-written or left-over file beside it.
		entries, _ := os.ReadDir(filepath.Dir(w.ClockFile))
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), filepath.Base(w.ClockFile)) && e.Name() != filepath.Base(w.ClockFile) {
				t.Errorf("left over next to the clock file: %s", e.Name())
			}
		}
		// The clock file is in the environment of every process: the binary still runs.
		w.Actor("ana", "person", "s").Run("version").OK()
	})
}

func TestEnvAndStdin(t *testing.T) {
	// What the test process has in its environment must not reach the binary: this very
	// suite may be run by an agent harness that sets its own variables.
	t.Setenv(project.EnvProject, "Not A Valid Name")
	t.Setenv(project.EnvServer, "http://127.0.0.1:1")
	t.Setenv("CLAUDECODE", "1")

	EachMode(t, func(t *testing.T, w *World) {
		a := w.Actor("ana", "person", "s-1")

		// Neither the bad project name nor the dead server above is seen.
		r := a.JSON(nil, "export")
		if e := r.Err(); e != nil && (e.Code == api.CodeUsage || e.Code == api.CodeUnavailable) {
			t.Fatalf("the test's own environment leaked into the process: %+v", e)
		}
		baseline := r.Code

		// Env adds a variable for this actor only; an empty value takes it away again.
		a.Env(project.EnvProject, "Not A Valid Name")
		bad := a.JSON(nil, "export").Exit(api.ExitUsage)
		if e := bad.Err(); e == nil || !strings.Contains(e.Message, project.EnvProject) {
			t.Errorf("with a bad project variable: %s", bad.Stdout)
		}
		other := w.Actor("bo", "person", "s-2")
		if got := other.JSON(nil, "export").Code; got != baseline {
			t.Errorf("another actor is affected by Env: exit %d, want %d", got, baseline)
		}
		a.Env(project.EnvProject, "")
		if got := a.JSON(nil, "export").Code; got != baseline {
			t.Errorf("after unsetting: exit %d, want %d", got, baseline)
		}

		// RunStdin connects stdin: "-" reads the statement from it, and nothing on
		// stdin is a usage error that the statement on stdin is not.
		empty := a.RunStdin("", "query", "-").Exit(api.ExitUsage)
		if !strings.Contains(empty.Stderr, "stdin is empty") {
			t.Errorf("query - with nothing on stdin: %s", empty.Stderr)
		}
		if got := a.RunStdin("SELECT 1\n", "query", "-"); got.Code == api.ExitUsage {
			t.Errorf("query - with a statement on stdin failed as usage:\n%s", got.Stderr)
		}
	})
}

func TestResultHelpers(t *testing.T) {
	w := NewWorld(t, Local)
	a := w.Actor("ana", "person", "s-1")

	// A failed --json run still prints one document, and Err reads it.
	r := a.JSON(nil, "query").Exit(api.ExitUsage)
	e := r.Err()
	if e == nil || e.Code != api.CodeUsage || !strings.Contains(e.Message, "missing SQL") || len(e.Hints) == 0 {
		t.Errorf("Err = %+v", e)
	}
	if r.Stderr != "" {
		t.Errorf("stderr of a failed --json run = %q", r.Stderr)
	}
	// Without --json the error is text on stderr, and Err has nothing to read.
	r = a.Run("query").Exit(api.ExitUsage)
	if r.Err() != nil || !strings.HasPrefix(r.Stderr, "error: missing SQL\n  try: ") || r.Stdout != "" {
		t.Errorf("text mode: stdout %q, stderr %q", r.Stdout, r.Stderr)
	}
	if err := r.Decode(&struct{}{}); err == nil {
		t.Errorf("Decode on empty stdout should fail")
	}
	if got := a.Run("version").OK().Err(); got != nil {
		t.Errorf("Err on a success = %+v", got)
	}
	if got := r.cmdline(); got != brand.Cmd("query") {
		t.Errorf("cmdline = %q", got)
	}
	long := Result{args: []string{"note", "T-1", "it's - a list", ""}}
	if got, want := long.cmdline(), brand.Cmd("note", "T-1", `'it'\''s - a list'`, "''"); got != want {
		t.Errorf("cmdline = %q, want %q", got, want)
	}
}

// Twenty processes at once, as the concurrency test will run them.
func TestRunFromManyGoroutines(t *testing.T) {
	EachMode(t, func(t *testing.T, w *World) {
		a := w.Actor("claude-code", "agent", "shared")
		var wg sync.WaitGroup
		codes := make([]int, 20)
		outs := make([]string, 20)
		for i := range codes {
			wg.Add(1)
			go func() {
				defer wg.Done()
				r := a.Run("version")
				codes[i], outs[i] = r.Code, r.Stdout
			}()
		}
		wg.Wait()
		for i := range codes {
			if codes[i] != 0 || outs[i] != outs[0] {
				t.Errorf("process %d: exit %d, stdout %q", i, codes[i], outs[i])
			}
		}
	})
}

func TestBinaryIsBuiltOnce(t *testing.T) {
	first := Binary(t)
	if second := Binary(t); second != first {
		t.Errorf("Binary returned %q and then %q", first, second)
	}
	// What makes a file a program is a permission bit, or on Windows its suffix.
	info, err := os.Stat(first)
	if err != nil || (hasPermissionBits && info.Mode()&0o111 == 0) || !strings.HasSuffix(first, exeSuffix) {
		t.Fatalf("the binary at %s is not an executable file: %v", first, err)
	}
	// A prebuilt binary is used where it is; one the harness builds has the product's
	// name and sits in a directory that carries this process's id.
	if os.Getenv(EnvBinary) == "" {
		if filepath.Base(first) != brand.Name+exeSuffix {
			t.Errorf("the binary is called %q, want %q", filepath.Base(first), brand.Name+exeSuffix)
		}
		dir := filepath.Base(filepath.Dir(first))
		if want := binDirPrefix() + strconv.Itoa(os.Getpid()) + "-"; !strings.HasPrefix(dir, want) {
			t.Errorf("the build directory is %q, want it to start with %q", dir, want)
		}
	}
	// The module root is found from the package directory the test runs in.
	root, err := moduleRoot()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "cmd", brand.Name, "main.go")); err != nil {
		t.Errorf("moduleRoot = %q, which has no cmd/%s: %v", root, brand.Name, err)
	}
}

// Build directories of test processes that are gone are removed; those of live
// processes, and anything else in the temp directory, are left alone.
func TestSweepStale(t *testing.T) {
	// Build first: the binary must not land in the temp directory this test swaps in,
	// which goes away when the test ends.
	bin := Binary(t)
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	if os.TempDir() != tmp {
		t.Skipf("the temp directory does not follow TMPDIR here: %s", os.TempDir())
	}

	// A process id that is certainly dead: one that has just been waited for.
	gone := exec.Command(bin, "version")
	if err := gone.Run(); err != nil {
		t.Fatal(err)
	}
	dead := gone.Process.Pid

	mk := func(name string) string {
		dir := filepath.Join(tmp, name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, brand.Name), []byte("binary"), 0o755); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	stale := mk(binDirPrefix() + strconv.Itoa(dead) + "-123")
	ours := mk(binDirPrefix() + strconv.Itoa(os.Getpid()) + "-456")
	parent := mk(binDirPrefix() + strconv.Itoa(os.Getppid()) + "-789")
	odd := mk(binDirPrefix() + "notapid-1")
	unrelated := mk("something-else-" + strconv.Itoa(dead))
	file := filepath.Join(tmp, binDirPrefix()+strconv.Itoa(dead)+"-file")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}

	sweepStale()

	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Errorf("the directory of a finished process was kept: %v", err)
	}
	for what, path := range map[string]string{"this process's directory": ours, "a live process's directory": parent, "a directory without a process id": odd, "an unrelated directory": unrelated, "a plain file": file} {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("%s was removed: %v", what, err)
		}
	}
	if !processAlive(os.Getpid()) || processAlive(dead) {
		t.Errorf("processAlive: self %v, a finished process %v", processAlive(os.Getpid()), processAlive(dead))
	}
}

// Harness actors carry the harness's variables and none of the tool's identity
// variables, so the binary's own detection is what a scenario exercises.
func TestHarnessActors(t *testing.T) {
	w := NewWorld(t, Local)
	cc, cx, plain := w.ClaudeCode("cc-session-1"), w.Codex("cx-session-1"), w.Actor("ana", "person", "s-1")

	for _, a := range []*Actor{cc, cx} {
		for _, key := range []string{project.EnvActor, project.EnvActorKind, project.EnvSession} {
			if _, set := a.env[key]; set {
				t.Errorf("a harness actor has %s set", key)
			}
		}
		a.Run("version").OK()
	}
	// What the binary will make of each environment, by the same rules it uses.
	for _, tt := range []struct {
		a    *Actor
		want api.Meta
	}{
		{cc, api.Meta{Actor: project.ActorClaudeCode, Kind: api.KindAgent, Session: "cc-session-1"}},
		{cx, api.Meta{Actor: project.ActorCodex, Kind: api.KindAgent, Session: "cx-session-1"}},
		{plain, api.Meta{Actor: "ana", Kind: api.KindPerson, Session: "s-1"}},
	} {
		got, err := project.Identity(tt.a.env, tt.a.Dir, project.Host{})
		if err != nil || got != tt.want {
			t.Errorf("identity of %s = %+v, %v; want %+v", tt.a.Dir, got, err, tt.want)
		}
	}
	if cc.Dir == cx.Dir {
		t.Errorf("the two harness actors share a directory")
	}
}

func TestModeString(t *testing.T) {
	if Local.String() != "local" || Served.String() != "served" {
		t.Errorf("modes print as %q and %q", Local, Served)
	}
	if got := safeName("claude code/2"); got != "claude_code_2" {
		t.Errorf("safeName = %q", got)
	}
	if got := safeName(""); got != "actor" {
		t.Errorf("safeName of nothing = %q", got)
	}
}

// A server started without --allow-query refuses query, as refused (exit 5), with
// hints that say where query runs; every other operation it still serves. Local mode
// runs query as before.
func TestServerWithoutAllowQuery(t *testing.T) {
	w := newWorld(t, Served, false)
	a := w.Actor("ana", "person", "s-1")
	a.Run("add", "Write the release notes", "--done-when", "the notes are in the repo").OK()
	a.Run("ready").OK()
	a.Run("export").OK()

	r := a.JSON(nil, "query", "SELECT ref FROM tasks").Exit(api.ExitRefused)
	e := r.Err()
	if e == nil || e.Code != api.CodeRefused || !strings.Contains(e.Message, "this server does not run query") {
		t.Fatalf("query on a server without --allow-query: %+v\n%s", e, r.Stdout)
	}
	joined := strings.Join(e.Hints, "\n")
	if !strings.Contains(joined, project.EnvServer+" unset") || !strings.Contains(joined, brand.Cmd("serve", "--allow-query")) {
		t.Errorf("the hints do not say where query runs: %q", e.Hints)
	}

	// Local mode is unchanged, and so is a server started with the flag.
	for _, mode := range []Mode{Local, Served} {
		w := NewWorld(t, mode)
		w.Actor("ana", "person", "s-1").Run("query", "SELECT ref FROM tasks").OK()
	}
}
