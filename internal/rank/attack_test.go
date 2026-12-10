package rank

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
)

// Every test in this file is expected to FAIL: each states a rule the duplicate check
// ought to keep and a case in which it does not. A test that passes has been fixed and
// can move to the file of the code it covers.
//
// A wrong stop is not harmless: a strong match makes `add` create nothing, and a report
// filed all the same is recorded as a suspected duplicate for grooming to bring up.
//
// The pairs below are written for these tests, none is a pair of the eval fixtures, and
// no rule asked for here needs to name one.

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

// attackSizes are the stores each pair is tried in: the task alone, and among enough
// other tasks that the floor under the store size (smallStore) plays no part.
var attackSizes = []int{1, 200}

// Severity: blocker. Follow-up B (smallStore); from two tasks on the stop is older.
//
// The second task of a project. The store holds one task, a feature named in two words,
// and the report is other work on that feature: its tests, its documentation, its
// translation. Nobody filing these would call them the same work, and weighed as the
// one task it is the store lets every one of them through. Weighed as twenty-five
// tasks, the two words of the stored title count as rare, a report that contains both
// counts as containing the title, and `add` refuses the second task ever filed.
func TestAttackFollowUpInAStoreOfOne(t *testing.T) {
	unfloored := lexical{margin: strongMargin, minTasks: 0}
	for _, p := range [][2]string{
		{"Add login page", "Add tests for the login page"},
		{"Add CSV export", "Document the CSV export"},
		{"Add password reset", "Add tests for password reset"},
		{"Add onboarding tour", "Translate the onboarding tour"},
		{"Add user registration", "Add tests for user registration"},
	} {
		m := against(t, Default(), 1, testTask{Title: p[0]}, Draft{Title: p[1]})
		if m.Strong {
			was := against(t, unfloored, 1, testTask{Title: p[0]}, Draft{Title: p[1]})
			t.Errorf("%q is stopped by the only stored task %q (score %.3f, %q); without the floor under the store size it is not (score %.3f, strong %v)",
				p[1], p[0], m.Score, m.Reasons, was.Score, was.Strong)
		}
	}
}

// Severity: blocker. Older than the follow-ups, and B adds to it: the test logs how
// many reports are refused when the store is weighed without the floor.
//
// Two backlogs as a session would file them at the start of a project, twenty tasks
// each, every task different work from all the others. Each is checked against what was
// filed before it and then stored, so the store grows from nothing to nineteen tasks.
// None may be refused. Those that are, are refused by a stored title of two or three
// words that the report contains: "Add X" stops "Add tests for X", and a bug in X.
//
// The development fixture does not see this. Two of its 175 stored titles come to two
// terms or fewer, none of its unrelated reports contains every term of a stored title,
// and no paraphrase it catches shares fewer than three words with its task (logged
// below): its false-positive rate of zero says nothing about these reports, and its
// recall does not depend on stopping them.
func TestAttackFreshBacklog(t *testing.T) {
	backlogs := map[string][]string{
		"web app": {
			"Set up the repository and CI",
			"Add user registration",
			"Add login page",
			"Add password reset",
			"Add user profile page",
			"Add tests for user registration",
			"Add tests for the login page",
			"Write README",
			"Deploy to staging",
			"Add logout button",
			"Add email verification",
			"Document the API",
			"Set up the database schema",
			"Add database migrations",
			"Add CI for pull requests",
			"Add password strength meter",
			"Fix login page layout on mobile",
			"Add rate limiting to login",
			"Add dark mode",
			"Dark mode toggle in settings",
		},
		"command-line tool": {
			"Scaffold the CLI with cobra",
			"Add config file loading",
			"Add --json output flag",
			"Add init command",
			"Add status command",
			"Add tests for config file loading",
			"Add tests for the init command",
			"Document the config file format",
			"Add shell completion",
			"Release binaries with goreleaser",
			"Add --verbose flag",
			"Status command shows wrong exit code",
			"Init command overwrites existing config file",
			"Add version command",
			"Document the status command",
			"Add Homebrew formula",
			"Config file loading ignores environment variables",
			"Add --json output to the status command",
			"Add integration tests for the CLI",
			"Init command: add --force flag",
		},
	}
	// refusals files both backlogs and returns the reports that r stops.
	refusals := func(r Ranker) (stops []string, filed int) {
		for _, name := range []string{"web app", "command-line tool"} {
			db := newStore(t)
			titles := map[int64]string{}
			for _, title := range backlogs[name] {
				filed++
				ms, err := r.Duplicates(context.Background(), db, Draft{Title: title}, testNow.AddDate(0, 0, -30))
				if err != nil {
					t.Fatal(err)
				}
				for _, m := range ms {
					if m.Strong {
						stops = append(stops, fmt.Sprintf("%s, with %d tasks stored: %q is stopped by %q (score %.3f, %q)",
							name, len(titles), title, titles[m.TaskID], m.Score, m.Reasons))
						break
					}
				}
				titles[addTask(t, db, testTask{Title: title})] = title
			}
			db.Close()
		}
		return stops, filed
	}
	stops, filed := refusals(Default())
	for _, s := range stops {
		t.Error(s)
	}
	if len(stops) > 0 {
		unfloored, _ := refusals(lexical{margin: strongMargin, minTasks: 0})
		t.Errorf("%d of %d reports refused, each of them work that no stored task covers (%d without the floor under the store size)",
			len(stops), filed, len(unfloored))
	}
	if hits, fewest := fewestSharedWords(t); hits > 0 {
		t.Logf("for comparison: of the %d paraphrases caught on the development fixture, none shares fewer than %d words with its task", hits, fewest)
	}
}

