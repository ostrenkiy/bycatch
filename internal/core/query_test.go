package core

import (
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/store"
)

// query (DESIGN section 5): exactly one statement whose first keyword is SELECT, WITH or
// VALUES; anything after the first top-level ';' is a usage error. It runs on a separate
// connection opened read-only with the attached-database limit at zero, with a 5 s
// timeout and a limit of 50 rows by default.

func (a *actor) query(sql string) api.QueryResult {
	a.w.t.Helper()
	return ok[api.QueryResult](a, api.OpQuery, api.QueryArgs{SQL: sql})
}

// cells renders a result's rows for comparison: one string per row, cells joined by "|".
func cells(res api.QueryResult) []string {
	var out []string
	for _, row := range res.Rows {
		parts := make([]string, len(row))
		for i, v := range row {
			b, _ := json.Marshal(v)
			parts[i] = string(b)
		}
		out = append(out, strings.Join(parts, "|"))
	}
	return out
}

func TestQueryReadsTheDocumentedViews(t *testing.T) {
	w := newWorld(t)
	a := w.agent("s1")
	first := a.file("Fix flaky login test", withPriority(1), withKeywords("auth"))
	a.file("Export CSV", blockedBy(first))
	a.ask(first, "Which clock?")

	res := a.query(`SELECT ref, state, priority, parent FROM tasks ORDER BY id`)
	if !equal(res.Columns, []string{"ref", "state", "priority", "parent"}) {
		t.Errorf("columns %v", res.Columns)
	}
	if got := cells(res); !equal(got, []string{`"T-1"|"waiting"|1|null`, `"T-2"|"blocked"|2|null`}) || res.Truncated {
		t.Errorf("rows %v (truncated %v)", got, res.Truncated)
	}

	accepted := []struct {
		name, sql string
		rows      []string
	}{
		{"a trailing semicolon", `SELECT count(*) FROM tasks;`, []string{"2"}},
		{"white space and a comment after the semicolon", "SELECT count(*) FROM tasks ;  \n -- that is all\n", []string{"2"}},
		{"comments before the statement", "-- how many?\n/* tasks */ SELECT count(*) FROM tasks", []string{"2"}},
		{"lower case", `select count(*) from tasks`, []string{"2"}},
		{"WITH", `WITH live AS (SELECT * FROM tasks WHERE status = 'open') SELECT count(*) FROM live`, []string{"2"}},
		{"VALUES", `VALUES (1, 'a'), (2, 'b')`, []string{`1|"a"`, `2|"b"`}},
		{"a semicolon inside a string", `SELECT 'a;b' AS s`, []string{`"a;b"`}},
		{"a semicolon inside a quoted name", `SELECT 1 AS "a;b"`, []string{"1"}},
		{"a semicolon inside a bracketed name", `SELECT 1 AS [a;b]`, []string{"1"}},
		{"a semicolon inside a backquoted name", "SELECT 1 AS `a;b`", []string{"1"}},
		{"a semicolon inside a comment", "SELECT 1 /* ; */ -- ;\n", []string{"1"}},
		{"a doubled quote inside a string", `SELECT 'it''s; fine'`, []string{`"it's; fine"`}},
		{"a comment that is never closed swallows the rest", `SELECT 1 /* ; UPDATE task SET title = 'changed'`, []string{"1"}},
		{"the full-text table", `SELECT rowid FROM task_search WHERE task_search MATCH 'flaky OR csv' ORDER BY rowid`, []string{"1", "2"}},
		{"the open questions", `SELECT ref, task FROM open_questions`, []string{`"Q-1"|1`}},
		{"the ready view", `SELECT count(*) FROM ready`, []string{"0"}},
		{"the columns of a view, as a hint suggests", `SELECT count(*) > 20 FROM pragma_table_info('tasks')`, []string{"1"}},
		// A sort too large for memory is SQLite's own business; none of it lands in the
		// data directory.
		{"a large sort", `WITH RECURSIVE n(x) AS (SELECT 1 UNION ALL SELECT x + 1 FROM n WHERE x < 200000)
		                  SELECT x FROM n ORDER BY (x * 7919) % 100003, x LIMIT 2`, []string{"100003", "47318"}},
	}
	before := w.snapshot()
	files := dataDir(t, w.dir)
	for _, c := range accepted {
		t.Run(c.name, func(t *testing.T) {
			if got := cells(a.query(c.sql)); !equal(got, c.rows) {
				t.Errorf("%s\n  returned %v, want %v", c.sql, got, c.rows)
			}
		})
	}
	// Reading changed nothing, whatever the statements carried in their comments.
	if after := w.snapshot(); after != before {
		t.Errorf("the queries changed the store:\n%s", diffLines(before, after))
	}
	if got := dataDir(t, w.dir); !equal(got, files) {
		t.Errorf("the queries changed the data directory: %v, was %v", got, files)
	}
}

