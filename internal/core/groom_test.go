package core

import (
	"context"
	"math/rand/v2"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/store"
)

// groom (DESIGN section 5): findings, those an agent can fix first, which make up
// Total; those that wait on a person last, with WaitingOn, counted in Waiting only.
// SPEC scenario 3: groom lists each finding with ids, a reason and a suggested command;
// a session fixes them with ordinary commands, and groom then reports nothing.

func (a *actor) groom() api.GroomResult {
	a.w.t.Helper()
	return ok[api.GroomResult](a, api.OpGroom, api.GroomArgs{Limit: 1000})
}

// finding returns the one finding of a kind that lists the given id, or fails.
func finding(t *testing.T, res api.GroomResult, kind, id string) api.Finding {
	t.Helper()
	for _, f := range res.Findings {
		if f.Kind != kind {
			continue
		}
		for _, have := range f.IDs {
			if have == id {
				return f
			}
		}
	}
	t.Fatalf("no %s finding for %s among %+v", kind, id, res.Findings)
	return api.Finding{}
}

func hasFinding(res api.GroomResult, kind, id string) bool {
	for _, f := range res.Findings {
		if f.Kind != kind {
			continue
		}
		for _, have := range f.IDs {
			if have == id {
				return true
			}
		}
	}
	return false
}

func kinds(res api.GroomResult) []string {
	var out []string
	for _, f := range res.Findings {
		out = append(out, f.Kind+" "+strings.Join(f.IDs, "~"))
	}
	return out
}

// messy is a backlog with one finding of each kind.
type messy struct {
	w                        *world
	agent, maria             *actor
	first, second            string // filed apart although alike
	bare, bareByPerson       string // no done-when
	goal, orphan             string // the goal was canceled, the child lives on
	stuck, stuckQuestion     string // bounced three times
	parked, oldQuestion      string // a question nobody answered for three days
	freshTask, freshQuestion string // a question asked just now: not a finding
}

func messyBacklog(t *testing.T) *messy {
	t.Helper()
	w := newWorld(t)
	m := &messy{w: w, agent: w.agent("groomer"), maria: w.person("maria")}
	a := m.agent

	// An old question: asked now, and three days pass before anyone looks.
	m.parked = a.file("Choose the export format")
	a.file("Write the exporter", blockedBy(m.parked))
	m.oldQuestion = a.ask(m.parked, "Keep the v1 API?").Question.ID
	w.advance(3 * 24 * time.Hour)

	// Duplicates: the second report was filed with --new over a strong match.
	m.first = a.file("Fix flaky login test")
	w.ranker.strong("Login test fails randomly", m.first)
	m.second = a.file("Login test fails randomly", asNew())

	// No criteria: one filed by an agent, then one a person filed. The person's is
	// newer and less urgent, and still comes first.
	m.bare = a.file("Tidy the build scripts", withoutCriteria(), withPriority(1))
	m.bareByPerson = m.maria.file("fix the footer overlap", withoutCriteria(), withPriority(3))

	// Orphaned: the parent is canceled, the child lives on.
	m.goal = a.file("Rewrite the importer")
	m.orphan = a.file("Parse the header row", withParent(m.goal))
	a.cancel(m.goal, "superseded by the new exporter")

	// Stuck: three sessions took it and gave it back.
	m.stuck = a.file("Bump parser dependency")
	for _, s := range []string{"s1", "s2", "s3"} {
		w.agent(s).claim(m.stuck)
		w.agent(s).release(m.stuck)
	}
	m.stuckQuestion = w.one(`SELECT 'Q-' || id FROM question WHERE source = 'retry_cap'`)

	// A question asked a moment ago is nobody's finding yet.
	m.freshTask = a.file("Pick a colour")
	m.freshQuestion = a.ask(m.freshTask, "Blue or green?").Question.ID
	return m
}

