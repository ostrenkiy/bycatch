package buffer_test

import (
	"bytes"
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/buffer/buffertest"
	"github.com/ostrenkiy/bycatch/internal/store"
)

// newPath is where a test keeps its buffer: in a project directory that does not exist
// yet, as on a machine where nothing was ever noted.
func newPath(t testing.TB) string {
	t.Helper()
	return buffer.Path(filepath.Join(t.TempDir(), "data", "demo"))
}

func TestFileHoldsToTheContract(t *testing.T) {
	buffertest.Run(t, func(t *testing.T) func() buffer.Buffer {
		path := newPath(t)
		return func() buffer.Buffer { return buffer.Open(path) }
	})
}

// The plan's rule for the file: "Only add creates the file; reading never does." A
// repository where nothing was noted gets no file, and no directory for one, from a
// brief, a hook or a look at the list.
func TestOnlyAddCreatesTheFile(t *testing.T) {
	ctx := context.Background()
	path := newPath(t)
	b := buffer.Open(path)
	defer b.Close()
	kind := "task"

	b.List(ctx)
	b.Get(ctx, 1)
	b.Update(ctx, 1, buffer.Change{Kind: &kind})
	b.Sort(ctx, 1, buffer.Sorting{Outcome: buffer.Dropped, At: buffertest.Start})
	b.Ask(ctx, "sess-a", 1, buffertest.Start)
	b.EndSession(ctx, buffer.End{Session: "sess-a", Actor: "claude-code", At: buffertest.Start})
	b.Ends(ctx)
	if err := b.Close(); err != nil {
		t.Errorf("closing a buffer that was never opened: %v", err)
	}
	for _, p := range []string{path, filepath.Dir(path), filepath.Dir(filepath.Dir(path))} {
		if _, err := os.Lstat(p); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s exists after calls that only read or found nothing (%v)", p, err)
		}
	}

	if _, err := b.Add(ctx, buffer.Note{Title: "Tune the cache size", Actor: "claude-code", Session: "sess-a", At: buffertest.Start}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		t.Fatalf("after the first add the file is not there: %v", err)
	}
	if filepath.Base(path) != "buffer.db" {
		t.Errorf("the file is %s, want buffer.db", filepath.Base(path))
	}
}

// The buffer's file is opened with the settings of the project's store (the plan: "The
// buffer opens its file with the same settings"), and carries its own schema version.
func TestFileSettings(t *testing.T) {
	ctx := context.Background()
	path := newPath(t)
	b := buffer.Open(path)
	if _, err := b.Add(ctx, buffer.Note{Title: "Tune the cache size", Actor: "claude-code", Session: "sess-a", At: buffertest.Start}); err != nil {
		t.Fatal(err)
	}
	b.Close()

	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var mode string
	var version int
	if err := db.QueryRow("PRAGMA journal_mode").Scan(&mode); err != nil || mode != "wal" {
		t.Errorf("journal mode %q (%v), want wal", mode, err)
	}
	if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != buffer.SchemaVersion {
		t.Errorf("schema version %d (%v), want %d", version, err, buffer.SchemaVersion)
	}
	var tables []string
	rows, err := db.Query("SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' ORDER BY name")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		rows.Scan(&name)
		tables = append(tables, name)
	}
	if got := strings.Join(tables, " "); got != "format item kept session_end" {
		t.Errorf("tables %q, want the buffer's four and none of the store's", got)
	}
}

