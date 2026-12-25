package client

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/project"
)

var testMeta = api.Meta{Actor: "ana", Kind: api.KindPerson, Session: "s-1"}

// fakeCore is a Dispatcher that records what it was asked and answers from a script.
type fakeCore struct {
	project, op string
	meta        api.Meta
	args        string
	calls       int
	closed      bool

	result string
	err    error
}

func (f *fakeCore) Dispatch(_ context.Context, project, op string, meta api.Meta, args json.RawMessage) (json.RawMessage, error) {
	f.calls++
	f.project, f.op, f.meta, f.args = project, op, meta, string(args)
	if f.err != nil {
		return nil, f.err
	}
	return json.RawMessage(f.result), nil
}

func (f *fakeCore) Close() error { f.closed = true; return nil }

// wantError asserts the class of err and that it carries a hint.
func wantError(t *testing.T, err error, code api.Code) *api.Error {
	t.Helper()
	if err == nil {
		t.Fatalf("got no error, want %s", code)
	}
	e, ok := err.(*api.Error)
	if !ok {
		t.Fatalf("error is %T, want *api.Error: %v", err, err)
	}
	if e.Code != code {
		t.Fatalf("error class = %s, want %s (%s)", e.Code, code, e.Message)
	}
	if len(e.Hints) == 0 {
		t.Fatalf("error %q has no hint", e.Message)
	}
	return e
}

func TestLocalCall(t *testing.T) {
	core := &fakeCore{result: `{"note_id":7,"task":"T-41","kind":"handoff","released":true}`}
	c := NewLocal(core, "demo", testMeta)

	var res api.NoteResult
	args := api.NoteArgs{Task: "T-41", Kind: api.NoteHandoff, Body: "stopped at <step 2> & waiting"}
	if err := c.Call(context.Background(), api.OpNote, args, &res); err != nil {
		t.Fatal(err)
	}
	if core.project != "demo" || core.op != api.OpNote || core.meta != testMeta {
		t.Errorf("dispatched %q %q %+v", core.project, core.op, core.meta)
	}
	// The core receives the JSON form of the arguments, exactly as a server would.
	if want := `{"task":"T-41","kind":"handoff","body":"stopped at <step 2> & waiting"}`; core.args != want {
		t.Errorf("args = %s\nwant   %s", core.args, want)
	}
	if want := (api.NoteResult{NoteID: 7, Task: "T-41", Kind: "handoff", Released: true}); !reflect.DeepEqual(res, want) {
		t.Errorf("result = %+v, want %+v", res, want)
	}

	if err := c.Close(); err != nil || !core.closed {
		t.Errorf("Close = %v, closed = %v", err, core.closed)
	}
}

func TestLocalNilArgsAndResult(t *testing.T) {
	core := &fakeCore{result: `{"released":[]}`}
	c := NewLocal(core, "demo", testMeta)
	if err := c.Call(context.Background(), api.OpSessionEnd, nil, nil); err != nil {
		t.Fatal(err)
	}
	if core.args != "{}" {
		t.Errorf("nil args were sent as %s, want {}", core.args)
	}
	var typedNil *api.ExportArgs
	if err := c.Call(context.Background(), api.OpExport, typedNil, nil); err != nil {
		t.Fatal(err)
	}
	if core.args != "{}" {
		t.Errorf("a nil pointer was sent as %s, want {}", core.args)
	}
}