// Values come back as what JSON can carry: integers, floats, strings and null.
func TestQueryValuesAreJSONFriendly(t *testing.T) {
	w := newWorld(t)
	a := w.agent("s1")
	a.file("task")
	raw, err := w.hub.Dispatch(t.Context(), testProject, api.OpQuery, a.meta, json.RawMessage(
		`{"sql":"SELECT 42 AS i, 1.5 AS f, 'text' AS s, NULL AS n, x'00ff' AS b, 9e999 AS inf, -9e999 AS ninf, 9007199254740993 AS big, id, created_at, closed_at FROM tasks"}`))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"columns":["i","f","s","n","b","inf","ninf","big","id","created_at","closed_at"],` +
		`"rows":[[42,1.5,"text",null,"x'00ff'","Inf","-Inf",9007199254740993,1,"2026-12-10T09:00:00Z",null]]}`
	if string(raw) != want {
		t.Errorf("result\n  %s\nwant\n  %s", raw, want)
	}
	// An empty result is two empty lists, not nulls.
	raw, err = w.hub.Dispatch(t.Context(), testProject, api.OpQuery, a.meta, json.RawMessage(`{"sql":"SELECT id FROM tasks WHERE 0"}`))
	if err != nil || string(raw) != `{"columns":["id"],"rows":[]}` {
		t.Errorf("empty result %s (%v)", raw, err)
	}
}

func TestQueryRowLimit(t *testing.T) {
	w := newWorld(t)
	a := w.agent("s1")
	a.file("task")
	const numbers = `WITH RECURSIVE n(x) AS (SELECT 1 UNION ALL SELECT x + 1 FROM n WHERE x < %d) SELECT x FROM n`
	run := func(rows, limit int) api.QueryResult {
		return ok[api.QueryResult](a, api.OpQuery, api.QueryArgs{SQL: strings.Replace(numbers, "%d", itoa(int64(rows)), 1), Limit: limit})
	}
	for _, c := range []struct {
		rows, limit, want int
		truncated         bool
	}{
		{rows: 49, limit: 0, want: 49},
		{rows: 50, limit: 0, want: 50}, // exactly the default limit: nothing was cut
		{rows: 51, limit: 0, want: 50, truncated: true},
		{rows: 500, limit: 0, want: 50, truncated: true},
		{rows: 500, limit: 3, want: 3, truncated: true},
		{rows: 500, limit: 500, want: 500},
		{rows: 500, limit: 100000, want: 500},
		{rows: 2, limit: 1, want: 1, truncated: true},
	} {
		res := run(c.rows, c.limit)
		if len(res.Rows) != c.want || res.Truncated != c.truncated {
			t.Errorf("%d rows with limit %d: %d returned, truncated %v; want %d, %v", c.rows, c.limit, len(res.Rows), res.Truncated, c.want, c.truncated)
		}
		// The rows kept are the first ones.
		if last := res.Rows[len(res.Rows)-1][0]; last != float64(c.want) {
			t.Errorf("%d rows with limit %d: the last row is %v", c.rows, c.limit, last)
		}
	}
	e := fails(a, api.OpQuery, api.QueryArgs{SQL: "SELECT 1", Limit: -1}, api.CodeUsage)
	if !hasHint(e, "--limit") {
		t.Errorf("hints %q", e.Hints)
	}
}

// dataDir lists the files under the data directory, each by its path from there: the
// store of every project in its own directory, and whatever else got in.
func dataDir(t testing.TB, dir string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		out = append(out, filepath.ToSlash(rel))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(out)
	return out
}

// storeFiles are the files a project's store consists of once it has been written to,
// as dataDir lists them.
func storeFiles(dir, project string) []string {
	rel, err := filepath.Rel(dir, store.Path(dir, project))
	if err != nil {
		panic(err)
	}
	rel = filepath.ToSlash(rel)
	return []string{rel, rel + "-shm", rel + "-wal"}
}

// "A test proves that ATTACH, PRAGMA, a second statement and VACUUM INTO leave the store
// and the disk unchanged." Each statement below is refused with a usage error that says
// what to do, and afterwards the store holds exactly what it held and the data directory
// holds exactly the files it held.
func TestQueryRejectionsChangeNothing(t *testing.T) {
	w := newWorld(t)
	a := w.agent("s1")
	task := a.file("original title")
	a.claim(task)
	a.note(task, "a note")
	path := store.Path(w.dir, testProject)
	elsewhere := filepath.Join(w.dir, "elsewhere.db")
	copyTo := filepath.Join(w.dir, "copy.db")
	outside := filepath.Join(t.TempDir(), "outside.db")

	before := w.snapshot()
	filesBefore := dataDir(t, w.dir)
	change := `UPDATE task SET title = 'changed'`

	cases := []struct {
		name, sql string
		message   string // part of the error message
	}{
		// Not a SELECT, WITH or VALUES.
		{"ATTACH the store read-write", `ATTACH DATABASE 'file:` + path + `?mode=rw' AS w`, `begins with "ATTACH"`},
		{"ATTACH a new file", `ATTACH DATABASE '` + elsewhere + `' AS e`, `begins with "ATTACH"`},
		{"ATTACH a file outside the data directory", `ATTACH '` + outside + `' AS o`, `begins with "ATTACH"`},
		{"PRAGMA that writes", `PRAGMA journal_mode = DELETE`, `begins with "PRAGMA"`},
		{"PRAGMA that reads", `PRAGMA table_info(task)`, `begins with "PRAGMA"`},
		{"PRAGMA writable_schema", `PRAGMA writable_schema = ON`, `begins with "PRAGMA"`},
		{"VACUUM INTO", `VACUUM INTO '` + copyTo + `'`, `begins with "VACUUM"`},
		{"VACUUM", `VACUUM`, `begins with "VACUUM"`},
		{"UPDATE", change, `begins with "UPDATE"`},
		{"INSERT", `INSERT INTO suspect VALUES (1, 1, 1, 1)`, `begins with "INSERT"`},
		{"DELETE", `DELETE FROM event`, `begins with "DELETE"`},
		{"DROP", `DROP TABLE suspect`, `begins with "DROP"`},
		{"CREATE", `CREATE TABLE x (y)`, `begins with "CREATE"`},
		{"REPLACE", `REPLACE INTO tag VALUES (1, 'label', 'x')`, `begins with "REPLACE"`},
		{"BEGIN", `BEGIN IMMEDIATE`, `begins with "BEGIN"`},
		{"EXPLAIN", `EXPLAIN SELECT 1`, `begins with "EXPLAIN"`},
		{"ANALYZE", `ANALYZE`, `begins with "ANALYZE"`},
		{"REINDEX", `REINDEX`, `begins with "REINDEX"`},
		{"DETACH", `DETACH DATABASE main`, `begins with "DETACH"`},
		{"a parenthesis", `(SELECT 1)`, `begins with "("`},
		{"a word that only starts like SELECT", `SELECTED 1`, `begins with "SELECTED"`},
		{"a comment that hides the keyword", `/* SELECT */ ` + change, `begins with "UPDATE"`},
		{"nothing", ``, "no statement"},
		{"white space", " \n\t ", "no statement"},
		{"only a comment", `-- SELECT 1`, "no statement"},
		{"only a semicolon", `;`, `begins with ";"`},

		// A second statement.
		{"a second SELECT", `SELECT 1; SELECT 2`, "more after the first ';'"},
		{"SELECT, then a write", `SELECT 1; ` + change, "more after the first ';'"},
		{"SELECT, then ATTACH", `SELECT 1; ATTACH DATABASE '` + elsewhere + `' AS e`, "more after the first ';'"},
		{"SELECT, then PRAGMA", `SELECT 1; PRAGMA query_only = 0`, "more after the first ';'"},
		{"SELECT, then VACUUM INTO", `SELECT 1; VACUUM INTO '` + copyTo + `'`, "more after the first ';'"},
		{"an empty second statement", `SELECT 1;;`, "more after the first ';'"},
		{"a second statement on a later line", "SELECT 1;\n\n" + change, "more after the first ';'"},
		{"a second statement behind a comment", `SELECT 1; /* nothing here */ ` + change, "more after the first ';'"},
		{"a string that ends early", `SELECT 'a'; ` + change + ` --'`, "more after the first ';'"},
		{"a doubled quote that is not an escape for what follows", `SELECT 'it''s'; ` + change, "more after the first ';'"},
		{"a backslash is not an escape", `SELECT 'a\'; ` + change + ` --'`, "more after the first ';'"},
		{"a comment that ends before the semicolon", `SELECT 1 /* x */; ` + change, "more after the first ';'"},
		{"a line comment that ends at the line break", "SELECT 1 -- x\n; " + change, "more after the first ';'"},
		{"a quoted name that ends early", `SELECT 1 AS "a"; ` + change, "more after the first ';'"},
		{"a bracketed name that ends at the first bracket", `SELECT 1 AS [a]]; ` + change, "more after the first ';'"},
		{"a comment opener inside a string", `SELECT '/*'; ` + change + ` --*/`, "more after the first ';'"},
		{"a string opener inside a comment", `SELECT 1 /* ' */; ` + change + ` --'`, "more after the first ';'"},

		// One statement that the read-only connection or SQLite itself refuses.
		{"WITH that leads into DELETE", `WITH x AS (SELECT 1) DELETE FROM task`, "only reads"},
		{"WITH that leads into UPDATE", `WITH x AS (SELECT 1) ` + change, "only reads"},
		{"WITH that leads into INSERT", `WITH x(a) AS (SELECT 1) INSERT INTO suspect SELECT a, a, a, a FROM x`, "only reads"},
		{"the optimize pragma as a table", `SELECT * FROM pragma_optimize`, "only reads"},
		{"an extension", `SELECT load_extension('/tmp/x')`, "not authorized"},
		{"a file-writing function that does not exist", `SELECT writefile('` + elsewhere + `', 'x')`, "no such function"},
		{"a table that does not exist", `SELECT * FROM nosuch`, "no such table"},
		{"a syntax error", `SELECT FROM WHERE`, "syntax error"},
		{"an unterminated string", `SELECT 'abc`, "not accepted"},
		{"a value too large to build", `SELECT zeroblob(2000000000)`, "too big"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := fails(a, api.OpQuery, api.QueryArgs{SQL: c.sql}, api.CodeUsage)
			if !strings.Contains(e.Message, c.message) {
				t.Errorf("%s\n  message %q, want it to say %q", c.sql, e.Message, c.message)
			}
			// The message is one line, whatever the statement held.
			if strings.ContainsAny(e.Message, "\n\r\t") {
				t.Errorf("message %q carries a line break", e.Message)
			}
			if after := w.snapshot(); after != before {
				t.Fatalf("%s\n  changed the store:\n%s", c.sql, diffLines(before, after))
			}
			if got := dataDir(t, w.dir); !equal(got, filesBefore) {
				t.Fatalf("%s\n  changed the data directory: %v, was %v", c.sql, got, filesBefore)
			}
		})
	}

	// Nothing appeared anywhere else either, and the store is whole.
	if _, err := os.Stat(outside); !os.IsNotExist(err) {
		t.Errorf("a file was created outside the data directory: %v", err)
	}
	if want := storeFiles(w.dir, testProject); !equal(filesBefore, want) {
		t.Errorf("the data directory holds %v, want the store and nothing else: %v", filesBefore, want)
	}
	if got := w.one(`PRAGMA journal_mode`); got != "wal" {
		t.Errorf("journal mode is %q after the attempts", got)
	}
	if got := w.one(`PRAGMA integrity_check`); got != "ok" {
		t.Errorf("integrity check: %s", got)
	}
	if got := w.count(`SELECT count(*) FROM sqlite_master WHERE name IN ('suspect', 'task', 'event')`); got != 3 {
		t.Errorf("%d of the three tables are left", got)
	}
	// The operations still work, and query still reads what they write.
	a.note(task, "after the attempts")
	if got := cells(a.query(`SELECT count(*) FROM notes`)); !equal(got, []string{"2"}) {
		t.Errorf("notes after the attempts: %v", got)
	}

	// The usage errors say what to do next.
	e := fails(a, api.OpQuery, api.QueryArgs{SQL: `PRAGMA journal_mode`}, api.CodeUsage)
	if !hasHint(e, `bycatch query "SELECT`) {
		t.Errorf("hints for a statement that is not a SELECT: %q", e.Hints)
	}
	e = fails(a, api.OpQuery, api.QueryArgs{SQL: `SELECT * FROM nosuch`}, api.CodeUsage)
	if !hasHint(e, "open_questions") || !hasHint(e, "pragma_table_info") {
		t.Errorf("hints for a missing table: %q", e.Hints)
	}
	e = fails(a, api.OpQuery, api.QueryArgs{SQL: `WITH x AS (SELECT 1) DELETE FROM task`}, api.CodeUsage)
	if !hasHint(e, "bycatch update --help") {
		t.Errorf("hints for a write: %q", e.Hints)
	}
}