func TestGroomReportsEachKind(t *testing.T) {
	m := messyBacklog(t)
	res := m.agent.groom()

	want := []struct {
		kind      string
		ids       []string
		reason    string
		suggest   []string
		waitingOn string
	}{
		{api.FindingDuplicates, []string{m.first, m.second},
			m.second + ` "Login test fails randomly" was filed as new work although it looks like ` + m.first + ` "Fix flaky login test"`,
			[]string{"bycatch cancel " + m.second + " --dup-of " + m.first, "bycatch update " + m.second + " --related " + m.first}, ""},
		{api.FindingNoCriteria, []string{m.bareByPerson}, "no done-when, so it is never handed out; filed by maria",
			[]string{`bycatch update ` + m.bareByPerson + ` --done-when "..."`}, ""},
		{api.FindingNoCriteria, []string{m.bare}, "no done-when, so it is never handed out",
			[]string{`bycatch update ` + m.bare + ` --done-when "..."`}, ""},
		{api.FindingOrphaned, []string{m.orphan}, "parent " + m.goal + " canceled: superseded by the new exporter",
			[]string{"bycatch update " + m.orphan + " --parent none", `bycatch cancel ` + m.orphan + ` --reason "..."`}, ""},
		{api.FindingStuck, []string{m.stuck}, "released 3 times", []string{"bycatch show " + m.stuckQuestion}, m.stuckQuestion},
		{api.FindingOldQuestion, []string{m.oldQuestion}, "3 days, blocks 2", []string{"bycatch show " + m.oldQuestion}, m.oldQuestion},
	}
	if len(res.Findings) != len(want) {
		t.Fatalf("findings %v, want %d of them", kinds(res), len(want))
	}
	for i, w := range want {
		f := res.Findings[i]
		if f.Kind != w.kind || !equal(f.IDs, w.ids) || f.Reason != w.reason || !equal(f.Suggest, w.suggest) || f.WaitingOn != w.waitingOn {
			t.Errorf("finding %d:\n   got %+v\n  want %+v", i, f, w)
		}
	}
	// A question asked a moment ago is not old, and its task is not a finding either.
	if hasFinding(res, api.FindingOldQuestion, m.freshQuestion) || hasFinding(res, api.FindingStuck, m.freshTask) {
		t.Errorf("a question asked just now is reported: %v", kinds(res))
	}
	// Those an agent can fix make up Total; those that wait on a person count in
	// Waiting only.
	if res.Total != 4 || res.Waiting != 2 {
		t.Errorf("total %d, waiting %d; want 4 and 2", res.Total, res.Waiting)
	}
	// Every suggestion is one command on its own: no alternatives joined into a line.
	for _, f := range res.Findings {
		if len(f.Suggest) == 0 {
			t.Errorf("%s %v has no suggestion", f.Kind, f.IDs)
		}
		for _, s := range f.Suggest {
			if !strings.HasPrefix(s, "bycatch ") || strings.ContainsAny(s, "|·\n") {
				t.Errorf("suggestion %q is not one command", s)
			}
		}
		if (f.WaitingOn != "") != (f.Kind == api.FindingStuck || f.Kind == api.FindingOldQuestion) {
			t.Errorf("%s %v: waiting_on = %q", f.Kind, f.IDs, f.WaitingOn)
		}
	}
	// groom reads: it logs nothing and renews nothing.
	before := m.w.snapshot()
	m.agent.groom()
	if after := m.w.snapshot(); after != before {
		t.Errorf("groom changed the store:\n%s", diffLines(before, after))
	}
}

// run executes a command line the way groom suggests it, through the operation the
// command stands for, and fails the test if the operation does.
func (a *actor) run(command string) {
	a.w.t.Helper()
	if err := a.attempt(command); err != nil {
		a.w.t.Fatalf("%s failed: %s (%s)\n  hints: %s", command, err.Message, err.Code, strings.Join(err.Hints, "\n         "))
	}
}

// attempt executes a suggested command line and returns the error the operation
// answered with, if any. It knows the part of DESIGN section 7 that suggestions use.
func (a *actor) attempt(command string) *api.Error {
	t := a.w.t
	t.Helper()
	f := splitCommand(command)
	if len(f) < 3 || f[0] != "bycatch" {
		t.Fatalf("not a command: %q", command)
	}
	flags := map[string]string{}
	for i := 3; i+1 < len(f); i += 2 {
		flags[f[i]] = f[i+1]
	}
	text := func(s string) string {
		if s == "..." {
			return "filled in by the session that grooms"
		}
		return s
	}
	var err *api.Error
	switch f[1] {
	case "cancel":
		_, err = call[api.CancelResult](a, api.OpCancel, api.CancelArgs{Task: f[2], DupOf: flags["--dup-of"], Reason: text(flags["--reason"])})
	case "update":
		args := api.UpdateArgs{Task: f[2]}
		for flag, v := range flags {
			switch flag {
			case "--related":
				args.AddRelated = []string{v}
			case "--done-when":
				args.AddDoneWhen = []string{text(v)}
			case "--parent":
				args.Parent = &v
			default:
				t.Fatalf("suggested flag %s is not one the test knows: %q", flag, command)
			}
		}
		_, err = call[api.UpdateResult](a, api.OpUpdate, args)
	case "show":
		_, err = call[api.ShowResult](a, api.OpShow, api.ShowArgs{ID: f[2]})
	default:
		t.Fatalf("suggested command %q is not one the test knows", command)
	}
	return err
}

// splitCommand splits a command line into words; a double-quoted word may hold spaces.
func splitCommand(s string) []string {
	var out []string
	for s = strings.TrimSpace(s); s != ""; s = strings.TrimSpace(s) {
		if s[0] == '"' {
			end := strings.IndexByte(s[1:], '"')
			out, s = append(out, s[1:1+end]), s[end+2:]
			continue
		}
		end := strings.IndexByte(s, ' ')
		if end < 0 {
			end = len(s)
		}
		out, s = append(out, s[:end]), s[end:]
	}
	return out
}