// fewestSharedWords seeds the development fixture into one store and returns how many
// paraphrases the ranker catches there and the fewest words that such a report shares
// with its task. It returns zeros when the fixture is not at hand.
func fewestSharedWords(t *testing.T) (hits, fewest int) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("eval", "testdata", "dev.json"))
	if err != nil {
		return 0, 0
	}
	var f devFixture
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	db := newStore(t)
	defer db.Close()
	for _, x := range f.Background {
		addTask(t, db, x)
	}
	stored := map[string]int64{}
	for _, p := range append(append([]devPair{}, f.Paraphrases...), f.Unrelated...) {
		stored[p.ID] = addTask(t, db, p.Stored)
	}
	for _, p := range f.Paraphrases {
		found, err := Default().(lexical).evidence(context.Background(), db, draftOf(p.Report), testNow.AddDate(0, 0, -30))
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range found {
			if e.id == stored[p.ID] && e.score >= 0.5 {
				if hits++; fewest == 0 || len(e.words) < fewest {
					fewest = len(e.words)
				}
			}
		}
	}
	return hits, fewest
}

// Severity: blocker. Older than the follow-ups.
//
// Words of one character are dropped when a title is read into terms, so two titles
// that differ in nothing but a digit or a letter have the same terms: nothing is left to
// tell them apart, the rule about parallel titles included, and the second phase, part,
// version or shard is refused as the first. With a number of two digits the same
// titles are judged parallel work, as they should be.
func TestAttackOneCharacterApart(t *testing.T) {
	for _, n := range attackSizes {
		for _, p := range [][2]string{
			{"Phase 1 of the billing migration", "Phase 2 of the billing migration"},
			{"Refactor the importer (part 1)", "Refactor the importer (part 2)"},
			{"Serve the public API over HTTP/2", "Serve the public API over HTTP/3"},
			{"Migrate shard A to the new cluster", "Migrate shard B to the new cluster"},
			{"Week 1 onboarding checklist", "Week 2 onboarding checklist"},
			{"Write chapter 1 of the handbook", "Write chapter 2 of the handbook"},
		} {
			if m := against(t, Default(), n, testTask{Title: p[0]}, Draft{Title: p[1]}); m.Strong {
				t.Errorf("store of %d: %q is stopped by %q (score %.3f, %q)", n, p[1], p[0], m.Score, m.Reasons)
			}
		}
		// The same shape with a word that is kept.
		for _, p := range [][2]string{
			{"Phase 11 of the billing migration", "Phase 12 of the billing migration"},
			{"Migrate shard A1 to the new cluster", "Migrate shard B1 to the new cluster"},
		} {
			if m := against(t, Default(), n, testTask{Title: p[0]}, Draft{Title: p[1]}); m.Strong {
				t.Errorf("store of %d: %q is stopped by %q, which the rule about parallel titles keeps apart today", n, p[1], p[0])
			}
		}
	}
}

