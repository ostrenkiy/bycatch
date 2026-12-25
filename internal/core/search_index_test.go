package core

import (
	"context"
	"encoding/json"
	"math/rand/v2"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/store"
)

// The ranker that finds duplicates and lessons reads the two full-text tables and the
// tag table through the Queryer the core gives it. So both tables must always hold
// exactly what a rebuild from the tables would put there (DESIGN section 3, "Search
// rows"): after add, after update of a title, a why or any tag, after a report is
// folded into a task with its alias and keywords, after a merge and its undo, after a
// lesson is written or superseded. The core maintains the rows by hand, one operation
// at a time; this test rebuilds them from scratch and compares, rows and indexes.

// searchRow is one row of a full-text table: its rowid and its columns.
type searchRow struct {
	ID      int64
	Columns []string
}

// searchRows reads a full-text table as it is.
func searchRows(t testing.TB, st *store.Store, table string, columns ...string) []searchRow {
	t.Helper()
	ctx := context.Background()
	var out []searchRow
	err := st.Read(ctx, func(q store.Queryer) error {
		rows, err := q.QueryContext(ctx, `SELECT rowid, `+strings.Join(columns, ", ")+` FROM `+table+` ORDER BY rowid`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			r := searchRow{Columns: make([]string, len(columns))}
			dest := []any{&r.ID}
			for i := range r.Columns {
				dest = append(dest, &r.Columns[i])
			}
			if err := rows.Scan(dest...); err != nil {
				return err
			}
			out = append(out, r)
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// rebuiltSearchRows reads the tables and returns the rows a rebuild would write: one per
// task, with its title, its why and its tags (keywords, aliases, labels, paths, each kind
// in the order of its values); one per lesson, superseded or not, with its body and its
// tags (keywords, labels, paths).
func rebuiltSearchRows(t testing.TB, st *store.Store) (tasks, lessons []searchRow) {
	t.Helper()
	ctx := context.Background()
	err := st.Read(ctx, func(q store.Queryer) error {
		tags := func(table, owner string, id int64, kinds ...string) (string, error) {
			groups := make([][]string, len(kinds))
			for i, kind := range kinds {
				rows, err := q.QueryContext(ctx, `SELECT value FROM `+table+` WHERE `+owner+` = ? AND kind = ? ORDER BY value`, id, kind)
				if err != nil {
					return "", err
				}
				for rows.Next() {
					var v string
					if err := rows.Scan(&v); err != nil {
						rows.Close()
						return "", err
					}
					groups[i] = append(groups[i], v)
				}
				if err := rows.Close(); err != nil {
					return "", err
				}
			}
			return store.SearchTags(groups...), nil
		}
		read := func(query string, into *[]searchRow, withTags func(r *searchRow) error) error {
			rows, err := q.QueryContext(ctx, query)
			if err != nil {
				return err
			}
			var list []searchRow
			for rows.Next() {
				var r searchRow
				var a, b string
				if err := rows.Scan(&r.ID, &a, &b); err != nil {
					rows.Close()
					return err
				}
				r.Columns = []string{a, b}
				list = append(list, r)
			}
			if err := rows.Close(); err != nil {
				return err
			}
			for i := range list {
				if err := withTags(&list[i]); err != nil {
					return err
				}
			}
			*into = list
			return nil
		}
		if err := read(`SELECT id, title, why FROM task ORDER BY id`, &tasks, func(r *searchRow) error {
			tg, err := tags("tag", "task_id", r.ID, "keyword", "alias", "label", "path")
			r.Columns = append(r.Columns, tg)
			return err
		}); err != nil {
			return err
		}
		return read(`SELECT id, body, '' FROM note WHERE kind = 'lesson' ORDER BY id`, &lessons, func(r *searchRow) error {
			tg, err := tags("note_tag", "note_id", r.ID, "keyword", "label", "path")
			r.Columns = []string{r.Columns[0], tg}
			return err
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	return tasks, lessons
}

// indexEntries lists what a full-text index holds: every occurrence of every term, with
// the row, the column and the position it stands at. Two indexes with the same entries
// answer every query alike.
func indexEntries(t testing.TB, st *store.Store, table string) []string {
	t.Helper()
	ctx := context.Background()
	var out []string
	err := st.Write(ctx, func(tx store.Tx) error {
		// A table of the connection's own, in its temporary schema; the store's file is
		// not touched, and the table is gone again when this returns.
		if _, err := tx.ExecContext(ctx, `CREATE VIRTUAL TABLE temp.entries USING fts5vocab(main, `+table+`, instance)`); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT term, doc, col, offset FROM temp.entries ORDER BY term, doc, col, offset`)
		if err != nil {
			return err
		}
		for rows.Next() {
			var term, col string
			var doc, offset int64
			if err := rows.Scan(&term, &doc, &col, &offset); err != nil {
				rows.Close()
				return err
			}
			out = append(out, term+" "+strconv.FormatInt(doc, 10)+" "+col+" "+strconv.FormatInt(offset, 10))
		}
		if err := rows.Close(); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `DROP TABLE temp.entries`)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// checkSearchIndexes compares both full-text tables of a store with a rebuild from its
// tables: the rows, and the indexes behind them, entry for entry.
func checkSearchIndexes(t testing.TB, w *world, when string) {
	t.Helper()
	ctx := context.Background()
	live := w.store()
	wantTasks, wantLessons := rebuiltSearchRows(t, live)

	same := func(what string, got, want []searchRow) {
		t.Helper()
		g, _ := json.Marshal(got)
		x, _ := json.Marshal(want)
		if string(g) == string(x) {
			return
		}
		t.Errorf("%s: %s differs from a rebuild (%d rows, a rebuild has %d)", when, what, len(got), len(want))
		for i := 0; i < len(got) || i < len(want); i++ {
			var a, b searchRow
			if i < len(got) {
				a = got[i]
			}
			if i < len(want) {
				b = want[i]
			}
			if x, y := mustJSON(a), mustJSON(b); x != y {
				t.Errorf("  first difference, row %d:\n     has %s\n   wants %s", i, cut(x, 300), cut(y, 300))
				break
			}
		}
	}
	same("task_search", searchRows(t, live, "task_search", "title", "why", "tags"), wantTasks)
	same("lesson_search", searchRows(t, live, "lesson_search", "body", "tags"), wantLessons)

	// The indexes: write the rebuilt rows into the full-text tables of a new, empty
	// store, which have the schema's own tokenizer, and compare entry for entry.
	fresh, err := store.Open(ctx, store.Path(t.TempDir(), "rebuilt"))
	if err != nil {
		t.Fatal(err)
	}
	defer fresh.Close()
	if err := fresh.Write(ctx, func(tx store.Tx) error {
		for _, r := range wantTasks {
			if _, err := tx.ExecContext(ctx, `INSERT INTO task_search(rowid, title, why, tags) VALUES(?, ?, ?, ?)`, r.ID, r.Columns[0], r.Columns[1], r.Columns[2]); err != nil {
				return err
			}
		}
		for _, r := range wantLessons {
			if _, err := tx.ExecContext(ctx, `INSERT INTO lesson_search(rowid, body, tags) VALUES(?, ?, ?)`, r.ID, r.Columns[0], r.Columns[1]); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"task_search", "lesson_search"} {
		got, want := indexEntries(t, live, table), indexEntries(t, fresh, table)
		if !equal(got, want) {
			t.Errorf("%s: the index of %s has %d entries, a rebuild has %d", when, table, len(got), len(want))
			seen := map[string]bool{}
			for _, e := range want {
				seen[e] = true
			}
			for _, e := range got {
				if !seen[e] {
					t.Errorf("  an entry a rebuild does not have: %s", e)
					break
				}
				delete(seen, e)
			}
			for _, e := range want {
				if seen[e] {
					t.Errorf("  an entry only a rebuild has: %s", e)
					break
				}
			}
		}
		// SQLite's own check that an index agrees with the rows it was built from.
		if err := live.Write(ctx, func(tx store.Tx) error {
			_, err := tx.ExecContext(ctx, `INSERT INTO `+table+`(`+table+`) VALUES('integrity-check')`)
			return err
		}); err != nil {
			t.Errorf("%s: %s fails its integrity check: %v", when, table, err)
		}
	}
}

func mustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}

// searchSimulation drives the operations that change what is searched: titles, whys and
// tags of tasks, reports folded into tasks, merges and their undoing, lessons.
type searchSimulation struct {
	w       *world
	r       *rand.Rand
	actors  []*actor
	maria   *actor
	ops     map[string]int
	lessons int
}

var searchWords = []string{"login", "flaky", "test", "export", "csv", "parser", "naïve", "données", "Überraschung", "cache",
	"timeout", "retry", "auth", "token", "session", "index", "search", "merge", "duplicate", "runner", "ci", "build",
	"tests", "logins", "exporting", "can't", "re-run", "C++", "internal/auth", "50%", "日本語", "über"}

func (s *searchSimulation) words(n int) string {
	parts := make([]string, n)
	for i := range parts {
		parts[i] = searchWords[s.r.IntN(len(searchWords))]
	}
	return strings.Join(parts, " ")
}

func (s *searchSimulation) text() string {
	switch s.r.IntN(4) {
	case 0:
		return ""
	case 1:
		return s.words(3)
	case 2:
		return s.words(4) + "\n\t" + s.words(3) + "\r\n" + s.words(2)
	}
	return s.words(12)
}

// tags returns up to n values of a kind, from a small set, so that the same value is
// added twice, dropped while absent and shared between tasks.
func (s *searchSimulation) tags(kind string, n int) []string {
	var out []string
	for i := s.r.IntN(n + 1); i > 0; i-- {
		v := searchWords[s.r.IntN(12)]
		if kind == "path" {
			v = "internal/" + v + "/" + searchWords[s.r.IntN(6)] + ".go"
		}
		out = append(out, v)
	}
	return out
}

func (s *searchSimulation) anyTask() string {
	n := s.w.count(`SELECT count(*) FROM task`)
	if n == 0 {
		return "T-1"
	}
	return ref(int64(1 + s.r.IntN(n)))
}

func (s *searchSimulation) step() {
	a := s.actors[s.r.IntN(len(s.actors))]
	do := func(name string) { s.ops[name]++ }
	switch x := s.r.IntN(100); {
	case x < 22:
		do("add")
		args := api.AddArgs{Title: s.words(2 + s.r.IntN(4)), Why: s.text(), DoneWhen: []string{"works"},
			Labels: s.tags("label", 2), Paths: s.tags("path", 2), Keywords: s.tags("keyword", 3)}
		if s.r.IntN(4) == 0 {
			args.Parent = s.anyTask()
		}
		try[api.AddResult](a, api.OpAdd, args)
	case x < 34:
		// A report folded into a task: its title becomes an alias, its keywords are added.
		do("add --dup-of")
		try[api.AddResult](a, api.OpAdd, api.AddArgs{Title: s.words(2 + s.r.IntN(3)), Why: s.text(), DupOf: s.anyTask(), Keywords: s.tags("keyword", 3)})
	case x < 52:
		do("update")
		args := api.UpdateArgs{Task: s.anyTask()}
		if s.r.IntN(3) == 0 {
			args.Title = ptr(s.words(2 + s.r.IntN(4)))
		}
		if s.r.IntN(3) == 0 {
			args.Why = ptr(s.text())
		}
		args.AddLabels, args.DropLabels = s.tags("label", 2), s.tags("label", 2)
		args.AddPaths, args.DropPaths = s.tags("path", 1), s.tags("path", 1)
		args.AddKeywords, args.DropKeywords = s.tags("keyword", 2), s.tags("keyword", 2)
		if s.r.IntN(5) == 0 {
			args.Priority = ptr(s.r.IntN(4))
		}
		try[api.UpdateResult](a, api.OpUpdate, args)
	case x < 62:
		// A merge: the survivor gains the duplicate's title as an alias.
		do("merge")
		try[api.CancelResult](a, api.OpCancel, api.CancelArgs{Task: s.anyTask(), DupOf: s.anyTask(), For: "maria"})
	case x < 70:
		// Undoing a cancel or a merge, or sending a done task back.
		do("reopen")
		try[api.ReopenResult](a, api.OpReopen, api.ReopenArgs{Task: s.anyTask(), Because: "not right"})
	case x < 74:
		do("cancel")
		try[api.CancelResult](a, api.OpCancel, api.CancelArgs{Task: s.anyTask(), Reason: "dropped", For: "maria"})
	case x < 80:
		do("done")
		try[api.DoneResult](a, api.OpDone, api.DoneArgs{Task: s.anyTask(), Outcome: s.words(3), Evidence: "seen", SelfCheck: true})
	case x < 92:
		// A lesson, with tags given in no particular order, sometimes replacing an
		// older one, sometimes about a task.
		do("lesson")
		args := api.NoteArgs{Kind: api.NoteLesson, LessonKind: []string{api.LessonGotcha, api.LessonHowTo, api.LessonDecision}[s.r.IntN(3)],
			Body: s.words(3) + "\n" + s.text(), Keywords: s.tags("keyword", 4), Labels: s.tags("label", 3), Paths: s.tags("path", 2)}
		if s.r.IntN(3) == 0 {
			args.Task = s.anyTask()
		}
		if s.lessons > 0 && s.r.IntN(3) == 0 {
			open := s.w.rows(`SELECT 'L-' || id FROM note WHERE kind = 'lesson' AND superseded_by IS NULL ORDER BY id`)
			if len(open) > 0 {
				args.Supersedes = open[s.r.IntN(len(open))]
				do("supersede")
			}
		}
		if _, err := call[api.NoteResult](a, api.OpNote, args); err == nil {
			s.lessons++
		}
	case x < 97:
		// A note that is no lesson changes neither table.
		do("note")
		try[api.NoteResult](a, api.OpNote, api.NoteArgs{Task: s.anyTask(), Body: s.text() + " note"})
	default:
		s.w.advance(time.Duration(1+s.r.IntN(30)) * time.Hour)
	}
}

func TestPropertySearchIndexesEqualARebuild(t *testing.T) {
	seeds, steps := 12, 160
	if testing.Short() || raceEnabled {
		seeds, steps = 3, 90
	}
	total := map[string]int{}
	for seed := 1; seed <= seeds; seed++ {
		t.Run("seed "+strconv.Itoa(seed), func(t *testing.T) {
			w := newWorld(t)
			s := &searchSimulation{w: w, r: rand.New(rand.NewPCG(uint64(seed), 0x5ea2c4)), maria: w.person("maria"), ops: map[string]int{}}
			s.actors = []*actor{w.agent("s1"), w.agent("s2"), s.maria}
			for i := 1; i <= steps; i++ {
				s.step()
				if t.Failed() {
					t.Fatalf("stopped after step %d", i)
				}
				if i%40 == 0 || i == steps {
					checkSearchIndexes(t, w, "after step "+strconv.Itoa(i))
					if t.Failed() {
						t.Fatalf("stopped after step %d", i)
					}
				}
			}
			checkInvariants(t, w)
			for op, n := range s.ops {
				total[op] += n
			}
			total["aliases"] += w.count(`SELECT count(*) FROM tag WHERE kind = 'alias'`)
			total["undone merges"] += w.count(`SELECT count(*) FROM event WHERE op = 'undo' AND json_extract(data, '$.undid') = 'merge'`)
			total["merges"] += w.count(`SELECT count(*) FROM event WHERE op = 'merge'`)
			total["folded reports"] += w.count(`SELECT count(*) FROM event WHERE op = 'add_dup'`)
			total["superseded lessons"] += w.count(`SELECT count(*) FROM note WHERE superseded_by IS NOT NULL`)
			total["lessons with several keywords"] += w.count(`SELECT count(*) FROM (SELECT note_id FROM note_tag WHERE kind = 'keyword' GROUP BY note_id HAVING count(*) > 1)`)
			total["retitled tasks"] += w.count(`SELECT count(*) FROM event WHERE op = 'update' AND json_extract(data, '$.was.title') IS NOT NULL`)
			total["tags dropped"] += w.count(`SELECT count(*) FROM event WHERE op = 'update' AND json_extract(data, '$.removed.keywords') IS NOT NULL`)
		})
	}
	// The runs reached everything the indexes depend on. (The short runs are too few to
	// hold to a count.)
	for _, what := range []string{"aliases", "merges", "undone merges", "folded reports", "superseded lessons",
		"lessons with several keywords", "retitled tasks", "tags dropped"} {
		if want := seeds; total[what] < want && seeds >= 12 || total[what] == 0 {
			t.Errorf("the simulation produced %d %s in %d runs; it does not exercise that path", total[what], what, seeds)
		}
	}
	t.Logf("%v", total)
}

// The same comparison for the stores the other tests leave behind: one the general
// simulation grew, and one that internal/seed wrote straight into the tables.
func TestSearchIndexesOfOtherStoresEqualARebuild(t *testing.T) {
	t.Run("after the general simulation", func(t *testing.T) {
		s := newSimulation(t, 11)
		for i := 0; i < 120; i++ {
			s.step()
		}
		checkSearchIndexes(t, s.w, "after 120 steps")
	})
	t.Run("a seeded store", func(t *testing.T) {
		w := seededWorld(t, seededShapes[len(seededShapes)-1])
		checkSearchIndexes(t, w, "as seeded")
		// And it stays so when the operations go on from there.
		a := w.agent("s1")
		id := a.file("Fix flaky login test", withKeywords("zeta", "alpha"))
		a.update(api.UpdateArgs{Task: "T-1", Title: ptr("a new title for the first task"), AddKeywords: []string{"zeta", "alpha"}})
		ok[api.NoteResult](a, api.OpNote, api.NoteArgs{Kind: api.NoteLesson, LessonKind: api.LessonGotcha, Body: "a lesson", Keywords: []string{"zeta", "alpha"}})
		w.person("maria").merge(id, "T-1")
		checkSearchIndexes(t, w, "after operations on the seeded store")
	})
}

// Each operation that changes what is searched, one at a time, with the row it leaves.
func TestSearchRowsFollowEveryChange(t *testing.T) {
	w := newWorld(t)
	a := w.agent("s1")
	row := func(id string) string {
		return w.one(`SELECT title || ' / ' || why || ' / ' || tags FROM task_search WHERE rowid = ?`, num(id))
	}
	step := func(what, id, want string) {
		t.Helper()
		if got := row(id); got != want {
			t.Errorf("after %s the row is %q, want %q", what, got, want)
		}
		checkSearchIndexes(t, w, "after "+what)
	}

	task := a.add(api.AddArgs{Title: "Fix flaky login test", Why: "fails 1 in 10", DoneWhen: []string{"x"},
		Keywords: []string{"zeta", "auth"}, Labels: []string{"ci"}, Paths: []string{"internal/auth"}}).Created.ID
	step("add", task, "Fix flaky login test / fails 1 in 10 / auth zeta ci internal/auth")

	a.update(api.UpdateArgs{Task: task, Title: ptr("Stabilise the login test")})
	step("a new title", task, "Stabilise the login test / fails 1 in 10 / auth zeta ci internal/auth")
	a.update(api.UpdateArgs{Task: task, Why: ptr("fails on CI only")})
	step("a new why", task, "Stabilise the login test / fails on CI only / auth zeta ci internal/auth")
	a.update(api.UpdateArgs{Task: task, AddLabels: []string{"backend"}, DropLabels: []string{"ci"}})
	step("labels", task, "Stabilise the login test / fails on CI only / auth zeta backend internal/auth")
	a.update(api.UpdateArgs{Task: task, AddPaths: []string{"cmd/login"}, DropPaths: []string{"internal/auth"}})
	step("paths", task, "Stabilise the login test / fails on CI only / auth zeta backend cmd/login")
	a.update(api.UpdateArgs{Task: task, AddKeywords: []string{"beta"}, DropKeywords: []string{"zeta"}})
	step("keywords", task, "Stabilise the login test / fails on CI only / auth beta backend cmd/login")
	a.update(api.UpdateArgs{Task: task, Priority: ptr(0)})
	step("a change that is not searched", task, "Stabilise the login test / fails on CI only / auth beta backend cmd/login")

	a.add(api.AddArgs{Title: "Login test fails randomly", DupOf: task, Keywords: []string{"random", "auth"}})
	step("a report folded in", task, "Stabilise the login test / fails on CI only / auth beta random Login test fails randomly backend cmd/login")

	dup := a.file("Login flakes on CI", withKeywords("not-copied"))
	a.merge(dup, task)
	step("a merge", task, "Stabilise the login test / fails on CI only / auth beta random Login flakes on CI Login test fails randomly backend cmd/login")
	step("a merge, for the task merged away", dup, "Login flakes on CI /  / not-copied")
	a.reopen(dup, "")
	step("the merge undone", task, "Stabilise the login test / fails on CI only / auth beta random Login test fails randomly backend cmd/login")

	a.done(task)
	a.reopen(task, "back again")
	a.cancel(dup, "dropped")
	step("done, reopened and a cancel", task, "Stabilise the login test / fails on CI only / auth beta random Login test fails randomly backend cmd/login")

	// Lessons: the tags in the order a rebuild reads them, whatever order they came in,
	// and a lesson that is superseded keeps its row.
	first := ok[api.NoteResult](a, api.OpNote, api.NoteArgs{Kind: api.NoteLesson, LessonKind: api.LessonGotcha, Body: "Pin the clock.",
		Keywords: []string{"zeta", "alpha", "mid"}, Labels: []string{"z-label", "a-label"}, Paths: []string{"z/path", "a/path"}})
	second := ok[api.NoteResult](a, api.OpNote, api.NoteArgs{Kind: api.NoteLesson, LessonKind: api.LessonGotcha, Body: "Pin the clock in TestMain.",
		Keywords: []string{"clock"}, Supersedes: first.Lesson})
	if got := w.rows(`SELECT rowid, body, tags FROM lesson_search ORDER BY rowid`); !equal(got, []string{
		itoa(first.NoteID) + "|Pin the clock.|alpha mid zeta a-label z-label a/path z/path",
		itoa(second.NoteID) + "|Pin the clock in TestMain.|clock",
	}) {
		t.Errorf("lesson rows %q", got)
	}
	checkSearchIndexes(t, w, "after the lessons")
}