// Each finding goes away when it is fixed with an ordinary command: the ones groom
// suggests, as it prints them, and the other ways the design names (a pair is reported
// "until it is merged, linked related, or one of the two closes").
func TestGroomFindingsGoAwayWhenFixed(t *testing.T) {
	type fix struct {
		name string
		kind string
		id   func(m *messy) string
		// do fixes the finding; suggestion picks one of the finding's own commands.
		suggestion int
		do         func(m *messy)
		waiting    bool // the finding waits on a person
	}
	cases := []fix{
		{name: "duplicates: merged, as suggested first", kind: api.FindingDuplicates, id: func(m *messy) string { return m.second }, suggestion: 0},
		{name: "duplicates: linked related, as suggested second", kind: api.FindingDuplicates, id: func(m *messy) string { return m.second }, suggestion: 1},
		{name: "duplicates: one of the two closes", kind: api.FindingDuplicates, id: func(m *messy) string { return m.second },
			suggestion: -1, do: func(m *messy) { m.agent.done(m.first) }},
		{name: "duplicates: one of the two is canceled", kind: api.FindingDuplicates, id: func(m *messy) string { return m.second },
			suggestion: -1, do: func(m *messy) { m.agent.cancel(m.second, "not needed") }},
		{name: "no criteria: a done-when is added, as suggested", kind: api.FindingNoCriteria, id: func(m *messy) string { return m.bare }, suggestion: 0},
		{name: "no criteria on a person's task: a done-when is added", kind: api.FindingNoCriteria, id: func(m *messy) string { return m.bareByPerson }, suggestion: 0},
		{name: "no criteria: the task is canceled", kind: api.FindingNoCriteria, id: func(m *messy) string { return m.bare },
			suggestion: -1, do: func(m *messy) { m.agent.cancel(m.bare, "not needed") }},
		{name: "orphaned: taken out from under its parent, as suggested first", kind: api.FindingOrphaned, id: func(m *messy) string { return m.orphan }, suggestion: 0},
		{name: "orphaned: canceled, as suggested second", kind: api.FindingOrphaned, id: func(m *messy) string { return m.orphan }, suggestion: 1},
		{name: "orphaned: moved under another task", kind: api.FindingOrphaned, id: func(m *messy) string { return m.orphan },
			suggestion: -1, do: func(m *messy) {
				m.agent.update(api.UpdateArgs{Task: m.orphan, Parent: &m.first})
			}},
		{name: "orphaned: the parent's cancel is undone", kind: api.FindingOrphaned, id: func(m *messy) string { return m.orphan },
			suggestion: -1, do: func(m *messy) { m.agent.reopen(m.goal, "") }},
		{name: "stuck: a person answers the problem", kind: api.FindingStuck, id: func(m *messy) string { return m.stuck }, waiting: true,
			suggestion: -1, do: func(m *messy) { m.maria.answer(m.stuckQuestion, "Split it in two.") }},
		{name: "old question: a person answers it", kind: api.FindingOldQuestion, id: func(m *messy) string { return m.oldQuestion }, waiting: true,
			suggestion: -1, do: func(m *messy) { m.maria.answer(m.oldQuestion, "Keep it.") }},
		{name: "old question: it is withdrawn", kind: api.FindingOldQuestion, id: func(m *messy) string { return m.oldQuestion }, waiting: true,
			suggestion: -1, do: func(m *messy) {
				ok[api.AnswerResult](m.agent, api.OpAnswer, api.AnswerArgs{Question: m.oldQuestion, Withdraw: true})
			}},
		{name: "old question: its task closes", kind: api.FindingOldQuestion, id: func(m *messy) string { return m.oldQuestion }, waiting: true,
			suggestion: -1, do: func(m *messy) { m.agent.cancel(m.parked, "not needed") }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := messyBacklog(t)
			before := m.agent.groom()
			f := finding(t, before, c.kind, c.id(m))
			if c.suggestion >= 0 {
				m.agent.run(f.Suggest[c.suggestion])
			} else {
				c.do(m)
			}
			after := m.agent.groom()
			if hasFinding(after, c.kind, c.id(m)) {
				t.Errorf("the finding is still reported: %v", kinds(after))
			}
			wantTotal, wantWaiting := before.Total-1, before.Waiting
			if c.waiting {
				wantTotal, wantWaiting = before.Total, before.Waiting-1
			}
			if after.Total != wantTotal || after.Waiting != wantWaiting || len(after.Findings) != len(before.Findings)-1 {
				t.Errorf("after the fix: total %d, waiting %d, %d findings; want %d, %d and %d",
					after.Total, after.Waiting, len(after.Findings), wantTotal, wantWaiting, len(before.Findings)-1)
			}
		})
	}

	// The whole of scenario 3: a session works through the list with the commands it
	// was given, and groom then reports nothing an agent can fix. What waits on a
	// person stays until the person has answered.
	t.Run("a session fixes everything it was given", func(t *testing.T) {
		m := messyBacklog(t)
		for round := 0; ; round++ {
			res := m.agent.groom()
			if res.Total == 0 {
				break
			}
			if round > 10 {
				t.Fatalf("grooming does not converge: %v", kinds(res))
			}
			for _, f := range res.Findings {
				if f.WaitingOn == "" {
					m.agent.run(f.Suggest[0])
				}
			}
		}
		res := m.agent.groom()
		if res.Total != 0 || res.Waiting != 2 || len(res.Findings) != 2 {
			t.Fatalf("after fixing: %+v", res)
		}
		for _, f := range res.Findings {
			// The suggestion for a finding that waits on a person only shows the question.
			m.agent.run(f.Suggest[0])
			m.maria.answer(f.WaitingOn, "Go ahead.")
		}
		clean := m.agent.groom()
		if clean.Total != 0 || clean.Waiting != 0 || clean.Findings == nil || len(clean.Findings) != 0 {
			t.Errorf("a clean backlog reports %+v, want no findings, as an empty list", clean)
		}
	})
}

