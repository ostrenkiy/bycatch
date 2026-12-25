package core

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/store"
)

// query is bounded in size as well as in time (DESIGN section 5). The statement is not
// the tool's own, and in serve mode the memory it takes is everybody's: one statement
// must not be able to take the server down. Three bounds are tested here: no single
// value larger than store.QueryValueLimit is ever built, a result carries at most
// maxQueryBytes, and the functions whose result can grow without regard for the value
// limit are refused.

// numbers is a table of the integers from 1, without end unless a bound is given.
func numbers(bound string) string {
	if bound != "" {
		bound = " WHERE x < " + bound
	}
	return `WITH RECURSIVE n(x) AS (SELECT 1 UNION ALL SELECT x + 1 FROM n` + bound + `) `
}

// megabyte is an expression for a text of a million characters, just under the limit.
const megabyte = `hex(zeroblob(500000))`

// hostileStatements are statements that used to cost gigabytes, or never to end, each
// with how it must end now.
var hostileStatements = []struct {
	name, sql string
	// Exactly one of the three: the usage error says so, the statement runs into the
	// time limit, or the result comes back cut.
	message   string
	timesOut  bool
	truncated bool
}{
	// One value larger than a query may build: an error, not an allocation.
	{name: "zeroblob(1e9)", sql: `SELECT zeroblob(1000000000)`, message: "too big"},
	{name: "the length of zeroblob(1e9)", sql: `SELECT length(zeroblob(1000000000))`, message: "too big"},
	{name: "zeroblob just over the limit", sql: `SELECT zeroblob(1048577)`, message: "too big"},
	{name: "hex of a large blob", sql: `SELECT hex(zeroblob(400000000))`, message: "too big"},
	{name: "randomblob", sql: `SELECT randomblob(500000000)`, message: "too big"},
	{name: "printf with a huge width", sql: `SELECT printf('%1000000000d', 1)`, message: "too big"},
	{name: "printf with a huge precision", sql: `SELECT length(printf('%.*c', 900000000, 'x'))`, message: "too big"},
	{name: "nested replace over hex", sql: `SELECT length(replace(replace(hex(zeroblob(400000)), '0', 'aaaaaaaaaa'), 'a', 'bbbbbbbbbb'))`, message: "too big"},
	{name: "a text that doubles in a recursive CTE", sql: `WITH RECURSIVE r(x) AS (SELECT 'a' UNION ALL SELECT x || x FROM r) SELECT length(x) FROM r WHERE length(x) > 1000000`, message: "too big"},
	{name: "a row too large to sort", sql: numbers("10") + `SELECT ` + megabyte + ` || x, ` + megabyte + ` FROM n ORDER BY x DESC`, message: "too big"},

	// A value that never gets finished: the aggregate stops at the limit, the statement
	// at the time limit.
	{name: "group_concat over a recursive CTE without end", sql: numbers("") + `SELECT length(group_concat(x)) FROM n`, timesOut: true},
	{name: "group_concat of large values", sql: numbers("") + `SELECT length(group_concat(` + megabyte + `)) FROM n`, timesOut: true},
	{name: "a cross join ordered by random()", sql: numbers("3000") + `SELECT a.x, b.x, c.x FROM n a, n b, n c ORDER BY random()`, timesOut: true},
	{name: "a cross join of large rows ordered by random()", sql: numbers("3000") + `SELECT hex(zeroblob(20000)) || a.x FROM n a, n b, n c ORDER BY random()`, timesOut: true},
	{name: "counting a recursive CTE without end", sql: numbers("") + `SELECT count(*) FROM n`, timesOut: true},
	{name: "a recursive CTE that doubles its rows", sql: `WITH RECURSIVE r(x) AS (SELECT ` + megabyte + ` UNION ALL SELECT r.x FROM r, (SELECT 1 UNION ALL SELECT 2)) SELECT count(*) FROM r`, timesOut: true},

	// Rows without end: the result is cut at maxQueryBytes.
	{name: "a recursive CTE without end", sql: numbers("") + `SELECT x FROM n`, truncated: true},
	{name: "large rows without end", sql: numbers("") + `SELECT ` + megabyte + ` FROM n`, truncated: true},
	{name: "large blobs without end", sql: numbers("") + `SELECT randomblob(1000000) FROM n`, truncated: true},
	{name: "wide rows without end", sql: numbers("") + `SELECT x, x, x, x, x, x, x, x, x, x, x, x, x, x, x, x, x, x, x, x FROM n`, truncated: true},

	// The first row alone is more than a result holds.
	{name: "one row of five megabytes", sql: `SELECT ` + strings.TrimSuffix(strings.Repeat(megabyte+`, `, 5), ", "), message: "the first row"},

	// Functions that build their result without looking at the limit are not offered.
	{name: "json_group_array over a recursive CTE without end", sql: numbers("") + `SELECT length(json_group_array(x)) FROM n`, message: "json_group_array cannot be used"},
	{name: "json_group_object", sql: numbers("") + `SELECT json_group_object(x, x) FROM n`, message: "json_group_object cannot be used"},
	{name: "jsonb_group_array as a window function", sql: numbers("100") + `SELECT jsonb_group_array(x) OVER (ORDER BY x) FROM n`, message: "jsonb_group_array cannot be used"},
	{name: "jsonb_group_object in upper case", sql: numbers("") + `SELECT JSONB_GROUP_OBJECT(x, x) FROM n`, message: "jsonb_group_object cannot be used"},
	{name: "json_pretty with a megabyte of indentation", sql: `SELECT length(json_pretty('` + strings.Repeat("[", 200) + strings.TrimSuffix(strings.Repeat("1,", 200), ",") + strings.Repeat("]", 200) + `', printf('%1000000c', 'x')))`, message: "json_pretty cannot be used"},
	{name: "highlight with a megabyte for a marker", sql: `SELECT length(highlight(task_search, 1, printf('%1000000c', 'x'), '')) FROM task_search WHERE task_search MATCH 'word'`, message: "highlight cannot be used"},

	// More values at once than a statement may hold.
	{name: "more columns than a result has", sql: `SELECT ` + strings.TrimSuffix(strings.Repeat(megabyte+`, `, 101), ", "), message: "too many columns"},
	{name: "more arguments than a function takes", sql: `SELECT length(concat(` + strings.TrimSuffix(strings.Repeat(megabyte+`, `, 33), ", ") + `))`, message: "too many arguments"},
	{name: "more terms than a compound SELECT has", sql: strings.TrimSuffix(strings.Repeat(`SELECT `+megabyte+` UNION ALL `, 17), " UNION ALL "), message: "too many terms"},
	{name: "a statement longer than a query takes", sql: `SELECT ` + strings.TrimSuffix(strings.Repeat(`length(`+megabyte+`) + `, 700), " + "), message: "bytes long"},
}