// singleStatement on its own: what it passes on and what it refuses.
func TestSingleStatement(t *testing.T) {
	accepted := map[string]string{
		`SELECT 1`:                           `SELECT 1`,
		`SELECT 1;`:                          `SELECT 1`,
		"  \n-- c\nSELECT 1 ; -- done":       `SELECT 1 `,
		`select 'a;b', "c;d", [e;f]` + ";\n": `select 'a;b', "c;d", [e;f]`,
		`WITH a AS (SELECT ';') SELECT * FROM a; /* end */ `: `WITH a AS (SELECT ';') SELECT * FROM a`,
		`VALUES(1)`:              `VALUES(1)`,
		`SELECT 'unterminated; `: `SELECT 'unterminated; `,
		`SELECT 1 /* open; `:     `SELECT 1 /* open; `,
		"SELECT 1 -- ; x":        "SELECT 1 -- ; x",
		`SELECT 1; /*`:           `SELECT 1`,
		"SELECT `a``;b`;":        "SELECT `a``;b`",
		`SELECT "a"";b";`:        `SELECT "a"";b"`,
		`SELECT [a;b`:            `SELECT [a;b`,
	}
	for sql, want := range accepted {
		got, err := singleStatement(sql)
		if err != nil || got != want {
			t.Errorf("%q: got %q (%v), want %q", sql, got, err, want)
		}
	}
	refused := []string{
		``, `;`, `  `, `-- only a comment`, `/* only a comment */`, `/* never closed`,
		`PRAGMA x`, `pragma x`, `Attach 'x' AS y`, `vacuum`, `SELECTx`, `WITHOUT`, `VALUESS (1)`, `1`, `'SELECT'`, `"SELECT" 1`,
		`SELECT 1; SELECT 2`, `SELECT 1;;`, `SELECT 1; x`, "SELECT 1;\n-- c\nx", `SELECT 'a'';'; x`, "SELECT 1 /* a */ ; /* b */ x",
		"\x00SELECT 1", "ＳＥＬＥＣＴ 1",
	}
	for _, sql := range refused {
		got, err := singleStatement(sql)
		ae, isAPI := err.(*api.Error)
		if err == nil || !isAPI || ae.Code != api.CodeUsage || len(ae.Hints) == 0 {
			t.Errorf("%q: got %q, %v; want a usage error with a hint", sql, got, err)
		}
	}
}