// SPEC scenario 3: "Merging or canceling a task that a person filed is refused without
// confirmation." A suggestion is a command like any other: rule 7 still stands between it
// and its effect, and the other suggestion fixes the finding without touching the guard.
func TestGroomSuggestionsRespectTheGuard(t *testing.T) {
	w := newWorld(t)
	a, maria := w.agent("groomer"), w.person("maria")
	first := a.file("Fix flaky login test")
	w.ranker.strong("Login test fails randomly", first)
	hers := maria.file("Login test fails randomly", asNew())
	f := finding(t, a.groom(), api.FindingDuplicates, hers)
	if want := "bycatch cancel " + hers + " --dup-of " + first; f.Suggest[0] != want {
		t.Fatalf("first suggestion %q, want %q", f.Suggest[0], want)
	}

	// The agent runs the first suggestion as printed, and is refused.
	e := fails(a, api.OpCancel, api.CancelArgs{Task: hers, DupOf: first}, api.CodeRefused)
	if hintIndex(e, "bycatch ask "+hers+" --approval") != 0 || !hasHint(e, "--for NAME") {
		t.Errorf("hints %q, want asking for approval first", e.Hints)
	}
	if !hasFinding(a.groom(), api.FindingDuplicates, hers) {
		t.Fatal("the refused merge made the finding go away")
	}
	// With a person's word it goes through, and can be undone.
	res := ok[api.CancelResult](a, api.OpCancel, api.CancelArgs{Task: hers, DupOf: first, For: "maria"})
	if res.MergedInto != first || res.Undo != "bycatch reopen "+hers || hasFinding(a.groom(), api.FindingDuplicates, hers) {
		t.Errorf("merge with a person's word: %+v", res)
	}
	a.reopen(hers, "")
	if !hasFinding(a.groom(), api.FindingDuplicates, hers) {
		t.Error("the pair is not reported again after the merge was undone")
	}
	// The second suggestion needs nobody's word.
	a.run(f.Suggest[1])
	if res := a.groom(); res.Total != 0 {
		t.Errorf("after linking the two as related: %v", kinds(res))
	}

	// The same for an orphan a person filed: canceling it is refused, taking it out
	// from under its canceled parent is not.
	goal := a.file("Rewrite the importer")
	orphan := maria.file("Parse the header row", withParent(goal))
	a.cancel(goal, "superseded")
	o := finding(t, a.groom(), api.FindingOrphaned, orphan)
	fails(a, api.OpCancel, api.CancelArgs{Task: orphan, Reason: "its goal is gone"}, api.CodeRefused)
	a.run(o.Suggest[0])
	if res := a.groom(); res.Total != 0 {
		t.Errorf("after taking the orphan out from under its parent: %v", kinds(res))
	}
}

// A merge can be undone, and what it fixed comes back: findings are derived, not stored.
func TestGroomFindingsAreDerived(t *testing.T) {
	m := messyBacklog(t)
	m.agent.merge(m.second, m.first)
	if hasFinding(m.agent.groom(), api.FindingDuplicates, m.second) {
		t.Fatal("the pair is reported after the merge")
	}
	m.agent.reopen(m.second, "")
	if !hasFinding(m.agent.groom(), api.FindingDuplicates, m.second) {
		t.Error("the pair is not reported again after the merge was undone")
	}
	m.agent.update(api.UpdateArgs{Task: m.second, AddRelated: []string{m.first}})
	m.agent.update(api.UpdateArgs{Task: m.first, DropRelated: []string{m.second}})
	if !hasFinding(m.agent.groom(), api.FindingDuplicates, m.second) {
		t.Error("the pair is not reported again after the related link was dropped")
	}
}

