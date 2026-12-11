package rank

import (
	"context"
	"database/sql"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// The tests in this file hold the duplicate check to the cases two independent readers
// found it wrong in. Most are about a wrong stop: a strong match makes `add` create
// nothing and ask about work that is not related, which costs more than a duplicate
// that slips through. The pairs were written for these tests; none is a pair of the eval
// fixtures, and no rule asked for here names one.

// against stores one task among n-1 tasks of another vocabulary and returns what the
// ranker says about that task for the report (a zero Match when it is no candidate).
func against(t *testing.T, r Ranker, n int, stored testTask, report Draft) Match {
	t.Helper()
	db := newStore(t)
	defer db.Close()
	unrelatedTasks(t, db, n-1)
	id := addTask(t, db, stored)
	ms, err := r.Duplicates(context.Background(), db, report, testNow.AddDate(0, 0, -30))
	if err != nil {
		t.Fatal(err)
	}
	return find(ms, id)
}

// storeSizes are the stores each pair is tried in: the task alone, where the store is
// weighed as a larger one (smallStore), and among enough other tasks that it is not.
var storeSizes = []int{1, 200}

// notStopped fails for every pair whose report is stopped by its stored title, in a
// store of each size.
func notStopped(t *testing.T, pairs [][2]string) {
	t.Helper()
	for _, n := range storeSizes {
		for _, p := range pairs {
			if m := against(t, Default(), n, testTask{Title: p[0]}, Draft{Title: p[1]}); m.Strong {
				t.Errorf("store of %d: %q is stopped by %q (score %.3f, %q)", n, p[1], p[0], m.Score, m.Reasons)
			}
		}
	}
}

// stoppedBy fails for every pair whose report is not stopped by its stored title.
func stoppedBy(t *testing.T, pairs [][2]string) {
	t.Helper()
	for _, n := range storeSizes {
		for _, p := range pairs {
			if m := against(t, Default(), n, testTask{Title: p[0]}, Draft{Title: p[1]}); !m.Strong {
				t.Errorf("store of %d: %q is not stopped by %q (score %.3f, %q)", n, p[1], p[0], m.Score, m.Reasons)
			}
		}
	}
}

// The spec's own pair is stopped in a store that holds nothing else, in a crowd, and
// among the tasks of the development fixture; so is a title filed twice.
func TestSpecPairInAnyStore(t *testing.T) {
	const stored, report = "Fix flaky login test", "Login test fails randomly"
	for _, n := range []int{1, 2, 3, 10, 40, 200, 1000} {
		if m := against(t, Default(), n, testTask{Title: stored}, Draft{Title: report}); !m.Strong {
			t.Errorf("store of %d: %q is not stopped by %q: %+v", n, report, stored, m)
		}
		if m := against(t, Default(), n, testTask{Title: stored}, Draft{Title: stored}); !m.Strong || m.Score != 1 {
			t.Errorf("store of %d: %q filed twice: %+v", n, stored, m)
		}
	}
	db := newStore(t)
	for _, x := range devTasks(t) {
		if x.Title != stored {
			addTask(t, db, x)
		}
	}
	id := addTask(t, db, testTask{Title: stored})
	for _, title := range []string{report, stored} {
		if m := find(duplicates(t, db, Draft{Title: title}), id); !m.Strong {
			t.Errorf("among the development tasks: %q is not stopped by %q: %+v", title, stored, m)
		}
	}
}

// A task named after a feature does not stop the other work on that feature. Its words
// are in the title of the feature's tests, its documentation, its translation and the
// next bug in it; they are a name there, and the report says more. (TestReplay files
// whole backlogs of this kind.)
func TestANameIsNotTheWork(t *testing.T) {
	notStopped(t, [][2]string{
		{"Add login page", "Add tests for the login page"},
		{"Add login page", "Fix login page layout on mobile"},
		{"Add CSV export", "Document the CSV export"},
		{"Add password reset", "Add tests for password reset"},
		{"Add onboarding tour", "Translate the onboarding tour"},
		{"Add user registration", "Add tests for user registration"},
		{"Add status command", "Status command shows wrong exit code"},
		{"Add init command", "Init command: add --force flag"},
		{"Add config file loading", "Add tests for config file loading"},
		{"Add config file loading", "Config file loading ignores environment variables"},
		{"Add tests for config file loading", "Config file loading ignores environment variables"},
		{"Add user profile settings page", "Add tests for the user profile settings page"},
		{"Add user profile settings page", "User profile settings page crashes on save"},
		{"Search is slow", "Search is slow to index new documents"},
	})
	// The same words are the work when the other title says no more than they do, in
	// whatever order and with whatever dropped words around them; and when they are four
	// terms or more, a statement that the other title repeats and adds to.
	stoppedBy(t, [][2]string{
		{"Add login page", "Create the login page"},
		{"Add login page", "Login page"},
		{"Add pagination to the users list", "Users list needs pagination"},
		{"Login test fails randomly", "Random failures in the login test"},
		{"Search results page", "Fix the search results page"},
		{"Status command shows wrong exit code", "Wrong exit code from the status command"},
		{"Login page crashes on Android 12", "App crashes when opening the login page on Android 12"},
	})
}

// A title of up to three terms is only a name, with its words in any order: a stored
// feature title does not stop the bug report or the follow-up that repeats the name and
// says more, nor does the longer title stop the name when it is filed second. The cases
// of the second attack.
func TestATitleWholeInAnother(t *testing.T) {
	notStopped(t, [][2]string{
		{"Daily revenue report", "Daily revenue report is missing refunds"},
		{"Daily revenue report", "Email the daily revenue report to finance"},
		{"Export the daily revenue report to Google Sheets", "Daily revenue report"},
		{"Nightly backup job", "Nightly backup job fails on Sundays"},
		{"Search results page", "Search results page is slow"},
		{"Weekly revenue report", "Weekly revenue report shows the wrong week"},
		{"Order history screen", "Order history screen is empty after logout"},
		// The words of the name in another order.
		{"Profile photo upload", "Uploading a profile photo fails on slow networks"},
		{"User avatar upload", "Resize user avatars after upload"},
		{"Add login page", "Add login help page"},
	})
	// The longer title may as well be the same work with one more detail. The words
	// cannot tell that from a follow-up, so with a title of up to three terms these
	// restatements are given up.
	notStopped(t, [][2]string{
		{"Login test fails randomly", "Login test fails randomly on CI after the runner upgrade"},
		{"Translate the pricing page", "Translate the pricing page into French"},
		{"Add config file loading", "Add config file loading from XDG paths"},
		{"Upgrade Django from 4.2 to 5.0", "Bump Django to 5.0"},
		{"Large uploads time out after 30s", "Timeout on large uploads"},
		{"TestGetUser fails on CI", "TestGetUser is failing on CI since yesterday"},
	})
	// A longer title is a statement, not a name: the other side of the limit. A report
	// that repeats four terms or more and adds to them is stopped, also where it is a
	// follow-up; the filer answers with one more command.
	stoppedBy(t, [][2]string{
		{"Checkout flow redesign for returning customers", "Checkout flow redesign for returning customers breaks the coupon field"},
	})
}

// Undoing a piece of work, or doing its counterpart, is other work, wherever the word
// that says to stop, undo or restore stands and whatever else the titles say. The first
// two pairs are the cases of the second attack.
func TestUndoingIsOtherWork(t *testing.T) {
	notStopped(t, [][2]string{
		{"Cache user sessions in Redis", "Stop caching user sessions in Redis"},
		{"Back up the database nightly", "Restore the database from the nightly backup"},
		{"Start caching user sessions in Redis", "Stop caching user sessions in Redis"},
		{"Apply the tenant index migration on the EU cluster", "Roll back the tenant index migration on the EU cluster"},
	})
	// Nothing but the word that undoes keeps these apart: without that rule each is
	// stopped.
	decided := [][2]string{
		{"Cache user sessions in Redis with a short TTL", "Stop caching user sessions in Redis"},
		{"Back up the orders database to S3 nightly with pg_dump", "Restore the orders database from the nightly S3 backup"},
		{"Tenant index migration on the EU cluster needs a dry run", "Roll back the tenant index migration on the EU cluster"},
	}
	notStopped(t, decided)
	for _, p := range decided {
		without := lexical{margin: strongMargin, minTasks: smallStore, without: undoing}
		if m := against(t, without, 1, testTask{Title: p[0]}, Draft{Title: p[1]}); !m.Strong {
			t.Errorf("%q against %q is kept apart by another rule too: the pair does not test this one", p[1], p[0])
		}
	}
	// Both titles say to stop, each in its words.
	stoppedBy(t, [][2]string{
		{"Stop caching user sessions in Redis", "Halt the caching of user sessions in Redis"},
		{"Roll back the tenant index migration on the EU cluster", "Revert the tenant index migration on the EU cluster"},
	})
}

// Words that engineers use for one thing are one term (concepts.go): a restatement that
// swaps one for the other is stopped. "Store our secrets in Vault" for "Move secrets to
// Vault", which the second attack also listed, is not: "store" is as often the place as
// the act ("session store", "App Store"), and "move" is one word for migrating; reading
// the two as one would join titles that have nothing to do with each other.
func TestCommonSynonyms(t *testing.T) {
	stoppedBy(t, [][2]string{
		{"Localize the app into German", "Translate the app into German"},
		{"Localise the settings screen", "Settings screen has no translations"},
		{"chore: bump the linter in CI", "Upgrade the linter in the CI pipeline"},
	})
}

// Words of one character are dropped when a title is read into terms, and still tell
// two titles apart: the second phase, part, version or shard is not the first.
func TestOneCharacterApart(t *testing.T) {
	notStopped(t, [][2]string{
		{"Phase 1 of the billing migration", "Phase 2 of the billing migration"},
		{"Refactor the importer (part 1)", "Refactor the importer (part 2)"},
		{"Serve the public API over HTTP/2", "Serve the public API over HTTP/3"},
		{"Migrate shard A to the new cluster", "Migrate shard B to the new cluster"},
		{"Week 1 onboarding checklist", "Week 2 onboarding checklist"},
		{"Write chapter 1 of the handbook", "Write chapter 2 of the handbook"},
		// The same shape with a word that is kept.
		{"Phase 11 of the billing migration", "Phase 12 of the billing migration"},
		{"Migrate shard A1 to the new cluster", "Migrate shard B1 to the new cluster"},
	})
	stoppedBy(t, [][2]string{
		{"Phase 2 of the billing migration", "Billing migration, phase 2"},
		{"N+1 queries on the project list page", "Project list page: N+1 queries"},
	})
}

// The stop list drops the words reports use to say that something needs doing. Some of
// them carry the whole difference between two tasks: a verb where the other title has
// its opposite (enable and disable, add and remove, allow and block), the verb part of
// an identifier (getUser, createUser), and words that are also a name ("support" in
// "support team", "US" in "US region"). Such a word still marks its place (marked), and
// what stands in that place in the other title is held against the match.
func TestOneDroppedWordApart(t *testing.T) {
	notStopped(t, [][2]string{
		{"Enable request tracing for the checkout service", "Disable request tracing for the checkout service"},
		{"Enable request tracing for the checkout service", "Turn off request tracing for the checkout service"},
		{"Add debug logging to the importer", "Remove debug logging from the importer"},
		{"Allow anonymous access to the status page", "Block anonymous access to the status page"},
		{"TestGetUser fails on CI", "TestCreateUser fails on CI"},
		{"Give the support team read access to the billing dashboard", "Give the sales team read access to the billing dashboard"},
		{"Move the billing service to the EU region", "Move the billing service to the US region"},
		// The same sentence with a difference in a word that is kept.
		{"Give the support team read access to the billing dashboard", "Give the support team write access to the billing dashboard"},
	})
	// Words that only say "this needs doing" mark nothing, in whichever form.
	stoppedBy(t, [][2]string{
		{"Fix request tracing for the checkout service", "Investigate request tracing for the checkout service"},
		{"Enable request tracing for the checkout service", "Turn on request tracing for the checkout service"},
		{"Add request tracing to the checkout service", "Implement request tracing in the checkout service"},
		{"Do NOT retry on 4xx responses", "Don't retry on 4xx responses"},
		{"TestGetUser fails on CI", "TestGetUser is failing on CI again"},
	})
}

// "From A to B" and then "from B to C" is the next piece of work, not the same one: each
// title names a number the other does not.
func TestNextVersion(t *testing.T) {
	notStopped(t, [][2]string{
		{"Upgrade Django from 4.2 to 5.0", "Upgrade Django from 5.0 to 5.1"},
		{"Migrate from Postgres 14 to 15", "Migrate from Postgres 15 to 16"},
		{"Bump protobuf from 4.24 to 4.25", "Bump protobuf from 4.25 to 4.26"},
		{"Move the runners from Node 18 to Node 20", "Move the runners from Node 20 to Node 22"},
		{"Release v1.2.0", "Release v1.3.0"},
	})
	// The same numbers are held against nothing.
	stoppedBy(t, [][2]string{
		{"Upgrade Django from 4.2 to 5.0", "Django upgrade: 4.2 -> 5.0"},
		{"Large uploads time out after 30s", "30s timeout on large uploads"},
	})
}

// Two titles that are one sentence filled in differently are parallel work, and stay
// that when one of them says something more elsewhere ("second", "before the audit",
// "with SSO", "default", "with tabs"): what differs at the same place keeps them apart
// whatever else differs.
func TestParallelButForOneMoreWord(t *testing.T) {
	for _, c := range []struct{ stored, parallel, report string }{
		{"Add a Kibana dashboard for the checkout service", "Add a Kibana dashboard for the search service", "Add a second Kibana dashboard for the search service"},
		{"Rotate the staging database password", "Rotate the production database password", "Rotate the production database password before the audit"},
		{"Add e2e tests for the checkout flow", "Add e2e tests for the signup flow", "Add e2e tests for the signup flow with SSO"},
		{"Document the retry policy of the billing worker", "Document the retry policy of the email worker", "Document the default retry policy of the email worker"},
		{"Config parser rejects YAML files", "Config parser should support TOML files", "Config parser should support TOML files with tabs"},
	} {
		notStopped(t, [][2]string{{c.stored, c.parallel}, {c.stored, c.report}, {c.report, c.stored}})
	}
}

// A shared path makes a candidate and never a strong match on its own: two changes to
// one file are usually two pieces of work. The words of a path are therefore no words
// of the task, on either side: a report is not stopped because the name of its file
// spells the title of a stored task, nor by a task about something else in the file the
// report's title names. The same holds for a label.
func TestWordsFoundOnlyInAPath(t *testing.T) {
	for _, n := range storeSizes {
		for _, c := range []struct {
			stored testTask
			report Draft
		}{
			{testTask{Title: "Billing export is broken"}, Draft{Title: "Add a request id to every log line", Paths: []string{"internal/billing/export.go"}}},
			{testTask{Title: "Fix the session store"}, Draft{Title: "Close the pool before exit", Paths: []string{"internal/session/store.go"}}},
			{testTask{Title: "Rotate the signing keys", Paths: []string{"internal/auth/login_handler.go"}}, Draft{Title: "Fix login handler"}},
			{testTask{Title: "Extract token parsing into its own function", Paths: []string{"internal/auth/login_handler_test.go"}}, Draft{Title: "Login handler tests"}},
			{testTask{Title: "Tech debt cleanup"}, Draft{Title: "Rename the retry helper", Labels: []string{"tech-debt", "cleanup"}}},
			{testTask{Title: "Rename the retry helper", Labels: []string{"tech-debt", "cleanup"}}, Draft{Title: "Tech debt cleanup"}},
		} {
			m := against(t, Default(), n, c.stored, c.report)
			if m.Strong {
				t.Errorf("store of %d: %q (paths %q, labels %q) is stopped by %q (paths %q, labels %q) on the words of a path or label alone (score %.3f, %q)",
					n, c.report.Title, c.report.Paths, c.report.Labels, c.stored.Title, c.stored.Paths, c.stored.Labels, m.Score, m.Reasons)
			}
			for _, reason := range m.Reasons {
				if strings.HasPrefix(reason, "shared words") {
					t.Errorf("store of %d: %q against %q: %q lists words the report's title does not contain", n, c.report.Title, c.stored.Title, reason)
				}
			}
		}
	}
}

// Reports that get folded into a task are often short: "Login page broken". As an alias
// such a report is another title of the task, and two words are in every report about
// that page. Folding one vague report in must not make the task stop other work on the
// page from then on.
func TestTerseAlias(t *testing.T) {
	for _, n := range storeSizes {
		for _, c := range []struct {
			title, alias string
			reports      []string
		}{
			{"Session cookie expires too early", "Login page broken", []string{
				"Translate the login page into French", "Add a remember-me checkbox to the login page", "Login page: show the SSO button first"}},
			{"Nightly jobs are unreliable", "Billing export fails", []string{
				"Add a currency column to the billing export", "Document the billing export format"}},
			{"Importer loses rows when the name is blank", "CSV import bug", []string{
				"Add a progress bar to the CSV import", "Let users pick the delimiter in the CSV import"}},
		} {
			db := newStore(t)
			unrelatedTasks(t, db, n-1)
			task := testTask{Title: c.title}
			id := addTask(t, db, task)
			for _, report := range c.reports {
				if m := find(duplicates(t, db, Draft{Title: report}), id); m.Strong {
					t.Errorf("store of %d: %q is stopped by %q before anything is folded into it", n, report, c.title)
				}
			}
			addAlias(t, db, id, task, c.alias)
			for _, report := range c.reports {
				if m := find(duplicates(t, db, Draft{Title: report}), id); m.Strong {
					t.Errorf("store of %d: %q is stopped by %q once %q is folded into it (score %.3f, %q)", n, report, c.title, c.alias, m.Score, m.Reasons)
				}
			}
			db.Close()
		}
	}
}

// A report is parallel to an alias as it is to a title, whatever the task's own title
// says: the same two sentences are parallel work when the first is a task's title and
// when it is a report folded into a task with another title.
func TestParallelToAnAlias(t *testing.T) {
	for _, n := range storeSizes {
		for _, c := range []struct{ title, sentence, report string }{
			{"Checkout has no monitoring", "Add a Kibana dashboard for the checkout service", "Add a Kibana dashboard for the search service"},
			{"Nobody is told when a backup fails", "Send an email when the nightly backup fails", "Send an email when the weekly backup fails"},
			{"Importer is slow on large files", "Add a progress bar to the CSV import", "Add a progress bar to the PDF import"},
		} {
			if m := against(t, Default(), n, testTask{Title: c.sentence}, Draft{Title: c.report}); m.Strong {
				t.Errorf("store of %d: %q is stopped by the title %q, to which it is parallel", n, c.report, c.sentence)
			}
			if m := against(t, Default(), n, testTask{Title: c.title, Aliases: []string{c.sentence}}, Draft{Title: c.report}); m.Strong {
				t.Errorf("store of %d: %q is stopped by %q on account of its alias %q, to which it is parallel (score %.3f, %q)",
					n, c.report, c.title, c.sentence, m.Score, m.Reasons)
			}
		}
	}
}

// A report folded into a task is stopped when it is filed again word for word, and
// stays stopped when the task is merged into another. The merge gives the survivor an
// alias with the merged task's title and copies no tags (rule 7 of the design), so the
// ranker reads the titles and aliases of merged tasks as aliases of the task they ended
// up in, through any number of merges.
func TestAliasOfAMergedTask(t *testing.T) {
	const folded = "Coupon spec is red on main since Tuesday"
	db := newStore(t)
	unrelatedTasks(t, db, 20)
	survivor := testTask{Title: "Stabilise the checkout suite"}
	s := addTask(t, db, survivor)
	merged := testTask{Title: "Cart total test fails at random", Aliases: []string{folded}}
	m := addTask(t, db, merged)

	before := duplicates(t, db, Draft{Title: folded})
	if got := find(before, m); !got.Strong || got.Score != 1 {
		t.Fatalf("before the merge the folded report must be stopped by the task it was folded into: %+v", before)
	}
	// merge does what core does: the task is canceled with dup_of set, and the survivor
	// gains an alias with its title.
	merge := func(from int64, title string, into int64, x testTask) {
		t.Helper()
		if _, err := db.Exec(`UPDATE task SET status = 'canceled', closed_at = ?, dup_of = ? WHERE id = ?`, testNow.Unix(), into, from); err != nil {
			t.Fatal(err)
		}
		addAlias(t, db, into, x, title)
	}
	stoppedBy := func(id int64) {
		t.Helper()
		ms := duplicates(t, db, Draft{Title: folded})
		if got := find(ms, id); !got.Strong || got.Score != 1 || !slices.Contains(got.Reasons, `also reported as "`+folded+`"`) {
			t.Errorf("%q, repeated word for word, must be stopped by task %d and say why: %+v", folded, id, ms)
		}
		// The folded report in other words finds the task as well.
		ms = duplicates(t, db, Draft{Title: "Red coupon spec on main"})
		if got := find(ms, id); !got.Strong {
			t.Errorf("the folded report in other words must be stopped by task %d: %+v", id, ms)
		}
		for _, gone := range []int64{m, s} {
			if gone != id && find(ms, gone).TaskID != 0 {
				t.Errorf("task %d was merged away and is still a candidate: %+v", gone, ms)
			}
		}
	}
	merge(m, merged.Title, s, survivor)
	stoppedBy(s)

	// Merged once more, into a task that has nothing in common with either.
	last := testTask{Title: "Quarterly test hygiene"}
	l := addTask(t, db, last)
	survivor.Aliases = []string{merged.Title}
	merge(s, survivor.Title, l, last)
	stoppedBy(l)

	// A survivor that is closed and out of the window stops nothing.
	if _, err := db.Exec(`UPDATE task SET status = 'done', closed_at = ? WHERE id = ?`, testNow.AddDate(0, 0, -90).Unix(), l); err != nil {
		t.Fatal(err)
	}
	if ms := duplicates(t, db, Draft{Title: folded}); len(ms) != 0 {
		t.Errorf("every task with the report was merged away or closed long ago: %+v", ms)
	}
}

// Folding a report into a task never makes the next match weaker (rule 8 of the
// design), also where the alias stands next to a keyword in the task's tags: each tag is
// read on its own, so the keyword "log" before an alias that begins with "In" is still a
// log and not a login.
func TestAliasNextToAKeyword(t *testing.T) {
	db := newStore(t)
	unrelatedTasks(t, db, 30)
	task := testTask{Title: "Rotate files nightly on the ingest hosts", Keywords: []string{"log"}}
	id := addTask(t, db, task)
	report := Draft{Title: "Log rotation"}
	before := find(duplicates(t, db, report), id)
	if !before.Strong {
		t.Fatalf("the keyword makes the task a strong match for the report: %+v", before)
	}
	addAlias(t, db, id, task, "In-flight uploads are cut off when the hosts rotate")
	after := find(duplicates(t, db, report), id)
	if !after.Strong || after.Score < before.Score {
		t.Errorf("one more alias on the task: the match for %q went from %.3f (strong %v, %q) to %.3f (strong %v, %q)",
			report.Title, before.Score, before.Strong, before.Reasons, after.Score, after.Strong, after.Reasons)
	}
}

// Two titles say the same when their words do, and a sign, an operator or a negation
// that touches a word is part of it: titles that mean opposite things are not one title.
// Only pairs that the weights alone let pass are listed.
func TestSameTitleButForASign(t *testing.T) {
	for _, p := range [][2]string{
		{"Return -1", "Return 1"},
		{"Handle +1 reactions", "Handle -1 reactions"},
		{"Allow a != b", "Allow a == b"},
		{"Fix x > y", "Fix x < y"},
		{"Use !ok", "Use ok"},
	} {
		m := against(t, Default(), 40, testTask{Title: p[0]}, Draft{Title: p[1]})
		if m.Strong || reflect.DeepEqual(m.Reasons, []string{"same title"}) {
			t.Errorf("%q against %q: %+v", p[1], p[0], m)
		}
	}
}

// A title filed twice is stopped however the two copies were encoded: typed with
// composed letters and pasted with combining marks (what macOS file names and many PDFs
// give), or in full-width letters against a stored title in plain ones. The last title
// is not valid UTF-8: its stray byte is read as a letter, as the index reads it.
func TestSameTitleInAnotherUnicodeForm(t *testing.T) {
	for _, p := range [][2]string{
		{"Na\u00efve fa\u00e7ade crashes", "Nai\u0308ve fac\u0327ade crashes"},
		{"Caf\u00e9 menu", "Cafe\u0301 menu"},
		{"Fix login", "\uff26\uff49\uff58 \uff4c\uff4f\uff47\uff49\uff4e"},
		{"5\xb5m", "5\xb5m"},
	} {
		m := against(t, Default(), 1, testTask{Title: p[0]}, Draft{Title: p[1]})
		if !m.Strong {
			t.Errorf("%q (%+q) filed again as %+q is not stopped: %+v", p[0], p[0], p[1], m)
		}
	}
}

// Siblings of the report and tasks on its paths are candidates (rank.go): the newest
// forty of each that are inside the window. Tasks closed long ago do not use up the
// forty.
func TestClosedSiblingsDoNotHideOpenOnes(t *testing.T) {
	for _, by := range []string{"parent", "path"} {
		db := newStore(t)
		parent := addTask(t, db, testTask{Title: "Ship the billing rework"})
		link := func(x testTask) testTask {
			if by == "parent" {
				x.Parent = parent
			} else {
				x.Paths = []string{"go.mod"}
			}
			return x
		}
		var open []int64
		for i := 0; i < 3; i++ {
			open = append(open, addTask(t, db, link(testTask{Title: fmt.Sprintf("Proration case %d%d", i, i)})))
		}
		for i := 0; i < extraLimit+1; i++ {
			addTask(t, db, link(testTask{Title: fmt.Sprintf("Invoice numbering %d%d", i, i), Status: "done", ClosedAt: testNow.AddDate(-1, 0, 0)}))
		}
		d := link(testTask{Title: "Paint the bike shed"})
		ms := duplicates(t, db, Draft{Title: d.Title, Parent: d.Parent, Paths: d.Paths})
		if !reflect.DeepEqual(ids(ms), open) {
			t.Errorf("by %s: candidates %v, want the three open tasks %v that share the %s", by, ids(ms), open, by)
		}
		db.Close()
	}
}

// A directory and a file below it share a path whichever of the two tasks was filed
// first.
func TestDirectoryAndFileBelowIt(t *testing.T) {
	db := newStore(t)
	file := addTask(t, db, testTask{Title: "Backfill the owner column", Paths: []string{"migrations/0042_tenant_index.sql"}})
	dir := addTask(t, db, testTask{Title: "Squash the old ones", Paths: []string{"migrations/"}})
	samePath := func(d Draft, id int64) bool {
		return slicesContain(find(duplicates(t, db, d), id).Reasons, "same path")
	}
	if !samePath(Draft{Title: "Renumber everything", Paths: []string{"migrations/0042_tenant_index.sql"}}, dir) {
		t.Error("a report for a file must share a path with the task filed for its directory")
	}
	if !samePath(Draft{Title: "Renumber everything", Paths: []string{"migrations/"}}, file) {
		t.Error("a report for a directory shares no path with the task filed for a file in it, though the other way round they do")
	}
}

// Lessons come best first. Among lessons that share as many tags with the task, the one
// filed for the very file comes before those filed for the directories above it, however
// new those are.
func TestLessonForTheFileItself(t *testing.T) {
	db := newStore(t)
	exact := addLesson(t, db, "The session store must be closed before the pool", nil, nil, []string{"internal/auth/session.go"})
	addLesson(t, db, "Everything under internal is covered by the import linter", nil, nil, []string{"internal"})
	addLesson(t, db, "Auth code needs the audit hook", nil, nil, []string{"internal/auth"})
	got, err := Default().Lessons(context.Background(), db, Draft{Title: "Bump the copyright year", Paths: []string{"internal/auth/session.go"}}, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) == 0 || got[0] != exact {
		t.Errorf("lessons %v: the lesson for the file itself (%d) must come first, before those for the directories above it", got, exact)
	}
	if !slices.Contains(got, exact) {
		t.Errorf("lessons %v: with a limit of two the lesson for the file itself (%d) is not returned at all", got, exact)
	}
}

// counting counts the statements run through it.
type counting struct {
	Queryer
	statements *int
}

func (c counting) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	*c.statements++
	return c.Queryer.QueryContext(ctx, query, args...)
}