func TestQueryHostileStatementsAreBounded(t *testing.T) {
	old := queryTimeout
	queryTimeout = 700 * time.Millisecond
	defer func() { queryTimeout = old }()

	w := newWorld(t)
	a := w.agent("s1")
	a.file("task", withWhy(strings.Repeat("word ", 2000)))
	before := w.snapshot()
	files := dataDir(t, w.dir)

	stopped := 0
	for _, c := range hostileStatements {
		t.Run(c.name, func(t *testing.T) {
			if c.timesOut {
				// Each of these runs until the time limit; one is enough for a short run.
				if stopped++; stopped > 1 && testing.Short() {
					t.Skip("runs until the time limit stops it")
				}
			}
			start := time.Now()
			res, e := call[api.QueryResult](a, api.OpQuery, api.QueryArgs{SQL: c.sql, Limit: 1 << 30})
			took := time.Since(start)
			// "Within the time limit", with room for a loaded machine: none of these is
			// allowed to finish its work.
			if took > queryTimeout+2*time.Second {
				t.Errorf("came back after %v; the time limit is %v", took, queryTimeout)
			}
			switch {
			case c.truncated && e != nil && raceEnabled && e.Code == api.CodeUsage && contains(e.Message, "was stopped"):
				// Under the race detector SQLite is some twenty times slower, and a
				// result that fills in forty milliseconds may not fill before the time
				// limit: the statement is stopped instead, which is within the rule.
			case c.truncated:
				if e != nil {
					t.Fatalf("failed with %s (%s), want a result that is cut", e.Message, e.Code)
				}
				if !res.Truncated || len(res.Rows) == 0 {
					t.Errorf("%d rows, truncated %v; want some rows and the mark that more were left out", len(res.Rows), res.Truncated)
				}
			case e == nil:
				t.Fatalf("returned %d rows (truncated %v), want a usage error", len(res.Rows), res.Truncated)
			case e.Code != api.CodeUsage:
				t.Fatalf("failed with %s (%s), want a usage error", e.Code, e.Message)
			case c.timesOut:
				if !contains(e.Message, "was stopped") || took < queryTimeout {
					t.Errorf("error %q after %v, want the time limit of %v to have stopped it", e.Message, took, queryTimeout)
				}
			case !contains(e.Message, c.message):
				t.Errorf("error %q, want it to say %q", e.Message, c.message)
			}
			if e != nil && strings.ContainsAny(e.Message, "\n\r\t") {
				t.Errorf("message %q carries a line break", e.Message)
			}
		})
	}

	// None of it changed the store or left a file in the data directory, and the
	// connection that was interrupted so often still answers.
	if after := w.snapshot(); after != before {
		t.Errorf("the statements changed the store:\n%s", diffLines(before, after))
	}
	if got := dataDir(t, w.dir); !equal(got, files) {
		t.Errorf("the statements changed the data directory: %v, was %v", got, files)
	}
	if got := cells(a.query(`SELECT count(*) FROM tasks`)); !equal(got, []string{"1"}) {
		t.Errorf("after the statements: %v", got)
	}
}