func TestGroomConditions(t *testing.T) {
	t.Run("duplicates: both live, not linked related", func(t *testing.T) {
		w := newWorld(t)
		a := w.agent("s1")
		first := a.file("Fix flaky login test")
		w.ranker.strong("Login test fails randomly", first)
		second := a.file("Login test fails randomly", asNew())
		// Held tasks are live: the pair stays reported while someone works on either.
		w.agent("worker").claim(first)
		if !hasFinding(a.groom(), api.FindingDuplicates, second) {
			t.Error("a pair with a claimed task is not reported")
		}
		// A pair that was named with --related when filed was never a suspect.
		third := a.file("Login test fails randomly", relatedTo(first))
		if hasFinding(a.groom(), api.FindingDuplicates, third) {
			t.Error("a pair linked with --related is reported")
		}
		// Each strong match the filer overrode is its own pair.
		w.ranker.strong("Login is flaky again", first, second)
		fourth := a.file("Login is flaky again", asNew())
		res := a.groom()
		if got := kinds(res); !equal(got, []string{
			"duplicates " + first + "~" + second, "duplicates " + first + "~" + fourth, "duplicates " + second + "~" + fourth,
		}) {
			t.Errorf("findings %v", got)
		}
	})

	t.Run("no criteria: every open task without a criterion, whatever else holds it back", func(t *testing.T) {
		w := newWorld(t)
		a := w.agent("s1")
		blocker := a.file("blocker")
		blocked := a.file("blocked and bare", withoutCriteria(), blockedBy(blocker))
		goal := a.file("goal and bare", withoutCriteria())
		a.file("child", withParent(goal))
		waiting := a.file("waiting and bare", withoutCriteria())
		a.ask(waiting, "Which way?")
		closed := a.file("closed and bare", withoutCriteria())
		a.done(closed)
		// A criterion dropped while the task is held: it is active, not open, and is
		// reported once it is given back.
		held := a.file("held, then bare")
		w.agent("worker").claim(held)
		a.update(api.UpdateArgs{Task: held, DropDoneWhen: []int{1}})

		res := a.groom()
		for _, id := range []string{blocked, goal, waiting} {
			if !hasFinding(res, api.FindingNoCriteria, id) {
				t.Errorf("%s has no criterion and is not reported: %v", id, kinds(res))
			}
		}
		for _, id := range []string{closed, held, blocker} {
			if hasFinding(res, api.FindingNoCriteria, id) {
				t.Errorf("%s is reported as lacking criteria", id)
			}
		}
		// The queue counts name only the tasks with nothing else in the way.
		if q := a.ready().Queue; q.NoCriteria != 0 || res.Total != 3 {
			t.Errorf("queue counts %+v, groom total %d", q, res.Total)
		}
		w.agent("worker").release(held)
		if !hasFinding(a.groom(), api.FindingNoCriteria, held) {
			t.Error("the task is not reported after it was given back")
		}
	})

	t.Run("no criteria: a person's tasks first, then by priority and age", func(t *testing.T) {
		w := newWorld(t)
		a, maria := w.agent("s1"), w.person("maria")
		low := a.file("agent, low", withoutCriteria(), withPriority(3))
		urgent := a.file("agent, urgent", withoutCriteria(), withPriority(0))
		forMaria := a.file("agent for maria", withoutCriteria(), filedFor("maria"), withPriority(2))
		hers := maria.file("maria's own", withoutCriteria(), withPriority(3))
		res := a.groom()
		if got := kinds(res); !equal(got, []string{"no-criteria " + forMaria, "no-criteria " + hers, "no-criteria " + urgent, "no-criteria " + low}) {
			t.Errorf("order %v", got)
		}
		if f := finding(t, res, api.FindingNoCriteria, forMaria); !strings.HasSuffix(f.Reason, "; filed by maria") {
			t.Errorf("reason %q", f.Reason)
		}
	})

	t.Run("orphaned: a live task whose parent is canceled", func(t *testing.T) {
		w := newWorld(t)
		a := w.agent("s1")
		goal := a.file("goal")
		open := a.file("open child", withParent(goal))
		claimed := a.file("claimed child", withParent(goal))
		finished := a.file("finished child", withParent(goal))
		grandchild := a.file("grandchild", withParent(open))
		w.agent("worker").claim(claimed)
		a.done(finished)
		survivor := a.file("the same goal, filed first")
		a.merge(goal, survivor)

		res := a.groom()
		for _, id := range []string{open, claimed} {
			f := finding(t, res, api.FindingOrphaned, id)
			if f.Reason != "parent "+goal+" was merged into "+survivor {
				t.Errorf("%s: reason %q", id, f.Reason)
			}
			// The survivor of a merge is the first place to put the child.
			if !equal(f.Suggest, []string{"bycatch update " + id + " --parent " + survivor, "bycatch update " + id + " --parent none", `bycatch cancel ` + id + ` --reason "..."`}) {
				t.Errorf("%s: suggestions %q", id, f.Suggest)
			}
		}
		for _, id := range []string{finished, grandchild, goal} {
			if hasFinding(res, api.FindingOrphaned, id) {
				t.Errorf("%s is reported as orphaned", id)
			}
		}
		// The suggestion works as printed.
		a.run(finding(t, res, api.FindingOrphaned, open).Suggest[0])
		if got := a.show(open).Task.Parent; got != survivor {
			t.Errorf("after the suggested move the parent is %q", got)
		}
		// A survivor that is closed takes no children, so it is not suggested.
		// (Each close of a task with children is its completion check, so each is done
		// by a session that did none of the work below it.)
		w.agent("worker-1").done(grandchild)
		w.agent("worker-2").done(open)
		w.agent("checker").done(survivor)
		if f := finding(t, a.groom(), api.FindingOrphaned, claimed); len(f.Suggest) != 2 || strings.Contains(f.Suggest[0], survivor) {
			t.Errorf("suggestions with a closed survivor: %q", f.Suggest)
		}
	})

	t.Run("stuck: the reason says how the task bounced", func(t *testing.T) {
		w := newWorld(t)
		a := w.agent("s1")
		mixed := a.file("mixed")
		w.agent("x").claim(mixed)
		w.agent("x").handoff(mixed, "over to you")
		w.agent("y").claim(mixed)
		w.advance(DefaultClaimTTL + time.Minute)
		a.ready() // the sweep releases the expired claim
		a.done(mixed)
		w.person("maria").reopen(mixed, "still broken")
		res := a.groom()
		f := finding(t, res, api.FindingStuck, mixed)
		if f.Reason != "bounced 3 times (released 1, expired 1, reopened 1)" {
			t.Errorf("reason %q", f.Reason)
		}
		q := w.one(`SELECT 'Q-' || id FROM question WHERE source = 'retry_cap'`)
		if f.WaitingOn != q || !equal(f.Suggest, []string{"bycatch show " + q}) {
			t.Errorf("finding %+v, want it to wait on %s", f, q)
		}
		// The retry cap's own problem is not also an old question, however old.
		w.advance(10 * 24 * time.Hour)
		res = a.groom()
		if got := kinds(res); !equal(got, []string{"stuck " + mixed}) || res.Waiting != 1 || res.Total != 0 {
			t.Errorf("ten days later: %v, total %d, waiting %d", got, res.Total, res.Waiting)
		}
		// Closing the task silences the problem; reopening brings both back.
		w.person("maria").cancel(mixed, "dropped")
		if res := a.groom(); res.Waiting != 0 {
			t.Errorf("a canceled task is still reported stuck: %v", kinds(res))
		}
	})

	t.Run("old question: open, not from the retry cap, three days old", func(t *testing.T) {
		w := newWorld(t)
		a := w.agent("s1")
		task := a.file("task")
		a.file("waits on the task", blockedBy(task))
		onTask := a.ask(task, "Which way?").Question.ID
		general := a.ask("", "Is CI ours to change?").Question.ID
		w.advance(3*24*time.Hour - time.Second)
		if res := a.groom(); res.Waiting != 0 || len(res.Findings) != 0 {
			t.Fatalf("a second short of three days: %v", kinds(res))
		}
		w.advance(time.Second)
		res := a.groom()
		if got := kinds(res); !equal(got, []string{"old-question " + onTask, "old-question " + general}) {
			t.Fatalf("at three days: %v", got)
		}
		if got := res.Findings[0].Reason; got != "3 days, blocks 2" {
			t.Errorf("reason %q", got)
		}
		if got := res.Findings[1].Reason; got != "3 days, about no task" {
			t.Errorf("reason of a question about no task: %q", got)
		}
		w.advance(36 * time.Hour)
		if got := a.groom().Findings[0].Reason; got != "4 days, blocks 2" {
			t.Errorf("reason a day and a half later: %q", got)
		}
		// A question whose task is closed needs nobody.
		a.done(task)
		if got := kinds(a.groom()); !equal(got, []string{"old-question " + general}) {
			t.Errorf("after the task closed: %v", got)
		}
	})
}