func TestLocalErrors(t *testing.T) {
	t.Run("an error from the core arrives as it is", func(t *testing.T) {
		want := api.Errorf(api.CodeConflict, "T-41 is held by session b7c1").Hint("x claim --next")
		c := NewLocal(&fakeCore{err: want}, "demo", testMeta)
		err := c.Call(context.Background(), api.OpClaim, api.ClaimArgs{Task: "T-41"}, &api.ClaimResult{})
		if err != error(want) {
			t.Errorf("error = %#v, want the core's own error", err)
		}
	})
	t.Run("any other error becomes internal", func(t *testing.T) {
		c := NewLocal(&fakeCore{err: errors.New("disk on fire")}, "demo", testMeta)
		err := c.Call(context.Background(), api.OpReady, api.ReadyArgs{}, &api.ReadyResult{})
		e, ok := err.(*api.Error)
		if !ok || e.Code != api.CodeInternal || e.Message != "disk on fire" {
			t.Errorf("error = %#v", err)
		}
	})
	t.Run("a result that does not fit is internal, with a hint", func(t *testing.T) {
		c := NewLocal(&fakeCore{result: `{"total":"many"}`}, "demo", testMeta)
		err := c.Call(context.Background(), api.OpReady, api.ReadyArgs{}, &api.ReadyResult{})
		wantError(t, err, api.CodeInternal)
	})
	t.Run("a request over the server's limit is refused before the core sees it", func(t *testing.T) {
		core := &fakeCore{}
		c := NewLocal(core, "demo", testMeta)
		big := api.NoteArgs{Task: "T-1", Kind: api.NoteProgress, Body: strings.Repeat("x", MaxRequestBytes)}
		err := c.Call(context.Background(), api.OpNote, big, &api.NoteResult{})
		wantError(t, err, api.CodeUsage)
		if core.calls != 0 {
			t.Errorf("the core was called %d times", core.calls)
		}
	})
	t.Run("arguments that cannot be encoded are internal", func(t *testing.T) {
		c := NewLocal(&fakeCore{}, "demo", testMeta)
		err := c.Call(context.Background(), api.OpNote, map[string]any{"f": func() {}}, nil)
		wantError(t, err, api.CodeInternal)
	})
}

// Untyped numbers (the rows of a query) must not pass through float64: ids and counts
// above 2^53 would change.
func TestNumbersKeepTheirText(t *testing.T) {
	core := &fakeCore{result: `{"columns":["n","f","s"],"rows":[[9007199254740993,1.50,"x"]]}`}
	c := NewLocal(core, "demo", testMeta)
	var res api.QueryResult
	if err := c.Call(context.Background(), api.OpQuery, api.QueryArgs{SQL: "select 1"}, &res); err != nil {
		t.Fatal(err)
	}
	got, err := json.Marshal(res.Rows)
	if err != nil {
		t.Fatal(err)
	}
	if want := `[[9007199254740993,1.50,"x"]]`; string(got) != want {
		t.Errorf("rows = %s, want %s", got, want)
	}
}

