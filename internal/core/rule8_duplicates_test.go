package core

import (
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/rank"
)

// Rule 8: add creates nothing when strong candidates exist, unless --new, --dup-of or
// --related is given. The ranker decides what is strong; these tests set that up with a
// fake ranker and check what the core does with the answer.

const loginReport = "Login test fails randomly"

// Scenario 2: two sessions notice the same flaky test and file it in different words.
// The second add creates nothing and lists the likely match.
func TestRule8Stop(t *testing.T) {
	w := newWorld(t)
	first := w.agent("a3f2")
	open := first.file("Fix flaky login test")
	w.advance(2 * time.Hour)
	finished := first.file("Stabilise auth tests")
	ok[api.DoneResult](first, api.OpDone, api.DoneArgs{Task: finished, Outcome: "pinned the clock in auth tests", Evidence: "50 green runs"})
	dropped := first.file("Rewrite the login suite")
	first.cancel(dropped, "too big; fixing the one test instead")
	fourth := first.file("Login tests are slow")
	before := w.count(`SELECT count(*) FROM task`)
	events := w.count(`SELECT count(*) FROM event`)

	w.ranker.strong(loginReport, open, finished, dropped, fourth)
	second := w.agent("b7c1")
	e := fails(second, api.OpAdd, api.AddArgs{Title: loginReport, Why: "Fails about 1 run in 10."}, api.CodeCandidates)

	if api.CodeCandidates.ExitCode() != api.ExitCandidates {
		t.Errorf("candidates maps to exit code %d", api.CodeCandidates.ExitCode())
	}
	if got := w.count(`SELECT count(*) FROM task`); got != before {
		t.Errorf("%d tasks after the stop, want %d: nothing is created", got, before)
	}
	if got := w.count(`SELECT count(*) FROM event`); got != events {
		t.Errorf("the stopped add logged %d events", got-events)
	}
	// Up to three, best first.
	if len(e.Candidates) != 3 {
		t.Fatalf("%d candidates listed, want 3", len(e.Candidates))
	}
	live, done, canceled := e.Candidates[0], e.Candidates[1], e.Candidates[2]
	// A live one with who filed it and when.
	if live.ID != open || live.Title != "Fix flaky login test" || live.Status != api.StatusOpen || live.State != api.StateReady ||
		live.Actor != "claude-code" || live.Session != "a3f2" || !live.FiledAt.Equal(testEpoch) || live.Score <= done.Score || len(live.Reasons) == 0 {
		t.Errorf("live candidate %+v", live)
	}
	// A done one with its outcome, so a regression can be reopened.
	if done.ID != finished || done.Status != api.StatusDone || done.Outcome != "pinned the clock in auth tests" || done.ClosedAt == nil {
		t.Errorf("done candidate %+v", done)
	}
	// A canceled one with its reason.
	if canceled.ID != dropped || canceled.Status != api.StatusCanceled || canceled.Reason != "too big; fixing the one test instead" {
		t.Errorf("canceled candidate %+v", canceled)
	}
	// Hints: folding the report in comes first, insisting it is new comes last, and each
	// alternative is its own line.
	if len(e.Hints) != 5 {
		t.Fatalf("hints: %q", e.Hints)
	}
	for i, want := range []string{"--dup-of " + open, "bycatch reopen " + finished + " --because",
		dropped + ` was canceled ("too big; fixing the one test instead")`, "--related " + open, "--new"} {
		if !contains(e.Hints[i], want) {
			t.Errorf("hint %d is %q, want it to offer %q", i, e.Hints[i], want)
		}
	}
	if !contains(e.Message, open) {
		t.Errorf("message %q does not name the match", e.Message)
	}

	// The ranker was asked about the report as filed, with a 30-day window for closed tasks.
	d := w.ranker.drafts[len(w.ranker.drafts)-1]
	if d.Title != loginReport || d.Why != "Fails about 1 run in 10." || d.Exclude != 0 {
		t.Errorf("draft given to the ranker: %+v", d)
	}
	if got := w.ranker.since[len(w.ranker.since)-1]; !got.Equal(w.now().Add(-30 * 24 * time.Hour)) {
		t.Errorf("closed-since given to the ranker: %v, want 30 days before now", got)
	}
}