// A file under the buffer's name that this program did not write is left alone, and the
// error speaks of the buffer.
func TestFileThatIsNotABuffer(t *testing.T) {
	ctx := context.Background()
	path := newPath(t)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("CREATE TABLE somebody_elses (x INTEGER)"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	before, _ := os.ReadFile(path)

	b := buffer.Open(path)
	defer b.Close()
	_, err = b.Add(ctx, buffer.Note{Title: "Tune the cache size", Actor: "claude-code", Session: "sess-a", At: buffertest.Start})
	e := api.AsError(err)
	if err == nil || e.Code != api.CodeInternal || !strings.Contains(e.Message, "did not create") || len(e.Hints) == 0 {
		t.Fatalf("add into a foreign file: %+v", e)
	}
	if _, err := b.List(ctx); err == nil {
		t.Error("list from a foreign file succeeded")
	}
	b.Close()
	if after, _ := os.ReadFile(path); !bytes.Equal(before, after) {
		t.Error("the foreign file was changed")
	}

	// A newer buffer than this program knows is refused in words about the buffer.
	newer := newPath(t)
	nb := buffer.Open(newer)
	if _, err := nb.Add(ctx, buffer.Note{Title: "x", Actor: "a", Session: "s", At: buffertest.Start}); err != nil {
		t.Fatal(err)
	}
	nb.Close()
	db, _ = sql.Open("sqlite", newer)
	if _, err := db.Exec(fmt.Sprintf("PRAGMA user_version = %d", buffer.SchemaVersion+1) + `; UPDATE format SET readable_from = 99`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	nb = buffer.Open(newer)
	defer nb.Close()
	if _, err := nb.List(ctx); err == nil || !strings.Contains(err.Error(), "the buffer has schema version") {
		t.Errorf("a newer buffer: %v", err)
	}
}

//go:embed testdata/schema_1.sql
var schema1 string

// A buffer that was written before there were copies opens with everything in it: open and
// waiting items, sorted ones, the records of sessions, and the ids, which go on from where
// they were. testdata/schema_1.sql is the schema as the first release wrote it.
func TestAVersion1BufferIsUpgraded(t *testing.T) {
	ctx := context.Background()
	path := newPath(t)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(schema1 + `
		INSERT INTO item (id, title, why, kind, actor, session, noted_at) VALUES (1, 'Tune the cache', 'p95 is over budget', 'task', 'claude-code', 's1', 1798000000);
		INSERT INTO item (id, title, why, kind, waits, owner, done_when, target, answer, actor, session, noted_at, asked_at, failure, failed_at)
			VALUES (2, 'Keep v1?', 'Two customers', 'question', 1, 'ana', 'dw', 'docs/x.md', 'yes', 'claude-code', 's1', 1798000001, 1798000002, 'no answer', 1798000003);
		INSERT INTO item (id, kind, owner, actor, session, noted_at, outcome, pointer, sorted_at) VALUES (3, 'decision', 'ana', 'claude-code', 's1', 1798000004, 'sent', 'docs/decisions.md:3', 1798000005);
		INSERT INTO item (id, actor, session, noted_at, outcome, sorted_at) VALUES (9, 'claude-code', 's1', 1798000006, 'dropped', 1798000007);
		INSERT INTO session_end (session, actor, reason, ended_at, items_left) VALUES ('s1', 'claude-code', 'clear', 1798000008, 2);
		PRAGMA user_version = 1`); err != nil {
		t.Fatal(err)
	}
	dump := func(db *sql.DB, table string) string {
		t.Helper()
		rows, err := db.Query("SELECT * FROM " + table + " ORDER BY id")
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		names, _ := rows.Columns()
		var out strings.Builder
		for rows.Next() {
			cells := make([]any, len(names))
			for i := range cells {
				cells[i] = new(any)
			}
			if err := rows.Scan(cells...); err != nil {
				t.Fatal(err)
			}
			for i, c := range cells {
				fmt.Fprintf(&out, "%s=%v ", names[i], *c.(*any))
			}
			out.WriteString("\n")
		}
		return out.String()
	}
	items, ends := dump(db, "item"), dump(db, "session_end")
	db.Close()

	b := buffer.Open(path)
	list, err := b.List(ctx)
	if err != nil || len(list) != 2 || list[0].Title != "Tune the cache" || list[1].Answer != "yes" || !list[1].Waits {
		t.Fatalf("the list after the upgrade: %+v, %v", list, err)
	}
	if it, err := b.Get(ctx, 3); err != nil || it.Outcome != buffer.Sent || it.Pointer != "docs/decisions.md:3" || !it.KeptUntil.IsZero() {
		t.Errorf("an item that was sent before the upgrade: %+v, %v", it, err)
	}
	if copies, err := b.Kept(ctx); err != nil || len(copies) != 0 {
		t.Errorf("copies: %+v, %v", copies, err)
	}
	b.Close()

	db, _ = sql.Open("sqlite", path)
	// Later versions added columns, each empty in a row from before, but for the key, which every
	// row has now, each its own.
	now := dump(db, "item")
	keys := regexp.MustCompile(`note_key=[0-9a-f]{32} `)
	if found := keys.FindAllString(now, -1); len(slices.Compact(slices.Sorted(slices.Values(found)))) != 4 {
		t.Errorf("the keys after the upgrade: %q", found)
	}
	if got := strings.ReplaceAll(keys.ReplaceAllString(now, ""), "held_by= held_until=<nil> noted_by= answer_by= prepared=0 approved= part_of= "+
		"branch= commit_id= files= seen_session= seen_at=<nil> lines= sealed= answered_at=<nil> former= night_state= night_by= night_at=<nil> night_note= ", ""); got != items {
		t.Errorf("the items after the upgrade:\n%s\nwant\n%s", got, items)
	}
	if got := dump(db, "session_end"); got != ends {
		t.Errorf("the sessions after the upgrade:\n%s\nwant\n%s", got, ends)
	}
	db.Close()

	b = buffer.Open(path)
	defer b.Close()
	it, err := b.Add(ctx, buffer.Note{Title: "One more", Actor: "a", Session: "s", At: buffertest.Start})
	if err != nil || it.ID != 10 {
		t.Errorf("the next item is %s (%v), want B-10", it.Ref, err)
	}
	if _, err := b.Sort(ctx, 1, buffer.Sorting{Outcome: buffer.Dropped, At: buffertest.Start, Keep: buffertest.Start.Add(time.Hour)}); err != nil {
		t.Error(err)
	}
	if copies, err := b.Kept(ctx); err != nil || len(copies) != 1 || copies[0].Item.Title != "Tune the cache" {
		t.Errorf("a copy in an upgraded buffer: %+v, %v", copies, err)
	}
}

// The store's own opener still makes the store's own file: giving the opener a schema
// did not change what it does without one.
func TestStoreOpenIsUnchanged(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "demo", "store.db")
	s, err := store.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	var version, tasks int
	if err := s.Peek(ctx, "PRAGMA user_version").Scan(&version); err != nil || version != store.SchemaVersion {
		t.Errorf("the store's schema version is %d (%v), want %d", version, err, store.SchemaVersion)
	}
	if err := s.Peek(ctx, "SELECT count(*) FROM sqlite_master WHERE name = 'task'").Scan(&tasks); err != nil || tasks != 1 {
		t.Errorf("the store has no task table (%d, %v)", tasks, err)
	}
	s.Close()

	// And the buffer's file is no store: the store's opener finds no task table there
	// because the two files are apart, each with its own schema.
	bpath := newPath(t)
	b := buffer.Open(bpath)
	if _, err := b.Add(ctx, buffer.Note{Title: "x", Actor: "a", Session: "s", At: buffertest.Start}); err != nil {
		t.Fatal(err)
	}
	b.Close()
	db, _ := sql.Open("sqlite", bpath)
	defer db.Close()
	if err := db.QueryRow("SELECT count(*) FROM sqlite_master WHERE name = 'task'").Scan(&tasks); err != nil || tasks != 0 {
		t.Errorf("the buffer's file holds a task table (%d, %v)", tasks, err)
	}
}

// ---------------------------------------------------------------------------------------
// Writers in separate processes
// ---------------------------------------------------------------------------------------

// The variables that turn a run of this test binary into one writer.
const (
	helperPath  = "BUFFER_TEST_WRITER_PATH"
	helperName  = "BUFFER_TEST_WRITER_NAME"
	helperCount = "BUFFER_TEST_WRITER_COUNT"
	helperGate  = "BUFFER_TEST_WRITER_GATE"
)

// TestMain lets the test binary stand in for a session's process: with the variables
// above set it waits for the gate, adds its items and exits, and runs no test.
func TestMain(m *testing.M) {
	path := os.Getenv(helperPath)
	if path == "" {
		os.Exit(m.Run())
	}
	os.Exit(writer(path, os.Getenv(helperName), os.Getenv(helperCount), os.Getenv(helperGate)))
}

func writer(path, name, count, gate string) int {
	n, err := strconv.Atoi(count)
	if err != nil {
		fmt.Fprintln(os.Stderr, "writer: bad count:", err)
		return 2
	}
	// Every writer starts its work at the same moment: when the gate file appears.
	for deadline := time.Now().Add(30 * time.Second); ; {
		if _, err := os.Stat(gate); err == nil {
			break
		}
		if time.Now().After(deadline) {
			fmt.Fprintln(os.Stderr, "writer: the gate never opened")
			return 2
		}
		time.Sleep(2 * time.Millisecond)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	b := buffer.Open(path)
	defer b.Close()
	for i := range n {
		it, err := b.Add(ctx, buffer.Note{
			Title: fmt.Sprintf("%s item %d", name, i), Why: "noted by a process of its own",
			Actor: "claude-code", Session: name, At: buffertest.Start,
		})
		if err != nil {
			fmt.Fprintln(os.Stderr, "writer: add:", err)
			return 1
		}
		fmt.Println(it.ID)
	}
	return 0
}

// The plan: the buffer's "test suite includes writers in separate processes". Sessions
// in different worktrees are different processes, and the first of them finds no file:
// here they all start on a path that does not exist, at the same moment.
func TestWritersInSeparateProcesses(t *testing.T) {
	const writers, each = 6, 20
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	path := newPath(t)
	gate := filepath.Join(t.TempDir(), "go")

	type result struct {
		out, errOut string
		err         error
	}
	results := make([]result, writers)
	var wg sync.WaitGroup
	cmds := make([]*exec.Cmd, writers)
	for w := range writers {
		cmd := exec.Command(self)
		cmd.Env = append(os.Environ(),
			helperPath+"="+path, helperName+"="+fmt.Sprintf("sess-%d", w),
			helperCount+"="+strconv.Itoa(each), helperGate+"="+gate)
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		cmds[w] = cmd
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := cmd.Wait()
			results[w] = result{stdout.String(), stderr.String(), err}
		}()
	}
	if err := os.WriteFile(gate, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	wg.Wait()

	seen := map[string]bool{}
	for w, r := range results {
		if r.err != nil {
			t.Errorf("writer %d: %v\n%s", w, r.err, r.errOut)
			continue
		}
		ids := strings.Fields(r.out)
		if len(ids) != each {
			t.Errorf("writer %d reported %d ids, want %d", w, len(ids), each)
		}
		for _, id := range ids {
			if seen[id] {
				t.Errorf("the id %s was given to two writers", id)
			}
			seen[id] = true
		}
	}

	b := buffer.Open(path)
	defer b.Close()
	items, err := b.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != writers*each || len(seen) != writers*each {
		t.Fatalf("%d processes added %d items each: %d ids given out, %d items in the buffer", writers, each, len(seen), len(items))
	}
	perSession := map[string]int{}
	for _, it := range items {
		perSession[it.Session]++
		if !seen[strconv.FormatInt(it.ID, 10)] {
			t.Errorf("%s is in the buffer and no writer reported it", it.Ref)
		}
	}
	for w := range writers {
		if n := perSession[fmt.Sprintf("sess-%d", w)]; n != each {
			t.Errorf("writer %d has %d items in the buffer, want %d", w, n, each)
		}
	}
}

//go:embed upgrade_2.sql
var upgrade2 string

// A buffer of version 2, with a copy that was kept: the copy, the items and their ids are
// there after the upgrade, and the item of the copy can come back.
func TestAVersion2BufferIsUpgraded(t *testing.T) {
	path := newPath(t)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(schema1 + upgrade2 + `
		INSERT INTO item (id, title, why, kind, waits, actor, session, noted_at) VALUES (4, 'Keep v1?', 'Two customers', 'question', 1, 'claude-code', 's1', 1798000000);
		INSERT INTO item (id, kind, owner, actor, session, noted_at, outcome, pointer, sorted_at) VALUES (5, 'decision', 'ana', 'claude-code', 's1', 1798000001, 'sent', 'docs/v1.md:3', 1798000002);
		INSERT INTO kept (id, item, title, why, done_when, target, answer, outcome, pointer, sorted_at, trace, until)
			VALUES (7, 5, 'Keep v1', 'Two customers', '', '', '', 'sent', 'docs/v1.md:3', 1798000002, 'a trace', 1799000000);
		PRAGMA user_version = 2`); err != nil {
		t.Fatal(err)
	}
	db.Close()

	ctx := context.Background()
	b := buffer.Open(path)
	defer b.Close()
	if list, err := b.List(ctx); err != nil || len(list) != 1 || list[0].Ref != "B-4" || list[0].Title != "Keep v1?" || !list[0].Waits {
		t.Errorf("the list after the upgrade: %+v, %v", list, err)
	}
	copies, err := b.Kept(ctx)
	if err != nil || len(copies) != 1 || copies[0].ID != 7 || copies[0].Item.Title != "Keep v1" || copies[0].Trace != "a trace" {
		t.Fatalf("the copy after the upgrade: %+v, %v", copies, err)
	}
	if it, err := b.Restore(ctx, 7, ""); err != nil || it.Ref != "B-5" || it.Title != "Keep v1" || !it.Open() {
		t.Errorf("the item that came back: %+v, %v", it, err)
	}
	if _, err := b.Reserve(ctx, 5, "a", time.Minute); err != nil {
		t.Errorf("reserve in an upgraded buffer: %v", err)
	}
}

// A later version that only adds something leaves the file open to this one. This program reads
// and writes it, and does not take it back to its own version.
func TestALaterBufferThatOnlyAddedIsUsed(t *testing.T) {
	ctx := context.Background()
	path := newPath(t)
	b := buffer.Open(path)
	note := buffer.Note{Title: "x", Actor: "a", Session: "s", At: buffertest.Start}
	if _, err := b.Add(ctx, note); err != nil {
		t.Fatal(err)
	}
	b.Close()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(fmt.Sprintf("ALTER TABLE item ADD COLUMN night TEXT NOT NULL DEFAULT 'no'; PRAGMA user_version = %d", buffer.SchemaVersion+1)); err != nil {
		t.Fatal(err)
	}
	b = buffer.Open(path)
	defer b.Close()
	if it, err := b.Add(ctx, note); err != nil || it.Ref != "B-2" {
		t.Errorf("add: %+v, %v", it, err)
	}
	if _, err := b.Sort(ctx, 1, buffer.Sorting{Outcome: buffer.Dropped, At: buffertest.Start, Keep: buffertest.Start.Add(time.Hour)}); err != nil {
		t.Errorf("sort: %v", err)
	}
	var version int
	if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != buffer.SchemaVersion+1 {
		t.Errorf("the version is %d (%v), want it left at %d", version, err, buffer.SchemaVersion+1)
	}
}