func TestNew(t *testing.T) {
	t.Run("a server makes an HTTP client", func(t *testing.T) {
		c, err := New(Config{Project: "demo", Meta: testMeta, Server: "http://127.0.0.1:1", Token: "tok"})
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := c.(*HTTP); !ok {
			t.Errorf("New returned %T, want *HTTP", c)
		}
	})
	t.Run("no server makes a local client that creates the store's directory on first use", func(t *testing.T) {
		parent := filepath.Join(t.TempDir(), "not")
		dir := filepath.Join(parent, "yet", "there")
		c, err := New(Config{Project: "demo", Meta: testMeta, DataDir: dir})
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := c.(*Local); !ok {
			t.Fatalf("New returned %T, want *Local", c)
		}
		if _, err := os.Stat(parent); !os.IsNotExist(err) {
			t.Errorf("the data directory exists before any operation ran (stat: %v)", err)
		}
		// Whether the operation succeeds depends on the core; the directories do not.
		_ = c.Call(context.Background(), api.OpExport, api.ExportArgs{}, &api.ExportResult{})

		// DESIGN section 2: the store is <data dir>/<project>/<name>.db. The client
		// makes the project's directory, and the data directory above it, private to
		// the user; the file in it is the core's to create.
		store := project.StorePath(dir, "demo")
		if want := filepath.Join(dir, "demo", brand.Name+".db"); store != want {
			t.Fatalf("StorePath = %q, want %q", store, want)
		}
		for what, path := range map[string]string{"the data directory": dir, "the project's directory": filepath.Dir(store)} {
			info, err := os.Stat(path)
			if err != nil || !info.IsDir() {
				t.Fatalf("%s was not created: %v", what, err)
			}
			// Windows reports every directory as 0777: it has no permission bits to look at.
			if perm := info.Mode().Perm(); runtime.GOOS != "windows" && perm != 0o700 {
				t.Errorf("%s has mode %o, want 700", what, perm)
			}
		}
		// Nothing else: no store beside the directory, as the layout before this one had.
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) != 1 || entries[0].Name() != "demo" || !entries[0].IsDir() {
			t.Errorf("the data directory holds %v (%v), want the project's directory alone", entries, err)
		}
		if err := c.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	t.Run("two projects get a directory each", func(t *testing.T) {
		dir := t.TempDir()
		for _, name := range []string{"one-1111", "two-2222"} {
			c, err := New(Config{Project: name, Meta: testMeta, DataDir: dir})
			if err != nil {
				t.Fatal(err)
			}
			_ = c.Call(context.Background(), api.OpExport, nil, nil)
			c.Close()
			if info, err := os.Stat(project.StoreDir(dir, name)); err != nil || !info.IsDir() || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o700) {
				t.Errorf("the directory of %s: %v, %v", name, info, err)
			}
		}
	})
	t.Run("a data directory that is there already keeps its mode", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "shared")
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		c, err := New(Config{Project: "demo", Meta: testMeta, DataDir: dir})
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		_ = c.Call(context.Background(), api.OpExport, nil, nil)
		if info, err := os.Stat(dir); err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o755) {
			t.Errorf("the data directory: %v, %v; want it left at 755", info, err)
		}
		if info, err := os.Stat(project.StoreDir(dir, "demo")); err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o700) {
			t.Errorf("the project's directory: %v, %v; want 700", info, err)
		}
	})
	t.Run("a store directory that cannot be created is an error with a hint", func(t *testing.T) {
		file := filepath.Join(t.TempDir(), "file")
		if err := os.WriteFile(file, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		for what, dataDir := range map[string]string{
			"the data directory is under a file":    filepath.Join(file, "sub"),
			"the data directory is a file":          file,
			"the project's directory name is taken": takenBy(t, "demo"),
		} {
			c, err := New(Config{Project: "demo", Meta: testMeta, DataDir: dataDir})
			if err != nil {
				t.Fatal(err)
			}
			e := wantError(t, c.Call(context.Background(), api.OpExport, nil, nil), api.CodeInternal)
			if !strings.Contains(e.Message, project.StoreDir(dataDir, "demo")) {
				t.Errorf("%s: message %q should name the directory", what, e.Message)
			}
			if !strings.Contains(strings.Join(e.Hints, " "), project.EnvDataDir) {
				t.Errorf("%s: hints %q should name %s", what, e.Hints, project.EnvDataDir)
			}
			c.Close()
		}
	})
	t.Run("neither a server nor a data directory", func(t *testing.T) {
		_, err := New(Config{Project: "demo", Meta: testMeta})
		wantError(t, err, api.CodeUsage)
	})
	// The configuration never hands on a relative data directory (project.DataDir
	// refuses one); a caller that builds a Config of its own gets the same answer, and
	// nothing is made under the directory the process happens to run in.
	t.Run("a relative data directory", func(t *testing.T) {
		t.Chdir(t.TempDir())
		for _, dir := range []string{"data", "./data", "../data", ".", "~/data"} {
			c, err := New(Config{Project: "demo", Meta: testMeta, DataDir: dir})
			e := wantError(t, err, api.CodeUsage)
			if c != nil || !strings.Contains(e.Message, strconv.Quote(dir)) || !strings.Contains(strings.Join(e.Hints, " "), project.EnvDataDir) {
				t.Errorf("DataDir %q: client %v, error %q %q; want no client and an error that names the path and %s", dir, c, e.Message, e.Hints, project.EnvDataDir)
			}
		}
		if entries, err := os.ReadDir("."); err != nil || len(entries) != 0 {
			t.Errorf("the working directory holds %v (%v), want nothing", entries, err)
		}
	})
	t.Run("a project name that could leave the data directory", func(t *testing.T) {
		_, err := New(Config{Project: "../x", Meta: testMeta, DataDir: t.TempDir()})
		wantError(t, err, api.CodeUsage)
	})
}

