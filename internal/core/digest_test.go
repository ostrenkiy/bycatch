package core

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
)

// digest (DESIGN section 5): a window that ends now. NeedsYou, Unready and Stuck are
// the state of the backlog now; Done, NewByAgents, Merged and Canceled are what happened
// inside the window.

func (a *actor) digest(since time.Duration) api.DigestResult {
	a.w.t.Helper()
	return ok[api.DigestResult](a, api.OpDigest, api.DigestArgs{SinceSeconds: int64(since.Seconds()), Limit: 1000})
}

func questionIDs(qs []api.Question) []string {
	var out []string
	for _, q := range qs {
		out = append(out, q.ID)
	}
	return out
}

// closeWith closes a task with a given outcome.
func (a *actor) closeWith(task, outcome string) {
	a.w.t.Helper()
	ok[api.DoneResult](a, api.OpDone, api.DoneArgs{Task: task, Outcome: outcome, Evidence: "ran it"})
}

// SPEC scenario 4: digest shows what needs the person first, then finished work with
// one-line outcomes, stuck tasks, new tasks filed by agents and what was groomed.
func TestDigestSections(t *testing.T) {
	w := newWorld(t)
	a, maria := w.agent("s1"), w.person("maria")

	// Two days ago: none of this belongs to today's digest.
	old := a.file("Old work")
	a.closeWith(old, "Old work was finished")
	a.cancel(a.file("Dropped long ago"), "not needed")
	w.advance(48 * time.Hour)
	filed := 0 // tasks agents filed on their own account inside the window
	file := func(title string, more ...func(*api.AddArgs)) string {
		filed++
		return a.file(title, more...)
	}

	// Questions. The first parks a task that three others wait on.
	api1 := file("Decide the API shape")
	for i := 0; i < 3; i++ {
		file("Client part "+strconv.Itoa(i), blockedBy(api1))
	}
	a.claim(api1)
	asked := a.ask("", "Keep v1 API?") // about the one task the session holds
	if asked.Parked != api1 || !asked.Released {
		t.Fatalf("ask did not park the held task: %+v", asked)
	}
	// "the task leaves the ready queue"
	for _, id := range a.readyIDs() {
		if id == api1 {
			t.Errorf("%s is still in the ready queue after it was parked on a question", api1)
		}
	}
	colour := file("Pick a colour")
	qColour := a.ask(colour, "Blue or green?").Question.ID
	qGeneral := ok[api.AskResult](a, api.OpAsk, api.AskArgs{Text: "Is CI ours to change?", General: true}).Question.ID

	// Yours: a person's one-line filing, and one an agent filed for a person.
	footer := maria.file("fix the footer overlap", withoutCriteria())
	banner := a.file("make the banner bigger", withoutCriteria(), filedFor("olga"), withPriority(1))
	file("Agent task without criteria", withoutCriteria()) // not a person's: groom reports it, the digest does not

	// Done, with outcomes for a person.
	csv := file("CSV export", withPriority(0))
	a.closeWith(csv, "CSV export works")
	parser := file("Parser", withPriority(0))
	a.closeWith(parser, "Parser handles empty input")

	// Stuck.
	bump := file("Bump parser dependency")
	for _, s := range []string{"x", "y", "z"} {
		w.agent(s).claim(bump)
		w.agent(s).release(bump)
	}
	qBump := w.one(`SELECT 'Q-' || id FROM question WHERE source = 'retry_cap'`)

	// Groomed: two merges, one of them undone; two cancels.
	first := file("Fix flaky login test")
	dup1, dup2 := file("Login test fails randomly"), file("Login flakes")
	a.merge(dup1, first)
	a.merge(dup2, first)
	a.reopen(dup2, "") // not the same after all
	a.cancel(file("Not needed 1"), "not needed")
	a.cancel(file("Not needed 2"), "not needed")

	res := a.digest(0)
	if res.Project != testProject || !res.Until.Equal(w.now()) || !res.Since.Equal(w.now().Add(-24*time.Hour)) {
		t.Errorf("project %q, window %v to %v", res.Project, res.Since, res.Until)
	}

	// Needs you: every open question, the most blocking first, then the oldest.
	if got, want := questionIDs(res.NeedsYou), []string{asked.Question.ID, qColour, qBump, qGeneral}; !equal(got, want) || res.NeedsYouTotal != 4 {
		t.Errorf("needs you %v (total %d), want %v", got, res.NeedsYouTotal, want)
	}
	for i, wantBlocks := range []int{4, 1, 1, 0} {
		if q := res.NeedsYou[i]; q.Blocks != wantBlocks || !q.Open {
			t.Errorf("%s blocks %d (open %v), want %d", q.ID, q.Blocks, q.Open, wantBlocks)
		}
	}
	if q := res.NeedsYou[0]; q.Text != "Keep v1 API?" || q.Task != api1 || q.TaskTitle != "Decide the API shape" {
		t.Errorf("first question: %+v", q)
	}

	// Yours: by priority, then age.
	if got := ids(res.Unready); !equal(got, []string{banner, footer}) || res.UnreadyTotal != 2 {
		t.Errorf("unready %v (total %d), want [%s %s]", got, res.UnreadyTotal, banner, footer)
	}
	for _, s := range res.Unready {
		if !s.FiledByPerson || s.State != api.StateNoCriteria {
			t.Errorf("unready %s: filed by person %v, state %s", s.ID, s.FiledByPerson, s.State)
		}
	}

	// Done: newest first, each with its outcome.
	if got := ids(res.Done); !equal(got, []string{parser, csv}) || res.DoneTotal != 2 {
		t.Errorf("done %v (total %d), want [%s %s]", got, res.DoneTotal, parser, csv)
	}
	if res.Done[0].Outcome != "Parser handles empty input" || res.Done[1].Outcome != "CSV export works" || res.Done[0].ClosedAt == nil {
		t.Errorf("done outcomes: %+v", res.Done)
	}

	// Stuck: the task, why, and the question a person has to answer.
	if len(res.Stuck) != 1 || res.StuckTotal != 1 {
		t.Fatalf("stuck %+v (total %d)", res.Stuck, res.StuckTotal)
	}
	if s := res.Stuck[0]; s.Task.ID != bump || s.Task.State != api.StateStuck || s.Reason != "released 3 times" || s.Question != qBump {
		t.Errorf("stuck %+v", s)
	}

	// New: what agents filed on their own account; two of them urgent.
	if res.NewByAgents != filed || res.NewUrgent != 2 {
		t.Errorf("new by agents %d, urgent %d; want %d and 2", res.NewByAgents, res.NewUrgent, filed)
	}
	// Groomed: the merge that was undone does not count.
	if res.Merged != 1 || res.Canceled != 2 {
		t.Errorf("merged %d, canceled %d; want 1 and 2", res.Merged, res.Canceled)
	}

	// "bycatch answer returns the task to the queue."
	back := maria.answer(asked.Question.ID, "Keep it for one release.")
	if back.Task == nil || back.Task.ID != api1 || back.Task.State != api.StateReady {
		t.Errorf("answer returned %+v, want the parked task ready again", back.Task)
	}
	if got := questionIDs(a.digest(0).NeedsYou); !equal(got, []string{qColour, qBump, qGeneral}) {
		t.Errorf("needs you after the answer: %v", got)
	}

	// The digest reads; it changes nothing.
	before := w.snapshot()
	a.digest(0)
	if after := w.snapshot(); after != before {
		t.Errorf("digest changed the store:\n%s", diffLines(before, after))
	}
}