// Severity: major. Older than the follow-ups.
//
// The stop list drops the words reports use to say that something needs doing. Some of
// them carry the whole difference between two tasks: a verb and its opposite (enable
// and disable, add and remove, allow and block), the verb part of an identifier
// (getUser, createUser), and words that are also a name ("support" in "support team",
// "US" in "US region", which is read as the pronoun). With the word gone the stored
// title is contained in the report and the match is strong, where a difference in any
// word that is kept ("read access" against "write access") makes the titles parallel.
func TestAttackOneDroppedWordApart(t *testing.T) {
	for _, n := range attackSizes {
		for _, p := range [][2]string{
			{"Enable request tracing for the checkout service", "Disable request tracing for the checkout service"},
			{"Add debug logging to the importer", "Remove debug logging from the importer"},
			{"Allow anonymous access to the status page", "Block anonymous access to the status page"},
			{"TestGetUser fails on CI", "TestCreateUser fails on CI"},
			{"Give the support team read access to the billing dashboard", "Give the sales team read access to the billing dashboard"},
			{"Move the billing service to the EU region", "Move the billing service to the US region"},
		} {
			if m := against(t, Default(), n, testTask{Title: p[0]}, Draft{Title: p[1]}); m.Strong {
				t.Errorf("store of %d: %q is stopped by %q (score %.3f, %q)", n, p[1], p[0], m.Score, m.Reasons)
			}
		}
		// The same sentence with a difference in a word that is kept.
		stored, report := "Give the support team read access to the billing dashboard", "Give the support team write access to the billing dashboard"
		if m := against(t, Default(), n, testTask{Title: stored}, Draft{Title: report}); m.Strong {
			t.Errorf("store of %d: %q is stopped by %q, which the rule about parallel titles keeps apart today", n, report, stored)
		}
	}
}

// Severity: major. Older than the follow-ups.
//
// "From A to B" and then "from B to C" is the next piece of work, not the same one. The
// two titles share the middle version, so they do not differ in one stretch at one
// place, the rule about parallel titles does not see them, and the shared name and
// version outweigh the one new number.
func TestAttackNextVersion(t *testing.T) {
	for _, n := range attackSizes {
		for _, p := range [][2]string{
			{"Upgrade Django from 4.2 to 5.0", "Upgrade Django from 5.0 to 5.1"},
			{"Migrate from Postgres 14 to 15", "Migrate from Postgres 15 to 16"},
			{"Bump protobuf from 4.24 to 4.25", "Bump protobuf from 4.25 to 4.26"},
			{"Move the runners from Node 18 to Node 20", "Move the runners from Node 20 to Node 22"},
		} {
			if m := against(t, Default(), n, testTask{Title: p[0]}, Draft{Title: p[1]}); m.Strong {
				t.Errorf("store of %d: %q is stopped by %q (score %.3f, %q)", n, p[1], p[0], m.Score, m.Reasons)
			}
		}
	}
}

// Severity: major. Older than the follow-ups.
//
// Two titles that are one sentence filled in differently are parallel work. The rule
// that says so asks for exactly one differing stretch in each title, so one more word
// anywhere in the report ("second", "before the audit", "with SSO", "default") switches it off, and
// then three shared words outweigh the one filling the stored title has of its own.
// Each report below is stopped; without its extra words it is not.
func TestAttackParallelButForOneMoreWord(t *testing.T) {
	for _, n := range attackSizes {
		for _, c := range []struct{ stored, parallel, report string }{
			{"Add a Kibana dashboard for the checkout service", "Add a Kibana dashboard for the search service", "Add a second Kibana dashboard for the search service"},
			{"Rotate the staging database password", "Rotate the production database password", "Rotate the production database password before the audit"},
			{"Add e2e tests for the checkout flow", "Add e2e tests for the signup flow", "Add e2e tests for the signup flow with SSO"},
			{"Document the retry policy of the billing worker", "Document the retry policy of the email worker", "Document the default retry policy of the email worker"},
		} {
			if m := against(t, Default(), n, testTask{Title: c.stored}, Draft{Title: c.parallel}); m.Strong {
				t.Errorf("store of %d: %q is stopped by %q, which the rule about parallel titles keeps apart today", n, c.parallel, c.stored)
			}
			if m := against(t, Default(), n, testTask{Title: c.stored}, Draft{Title: c.report}); m.Strong {
				t.Errorf("store of %d: %q is stopped by %q (score %.3f, %q)", n, c.report, c.stored, m.Score, m.Reasons)
			}
		}
	}
}