func (c counting) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	*c.statements++
	return c.Queryer.QueryRowContext(ctx, query, args...)
}

// The work done for one report is bounded whatever is filed: a title of twenty thousand
// words, one word repeated without end, thousands of keywords or a path five thousand
// directories deep are read up to a limit (tokenLimit, pathDepth, pathLimit), so the
// statements run and the terms compared stay few. An ordinary long title is read whole.
func TestWorkForOneReportIsBounded(t *testing.T) {
	db := newStore(t)
	unrelatedTasks(t, db, 50)
	var words, keywords []string
	for i := 0; i < 20000; i++ {
		words = append(words, fmt.Sprintf("word%d", i))
	}
	for i := 0; i < 5000; i++ {
		keywords = append(keywords, fmt.Sprintf("key%d", i))
	}
	for name, d := range map[string]Draft{
		"twenty thousand words": {Title: strings.Join(words, " ")},
		"one word repeated":     {Title: strings.Repeat("aB", 1<<16)},
		"thousands of keywords": {Title: "Fix login", Keywords: keywords},
		"a very deep path":      {Title: "Fix login", Paths: []string{strings.Repeat("a/", 5000) + "x.go"}},
		"hundreds of paths":     {Title: "Fix login", Paths: words[:500]},
	} {
		n := 0
		if _, err := Default().Duplicates(context.Background(), counting{db, &n}, d, testNow.AddDate(0, 0, -30)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if n > 2*tokenLimit+10 {
			t.Errorf("%s: %d statements for one report", name, n)
		}
		if doc := newDoc(d.Title, d.Keywords...); len(doc.line) > tokenLimit || len(doc.text) > 2*tokenLimit {
			t.Errorf("%s: %d terms of the title and %d of the report are compared", name, len(doc.line), len(doc.text))
		}
		if at, below := sharedPaths(d.Paths); len(at) > 1<<20 || len(below) > 1<<20 {
			t.Errorf("%s: %d bytes of paths are sent to the store", name, len(at)+len(below))
		}
	}
	long := "Scheduler skips the nightly export when the previous run is still writing its checkpoint and the lock file was left behind by a crashed worker on another host"
	if got, want := len(newDoc(long).title), len(slices.Compact(keys(long))); got != want || got < 12 {
		t.Errorf("an ordinary long title is read whole: %d of %d terms", got, want)
	}
}