// What a statement is refused for, it is told, with what to do instead.
func TestQueryBoundsSayWhatToDo(t *testing.T) {
	w := newWorld(t)
	a := w.agent("s1")
	a.file("task")
	for _, c := range []struct {
		sql   string
		hints []string
	}{
		{`SELECT zeroblob(1000000000)`, []string{"fewer or shorter", "bycatch show"}},
		{`SELECT ` + strings.TrimSuffix(strings.Repeat(megabyte+`, `, 5), ", "), []string{"select fewer or shorter columns", "substr("}},
		{numbers("") + `SELECT json_group_array(x) FROM n`, []string{"group_concat(json_quote(x))"}},
		{numbers("") + `SELECT jsonb_group_object(x, x) FROM n`, []string{"group_concat(json_quote(k)"}},
		{`SELECT highlight(task_search, 0, '[', ']') FROM task_search`, []string{"snippet(task_search, 0, '[', ']', '...', 16)"}},
		{`SELECT json_pretty('[1]')`, []string{"format it after"}},
		{`SELECT ` + strings.Repeat("1 + ", 5000) + "1", []string{"WHERE"}},
	} {
		e := fails(a, api.OpQuery, api.QueryArgs{SQL: c.sql}, api.CodeUsage)
		for _, want := range c.hints {
			if !hasHint(e, want) {
				t.Errorf("%s\n  hints %q, want one that says %q", cut(c.sql, 80), e.Hints, want)
			}
		}
	}
	// The messages give the limits as they are.
	e := fails(a, api.OpQuery, api.QueryArgs{SQL: `SELECT zeroblob(1000000000)`}, api.CodeUsage)
	if !contains(e.Message, "1 MiB") {
		t.Errorf("message %q does not name the limit", e.Message)
	}
	e = fails(a, api.OpQuery, api.QueryArgs{SQL: `SELECT ` + strings.TrimSuffix(strings.Repeat(megabyte+`, `, 5), ", ")}, api.CodeUsage)
	if !contains(e.Message, "4 MiB") {
		t.Errorf("message %q does not name the limit", e.Message)
	}
	// What the hints offer instead does work.
	if got := cells(a.query(numbers("4") + `SELECT '[' || group_concat(json_quote(x)) || ']' FROM n`)); !equal(got, []string{`"[1,2,3,4]"`}) {
		t.Errorf("the list the hint builds: %v", got)
	}
	if got := cells(a.query(`SELECT snippet(task_search, 0, '[', ']', '...', 16) FROM task_search WHERE task_search MATCH 'task'`)); !equal(got, []string{`"[task]"`}) {
		t.Errorf("the excerpt the hint builds: %v", got)
	}
}