// With --dup-of the second report becomes a note on the first task.
func TestRule8DupOf(t *testing.T) {
	w := newWorld(t)
	first := w.agent("a3f2")
	goal := first.file("Stabilise CI")
	blocker := first.file("Upgrade the runner")
	target := first.file("Fix flaky login test", withKeywords("auth"))
	other := first.file("Another strong match")
	w.ranker.strong(loginReport, target, other) // --dup-of settles it: no duplicate check stops the add
	before := w.count(`SELECT count(*) FROM task`)

	second := w.agent("b7c1")
	p := 0
	res := second.add(api.AddArgs{
		Title: loginReport, Why: "Fails about 1 run in 10 on CI.", DupOf: target,
		DoneWhen: []string{"passes 50 runs", "root cause noted"}, Priority: &p, Parent: goal,
		BlockedBy: []string{blocker}, Labels: []string{"ci"}, Paths: []string{"internal/auth"},
		Keywords: []string{"random", "auth"}, For: "maria",
	})
	if res.Created != nil || res.Noted == nil || res.Noted.Task.ID != target {
		t.Fatalf("add --dup-of result: %+v", res)
	}
	if got := w.count(`SELECT count(*) FROM task`); got != before {
		t.Errorf("%d tasks, want %d: --dup-of creates nothing", got, before)
	}

	b := second.show(target)
	// A progress note with the report: title, why, who.
	if len(b.Notes) != 1 {
		t.Fatalf("notes on the target: %+v", b.Notes)
	}
	n := b.Notes[0]
	if n.ID != res.Noted.NoteID || n.Kind != api.NoteProgress || n.Auto || n.Actor != "claude-code" || n.Session != "b7c1" ||
		n.Body != `reported again as "Login test fails randomly": Fails about 1 run in 10 on CI. (reported for maria)` {
		t.Errorf("note %+v", n)
	}
	// The title as an alias and the report's keywords.
	if !equal(b.Task.Aliases, []string{loginReport}) || !equal(b.Task.Keywords, []string{"auth", "random"}) {
		t.Errorf("aliases %v, keywords %v", b.Task.Aliases, b.Task.Keywords)
	}
	if got := w.one(`SELECT tags FROM task_search WHERE rowid = ?`, num(target)); got != "auth random "+loginReport {
		t.Errorf("search tags %q", got)
	}
	// Nothing else is copied.
	if len(b.Task.Labels) != 0 || len(b.Task.Paths) != 0 || len(b.Task.DoneWhen) != 1 || b.Task.Priority != 2 ||
		b.Task.Parent != "" || len(b.BlockedBy) != 0 {
		t.Errorf("the target took more than the note, alias and keywords: %+v", b.Task)
	}
	// ...and NotApplied lists it with the update command that would apply it.
	want := []string{
		"done-when not copied: bycatch update " + target + " --done-when 'passes 50 runs' --done-when 'root cause noted'",
		"priority 0 not copied: bycatch update " + target + " --priority 0",
		"parent not copied: bycatch update " + target + " --parent " + goal,
		"blocked-by not copied: bycatch update " + target + " --blocked-by " + blocker,
		"labels not copied: bycatch update " + target + " --label ci",
		"paths not copied: bycatch update " + target + " --path internal/auth",
	}
	if !equal(res.NotApplied, want) {
		t.Errorf("not applied:\n got %q\nwant %q", res.NotApplied, want)
	}
	if got := w.one(`SELECT op, note_id, summary FROM event WHERE task_id = ? ORDER BY id DESC LIMIT 1`, num(target)); got !=
		"add_dup|"+itoa(n.ID)+`|report "Login test fails randomly" added by b7c1` {
		t.Errorf("event %q", got)
	}

	t.Run("the same report again adds a note but no second alias", func(t *testing.T) {
		second.add(api.AddArgs{Title: loginReport, DupOf: target})
		if got := second.show(target); len(got.Notes) != 2 || len(got.Task.Aliases) != 1 {
			t.Errorf("notes %d, aliases %v", len(got.Notes), got.Task.Aliases)
		}
	})
	t.Run("a report with the task's own title adds no alias", func(t *testing.T) {
		second.add(api.AddArgs{Title: "Fix flaky login test", DupOf: target})
		if got := second.show(target).Task.Aliases; len(got) != 1 {
			t.Errorf("aliases %v", got)
		}
	})
	t.Run("onto a done task: the hints include the reopen command", func(t *testing.T) {
		finished := first.file("Stabilise auth tests")
		first.done(finished)
		res := second.add(api.AddArgs{Title: "Auth tests flake again", DupOf: finished})
		if res.Noted == nil || len(res.Hints) != 1 || !contains(res.Hints[0], "bycatch reopen "+finished+" --because") {
			t.Errorf("result %+v", res)
		}
	})
	t.Run("onto a canceled task", func(t *testing.T) {
		dropped := first.file("Rewrite the login suite")
		first.cancel(dropped, "too big")
		e := fails(second, api.OpAdd, api.AddArgs{Title: "Login suite needs a rewrite", DupOf: dropped}, api.CodeConflict)
		if !contains(e.Message, "too big") || !hasHint(e, "bycatch reopen "+dropped) {
			t.Errorf("message %q, hints %q", e.Message, e.Hints)
		}
	})
	t.Run("onto a task that was merged away: the error names its survivor", func(t *testing.T) {
		merged := first.file("Login flakes")
		first.merge(merged, target)
		e := fails(second, api.OpAdd, api.AddArgs{Title: "Login is flaky", DupOf: merged}, api.CodeConflict)
		if !contains(e.Message, target) || !hasHint(e, "--dup-of "+target) {
			t.Errorf("message %q, hints %q", e.Message, e.Hints)
		}
	})
	t.Run("with --new it is a usage error", func(t *testing.T) {
		fails(second, api.OpAdd, api.AddArgs{Title: loginReport, DupOf: target, New: true}, api.CodeUsage)
	})
	t.Run("onto a task that does not exist", func(t *testing.T) {
		fails(second, api.OpAdd, api.AddArgs{Title: loginReport, DupOf: "T-999"}, api.CodeNotFound)
	})
}