// Severity: major. Older than the follow-ups.
//
// A shared path makes a candidate and never a strong match on its own
// (TestSiblingsAndPathsAreCandidates): two changes to one file are usually two pieces
// of work. But the words of a path count as words of the task, on both sides, so a
// short title is found whole in the name of a file: a report whose title shares no word
// with the stored task is stopped because it is filed with a path, and a report is
// stopped by a task about something else in the file the report names. The reason then
// lists "shared words" that the report's title does not contain.
func TestAttackWordsFoundOnlyInAPath(t *testing.T) {
	for _, n := range attackSizes {
		for _, c := range []struct {
			stored testTask
			report Draft
		}{
			{testTask{Title: "Billing export is broken"}, Draft{Title: "Add a request id to every log line", Paths: []string{"internal/billing/export.go"}}},
			{testTask{Title: "Fix the session store"}, Draft{Title: "Close the pool before exit", Paths: []string{"internal/session/store.go"}}},
			{testTask{Title: "Rotate the signing keys", Paths: []string{"internal/auth/login_handler.go"}}, Draft{Title: "Fix login handler"}},
			{testTask{Title: "Extract token parsing into its own function", Paths: []string{"internal/auth/login_handler_test.go"}}, Draft{Title: "Login handler tests"}},
		} {
			if m := against(t, Default(), n, c.stored, c.report); m.Strong {
				t.Errorf("store of %d: %q (paths %q) is stopped by %q (paths %q) on the words of a path alone (score %.3f, %q)",
					n, c.report.Title, c.report.Paths, c.stored.Title, c.stored.Paths, m.Score, m.Reasons)
			}
		}
	}
}