// Ordinary statements are left alone by the limits: values up to the limit itself, rows
// of many columns, the functions people use, and every view of the schema joined to
// another.
func TestQueryBoundsLeaveOrdinaryStatementsAlone(t *testing.T) {
	w := newWorld(t)
	a := w.agent("s1")
	parent := a.file("Fix flaky login test", withWhy("fails 1 run in 10"), withKeywords("auth", "ci"), withLabels("ci"))
	a.file("child", withParent(parent))
	a.note(parent, "a note")
	a.ask(parent, "Which clock?")

	for sql, want := range map[string]string{
		// A value of exactly the limit, and a text of a megabyte, pass.
		`SELECT length(zeroblob(1048576))`: `1048576`,
		`SELECT length(` + megabyte + `)`:  `1000000`,
		`SELECT length(group_concat(x, '')) FROM (` + numbers("100000") + `SELECT 'abcdefghij' AS x FROM n)`: `1000000`,
		// Functions with many arguments, up to the limit of 32.
		`SELECT json_object('a', 1, 'b', 2, 'c', 3, 'd', 4, 'e', 5, 'f', 6, 'g', 7, 'h', 8, 'i', 9, 'j', 10, 'k', 11, 'l', 12, 'm', 13, 'n', 14, 'o', 15, 'p', 16) ->> '$.p'`: `16`,
		`SELECT printf('%s-%s-%s', 'a', 'b', 'c')`:                         `"a-b-c"`,
		`SELECT json_array(1, 'two', NULL) ->> 1`:                          `"two"`,
		`SELECT json_extract(data, '$.kind') FROM events WHERE op = 'ask'`: `"question"`,
		// Compound statements of as many terms as there are states.
		`SELECT count(*) FROM (SELECT 1 UNION ALL SELECT 2 UNION ALL SELECT 3 UNION ALL SELECT 4 UNION ALL SELECT 5 UNION ALL SELECT 6 UNION ALL SELECT 7 UNION ALL SELECT 8 UNION ALL SELECT 9 UNION ALL SELECT 10)`: `10`,
		// A VALUES list is not a compound statement, however long.
		`SELECT count(*) FROM (VALUES ` + strings.TrimSuffix(strings.Repeat("(1),", 600), ",") + `)`: `600`,
		// A long list of ids.
		`SELECT count(*) FROM tasks WHERE id IN (` + strings.TrimSuffix(strings.Repeat("1,2,", 1000), ",") + `)`: `2`,
		// A deep but ordinary expression.
		`SELECT ` + strings.Repeat("1 + ", 300) + `1`: `301`,
		// Three views joined, every column of each: 26 + 26 + 9 columns.
		`SELECT count(*) FROM (SELECT * FROM tasks t JOIN tasks p ON p.id = t.parent JOIN notes n ON n.task = p.id)`: `1`,
		// The full-text helpers that stay.
		`SELECT snippet(task_search, 0, '[', ']', '', 8) FROM task_search WHERE task_search MATCH 'flaky'`: `"Fix [flaky] login test"`,
		`SELECT bm25(task_search) < 0 FROM task_search WHERE task_search MATCH 'flaky'`:                    `1`,
		// Temporary files, not memory, for what does not fit the cache.
		`SELECT * FROM pragma_temp_store`: `1`,
	} {
		if got := cells(ok[api.QueryResult](a, api.OpQuery, api.QueryArgs{SQL: sql, Limit: 10})); !equal(got, []string{want}) {
			t.Errorf("%s\n  returned %v, want %s", cut(sql, 120), got, want)
		}
	}
	// Every view with every column, and the two full-text tables.
	views := w.rows(`SELECT name FROM sqlite_master WHERE type = 'view' ORDER BY name`)
	for _, v := range append(views, "task_search", "lesson_search") {
		a.query(`SELECT * FROM ` + v)
	}
}

