package core

import (
	"context"
	"encoding/json"
	"errors"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/store"
)

// Dispatch: validate the project name and the caller, decode the arguments strictly,
// run the operation, encode the result. A failure is always an *api.Error.

var agentMeta = api.Meta{Actor: "claude-code", Kind: api.KindAgent, Session: "s1"}

// dispatch calls Dispatch with raw JSON and returns the api error, if any.
func dispatch(t *testing.T, h *Hub, project, op string, meta api.Meta, args string) (json.RawMessage, *api.Error) {
	t.Helper()
	res, err := h.Dispatch(context.Background(), project, op, meta, json.RawMessage(args))
	if err == nil {
		return res, nil
	}
	var ae *api.Error
	if !errors.As(err, &ae) {
		t.Fatalf("Dispatch returned %T (%v), want *api.Error", err, err)
	}
	if len(ae.Hints) == 0 || ae.Message == "" {
		t.Errorf("error without a message or a hint: %#v", ae)
	}
	if res != nil {
		t.Errorf("Dispatch returned both a result and an error")
	}
	return nil, ae
}

func TestDispatchProjectNames(t *testing.T) {
	valid := []string{"myrepo-3fa9", "a", "0", "my.repo_2", strings.Repeat("x", 64)}
	invalid := []string{"", "MyRepo", "-lead", ".hidden", "_x", "has space", "a/b", "../escape", "a\\b", strings.Repeat("x", 65), "naïve", "x\n"}
	w := newWorld(t)
	for _, name := range valid {
		if _, err := dispatch(t, w.hub, name, api.OpReady, agentMeta, `{}`); err != nil {
			t.Errorf("project %q refused: %s", name, err.Message)
		}
	}
	for _, name := range invalid {
		_, err := dispatch(t, w.hub, name, api.OpReady, agentMeta, `{}`)
		if err == nil || err.Code != api.CodeUsage {
			t.Errorf("project %q: %v, want a usage error", name, err)
		}
	}
	// Stores are opened lazily, each in a directory of its own under the data directory
	// (store.Path): one directory per valid name, holding the store and the two files
	// SQLite keeps beside it, and nothing for the names that were refused (no path was
	// ever built from them).
	entries, err := os.ReadDir(w.dir)
	if err != nil {
		t.Fatal(err)
	}
	var dirs []string
	for _, e := range entries {
		if !e.IsDir() {
			t.Errorf("unexpected file in the data directory: %s", e.Name())
			continue
		}
		dirs = append(dirs, e.Name())
		if _, err := os.Stat(store.Path(w.dir, e.Name())); err != nil {
			t.Errorf("project %q has no store where store.Path says: %v", e.Name(), err)
		}
	}
	sort.Strings(dirs)
	sort.Strings(valid)
	if !equal(dirs, valid) {
		t.Errorf("project directories %v, want %v", dirs, valid)
	}
	base := filepath.Base(store.Path(w.dir, "a"))
	files := dataDir(t, w.dir)
	for _, f := range files {
		if name := filepath.Base(f); name != base && name != base+"-wal" && name != base+"-shm" {
			t.Errorf("unexpected file under the data directory: %s (all: %v)", f, files)
		}
	}
	for _, outside := range []string{"escape", "escape.db", base} {
		if _, err := os.Stat(filepath.Join(filepath.Dir(w.dir), outside)); err == nil {
			t.Errorf("%s was created outside the data directory", outside)
		}
	}
}

func TestDispatchProjectsAreSeparateBacklogs(t *testing.T) {
	w := newWorld(t)
	if _, err := dispatch(t, w.hub, "one", api.OpAdd, agentMeta, `{"title":"in one"}`); err != nil {
		t.Fatal(err.Message)
	}
	res, err := dispatch(t, w.hub, "two", api.OpAdd, agentMeta, `{"title":"in two"}`)
	if err != nil {
		t.Fatal(err.Message)
	}
	var added api.AddResult
	if err := json.Unmarshal(res, &added); err != nil || added.Created.ID != "T-1" {
		t.Errorf("the second project's first task is %+v (%v), want T-1", added.Created, err)
	}
	if _, err := dispatch(t, w.hub, "two", api.OpShow, agentMeta, `{"id":"T-2"}`); err == nil || err.Code != api.CodeNotFound {
		t.Errorf("project two sees project one's tasks: %v", err)
	}
}

