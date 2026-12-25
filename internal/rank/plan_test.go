package rank

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/store"
)

// statement is one statement the ranker ran, with its arguments.
type statement struct {
	query string
	args  []any
}

// recording remembers the statements run through it.
type recording struct {
	Queryer
	seen *[]statement
}

func (r recording) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	*r.seen = append(*r.seen, statement{query, args})
	return r.Queryer.QueryContext(ctx, query, args...)
}

func (r recording) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	*r.seen = append(*r.seen, statement{query, args})
	return r.Queryer.QueryRowContext(ctx, query, args...)
}

// plan is what EXPLAIN QUERY PLAN says of a statement, one step a line.
func plan(t *testing.T, db *sql.DB, query string, args ...any) string {
	t.Helper()
	rows, err := db.Query("EXPLAIN QUERY PLAN "+query, args...)
	if err != nil {
		t.Fatalf("%v\n%s", err, query)
	}
	defer rows.Close()
	var steps []string
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		steps = append(steps, detail)
	}
	return strings.Join(steps, "\n")
}

// planDrafts are reports that between them make the ranker run every statement it has:
// one with a parent, a path, a label and a keyword, and one whose title has no word,
// which is looked up without the index.
var planDrafts = []Draft{
	{Title: "upgrade part0 part1 part2 test", Keywords: []string{"rare5"}, Labels: []string{"infra"},
		Paths: []string{"internal/part3/file3.go"}, Parent: 1},
	{Title: "flaky part0 part1 login timeout part3"},
	{Title: "???"},
}

// rankerPlans runs Duplicates and Lessons for planDrafts and returns the plan of every
// statement they ran, by its text.
func rankerPlans(t *testing.T, db *sql.DB) map[string]string {
	t.Helper()
	var seen []statement
	for _, d := range planDrafts {
		q := recording{db, &seen}
		if _, err := Default().Duplicates(context.Background(), q, d, testNow.AddDate(0, 0, -30)); err != nil {
			t.Fatal(err)
		}
		if _, err := Default().Lessons(context.Background(), q, d, 5); err != nil {
			t.Fatal(err)
		}
	}
	plans := map[string]string{}
	for _, s := range seen {
		plans[s.query] = plan(t, db, s.query, s.args...)
	}
	return plans
}

// medianCheck is the median time of one duplicate check for the reports of planDrafts.
func medianCheck(t *testing.T, db *sql.DB) time.Duration {
	t.Helper()
	var times []time.Duration
	for round := 0; round < 5; round++ {
		for _, d := range planDrafts {
			start := time.Now()
			if _, err := Default().Duplicates(context.Background(), db, d, testNow.AddDate(0, 0, -30)); err != nil {
				t.Fatal(err)
			}
			times = append(times, time.Since(start))
		}
	}
	sort.Slice(times, func(i, j int) bool { return times[i] < times[j] })
	return times[len(times)/2]
}

// A step that reads a whole table is a SCAN. The ranker may scan what a statement made
// itself (a subquery, a common table expression) and what a virtual table lists for a
// constraint: the matches of a full-text query, the elements of a JSON array. It may not
// scan a stored table, and it may not ask a full-text table for a match in one given row
// ("=M": a rowid and a MATCH), which is what a planner does that walks the tasks and
// asks for each whether it matches.
var (
	scanStep     = regexp.MustCompile(`^SCAN (\S+)(.*)$`)
	scannable    = regexp.MustCompile(`^(found|walk|w|hit|tagged|\(subquery-\d+\))$`)
	matchPerRow  = regexp.MustCompile(`VIRTUAL TABLE INDEX \d+:[^ ]*=[^ ]*M`)
	virtualTable = " VIRTUAL TABLE INDEX "
)

// badSteps lists the steps of a plan that read a stored table end to end or run a
// full-text match for one row at a time.
func badSteps(plan string) (bad []string) {
	for _, step := range strings.Split(plan, "\n") {
		if matchPerRow.MatchString(step) {
			bad = append(bad, step)
		} else if m := scanStep.FindStringSubmatch(step); m != nil && !strings.HasPrefix(m[2], virtualTable) && !scannable.MatchString(m[1]) {
			bad = append(bad, step)
		}
	}
	return bad
}