// The timeout: a statement that would run for ever is stopped, the caller is told that
// the statement is at fault, and the next query finds the connection in order.
func TestQueryTimeout(t *testing.T) {
	old := queryTimeout
	queryTimeout = 150 * time.Millisecond
	defer func() { queryTimeout = old }()

	w := newWorld(t)
	a := w.agent("s1")
	a.file("task")
	start := time.Now()
	e := fails(a, api.OpQuery, api.QueryArgs{SQL: `WITH RECURSIVE n(x) AS (SELECT 1 UNION ALL SELECT x + 1 FROM n) SELECT count(*) FROM n`}, api.CodeUsage)
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("the statement was stopped after %v", took)
	}
	if !strings.Contains(e.Message, "150ms") || !hasHint(e, "LIMIT") || e.Retryable {
		t.Errorf("error %q, hints %q", e.Message, e.Hints)
	}
	// A statement that returns rows for ever is stopped the same way.
	fails(a, api.OpQuery, api.QueryArgs{SQL: `WITH RECURSIVE n(x) AS (SELECT 1 UNION ALL SELECT x + 1 FROM n) SELECT x FROM n WHERE x < 0`}, api.CodeUsage)
	// The connection that was interrupted is replaced, and its replacement is as
	// closed to other files as the first was.
	if got := cells(a.query(`SELECT count(*) FROM tasks`)); !equal(got, []string{"1"}) {
		t.Errorf("after the timeout: %v", got)
	}
	fails(a, api.OpQuery, api.QueryArgs{SQL: `WITH x AS (SELECT 1) DELETE FROM task`}, api.CodeUsage)
	if n := w.count(`SELECT count(*) FROM task`); n != 1 {
		t.Errorf("%d tasks after a write through the replaced connection", n)
	}

	// A caller that gives up is not told its statement was too slow: the request was
	// interrupted, and that is safe to retry.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	_, err := w.hub.Dispatch(ctx, testProject, api.OpQuery, a.meta,
		json.RawMessage(`{"sql":"WITH RECURSIVE n(x) AS (SELECT 1 UNION ALL SELECT x + 1 FROM n) SELECT count(*) FROM n"}`))
	ae, isAPI := err.(*api.Error)
	if !isAPI || ae.Code != api.CodeUnavailable || !ae.Retryable {
		t.Errorf("a cancelled query: %v, want a retryable unavailable error", err)
	}
	if got := cells(a.query(`SELECT 1`)); !equal(got, []string{"1"}) {
		t.Errorf("after the cancelled query: %v", got)
	}
}

