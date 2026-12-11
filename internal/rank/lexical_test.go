package rank

import (
	"context"
	"database/sql"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// find returns the match for a task, or a zero Match.
func find(ms []Match, id int64) Match {
	for _, m := range ms {
		if m.TaskID == id {
			return m
		}
	}
	return Match{}
}

func ids(ms []Match) []int64 {
	out := []int64{}
	for _, m := range ms {
		out = append(out, m.TaskID)
	}
	return out
}

// TestSpecExample is scenario 2 of the spec: the second report of the same flaky test,
// in different words, must be stopped.
func TestSpecExample(t *testing.T) {
	db := newStore(t)
	id := addTask(t, db, testTask{Title: "Fix flaky login test"})
	ms := duplicates(t, db, Draft{Title: "Login test fails randomly"})
	if len(ms) != 1 || ms[0].TaskID != id || !ms[0].Strong {
		t.Fatalf("want one strong match for task %d, got %+v", id, ms)
	}
	if ms[0].Score < 0.5 || ms[0].Score > 1 {
		t.Errorf("score %v: a strong match scores between one half and one", ms[0].Score)
	}
	if want := []string{"shared words: login, test, randomly~flaky"}; !reflect.DeepEqual(ms[0].Reasons, want) {
		t.Errorf("reasons %q, want %q", ms[0].Reasons, want)
	}

	// The same holds in a store with other work in it, including other login work.
	for _, title := range []string{
		"Login form shows no error message on a wrong password", "Rate-limit login attempts per IP",
		"Flaky: TestCheckoutAppliesCoupon times out on CI", "Add unit tests for billing proration",
		"Upgrade React from 17 to 18", "CSV export times out for accounts with more than 50k rows",
	} {
		addTask(t, db, testTask{Title: title})
	}
	ms = duplicates(t, db, Draft{Title: "Login test fails randomly"})
	if len(ms) == 0 || ms[0].TaskID != id || !ms[0].Strong {
		t.Fatalf("in a fuller store: want task %d first and strong, got %+v", id, ms)
	}
	for _, m := range ms[1:] {
		if m.Strong {
			t.Errorf("task %d is strong too: %v", m.TaskID, m.Reasons)
		}
	}
}

func TestDifferentWorkIsNotStrong(t *testing.T) {
	db := newStore(t)
	for _, title := range []string{
		"ParseDuration panics on empty input",
		"orders table: add a foreign key from customer_id to customers",
		"Add retry with exponential backoff to outbound webhook delivery",
		"Document all environment variables in the README",
		"Admin dashboard: show active users per tenant",
		"Fix flaky login test",
	} {
		addTask(t, db, testTask{Title: title})
	}
	for _, report := range []string{
		"ParseDuration silently accepts negative values",
		"orders table: make customer_id NOT NULL",
		"Add an idempotency key header to outbound webhook deliveries",
		"Fail fast at startup when a required environment variable is missing",
		"Admin dashboard: let support impersonate a user",
		"Flaky signup test: confirmation email assertion races the mailer",
		"Rate-limit login attempts per IP",
	} {
		for _, m := range duplicates(t, db, Draft{Title: report}) {
			if m.Strong {
				t.Errorf("%q was stopped by task %d (%v, score %.2f)", report, m.TaskID, m.Reasons, m.Score)
			}
			if m.Score < 0 || m.Score > 1 {
				t.Errorf("%q: score %v out of range", report, m.Score)
			}
		}
	}
}

// Of two titles that each say something the other does not, the better covered decides:
// a report with a word of its own matches a long title most of which it repeats, and a
// long report a shorter title. A title that is found whole in the other is not matched
// at all, however much of it there is (apart).
func TestTheBetterCoveredTitleDecides(t *testing.T) {
	db := newStore(t)
	long := addTask(t, db, testTask{Title: "api pods restart under load because the liveness probe times out"})
	terse := addTask(t, db, testTask{Title: "Warmup race in the tenant cache on deploy since Tuesday"})
	addTask(t, db, testTask{Title: "Paginate the activity feed with cursors instead of offsets"})

	for report, want := range map[string]bool{
		"liveness probe timeout restarts api pods in staging": true,
		"liveness probe timeout restarts api pods":            false,
	} {
		if m := find(duplicates(t, db, Draft{Title: report}), long); m.Strong != want {
			t.Errorf("%q against a long title: strong = %v, want %v: %+v", report, m.Strong, want, m)
		}
	}
	for report, want := range map[string]bool{
		"Deploys trigger a data race between two tenant cache warmups, seen as corrupted entries in the api pods":       true,
		"Since Tuesday deploys trigger a data race between two tenant cache warmups, seen as corrupted entries in pods": false,
	} {
		if m := find(duplicates(t, db, Draft{Title: report}), terse); m.Strong != want {
			t.Errorf("%q against a shorter title: strong = %v, want %v: %+v", report, m.Strong, want, m)
		}
	}
}

// Titles that are one sentence with one stretch filled in differently name parallel work.
func TestParallelTitlesAreNotStrong(t *testing.T) {
	db := newStore(t)
	french := addTask(t, db, testTask{Title: "Translate the pricing page into French"})
	addTask(t, db, testTask{Title: "Post a Slack message when a production deploy fails"})
	addTask(t, db, testTask{Title: "Flaky TestOrderSync on CI"})
	addTask(t, db, testTask{Title: "Export to CSV ignores the date filter"})
	addTask(t, db, testTask{Title: "Android: photo picker crashes on screen rotation"})
	highlight := addTask(t, db, testTask{Title: "Highlight matching terms in search results"})
	for _, report := range []string{
		"Translate the pricing page into Spanish",
		"Post a Slack message when a new enterprise trial signs up",
		"Flaky TestInventorySync on CI",
		"Export to PDF ignores the date filter",
		"iOS: photo picker crashes on screen rotation",
	} {
		ms := duplicates(t, db, Draft{Title: report})
		if len(ms) == 0 || len(ms[0].Reasons) == 0 {
			t.Errorf("%q: the parallel task is still a candidate, got %+v", report, ms)
		}
		for _, m := range ms {
			if m.Strong || m.Score >= 0.5 {
				t.Errorf("%q was stopped by task %d (%v, score %.2f)", report, m.TaskID, m.Reasons, m.Score)
			}
		}
	}
	// A title in other words is not parallel, and neither are titles that differ in two
	// places or in different places.
	for report, want := range map[string]int64{
		"pricing page: French translation":             french,
		"Search results page should highlight matches": highlight,
	} {
		if m := find(duplicates(t, db, Draft{Title: report}), want); !m.Strong {
			t.Errorf("%q must match task %d, got %+v", report, want, m)
		}
	}
}

// TestOtherWording is a second opinion on the development fixture: two sets of pairs
// written by hand for other kinds of project (mobile, data, command line, shop, game,
// machine learning, browser extension, firmware). In each set the stored tasks make up
// the store; no unrelated report may be stopped, and most paraphrases must be.
//
// The first set was used while the first rules were written. The second was written
// after those were frozen and run once: 12 of 20 paraphrases stopped (none of the five
// that share no wording), no unrelated report stopped. Since titles that differ at one
// place are kept apart also when they differ elsewhere (apart), each set has one
// paraphrase fewer stopped, one that keeps the sentence and changes a word in it
// ("after vocab update" for "when the vocab changes", "Biometric login" for "Face ID
// sign-in"), and the first set no longer has an unrelated report stopped once its store
// holds 34 tasks ("Config parser should support TOML files" by the YAML bug in the same
// parser). The second still has one among 180 tasks or more ("Lobby server should
// reject handshakes from banned players", four words in common with the socket leak in
// the same server). TestStoreSizeDoesNotDecide prints both sets in larger stores with
// -floors.
//
// Since a title that is found whole in another is no longer matched by it (apart), the
// first set has five paraphrases fewer stopped and the second two: all of them a report
// that restates its task and adds a word ("on big guilds" to a query that "takes 9
// seconds", "(Android)" to a crash), or leaves one out.
func TestOtherWording(t *testing.T) {
	for _, set := range []struct {
		name        string
		paraphrases [][2]string
		unrelated   []string
		atLeast     int
	}{{"first", otherParaphrases, otherUnrelated, 14}, {"second", blindParaphrases, blindUnrelated, 9}} {
		db := newStore(t)
		stored := make([]int64, len(set.paraphrases))
		for i, p := range set.paraphrases {
			stored[i] = addTask(t, db, testTask{Title: p[0]})
		}
		hits := 0
		for i, p := range set.paraphrases {
			if find(duplicates(t, db, Draft{Title: p[1]}), stored[i]).Strong {
				hits++
			}
		}
		t.Logf("%s set: %d of %d paraphrases stopped", set.name, hits, len(set.paraphrases))
		if hits < set.atLeast {
			t.Errorf("%s set: only %d of %d paraphrases stopped", set.name, hits, len(set.paraphrases))
		}
		for _, report := range set.unrelated {
			for _, m := range duplicates(t, db, Draft{Title: report}) {
				if m.Strong {
					t.Errorf("%s set: %q was stopped by task %d (%v, score %.2f)", set.name, report, m.TaskID, m.Reasons, m.Score)
				}
			}
		}
	}
}

var otherParaphrases = [][2]string{
	{"Android app crashes when rotating the camera screen", "Crash on camera screen rotation (Android)"},
	{"Nightly ETL job silently drops rows with null timestamps", "ETL nightly run loses rows where the timestamp is NULL"},
	{"Add --dry-run flag to the migrate command", "migrate command needs a dry run option"},
	{"Checkout button is misaligned on small screens", "Mobile: checkout button alignment is off"},
	{"Leaderboard query takes 9 seconds for large guilds", "Slow leaderboard query on big guilds"},
	{"Tokenizer cache is never invalidated after vocab update", "Stale tokenizer cache when the vocab changes"},
	{"Retry failed S3 uploads with backoff", "S3 upload should be retried when it fails"},
	{"Config parser rejects YAML files with tabs", "YAML with tab indentation fails in the config parser"},
	{"Memory leak in the image thumbnailer worker", "Thumbnail worker leaks memory"},
	{"Push notifications arrive twice on iOS", "Duplicate push notifications on iPhone"},
	{"Document the plugin API", "Plugin API has no docs"},
	{"Remove deprecated v2 auth middleware", "Delete the legacy v2 authentication middleware"},
	{"Flaky TestOrderSync on CI", "TestOrderSync fails intermittently in the pipeline"},
	{"Upgrade TensorFlow to 2.16", "Bump tensorflow version to 2.16"},
	{"Search results page is blank when the query has emoji", "Empty search results screen for queries containing emoji"},
	{"Cart total is wrong after removing a coupon", "Removing a coupon leaves an incorrect cart total"},
	{"Rate limit the password reset endpoint", "Password reset route needs throttling"},
	{"Save game is corrupted after a crash during autosave", "Crash while autosaving corrupts the save file"},
	{"Export to CSV ignores the date filter", "CSV export does not respect the selected date range filter"},
	{"Dark theme: code blocks have unreadable contrast", "Code blocks are hard to read in dark mode"},
	{"Kubernetes deployment restarts in a loop after config change", "k8s pods crashloop after updating the config"},
	{"Timezone bug in weekly digest scheduling", "Weekly digest is sent at the wrong hour for non-UTC users"},
	{"Websocket disconnects after 60 seconds of inactivity", "Idle websocket connections drop after one minute"},
	{"Add pagination to the audit log API", "Audit log endpoint returns everything; paginate it"},
}

var otherUnrelated = []string{
	"Android app crashes when opening the gallery screen", "Add --verbose flag to the migrate command",
	"Leaderboard shows wrong rank for tied players", "Encrypt S3 uploads with KMS",
	"Config parser should support TOML files", "Push notifications do not arrive on Android 14",
	"Version the plugin API", "Upgrade PyTorch to 2.3", "Cart badge does not update after adding an item",
	"Password reset emails land in spam", "Export to PDF ignores the date filter",
	"Dark theme: remember the choice across sessions", "Kubernetes deployment needs resource limits",
	"Add filtering by actor to the audit log API", "Thumbnailer worker produces blurry images",
	"Flaky TestInventorySync on CI", "Websocket messages are not compressed",
	"Nightly ETL job should send a summary email", "Search results page should highlight matches",
	"Weekly digest should include top contributors", "Add tracing to the auth middleware",
	"Autosave interval should be configurable", "Tokenizer is slow on long documents",
	"Checkout button stays disabled after fixing a form error",
}

var blindParaphrases = [][2]string{
	{"Add a retry button to the failed payment screen", "Failed payment screen needs a retry button"},
	{"Balance widget shows stale data after pull-to-refresh", "Pull to refresh does not update the balance widget"},
	{"Upgrade Airflow from 2.7 to 2.9", "Bump airflow to 2.9 (currently 2.7)"},
	{"Match history endpoint returns 500 for players with no games", "500 from match history API when a player has zero games"},
	{"Document the model checkpoint format", "Checkpoint format is undocumented"},
	{"Extension popup is blank on Firefox", "Firefox: popup window renders empty"},
	{"Biometric login fails after the app is restored from backup", "Face ID sign-in broken once the app has been restored from a backup"},
	{"Nightly warehouse load duplicates rows when a partition is retried", "Retrying a partition in the nightly load job inserts the same rows twice"},
	{"Lobby server leaks sockets when a player disconnects mid-handshake", "Sockets are never closed if a client drops during the handshake (lobby)"},
	{"Training job runs out of GPU memory on batch size 64", "OOM on the GPU with batch_size=64 during training"},
	{"Options page does not save the blocklist", "Blocklist is lost when the settings page is closed"},
	{"Firmware update times out over BLE on Android 14", "BLE firmware upgrade timeout (Android 14)"},
	{"Search on the docs site ignores code blocks", "Docs search does not index code snippets"},
	{"Transfer confirmation email is sent before the transfer settles", "Confirmation mail goes out while the transfer is still pending"},
	{"Leaderboard cache is not invalidated when a match is voided", "Voided matches still count on the leaderboard until the cache expires"},
	{"Users are asked to log in again every morning", "Refresh token lifetime is 12h; extend it or rotate silently"},
	{"Dashboards show yesterday's numbers until noon", "dbt run finishes after the BI extract starts; reorder the DAG"},
	{"Rubber-banding in ranked matches on EU servers", "Tick rate drops to 20 Hz when the EU shard exceeds 800 players"},
	{"Validation loss is NaN after epoch 3", "Learning rate warmup is skipped when resuming from a checkpoint"},
	{"Extension slows down page load on news sites", "Content script scans the whole DOM on every mutation; debounce it"},
}

var blindUnrelated = []string{
	"Add a contact-support button to the failed payment screen", "Upgrade dbt from 1.6 to 1.8",
	"Match history endpoint should support pagination", "Version the model checkpoint format",
	"Extension popup is too narrow on Edge", "Add biometric confirmation for transfers above the limit",
	"Nightly warehouse load should alert on schema drift", "Lobby server should reject handshakes from banned players",
	"Training job ignores the --seed flag", "Options page: add import and export of the blocklist",
	"Firmware update over Wi-Fi should resume after a disconnect", "Search on the docs site should support filters by version",
	"Transfer confirmation email has the wrong currency format", "Leaderboard cache should be warmed after a deploy",
	"Rotate the signing key for release builds", "Add dark mode to the onboarding carousel",
	"Parquet writer should use zstd compression", "Anti-cheat: flag impossible movement speeds",
	"Add early stopping to the fine-tuning script", "Translate the store listing into Japanese",
}

func TestWhichTasksAreConsidered(t *testing.T) {
	db := newStore(t)
	for i := 0; i < 40; i++ { // other work, so that the words of the title are not in every task
		addTask(t, db, testTask{Title: fmt.Sprintf("Unrelated chore number %d", i)})
	}
	title := "Fix flaky login test"
	open := addTask(t, db, testTask{Title: title})
	active := addTask(t, db, testTask{Title: title, Status: "active"})
	closedLately := addTask(t, db, testTask{Title: title, Status: "done", ClosedAt: testNow.AddDate(0, 0, -3)})
	addTask(t, db, testTask{Title: title, Status: "done", ClosedAt: testNow.AddDate(0, 0, -90)})
	canceledLately := addTask(t, db, testTask{Title: title, Status: "canceled", ClosedAt: testNow.AddDate(0, 0, -1)})
	addTask(t, db, testTask{Title: title, Status: "canceled", ClosedAt: testNow.AddDate(0, 0, -1), DupOf: open})
	self := addTask(t, db, testTask{Title: title})

	d := Draft{Title: "Login test fails randomly", Exclude: self}
	ms := duplicates(t, db, d)
	if want := []int64{open, active, closedLately, canceledLately}; !reflect.DeepEqual(ids(ms), want) {
		t.Fatalf("considered %v, want %v: open, active and recently closed, not old, merged or excluded", ids(ms), want)
	}
	for _, m := range ms {
		if !m.Strong {
			t.Errorf("task %d: %+v", m.TaskID, m)
		}
	}
	// The boundary: closed exactly at closedSince is still in.
	since := testNow.AddDate(0, 0, -3)
	ms, err := Default().Duplicates(context.Background(), db, d, since)
	if err != nil || find(ms, closedLately).TaskID == 0 {
		t.Errorf("closed at closedSince must be considered: %v %v", ids(ms), err)
	}
}

func TestSiblingsAndPathsAreCandidates(t *testing.T) {
	db := newStore(t)
	parent := addTask(t, db, testTask{Title: "Ship the billing rework"})
	sibling := addTask(t, db, testTask{Title: "Proration for downgrades", Parent: parent})
	samePath := addTask(t, db, testTask{Title: "Set a default timeout on the shared HTTP client", Paths: []string{"pkg/httpx/client.go"}})
	addTask(t, db, testTask{Title: "Unrelated chore", Paths: []string{"pkg/other.go"}})
	oldSibling := addTask(t, db, testTask{Title: "Invoice numbering", Parent: parent, Status: "done", ClosedAt: testNow.AddDate(-1, 0, 0)})

	ms := duplicates(t, db, Draft{Title: "Send a User-Agent header", Parent: parent, Paths: []string{"pkg/httpx/client.go"}})
	if want := []int64{sibling, samePath}; !reflect.DeepEqual(ids(ms), want) {
		t.Fatalf("candidates %v, want %v (not %d, closed long ago)", ids(ms), want, oldSibling)
	}
	if m := find(ms, sibling); m.Strong || !reflect.DeepEqual(m.Reasons, []string{"same parent"}) {
		t.Errorf("sibling: %+v", m)
	}
	// The words of a path are not words of the report: the candidate's title says
	// "client" and the report's does not.
	if m := find(ms, samePath); m.Strong || !reflect.DeepEqual(m.Reasons, []string{"same path"}) {
		t.Errorf("same path: %+v", m)
	}
	// What is filed for a directory shares a path with the files below it.
	area := addTask(t, db, testTask{Title: "Backfill created_by", Paths: []string{"migrations/"}})
	ms = duplicates(t, db, Draft{Title: "Add the tenant index", Paths: []string{"migrations/0042_tenant_index.sql"}})
	if m := find(ms, area); !reflect.DeepEqual(m.Reasons, []string{"same path"}) {
		t.Errorf("file below a stored directory: %+v", ms)
	}
	at, below := sharedPaths([]string{"a/b/c.go", "/x/"})
	if want := `["a/b/c.go","a/b/c.go/","a/b","a/b/","a","a/","/x","/x/"]`; at != want {
		t.Errorf("sharedPaths: at = %s, want %s", at, want)
	}
	if want := `["a/b/c.go/","/x/"]`; below != want {
		t.Errorf("sharedPaths: below = %s, want %s", below, want)
	}
	// A shared path makes a candidate, never a strong one on its own: two changes to
	// one file are usually two pieces of work.
	ms = duplicates(t, db, Draft{Title: "Shared HTTP client should send a User-Agent header", Paths: []string{"pkg/httpx/client.go"}})
	if m := find(ms, samePath); m.Strong || len(m.Reasons) != 2 || m.Reasons[1] != "same path" {
		t.Errorf("same file, different change: %+v", m)
	}
}

func TestKeywordsAndAliasesAreSearched(t *testing.T) {
	db := newStore(t)
	merged := addTask(t, db, testTask{Title: "Stabilise the auth suite", Aliases: []string{"Login test fails randomly"}})
	tagged := addTask(t, db, testTask{Title: "Postgres connection pool exhausted during traffic spikes", Keywords: []string{"pgbouncer", "max_connections"}})
	addTask(t, db, testTask{Title: "Compress API responses with gzip"})

	if m := find(duplicates(t, db, Draft{Title: "login test randomly failing"}), merged); !m.Strong {
		t.Errorf("a report that repeats a merged report must match the surviving task: %+v", m)
	}
	ms := duplicates(t, db, Draft{Title: "pgbouncer runs out of connections"})
	if m := find(ms, tagged); m.TaskID == 0 || len(m.Reasons) == 0 || !strings.Contains(m.Reasons[0], "pgbouncer") {
		t.Errorf("a filer's keyword must find the task: %+v", ms)
	}
}

func TestSharedScopeIsNoEvidence(t *testing.T) {
	a := newDoc("orders table: add a foreign key from customer_id to customers", "")
	b := newDoc("orders table: make customer_id NOT NULL", "")
	c := newDoc("Dark mode: chart tooltips are unreadable", "")
	d := newDoc("TestParseConfig failing on windows-latest: path separator", "")
	if got := sharedScope(a, b); got != 2 {
		t.Errorf("orders table: shared scope %d, want 2", got)
	}
	if got := sharedScope(a, c); got != 0 {
		t.Errorf("different scopes: %d", got)
	}
	if len(d.scope) != 0 {
		t.Errorf("more than three words before a colon are a statement, not a scope: %v", d.scope)
	}
	if e := newDoc("orders table:", ""); sharedScope(e, e) != 0 {
		t.Error("a title that is only a scope has nothing else to compare")
	}
	// A weigher that has every term on record as mentioned by none of one task: weight 1.
	one := &weigher{tasks: 1, known: map[string]float64{}}
	for _, d := range []doc{a, b} {
		for _, t := range d.title {
			one.known[t.key] = 0
		}
	}
	if c := (lexical{}).overlap(b, a, sharedScope(a, b), one, 0); c.shared != 2 || c.alone != 1 || len(c.gaps) != 1 || c.gaps[0].before != "=id" ||
		!reflect.DeepEqual(c.words, []string{"customer", "id"}) {
		t.Errorf("overlap past the scope: %+v", c)
	}
	if c := (lexical{}).overlap(b, a, 0, one, 0); c.shared != 4 || c.alone != 1 {
		t.Errorf("overlap with the scope: %+v", c)
	}
}

func TestWeightFollowsRarity(t *testing.T) {
	db := newStore(t)
	for i := 0; i < 50; i++ {
		title := "Tidy the importer"
		if i < 5 {
			title = "Tidy the exporter widget"
		}
		addTask(t, db, testTask{Title: title, Why: "zebra"})
	}
	w := &weigher{ctx: context.Background(), q: db, tasks: 50, known: map[string]float64{}}
	weigh := func(word string) float64 { return w.weight(terms(word)[0]) }
	unseen, why, rare, common := weigh("giraffe"), weigh("zebra"), weigh("exporter"), weigh("importer")
	if unseen != 1 || why != 1 {
		t.Errorf("a word no title or tag has weighs 1, got %v and %v (the why is not counted)", unseen, why)
	}
	if !(rare < unseen && common < rare && common > 0) {
		t.Errorf("weights must fall with frequency: unseen %v, 5 of 50 %v, 45 of 50 %v", unseen, rare, common)
	}
	if w.err != nil {
		t.Fatal(w.err)
	}
}

// The commonest terms of a report cannot make a strong match alone, so the search asks
// for one of the others; the result must not change, only the work.
func TestSearchSkipsCommonTerms(t *testing.T) {
	db := newStore(t)
	for i := 0; i < 300; i++ {
		addTask(t, db, testTask{Title: "Add test for module"})
	}
	want := addTask(t, db, testTask{Title: "Add test for the zebra exporter module"})
	w := &weigher{ctx: context.Background(), q: db, tasks: 301, known: map[string]float64{}}
	query := w.searchQuery(newDoc("zebra exporter module test", ""), strongMargin)
	if !strings.Contains(query, " AND ") || strings.Count(query, `"module"`) != 1 {
		t.Errorf("common terms must only rank, not select: %s", query)
	}
	// In a small store nothing is common enough to set aside.
	few := newStore(t)
	related := addTask(t, few, testTask{Title: "Fix flaky login test"})
	ms := duplicates(t, few, Draft{Title: "login test for the new zebra exporter module and its importer"})
	if m := find(ms, related); m.TaskID == 0 || m.Strong {
		t.Errorf("a task that shares two words is a candidate, not a strong one: %+v", ms)
	}
	ms = duplicates(t, db, Draft{Title: "zebra exporter module test"})
	if len(ms) == 0 || ms[0].TaskID != want || !ms[0].Strong {
		t.Errorf("want task %d first and strong, got %+v", want, ms)
	}
	if ms = duplicates(t, db, Draft{Title: "module test"}); len(ms) != resultLimit {
		t.Errorf("a report of common words alone still lists candidates: %d", len(ms))
	}
	for _, m := range ms {
		if m.Strong {
			t.Errorf("two words that 300 tasks share must not stop a report: %+v", m)
		}
	}
}

func TestOddInput(t *testing.T) {
	db := newStore(t)
	ctx := context.Background()
	if ms, err := Default().Duplicates(ctx, db, Draft{Title: "anything"}, testNow); err != nil || len(ms) != 0 {
		t.Errorf("empty store: %v %v", ms, err)
	}
	addTask(t, db, testTask{Title: `Quote "this" AND (that) OR NOT * NEAR/2 ^col: -x {y}`})
	addTask(t, db, testTask{Title: "Fix flaky login test", Aliases: []string{`"`, "", `a"b ^c*`, "日本語", "login\x00test"}})
	for _, title := range []string{
		"", "   ", "the of and", `"`, `"unbalanced`, `AND OR NOT`, `col:value`, `{title} : x`, `a* b^2 (c) -d`,
		`NEAR(login test, 5)`, "日本語のタイトル", "login\x00test", strings.Repeat("login test ", 200),
	} {
		if _, err := Default().Duplicates(ctx, db, Draft{Title: title, Keywords: []string{title}, Paths: []string{title}}, testNow); err != nil {
			t.Errorf("Duplicates(%q): %v", title, err)
		}
		if _, err := Default().Lessons(ctx, db, Draft{Title: title, Why: title, Labels: []string{title}}, 3); err != nil {
			t.Errorf("Lessons(%q): %v", title, err)
		}
	}
	first := duplicates(t, db, Draft{Title: "Quote that login test"})
	for i := 0; i < 5; i++ {
		if again := duplicates(t, db, Draft{Title: "Quote that login test"}); !reflect.DeepEqual(first, again) {
			t.Fatalf("not deterministic:\n%+v\n%+v", first, again)
		}
	}
}

func addLesson(t testing.TB, db *sql.DB, body string, keywords, labels, paths []string) int64 {
	t.Helper()
	res, err := db.Exec(`INSERT INTO note(kind, body, lesson_kind, actor, actor_kind, created_at)
		VALUES('lesson', ?, 'gotcha', 'test', 'agent', ?)`, body, testNow.Unix())
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	for kind, vals := range map[string][]string{"keyword": keywords, "label": labels, "path": paths} {
		for _, v := range vals {
			if _, err := db.Exec(`INSERT INTO note_tag(note_id, kind, value) VALUES(?, ?, ?)`, id, kind, v); err != nil {
				t.Fatal(err)
			}
		}
	}
	tags := strings.Join(append(append(append([]string{}, keywords...), labels...), paths...), " ")
	if _, err := db.Exec(`INSERT INTO lesson_search(rowid, body, tags) VALUES(?, ?, ?)`, id, body, tags); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestLessons(t *testing.T) {
	db := newStore(t)
	ctx := context.Background()
	lessons := func(d Draft, limit int) []int64 {
		t.Helper()
		got, err := Default().Lessons(ctx, db, d, limit)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := lessons(Draft{Title: "Login test fails randomly"}, 3); len(got) != 0 {
		t.Errorf("no lessons stored: %v", got)
	}
	text := addLesson(t, db, "Flaky tests here are almost always the shared clock; inject a fake one", []string{"intermittent"}, nil, nil)
	path := addLesson(t, db, "The session store must be closed before the pool", nil, nil, []string{"internal/auth/session.go"})
	both := addLesson(t, db, "Login needs the PKCE verifier", nil, []string{"auth"}, []string{"internal/auth/session.go"})
	other := addLesson(t, db, "Prefer table-driven tests for parsers", nil, []string{"parser"}, nil)
	old := addLesson(t, db, "Login test is flaky: rerun it", nil, []string{"auth"}, []string{"internal/auth/session.go"})
	newer := addLesson(t, db, "Unrelated note about CSV exports", nil, nil, nil)
	if _, err := db.Exec(`UPDATE note SET superseded_by = ? WHERE id = ?`, newer, old); err != nil {
		t.Fatal(err)
	}
	// A note that is not a lesson never comes back, whatever it says.
	task := addTask(t, db, testTask{Title: "Fix flaky login test"})
	if _, err := db.Exec(`INSERT INTO note(task_id, kind, body, actor, actor_kind, created_at)
		VALUES(?, 'progress', 'login test still flaky', 'test', 'agent', 1)`, task); err != nil {
		t.Fatal(err)
	}

	d := Draft{Title: "Login test fails randomly", Labels: []string{"auth"}, Paths: []string{"internal/auth/session.go"}}
	if got, want := lessons(d, 10), []int64{both, path, text, other}; !reflect.DeepEqual(got, want) {
		t.Errorf("lessons %v, want %v: two shared tags, one shared tag, then text overlap, best first", got, want)
	}
	if got, want := lessons(d, 2), []int64{both, path}; !reflect.DeepEqual(got, want) {
		t.Errorf("limit 2: %v, want %v", got, want)
	}
	if got := lessons(d, 0); len(got) != 0 {
		t.Errorf("limit 0: %v", got)
	}
	// Synonyms reach lessons too: "sporadic" is the filer's "intermittent".
	if got, want := lessons(Draft{Title: "Sporadic failure in the importer"}, 3), []int64{text}; !reflect.DeepEqual(got, want) {
		t.Errorf("by keyword synonym: %v, want %v", got, want)
	}
	if got, want := lessons(Draft{Paths: []string{"internal/auth/session.go"}}, 3), []int64{both, path}; !reflect.DeepEqual(got, want) {
		t.Errorf("by path alone: %v, want %v", got, want)
	}
	area := addLesson(t, db, "Everything under auth needs the audit hook", nil, nil, []string{"internal/auth"})
	if got, want := lessons(Draft{Paths: []string{"internal/auth/token.go"}}, 3), []int64{area}; !reflect.DeepEqual(got, want) {
		t.Errorf("a lesson for a directory bears on the files below it: %v, want %v", got, want)
	}
}