// What happened inside the window, and only that. The window is a matter of timestamps;
// every "newest" and "not since undone" inside it is decided by id, so the cases run
// with the clock standing still wherever they can.
func TestDigestWindow(t *testing.T) {
	const day = 24 * time.Hour
	type env struct {
		w        *world
		a, maria *actor
	}
	cases := []struct {
		name  string
		since time.Duration // zero: the default, 24 hours
		build func(e env) (want api.DigestResult, done []string)
	}{
		{name: "closed at the first second of the window", build: func(e env) (api.DigestResult, []string) {
			task := e.a.file("task")
			e.a.done(task)
			e.w.advance(day)
			return api.DigestResult{DoneTotal: 1, NewByAgents: 1}, []string{task}
		}},
		{name: "closed a second before the window", build: func(e env) (api.DigestResult, []string) {
			e.a.done(e.a.file("task"))
			e.w.advance(day + time.Second)
			return api.DigestResult{}, nil
		}},
		{name: "a longer window reaches it", since: 3 * day, build: func(e env) (api.DigestResult, []string) {
			task := e.a.file("task")
			e.a.done(task)
			e.w.advance(day + time.Second)
			return api.DigestResult{DoneTotal: 1, NewByAgents: 1}, []string{task}
		}},
		{name: "a shorter window does not", since: time.Hour, build: func(e env) (api.DigestResult, []string) {
			e.a.done(e.a.file("task"))
			e.w.advance(2 * time.Hour)
			inside := e.a.file("inside")
			e.a.done(inside)
			return api.DigestResult{DoneTotal: 1, NewByAgents: 1}, []string{inside}
		}},
		{name: "newest first, by the closing event and not by the clock", build: func(e env) (api.DigestResult, []string) {
			x, y, z := e.a.file("x"), e.a.file("y"), e.a.file("z")
			e.a.done(y)
			e.a.done(z)
			e.a.done(x)
			return api.DigestResult{DoneTotal: 3, NewByAgents: 3}, []string{x, z, y}
		}},
		{name: "done, then reopened: not done", build: func(e env) (api.DigestResult, []string) {
			task := e.a.file("task")
			e.a.done(task)
			e.maria.reopen(task, "not finished")
			return api.DigestResult{NewByAgents: 1}, nil
		}},
		{name: "done, reopened, done again: once, at its latest close", build: func(e env) (api.DigestResult, []string) {
			early, late := e.a.file("early"), e.a.file("late")
			e.a.done(early)
			e.a.done(late)
			e.maria.reopen(early, "not finished")
			e.a.done(early)
			return api.DigestResult{DoneTotal: 2, NewByAgents: 2}, []string{early, late}
		}},
		{name: "done before the window, reopened and done again inside it", build: func(e env) (api.DigestResult, []string) {
			task := e.a.file("task")
			e.a.done(task)
			e.w.advance(3 * day)
			e.maria.reopen(task, "regressed")
			e.a.done(task)
			return api.DigestResult{DoneTotal: 1}, []string{task}
		}},
		{name: "a canceled task is not finished work", build: func(e env) (api.DigestResult, []string) {
			e.a.cancel(e.a.file("task"), "not needed")
			return api.DigestResult{NewByAgents: 1, Canceled: 1}, nil
		}},
		{name: "new: filed by agents, on their own account, inside the window", build: func(e env) (api.DigestResult, []string) {
			e.a.file("before the window")
			e.w.advance(day + time.Minute)
			e.a.file("by an agent")
			e.w.codex("c1").file("by another harness", withPriority(0))
			e.a.file("for a person", filedFor("maria"), withPriority(0))
			e.maria.file("by a person", withPriority(0))
			e.a.file("urgent", withPriority(0))
			e.a.file("urgent only by inheritance", withPriority(3), blocking("T-6"))
			return api.DigestResult{NewByAgents: 4, NewUrgent: 2}, nil
		}},
		{name: "a report folded into a task is not a new task", build: func(e env) (api.DigestResult, []string) {
			first := e.a.file("first")
			e.w.advance(day + time.Minute)
			e.a.add(api.AddArgs{Title: "the same again", DupOf: first})
			return api.DigestResult{}, nil
		}},
		{name: "a cancel that was undone", build: func(e env) (api.DigestResult, []string) {
			task := e.a.file("task")
			e.a.cancel(task, "not needed")
			e.a.reopen(task, "")
			return api.DigestResult{NewByAgents: 1}, nil
		}},
		{name: "canceled, undone and canceled again: the cancel that stands counts", build: func(e env) (api.DigestResult, []string) {
			task := e.a.file("task")
			e.a.cancel(task, "not needed")
			e.a.reopen(task, "")
			e.a.cancel(task, "not needed after all")
			return api.DigestResult{NewByAgents: 1, Canceled: 1}, nil
		}},
		{name: "an undo of one task says nothing about another", build: func(e env) (api.DigestResult, []string) {
			one, two := e.a.file("one"), e.a.file("two")
			e.a.cancel(one, "not needed")
			e.a.cancel(two, "not needed")
			e.a.reopen(two, "")
			return api.DigestResult{NewByAgents: 2, Canceled: 1}, nil
		}},
		{name: "merges, one of them undone", build: func(e env) (api.DigestResult, []string) {
			survivor, x, y := e.a.file("survivor"), e.a.file("x"), e.a.file("y")
			e.a.merge(x, survivor)
			e.a.merge(y, survivor)
			e.a.reopen(x, "")
			return api.DigestResult{NewByAgents: 3, Merged: 1}, nil
		}},
		{name: "canceled before the window", build: func(e env) (api.DigestResult, []string) {
			e.a.cancel(e.a.file("task"), "not needed")
			e.w.advance(day + time.Second)
			return api.DigestResult{}, nil
		}},
		{name: "canceled before the window, undone inside it", build: func(e env) (api.DigestResult, []string) {
			task := e.a.file("task")
			e.a.cancel(task, "not needed")
			e.w.advance(day + time.Second)
			e.a.reopen(task, "")
			return api.DigestResult{}, nil
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			e := env{w: w, a: w.agent("s1"), maria: w.person("maria")}
			want, done := c.build(e)
			res := e.a.digest(c.since)
			window := c.since
			if window == 0 {
				window = day
			}
			if !res.Until.Equal(w.now()) || !res.Since.Equal(w.now().Add(-window)) {
				t.Errorf("window %v to %v, want the %v before %v", res.Since, res.Until, window, w.now())
			}
			if got := ids(res.Done); !equal(got, done) {
				t.Errorf("done %v, want %v", got, done)
			}
			if res.DoneTotal != want.DoneTotal || res.NewByAgents != want.NewByAgents || res.NewUrgent != want.NewUrgent ||
				res.Merged != want.Merged || res.Canceled != want.Canceled {
				t.Errorf("done %d, new %d (urgent %d), merged %d, canceled %d\nwant done %d, new %d (urgent %d), merged %d, canceled %d",
					res.DoneTotal, res.NewByAgents, res.NewUrgent, res.Merged, res.Canceled,
					want.DoneTotal, want.NewByAgents, want.NewUrgent, want.Merged, want.Canceled)
			}
		})
	}
}