// query begins with the sweep like every operation, and reads what the others commit.
func TestQuerySeesTheStoreAfterTheSweep(t *testing.T) {
	w := newWorld(t)
	a := w.agent("s1")
	task := a.file("task")
	a.claim(task)
	if got := cells(a.query(`SELECT state, claim_session FROM tasks`)); !equal(got, []string{`"active"|"s1"`}) {
		t.Errorf("while claimed: %v", got)
	}
	w.advance(DefaultClaimTTL + time.Minute)
	if got := cells(w.agent("s2").query(`SELECT state, claim_session FROM tasks`)); !equal(got, []string{`"ready"|null`}) {
		t.Errorf("after the claim ran out: %v", got)
	}
	if got := cells(a.query(`SELECT op, actor FROM events WHERE task = 1 ORDER BY id`)); !equal(got, []string{`"add"|"claude-code"`, `"claim"|"claude-code"`, `"expire"|"bycatch"`}) {
		t.Errorf("events: %v", got)
	}
	// query changes nothing itself: no event, no renewal.
	a.claim(task)
	before := w.snapshot()
	expires := w.one(`SELECT claim_expires FROM task`)
	w.advance(time.Hour)
	a.query(`SELECT * FROM tasks`)
	if after := w.snapshot(); after != before || w.one(`SELECT claim_expires FROM task`) != expires {
		t.Errorf("query changed the store:\n%s", diffLines(before, after))
	}
}