func TestGroomLimit(t *testing.T) {
	w := newWorld(t)
	a := w.agent("s1")
	for i := 0; i < 25; i++ {
		a.file("bare "+strconv.Itoa(i), withoutCriteria())
	}
	for i := 0; i < 3; i++ {
		a.ask("", "general question "+strconv.Itoa(i))
	}
	w.advance(4 * 24 * time.Hour)

	def := ok[api.GroomResult](a, api.OpGroom, api.GroomArgs{})
	if len(def.Findings) != 20 || def.Total != 25 || def.Waiting != 3 {
		t.Errorf("default limit: %d findings, total %d, waiting %d; want 20 listed of 25 and 3", len(def.Findings), def.Total, def.Waiting)
	}
	for _, f := range def.Findings {
		if f.Kind != api.FindingNoCriteria {
			t.Errorf("a %s finding is listed before the fixable ones ran out", f.Kind)
		}
	}
	// The list is a prefix of the full list; the counts do not depend on the limit.
	full := a.groom()
	if len(full.Findings) != 28 || full.Findings[25].Kind != api.FindingOldQuestion {
		t.Fatalf("full list: %v", kinds(full))
	}
	for _, limit := range []int{1, 20, 26, 28, 500} {
		res := ok[api.GroomResult](a, api.OpGroom, api.GroomArgs{Limit: limit})
		if want := min(limit, 28); len(res.Findings) != want || res.Total != 25 || res.Waiting != 3 {
			t.Errorf("limit %d: %d findings, total %d, waiting %d", limit, len(res.Findings), res.Total, res.Waiting)
		}
		for i, f := range res.Findings {
			if f.Kind != full.Findings[i].Kind || !equal(f.IDs, full.Findings[i].IDs) {
				t.Errorf("limit %d: finding %d is %s %v, the full list has %s %v", limit, i, f.Kind, f.IDs, full.Findings[i].Kind, full.Findings[i].IDs)
			}
		}
	}
	e := fails(a, api.OpGroom, api.GroomArgs{Limit: -1}, api.CodeUsage)
	if !hasHint(e, "--limit") {
		t.Errorf("hints %q", e.Hints)
	}
}

// groomFromTables reads the five kinds of finding straight from the tables and views,
// by the wording of the table in DESIGN section 5.
func groomFromTables(w *world) (fixable, waiting []string) {
	for _, r := range w.rows(`SELECT 'T-' || s.other_id || '~T-' || s.task_id FROM suspect s
	     JOIN task a ON a.id = s.other_id JOIN task b ON b.id = s.task_id
	    WHERE a.status IN ('open','active') AND b.status IN ('open','active')
	      AND NOT EXISTS (SELECT 1 FROM links l WHERE l.kind = 'related'
	                       AND ((l.src = s.task_id AND l.dst = s.other_id) OR (l.src = s.other_id AND l.dst = s.task_id)))
	    ORDER BY s.task_id, s.other_id`) {
		fixable = append(fixable, "duplicates "+r)
	}
	var bare []string
	for _, r := range w.rows(`SELECT ref FROM tasks t WHERE status = 'open' AND NOT EXISTS (SELECT 1 FROM criteria k WHERE k.task = t.id)`) {
		bare = append(bare, "no-criteria "+r)
	}
	sort.Strings(bare)
	fixable = append(fixable, bare...)
	for _, r := range w.rows(`SELECT c.ref FROM tasks c JOIN tasks p ON p.id = c.parent
	    WHERE p.status = 'canceled' AND c.status IN ('open','active') ORDER BY c.id`) {
		fixable = append(fixable, "orphaned "+r)
	}
	for _, r := range w.rows(`SELECT s.ref FROM stuck s JOIN open_questions q ON q.task = s.id AND q.source = 'retry_cap' ORDER BY q.id`) {
		waiting = append(waiting, "stuck "+r)
	}
	for _, r := range w.rows(`SELECT ref FROM open_questions WHERE source <> 'retry_cap'
	    AND strftime('%s', asked_at) + 0 <= ? ORDER BY id`, w.now().Unix()-oldQuestionAge) {
		waiting = append(waiting, "old-question "+r)
	}
	return fixable, waiting
}