// The size of a result: every cell counts as it is sent, plus a fixed cost for each cell
// and row, and the result ends at the last row that fits.
func TestQueryResultSize(t *testing.T) {
	w := newWorld(t)
	a := w.agent("s1")
	a.file("task")
	run := func(sql string, limit int) (api.QueryResult, int) {
		t.Helper()
		args, _ := json.Marshal(api.QueryArgs{SQL: sql, Limit: limit})
		raw, err := w.hub.Dispatch(context.Background(), testProject, api.OpQuery, a.meta, args)
		if err != nil {
			t.Fatalf("%s: %v", cut(sql, 80), err)
		}
		var res api.QueryResult
		if err := json.Unmarshal(raw, &res); err != nil {
			t.Fatal(err)
		}
		return res, len(raw)
	}
	for _, c := range []struct {
		name, sql string
		cell      int // bytes of one cell as it is sent
		columns   int
	}{
		{"plain text", numbers("") + `SELECT printf('%1000s', 'x') FROM n`, 1002, 1},
		// Text that needs escaping counts with its escapes: a quote is two bytes.
		{"text of quotes", numbers("") + `SELECT replace(printf('%1000s', ''), ' ', '"') FROM n`, 2002, 1},
		// So does a control character, which is six.
		{"text of control characters", numbers("") + `SELECT replace(printf('%1000s', ''), ' ', char(1)) FROM n`, 6002, 1},
		// A blob is sent as a hexadecimal literal: twice its size.
		{"blobs", numbers("") + `SELECT randomblob(1000) FROM n`, 2005, 1},
		{"blobs and text", numbers("") + `SELECT randomblob(1000), printf('%1000s', 'x'), NULL FROM n`, 2005 + 1002 + 4, 3},
		{"small integers", numbers("") + `SELECT 7 FROM n`, 1, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			res, sent := run(c.sql, 1<<30)
			want := maxQueryBytes / (c.cell + queryCellCost*(c.columns+1))
			if len(res.Rows) != want || !res.Truncated {
				t.Errorf("%d rows, truncated %v; want %d rows of %d bytes and the mark", len(res.Rows), res.Truncated, want, c.cell)
			}
			// What is sent is never more than the limit, and the rows that were sent
			// are whole.
			if sent > maxQueryBytes {
				t.Errorf("the result is %d bytes, more than the %d a result carries", sent, maxQueryBytes)
			}
			for i, row := range res.Rows {
				if len(row) != c.columns {
					t.Fatalf("row %d has %d cells, want %d", i, len(row), c.columns)
				}
			}
		})
	}
	// A result under the limit is not marked, however many rows were asked for.
	if res, _ := run(numbers("2000")+`SELECT printf('%1000s', 'x') FROM n`, 1<<30); len(res.Rows) != 2000 || res.Truncated {
		t.Errorf("a result of two megabytes: %d rows, truncated %v", len(res.Rows), res.Truncated)
	}
	// The row limit still cuts first when it is the smaller.
	if res, _ := run(numbers("")+`SELECT printf('%1000s', 'x') FROM n`, 7); len(res.Rows) != 7 || !res.Truncated {
		t.Errorf("a row limit of 7: %d rows, truncated %v", len(res.Rows), res.Truncated)
	}
	// One row that fills the result by itself is fine; one that does not fit is an error.
	if res, sent := run(`SELECT `+megabyte+`, `+megabyte+`, `+megabyte+`, `+megabyte, 0); len(res.Rows) != 1 || res.Truncated || sent > maxQueryBytes {
		t.Errorf("one row of four megabytes: %d rows, %d bytes, truncated %v", len(res.Rows), sent, res.Truncated)
	}
	fails(a, api.OpQuery, api.QueryArgs{SQL: `SELECT ` + megabyte + `, ` + megabyte + `, ` + megabyte + `, ` + megabyte + `, ` + megabyte}, api.CodeUsage)
	// A second row that does not fit is left out whole.
	res, _ := run(`SELECT `+megabyte+` AS a, `+megabyte+` AS b UNION ALL SELECT `+megabyte+`, `+megabyte+` UNION ALL SELECT `+megabyte+`, `+megabyte, 0)
	if len(res.Rows) != 2 || !res.Truncated {
		t.Errorf("three rows of two megabytes: %d rows, truncated %v; want the two that fit", len(res.Rows), res.Truncated)
	}
}