// NeedsYou, Unready and Stuck are the state of the backlog now, however long ago it
// came about and however short the window.
func TestDigestCurrentStateIsNotWindowed(t *testing.T) {
	w := newWorld(t)
	a, maria := w.agent("s1"), w.person("maria")
	q := a.ask(a.file("task"), "Which way?").Question.ID
	footer := maria.file("fix the footer overlap", withoutCriteria())
	bump := a.file("Bump parser dependency")
	for _, s := range []string{"x", "y", "z"} {
		w.agent(s).claim(bump)
		w.agent(s).release(bump)
	}
	w.advance(30 * 24 * time.Hour)
	res := a.digest(time.Minute)
	if res.NeedsYouTotal != 2 || res.NeedsYou[0].ID != q || res.UnreadyTotal != 1 || res.Unready[0].ID != footer ||
		res.StuckTotal != 1 || res.Stuck[0].Task.ID != bump {
		t.Errorf("a month later, in a one-minute window: %+v", res)
	}
	if res.DoneTotal+res.NewByAgents+res.Merged+res.Canceled != 0 {
		t.Errorf("the window holds something: %+v", res)
	}
	// A question on a task that has closed needs nobody, and a task that got its
	// done-when is no longer waiting for one.
	a.done("T-1")
	maria.update(api.UpdateArgs{Task: footer, AddDoneWhen: []string{"the footer does not overlap"}})
	maria.answer(w.one(`SELECT 'Q-' || id FROM question WHERE source = 'retry_cap'`), "Try once more.")
	res = a.digest(time.Minute)
	if res.NeedsYouTotal != 0 || res.UnreadyTotal != 0 || res.StuckTotal != 0 {
		t.Errorf("after everything was dealt with: %+v", res)
	}
}