// takenBy returns a data directory in which a plain file has the name a project's
// directory would get.
func takenBy(t *testing.T, name string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, name), []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestSchemaVersion(t *testing.T) {
	if SchemaVersion() < 1 {
		t.Errorf("SchemaVersion = %d", SchemaVersion())
	}
}

// serve starts a loopback server with one handler and returns a client for it.
func serve(t *testing.T, token string, h http.HandlerFunc) (*HTTP, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c := NewHTTP(srv.URL, token, "demo", testMeta)
	t.Cleanup(func() { c.Close() })
	return c, srv
}

func TestHTTPCall(t *testing.T) {
	var got struct {
		method, path, auth, ctype string
		body                      api.Request
	}
	c, _ := serve(t, "sesame", func(w http.ResponseWriter, r *http.Request) {
		got.method, got.path = r.Method, r.URL.Path
		got.auth, got.ctype = r.Header.Get("Authorization"), r.Header.Get("Content-Type")
		if err := json.NewDecoder(r.Body).Decode(&got.body); err != nil {
			t.Errorf("request body: %v", err)
		}
		io.WriteString(w, `{"result":{"tasks":[{"id":"T-41","title":"Fix flaky login test","status":"open","state":"ready","priority":1,"effective_priority":0,"created_at":"2026-01-05T09:00:00Z"}],"total":14,"queue":{"ready":14}}}`)
	})

	var res api.ReadyResult
	if err := c.Call(context.Background(), api.OpReady, api.ReadyArgs{Limit: 3, Labels: []string{"ci"}}, &res); err != nil {
		t.Fatal(err)
	}
	if got.method != http.MethodPost || got.path != "/v1/demo/ready" {
		t.Errorf("request = %s %s, want POST /v1/demo/ready", got.method, got.path)
	}
	if got.auth != "Bearer sesame" || got.ctype != "application/json" {
		t.Errorf("headers: Authorization %q, Content-Type %q", got.auth, got.ctype)
	}
	if got.body.Meta != testMeta || string(got.body.Args) != `{"limit":3,"labels":["ci"]}` {
		t.Errorf("body = %+v %s", got.body.Meta, got.body.Args)
	}
	if res.Total != 14 || len(res.Tasks) != 1 || res.Tasks[0].ID != "T-41" || res.Tasks[0].EffectivePriority != 0 || res.Queue.Ready != 14 {
		t.Errorf("result = %+v", res)
	}
	if want := time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC); !res.Tasks[0].CreatedAt.Equal(want) {
		t.Errorf("created_at = %v, want %v", res.Tasks[0].CreatedAt, want)
	}
}

func TestHTTPKeepsAPathPrefix(t *testing.T) {
	var path string
	c, srv := serve(t, "tok", func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		io.WriteString(w, `{"result":{}}`)
	})
	behindProxy := NewHTTP(srv.URL+"/team/backlog/", "tok", "demo", testMeta)
	defer behindProxy.Close()
	if err := behindProxy.Call(context.Background(), api.OpExport, nil, nil); err != nil {
		t.Fatal(err)
	}
	if path != "/team/backlog/v1/demo/export" {
		t.Errorf("path = %q", path)
	}
	_ = c
}