// The views a hint names are the views the schema has.
func TestQueryHintNamesEveryView(t *testing.T) {
	w := newWorld(t)
	named := strings.Split(strings.ReplaceAll(queryViews, " and ", ", "), ", ")
	sort.Strings(named)
	views := w.rows(`SELECT name FROM sqlite_master WHERE type = 'view' ORDER BY name`)
	if !equal(named, views) {
		t.Errorf("the hint names\n  %v\nthe schema has\n  %v", named, views)
	}
	// Every one of them can be read through query.
	a := w.agent("s1")
	a.file("task")
	for _, v := range append(views, "task_search", "lesson_search") {
		a.query(`SELECT * FROM ` + v)
	}
}

// A PRAGMA can also be reached from a SELECT, as a table-valued function. SQLite offers
// only the pragmas that read in that form, and takes no value for them; the read-only
// connection refuses the one that would write. Nothing about the store, and nothing about
// the query connection that the next query will use, is changed by any of them.
func TestQueryPragmaFunctionsChangeNothing(t *testing.T) {
	w := newWorld(t)
	a := w.agent("s1")
	a.file("task")
	settings := func() string {
		return w.one(`PRAGMA journal_mode`) + " " + w.one(`PRAGMA user_version`) + " " + w.one(`PRAGMA schema_version`) + " " +
			w.one(`PRAGMA application_id`) + " | " +
			strings.Join(cells(a.query(`SELECT (SELECT * FROM pragma_locking_mode), (SELECT * FROM pragma_busy_timeout), (SELECT * FROM pragma_query_only)`)), "")
	}
	before, snapshot := settings(), w.snapshot()
	if !strings.HasPrefix(before, "wal 1 ") || !strings.HasSuffix(before, `| "normal"|10000|0`) {
		t.Fatalf("settings before: %s", before)
	}
	for _, sql := range []string{
		`SELECT * FROM pragma_journal_mode('delete')`,
		`SELECT * FROM pragma_locking_mode('exclusive')`,
		`SELECT * FROM pragma_user_version(5)`,
		`SELECT * FROM pragma_schema_version(99)`,
		`SELECT * FROM pragma_application_id(7)`,
		`SELECT * FROM pragma_writable_schema(1)`,
		`SELECT * FROM pragma_query_only(0)`,
		`SELECT * FROM pragma_busy_timeout(1)`,
		`SELECT * FROM "pragma_busy_timeout"(1)`,
		`SELECT * FROM pragma_synchronous(0)`,
		`SELECT * FROM pragma_foreign_keys(0)`,
		`SELECT * FROM pragma_hard_heap_limit(1)`,
		`SELECT * FROM pragma_soft_heap_limit(1)`,
		`SELECT * FROM pragma_temp_store_directory('` + w.dir + `')`,
		`SELECT * FROM pragma_wal_checkpoint('TRUNCATE')`,
		`SELECT * FROM pragma_incremental_vacuum(10)`,
		`SELECT * FROM pragma_optimize`,
		`SELECT * FROM pragma_optimize(0x10002)`,
		`SELECT * FROM pragma_page_size(8192)`,
		`SELECT * FROM pragma_encoding('UTF-16')`,
	} {
		e := fails(a, api.OpQuery, api.QueryArgs{SQL: sql}, api.CodeUsage)
		if got := settings(); got != before {
			t.Fatalf("%s\n  (%s)\n  changed the settings from %s to %s", sql, e.Message, before, got)
		}
	}
	// The ones that only read do read.
	for sql, want := range map[string]string{
		`SELECT * FROM pragma_journal_mode`:                                             `"wal"`,
		`SELECT * FROM pragma_user_version`:                                             `1`,
		`SELECT * FROM pragma_integrity_check`:                                          `"ok"`,
		`SELECT name FROM pragma_table_info('tasks') WHERE name = 'effective_priority'`: `"effective_priority"`,
	} {
		if got := cells(a.query(sql)); !equal(got, []string{want}) {
			t.Errorf("%s returned %v, want %s", sql, got, want)
		}
	}
	if got := settings(); got != before || w.snapshot() != snapshot {
		t.Errorf("settings %s (were %s), or the store changed", got, before)
	}
	// And the store takes writes as before.
	a.file("after the pragmas")
	if got := cells(a.query(`SELECT count(*) FROM tasks`)); !equal(got, []string{"2"}) {
		t.Errorf("tasks after: %v", got)
	}
}