func TestDispatchCaller(t *testing.T) {
	w := newWorld(t)
	bad := map[string]api.Meta{
		"no actor":             {Kind: api.KindAgent, Session: "s1"},
		"blank actor":          {Actor: "  ", Kind: api.KindAgent, Session: "s1"},
		"no kind":              {Actor: "a", Session: "s1"},
		"an unknown kind":      {Actor: "a", Kind: "robot", Session: "s1"},
		"no session":           {Actor: "a", Kind: api.KindAgent},
		"a session of 2 lines": {Actor: "a", Kind: api.KindAgent, Session: "s\n1"},
		"an actor with a tab":  {Actor: "a\tb", Kind: api.KindPerson, Session: "s1"},
		"a padded session":     {Actor: "a", Kind: api.KindPerson, Session: " s1"},
		"a very long actor":    {Actor: strings.Repeat("a", 201), Kind: api.KindPerson, Session: "s1"},
	}
	for name, meta := range bad {
		_, err := dispatch(t, w.hub, testProject, api.OpReady, meta, `{}`)
		if err == nil || err.Code != api.CodeUsage {
			t.Errorf("%s: %v, want a usage error", name, err)
		}
	}
	good := []api.Meta{
		{Actor: "claude-code", Kind: api.KindAgent, Session: "0b7c1e52-8d3f-4c8e-9a6b-1f2e3d4c5b6a"},
		{Actor: "Мария Иванова", Kind: api.KindPerson, Session: "wt-1a2b3c4d"},
	}
	for _, meta := range good {
		if _, err := dispatch(t, w.hub, testProject, api.OpReady, meta, `{}`); err != nil {
			t.Errorf("%+v refused: %s", meta, err.Message)
		}
	}
}

// Every operation of the contract is in the table; one that were not would answer "not
// implemented yet" with a hint. Anything else is a usage error that lists the operations.
func TestDispatchOperations(t *testing.T) {
	w := newWorld(t)
	for _, op := range []string{api.OpAdd, api.OpClaim, api.OpShow, api.OpNote, api.OpUpdate, api.OpDone,
		api.OpReopen, api.OpCancel, api.OpAsk, api.OpAnswer, api.OpReady, api.OpGroom, api.OpDigest, api.OpPrime,
		api.OpQuery, api.OpExport, api.OpSessionStart, api.OpSessionEnd} {
		if _, ok := ops[op]; !ok {
			t.Errorf("operation %q is not in the table", op)
		}
	}
	if len(ops) != len(api.Ops) {
		t.Errorf("the table has %d operations, the contract lists %d", len(ops), len(api.Ops))
	}
	for op := range ops {
		if !isKnownOp(op) {
			t.Errorf("the table has %q, which api.Ops does not list", op)
		}
	}
	for _, op := range api.Ops {
		if _, ok := ops[op]; ok {
			continue
		}
		_, err := dispatch(t, w.hub, testProject, op, agentMeta, `{}`)
		if err == nil || err.Code != api.CodeInternal || !strings.Contains(err.Message, "not implemented yet") || !strings.Contains(err.Message, op) {
			t.Errorf("%s: %v, want a clear not-implemented error", op, err)
		}
	}
	for _, op := range []string{"", "delete", "ADD", "add ", "session-end"} {
		_, err := dispatch(t, w.hub, testProject, op, agentMeta, `{}`)
		if err == nil || err.Code != api.CodeUsage || !hasHint(err, api.OpAdd) {
			t.Errorf("operation %q: %v, want a usage error that lists the operations", op, err)
		}
	}
}