// An error from the server has to arrive as the same *api.Error the core produced:
// class, message, hints and candidates, so the command line exits as it would locally.
func TestHTTPErrorArrivesIntact(t *testing.T) {
	closed := time.Date(2026, 1, 2, 9, 0, 0, 0, time.UTC)
	want := &api.Error{
		Code:    api.CodeCandidates,
		Message: "likely match, nothing created yet",
		Hints:   []string{"x add \"Login test fails randomly\" --dup-of T-41", "x add \"Login test fails randomly\" --new"},
		Candidates: []api.Candidate{
			{ID: "T-41", Title: "Fix flaky login test", Status: "open", State: "ready", Score: 0.82, Reasons: []string{"shared words: login, test"}, Actor: "claude-code", Session: "a3f2", FiledAt: time.Date(2026, 1, 5, 7, 0, 0, 0, time.UTC)},
			{ID: "T-38", Title: "Stabilise auth tests", Status: "done", State: "done", Score: 0.61, Actor: "codex", FiledAt: closed.Add(-time.Hour), Outcome: "pinned the clock in auth tests", ClosedAt: &closed},
		},
	}
	statuses := map[api.Code]int{
		api.CodeUsage: 400, api.CodeUnauthorized: 401, api.CodeNotFound: 404, api.CodeCandidates: 409,
		api.CodeRefused: 409, api.CodeConflict: 409, api.CodeUnavailable: 503, api.CodeInternal: 500,
	}
	for code, status := range statuses {
		t.Run(string(code), func(t *testing.T) {
			sent := *want
			sent.Code = code
			sent.Retryable = code == api.CodeUnavailable
			c, _ := serve(t, "tok", func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(status)
				json.NewEncoder(w).Encode(api.Response{Error: &sent})
			})
			err := c.Call(context.Background(), api.OpAdd, api.AddArgs{Title: "Login test fails randomly"}, &api.AddResult{})
			got, ok := err.(*api.Error)
			if !ok {
				t.Fatalf("error is %T: %v", err, err)
			}
			expect := sent
			if code == api.CodeUnauthorized {
				// The client adds how to fix its own configuration, ahead of the server's hints.
				if len(got.Hints) != len(sent.Hints)+1 || !strings.Contains(got.Hints[0], project.EnvToken) {
					t.Fatalf("hints = %q", got.Hints)
				}
				expect.Hints = got.Hints
			}
			if !reflect.DeepEqual(*got, expect) {
				t.Errorf("error = %+v\nwant    %+v", *got, expect)
			}
			if got.Code.ExitCode() != code.ExitCode() {
				t.Errorf("exit code %d, want %d", got.Code.ExitCode(), code.ExitCode())
			}
		})
	}
}

func TestHTTPRepliesThatAreNotOurs(t *testing.T) {
	tests := []struct {
		name     string
		token    string
		handler  http.HandlerFunc
		wantCode api.Code
		wantIn   string
		notIn    string
	}{
		{
			name:  "a proxy's bad gateway page",
			token: "tok",
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusBadGateway)
				io.WriteString(w, "<html>bad gateway</html>")
			},
			wantCode: api.CodeUnavailable, wantIn: "502",
		},
		{
			name:     "a 401 without our envelope and no token configured",
			handler:  func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusUnauthorized) },
			wantCode: api.CodeUnauthorized, wantIn: "set " + project.EnvToken,
		},
		{
			name:     "a 401 without our envelope although a token was sent",
			token:    "wrong",
			handler:  func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusUnauthorized) },
			wantCode: api.CodeUnauthorized, wantIn: "does not accept the token",
		},
		{
			name:  "a redirect is reported, not followed",
			token: "tok",
			handler: func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/moved" {
					t.Error("the client followed the redirect")
				}
				w.Header().Set("Location", "https://elsewhere.example/moved")
				w.WriteHeader(http.StatusMovedPermanently)
			},
			wantCode: api.CodeUsage, wantIn: "https://elsewhere.example/moved",
		},
		{
			name:     "some other web server",
			token:    "tok",
			handler:  func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) },
			wantCode: api.CodeInternal, wantIn: "/healthz",
		},
		{
			name:     "a 200 that is not JSON",
			token:    "tok",
			handler:  func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "welcome") },
			wantCode: api.CodeInternal, wantIn: "/healthz",
		},
		{
			name:     "a 200 with nothing in it",
			token:    "tok",
			handler:  func(w http.ResponseWriter, r *http.Request) {},
			wantCode: api.CodeInternal, wantIn: "/healthz",
		},
		{
			// Not the token, which a server refuses with 401, and not a server of
			// ours, whose refusals say what they are: something in front of it.
			name:  "a 403 without our envelope is not about the token",
			token: "tok",
			handler: func(w http.ResponseWriter, r *http.Request) {
				http.Error(w, "<html>denied</html>", http.StatusForbidden)
			},
			wantCode: api.CodeUnauthorized, wantIn: "what stands in front of the server", notIn: project.EnvToken,
		},
		{
			name:     "a 200 that is JSON and no object",
			token:    "tok",
			handler:  func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, `[1,2,3]`) },
			wantCode: api.CodeInternal, wantIn: "/healthz",
		},
		{
			name:  "an error envelope without a class is not trusted",
			token: "tok",
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusTeapot)
				io.WriteString(w, `{"error":{"message":"x"}}`)
			},
			wantCode: api.CodeInternal, wantIn: "418",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _ := serve(t, tt.token, tt.handler)
			err := c.Call(context.Background(), api.OpReady, api.ReadyArgs{}, &api.ReadyResult{})
			e := wantError(t, err, tt.wantCode)
			all := e.Message + "\n" + strings.Join(e.Hints, "\n")
			if !strings.Contains(all, tt.wantIn) {
				t.Errorf("error %q %q does not mention %q", e.Message, e.Hints, tt.wantIn)
			}
			if tt.notIn != "" && strings.Contains(all, tt.notIn) {
				t.Errorf("error %q %q mentions %q", e.Message, e.Hints, tt.notIn)
			}
		})
	}
}