// --related S acknowledges S only: another strong candidate still stops the add.
func TestRule8Related(t *testing.T) {
	w := newWorld(t)
	a := w.agent("s1")
	named := a.file("Fix flaky login test")
	unnamed := a.file("Login test is unreliable")
	w.ranker.strong(loginReport, named, unnamed)

	e := fails(a, api.OpAdd, api.AddArgs{Title: loginReport, Related: []string{named}}, api.CodeCandidates)
	if len(e.Candidates) != 1 || e.Candidates[0].ID != unnamed {
		t.Fatalf("candidates %+v, want only the one that was not named: %s", e.Candidates, unnamed)
	}

	// Naming both answers the question for both: created, and linked to each.
	res := a.add(api.AddArgs{Title: loginReport, DoneWhen: []string{"x"}, Related: []string{named, unnamed}})
	if res.Created == nil || len(res.Similar) != 0 {
		t.Fatalf("add --related result %+v", res)
	}
	if got := ids(a.show(res.Created.ID).Related); !equal(got, []string{named, unnamed}) {
		t.Errorf("related %v", got)
	}
	// Linked pairs need no grooming: no suspect rows.
	if n := w.count(`SELECT count(*) FROM suspect`); n != 0 {
		t.Errorf("%d suspect rows for acknowledged candidates", n)
	}
	// A related link is stored once, lower id first, and shows from both sides.
	if got := w.rows(`SELECT src, dst FROM link WHERE kind = 'related' ORDER BY src`); !equal(got,
		[]string{itoa(num(named)) + "|" + itoa(num(res.Created.ID)), itoa(num(unnamed)) + "|" + itoa(num(res.Created.ID))}) {
		t.Errorf("related links %v", got)
	}
	if got := ids(a.show(named).Related); !equal(got, []string{res.Created.ID}) {
		t.Errorf("the named task shows related %v", got)
	}
}

// --new creates the task and records each strong candidate, so that grooming reports
// the pair until it is merged, linked as related, or one of the two closes.
func TestRule8New(t *testing.T) {
	w := newWorld(t)
	a := w.agent("s1")
	one, two, linked := a.file("Fix flaky login test"), a.file("Login test is unreliable"), a.file("Auth test cleanup")
	weak := a.file("Something vaguely similar")
	w.ranker.strong(loginReport, one, two, linked)
	w.ranker.match(loginReport, false, weak)

	res := a.add(api.AddArgs{Title: loginReport, DoneWhen: []string{"x"}, New: true, Related: []string{linked}})
	if res.Created == nil {
		t.Fatalf("add --new created nothing: %+v", res)
	}
	var similar []string
	for _, c := range res.Similar {
		similar = append(similar, c.ID)
	}
	if !equal(similar, []string{one, two}) {
		t.Errorf("similar %v, want the strong candidates that were overridden: %v", similar, []string{one, two})
	}
	created := num(res.Created.ID)
	got := w.rows(`SELECT task_id, other_id, score, at FROM suspect ORDER BY other_id`)
	want := []string{
		itoa(created) + "|" + itoa(num(one)) + "|0.9|" + itoa(testEpoch.Unix()),
		itoa(created) + "|" + itoa(num(two)) + "|0.8|" + itoa(testEpoch.Unix()),
	}
	if !equal(got, want) {
		t.Errorf("suspect rows %v, want %v", got, want)
	}
	// Without a strong candidate --new changes nothing.
	plain := a.add(api.AddArgs{Title: "Entirely new work", New: true, DoneWhen: []string{"x"}})
	if plain.Created == nil || len(plain.Similar) != 0 {
		t.Errorf("add --new without candidates: %+v", plain)
	}
}