// The arguments are decoded strictly: a field the operation does not have is a usage
// error, not something to ignore.
func TestDispatchDecodesStrictly(t *testing.T) {
	w := newWorld(t)
	if _, err := dispatch(t, w.hub, testProject, api.OpAdd, agentMeta, `{"title":"first","done_when":["x"]}`); err != nil {
		t.Fatal(err.Message)
	}
	before := w.snapshot()
	for op := range ops {
		for name, args := range map[string]string{
			"an unknown field":          `{"no_such_field": 1}`,
			"a misspelt field":          `{"taks": "T-1", "titel": "x"}`,
			"an array":                  `["T-1"]`,
			"a string":                  `"T-1"`,
			"broken JSON":               `{"task": `,
			"two values":                `{} {}`,
			"a trailing comma":          `{"task":"T-1",}`,
			"a field of the wrong type": `{"limit":"ten","task":7,"title":7,"id":7,"question":7,"reason":7}`,
		} {
			_, err := dispatch(t, w.hub, testProject, op, agentMeta, args)
			if err == nil || err.Code != api.CodeUsage {
				t.Errorf("%s with %s: %v, want a usage error", op, name, err)
			}
		}
	}
	if after := w.snapshot(); after != before {
		t.Errorf("refused arguments changed the store:\n%s", diffLines(before, after))
	}
	// No arguments at all are the zero value: fine for an operation that needs none.
	for _, args := range []string{``, `null`, `{}`, ` {} `} {
		if _, err := dispatch(t, w.hub, testProject, api.OpReady, agentMeta, args); err != nil {
			t.Errorf("ready with arguments %q: %s", args, err.Message)
		}
		if _, err := dispatch(t, w.hub, testProject, api.OpAdd, agentMeta, args); err == nil || err.Code != api.CodeUsage {
			t.Errorf("add with arguments %q: %v, want the usage error for a missing title", args, err)
		}
	}
	// Field names are matched as the contract spells them.
	res, err := dispatch(t, w.hub, testProject, api.OpClaim, agentMeta, `{"next":true,"max_tokens":200,"ttl_seconds":60}`)
	if err != nil {
		t.Fatal(err.Message)
	}
	var claimed api.ClaimResult
	if json.Unmarshal(res, &claimed) != nil || !claimed.Claimed {
		t.Errorf("claim result %s", res)
	}
}

