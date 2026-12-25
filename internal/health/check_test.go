package health

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/rank"
)

var testNow = time.Date(2026, 12, 14, 9, 30, 0, 0, time.UTC)

func ago(days int) time.Time { return testNow.AddDate(0, 0, -days) }

// good is an item with nothing wrong with it: a body, a criterion and a fresh date.
func good(id, title string) Item {
	return Item{
		ID: id, Title: title, Status: Open, Created: ago(3),
		Body:     "The nightly export job writes an empty file when the source table has no new rows since the last run.",
		Criteria: []string{"an export with no new rows writes a header line and exits 0"},
	}
}

func check(t *testing.T, items ...Item) *Report {
	t.Helper()
	rep, err := Check(context.Background(), &Backlog{Store: "test", Path: "here", Items: items}, Options{Now: testNow})
	if err != nil {
		t.Fatal(err)
	}
	return rep
}

// ranked is check with the pairs of the ranker, which corpus/ measures, and the ones it would name.
func ranked(t *testing.T, items ...Item) (*Report, []string) {
	t.Helper()
	rep, err := Check(context.Background(), &Backlog{Items: items}, Options{Now: testNow, Ranker: rank.Default()})
	if err != nil {
		t.Fatal(err)
	}
	var named []string
	for _, c := range rep.Candidates {
		if c.Reported() {
			named = append(named, c.A+"~"+c.B)
		}
	}
	return rep, named
}

func kind(rep *Report, k string) KindResult {
	for _, r := range rep.Kinds {
		if r.Kind == k {
			return r
		}
	}
	return KindResult{}
}

func ids(rep *Report, k string) []string {
	var out []string
	for _, f := range rep.Findings {
		if f.Kind == k {
			out = append(out, strings.Join(f.IDs, "~"))
		}
	}
	return out
}

func TestCleanBacklogScoresFull(t *testing.T) {
	rep := check(t, good("task-1", "Export job writes an empty file"), good("task-2", "Rotate the signing key for webhooks"))
	if rep.Score != 100 || len(rep.Findings) != 0 || len(rep.Top) != 0 {
		t.Fatalf("score %d, findings %v", rep.Score, rep.Findings)
	}
	if rep.Items != 2 || rep.Open != 2 {
		t.Fatalf("items %d open %d", rep.Items, rep.Open)
	}
}

func TestNothingOpenScoresFull(t *testing.T) {
	done := good("task-1", "Export job writes an empty file")
	done.Status, done.Criteria, done.Body = Done, nil, ""
	if rep := check(t, done); rep.Score != 100 || rep.Open != 0 || len(rep.Findings) != 0 {
		t.Fatalf("%+v", rep)
	}
	if rep := check(t); rep.Score != 100 {
		t.Fatalf("empty backlog scores %d", rep.Score)
	}
}

func TestNoCriteria(t *testing.T) {
	bare := good("task-1", "Export job writes an empty file")
	bare.Criteria = nil
	parent := good("task-2", "Move the billing pages to the new layout")
	parent.Criteria = nil
	child := good("task-3", "Move the invoice page to the new layout")
	child.Parent = "task-2"
	closedParent := good("task-4", "Tidy the fixtures of the importer")
	closedParent.Criteria = nil
	closedChild := good("task-5", "Delete the unused fixture files")
	closedChild.Parent, closedChild.Status = "task-4", Done
	finished := good("task-6", "Drop the legacy flag")
	finished.Criteria, finished.Status = nil, Done

	rep := check(t, bare, parent, child, closedParent, closedChild, finished)
	// task-2 has an open child and is its children's sum; task-4's only child is done,
	// so it stands alone again; task-6 is done and nobody's concern.
	if got, want := ids(rep, KindNoCriteria), []string{"task-1", "task-4"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("no criteria: got %v, want %v", got, want)
	}
}