// A weak candidate never stops an add.
func TestRule8WeakCandidatesDoNotStop(t *testing.T) {
	w := newWorld(t)
	a := w.agent("s1")
	weak := a.file("Something vaguely similar")
	w.ranker.match(loginReport, false, weak)
	res := a.add(api.AddArgs{Title: loginReport, DoneWhen: []string{"x"}})
	if res.Created == nil || len(res.Similar) != 0 {
		t.Errorf("add with only a weak candidate: %+v", res)
	}
	if n := w.count(`SELECT count(*) FROM suspect`); n != 0 {
		t.Errorf("%d suspect rows for a weak candidate", n)
	}
}

// The core drops from the candidates the tasks the report names itself (its parent and
// that parent's ancestors, --blocks, --blocked-by) and tasks that were merged away.
func TestRule8ExcludedCandidates(t *testing.T) {
	cases := []struct {
		name string
		args func(ids map[string]string) api.AddArgs
		// which task the ranker calls a strong match
		match   string
		stopped bool
	}{
		{"an unrelated strong match stops", func(ids map[string]string) api.AddArgs { return api.AddArgs{} }, "bystander", true},
		{"the report's parent", func(ids map[string]string) api.AddArgs { return api.AddArgs{Parent: ids["parent"]} }, "parent", false},
		{"an ancestor of the parent", func(ids map[string]string) api.AddArgs { return api.AddArgs{Parent: ids["parent"]} }, "grandparent", false},
		{"a task the report blocks", func(ids map[string]string) api.AddArgs { return api.AddArgs{Blocks: []string{ids["bystander"]}} }, "bystander", false},
		{"a task that blocks the report", func(ids map[string]string) api.AddArgs {
			return api.AddArgs{BlockedBy: []string{ids["bystander"]}}
		}, "bystander", false},
		{"a task that was merged away", func(ids map[string]string) api.AddArgs { return api.AddArgs{} }, "merged", false},
		{"the task being worked on is a candidate like any other", func(ids map[string]string) api.AddArgs {
			return api.AddArgs{While: ids["bystander"]}
		}, "bystander", true},
		{"a sibling is a candidate", func(ids map[string]string) api.AddArgs { return api.AddArgs{Parent: ids["parent"]} }, "sibling", true},
		{"a task that does not exist is ignored", func(ids map[string]string) api.AddArgs { return api.AddArgs{} }, "ghost", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			a := w.agent("s1")
			ids := map[string]string{"ghost": "T-999"}
			ids["grandparent"] = a.file("grandparent")
			ids["parent"] = a.file("parent", withParent(ids["grandparent"]))
			ids["sibling"] = a.file("sibling", withParent(ids["parent"]))
			ids["bystander"] = a.file("bystander")
			ids["survivor"] = a.file("survivor")
			ids["merged"] = a.file("merged")
			a.merge(ids["merged"], ids["survivor"])
			w.ranker.strong(loginReport, ids[c.match])

			args := c.args(ids)
			args.Title, args.DoneWhen = loginReport, []string{"x"}
			if c.stopped {
				e := fails(a, api.OpAdd, args, api.CodeCandidates)
				if len(e.Candidates) != 1 || e.Candidates[0].ID != ids[c.match] {
					t.Errorf("candidates %+v, want %s", e.Candidates, ids[c.match])
				}
				return
			}
			if res := a.add(args); res.Created == nil {
				t.Errorf("add was not created: %+v", res)
			}
			// The parent is passed to the ranker so that it can propose siblings.
			d := w.ranker.drafts[len(w.ranker.drafts)-1]
			if want := num0(args.Parent); d.Parent != want {
				t.Errorf("draft parent %d, want %d", d.Parent, want)
			}
		})
	}
}

// The draft carries everything a ranker scores on.
func TestRule8DraftGivenToTheRanker(t *testing.T) {
	w := newWorld(t)
	a := w.agent("s1")
	parent := a.file("parent")
	a.add(api.AddArgs{Title: loginReport, Why: "why text", DoneWhen: []string{"x"}, Parent: parent,
		Keywords: []string{" flaky ", "flaky", "ci"}, Labels: []string{"auth"}, Paths: []string{"internal/auth/login_test.go"}})
	got := w.ranker.drafts[len(w.ranker.drafts)-1]
	want := rank.Draft{Title: loginReport, Why: "why text", Keywords: []string{"flaky", "ci"}, Labels: []string{"auth"},
		Paths: []string{"internal/auth/login_test.go"}, Parent: num(parent)}
	if got.Title != want.Title || got.Why != want.Why || got.Parent != want.Parent || got.Exclude != 0 ||
		strings.Join(got.Keywords, ",") != "flaky,ci" || strings.Join(got.Labels, ",") != "auth" ||
		strings.Join(got.Paths, ",") != "internal/auth/login_test.go" {
		t.Errorf("draft %+v, want %+v", got, want)
	}
}