func TestDigestLimitsAndArguments(t *testing.T) {
	w := newWorld(t)
	a, maria := w.agent("s1"), w.person("maria")
	for i := 0; i < 12; i++ {
		n := strconv.Itoa(i)
		a.done(a.file("finished " + n))
		a.ask(a.file("asked "+n), "question "+n)
		maria.file("bare "+n, withoutCriteria())
	}

	// The default limit bounds each list; the totals are never bounded.
	def := ok[api.DigestResult](a, api.OpDigest, api.DigestArgs{})
	if len(def.Done) != 10 || def.DoneTotal != 12 || len(def.NeedsYou) != 10 || def.NeedsYouTotal != 12 ||
		len(def.Unready) != 10 || def.UnreadyTotal != 12 {
		t.Errorf("default limit: done %d of %d, needs you %d of %d, unready %d of %d",
			len(def.Done), def.DoneTotal, len(def.NeedsYou), def.NeedsYouTotal, len(def.Unready), def.UnreadyTotal)
	}
	three := ok[api.DigestResult](a, api.OpDigest, api.DigestArgs{Limit: 3})
	if len(three.Done) != 3 || three.DoneTotal != 12 || len(three.NeedsYou) != 3 || len(three.Unready) != 3 {
		t.Errorf("limit 3: %d done, %d questions, %d unready", len(three.Done), len(three.NeedsYou), len(three.Unready))
	}
	// A short list is the head of the long one.
	for i := range three.Done {
		if three.Done[i].ID != def.Done[i].ID || three.NeedsYou[i].ID != def.NeedsYou[i].ID || three.Unready[i].ID != def.Unready[i].ID {
			t.Errorf("limit 3: row %d differs from the default listing", i)
		}
	}

	// A window longer than time itself starts at the beginning.
	all := ok[api.DigestResult](a, api.OpDigest, api.DigestArgs{SinceSeconds: 1 << 60})
	if all.Since.Unix() != 0 || all.DoneTotal != 12 {
		t.Errorf("an endless window: since %v, %d done", all.Since, all.DoneTotal)
	}

	e := fails(a, api.OpDigest, api.DigestArgs{SinceSeconds: -1}, api.CodeUsage)
	if !hasHint(e, "--since") {
		t.Errorf("hints %q", e.Hints)
	}
	fails(a, api.OpDigest, api.DigestArgs{Limit: -1}, api.CodeUsage)

	// With nothing to report every list is there, and empty: [] in JSON, not null.
	empty := newWorld(t)
	raw, err := empty.hub.Dispatch(t.Context(), testProject, api.OpDigest, agentMeta, nil)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	for _, list := range []string{"needs_you", "unready", "done", "stuck"} {
		if got := strings.TrimSpace(string(fields[list])); got != "[]" {
			t.Errorf("%s of an empty backlog is %s, want []", list, got)
		}
	}
	for _, n := range []string{"needs_you_total", "unready_total", "done_total", "stuck_total", "new_by_agents", "new_urgent", "merged", "canceled"} {
		if got := string(fields[n]); got != "0" {
			t.Errorf("%s of an empty backlog is %s, want 0", n, got)
		}
	}
}