// Issue 192. A clear title needs no text beside it, whatever the language, and many words can say
// nothing. The examples are made up after open issues of many projects, on which the rule was
// measured: docs/decisions/2026-12-25-a-clear-title-is-not-vague.md.
func TestTelling(t *testing.T) {
	for _, tt := range []struct {
		title, body string
		vague       bool
	}{
		{"Order mails end up in spam at GMX", "No SPF record is set.", false},
		{"Save the orders of a month as CSV", "", false},
		{"Ajouter l'export CSV", "", false},
		{"Регистрация без письма с кодом", "", false},
		{"Suche nach Straße findet nichts", "", false},
		{"パスワードを忘れた時の対応を追加", "", false},
		{"登录页面在手机上无法滚动", "", false},
		{"검색 결과를 날짜순으로 정렬", "", false},
		{"Fix the thing with the footer", "", true},
		{"Fix the thing with the footer", "Please fix the thing with the footer.", true},
		{"Some other stuff", "to do here", true},
		{"Update README", "", true},
		{"修复", "", true},
		{"TODO", "- [ ] ...", true},
		{"Check mail", "Codes for a discount can be used after they expired.", false},
	} {
		if got := telling(tt.title, tt.body) < VagueWords; got != tt.vague {
			t.Errorf("%q, %q: vague is %v, with %d telling words", tt.title, tt.body, got, telling(tt.title, tt.body))
		}
	}
}

func TestVague(t *testing.T) {
	titleOnly := Item{ID: "task-1", Title: "Fix login", Status: Open, Created: ago(1)}
	short := Item{ID: "task-2", Title: "Fix the importer thing", Status: Active, Created: ago(1), Body: "It is broken."}
	byCriteria := Item{ID: "task-3", Title: "Importer skips rows", Status: Open, Created: ago(1),
		Criteria: []string{"a file with a blank line in the middle imports every row after it"}}
	markup := Item{ID: "task-4", Title: "Clean up", Status: Open, Created: ago(1), Body: "## --- ***\n\n- [ ]"}
	closed := Item{ID: "task-5", Title: "Old", Status: Canceled, Created: ago(1)}

	rep := check(t, titleOnly, short, byCriteria, markup, closed)
	if got, want := ids(rep, KindVague), []string{"task-1", "task-2", "task-4"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("vague: got %v, want %v", got, want)
	}
	for _, f := range rep.Findings {
		if f.Kind == KindVague && f.IDs[0] == "task-1" && f.Reason != "a short title and nothing else" {
			t.Fatalf("reason of a bare title: %q", f.Reason)
		}
	}
}

func TestUntouchedAndStalled(t *testing.T) {
	mk := func(id string, st Status, created, updated int) Item {
		it := good(id, "Item "+id+" about the export job")
		it.Status, it.Created = st, ago(created)
		if updated >= 0 {
			it.Updated = ago(updated)
		}
		return it
	}
	rep := check(t,
		mk("a-1", Open, 29, -1),    // one day short
		mk("a-2", Open, 30, -1),    // exactly thirty days
		mk("a-3", Open, 200, 5),    // old, but touched last week
		mk("a-4", Active, 13, -1),  // in progress, one day short
		mk("a-5", Active, 90, 14),  // in progress, exactly fourteen days
		mk("a-6", Active, 400, 60), // in progress and long forgotten
		mk("a-7", Done, 400, 300),  // closed: not a finding
		mk("a-8", Open, 364, -1),   // one day short of a year
		mk("a-9", Open, 365, -1),   // exactly a year
		mk("a-10", Open, 1095, -1), // three years: listed first
	)
	if got, want := ids(rep, KindUntouched), []string{"a-10~a-9"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("untouched: got %v, want %v", got, want)
	}
	if k := kind(rep, KindUntouched); k.Findings != 1 || k.Affected != 2 {
		t.Fatalf("one finding for two items: %+v", k)
	}
	steps := map[string]int{}
	for _, s := range rep.Ages.Steps {
		steps[s.Step] = s.Items
	}
	if want := map[string]int{"under a month": 2, "a month to a year": 2, "one to three years": 1, "over three years": 1}; !reflect.DeepEqual(steps, want) {
		t.Fatalf("steps: %v, want %v", steps, want)
	}
	var oldest []string
	for _, o := range rep.Ages.Oldest {
		oldest = append(oldest, o.ID)
	}
	if want := []string{"a-10", "a-9", "a-8", "a-2"}; !reflect.DeepEqual(oldest, want) {
		t.Fatalf("to begin with: %v, want %v, and none from the last month", oldest, want)
	}
	if got, want := ids(rep, KindStalled), []string{"a-6", "a-5"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("stalled: got %v, want %v", got, want)
	}
}