// A failure that reaches a user is an *api.Error with a class and at least one hint,
// also when nobody planned for it.
func TestDispatchUnplannedFailures(t *testing.T) {
	t.Run("a panic inside an operation", func(t *testing.T) {
		w := newWorld(t)
		type none struct{}
		ops["test_panic"] = writeOp(func(c *opCtx, _ *none) (*none, error) {
			if err := c.exec(`INSERT INTO task(title, origin_kind, origin_actor, created_at, updated_at) VALUES('half done', 'agent', 'x', 1, 1)`); err != nil {
				return nil, err
			}
			var m map[string]int
			m["boom"] = 1
			return &none{}, nil
		})
		defer delete(ops, "test_panic")
		_, err := dispatch(t, w.hub, testProject, "test_panic", agentMeta, `{}`)
		if err == nil || err.Code != api.CodeInternal || !strings.Contains(err.Message, "nil map") || !strings.Contains(err.Message, "dispatch_test.go") {
			t.Fatalf("got %v, want an internal error naming the panic and where it happened", err)
		}
		// The transaction was rolled back, and the hub still works.
		if n := w.count(`SELECT count(*) FROM task`); n != 0 {
			t.Errorf("%d tasks survived the panic", n)
		}
		if _, err := dispatch(t, w.hub, testProject, api.OpAdd, agentMeta, `{"title":"after the panic"}`); err != nil {
			t.Errorf("the hub is unusable after a panic: %s", err.Message)
		}
	})
	t.Run("an error that is not an api error", func(t *testing.T) {
		w := newWorld(t)
		type none struct{}
		ops["test_error"] = readOp(func(c *opCtx, _ *none) (*none, error) {
			_, err := c.ints(`SELECT no_such_column FROM task`)
			return nil, err
		}, nil, nil)
		defer delete(ops, "test_error")
		_, err := dispatch(t, w.hub, testProject, "test_error", agentMeta, `{}`)
		if err == nil || err.Code != api.CodeInternal || !strings.Contains(err.Message, "no_such_column") || err.Retryable {
			t.Fatalf("got %v, want an internal error carrying the cause", err)
		}
	})
	t.Run("no data directory", func(t *testing.T) {
		h := NewHub(Options{})
		defer h.Close()
		_, err := dispatch(t, h, testProject, api.OpReady, agentMeta, `{}`)
		if err == nil || err.Code != api.CodeInternal || !hasHint(err, "BYCATCH_DATA_DIR") {
			t.Fatalf("got %v, want an error that names the variable to set", err)
		}
	})
	t.Run("a data directory that cannot be used", func(t *testing.T) {
		file := filepath.Join(t.TempDir(), "not-a-directory")
		if err := os.WriteFile(file, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		h := NewHub(Options{DataDir: file})
		defer h.Close()
		_, err := dispatch(t, h, testProject, api.OpReady, agentMeta, `{}`)
		if err == nil || err.Code != api.CodeInternal || !strings.Contains(err.Message, file) {
			t.Fatalf("got %v, want an error naming the path", err)
		}
		// The failure is not remembered: once the directory is usable, so is the hub.
		os.Remove(file)
		if _, err := dispatch(t, h, testProject, api.OpReady, agentMeta, `{}`); err != nil {
			t.Errorf("after the directory became usable: %s", err.Message)
		}
	})
	t.Run("a cancelled request", func(t *testing.T) {
		w := newWorld(t)
		w.agent("s1").file("task")
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := w.hub.Dispatch(ctx, testProject, api.OpAdd, agentMeta, json.RawMessage(`{"title":"never"}`))
		var ae *api.Error
		if !errors.As(err, &ae) || ae.Code != api.CodeUnavailable || !ae.Retryable || len(ae.Hints) == 0 {
			t.Fatalf("got %v, want a retryable unavailable error", err)
		}
		if n := w.count(`SELECT count(*) FROM task`); n != 1 {
			t.Errorf("%d tasks after a cancelled add", n)
		}
	})
	t.Run("a busy store", func(t *testing.T) {
		w := newWorld(t)
		w.agent("s1").file("task")
		// Another process holds the write lock for longer than this request will wait.
		other, err := store.Open(context.Background(), store.Path(w.dir, testProject))
		if err != nil {
			t.Fatal(err)
		}
		defer other.Close()
		locked, release := make(chan struct{}), make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(1)
		go func() {
			defer wg.Done()
			other.Write(context.Background(), func(tx store.Tx) error { close(locked); <-release; return nil })
		}()
		<-locked
		ctx, cancel := context.WithTimeout(context.Background(), 100_000_000) // 100 ms
		defer cancel()
		_, derr := w.hub.Dispatch(ctx, testProject, api.OpAdd, agentMeta, json.RawMessage(`{"title":"while locked"}`))
		close(release)
		wg.Wait()
		var ae *api.Error
		if !errors.As(derr, &ae) || ae.Code != api.CodeUnavailable || !ae.Retryable {
			t.Fatalf("got %v, want a retryable unavailable error", derr)
		}
		// A read is not held up by another process's write transaction.
		if _, err := dispatch(t, w.hub, testProject, api.OpAdd, agentMeta, `{"title":"after the lock"}`); err != nil {
			t.Errorf("after the lock was released: %s", err.Message)
		}
	})
}

// The Hub is safe for concurrent use, and Close closes every store.
func TestHubConcurrentUseAndClose(t *testing.T) {
	w := newWorld(t)
	const workers, each = 8, 25
	var wg sync.WaitGroup
	for i := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			meta := api.Meta{Actor: "claude-code", Kind: api.KindAgent, Session: "worker-" + strconv.Itoa(i)}
			project := []string{"alpha", "beta"}[i%2]
			for j := 0; j < each; j++ {
				args, _ := json.Marshal(api.AddArgs{Title: "task " + strconv.Itoa(i) + "/" + strconv.Itoa(j), DoneWhen: []string{"x"}})
				if _, err := w.hub.Dispatch(context.Background(), project, api.OpAdd, meta, args); err != nil {
					t.Errorf("add: %v", err)
					return
				}
				if _, err := w.hub.Dispatch(context.Background(), project, api.OpReady, meta, json.RawMessage(`{}`)); err != nil {
					t.Errorf("ready: %v", err)
					return
				}
				if _, err := w.hub.Dispatch(context.Background(), project, api.OpClaim, meta, json.RawMessage(`{"next":true}`)); err != nil {
					t.Errorf("claim: %v", err)
					return
				}
			}
		}()
	}
	wg.Wait()
	for _, project := range []string{"alpha", "beta"} {
		res, err := dispatch(t, w.hub, project, api.OpReady, agentMeta, `{}`)
		if err != nil {
			t.Fatal(err.Message)
		}
		var ready api.ReadyResult
		json.Unmarshal(res, &ready)
		// Every task was claimed by someone, exactly once.
		if ready.Total != 0 || ready.Queue.Active != workers/2*each {
			t.Errorf("%s: %d ready and %d active, want 0 and %d", project, ready.Total, ready.Queue.Active, workers/2*each)
		}
	}

	if err := w.hub.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if _, err := dispatch(t, w.hub, "alpha", api.OpReady, agentMeta, `{}`); err == nil || err.Code != api.CodeInternal {
		t.Errorf("Dispatch after Close: %v, want an error", err)
	}
	if err := w.hub.Close(); err != nil {
		t.Errorf("second Close: %v", err)
	}
	// What was written is there for the next process.
	h := w.newHub()
	defer h.Close()
	res, err := dispatch(t, h, "alpha", api.OpReady, agentMeta, `{}`)
	if err != nil {
		t.Fatal(err.Message)
	}
	var ready api.ReadyResult
	json.Unmarshal(res, &ready)
	if ready.Queue.Active != workers/2*each {
		t.Errorf("after reopening: %d active tasks", ready.Queue.Active)
	}
}