// Severity: major. Follow-up C (an alias is another title).
//
// Reports that get folded into a task are often short: "Login page broken". As an alias
// such a report is another title of the task, and a title of two words is contained in
// every report that mentions both. So after one vague report has been folded in, the
// task stops other work on that page for good: before the alias none of these reports
// is stopped, after it all are, in a store of any size.
func TestAttackTerseAlias(t *testing.T) {
	for _, n := range attackSizes {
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

// Severity: major. Follow-up C says a report is parallel to an alias as it is to a
// title (TestParallelTitlesAndAliases); the behaviour itself is older.
//
// That holds only while the task's own title is parallel to the report as well. What
// the report finds in the task is counted under the task's own title, and there the
// alias is no title: its words are the task mentioning the report's words "somewhere
// else", which is the one thing that switches the rule about parallel titles off. So
// the same two sentences are parallel work when the first is the task's title, and the
// same work when the first is a report folded into a task with another title. The
// reason even quotes the alias that the report is parallel to.
func TestAttackParallelToAnAlias(t *testing.T) {
	for _, n := range attackSizes {
		for _, c := range []struct{ title, sentence, report string }{
			{"Checkout has no monitoring", "Add a Kibana dashboard for the checkout service", "Add a Kibana dashboard for the search service"},
			{"Nobody is told when a backup fails", "Send an email when the nightly backup fails", "Send an email when the weekly backup fails"},
			{"Importer is slow on large files", "Add a progress bar to the CSV import", "Add a progress bar to the PDF import"},
		} {
			if m := against(t, Default(), n, testTask{Title: c.sentence}, Draft{Title: c.report}); m.Strong {
				t.Errorf("store of %d: %q is stopped by the title %q, which the rule about parallel titles keeps apart today", n, c.report, c.sentence)
			}
			if m := against(t, Default(), n, testTask{Title: c.title, Aliases: []string{c.sentence}}, Draft{Title: c.report}); m.Strong {
				t.Errorf("store of %d: %q is stopped by %q on account of its alias %q, to which it is parallel (score %.3f, %q)",
					n, c.report, c.title, c.sentence, m.Score, m.Reasons)
			}
		}
	}
}

// Severity: major. Follow-up C and rule 7 of the design together.
//
// A report folded into a task is stopped when it is filed again word for word. That
// stops being true when the task is merged into another: the merged task is no
// candidate any more, and of all it had only its title moves to the survivor as an
// alias (core copies no tags on a merge). The reports folded into it earlier are
// forgotten by the duplicate check, so the same report, repeated, is filed as new work.
func TestAttackAliasOfAMergedTask(t *testing.T) {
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
	// The merge as core performs it: the task is canceled with dup_of set, and the
	// survivor gains an alias with its title.
	if _, err := db.Exec(`UPDATE task SET status = 'canceled', closed_at = ?, dup_of = ? WHERE id = ?`, testNow.Unix(), s, m); err != nil {
		t.Fatal(err)
	}
	addAlias(t, db, s, survivor, merged.Title)

	after := duplicates(t, db, Draft{Title: folded})
	if got := find(after, s); !got.Strong {
		t.Errorf("after the merge %q, repeated word for word, is stopped by no task; the survivor: %+v, all matches: %+v", folded, got, after)
	}
}

// Severity: minor. Follow-up C; rule 8 of the design promises that folding a report
// into a task never makes the next match weaker.
//
// The tags of a task are read as one run of text, so the last word of one tag and the
// first word of the next are read as a phrase when the concept table knows it. An alias
// that begins with "In" after the keyword "log" turns the keyword into "log in": the
// task no longer mentions a log, and a report that was stopped by the task is filed as
// new. (The same reading joins the last word of an alias to the first label.)
func TestAttackAliasNextToAKeyword(t *testing.T) {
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

// Severity: minor. Follow-up A (wording).
//
// Two titles "say the same" when their letters and digits do. A sign, an operator or a
// negation is none of those, so titles that mean opposite things are one title, stopped
// with the full score and the reason "same title". Only pairs that the weights alone
// would let pass are listed.
func TestAttackSameTitleButForASign(t *testing.T) {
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

// Severity: minor. Follow-up A (wording, sameTitle).
//
// A title filed twice is stopped whatever its words weigh, but only when both copies
// are the same bytes after lower-casing. The same title typed with composed letters and
// pasted with combining marks (what macOS file names and many PDFs give), or with
// full-width letters, is not the same wording, and it is not even a candidate: the
// terms are split at the combining marks, so the two copies share no term either, while
// the index, which folds the marks away, holds both under the same words. The last
// title is not valid UTF-8: the index reads its stray byte as the letter it is in
// Latin-1 and the lookup reads it as a gap, so the copy is not found by its own title.
func TestAttackSameTitleInAnotherUnicodeForm(t *testing.T) {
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

// Severity: minor. Older than the follow-ups.
//
// Siblings of the report and tasks on its paths are candidates (rank.go). The forty
// newest of each are read and those outside the window are dropped afterwards, so when
// the newest forty were closed long ago, the open ones before them are never looked at.
func TestAttackClosedSiblingsHideOpenOnes(t *testing.T) {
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

// Severity: minor. Older than the follow-ups.
//
// "What is filed for a directory shares a path with every file below it" (withParents)
// holds one way only: a stored task for a directory is on the path of a report for a
// file in it, and a stored task for the file is not on the path of a report for the
// directory. Whether two tasks share a path depends on which was filed first.
func TestAttackDirectoryAndFileBelowIt(t *testing.T) {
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

// Severity: minor. Older than the follow-ups.
//
// Lessons come best first. A lesson filed for the very file of the task and a lesson
// filed for a directory far above it each count as one shared path, and among equals
// the newest wins: with a limit of two, the lesson about the file itself is cut in
// favour of whatever was last written about the whole tree.
func TestAttackLessonForTheFileItself(t *testing.T) {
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