// A text that is stored and larger than the value limit is refused only by a statement
// that reads it, and the error says where it can be read. No operation stores one any
// more (text.go refuses it), but a store written by an earlier version can hold one:
// the second note is made that long in place.
func TestQueryStoredValueOverTheLimit(t *testing.T) {
	w := newWorld(t)
	a := w.agent("s1")
	task := a.file("task")
	a.note(task, "a short note")
	a.note(task, "long note")
	a.note(task, "another short note")
	fails(a, api.OpNote, api.NoteArgs{Task: task, Body: strings.Repeat("long note ", 150000)}, api.CodeUsage)
	w.exec(`UPDATE note SET body = ? WHERE id = 2`, strings.TrimSpace(strings.Repeat("long note ", 150000))) // 1.5 MB

	for sql, want := range map[string][]string{
		`SELECT id, kind FROM notes ORDER BY id`:           {`1|"progress"`, `2|"progress"`, `3|"progress"`},
		`SELECT count(*) FROM notes`:                       {`3`},
		`SELECT body FROM notes WHERE id <> 2 ORDER BY id`: {`"a short note"`, `"another short note"`},
		`SELECT id, typeof(body) FROM notes WHERE id = 2`:  {`2|"text"`},
		`SELECT count(*) FROM events WHERE op = 'note'`:    {`3`},
		`SELECT state FROM tasks`:                          {`"ready"`},
	} {
		if got := cells(a.query(sql)); !equal(got, want) {
			t.Errorf("%s\n  returned %v, want %v", sql, got, want)
		}
	}
	for _, sql := range []string{
		`SELECT body FROM notes`,
		`SELECT * FROM notes ORDER BY id DESC`,
		`SELECT length(body) FROM notes WHERE id = 2`,
		`SELECT substr(body, 1, 10) FROM notes WHERE id = 2`,
	} {
		e := fails(a, api.OpQuery, api.QueryArgs{SQL: sql}, api.CodeUsage)
		if !contains(e.Message, "too big") || !hasHint(e, "bycatch show") {
			t.Errorf("%s\n  error %q, hints %q", sql, e.Message, e.Hints)
		}
	}
	// show has it whole.
	res := ok[api.ShowResult](a, api.OpShow, api.ShowArgs{ID: task, Notes: -1})
	if n := len(res.Brief.Notes[1].Body); n != 10*150000-1 {
		t.Errorf("show returns %d bytes of the long note", n)
	}
}

// The statement itself is bounded: a query takes at most store.QueryStatementLimit bytes.
func TestQueryStatementLength(t *testing.T) {
	w := newWorld(t)
	a := w.agent("s1")
	a.file("task")
	pad := func(n int) string {
		const head, tail = `SELECT '`, `'`
		return head + strings.Repeat("x", n-len(head)-len(tail)) + tail
	}
	if res := a.query(pad(store.QueryStatementLimit)); len(res.Rows) != 1 {
		t.Errorf("a statement of exactly the limit: %d rows", len(res.Rows))
	}
	// White space and comments around the statement do not count; the statement does.
	if res := a.query("  -- a comment\n" + pad(store.QueryStatementLimit) + ";  "); len(res.Rows) != 1 {
		t.Errorf("a statement of exactly the limit with a comment before it: %d rows", len(res.Rows))
	}
	e := fails(a, api.OpQuery, api.QueryArgs{SQL: pad(store.QueryStatementLimit + 1)}, api.CodeUsage)
	if !contains(e.Message, "16385 bytes long") || !contains(e.Message, "16384") {
		t.Errorf("message %q", e.Message)
	}
	// A megabyte of statement, the most the server lets through, is refused before
	// SQLite sees any of it.
	start := time.Now()
	fails(a, api.OpQuery, api.QueryArgs{SQL: `SELECT ` + strings.Repeat("1,", 500000) + "1"}, api.CodeUsage)
	if took := time.Since(start); took > time.Second {
		t.Errorf("refusing a statement of a megabyte took %v", took)
	}
}