// A statement cannot ask where the store is. In serve mode the store's path is the
// server's (its data directory, by default under the home directory of the user who
// runs it), and whoever holds a token is not told it. The pragma that answers with the
// path, read as a table-valued function, is refused; no other pragma a statement can
// read, and no error, names the directory.
func TestQueryDoesNotTellWhereTheStoreIs(t *testing.T) {
	w := newWorld(t)
	a := w.agent("s1")
	a.file("task")
	// The directory as the test names it and as the file system does.
	places := []string{w.dir, filepath.Base(w.dir)}
	if real, err := filepath.EvalSymlinks(w.dir); err == nil {
		places = append(places, real)
	}
	tells := func(text string) bool {
		for _, p := range places {
			if strings.Contains(text, p) {
				return true
			}
		}
		return false
	}

	for _, sql := range []string{
		`SELECT file FROM pragma_database_list`,
		`SELECT * FROM "pragma_database_list"`,
		`SELECT * FROM main.pragma_database_list`,
		`SELECT * FROM PRAGMA_DATABASE_LIST()`,
		`WITH d AS (SELECT * FROM pragma_database_list) SELECT * FROM d`,
		`SELECT (SELECT file FROM pragma_database_list LIMIT 1)`,
		`SELECT title FROM tasks UNION ALL SELECT file FROM pragma_database_list`,
	} {
		e := fails(a, api.OpQuery, api.QueryArgs{SQL: sql}, api.CodeUsage)
		if !strings.Contains(e.Message, "cannot be used in") || !hasHint(e, "pragma_table_info") {
			t.Errorf("%s: %+v", sql, e)
		}
		if tells(e.Message + strings.Join(e.Hints, " ")) {
			t.Errorf("%s: the error names the store's directory: %+v", sql, e)
		}
	}

	// Every pragma the connection knows, read the way a statement can read one, with
	// and without an argument. What each answers, a result or an error, is looked
	// through for the directory.
	names := cells(a.query(`SELECT name FROM pragma_pragma_list ORDER BY name LIMIT 500`))
	if len(names) < 40 {
		t.Fatalf("the connection lists %d pragmas: %v", len(names), names)
	}
	for _, quoted := range names {
		name := strings.Trim(quoted, `"`)
		for _, sql := range []string{`SELECT * FROM pragma_` + name, `SELECT * FROM pragma_` + name + `('tasks')`, `SELECT * FROM pragma_` + name + `('main')`} {
			res, e := call[api.QueryResult](a, api.OpQuery, api.QueryArgs{SQL: sql, Limit: 1000})
			text := strings.Join(cells(res), " ")
			if e != nil {
				text = e.Message + " " + strings.Join(e.Hints, " ")
			}
			if tells(text) {
				t.Errorf("%s tells where the store is: %s", sql, text)
			}
		}
	}
	// The pragma the hints name still reads.
	if got := cells(a.query(`SELECT count(*) > 20 FROM pragma_table_info('tasks')`)); !equal(got, []string{"1"}) {
		t.Errorf("pragma_table_info: %v", got)
	}
}
