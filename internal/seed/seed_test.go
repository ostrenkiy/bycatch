package seed_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/clock"
	"github.com/ostrenkiy/bycatch/internal/core"
	"github.com/ostrenkiy/bycatch/internal/seed"
	"github.com/ostrenkiy/bycatch/internal/store"
)

const project = "demo"

var now = time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)

// fill seeds a store in a temporary directory and returns the directory.
func fill(t testing.TB, o seed.Options) string {
	t.Helper()
	dir := t.TempDir()
	if o.Now.IsZero() {
		o.Now = now
	}
	if err := seed.Fill(context.Background(), dir, project, o); err != nil {
		t.Fatalf("Fill(%+v): %v", o, err)
	}
	return dir
}

// db opens the seeded store for looking at.
type db struct {
	t  testing.TB
	st *store.Store
}

func open(t testing.TB, dir string) *db {
	t.Helper()
	st, err := store.Open(context.Background(), store.Path(dir, project))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return &db{t: t, st: st}
}

// rows runs a query and returns each row as its columns joined with "|".
func (d *db) rows(query string, args ...any) []string {
	d.t.Helper()
	ctx := context.Background()
	var out []string
	err := d.st.Read(ctx, func(q store.Queryer) error {
		rows, err := q.QueryContext(ctx, query, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		cols, err := rows.Columns()
		if err != nil {
			return err
		}
		for rows.Next() {
			vals := make([]any, len(cols))
			ptrs := make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				return err
			}
			parts := make([]string, len(vals))
			for i, v := range vals {
				switch x := v.(type) {
				case nil:
					parts[i] = "NULL"
				case []byte:
					parts[i] = string(x)
				default:
					parts[i] = fmt.Sprint(x)
				}
			}
			out = append(out, strings.Join(parts, "|"))
		}
		return rows.Err()
	})
	if err != nil {
		d.t.Fatalf("%s: %v", query, err)
	}
	return out
}

func (d *db) count(query string, args ...any) int {
	d.t.Helper()
	rows := d.rows(query, args...)
	var n int
	if len(rows) != 1 {
		d.t.Fatalf("%s returned %d rows", query, len(rows))
	}
	if _, err := fmt.Sscan(rows[0], &n); err != nil {
		d.t.Fatalf("%s: %v", query, err)
	}
	return n
}

// dispatch runs one operation on a seeded store, as the command line would.
func dispatch[R any](t testing.TB, h *core.Hub, meta api.Meta, op string, args any) R {
	t.Helper()
	var out R
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	res, err := h.Dispatch(context.Background(), project, op, meta, raw)
	if err != nil {
		t.Fatalf("%s: %v", op, err)
	}
	if err := json.Unmarshal(res, &out); err != nil {
		t.Fatalf("%s result: %v", op, err)
	}
	return out
}

var views = []string{"tasks", "ready", "blocked", "waiting", "stuck", "goals", "criteria", "tags", "links", "notes", "lessons",
	"questions", "open_questions", "events", "task_state", "task_urgency", "task_search", "lesson_search"}