// Close while operations are running: each one either finishes or fails with an error;
// none panics, and nothing is half written.
func TestHubCloseWhileInUse(t *testing.T) {
	w := newWorld(t)
	w.agent("s0").file("first")
	h := w.newHub()
	var wg sync.WaitGroup
	stop := make(chan struct{})
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			meta := api.Meta{Actor: "claude-code", Kind: api.KindAgent, Session: "s" + strconv.Itoa(i)}
			for n := 0; ; n++ {
				select {
				case <-stop:
					return
				default:
				}
				// Writes and reads in turn.
				op, args := api.OpReady, json.RawMessage(`{}`)
				if n%2 == 0 {
					op = api.OpAdd
					args, _ = json.Marshal(api.AddArgs{Title: "task " + strconv.Itoa(i) + "/" + strconv.Itoa(n), DoneWhen: []string{"x"}})
				}
				_, err := h.Dispatch(context.Background(), testProject, op, meta, args)
				if err != nil {
					var ae *api.Error
					if !errors.As(err, &ae) || len(ae.Hints) == 0 {
						t.Errorf("after Close: %T %v", err, err)
					}
					return
				}
			}
		}()
	}
	if err := h.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
	close(stop)
	wg.Wait()
	// Every task that was acknowledged is complete: it has its add event and search row.
	if n := w.count(`SELECT count(*) FROM task t WHERE NOT EXISTS (SELECT 1 FROM event e WHERE e.task_id = t.id AND e.op = 'add')
	                    OR NOT EXISTS (SELECT 1 FROM task_search s WHERE s.rowid = t.id)`); n != 0 {
		t.Errorf("%d tasks were left half written", n)
	}
}

// NewHub falls back to the system clock and the default ranker.
func TestNewHubDefaults(t *testing.T) {
	h := NewHub(Options{DataDir: t.TempDir()})
	defer h.Close()
	if h.opts.Clock == nil || h.opts.Ranker == nil {
		t.Fatalf("defaults not filled in: %+v", h.opts)
	}
	res, err := dispatch(t, h, testProject, api.OpAdd, agentMeta, `{"title":"Fix flaky login test","done_when":["passes"]}`)
	if err != nil {
		t.Fatal(err.Message)
	}
	var added api.AddResult
	json.Unmarshal(res, &added)
	if added.Created == nil || added.Created.CreatedAt.Year() < 2026 {
		t.Errorf("created %+v", added.Created)
	}
}

