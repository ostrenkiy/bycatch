package rank

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/store"
)

// addAlias folds a report into a stored task the way core does: an alias tag with the
// report's title, and the search row rewritten with it.
func addAlias(t testing.TB, db interface {
	Exec(string, ...any) (sql.Result, error)
}, id int64, x testTask, alias string) {
	t.Helper()
	if _, err := db.Exec(`INSERT OR IGNORE INTO tag(task_id, kind, value) VALUES(?, 'alias', ?)`, id, alias); err != nil {
		t.Fatal(err)
	}
	tags := store.SearchTags(x.Keywords, append(append([]string{}, x.Aliases...), alias), x.Labels, x.Paths)
	if _, err := db.Exec(`UPDATE task_search SET tags = ? WHERE rowid = ?`, tags, id); err != nil {
		t.Fatal(err)
	}
}

// TestAnAliasNeverWeakensAMatch is rule 8's promise, held against the development
// fixture: folding a report into a task never makes the next match weaker. Every stored
// task in turn is given four aliases, one after the other, and after each one the
// reports that came nearest to the task are asked again (the report of its own pair and
// the three that scored best against it): the task must still be a candidate, its score
// must not be lower than it was before that alias, and a strong match must stay strong.
// The aliases are a title pieced together from the report of the task's own pair and
// the task's title (a paraphrase in the report's spelling), one pieced together
// likewise from the other report that came nearest to the task, the report of another
// pair, which has nothing to do with it, and last the report of its own pair as it is
// (what `add --dup-of` folds in).
func TestAnAliasNeverWeakensAMatch(t *testing.T) {
	if testing.Short() {
		t.Skip("asks the development fixture some two thousand times")
	}
	b, err := os.ReadFile(filepath.Join("eval", "testdata", "dev.json"))
	if err != nil {
		t.Skip(err)
	}
	var f devFixture
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	db := newStore(t)
	var tasks, reports []testTask
	tasks = append(tasks, f.Background...)
	for _, p := range append(append([]devPair{}, f.Paraphrases...), f.Unrelated...) {
		tasks = append(tasks, p.Stored)
		reports = append(reports, p.Report)
	}
	for i, x := range tasks {
		if id := addTask(t, db, x); id != int64(i+1) {
			t.Fatalf("task %d was stored as %d", i+1, id)
		}
	}
	r := Default().(lexical)
	scores := func(q Queryer, report testTask) map[int64]float64 {
		t.Helper()
		found, err := r.evidence(context.Background(), q, draftOf(report), testNow.AddDate(0, 0, -30))
		if err != nil {
			t.Fatal(err)
		}
		out := map[int64]float64{}
		for _, e := range found {
			out[e.id] = e.score
		}
		return out
	}
	before := make([]map[int64]float64, len(reports))
	for j, report := range reports {
		before[j] = scores(db, report)
	}
	// halves pieces a title together: the first half of one, the second half of another.
	halves := func(first, second string) string {
		a, b := strings.Fields(first), strings.Fields(second)
		return strings.Join(append(a[:len(a)/2:len(a)/2], b[len(b)/2:]...), " ")
	}
	checked, strong, raised := 0, 0, 0
	for i, task := range tasks {
		id, own := int64(i+1), i-len(f.Background) // own: the pair this task is the stored task of, if any
		// The reports to ask again, nearest first, and the task's score for each.
		var asked []int
		was := map[int]float64{}
		for j := range reports {
			if s, candidate := before[j][id]; candidate && j != own {
				asked, was[j] = append(asked, j), s
			}
		}
		sort.SliceStable(asked, func(a, b int) bool { return was[asked[a]] > was[asked[b]] })
		asked = asked[:min(3, len(asked))]
		var aliases []string
		if own >= 0 {
			aliases = append(aliases, halves(reports[own].Title, task.Title))
		}
		if len(asked) > 0 && was[asked[0]] < 1 {
			aliases = append(aliases, halves(reports[asked[0]].Title, task.Title))
		}
		aliases = append(aliases, reports[(i*7+13)%len(reports)].Title)
		if own >= 0 {
			aliases = append(aliases, reports[own].Title)
			asked, was[own] = append(asked, own), before[own][id]
		}
		tx, err := db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		for _, alias := range aliases {
			addAlias(t, tx, id, task, alias)
			task.Aliases = append(task.Aliases[:len(task.Aliases):len(task.Aliases)], alias)
			for _, j := range asked {
				now, still := scores(tx, reports[j])[id]
				checked++
				switch _, candidate := before[j][id]; {
				case candidate && !still:
					t.Errorf("task %q with the aliases %q is no longer a candidate for %q (score was %.3f)", task.Title, task.Aliases, reports[j].Title, was[j])
				case now < was[j]-1e-12:
					t.Errorf("task %q with the aliases %q scores %.4f for %q, without the last %.4f", task.Title, task.Aliases, now, reports[j].Title, was[j])
				case now > was[j]+1e-12:
					raised++
				}
				if was[j] >= 0.5 {
					strong++
				}
				was[j] = now
			}
		}
		if err := tx.Rollback(); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("%d matches asked again after one more alias on the task: %d of them strong before it, %d scored higher after", checked, strong, raised)
	if checked < 1500 || strong < 100 || raised == 0 {
		t.Errorf("too little was checked: %d matches, %d strong, %d raised", checked, strong, raised)
	}
}

// An alias that spells out a word which the index could not see in the task's row
// before ("TestParseConfig" for config, "clean it up" for clean up, organisation for
// organization) makes the index count the task for that word. It must not make the word
// weigh less against the task: the task mentioned it all along.
func TestSpellingATermOutDoesNotWeakenIt(t *testing.T) {
	for _, c := range []struct{ title, report, alias string }{
		{"TestParseConfig fails on Windows because of path separators", "Config parse test fails with Windows path separators", "parse config test"},
		{"Temp files in the build cache: clean them up", "Clean up temp files in the build cache", "temp files cleanup"},
		{"Organisation settings page does not load for viewers", "Organization settings page fails to load for the viewer role", "viewers page Organization"},
		{"Normalise the colour names in the palette export", "Palette export: normalize color names", "color palette normalizer"},
	} {
		db := newStore(t)
		for _, title := range []string{"Compress API responses with gzip", "Upgrade React from 17 to 18", "Add a test for the config loader", "Organize the settings menu", "Clean up the palette"} {
			addTask(t, db, testTask{Title: title})
		}
		task := testTask{Title: c.title}
		id := addTask(t, db, task)
		before := find(duplicates(t, db, Draft{Title: c.report}), id)
		addAlias(t, db, id, task, c.alias)
		after := find(duplicates(t, db, Draft{Title: c.report}), id)
		if !before.Strong || after.Score < before.Score {
			t.Errorf("%q against %q: score %.4f, with the alias %q %.4f", c.report, c.title, before.Score, c.alias, after.Score)
		}
	}
}

// A report folded into a task is another title of that task. A third wording that says
// what the folded report said matches the alias where it does not match the task's own
// title: the alias makes the match, a reason quotes it, and the words shown are those
// the report shares with the alias.
func TestAliasIsAnAlternativeTitle(t *testing.T) {
	db := newStore(t)
	folded := addTask(t, db, testTask{Title: "Stabilise the auth suite", Aliases: []string{"Login test fails randomly"}})
	bare := addTask(t, db, testTask{Title: "Harden the auth suite"})
	for _, title := range []string{"Compress API responses with gzip", "Upgrade React from 17 to 18", "Rate-limit login attempts per IP"} {
		addTask(t, db, testTask{Title: title})
	}
	const alias = `also reported as "Login test fails randomly"`

	ms := duplicates(t, db, Draft{Title: "Login test keeps failing randomly"})
	if m := find(ms, folded); !m.Strong || !reflect.DeepEqual(m.Reasons, []string{"shared words: login, test, randomly", alias}) {
		t.Errorf("a third wording against the task with the alias: %+v", m)
	}
	if m := find(ms, bare); m.Strong || len(m.Reasons) != 1 {
		t.Errorf("the same wording against a task without the alias: %+v", m)
	}
	// The words of the alias in another order: found in the task either way, and it is
	// the alias they resemble.
	if m := find(duplicates(t, db, Draft{Title: "Randomly failing login test"}), folded); !m.Strong || !slicesContain(m.Reasons, alias) {
		t.Errorf("the alias reworded: %+v", m)
	}
	// A report that matches the title the task has is not explained by the alias.
	if m := find(duplicates(t, db, Draft{Title: "Auth suite needs stabilising"}), folded); !m.Strong || slicesContain(m.Reasons, alias) {
		t.Errorf("a report that resembles the title: %+v", m)
	}
	// The best of several aliases counts, and an alias that is long is quoted in part.
	long := "Billing export job crashes with a nil pointer when the tenant has no invoices and the month is February in a leap year"
	several := addTask(t, db, testTask{Title: "Nightly jobs are unreliable", Aliases: []string{"Scheduler skips runs after a deploy", long}})
	m := find(duplicates(t, db, Draft{Title: "nil pointer crash in the billing export job for tenants without invoices (February, leap year)"}), several)
	if !m.Strong || len(m.Reasons) != 2 || !strings.HasPrefix(m.Reasons[1], `also reported as "Billing export job crashes`) || !strings.HasSuffix(m.Reasons[1], `…"`) {
		t.Errorf("the second of two aliases: %+v", m)
	}
}

func slicesContain(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// A report that repeats the title of a report folded into a task says the same as that
// task, as a report that repeats the task's own title does: stopped whatever the words
// weigh, and found although the search has nothing to look for.
func TestSameTitleAsAnAlias(t *testing.T) {
	db := newStore(t)
	theme := addTask(t, db, testTask{Title: "Theme switcher", Aliases: []string{"Dark mode"}})
	gizmo := addTask(t, db, testTask{Title: "Repair the gizmo", Keywords: []string{"fix", "it"}, Aliases: []string{"Fix it!", "???"}})
	addTask(t, db, testTask{Title: "Unrelated chore", Keywords: []string{"dark", "mode"}})
	old := addTask(t, db, testTask{Title: "Old theme work", Aliases: []string{"Dark mode"}, Status: "done", ClosedAt: testNow.AddDate(0, 0, -90)})
	for report, want := range map[string]struct {
		task  int64
		alias string
	}{
		"Dark mode": {theme, "Dark mode"}, "dark-mode.": {theme, "Dark mode"},
		"fix it": {gizmo, "Fix it!"}, "???": {gizmo, "???"},
	} {
		ms := duplicates(t, db, Draft{Title: report})
		reason := []string{`also reported as "` + want.alias + `"`}
		if len(ms) == 0 || ms[0].TaskID != want.task || !ms[0].Strong || ms[0].Score != 1 || !reflect.DeepEqual(ms[0].Reasons, reason) {
			t.Errorf("%q: want task %d with %q, got %+v", report, want.task, reason, ms)
		}
		for _, m := range ms[min(1, len(ms)):] {
			if m.Strong || m.TaskID == old {
				t.Errorf("%q: also %+v", report, m)
			}
		}
	}
	// Words that stand side by side in the tags without being an alias are not a title.
	for _, m := range duplicates(t, db, Draft{Title: "Fix it"}) {
		if m.TaskID != gizmo && m.Strong {
			t.Errorf("stopped by a task that only has the words as keywords: %+v", m)
		}
	}
}

// An alias is no way around the rules that keep other work on the same thing apart
// (apart). A report is compared with each title of a task on its own: one that is the
// task's title with another filling stays parallel work whatever was folded into the
// task, until a folded report matches it by itself. A keyword is not a title: it says
// what the task is also about, under every title.
func TestParallelTitlesAndAliases(t *testing.T) {
	db := newStore(t)
	for _, title := range []string{"Compress API responses with gzip", "Upgrade React from 17 to 18", "Flaky TestOrderSync on CI"} {
		addTask(t, db, testTask{Title: title})
	}
	deploy := testTask{Title: "Post a Slack message when a production deploy fails"}
	french := testTask{Title: "Translate the pricing page into French"}
	tagged := testTask{Title: "Translate the changelog into French", Keywords: []string{"spanish"}}
	deployID, frenchID, taggedID := addTask(t, db, deploy), addTask(t, db, french), addTask(t, db, tagged)
	strong := func(report string, id int64) bool {
		t.Helper()
		return find(duplicates(t, db, Draft{Title: report}), id).Strong
	}

	staging := "Post a Slack message when a staging deploy fails"
	if strong(staging, deployID) {
		t.Errorf("%q is parallel to %q", staging, deploy.Title)
	}
	// An alias that mentions the filling lends the word to no other title.
	for _, alias := range []string{"Mobile release alerts", "Staging needs more disk"} {
		addAlias(t, db, deployID, deploy, alias)
		deploy.Aliases = append(deploy.Aliases, alias)
	}
	for _, report := range []string{staging, "Post a Slack message when a mobile deploy fails"} {
		if strong(report, deployID) {
			t.Errorf("%q is stopped because an alias of the task mentions its filling, although no title of the task says what it says", report)
		}
	}
	// A folded report that says the same in its own words matches by itself.
	addAlias(t, db, deployID, deploy, "Staging deploy failures should go to Slack")
	if !strong(staging, deployID) {
		t.Errorf("%q must be stopped once a report about staging deploys and Slack is folded into the task", staging)
	}

	if !strong("Translate the changelog into Spanish", taggedID) || strong("Translate the changelog into German", taggedID) {
		t.Error("a keyword that names the other filling makes it the same work; no keyword leaves it parallel")
	}
	addAlias(t, db, frenchID, french, "Translate the pricing page into Spanish")
	for report, want := range map[string]bool{
		"Translate the pricing page into German": false, // parallel to the title and to the alias
		"Pricing page: Spanish translation":      true,
		"Spanish pricing page":                   false, // three terms, whole in the alias, which says more: the page, not its translation
	} {
		if strong(report, frenchID) != want {
			t.Errorf("%q against a French task with a Spanish alias: strong = %v, want %v", report, !want, want)
		}
	}
}

// Rule 8 again, on the search: a task is found by the words of an alias alone, among
// more matching tasks than the search reads.
func TestAliasWordsAreSearched(t *testing.T) {
	db := newStore(t)
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	// Sixty tasks that share two of the report's words: twice what the search reads.
	for i := 0; i < 60; i++ {
		addTask(t, tx, testTask{Title: fmt.Sprintf("Zebra importer chore %d", i)})
	}
	alias := "Zebra importer loses rows when the name is blank"
	task := addTask(t, tx, testTask{Title: "Data loss in the nightly ingest", Aliases: []string{alias}})
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	var tags string
	if err := db.QueryRow(`SELECT tags FROM task_search WHERE rowid = ?`, task).Scan(&tags); err != nil || !strings.Contains(tags, alias) {
		t.Fatalf("the search row of a task must carry its aliases: %q %v", tags, err)
	}
	var found int
	if err := db.QueryRow(`SELECT count(*) FROM task_search WHERE rowid = ? AND task_search MATCH '{title tags} : ("rows")'`, task).Scan(&found); err != nil || found != 1 {
		t.Fatalf("the index must find a task by a word of its alias: %d %v", found, err)
	}
	// The title shares no word with the report; the alias does.
	ms := duplicates(t, db, Draft{Title: "Zebra importer loses rows if the name is empty"})
	if len(ms) == 0 || ms[0].TaskID != task || !ms[0].Strong {
		t.Errorf("want task %d first and strong among sixty tasks that share two words, got %+v", task, ms[:min(2, len(ms))])
	}
}

// TestRowFindsWhatTheIndexFinds holds row.finds against the full-text index, for every
// stored task of the development fixture and every term of its titles and reports: a
// term's weight against a task depends on whether the index counts the task for it.
func TestRowFindsWhatTheIndexFinds(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("eval", "testdata", "dev.json"))
	if err != nil {
		t.Skip(err)
	}
	var f devFixture
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	db := newStore(t)
	rows := map[int64]*row{}
	titles := map[int64]string{}
	asked := map[string]term{}
	note := func(x testTask) {
		for _, text := range append([]string{x.Title}, append(append(append([]string{}, x.Keywords...), x.Labels...), x.Paths...)...) {
			for _, tm := range terms(text) {
				asked[tm.key] = tm
			}
		}
	}
	store := func(x testTask) {
		id := addTask(t, db, x)
		var tags string
		if err := db.QueryRow(`SELECT tags FROM task_search WHERE rowid = ?`, id).Scan(&tags); err != nil {
			t.Fatal(err)
		}
		rows[id], titles[id] = readings(x.Title, tags, nil, nil)[0].row, x.Title
		note(x)
	}
	for _, x := range f.Background {
		store(x)
	}
	for _, p := range append(append([]devPair{}, f.Paraphrases...), f.Unrelated...) {
		// A stored task with the report folded in, so that aliases are among the rows.
		p.Stored.Aliases = []string{p.Report.Title}
		store(p.Stored)
		note(p.Report)
	}
	checked, hidden := 0, 0
	for _, tm := range asked {
		indexed := map[int64]bool{}
		found, err := db.Query(`SELECT rowid FROM task_search WHERE task_search MATCH ?`, "{title tags} : ("+matchTerm(tm)+")")
		if err != nil {
			t.Fatalf("%s: %v", matchTerm(tm), err)
		}
		for found.Next() {
			var id int64
			if err := found.Scan(&id); err != nil {
				t.Fatal(err)
			}
			indexed[id] = true
		}
		found.Close()
		for id, r := range rows {
			checked++
			if r.finds(tm) != indexed[id] {
				t.Errorf("term %q (%s) in %q: finds says %v, the index %v", tm.text, tm.key, titles[id], r.finds(tm), indexed[id])
			}
			if !indexed[id] && readings(titles[id], "", nil, nil)[0].has(tm) {
				hidden++
			}
		}
	}
	t.Logf("%d terms against %d rows; %d times a title mentions a term that the index does not find in its row", len(asked), len(rows), hidden)
	if checked < 100000 || hidden == 0 {
		t.Errorf("too little was checked: %d comparisons, %d mentions the index does not see", checked, hidden)
	}
}