// After Fill, every documented view can be read, the counts are in proportion, and
// ready, prime and claim --next work through Dispatch.
func TestFillWritesARealisticBacklog(t *testing.T) {
	const n = 3000
	dir := fill(t, seed.Options{Tasks: n, LiveShare: 0.5, Seed: 1})
	d := open(t, dir)

	// The store is where every other part of the program looks for it: in the project's
	// own directory under the data directory.
	if _, err := os.Stat(filepath.Join(dir, project, "bycatch.db")); err != nil {
		t.Errorf("the seeded store is not at <data dir>/<project>/bycatch.db: %v", err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 || !entries[0].IsDir() {
		t.Errorf("the data directory holds %v (%v), want the project's directory alone", entries, err)
	}
	// The store is whole: every CHECK held when the rows went in, and nothing dangles.
	if got := d.rows(`PRAGMA integrity_check`); len(got) != 1 || got[0] != "ok" {
		t.Errorf("integrity check: %v", got)
	}
	if got := d.rows(`PRAGMA foreign_key_check`); len(got) != 0 {
		t.Errorf("foreign key violations: %v", got)
	}
	// The full-text indexes agree with their content.
	for _, table := range []string{"task_search", "lesson_search"} {
		if err := d.st.Write(context.Background(), func(tx store.Tx) error {
			_, err := tx.ExecContext(context.Background(), `INSERT INTO `+table+`(`+table+`) VALUES('integrity-check')`)
			return err
		}); err != nil {
			t.Errorf("%s: %v", table, err)
		}
	}
	// Every documented view can be read, and none is empty.
	for _, v := range views {
		if c := d.count(`SELECT count(*) FROM ` + v); c == 0 {
			t.Errorf("the %s view is empty", v)
		}
	}
	// The documented views and the list above are the same set.
	listed := d.rows(`SELECT name FROM sqlite_master WHERE type = 'view' ORDER BY name`)
	want := append([]string(nil), views[:len(views)-2]...)
	sort.Strings(want)
	if strings.Join(listed, ",") != strings.Join(want, ",") {
		t.Errorf("the schema has the views %v, the test reads %v", listed, want)
	}

	share := func(part, whole int) float64 { return float64(part) / float64(whole) }
	tasks := d.count(`SELECT count(*) FROM task`)
	live := d.count(`SELECT count(*) FROM task WHERE status IN ('open','active')`)
	active := d.count(`SELECT count(*) FROM task WHERE status = 'active'`)
	if tasks != n {
		t.Fatalf("%d tasks, want %d", tasks, n)
	}
	checks := []struct {
		what     string
		got      float64
		min, max float64
	}{
		{"share of tasks that are live", share(live, tasks), 0.45, 0.56},
		{"share of live tasks that are claimed", share(active, live), 0.015, 0.06},
		{"sessions that hold a claim", float64(d.count(`SELECT count(DISTINCT claim_session) FROM task WHERE status = 'active'`)), 12, 20},
		{"share of closed tasks that were canceled", share(d.count(`SELECT count(*) FROM task WHERE status = 'canceled'`), tasks-live), 0.05, 0.2},
		{"share of tasks that are goals", share(d.count(`SELECT count(DISTINCT parent_id) FROM task`), tasks), 0.03, 0.08},
		{"share of tasks that have a parent", share(d.count(`SELECT count(*) FROM task WHERE parent_id IS NOT NULL`), tasks), 0.15, 0.4},
		{"blocks links per task", share(d.count(`SELECT count(*) FROM link WHERE kind = 'blocks'`), tasks), 0.06, 0.15},
		{"related links per task", share(d.count(`SELECT count(*) FROM link WHERE kind = 'related'`), tasks), 0.02, 0.1},
		{"share of tasks with criteria", share(d.count(`SELECT count(DISTINCT task_id) FROM criterion`), tasks), 0.9, 0.99},
		{"share of tasks with a label", share(d.count(`SELECT count(DISTINCT task_id) FROM tag WHERE kind = 'label'`), tasks), 0.5, 0.9},
		{"share of tasks with a path", share(d.count(`SELECT count(DISTINCT task_id) FROM tag WHERE kind = 'path'`), tasks), 0.25, 0.55},
		{"share of tasks with a keyword", share(d.count(`SELECT count(DISTINCT task_id) FROM tag WHERE kind = 'keyword'`), tasks), 0.2, 0.45},
		{"notes per task", share(d.count(`SELECT count(*) FROM note WHERE kind <> 'lesson'`), tasks), 1.5, 2.6},
		{"events per task", share(d.count(`SELECT count(*) FROM event`), tasks), 5, 7},
		{"lessons per hundred tasks", 100 * share(d.count(`SELECT count(*) FROM note WHERE kind = 'lesson'`), tasks), 2, 8},
		{"share of lessons with a tag", share(d.count(`SELECT count(DISTINCT note_id) FROM note_tag`), d.count(`SELECT count(*) FROM note WHERE kind = 'lesson'`)), 1, 1},
		{"open questions per hundred live tasks", 100 * share(d.count(`SELECT count(*) FROM open_questions`), live), 1, 6},
		{"answered questions per hundred tasks", 100 * share(d.count(`SELECT count(*) FROM question WHERE status = 'answered'`), tasks), 1, 8},
		{"problems the retry cap raised", float64(d.count(`SELECT count(*) FROM question WHERE source = 'retry_cap'`)), 3, 60},
		{"tasks the retry cap holds now", float64(d.count(`SELECT count(*) FROM stuck`)), 1, 30},
		{"people who filed tasks", float64(d.count(`SELECT count(DISTINCT origin_actor) FROM task WHERE origin_kind = 'person'`)), 2, 3},
		{"share of tasks a person filed", share(d.count(`SELECT count(*) FROM tasks WHERE filed_by_person`), tasks), 0.08, 0.25},
	}
	for _, c := range checks {
		t.Logf("%-42s %8.3f", c.what, c.got)
		if c.got < c.min || c.got > c.max {
			t.Errorf("%s is %.3f, want between %.3f and %.3f", c.what, c.got, c.min, c.max)
		}
	}
	// Goals have three to eight children.
	if got := d.rows(`SELECT min(n), max(n) FROM (SELECT count(*) AS n FROM task WHERE parent_id IS NOT NULL GROUP BY parent_id)`); got[0] != "3|8" {
		t.Errorf("children per goal run from %s, want 3|8", got[0])
	}
	// Every state a task can be in occurs.
	states := map[string]bool{}
	for _, r := range d.rows(`SELECT DISTINCT state FROM tasks`) {
		states[r] = true
	}
	for _, s := range []string{api.StateReady, api.StateActive, api.StateBlocked, api.StateWaiting, api.StateStuck, api.StateGoal,
		api.StateNoCriteria, api.StateDone, api.StateCanceled} {
		if !states[s] {
			t.Errorf("no task is %s", s)
		}
	}
	// Nothing lies in the future, and no claim has run out.
	stamp := now.Unix()
	for what, q := range map[string]string{
		"tasks created after now":     `SELECT count(*) FROM task WHERE created_at > ? OR updated_at > ? OR closed_at > ?`,
		"events after now":            `SELECT count(*) FROM event WHERE at > ? OR ? < 0 OR ? < 0`,
		"claims that have run out":    `SELECT count(*) FROM task WHERE claim_expires <= ? OR claimed_at > ? OR ? < 0`,
		"notes written after now":     `SELECT count(*) FROM note WHERE created_at > ? OR ? < 0 OR ? < 0`,
		"questions asked after now":   `SELECT count(*) FROM question WHERE asked_at > ? OR answered_at > ? OR ? < 0`,
		"tasks changed before filing": `SELECT count(*) FROM task WHERE updated_at < created_at OR closed_at < created_at OR ? < 0 OR ? < 0 OR ? < 0`,
	} {
		if c := d.count(q, stamp, stamp, stamp); c != 0 {
			t.Errorf("%s: %d", what, c)
		}
	}
	d.st.Close()

	// The operations work on it.
	h := core.NewHub(core.Options{DataDir: dir, Clock: clock.Fixed(now)})
	defer h.Close()
	me := api.Meta{Actor: "codex", Kind: api.KindAgent, Session: "visitor"}

	ready := dispatch[api.ReadyResult](t, h, me, api.OpReady, api.ReadyArgs{})
	if len(ready.Tasks) != 10 || ready.Total < n/8 || ready.Queue.Active != active {
		t.Errorf("ready lists %d of %d; queue %+v", len(ready.Tasks), ready.Total, ready.Queue)
	}
	prime := dispatch[api.PrimeResult](t, h, me, api.OpPrime, api.PrimeArgs{})
	if len(prime.Ready) == 0 || prime.ReadyTotal != ready.Total || prime.QuestionsOpen == 0 || prime.GroomFindings == 0 || prime.Queue != ready.Queue {
		t.Errorf("prime: %d ready of %d, %d questions open, %d grooming findings, queue %+v",
			len(prime.Ready), prime.ReadyTotal, prime.QuestionsOpen, prime.GroomFindings, prime.Queue)
	}
	claim := dispatch[api.ClaimResult](t, h, me, api.OpClaim, api.ClaimArgs{Next: true})
	if !claim.Claimed || claim.Brief == nil || claim.Brief.Task.ID != ready.Tasks[0].ID {
		t.Errorf("claim --next: %+v, want the head of the queue, %s", claim, ready.Tasks[0].ID)
	}
	// The sweep found nothing to release: the seeded claims run past now.
	if after := dispatch[api.ReadyResult](t, h, me, api.OpReady, api.ReadyArgs{}); after.Queue.Active != active+1 {
		t.Errorf("%d tasks are active after one claim, want %d", after.Queue.Active, active+1)
	}
	// The full-text rows are the ones the ranker reads. A report in the words of a task
	// that exists is stopped as a likely duplicate of it, and briefs find lessons.
	args, _ := json.Marshal(api.AddArgs{Title: ready.Tasks[1].Title})
	_, err := h.Dispatch(context.Background(), project, api.OpAdd, me, args)
	stopped, isAPI := err.(*api.Error)
	if !isAPI || stopped.Code != api.CodeCandidates || len(stopped.Candidates) == 0 {
		t.Errorf("add with the title of %s: %v, want it stopped with candidates", ready.Tasks[1].ID, err)
	} else {
		found := false
		for _, c := range stopped.Candidates {
			found = found || c.Title == ready.Tasks[1].Title
		}
		if !found {
			t.Errorf("the candidates %+v do not include a task of that title", stopped.Candidates)
		}
	}
	withLessons := 0
	for _, s := range ready.Tasks {
		if b := dispatch[api.ShowResult](t, h, me, api.OpShow, api.ShowArgs{ID: s.ID}).Brief; len(b.Lessons) > 0 {
			withLessons++
		}
	}
	if withLessons == 0 {
		t.Error("no brief of the first ten ready tasks found a lesson")
	}

	// A session that holds seeded claims sees them.
	holder := open(t, dir).rows(`SELECT claim_session, claim_actor, count(*) FROM task WHERE status = 'active' AND claim_session <> 'visitor'
	                              GROUP BY claim_session ORDER BY count(*) DESC, claim_session LIMIT 1`)
	f := strings.Split(holder[0], "|")
	theirs := dispatch[api.PrimeResult](t, h, api.Meta{Actor: f[1], Kind: api.KindAgent, Session: f[0]}, api.OpPrime, api.PrimeArgs{})
	if fmt.Sprint(len(theirs.Claims)) != f[2] {
		t.Errorf("session %s holds %s tasks, prime lists %d", f[0], f[2], len(theirs.Claims))
	}
	// And the other reads work: groom, digest, export.
	groom := dispatch[api.GroomResult](t, h, me, api.OpGroom, api.GroomArgs{Limit: 100000})
	kinds := map[string]int{}
	for _, f := range groom.Findings {
		kinds[f.Kind]++
	}
	for _, kind := range []string{api.FindingDuplicates, api.FindingNoCriteria, api.FindingOrphaned, api.FindingStuck, api.FindingOldQuestion} {
		if kinds[kind] == 0 {
			t.Errorf("groom finds no %s in the seeded backlog: %v", kind, kinds)
		}
	}
	if groom.Total != prime.GroomFindings {
		t.Errorf("groom total %d, prime counted %d", groom.Total, prime.GroomFindings)
	}
	digest := dispatch[api.DigestResult](t, h, me, api.OpDigest, api.DigestArgs{SinceSeconds: 7 * 86400})
	if digest.DoneTotal == 0 || digest.NewByAgents == 0 || digest.NeedsYouTotal == 0 || digest.StuckTotal == 0 || digest.UnreadyTotal == 0 {
		t.Errorf("a week's digest: %d done, %d new, %d questions, %d stuck, %d unready",
			digest.DoneTotal, digest.NewByAgents, digest.NeedsYouTotal, digest.StuckTotal, digest.UnreadyTotal)
	}
	export := dispatch[api.ExportResult](t, h, me, api.OpExport, api.ExportArgs{})
	if len(export.Tasks) != n {
		t.Errorf("export holds %d tasks", len(export.Tasks))
	}
}

// The same options give the same rows; another seed gives another backlog.
func TestFillIsDeterministic(t *testing.T) {
	dump := func(o seed.Options) string {
		d := open(t, fill(t, o))
		var b strings.Builder
		for _, q := range []string{
			`SELECT * FROM task ORDER BY id`, `SELECT * FROM criterion ORDER BY task_id, pos`,
			`SELECT * FROM tag ORDER BY task_id, kind, value`, `SELECT * FROM link ORDER BY kind, src, dst`,
			`SELECT * FROM note ORDER BY id`, `SELECT * FROM note_tag ORDER BY note_id, kind, value`,
			`SELECT * FROM question ORDER BY id`, `SELECT * FROM event ORDER BY id`,
			`SELECT * FROM suspect ORDER BY task_id, other_id`,
			`SELECT rowid, * FROM task_search ORDER BY rowid`, `SELECT rowid, * FROM lesson_search ORDER BY rowid`,
		} {
			for _, r := range d.rows(q) {
				b.WriteString(r)
				b.WriteByte('\n')
			}
		}
		return b.String()
	}
	o := seed.Options{Tasks: 400, LiveShare: 0.5, Seed: 42}
	first, second := dump(o), dump(o)
	if first != second {
		t.Fatal("two runs with the same options wrote different rows")
	}
	o.Seed = 43
	if other := dump(o); other == first {
		t.Error("another seed wrote the same rows")
	}
	if len(first) < 100_000 {
		t.Errorf("the dump is only %d bytes; the comparison means little", len(first))
	}
}

func TestFillOptions(t *testing.T) {
	ctx := context.Background()
	t.Run("the share of live tasks is the one asked for", func(t *testing.T) {
		for _, want := range []float64{0.2, 0.5, 0.8, 1} {
			d := open(t, fill(t, seed.Options{Tasks: 2000, LiveShare: want, Seed: 3}))
			got := float64(d.count(`SELECT count(*) FROM task WHERE status IN ('open','active')`)) / 2000
			if got < want-0.06 || got > want+0.06 {
				t.Errorf("live share %.3f, asked for %.2f", got, want)
			}
			if want == 1 && d.count(`SELECT count(*) FROM task WHERE status IN ('done','canceled')`) != 0 {
				t.Error("with every task live, some are closed")
			}
		}
	})
	t.Run("zero means one half", func(t *testing.T) {
		d := open(t, fill(t, seed.Options{Tasks: 2000, Seed: 3}))
		if got := float64(d.count(`SELECT count(*) FROM task WHERE status IN ('open','active')`)) / 2000; got < 0.44 || got > 0.56 {
			t.Errorf("live share %.3f", got)
		}
	})
	t.Run("small backlogs", func(t *testing.T) {
		for _, n := range []int{1, 2, 7, 40} {
			for s := uint64(0); s < 12; s++ {
				d := open(t, fill(t, seed.Options{Tasks: n, Seed: s}))
				if got := d.count(`SELECT count(*) FROM task`); got != n {
					t.Errorf("%d tasks written, want %d", got, n)
				}
			}
		}
	})
	t.Run("a store that already holds a backlog is refused", func(t *testing.T) {
		dir := fill(t, seed.Options{Tasks: 20, Seed: 1})
		before, _ := os.ReadDir(dir)
		err := seed.Fill(ctx, dir, project, seed.Options{Tasks: 20, Seed: 2, Now: now})
		ae, isAPI := err.(*api.Error)
		if !isAPI || ae.Code != api.CodeConflict || len(ae.Hints) == 0 {
			t.Fatalf("second Fill: %v, want a conflict with a hint", err)
		}
		if got := open(t, dir).count(`SELECT count(*) FROM task`); got != 20 {
			t.Errorf("%d tasks after the refused Fill", got)
		}
		if after, _ := os.ReadDir(dir); len(after) > len(before)+2 {
			t.Errorf("the refused Fill left files behind: %v", after)
		}
	})
	t.Run("arguments that cannot be used", func(t *testing.T) {
		dir := t.TempDir()
		for name, call := range map[string]func() error{
			"no tasks":            func() error { return seed.Fill(ctx, dir, project, seed.Options{}) },
			"a negative count":    func() error { return seed.Fill(ctx, dir, project, seed.Options{Tasks: -3}) },
			"a share above one":   func() error { return seed.Fill(ctx, dir, project, seed.Options{Tasks: 5, LiveShare: 1.5}) },
			"a negative share":    func() error { return seed.Fill(ctx, dir, project, seed.Options{Tasks: 5, LiveShare: -0.1}) },
			"no data directory":   func() error { return seed.Fill(ctx, "", project, seed.Options{Tasks: 5}) },
			"a bad project name":  func() error { return seed.Fill(ctx, dir, "../escape", seed.Options{Tasks: 5}) },
			"an empty project":    func() error { return seed.Fill(ctx, dir, "", seed.Options{Tasks: 5}) },
			"an upper-case name":  func() error { return seed.Fill(ctx, dir, "Demo", seed.Options{Tasks: 5}) },
			"a name with a slash": func() error { return seed.Fill(ctx, dir, "a/b", seed.Options{Tasks: 5}) },
		} {
			err := call()
			ae, isAPI := err.(*api.Error)
			if !isAPI || ae.Code != api.CodeUsage || len(ae.Hints) == 0 {
				t.Errorf("%s: %v, want a usage error with a hint", name, err)
			}
		}
		if entries, _ := os.ReadDir(dir); len(entries) != 0 {
			t.Errorf("refused calls left files behind: %v", entries)
		}
		if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "escape.db")); err == nil {
			t.Error("a store was created outside the data directory")
		}
	})
	t.Run("without Now the backlog is as of the system clock", func(t *testing.T) {
		dir := t.TempDir()
		if err := seed.Fill(ctx, dir, project, seed.Options{Tasks: 300, Seed: 5}); err != nil {
			t.Fatal(err)
		}
		// With the real clock, nothing has expired and the operations work.
		h := core.NewHub(core.Options{DataDir: dir})
		defer h.Close()
		res := dispatch[api.ClaimResult](t, h, api.Meta{Actor: "codex", Kind: api.KindAgent, Session: "visitor"}, api.OpClaim, api.ClaimArgs{Next: true})
		if !res.Claimed {
			t.Error("claim --next handed out nothing")
		}
		st, err := store.Open(ctx, store.Path(dir, project))
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		var expired int
		if err := st.Peek(ctx, `SELECT count(*) FROM event WHERE op = 'expire' AND at >= ?`, time.Now().Add(-time.Minute).Unix()).Scan(&expired); err != nil || expired != 0 {
			t.Errorf("%d claims expired at the first operation (%v)", expired, err)
		}
	})
}