// DESIGN section 1: the core never reads the environment, flags, the working directory
// or the wall clock, and neither it nor the store touches the network. It imports api,
// store, rank, clock and brand, and from the standard library only what cannot do those
// things.
func TestCoreAndStoreImports(t *testing.T) {
	allowed := map[string]map[string]bool{
		".": set("bytes", "context", "database/sql", "encoding/json", "errors", "fmt", "io", "path/filepath",
			"runtime", "sort", "strconv", "strings", "sync", "time", "unicode/utf8",
			"github.com/ostrenkiy/bycatch/internal/api", "github.com/ostrenkiy/bycatch/internal/brand",
			"github.com/ostrenkiy/bycatch/internal/clock", "github.com/ostrenkiy/bycatch/internal/rank",
			"github.com/ostrenkiy/bycatch/internal/store"),
		"../store": set("context", "database/sql", "embed", "errors", "fmt", "net/url", "os", "path/filepath", "strings",
			"sync/atomic", "time", "modernc.org/sqlite", "modernc.org/sqlite/lib",
			"github.com/ostrenkiy/bycatch/internal/api", "github.com/ostrenkiy/bycatch/internal/brand"),
	}
	for dir, ok := range allowed {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			name := filepath.Join(dir, e.Name())
			if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				continue
			}
			f, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.ImportsOnly)
			if err != nil {
				t.Fatal(err)
			}
			for _, imp := range f.Imports {
				path, _ := strconv.Unquote(imp.Path.Value)
				if !ok[path] {
					t.Errorf("%s imports %q", name, path)
				}
			}
			if dir != "." {
				continue
			}
			src, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			for _, banned := range []string{"time.Now(", "time.Since(", "os.Getenv", "os.Getwd"} {
				if strings.Contains(string(src), banned) {
					t.Errorf("%s uses %s; the core takes the time from its clock and everything else from its arguments", name, banned)
				}
			}
		}
	}
}

func set(items ...string) map[string]bool {
	m := map[string]bool{}
	for _, i := range items {
		m[i] = true
	}
	return m
}

// Whatever leaves Dispatch says what to do next: an error that came without a hint
// gets one for its class, and only an unavailable error is marked safe to retry.
func TestEveryErrorLeavesWithAHint(t *testing.T) {
	cases := []struct {
		name      string
		op        string
		err       error
		code      api.Code
		hint      string
		retryable bool
	}{
		{"an error from below the core", api.OpAdd, errors.New("disk I/O error"), api.CodeInternal, "report this message", false},
		{"a usage error without a hint", api.OpAdd, api.Errorf(api.CodeUsage, "bad"), api.CodeUsage, "bycatch add --help", false},
		{"a usage error of a hook operation", api.OpSessionEnd, api.Errorf(api.CodeUsage, "bad"), api.CodeUsage, "bycatch hook session-end --help", false},
		{"a busy store", api.OpClaim, api.Errorf(api.CodeUnavailable, "busy"), api.CodeUnavailable, "run the command again", true},
		{"a conflict without a hint", api.OpDone, api.Errorf(api.CodeConflict, "held"), api.CodeConflict, "nothing was changed", false},
		{"an error that has its own hint", api.OpDone, api.Errorf(api.CodeConflict, "held").Hint("do this"), api.CodeConflict, "do this", false},
	}
	for _, c := range cases {
		e := finishError(c.op, c.err)
		if e.Code != c.code || len(e.Hints) != 1 || !strings.Contains(e.Hints[0], c.hint) || e.Retryable != c.retryable || e.Message == "" {
			t.Errorf("%s: %s %q, hints %q, retryable %v", c.name, e.Code, e.Message, e.Hints, e.Retryable)
		}
	}
	if e := finishError(api.OpAdd, errors.New("disk I/O error")); !strings.Contains(e.Message, "add failed: disk I/O error") {
		t.Errorf("message %q does not say which operation failed", e.Message)
	}
}