// The digest's sections against the tables and the views, on backlogs that several
// sessions have been at.
func TestDigestAgreesWithTables(t *testing.T) {
	seeds, steps := 8, 160
	if testing.Short() || raceEnabled {
		seeds, steps = 2, 80
	}
	for seed := 1; seed <= seeds; seed++ {
		t.Run("seed "+strconv.Itoa(seed), func(t *testing.T) {
			s := newSimulation(t, uint64(200+seed))
			for i := 1; i <= steps; i++ {
				if i%30 == 0 {
					s.w.advance(20 * time.Hour)
				}
				s.step()
				if i%40 == 0 || i == steps {
					checkDigestAgainstTables(t, s.w, 36*time.Hour, "after step "+strconv.Itoa(i))
				}
			}
		})
	}
}

func checkDigestAgainstTables(t *testing.T, w *world, window time.Duration, when string) {
	t.Helper()
	observer := w.agent("observer")
	res := observer.digest(window)
	since := w.now().Add(-window).Unix()

	// Needs you is the open_questions view; yours is the person-filed part of what
	// groom reports as lacking criteria; stuck is the stuck view.
	if want := w.count(`SELECT count(*) FROM open_questions`); res.NeedsYouTotal != want || len(res.NeedsYou) != want {
		t.Errorf("%s: %d questions need a person, the view has %d", when, res.NeedsYouTotal, want)
	}
	for i := 1; i < len(res.NeedsYou); i++ {
		p, q := res.NeedsYou[i-1], res.NeedsYou[i]
		if p.Blocks < q.Blocks || (p.Blocks == q.Blocks && num(p.ID) > num(q.ID)) {
			t.Errorf("%s: %s (blocks %d) is listed before %s (blocks %d)", when, p.ID, p.Blocks, q.ID, q.Blocks)
		}
	}
	wantUnready := w.rows(`SELECT ref FROM tasks t WHERE status = 'open' AND filed_by_person
	     AND NOT EXISTS (SELECT 1 FROM criteria k WHERE k.task = t.id) ORDER BY priority, created_at, id`)
	if got := ids(res.Unready); !equal(got, wantUnready) || res.UnreadyTotal != len(wantUnready) {
		t.Errorf("%s: unready %v, the tables give %v", when, got, wantUnready)
	}
	wantStuck := w.rows(`SELECT ref FROM stuck ORDER BY id`)
	var gotStuck []string
	for _, s := range res.Stuck {
		gotStuck = append(gotStuck, s.Task.ID)
		if s.Reason == "" || s.Question == "" {
			t.Errorf("%s: stuck %s has no reason or no question", when, s.Task.ID)
		}
	}
	sortRefs(gotStuck)
	if !equal(gotStuck, wantStuck) || res.StuckTotal != len(wantStuck) {
		t.Errorf("%s: stuck %v, the view has %v", when, gotStuck, wantStuck)
	}

	// Done: the tasks that are done now and were closed inside the window.
	wantDone := w.rows(`SELECT 'T-' || id FROM task WHERE status = 'done' AND closed_at >= ? ORDER BY id`, since)
	gotDone := ids(res.Done)
	sortRefs(gotDone)
	if !equal(gotDone, wantDone) || res.DoneTotal != len(wantDone) {
		t.Errorf("%s: done %v, the tables give %v", when, gotDone, wantDone)
	}
	// New by agents, from the add events of the window.
	if want := w.count(`SELECT count(*) FROM event e JOIN task t ON t.id = e.task_id
	      WHERE e.op = 'add' AND e.at >= ? AND e.actor_kind = 'agent' AND t.origin_for IS NULL`, since); res.NewByAgents != want {
		t.Errorf("%s: %d new by agents, the log has %d", when, res.NewByAgents, want)
	}
	// Groomed: a cancel or merge of the window stands if it is the last event of its
	// kind on a task that is still canceled... or was undone and redone later; count
	// the plain way: no undo after it.
	for op, got := range map[string]int{"cancel": res.Canceled, "merge": res.Merged} {
		want := 0
		for _, r := range w.rows(`SELECT id || ' ' || task_id FROM event WHERE op = ? AND at >= ? ORDER BY id`, op, since) {
			f := strings.Fields(r)
			if w.count(`SELECT count(*) FROM event WHERE task_id = ? AND op = 'undo' AND id > ?`, f[1], f[0]) == 0 {
				want++
			}
		}
		if got != want {
			t.Errorf("%s: %d %s events stand, the log has %d", when, got, op, want)
		}
	}
}

func sortRefs(refs []string) {
	for i := 1; i < len(refs); i++ {
		for j := i; j > 0 && num(refs[j-1]) > num(refs[j]); j-- {
			refs[j-1], refs[j] = refs[j], refs[j-1]
		}
	}
}