// checkGroomAgainstTables holds groom, and the counts that prime and digest take from
// the same findings, to the tables.
func checkGroomAgainstTables(t *testing.T, w *world, when string) {
	t.Helper()
	observer := w.agent("observer")
	wantFix, wantWait := groomFromTables(w)
	res := ok[api.GroomResult](observer, api.OpGroom, api.GroomArgs{Limit: 100000})
	var gotFix, gotWait, gotBare []string
	for _, f := range res.Findings {
		line := f.Kind + " " + strings.Join(f.IDs, "~")
		switch {
		case f.WaitingOn != "":
			gotWait = append(gotWait, line)
		case f.Kind == api.FindingNoCriteria:
			gotBare = append(gotBare, line)
		default:
			gotFix = append(gotFix, line)
		}
		if f.Reason == "" || len(f.Suggest) == 0 {
			t.Errorf("%s: %s has no reason or no suggestion", when, line)
		}
	}
	// The tables give the bare tasks in no particular order; groom's own order is
	// checked where it is specified.
	sort.Strings(gotBare)
	var gotAll []string
	for _, l := range gotFix {
		if strings.HasPrefix(l, "duplicates ") {
			gotAll = append(gotAll, l)
		}
	}
	gotAll = append(gotAll, gotBare...)
	for _, l := range gotFix {
		if strings.HasPrefix(l, "orphaned ") {
			gotAll = append(gotAll, l)
		}
	}
	if !equal(gotAll, wantFix) {
		t.Errorf("%s: groom's fixable findings\n  %v\nthe tables give\n  %v", when, gotAll, wantFix)
	}
	if !equal(gotWait, wantWait) {
		t.Errorf("%s: groom's findings that wait on a person\n  %v\nthe tables give\n  %v", when, gotWait, wantWait)
	}
	if res.Total != len(wantFix) || res.Waiting != len(wantWait) {
		t.Errorf("%s: total %d and waiting %d, the tables give %d and %d", when, res.Total, res.Waiting, len(wantFix), len(wantWait))
	}
	// Fixable findings come first.
	seenWaiting := false
	for _, f := range res.Findings {
		if f.WaitingOn != "" {
			seenWaiting = true
		} else if seenWaiting {
			t.Errorf("%s: a fixable finding (%s %v) is listed after one that waits on a person", when, f.Kind, f.IDs)
		}
	}
	// prime reports the same count.
	if p := ok[api.PrimeResult](observer, api.OpPrime, api.PrimeArgs{}); p.GroomFindings != res.Total {
		t.Errorf("%s: prime counts %d grooming findings, groom %d", when, p.GroomFindings, res.Total)
	}
}

// Whatever a few sessions do to a backlog, groom reports exactly what the tables hold.
func TestGroomAgreesWithTables(t *testing.T) {
	seeds, steps := 10, 160
	if testing.Short() || raceEnabled {
		seeds, steps = 3, 80
	}
	seen := map[string]int{}
	for seed := 1; seed <= seeds; seed++ {
		t.Run("seed "+strconv.Itoa(seed), func(t *testing.T) {
			s := newSimulation(t, uint64(100+seed))
			for i := 1; i <= steps; i++ {
				// Some reports look like earlier ones and are filed with --new all the
				// same, and now and then nobody touches the backlog for a day or two:
				// claims expire and questions grow old.
				if i%7 == 0 && s.titles > 2 {
					title := "task number " + strconv.Itoa(s.titles+1)
					s.w.ranker.strong(title, ref(int64(1+s.r.IntN(s.w.count(`SELECT count(*) FROM task`)))))
					s.titles++
					try[api.AddResult](s.actors[s.r.IntN(len(s.actors))], api.OpAdd, api.AddArgs{Title: title, New: true, DoneWhen: []string{"x"}})
				}
				if i%25 == 0 {
					s.w.advance(40 * time.Hour)
				}
				s.step()
				if i%20 == 0 || i == steps {
					checkGroomAgainstTables(t, s.w, "after step "+strconv.Itoa(i))
					for _, f := range s.w.agent("observer").groom().Findings {
						seen[f.Kind]++
					}
				}
			}
		})
	}
	// The comparison means something only if every kind of finding came up.
	if !testing.Short() && !raceEnabled {
		for _, kind := range []string{api.FindingDuplicates, api.FindingNoCriteria, api.FindingOrphaned, api.FindingStuck, api.FindingOldQuestion} {
			if seen[kind] == 0 {
				t.Errorf("no %s finding came up in any run: %v", kind, seen)
			}
		}
	}
}