// A server of ours answers an operation with {"result":…} or {"error":{…}} and with
// nothing else. A 200 whose JSON holds neither is some other service's: a mock, a
// development server that answers every POST, the default route of a gateway. Taken
// for a result it would be an empty one: with the variable pointing at the wrong port,
// `ready` would say that nothing is ready and a `done` or a `note` would be written
// nowhere, exit 0, and the wrong address never mentioned.
func TestHTTPReplyThatIsNoEnvelopeIsNotAResult(t *testing.T) {
	for name, body := range map[string]string{
		"an empty object":                    `{}`,
		"some other service's JSON":          `{"status":"ok","data":[1,2,3]}`,
		"null":                               `null`,
		"an error object that says nothing":  `{"error":{}}`,
		"an error object without a class":    `{"error":{"message":"no"}}`,
		"an error object without a message":  `{"error":{"code":"conflict"}}`,
		"an error that is null, and nothing": `{"error":null}`,
		"a result under another name":        `{"Results":{"total":3}}`,
	} {
		t.Run(name, func(t *testing.T) {
			c, srv := serve(t, "tok", func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				io.WriteString(w, body)
			})
			res := api.ReadyResult{Total: -1}
			err := c.Call(context.Background(), api.OpReady, api.ReadyArgs{}, &res)
			e := wantError(t, err, api.CodeInternal)
			if !strings.Contains(e.Message, srv.URL) || !strings.Contains(e.Message, "neither the result of an operation nor an error") || !strings.Contains(e.Hints[0], srv.URL+"/healthz") {
				t.Errorf("error %q %q should name the address, say what the reply lacks and how to check the address", e.Message, e.Hints)
			}
			if res.Total != -1 || res.Tasks != nil {
				t.Errorf("the result was written to: %+v", res)
			}
		})
	}

	// What a server of ours sends stays what it was: a result that is null, for an
	// operation that returns nothing, and an error at status 200 that is one.
	for _, body := range []string{`{"result":null}`, `{"result":{}}`, `{"result":{"total":3},"error":null}`} {
		c, _ := serve(t, "tok", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, body) })
		if err := c.Call(context.Background(), api.OpReady, api.ReadyArgs{}, &api.ReadyResult{}); err != nil {
			t.Errorf("%s: %v", body, err)
		}
	}
	c, _ := serve(t, "tok", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"error":{"code":"conflict","message":"T-41 is held","hints":["x claim --next"]}}`)
	})
	if e := wantError(t, c.Call(context.Background(), api.OpReady, nil, nil), api.CodeConflict); e.Message != "T-41 is held" {
		t.Errorf("an error at status 200: %+v", e)
	}
}

// The line about the token is added to a refused token and to nothing else. A server
// refuses a token with 401; what else it refuses in the same class (a host name it does
// not answer to, a request from another origin) it refuses with 403, without having
// looked at the token.
func TestHTTPBlamesTheTokenOnlyForARefusedToken(t *testing.T) {
	refusal := api.Errorf(api.CodeUnauthorized, "refused").Hint("the server's own hint")
	for status, wantTokenHint := range map[int]bool{http.StatusUnauthorized: true, http.StatusForbidden: false, http.StatusOK: false} {
		for _, token := range []string{"", "tok"} {
			c, _ := serve(t, token, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(status)
				json.NewEncoder(w).Encode(api.Response{Error: refusal})
			})
			e := wantError(t, c.Call(context.Background(), api.OpReady, nil, nil), api.CodeUnauthorized)
			if got := strings.Contains(strings.Join(e.Hints, "\n"), project.EnvToken); got != wantTokenHint {
				t.Errorf("status %d, token %q: hints %q; a line about %s: %v, want %v", status, token, e.Hints, project.EnvToken, got, wantTokenHint)
			}
			if e.Hints[len(e.Hints)-1] != "the server's own hint" {
				t.Errorf("status %d: the server's hint is gone: %q", status, e.Hints)
			}
		}
	}
}

// An unreachable server is `unavailable` (retryable) and the hint names the URL.
func TestHTTPUnreachable(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := "http://" + ln.Addr().String()
	ln.Close() // nothing listens there now

	c := NewHTTP(addr, "tok", "demo", testMeta)
	defer c.Close()
	e := wantError(t, c.Call(context.Background(), api.OpPrime, api.PrimeArgs{}, &api.PrimeResult{}), api.CodeUnavailable)
	if !e.Retryable {
		t.Error("an unreachable server should be retryable")
	}
	if !strings.Contains(e.Message, addr) || !strings.Contains(e.Hints[0], addr) {
		t.Errorf("message %q and first hint %q should name %s", e.Message, e.Hints[0], addr)
	}
	if e.Code.ExitCode() != api.ExitFailure {
		t.Errorf("exit code = %d", e.Code.ExitCode())
	}
}

func TestHTTPTimeoutAndInterrupt(t *testing.T) {
	release := make(chan struct{})
	c, _ := serve(t, "tok", func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	})
	defer close(release)

	t.Run("no answer in time", func(t *testing.T) {
		c.SetTimeout(50 * time.Millisecond)
		defer c.SetTimeout(DefaultTimeout)
		e := wantError(t, c.Call(context.Background(), api.OpReady, nil, nil), api.CodeUnavailable)
		if !strings.Contains(e.Message, "no answer within 50ms") {
			t.Errorf("message = %q", e.Message)
		}
	})
	// A connection that could not be made in time was given up by the dialler, after
	// its own bound: the message does not name the bound on an answer, which nobody
	// waited for.
	t.Run("no connection in time", func(t *testing.T) {
		dial := &url.Error{Op: "Post", URL: "http://192.0.2.1:7878/v1/demo/ready", Err: &net.OpError{Op: "dial", Net: "tcp", Err: os.ErrDeadlineExceeded}}
		e := wantError(t, c.unreachable(context.Background(), dial), api.CodeUnavailable)
		if !strings.Contains(e.Message, "no connection could be made in time") || strings.Contains(e.Message, "within") {
			t.Errorf("message = %q", e.Message)
		}
	})
	t.Run("interrupted", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		time.AfterFunc(50*time.Millisecond, cancel)
		e := wantError(t, c.Call(ctx, api.OpReady, nil, nil), api.CodeUnavailable)
		if !strings.Contains(e.Message, "interrupted") {
			t.Errorf("message = %q", e.Message)
		}
	})
}

func TestHTTPRefusesOversizedRequestWithoutSending(t *testing.T) {
	c, _ := serve(t, "tok", func(w http.ResponseWriter, r *http.Request) {
		t.Error("the request was sent")
	})
	big := api.NoteArgs{Task: "T-1", Kind: api.NoteProgress, Body: strings.Repeat("x", MaxRequestBytes)}
	wantError(t, c.Call(context.Background(), api.OpNote, big, nil), api.CodeUsage)
}

func TestHTTPSendsNoAuthorizationWithoutAToken(t *testing.T) {
	c, _ := serve(t, "", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := r.Header["Authorization"]; ok {
			t.Errorf("Authorization header sent without a token: %q", r.Header.Get("Authorization"))
		}
		io.WriteString(w, `{"result":{}}`)
	})
	if err := c.Call(context.Background(), api.OpExport, nil, nil); err != nil {
		t.Fatal(err)
	}
}