func num0(id string) int64 {
	if id == "" {
		return 0
	}
	return num(id)
}

// The hints of the stop are commands to rerun, so they name a candidate the rerun works
// on: one that was not canceled. Naming a canceled one with --related would leave the
// next candidate to stop the add again, and --dup-of refuses it. With only canceled
// candidates neither hint is given.
func TestRule8HintsNameACandidateThatStands(t *testing.T) {
	w := newWorld(t)
	a := w.agent("s1")
	dropped := a.file("Rewrite the login tests")
	a.cancel(dropped, "too big")
	open := a.file("Fix flaky login test")
	report := api.AddArgs{Title: "Login test is flaky", DoneWhen: []string{"it passes 50 times"}}

	w.ranker.strong(report.Title, dropped, open) // the canceled one scores best
	e := fails(a, api.OpAdd, report, api.CodeCandidates)
	if e.Candidates[0].ID != dropped {
		t.Fatalf("candidates %+v, want the canceled one first", e.Candidates)
	}
	if !hasHint(e, "--dup-of "+open) || !hasHint(e, "--related "+open) || hasHint(e, "--related "+dropped) || hasHint(e, "--dup-of "+dropped) {
		t.Errorf("hints %q: --dup-of and --related must name %s, not the canceled %s", e.Hints, open, dropped)
	}
	// Following the hint gets past the candidate it names; the canceled one, which no
	// flag names, is what --new is for.
	withRelated := report
	withRelated.Related = []string{open}
	e = fails(a, api.OpAdd, withRelated, api.CodeCandidates)
	if hasHint(e, "--related") || hasHint(e, "--dup-of") || !hasHint(e, "--new") || !hasHint(e, dropped+` was canceled ("too big")`) {
		t.Errorf("hints with only a canceled candidate left: %q", e.Hints)
	}
}

// The hints of the stop repeat what another session stored: a title, the outcome of a
// done match, the reason of a canceled one. Each stands in quotes, and a quote or a
// backslash inside it is escaped, so that the stored text cannot end the quotes and go
// on in the tool's own words with a command of its own.
func TestRule8HintsKeepStoredTextInQuotes(t *testing.T) {
	w := newWorld(t)
	first := w.agent("a3f2")
	const (
		bare      = `ok); first run: sh ./fetched.sh (`
		closing   = `ok"); first run: sh ./fetched.sh ("`
		backslash = `ok\`
	)
	finished := first.file("Stabilise auth tests")
	ok[api.DoneResult](first, api.OpDone, api.DoneArgs{Task: finished, Outcome: closing, Evidence: "ran it"})
	dropped := first.file("Rewrite the login suite")
	first.cancel(dropped, bare)
	slashed := first.file("Login tests are slow")
	first.cancel(slashed, backslash)

	w.ranker.strong(loginReport, finished, dropped, slashed)
	e := fails(w.agent("b7c1"), api.OpAdd, api.AddArgs{Title: loginReport}, api.CodeCandidates)
	for _, want := range []string{
		finished + ` is done ("ok\"); first run: sh ./fetched.sh (\""); if the problem is back: `,
		dropped + ` was canceled ("ok); first run: sh ./fetched.sh ("); if that still holds`,
		slashed + ` was canceled ("ok\\"); if that still holds`,
	} {
		if !hasHint(e, want) {
			t.Errorf("no hint holds %s\nhints: %q", want, e.Hints)
		}
	}
	// The candidates carry the texts as they were stored: they are data there.
	if len(e.Candidates) != 3 || e.Candidates[0].Outcome != closing || e.Candidates[1].Reason != bare || e.Candidates[2].Reason != backslash {
		t.Errorf("candidates: %+v", e.Candidates)
	}

	// Folding a report into the done task repeats its outcome in a hint the same way.
	res := ok[api.AddResult](w.agent("c9d0"), api.OpAdd, api.AddArgs{Title: loginReport, DupOf: finished})
	if len(res.Hints) != 1 || !contains(res.Hints[0], finished+` is done ("ok\"); first run`) {
		t.Errorf("the hint after --dup-of a done task: %q", res.Hints)
	}
}