// The same on stores no sequence of operations would build: random rows written
// straight into the tables. The findings are defined over the tables for any store, and
// groom must report exactly them on any store: orphans of every status, pairs in either
// order of id, questions of every age and source on tasks of every status.
func TestGroomOnArbitraryStores(t *testing.T) {
	seeds := 16
	if testing.Short() || raceEnabled {
		seeds = 4
	}
	for seed := 1; seed <= seeds; seed++ {
		t.Run("seed "+strconv.Itoa(seed), func(t *testing.T) {
			w := newWorld(t)
			r := rand.New(rand.NewPCG(uint64(seed), 0x9700))
			n := 30 + r.IntN(150)
			now := w.now().Unix()
			ctx := context.Background()
			err := w.store().Write(ctx, func(tx store.Tx) error {
				exec := func(q string, args ...any) {
					if _, err := tx.ExecContext(ctx, q, args...); err != nil {
						t.Fatalf("%s %v: %v", q, args, err)
					}
				}
				for id := 1; id <= n; id++ {
					status := []string{"open", "open", "open", "active", "done", "canceled", "canceled"}[r.IntN(7)]
					var parent, session, expires, ttl, closed, forWhom any
					if id > 1 && r.IntN(100) < 45 {
						parent = 1 + r.IntN(id-1)
					}
					if status == "active" {
						session, expires, ttl = "holder", now+3600, 3600
					}
					if status == "done" || status == "canceled" {
						closed = now
					}
					kind := []string{"agent", "agent", "person"}[r.IntN(3)]
					if kind == "agent" && r.IntN(5) == 0 {
						forWhom = "maria"
					}
					exec(`INSERT INTO task(id, title, status, priority, parent_id, origin_kind, origin_actor, origin_for, claim_session,
					                       claim_actor, claimed_at, claim_ttl, claim_expires, created_at, updated_at, closed_at)
					      VALUES(?, ?, ?, ?, ?, ?, 'gen', ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
						id, "task "+strconv.Itoa(id), status, r.IntN(4), parent, kind, forWhom, session, session, expires, ttl, expires,
						now-int64(r.IntN(5))*3600, now, closed)
					if r.IntN(100) < 70 {
						exec(`INSERT INTO criterion(task_id, pos, text) VALUES(?, 1, 'c')`, id)
					}
					if id > 1 && r.IntN(100) < 20 {
						other := 1 + r.IntN(id-1)
						// The schema does not say which of a pair is the newer task.
						if r.IntN(4) == 0 {
							exec(`INSERT OR IGNORE INTO suspect(task_id, other_id, score, at) VALUES(?, ?, 0.8, ?)`, other, id, now)
						} else {
							exec(`INSERT OR IGNORE INTO suspect(task_id, other_id, score, at) VALUES(?, ?, 0.8, ?)`, id, other, now)
						}
						if r.IntN(3) == 0 {
							exec(`INSERT OR IGNORE INTO link(src, dst, kind) VALUES(?, ?, 'related')`, other, id)
						}
					}
					if id > 1 && r.IntN(100) < 20 {
						exec(`INSERT OR IGNORE INTO link(src, dst, kind) VALUES(?, ?, 'blocks')`, id, 1+r.IntN(id-1))
					}
					for k := 0; k < 2; k++ {
						if r.IntN(100) < 15 {
							source := []string{"asked", "asked", "retry_cap"}[r.IntN(3)]
							age := int64(r.IntN(6)) * 86400
							if source == "retry_cap" && k == 1 {
								continue // at most one open problem of the retry cap per task
							}
							if r.IntN(5) == 0 {
								exec(`INSERT INTO question(task_id, kind, text, status, answer, source, asked_actor, asked_kind, asked_at, answered_actor, answered_at)
								      VALUES(?, 'question', 'q', 'answered', 'a', ?, 'gen', 'agent', ?, 'maria', ?)`, id, source, now-age, now)
							} else if source == "retry_cap" {
								exec(`INSERT OR IGNORE INTO question(task_id, kind, text, status, source, asked_actor, asked_kind, asked_at)
								      VALUES(?, 'problem', 'q', 'open', 'retry_cap', 'gen', 'agent', ?)`, id, now-age)
							} else {
								exec(`INSERT INTO question(task_id, kind, text, status, source, asked_actor, asked_kind, asked_at)
								      VALUES(?, 'question', 'q', 'open', 'asked', 'gen', 'agent', ?)`, id, now-age)
							}
						}
					}
				}
				for k := 0; k < 4; k++ {
					exec(`INSERT INTO question(kind, text, status, source, asked_actor, asked_kind, asked_at)
					      VALUES('question', 'about no task', 'open', 'asked', 'gen', 'agent', ?)`, now-int64(k)*2*86400)
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			checkGroomAgainstTables(t, w, strconv.Itoa(n)+" tasks")
			// The digest's current sections come from the same findings.
			d := w.agent("observer").digest(time.Hour)
			if want := w.count(`SELECT count(*) FROM open_questions`); d.NeedsYouTotal != want {
				t.Errorf("digest: %d questions need a person, the view has %d", d.NeedsYouTotal, want)
			}
			if want := w.count(`SELECT count(*) FROM stuck`); d.StuckTotal != want {
				t.Errorf("digest: %d stuck, the view has %d", d.StuckTotal, want)
			}
			if want := w.count(`SELECT count(*) FROM tasks t WHERE status = 'open' AND filed_by_person
			      AND NOT EXISTS (SELECT 1 FROM criteria k WHERE k.task = t.id)`); d.UnreadyTotal != want {
				t.Errorf("digest: %d unready, the tables give %d", d.UnreadyTotal, want)
			}
		})
	}
}

// How a task bounced, in the words grooming and the digest give as the reason it is
// stuck (the spec's "released 3 times").
func TestBouncesInWords(t *testing.T) {
	for _, c := range []struct {
		d    retryCapData
		want string
	}{
		{retryCapData{Count: 3, Released: 3}, "released 3 times"},
		{retryCapData{Count: 3, Expired: 3}, "expired 3 times"},
		{retryCapData{Count: 4, Reopened: 4}, "reopened 4 times"},
		{retryCapData{Count: 3, Failed: 3}, "failed its completion check 3 times"},
		{retryCapData{Count: 3, Released: 2, Reopened: 1}, "bounced 3 times (released 2, reopened 1)"},
		{retryCapData{Count: 5, Released: 1, Expired: 2, Reopened: 1, Failed: 1}, "bounced 5 times (released 1, expired 2, reopened 1, check failed 1)"},
		{retryCapData{Count: 1, Released: 1}, "released once"},
		{retryCapData{}, "held by the retry cap"},
	} {
		if got := c.d.inWords(); got != c.want {
			t.Errorf("%+v in words: %q, want %q", c.d, got, c.want)
		}
	}
	// The counts come from the bounces themselves.
	got := tallyBounces([]bounce{{Op: evRelease}, {Op: evExpire}, {Op: evRelease}, {Op: evReopen}, {Op: evCheckFailed}})
	if want := (retryCapData{Count: 5, Released: 2, Expired: 1, Reopened: 1, Failed: 1}); got != want {
		t.Errorf("tally %+v, want %+v", got, want)
	}
}
