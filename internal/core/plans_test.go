package core

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/store"
)

// DESIGN section 3, cost rules: every recursive query names the recursive table first
// and pins the join order, and the outermost query states its order. Left alone, SQLite
// reads a whole table per row of the recursion (seconds instead of milliseconds on a
// large store), and whether it does depends on statistics that are stored in the file
// and outlive whoever gathered them. The store itself gathers none (store.Close), but
// another program, or an older build of this one, may have left some behind.
//
// So the plans of the statements every operation runs are checked here on a store
// without statistics, on one with true statistics, and on stores whose statistics lie:
// a large store said to hold one row per table and index, and a tiny one said to hold
// millions. None may read a whole table, build an index for the occasion, or sort where
// the walk of the queue head must not.
func TestQueryPlansDoNotScanTables(t *testing.T) {
	statements := []struct {
		name string
		sql  string
		args []any
		// scans lists what the plan may scan: the recursive or derived tables of the
		// statement itself. Anything else scanned is a table read from end to end.
		scans  []string
		noSort bool
	}{
		{name: "sweep", sql: sqlSweep, args: []any{1}},
		{name: "expired claims check", sql: sqlAnyExpired, args: []any{1}},
		{name: "queue walk chunk", sql: sqlOpenStates + ` LIMIT ?`, args: []any{-1, 0, 0, 64}, noSort: true},
		{name: "tasks held by questions", sql: sqlQuestionHolds},
		{name: "urgency", sql: sqlUrgency, scans: []string{"f", "flow", "task_urgency"}},
		{name: "urgency with states", sql: sqlBoosted, scans: []string{"f", "flow", "u"}},
		{name: "state of single tasks", sql: `SELECT id, state FROM task_state WHERE id IN (?, ?)`, args: []any{1, 2}},
		{name: "loop check", sql: sqlWaiters, args: []any{1, 2}, scans: []string{"up"}},
		{name: "ancestors", sql: sqlAncestors, args: []any{1}, scans: []string{"a"}},
		{name: "rule 5: who worked under a goal", sql: sqlWorkedUnder, args: []any{1, "s"}, scans: []string{"d"}},
		{name: "question impact", sql: sqlImpact("?,?"), args: []any{1, 2}, scans: []string{"w"}},
		{name: "effective priority of single tasks", sql: sqlInherited("?,?"), args: []any{1, 2}, scans: []string{"w"}},
		{name: "tasks a session holds", sql: sqlHeldBy, args: []any{"s"}},
		{name: "claims of a session", sql: sqlSessionClaims, args: []any{"s"}},
		{name: "resume", sql: sqlResumable, args: []any{"s"}},
		{name: "rule 6: last retry-cap answer", sql: sqlLastCapAnswer, args: []any{1}},
		{name: "rule 6: bounce events", sql: sqlTaskEvents(`id > ? AND op IN ('claim','release','expire','reopen','check_failed')`, false, 0), args: []any{1, 0}, noSort: true},
		{name: "latest event of a task", sql: sqlTaskEvents(`op IN (?, ?)`, true, 1), args: []any{1, "claim", "cancel", 1}, noSort: true},
		{name: "history", sql: sqlTaskEvents(`op IN (?, ?, ?)`, true, 20), args: []any{1, "claim", "release", "expire", 20}, noSort: true},
		{name: "criterion history", sql: sqlTaskEvents(`op = 'update'`, false, 0), args: []any{1}, noSort: true},
		{name: "notes of a task", sql: `SELECT ` + noteCols + ` FROM note WHERE task_id = ? AND kind <> 'lesson' ORDER BY id DESC`, args: []any{1}, noSort: true},
		{name: "questions of a task", sql: questionSelect + ` WHERE q.task_id = ? AND q.status IN ('open','answered') ORDER BY q.id DESC`, args: []any{1}},
		{name: "tasks with a label", sql: `SELECT DISTINCT task_id FROM tag WHERE kind = 'label' AND value IN (?, ?)`, args: []any{"a", "b"}},
		{name: "a task's tags, for its full-text row", sql: `SELECT kind, value FROM tag WHERE task_id = ? ORDER BY kind, value`, args: []any{1}, noSort: true},
		{name: "a lesson's tags, for its full-text row", sql: sqlLessonTags, args: []any{1}, noSort: true},
		{name: "children", sql: `SELECT id FROM task INDEXED BY task_parent WHERE parent_id = ? AND status IN ('open','active') ORDER BY id`, args: []any{1}},
		{name: "live blockers", sql: `SELECT b.id FROM link l CROSS JOIN task b ON b.id = l.src WHERE l.kind = 'blocks' AND l.dst = ? AND b.status IN ('open','active') ORDER BY b.id`, args: []any{1}},
		{name: "undo of a merge: another task merged under the same title", sql: sqlMergedUnderTitle, args: []any{1, 2, "t"}},
		{name: "active count", sql: `SELECT count(*) FROM task INDEXED BY task_status WHERE status = 'active'`},
		{name: "tasks held by others", sql: `SELECT id, priority, created_at FROM task INDEXED BY task_status WHERE status = 'active' AND claim_session <> ?`, args: []any{"s"}},
		// groom, digest and prime. The suspect table is read whole: it holds only the
		// pairs someone filed with --new over a strong match.
		{name: "grooming: pairs filed apart", sql: sqlSuspectPairs, scans: []string{"s"}},
		{name: "grooming: orphans", sql: sqlOrphans},
		{name: "grooming: which tasks a person filed", sql: `SELECT id FROM task WHERE id IN (?, ?) AND (origin_kind = 'person' OR origin_for IS NOT NULL)`, args: []any{1, 2}},
		{name: "questions that need a person", sql: sqlNeedsPerson},
		{name: "digest: done in the window", sql: sqlDoneSince, args: []any{1}},
		{name: "digest: filed by agents in the window", sql: sqlNewByAgents, args: []any{1}},
		{name: "digest: cancels and merges that stand", sql: sqlGroomed, args: []any{1}},
		{name: "prime: tasks the session released", sql: sqlReleasedBy, args: []any{"s"}},
		{name: "prime: the note to resume from", sql: `SELECT ` + noteCols + ` FROM note WHERE task_id = ? AND auto = 0 AND kind IN (?,?) ORDER BY id DESC LIMIT 1`, args: []any{1, "handoff", "progress"}, noSort: true},
	}

	check := func(t *testing.T, st *store.Store, when string) {
		ctx := context.Background()
		for _, s := range statements {
			var plan []string
			err := st.Read(ctx, func(q store.Queryer) error {
				rows, err := q.QueryContext(ctx, "EXPLAIN QUERY PLAN "+s.sql, s.args...)
				if err != nil {
					return err
				}
				defer rows.Close()
				for rows.Next() {
					var id, parent, unused int
					var detail string
					if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
						return err
					}
					plan = append(plan, detail)
				}
				return rows.Err()
			})
			if err != nil {
				t.Errorf("%s (%s): %v", s.name, when, err)
				continue
			}
			for _, step := range plan {
				if strings.Contains(step, "AUTOMATIC") {
					// An index built for one statement is a whole table read to build it.
					t.Errorf("%s (%s) builds an index for the occasion: %q\n  plan: %s", s.name, when, step, strings.Join(plan, "\n        "))
				}
				if target, isScan := strings.CutPrefix(step, "SCAN "); isScan {
					allowed := target == "CONSTANT ROW"
					for _, name := range s.scans {
						allowed = allowed || target == name || strings.HasPrefix(target, name+" ")
					}
					if !allowed {
						t.Errorf("%s (%s) reads a whole table: %q\n  plan: %s", s.name, when, step, strings.Join(plan, "\n        "))
					}
				}
				if s.noSort && strings.Contains(step, "TEMP B-TREE FOR ORDER BY") {
					t.Errorf("%s (%s) sorts instead of reading in index order:\n  plan: %s", s.name, when, strings.Join(plan, "\n        "))
				}
			}
		}
	}

	t.Run("an empty store", func(t *testing.T) {
		st, err := store.Open(context.Background(), store.Path(t.TempDir(), "p"))
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		check(t, st, "empty")
	})
	t.Run("a seeded store, before and after statistics", func(t *testing.T) {
		ctx := context.Background()
		path := store.Path(t.TempDir(), "p")
		st, err := store.Open(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		seedStore(t, st, seedSpec{Tasks: 1500, LiveFrac: 0.5, Seed: 3, Now: testEpoch.Unix()})
		check(t, st, "seeded, no statistics")
		if err := st.Write(ctx, func(tx store.Tx) error {
			_, err := tx.ExecContext(ctx, "ANALYZE")
			return err
		}); err != nil {
			t.Fatal(err)
		}
		check(t, st, "after ANALYZE")
		if err := st.Close(); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("a large store whose statistics say one row everywhere", func(t *testing.T) {
		// What PRAGMA optimize used to record on a store of one task, met by a store
		// that has grown since. Against a table said to hold one row SQLite reads the
		// whole table rather than look rows up by id, and no hint in a statement
		// overrules that; so the store discards statistics when it is opened, and
		// that is how every process meets them: through Open.
		ctx := context.Background()
		path := store.Path(t.TempDir(), "p")
		st, err := store.Open(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		tasks := 10000
		if testing.Short() {
			tasks = 1500
		}
		seedStore(t, st, seedSpec{Tasks: tasks, LiveFrac: 0.5, Seed: 3, Now: testEpoch.Unix()})
		lieToPlanner(t, st, 1, 1)
		// The lie works on the connection that loaded it: the hazard is real.
		const byID = `SELECT id, state FROM task_state WHERE id IN (?, ?)`
		if plan := planOf(t, st, byID, 1, 2); !strings.Contains(plan, "SCAN t") {
			t.Fatalf("statistics of one row did not change the plan of a lookup by id, so this test proves nothing:\n%s", plan)
		}
		// A long-lived connection (a server) forgets them as soon as any other
		// process opens the store: dropping the tables changes the schema version.
		other, err := store.Open(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		defer other.Close()
		check(t, other, "statistics of one row, store opened after them")
		// (It notices when it next runs a statement; explaining one does not look.)
		readOne(t, st, `SELECT count(*) FROM task`)
		check(t, st, "statistics of one row, connection that had loaded them")
		if err := st.Close(); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("a tiny store whose statistics say millions", func(t *testing.T) {
		// These lies the statements withstand by themselves, on a connection that
		// has loaded them: every index is named or the only way in.
		st, err := store.Open(context.Background(), store.Path(t.TempDir(), "p"))
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		seedStore(t, st, seedSpec{Tasks: 12, LiveFrac: 0.5, Seed: 3, Now: testEpoch.Unix()})
		// Huge tables whose indexes select nothing, then huge tables whose indexes
		// select one row each.
		lieToPlanner(t, st, 8_000_000, 4_000_000)
		check(t, st, "statistics of millions, useless indexes")
		lieToPlanner(t, st, 8_000_000, 1)
		check(t, st, "statistics of millions, exact indexes")
	})
}

// planOf returns the query plan of a statement, one step per line.
func planOf(t testing.TB, st *store.Store, query string, args ...any) string {
	t.Helper()
	ctx := context.Background()
	var plan []string
	err := st.Read(ctx, func(q store.Queryer) error {
		rows, err := q.QueryContext(ctx, "EXPLAIN QUERY PLAN "+query, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id, parent, unused int
			var detail string
			if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
				return err
			}
			plan = append(plan, detail)
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return strings.Join(plan, "\n")
}

// lieToPlanner replaces a store's planner statistics with rows that claim every table
// holds the given number of rows and every index that many, perKey of them under each
// key, and makes the store's connection load them. It is what a statement meets when
// somebody else gathered statistics on the file at another time.
func lieToPlanner(t testing.TB, st *store.Store, rows, perKey int64) {
	t.Helper()
	ctx := context.Background()
	err := st.Write(ctx, func(tx store.Tx) error {
		// ANALYZE creates the statistics table, which nothing else can.
		if _, err := tx.ExecContext(ctx, "ANALYZE"); err != nil {
			return err
		}
		stat := fmt.Sprint(rows) + strings.Repeat(" "+fmt.Sprint(perKey), 8)
		for _, stmt := range []string{
			`DELETE FROM sqlite_stat1`,
			`INSERT INTO sqlite_stat1(tbl, idx, stat)
			 SELECT m.name, NULL, '` + fmt.Sprint(rows) + `' FROM sqlite_master m
			  WHERE m.type = 'table' AND m.name NOT LIKE 'sqlite_%' AND m.sql NOT LIKE 'CREATE VIRTUAL%'`,
			`INSERT INTO sqlite_stat1(tbl, idx, stat)
			 SELECT m.name, i.name, '` + stat + `' FROM sqlite_master m, pragma_index_list(m.name) i
			  WHERE m.type = 'table' AND m.name NOT LIKE 'sqlite_%' AND m.sql NOT LIKE 'CREATE VIRTUAL%'`,
			// Reads the statistics table again, as a new connection does when it opens.
			`ANALYZE sqlite_schema`,
		} {
			if _, err := tx.ExecContext(ctx, stmt); err != nil {
				return fmt.Errorf("%s: %w", stmt, err)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if n := readOne(t, st, `SELECT count(*) FROM sqlite_stat1 WHERE idx IS NOT NULL`); n < 10 {
		t.Fatalf("only %d index statistics were written", n)
	}
}

// readOne returns the integer a query on a store yields.
func readOne(t testing.TB, st *store.Store, query string, args ...any) int64 {
	t.Helper()
	var n int64
	if err := st.Peek(context.Background(), query, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return n
}