// Issue 269: in lists of public projects 95% of the tasks were unchanged for 30 days, and each was a
// finding. However many are old, one finding names a few to begin with.
func TestAListOfOldTasksIsNotListed(t *testing.T) {
	var items []Item
	for i := range 300 {
		it := good(fmt.Sprintf("a-%d", i+1), fmt.Sprintf("Chore %d", i+1))
		it.Created = ago(20 + 7*i)
		items = append(items, it)
	}
	rep := check(t, items...)
	if got, want := ids(rep, KindUntouched), []string{"a-300~a-299~a-298~a-297~a-296"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if k := kind(rep, KindUntouched); k.Affected != 250 {
		t.Fatalf("the score counts all of them: %+v", k)
	}
	if want := "250 unchanged for over a year, 146 of them for over three"; rep.Findings[0].Reason != want {
		t.Fatalf("reason %q, want %q", rep.Findings[0].Reason, want)
	}
}

func TestAgesCountCalendarDaysNotHours(t *testing.T) {
	it := good("a-1", "Export job writes an empty file")
	it.Created = time.Date(2025, 12, 14, 23, 59, 0, 0, time.UTC) // a year back by the calendar
	for _, hour := range []int{0, 12, 23} {
		now := time.Date(2026, 12, 14, hour, 0, 0, 0, time.UTC)
		rep, err := Check(context.Background(), &Backlog{Items: []Item{it}}, Options{Now: now})
		if err != nil {
			t.Fatal(err)
		}
		if len(ids(rep, KindUntouched)) != 1 {
			t.Fatalf("at %02d:00 the item is not untouched", hour)
		}
	}
}

func TestNoDatesMeansNotChecked(t *testing.T) {
	a, b := good("task-1", "Export job writes an empty file"), good("task-2", "Rotate the signing key")
	a.Created, b.Created = time.Time{}, time.Time{}
	a.Criteria = nil
	rep := check(t, a, b)
	if kind(rep, KindUntouched).Checked || kind(rep, KindStalled).Checked {
		t.Fatal("untouched and stalled count as checked without a single date")
	}
	if len(rep.Notes) != 1 {
		t.Fatalf("notes: %v", rep.Notes)
	}
	// Half the open items lack criteria: all 25 points of 70 that could be checked.
	if want := 64; rep.Score != want {
		t.Fatalf("score %d, want %d", rep.Score, want)
	}
}

func TestBrokenLinks(t *testing.T) {
	mk := func(id string, st Status) Item {
		it := good(id, "Item "+id+" of the export work")
		it.Status = st
		return it
	}
	gone, canceled, done, live := "task-99", mk("task-1", Canceled), mk("task-2", Done), mk("task-3", Open)
	draft := mk("draft-1", Open)
	draft.Shelved = true

	childOfGone := mk("task-10", Open)
	childOfGone.Parent = gone
	childOfCanceled := mk("task-11", Active)
	childOfCanceled.Parent = "task-1"
	childOfDone := mk("task-12", Open)
	childOfDone.Parent = "task-2"
	childOfLive := mk("task-13", Open)
	childOfLive.Parent = "task-3"
	needsGone := mk("task-14", Open)
	needsGone.DependsOn = []string{gone, "task-3"}
	needsCanceled := mk("task-15", Open)
	needsCanceled.DependsOn = []string{"task-1"}
	needsDone := mk("task-16", Open) // a dependency that is done is a dependency met
	needsDone.DependsOn = []string{"task-2"}
	needsDraft := mk("task-17", Open) // a draft is there to wait for
	needsDraft.DependsOn = []string{"draft-1"}
	closedChild := mk("task-18", Done) // closed items are not checked
	closedChild.Parent = gone

	rep := check(t, canceled, done, live, draft, childOfGone, childOfCanceled, childOfDone, childOfLive,
		needsGone, needsCanceled, needsDone, needsDraft, closedChild)
	want := []string{"task-10", "task-11", "task-12", "task-14", "task-15"}
	if got := ids(rep, KindBrokenLink); !reflect.DeepEqual(got, want) {
		t.Fatalf("broken links: got %v, want %v", got, want)
	}
	if rep.Items != 12 {
		t.Fatalf("a draft counts as an item: %d", rep.Items)
	}
}

func TestPriorityPileUp(t *testing.T) {
	build := func(top, rest, unset int) []Item {
		var items []Item
		add := func(n, p int) {
			for range n {
				it := good(fmt.Sprintf("task-%d", len(items)+1), fmt.Sprintf("Unrelated chore number %d", len(items)+1))
				it.Title = []string{"Rotate keys", "Export header", "Trim logs", "Bump parser", "Cache avatars", "Paginate audit",
					"Retry webhooks", "Split fixtures", "Index invoices", "Rename flags", "Lint migrations", "Mute alerts",
					"Shard queue", "Sign builds", "Pin toolchain", "Fold configs"}[len(items)%16] + fmt.Sprintf(" %c", 'a'+len(items))
				it.Priority = p
				items = append(items, it)
			}
		}
		add(top, 1)
		add(rest, 2)
		add(unset, 0)
		return items
	}
	if rep := check(t, build(3, 7, 4)...); len(ids(rep, KindPileUp)) != 0 {
		t.Fatal("three of ten at the top is under a third")
	}
	if rep := check(t, build(9, 0, 5)...); len(ids(rep, KindPileUp)) != 0 {
		t.Fatal("nine prioritized items are too few to judge")
	}
	rep := check(t, build(6, 6, 3)...)
	k := kind(rep, KindPileUp)
	// Six of twelve at the top; a third, four, may be: two are over. Fifteen are open.
	if k.Findings != 1 || k.Affected != 2 {
		t.Fatalf("pile-up: %+v", k)
	}
	if want := 5 * (2.0 / 15) / 0.5; k.Lost < want-1e-9 || k.Lost > want+1e-9 {
		t.Fatalf("lost %v, want %v", k.Lost, want)
	}
}

func TestLikelyDuplicates(t *testing.T) {
	// Enough unrelated items for word weights to mean something, and one pair that
	// says the same thing twice.
	var items []Item
	for i, title := range backgroundTitles {
		items = append(items, good(fmt.Sprintf("task-%d", i+1), title))
	}
	a := good("task-40", "Fix the flaky login test on CI")
	b := good("task-41", "Fix the flaky login test on CI")
	closed := good("task-42", "Fix the flaky login test on CI")
	closed.Status = Done
	parent := good("task-43", "Speed up the search results page")
	child := good("task-44", "Speed up the search results page")
	child.Parent = "task-43"
	items = append(items, a, b, closed, parent, child)

	rep, got := ranked(t, items...)
	if want := []string{"task-40~task-41"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("likely duplicates: got %v, want %v (candidates %+v)", got, want, rep.Candidates)
	}
	if rep = check(t, items...); rep.Candidates != nil || kind(rep, KindSameTitle).Affected != 2 {
		t.Fatalf("a check of its own asks no ranker, and one title twice touches two items: %+v", rep)
	}
	rep, _ = ranked(t, items...)
	for _, c := range rep.Candidates {
		if c.A == "task-42" || c.B == "task-42" {
			t.Fatalf("a closed item is a candidate: %+v", c)
		}
		if c.A == "task-43" && c.B == "task-44" {
			t.Fatalf("an item and its parent are a candidate: %+v", c)
		}
	}
}

// backgroundTitles are unrelated tasks, enough of them that the ranker weighs words as
// it does in a backlog of real size.
var backgroundTitles = []string{
	"Rotate the signing key for outgoing webhooks", "Paginate the audit log endpoint", "Cache avatars at the edge",
	"Trim debug logging in the importer", "Pin the toolchain version in CI", "Index invoices by customer",
	"Retry failed webhook deliveries with backoff", "Split the fixture files by feature", "Mute alerts during deploys",
	"Sign release builds", "Rename the legacy feature flags", "Shard the job queue by tenant",
	"Add a dark theme to the settings page", "Document the backup restore drill", "Upgrade the PDF renderer",
	"Remove the unused admin export", "Throttle password reset mails", "Show the plan name on invoices",
	"Translate the onboarding mails to German", "Archive projects after a year of silence", "Compress uploaded images",
	"Warn before deleting a workspace", "Batch the nightly usage report", "Expire sessions after thirty days",
	"Validate IBAN numbers in the payout form", "Sort the member list by last seen",
}

// Tasks cut from one template are alike in pairs, every one to every other. They are a
// series, not duplicates: found on the first run over real backlogs, where one series of
// 65 cleanup tasks was most of what the check reported.
func TestASeriesIsNotAPairOfDuplicates(t *testing.T) {
	var items []Item
	for i, title := range backgroundTitles {
		items = append(items, good(fmt.Sprintf("task-%d", i+1), title))
	}
	// A pair filed twice, and four tasks with one title: the pair is a finding.
	items = append(items, good("task-40", "Fix the flaky login test on CI"), good("task-41", "Fix the flaky login test on CI"))
	for i := range 4 {
		items = append(items, good(fmt.Sprintf("task-%d", 50+i), "Clean formatter debt in the billing module"))
	}
	rep, got := ranked(t, items...)
	if want := []string{"task-40~task-41"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("likely duplicates: got %v, want %v", got, want)
	}
	series := 0
	for _, c := range rep.Candidates {
		if c.Series {
			series++
			if !c.Strong || c.Reported() {
				t.Fatalf("a series pair that is not strong, or is reported: %+v", c)
			}
		}
	}
	if series != 6 {
		t.Fatalf("%d pairs marked as a series, want the 6 among four tasks", series)
	}
}

func TestSameInputSameOutput(t *testing.T) {
	var items []Item
	for i := range 40 {
		it := good(fmt.Sprintf("task-%d", i+1), fmt.Sprintf("Fix the flaky %s test", []string{"login", "export", "billing", "search"}[i%4]))
		it.Created = ago(i * 3)
		if i%5 == 0 {
			it.Criteria = nil
		}
		if i%7 == 0 {
			it.Body = ""
		}
		it.Priority = 1 + i%3
		items = append(items, it)
	}
	first, _ := json.Marshal(check(t, items...))
	// The same items in another order are the same backlog.
	for i, j := 0, len(items)-1; i < j; i, j = i+1, j-1 {
		items[i], items[j] = items[j], items[i]
	}
	for range 3 {
		again, _ := json.Marshal(check(t, items...))
		if string(again) != string(first) {
			t.Fatalf("two runs differ:\n%s\n%s", first, again)
		}
	}
}

func TestScoreIsARateNotACount(t *testing.T) {
	build := func(n int) []Item {
		var items []Item
		for i := range n {
			it := good(fmt.Sprintf("task-%d", i+1), fmt.Sprintf("Chore %d", i+1))
			it.Title = fmt.Sprintf("%s %d", []string{"Rotate", "Paginate", "Cache", "Trim", "Pin", "Index", "Retry", "Split"}[i%8], i)
			if i%4 == 0 {
				it.Criteria = nil
			}
			items = append(items, it)
		}
		return items
	}
	small, large := check(t, build(20)...), check(t, build(400)...)
	if small.Score != large.Score {
		t.Fatalf("a quarter without criteria scores %d in 20 items and %d in 400", small.Score, large.Score)
	}
	// A quarter of the items, half of the rate that costs all 25 points: 12.5 lost, and the half rounds up.
	if small.Score != 88 {
		t.Fatalf("score %d, want 88", small.Score)
	}
}

func TestEveryPointLostTracesToAKind(t *testing.T) {
	var items []Item
	for i := range 30 {
		it := good(fmt.Sprintf("task-%d", i+1), fmt.Sprintf("%s item %d", []string{"Rotate", "Paginate", "Cache"}[i%3], i))
		if i < 10 {
			it.Criteria, it.Body = nil, ""
		}
		if i >= 20 {
			it.Created = ago(90)
		}
		items = append(items, it)
	}
	rep := check(t, items...)
	var lost, weights float64
	for _, k := range rep.Kinds {
		if want := float64(k.Weight) * min(1, k.Rate/k.FullAt); k.Lost != want {
			t.Fatalf("%s: lost %v, the formula gives %v", k.Kind, k.Lost, want)
		}
		lost += k.Lost
		weights += float64(k.Weight)
	}
	if weights != 100 {
		t.Fatalf("the weights add up to %v", weights)
	}
	if want := int(100 - lost + 0.5); rep.Score != want {
		t.Fatalf("score %d, the sum of losses gives %d", rep.Score, want)
	}
}

func TestTopShowsWhatCostsMostAndMoreThanOneKind(t *testing.T) {
	var items []Item
	for i := range 12 {
		it := good(fmt.Sprintf("task-%d", i+1), fmt.Sprintf("%s item %d", []string{"Rotate", "Paginate", "Cache"}[i%3], i))
		it.Criteria = nil // every item: the kind that costs most here
		if i < 2 {
			it.Status, it.Created = Active, ago(100+i)
		}
		items = append(items, it)
	}
	rep := check(t, items...)
	if len(rep.Top) != TopLimit {
		t.Fatalf("top has %d findings", len(rep.Top))
	}
	var kinds []string
	for _, f := range rep.Top {
		kinds = append(kinds, f.Kind)
	}
	want := []string{KindNoCriteria, KindStalled, KindNoCriteria, KindStalled, KindNoCriteria}
	if !reflect.DeepEqual(kinds, want) {
		t.Fatalf("top kinds %v, want %v", kinds, want)
	}
	if rep.Top[1].IDs[0] != "task-2" {
		t.Fatalf("the longest stalled comes first: %v", rep.Top[1])
	}
}

func TestSecondItemWithAnIDIsSkipped(t *testing.T) {
	rep := check(t, good("task-1", "Export job writes an empty file"), good("task-1", "Rotate the signing key"))
	if rep.Items != 1 || len(rep.Skipped) != 1 {
		t.Fatalf("items %d, skipped %v", rep.Items, rep.Skipped)
	}
}

func TestLessID(t *testing.T) {
	in := []string{"task-9", "task-10", "task-10.1", "task-10.10", "task-10.2", "TASK-11", "T-2", "bd-a3f", "bd-a3f.1"}
	for i, a := range in {
		for j, b := range in {
			less := LessID(a, b)
			if less && LessID(b, a) {
				t.Fatalf("%s and %s are each before the other", a, b)
			}
			if i == j && less {
				t.Fatalf("%s is before itself", a)
			}
		}
	}
	for _, p := range [][2]string{{"task-9", "task-10"}, {"task-10", "task-10.1"}, {"task-10.2", "task-10.10"}, {"task-10.10", "TASK-11"}, {"bd-a3f", "bd-a3f.1"}} {
		if !LessID(p[0], p[1]) {
			t.Fatalf("%s is not before %s", p[0], p[1])
		}
	}
}

func TestWords(t *testing.T) {
	for text, want := range map[string]int{"": 0, "  ": 0, "It is broken.": 3, "## --- ***": 0, "re-run 2 tests": 4, "naïve café": 2} {
		if got := Words(text); got != want {
			t.Errorf("Words(%q) = %d, want %d", text, got, want)
		}
	}
}

func TestExplainNamesEveryKindAndWeight(t *testing.T) {
	text := Explain()
	for _, k := range formula {
		if !strings.Contains(text, k.Kind) || !strings.Contains(text, fmt.Sprint(k.Weight)) {
			t.Errorf("the explanation leaves out %s or its weight", k.Kind)
		}
	}
	for _, line := range strings.Split(text, "\n") {
		if len([]rune(line)) > 80 {
			t.Errorf("wider than 80 columns: %q", line)
		}
	}
}

// One title filed twice is a pair even when both copies are alike to a third task:
// found on the held-out side of the benchmark, where the pair rule had dropped the one
// duplicate whose two copies each resembled another task. One title on three open
// items is a family again.
func TestOneTitleTwiceIsAPairInsideASeries(t *testing.T) {
	var items []Item
	for i, title := range backgroundTitles {
		items = append(items, good(fmt.Sprintf("task-%d", i+1), title))
	}
	items = append(items,
		good("task-40", "Fix the flaky login test on CI"), good("task-41", "fix the flaky login test, on CI!"),
		good("task-42", "Fix the flaky login test on CI for Windows"))
	rep, got := ranked(t, items...)
	if want := []string{"task-40~task-41"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("likely duplicates: got %v, want %v", got, want)
	}
	series := 0
	for _, c := range rep.Candidates {
		if c.Series {
			series++
		}
	}
	if series != 2 {
		t.Fatalf("%d pairs marked as a series, want the 2 with the third task: %+v", series, rep.Candidates)
	}

	items = append(items, good("task-43", "Fix the flaky login test on CI"))
	if _, got := ranked(t, items...); len(got) != 0 {
		t.Fatalf("one title on three open items is reported: %v", got)
	}
}