// The plan of every statement the ranker runs is the same whatever the planner believes
// about table sizes. A store that was analysed when it held one task, and has two
// thousand now, says in sqlite_stat1 that the task table and the search index hold one
// row; a connection that loads that planned the candidate query as a walk over all tasks
// with a full-text match for each, inside the write transaction of add. The reverse,
// statistics that claim millions of rows in a store of a handful, and statistics that
// claim every table is empty, must change nothing either.
func TestPlansDoNotDependOnStatistics(t *testing.T) {
	// A store is a file here: statistics are read when a connection opens it.
	open := func(path string) *sql.DB {
		t.Helper()
		db, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		db.SetMaxOpenConns(1)
		if _, err := db.Exec(store.Throwaway); err != nil {
			t.Fatal(err)
		}
		return db
	}
	exec := func(db *sql.DB, query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
	}
	// fill files n tasks like those of the benchmark, with parents, paths, keywords and
	// aliases among them, and a lesson for every hundredth.
	fill := func(db *sql.DB, from, n int) {
		t.Helper()
		g := newBacklog(int64(from + 1))
		tx, err := db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		for i := from; i < from+n; i++ {
			x := testTask{Title: g.title()}
			if i%5 == 0 {
				x.Keywords = []string{fmt.Sprintf("rare%d", g.rng.Intn(6000))}
				x.Paths = []string{fmt.Sprintf("internal/part%d/file%d.go", g.rng.Intn(60), g.rng.Intn(40))}
				x.Aliases = []string{g.title()}
			}
			if i%7 == 3 {
				x.Parent = 1
			}
			if i%3 == 2 {
				x.Status, x.ClosedAt = "done", testNow.AddDate(0, -6, 0)
			}
			addTask(t, tx, x)
			if i%100 == 0 {
				res, err := tx.Exec(`INSERT INTO note(kind, body, lesson_kind, actor, actor_kind, created_at) VALUES('lesson', ?, 'gotcha', 'test', 'agent', ?)`, g.title(), testNow.Unix())
				if err != nil {
					t.Fatal(err)
				}
				id, _ := res.LastInsertId()
				for kind, value := range map[string]string{"path": "internal/part3", "label": "infra"} {
					if _, err := tx.Exec(`INSERT INTO note_tag(note_id, kind, value) VALUES(?, ?, ?)`, id, kind, value); err != nil {
						t.Fatal(err)
					}
				}
				if _, err := tx.Exec(`INSERT INTO lesson_search(rowid, body, tags) VALUES(?, ?, 'infra')`, id, g.title()); err != nil {
					t.Fatal(err)
				}
			}
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	// naive is a join as one would write it, for showing that the statistics of a case
	// are in force: with them its plan is another.
	const naive = `SELECT t.id FROM task_search s JOIN task t ON t.id = s.rowid WHERE task_search MATCH 'part1' AND t.dup_of IS NULL`

	fresh := open(filepath.Join(t.TempDir(), "fresh.db"))
	defer fresh.Close()
	exec(fresh, store.Schema)
	fill(fresh, 0, 2000)
	want := rankerPlans(t, fresh)
	if len(want) < 6 {
		t.Fatalf("the ranker ran %d different statements, fewer than it has", len(want))
	}
	for query, p := range want {
		if bad := badSteps(p); len(bad) > 0 {
			t.Errorf("without statistics: %q\n%s\nin\n%s", bad, p, query)
		}
	}
	// One check must stay under 50 ms with any statistics; the plan that was met took
	// half a second. Where the machine needs more than a tenth of that without
	// statistics (under the race detector it does), five times what it needs then.
	unmisled := medianCheck(t, fresh)
	bound := max(50*time.Millisecond, 5*unmisled)
	naively := plan(t, fresh, naive)
	if len(badSteps(naively)) > 0 {
		t.Fatalf("the naive join is planned badly without statistics, so it shows nothing:\n%s", naively)
	}

	for _, c := range []struct {
		name  string
		build func(path string)
		slow  bool // the naive join must be planned badly: the case is the one that was met
		timed bool
	}{
		{name: "gathered when the store held one task", slow: true, timed: true, build: func(path string) {
			db := open(path)
			exec(db, store.Schema)
			fill(db, 0, 1)
			exec(db, `ANALYZE`)
			db.Close()
			db = open(path)
			fill(db, 1, 1999)
			db.Close()
		}},
		{name: "claiming millions of rows in a store of five tasks", build: func(path string) {
			db := open(path)
			exec(db, store.Schema)
			fill(db, 0, 5)
			exec(db, `ANALYZE`)
			exec(db, `UPDATE sqlite_stat1 SET stat = CASE WHEN idx IS NULL THEN '5000000' ELSE '5000000 2500 40 3 1 1' END`)
			db.Close()
		}},
		{name: "claiming that every table is empty", slow: true, timed: true, build: func(path string) {
			db := open(path)
			exec(db, store.Schema)
			fill(db, 0, 2000)
			exec(db, `ANALYZE`)
			exec(db, `UPDATE sqlite_stat1 SET stat = CASE WHEN idx IS NULL THEN '0' ELSE '0 0 0 0 0 0' END`)
			db.Close()
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "store.db")
			c.build(path)
			db := open(path) // a new connection: it loads the statistics
			defer db.Close()
			var known int
			if err := db.QueryRow(`SELECT count(*) FROM sqlite_stat1 WHERE tbl = 'task'`).Scan(&known); err != nil || known == 0 {
				t.Fatalf("the store has no statistics for the task table: %d %v", known, err)
			}
			if got := plan(t, db, naive); c.slow && len(badSteps(got)) == 0 {
				t.Errorf("the statistics do not mislead the planner about a naive join, so the case tests nothing:\n%s", got)
			}
			got := rankerPlans(t, db)
			for query, p := range got {
				if bad := badSteps(p); len(bad) > 0 {
					t.Errorf("%q\n%s\nin\n%s", bad, p, query)
				}
				if w, ok := want[query]; !ok {
					t.Errorf("a statement that the store without statistics was not asked:\n%s", query)
				} else if p != w {
					t.Errorf("the plan depends on the statistics. Without them:\n%s\nwith them:\n%s\nfor\n%s", w, p, query)
				}
			}
			if !c.timed {
				return
			}
			median := medianCheck(t, db)
			t.Logf("one duplicate check among 2,000 tasks: median %v; without statistics %v", median, unmisled)
			if median > bound {
				t.Errorf("one duplicate check among 2,000 tasks takes %v, more than %v", median, bound)
			}
		})
	}

	// Whatever else the statistics claim: every pairing of seven sizes for the tables of
	// tasks and of tags, from empty to fifty million rows, with indexes that tell rows
	// apart perfectly or not at all.
	t.Run("claiming anything", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "store.db")
		db := open(path)
		exec(db, store.Schema)
		fill(db, 0, 300)
		exec(db, `ANALYZE`)
		sizes := []string{"0", "1", "2", "10", "300", "100000", "50000000"}
		tried := 0
		for _, tasks := range sizes {
			for _, tags := range sizes {
				for _, selective := range []bool{true, false} {
					stat := func(rows string) string {
						if selective {
							return rows + " 1 1 1 1 1"
						}
						return strings.TrimSuffix(strings.Repeat(rows+" ", 6), " ")
					}
					exec(db, `UPDATE sqlite_stat1 SET stat = CASE WHEN idx IS NULL THEN ?1 ELSE ?2 END WHERE tbl IN ('task', 'note')`, tasks, stat(tasks))
					exec(db, `UPDATE sqlite_stat1 SET stat = CASE WHEN idx IS NULL THEN ?1 ELSE ?2 END WHERE tbl IN ('tag', 'note_tag')`, tags, stat(tags))
					db.Close()
					db = open(path)
					tried++
					for query, p := range rankerPlans(t, db) {
						if p != want[query] {
							t.Errorf("statistics of %s tasks and %s tags (selective indexes: %v): the plan is not the one without statistics:\n%s\nfor\n%s",
								tasks, tags, selective, p, query)
						}
					}
				}
			}
		}
		db.Close()
		t.Logf("%d sets of statistics", tried)
	})
}
