package store

import (
	"context"
	"database/sql"
	"errors"
	"sort"
	"strings"
	"testing"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// A limit that is misspelt, or set on a connection that was since replaced, is not
// there, and nothing says so. Every limit of the query connection is read back from the
// connection a statement actually runs on.
func TestQueryConnectionLimitsReadBack(t *testing.T) {
	ctx := context.Background()
	path := pathIn(t.TempDir(), "p")
	s, err := openBacklog(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	q, err := OpenQuery(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()

	want := map[int]int{
		sqlite3.SQLITE_LIMIT_ATTACHED:        0,
		sqlite3.SQLITE_LIMIT_LENGTH:          1 << 20,
		sqlite3.SQLITE_LIMIT_SQL_LENGTH:      16 << 10,
		sqlite3.SQLITE_LIMIT_COLUMN:          100,
		sqlite3.SQLITE_LIMIT_FUNCTION_ARG:    32,
		sqlite3.SQLITE_LIMIT_COMPOUND_SELECT: 16,
	}
	if len(queryLimits) != len(want) {
		t.Errorf("%d limits are set, %d are checked here", len(queryLimits), len(want))
	}
	if QueryValueLimit != 1<<20 || QueryStatementLimit != 16<<10 {
		t.Errorf("the exported limits are %d and %d", QueryValueLimit, QueryStatementLimit)
	}
	check := func(when string) {
		t.Helper()
		// Do sets them; they are read inside it, from the physical connection the
		// statement of a query runs on.
		if err := q.Do(ctx, func(c Queryer) error {
			conn := c.(*sql.Conn)
			for id, max := range want {
				got, err := sqlite.Limit(conn, id, -1)
				if err != nil || got != max {
					t.Errorf("%s: limit %d is %d (%v), want %d", when, id, got, err, max)
				}
			}
			// Temporary files, not memory, for what a statement sorts or materialises.
			var tempStore, hardHeap int64
			if err := conn.QueryRowContext(ctx, `PRAGMA temp_store`).Scan(&tempStore); err != nil || tempStore != 1 {
				t.Errorf("%s: temp_store is %d (%v), want 1, which is FILE", when, tempStore, err)
			}
			// The heap limit of the process is left alone: it is everybody's.
			if err := conn.QueryRowContext(ctx, `PRAGMA hard_heap_limit`).Scan(&hardHeap); err != nil || hardHeap != 0 {
				t.Errorf("%s: hard_heap_limit is %d (%v), want none", when, hardHeap, err)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	check("on the first connection")

	// The store's own connection keeps SQLite's defaults: its statements are the
	// tool's, and export reads whatever was stored.
	main, err := s.db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := sqlite.Limit(main, sqlite3.SQLITE_LIMIT_LENGTH, -1); err != nil || got != 1000000000 {
		t.Errorf("the store's own connection has a value limit of %d (%v)", got, err)
	}
	if got, err := sqlite.Limit(main, sqlite3.SQLITE_LIMIT_COLUMN, -1); err != nil || got != 2000 {
		t.Errorf("the store's own connection has a column limit of %d (%v)", got, err)
	}
	main.Close()

	// database/sql replaces a connection that was interrupted. The limits are there on
	// the replacement too.
	q.db.SetMaxIdleConns(0)
	check("on a replaced connection")
	for i := 0; i < 3; i++ {
		err := q.Do(ctx, func(c Queryer) error {
			var n int
			return c.QueryRowContext(ctx, `SELECT length(zeroblob(1048577))`).Scan(&n)
		})
		if primaryCode(err) != sqlite3.SQLITE_TOOBIG {
			t.Fatalf("use %d: a value over the limit on a new connection: %v", i, err)
		}
		err = q.Do(ctx, func(c Queryer) error {
			var v string
			return c.QueryRowContext(ctx, `SELECT json_group_array(1)`).Scan(&v)
		})
		var denied *FunctionDenied
		if !errors.As(err, &denied) || denied.Name != "json_group_array" {
			t.Fatalf("use %d: a refused function on a new connection: %v", i, err)
		}
	}
}

// The functions the query connection refuses, and the review behind the list: every
// function this build of SQLite offers on the connection is named here with the reason
// it is safe under the value limit, or is refused. A driver that brings a new function
// fails this test until someone has looked at how the function builds its result.
func TestQueryFunctionsAreReviewed(t *testing.T) {
	ctx := context.Background()
	path := pathIn(t.TempDir(), "p")
	s, err := openBacklog(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	mustWrite(t, s, `INSERT INTO task_search(rowid, title, why, tags) VALUES(1, 'Fix flaky login test', 'word word', '')`)
	q, err := OpenQuery(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()

	// How a function comes by its result, which decides whether the value limit holds
	// for it.
	const (
		// Returns a number, a short fixed text, or one of its arguments.
		small = "small"
		// Builds text or a blob through SQLite's string builder or result allocator,
		// both of which stop at the value limit as they grow.
		checked = "checked"
		// Builds its result in a buffer of its own and learns at the end that it is too
		// large, but the buffer is at most a small multiple of its arguments together,
		// which the limits on arguments and values bound.
		bounded = "bounded"
		// Grows with the rows or elements it is given, without regard for the limit.
		refused = "refused"
	)
	review := map[string]string{
		// Aggregates and window functions.
		"avg": small, "count": small, "sum": small, "total": small, "max": small, "min": small,
		"cume_dist": small, "dense_rank": small, "first_value": small, "lag": small, "last_value": small, "lead": small,
		"nth_value": small, "ntile": small, "percent_rank": small, "rank": small, "row_number": small,
		"geopoly_group_bbox": small,
		"group_concat":       checked, "string_agg": checked,
		"json_group_array": refused, "json_group_object": refused, "jsonb_group_array": refused, "jsonb_group_object": refused,

		// Numbers and facts.
		"abs": small, "acos": small, "acosh": small, "asin": small, "asinh": small, "atan": small, "atan2": small, "atanh": small,
		"ceil": small, "ceiling": small, "cos": small, "cosh": small, "degrees": small, "exp": small, "floor": small, "ln": small,
		"log": small, "log10": small, "log2": small, "mod": small, "pi": small, "pow": small, "power": small, "radians": small,
		"round": small, "sign": small, "sin": small, "sinh": small, "sqrt": small, "tan": small, "tanh": small, "trunc": small,
		"random": small, "changes": small, "total_changes": small, "last_insert_rowid": small,
		"length": small, "octet_length": small, "instr": small, "unicode": small, "typeof": small, "subtype": small,
		"glob": small, "like": small, "likelihood": small, "likely": small, "unlikely": small,
		"coalesce": small, "ifnull": small, "nullif": small, "iif": small, "if": small,
		"sqlite_compileoption_get": small, "sqlite_compileoption_used": small, "sqlite_source_id": small, "sqlite_version": small,
		"sqlite_offset": small, "sqlite_log": small, "soundex": small, "match": small,
		"current_date": small, "current_time": small, "current_timestamp": small, "date": small, "datetime": small,
		"julianday": small, "time": small, "timediff": small, "unixepoch": small,
		"json_array_length": small, "json_error_position": small, "json_type": small, "json_valid": small,
		"bm25": small, "fts5": small, "fts5_source_id": small, "fts5_get_locale": small, "fts5_insttoken": small, "fts5_locale": small,
		"geopoly_area": small, "geopoly_contains_point": small, "geopoly_overlap": small, "geopoly_within": small,
		"rtreecheck": small, "rtreedepth": small,
		// Refused by SQLite itself on any connection of this driver.
		"load_extension": small,

		// Text and blobs, through the checked paths.
		"char": checked, "format": checked, "printf": checked, "hex": checked, "unhex": checked, "quote": checked,
		"lower": checked, "upper": checked, "ltrim": checked, "rtrim": checked, "trim": checked, "replace": checked,
		"substr": checked, "substring": checked, "randomblob": checked, "zeroblob": checked, "strftime": checked,
		"unistr": checked, "unistr_quote": checked,

		// At most a small multiple of what they are given.
		"concat": bounded, "concat_ws": bounded,
		"->": bounded, "->>": bounded, "json": bounded, "jsonb": bounded, "json_quote": bounded,
		"json_array": bounded, "jsonb_array": bounded, "json_object": bounded, "jsonb_object": bounded,
		"json_array_insert": bounded, "jsonb_array_insert": bounded, "json_extract": bounded, "jsonb_extract": bounded,
		"json_insert": bounded, "jsonb_insert": bounded, "json_patch": bounded, "jsonb_patch": bounded,
		"json_remove": bounded, "jsonb_remove": bounded, "json_replace": bounded, "jsonb_replace": bounded,
		"json_set": bounded, "jsonb_set": bounded,
		"geopoly_bbox": bounded, "geopoly_blob": bounded, "geopoly_ccw": bounded, "geopoly_debug": bounded, "geopoly_json": bounded,
		"geopoly_regular": bounded, "geopoly_svg": bounded, "geopoly_xform": bounded, "rtreenode": bounded,
		// An excerpt of at most 64 tokens, each with its two markers.
		"snippet": bounded,

		// Repeat an argument as often as the other has elements.
		"json_pretty": refused, "highlight": refused,
	}

	var offered []string
	if err := q.Do(ctx, func(c Queryer) error {
		// The full-text table first: its module brings functions of its own.
		var n int
		if err := c.QueryRowContext(ctx, `SELECT count(*) FROM task_search`).Scan(&n); err != nil {
			return err
		}
		rows, err := c.QueryContext(ctx, `SELECT DISTINCT name FROM pragma_function_list ORDER BY name`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				return err
			}
			offered = append(offered, name)
		}
		return rows.Err()
	}); err != nil {
		t.Fatal(err)
	}
	if len(offered) < 150 {
		t.Fatalf("only %d functions are listed: %v", len(offered), offered)
	}
	seen := map[string]bool{}
	for _, name := range offered {
		seen[name] = true
		kind, ok := review[name]
		if !ok {
			t.Errorf("the function %s is new to this list: see how it builds its result, and name it here or refuse it in queryDenied", name)
			continue
		}
		if (kind == refused) != queryDenied[name] {
			t.Errorf("the function %s is reviewed as %s, and queryDenied has it: %v", name, kind, queryDenied[name])
		}
	}
	var gone []string
	for name := range review {
		if !seen[name] {
			gone = append(gone, name)
		}
	}
	sort.Strings(gone)
	if len(gone) > 0 {
		t.Errorf("reviewed functions that the connection does not offer (any more): %v", gone)
	}
	for name := range queryDenied {
		if !seen[name] {
			t.Errorf("queryDenied names %s, which the connection does not offer", name)
		}
	}

	// Each refused function is refused however it is written, also behind a view-like
	// subquery, and the statement runs nothing.
	for name, call := range map[string]string{
		"json_group_array":   `SELECT json_group_array(rowid) FROM task_search`,
		"json_group_object":  `SELECT JSON_GROUP_OBJECT(rowid, rowid) FROM task_search`,
		"jsonb_group_array":  `SELECT x FROM (SELECT jsonb_group_array(rowid) OVER () AS x FROM task_search)`,
		"jsonb_group_object": `WITH a AS (SELECT "jsonb_group_object"(rowid, rowid) AS x FROM task_search) SELECT count(*) FROM a`,
		"json_pretty":        `SELECT 1 WHERE json_pretty('[1]') IS NOT NULL`,
		"highlight":          `SELECT highlight(task_search, 0, '[', ']') FROM task_search WHERE task_search MATCH 'flaky'`,
	} {
		err := q.Do(ctx, func(c Queryer) error {
			rows, err := c.QueryContext(ctx, call)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
			}
			return rows.Err()
		})
		var denied *FunctionDenied
		if !errors.As(err, &denied) || denied.Name != name || !strings.Contains(denied.Error(), name) {
			t.Errorf("%s: %v, want the function refused by name", call, err)
		}
	}
	// The functions beside them work, on the same connection, after the refusals.
	for sql, want := range map[string]string{
		`SELECT group_concat(rowid) FROM task_search`: "1",
		`SELECT json_array(1, 2) ->> 1`:               "2",
		`SELECT snippet(task_search, 0, '[', ']', '', 4) FROM task_search WHERE task_search MATCH 'flaky'`: "Fix [flaky] login test",
		`SELECT json_quote('a')`: `"a"`,
	} {
		var got string
		if err := q.Do(ctx, func(c Queryer) error { return c.QueryRowContext(ctx, sql).Scan(&got) }); err != nil || got != want {
			t.Errorf("%s returned %q (%v), want %q", sql, got, err, want)
		}
	}
	// The store's own connection refuses nothing: the tool's own statements run there.
	if got := readInt(t, s, `SELECT json_array_length(json_group_array(rowid)) FROM task_search`); got != 1 {
		t.Errorf("json_group_array on the store's own connection: %d", got)
	}
}
