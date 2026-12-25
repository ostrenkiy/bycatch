package core

import (
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
)

// Rule 5: a parent's completion check is refused for a session that did any of its
// children, unless --self-check is given. The log records which happened.

// goalWithChildren files a goal and children, and has the named sessions do the work:
// worker[i] claims and closes child i. It returns the goal and the children.
func goalWithChildren(w *world, workers ...string) (goal string, children []string) {
	filer := w.person("maria")
	goal = filer.file("goal")
	for i, s := range workers {
		c := filer.file("part "+itoa(int64(i+1)), withParent(goal))
		children = append(children, c)
		worker := w.agent(s)
		worker.claim(c)
		worker.done(c)
	}
	return goal, children
}

func TestRule5WhoMayRunTheCheck(t *testing.T) {
	cases := []struct {
		name    string
		prepare func(w *world, goal string, children []string) // extra history before the check
		session string
		self    bool
		refused bool
		check   string
	}{
		{name: "a session that did none of the children", session: "checker", check: api.CheckIndependent},
		{name: "a session that closed a child", session: "worker-1", refused: true},
		{name: "a session that closed a child, with --self-check", session: "worker-1", self: true, check: api.CheckSelf},
		{name: "--self-check from an independent session is still independent", session: "checker", self: true, check: api.CheckIndependent},
		{
			name: "a session that claimed a child and handed it off",
			prepare: func(w *world, goal string, children []string) {
				// The child is reopened; a third session claims it, hands it off, and
				// the original worker closes it again. The helper never closed anything.
				w.person("maria").reopen(children[0], "not quite")
				helper := w.agent("helper")
				helper.claim(children[0])
				helper.handoff(children[0], "over to you")
				w.agent("worker-1").claim(children[0])
				w.agent("worker-1").done(children[0])
			},
			session: "helper", refused: true,
		},
		{
			name: "a session whose child was reopened and redone by another",
			prepare: func(w *world, goal string, children []string) {
				// closed_by now names the second worker, but the log remembers the first.
				w.person("maria").reopen(children[0], "not quite")
				w.agent("redo").claim(children[0])
				w.agent("redo").done(children[0])
			},
			session: "worker-1", refused: true,
		},
		{
			name: "a session that did a grandchild",
			prepare: func(w *world, goal string, children []string) {
				maria := w.person("maria")
				maria.reopen(children[0], "needs a sub-step")
				g := maria.file("sub-step", withParent(children[0]))
				deep := w.agent("deep")
				deep.claim(g)
				deep.done(g)
				w.agent("redo").done(children[0]) // direct close of the child by an independent session
			},
			session: "deep", refused: true,
		},
	}
	for _, verb := range []string{"claim", "done"} {
		for _, c := range cases {
			t.Run(verb+": "+c.name, func(t *testing.T) {
				w := newWorld(t)
				goal, children := goalWithChildren(w, "worker-1", "worker-2")
				if c.prepare != nil {
					c.prepare(w, goal, children)
				}
				s := w.agent(c.session)
				if got := s.state(goal); got != api.StateReady {
					t.Fatalf("goal is %q before the check, want ready", got)
				}

				if c.refused {
					var e *api.Error
					if verb == "claim" {
						e = fails(s, api.OpClaim, api.ClaimArgs{Task: goal, SelfCheck: c.self}, api.CodeRefused)
					} else {
						e = fails(s, api.OpDone, api.DoneArgs{Task: goal, Outcome: "all good", Evidence: "looked", SelfCheck: c.self}, api.CodeRefused)
					}
					// Leaving it to another session comes before the override.
					if len(e.Hints) != 2 || !contains(e.Hints[0], "claim --next") || !contains(e.Hints[1], "--self-check") {
						t.Errorf("hints %q, want the respectful step first and --self-check second", e.Hints)
					}
					if got := s.state(goal); got != api.StateReady {
						t.Errorf("goal is %q after a refused check", got)
					}
					return
				}

				var op string
				if verb == "claim" {
					res := ok[api.ClaimResult](s, api.OpClaim, api.ClaimArgs{Task: goal, SelfCheck: c.self})
					if res.Check != c.check {
						t.Errorf("claim result check = %q, want %q", res.Check, c.check)
					}
					// Closing it afterwards needs no second pass through the gate.
					if done := s.done(goal); done.Check != c.check {
						t.Errorf("done after the claim: check = %q, want %q", done.Check, c.check)
					}
					op = "claim"
				} else {
					res := ok[api.DoneResult](s, api.OpDone, api.DoneArgs{Task: goal, Outcome: "all good", Evidence: "looked", SelfCheck: c.self})
					if res.Check != c.check {
						t.Errorf("done result check = %q, want %q", res.Check, c.check)
					}
					op = "done"
				}
				// The log records which happened.
				got := w.one(`SELECT json_extract(data, '$.check') FROM event WHERE task_id = ? AND op = ? ORDER BY id DESC LIMIT 1`, num(goal), op)
				if got != c.check {
					t.Errorf("the %s event records check %q, want %q", op, got, c.check)
				}
				if got := w.one(`SELECT json_extract(data, '$.check') FROM event WHERE task_id = ? AND op = 'done'`, num(goal)); got != c.check {
					t.Errorf("the done event records check %q, want %q", got, c.check)
				}
			})
		}
	}
}

// A task that never had children is not a goal: claiming it records no check, whoever
// claims it and whatever flags are given.
func TestRule5OrdinaryTaskHasNoCheck(t *testing.T) {
	w := newWorld(t)
	a := w.agent("s1")
	task := a.file("plain")
	res := ok[api.ClaimResult](a, api.OpClaim, api.ClaimArgs{Task: task, SelfCheck: true})
	if res.Check != "" {
		t.Errorf("check = %q on a task without children", res.Check)
	}
	if got := w.one(`SELECT COALESCE(json_extract(data, '$.check'), '') FROM event WHERE task_id = ? AND op = 'claim'`, num(task)); got != "" {
		t.Errorf("claim event records check %q", got)
	}
}

// A task claimed before it had children is held on an ordinary claim. If children were
// filed under it meanwhile, closing it is still its completion check, and the gate
// applies at the close.
func TestRule5GateAtDoneForAnOrdinaryClaim(t *testing.T) {
	w := newWorld(t)
	holder := w.agent("holder")
	task := w.person("maria").file("task")
	holder.claim(task) // no children yet: no check is recorded
	child := w.person("maria").file("added later", withParent(task))

	// The holder cannot close it while the child is live...
	fails(holder, api.OpDone, api.DoneArgs{Task: task, Outcome: "ok", Evidence: "ok"}, api.CodeConflict)
	// ...and having done the child itself, not without saying so.
	holder.done(child)
	e := fails(holder, api.OpDone, api.DoneArgs{Task: task, Outcome: "ok", Evidence: "ok"}, api.CodeRefused)
	if !contains(e.Hints[1], "--self-check") {
		t.Errorf("hints %q", e.Hints)
	}
	res := ok[api.DoneResult](holder, api.OpDone, api.DoneArgs{Task: task, Outcome: "ok", Evidence: "ok", SelfCheck: true})
	if res.Check != api.CheckSelf {
		t.Errorf("check = %q, want self", res.Check)
	}

	// Had another session done the child, the holder's close would be an independent check.
	other := w.person("maria").file("other task")
	holder.claim(other)
	kid := w.person("maria").file("its child", withParent(other))
	w.agent("worker").done(kid)
	if res := holder.done(other); res.Check != api.CheckIndependent {
		t.Errorf("check = %q, want independent", res.Check)
	}
}

// claim --next leaves a goal for another session when this one did its children, says
// so, and hands it out with --self-check.
func TestRule5NextSkipsGoalsTheSessionWorkedOn(t *testing.T) {
	w := newWorld(t)
	goal, _ := goalWithChildren(w, "worker-1", "worker-2")
	other := w.person("maria").file("something else", withPriority(3))

	res := w.agent("worker-1").next()
	if !res.Claimed || res.Brief.Task.ID != other {
		t.Fatalf("the worker's claim --next got %+v, want the other task %s", res.Brief, other)
	}
	if len(res.Skipped) != 1 || res.Skipped[0].ID != goal || res.Skipped[0].Reason != skipDidChildren {
		t.Errorf("skipped %+v, want %s: %q", res.Skipped, goal, skipDidChildren)
	}
	// With --self-check the same session is handed the goal, recorded as a self-check.
	self := ok[api.ClaimResult](w.agent("worker-2"), api.OpClaim, api.ClaimArgs{Next: true, SelfCheck: true})
	if !self.Claimed || self.Brief.Task.ID != goal || self.Check != api.CheckSelf {
		t.Errorf("claim --next --self-check: %s check %q, want %s as a self-check", self.Brief.Task.ID, self.Check, goal)
	}
	w.agent("worker-2").release(goal)
	// An independent session gets it from the queue, as an independent check.
	ind := w.agent("checker").next()
	if !ind.Claimed || ind.Brief.Task.ID != goal || ind.Check != api.CheckIndependent || len(ind.Skipped) != 0 {
		t.Errorf("an independent session's claim --next: %+v", ind)
	}
}

// A failed check: while a session holds a goal on a claim recorded as a check, its
// reopen of a descendant, or its add under the goal, releases the goal with event
// check_failed. That is a bounce on the goal.
func TestRule5FailedCheck(t *testing.T) {
	t.Run("by reopening a child", func(t *testing.T) {
		w := newWorld(t)
		goal, children := goalWithChildren(w, "worker-1", "worker-2")
		checker := w.agent("checker")
		checker.claim(goal)
		res := checker.reopen(children[1], "criterion 2 fails: export is empty")
		if res.CheckFailed != goal {
			t.Errorf("reopen result: check failed %q, want %s", res.CheckFailed, goal)
		}
		if got := checker.show(goal).Task; got.Claim != nil || got.State != api.StateGoal || got.Bounces != 1 {
			t.Errorf("goal after the failed check: claim %v, state %q, bounces %d; want unclaimed goal with one bounce", got.Claim, got.State, got.Bounces)
		}
		got := w.one(`SELECT session, json_extract(data, '$.holder'), json_extract(data, '$.because'), json_extract(data, '$.reopened')
		                FROM event WHERE task_id = ? AND op = 'check_failed'`, num(goal))
		if want := "checker|checker|criterion 2 fails: export is empty|" + itoa(num(children[1])); got != want {
			t.Errorf("check_failed event %q, want %q", got, want)
		}
		// The child got the failure as a problem note and is back in the queue: a bounce of its own.
		child := checker.show(children[1])
		if child.Task.State != api.StateReady || child.Task.Bounces != 1 || len(child.Notes) == 0 ||
			child.Notes[0].Kind != api.NoteProblem || child.Notes[0].Body != "criterion 2 fails: export is empty" {
			t.Errorf("reopened child: state %q, bounces %d, notes %+v", child.Task.State, child.Task.Bounces, child.Notes)
		}
		// The checker just gave the goal up; when it is ready again it goes to someone else.
		w.agent("worker-2").claim(children[1])
		w.agent("worker-2").done(children[1])
		if next := checker.next(); next.Claimed || len(next.Skipped) != 1 || next.Skipped[0].Reason != skipReleased {
			t.Errorf("the failed checker's claim --next: claimed %v, skipped %+v", next.Claimed, next.Skipped)
		}
	})
	t.Run("by filing missing work under the goal", func(t *testing.T) {
		w := newWorld(t)
		goal, _ := goalWithChildren(w, "worker-1")
		checker := w.agent("checker")
		checker.claim(goal)
		res := checker.add(api.AddArgs{Title: "the part nobody did", DoneWhen: []string{"exists"}, Parent: goal})
		if res.CheckFailed != goal || res.Split != "" {
			t.Errorf("add result: check failed %q, split %q; want a failed check on %s", res.CheckFailed, res.Split, goal)
		}
		if got := checker.show(goal).Task; got.Claim != nil || got.Bounces != 1 {
			t.Errorf("goal after the failed check: claim %v, bounces %d", got.Claim, got.Bounces)
		}
		got := w.one(`SELECT json_extract(data, '$.child') FROM event WHERE task_id = ? AND op = 'check_failed'`, num(goal))
		if got != itoa(num(res.Created.ID)) {
			t.Errorf("check_failed event names child %q, want %s", got, res.Created.ID)
		}
	})
	t.Run("undoing the cancel of a child also fails the check", func(t *testing.T) {
		w := newWorld(t)
		maria := w.person("maria")
		goal := maria.file("goal")
		kept := maria.file("kept", withParent(goal))
		dropped := maria.file("dropped", withParent(goal))
		w.agent("worker").done(kept)
		maria.cancel(dropped, "not needed")
		checker := w.agent("checker")
		checker.claim(goal)
		res := checker.reopen(dropped, "it was needed after all")
		if res.CheckFailed != goal || res.Undid != "cancel" {
			t.Errorf("reopen result: %+v", res)
		}
	})
}

// Only a claim that was recorded as a completion check can fail one.
func TestRule5WhatIsNotAFailedCheck(t *testing.T) {
	t.Run("a session that splits a task it holds", func(t *testing.T) {
		w := newWorld(t)
		a := w.agent("s1")
		task := a.file("too big")
		a.claim(task)
		res := a.add(api.AddArgs{Title: "half", DoneWhen: []string{"x"}, Parent: task})
		if res.Split != task || res.CheckFailed != "" || len(res.Raised) != 0 {
			t.Errorf("add result %+v, want a split and no failed check", res)
		}
		if n := w.eventCount(task, "check_failed"); n != 0 {
			t.Errorf("%d check_failed events after a split", n)
		}
	})
	t.Run("another session reopening a child of a goal someone holds", func(t *testing.T) {
		w := newWorld(t)
		goal, children := goalWithChildren(w, "worker-1")
		checker := w.agent("checker")
		checker.claim(goal)
		res := w.person("maria").reopen(children[0], "I see a problem")
		if res.CheckFailed != "" {
			t.Errorf("a bystander's reopen failed the check of %s", res.CheckFailed)
		}
		if got := checker.show(goal).Task; got.Claim == nil || !got.Claim.Yours {
			t.Errorf("the checker lost its claim: %+v", got.Claim)
		}
		// The holder cannot close a goal that has a live child again.
		fails(checker, api.OpDone, api.DoneArgs{Task: goal, Outcome: "ok", Evidence: "ok"}, api.CodeConflict)
	})
	t.Run("a holder on an ordinary claim reopening a child filed under it by someone else", func(t *testing.T) {
		w := newWorld(t)
		a := w.agent("holder")
		task := a.file("held")
		a.claim(task) // no children yet: an ordinary claim
		child := w.person("maria").file("added by someone else", withParent(task))
		w.agent("worker").done(child)
		res := a.reopen(child, "this is not right")
		if res.CheckFailed != "" {
			t.Errorf("reopen under an ordinary claim failed a check: %+v", res)
		}
		if got := a.show(task).Task.Claim; got == nil || !got.Yours {
			t.Errorf("the holder lost its ordinary claim")
		}
	})
}

// A done task has no live children: done refuses while a child is live, a closed task
// takes no new child, and making a task live again reopens each done ancestor with it,
// so the goal gets its check again. The cascade is not a bounce.
func TestRule5DoneTasksHaveNoLiveChildren(t *testing.T) {
	t.Run("done refuses while a child is live", func(t *testing.T) {
		w := newWorld(t)
		a := w.agent("s1")
		goal := a.file("goal")
		child := a.file("child", withParent(goal))
		e := fails(w.agent("closer"), api.OpDone, api.DoneArgs{Task: goal, Outcome: "ok", Evidence: "ok"}, api.CodeConflict)
		if !contains(e.Message, child) || !hasHint(e, "claim "+child) {
			t.Errorf("message %q, hints %q; want the live child named and offered", e.Message, e.Hints)
		}
	})
	t.Run("a closed task takes no new child", func(t *testing.T) {
		w := newWorld(t)
		a := w.agent("s1")
		doneTask, canceled, loose := a.file("finished"), a.file("dropped"), a.file("loose")
		a.done(doneTask)
		a.cancel(canceled, "not needed")
		for _, parent := range []string{doneTask, canceled} {
			e := fails(a, api.OpAdd, api.AddArgs{Title: "late child of " + parent, Parent: parent}, api.CodeConflict)
			if !hasHint(e, "reopen "+parent) || hintIndex(e, "--related "+parent) != 0 {
				t.Errorf("add under %s: hints %q; want linking first, reopening second", parent, e.Hints)
			}
			p := parent
			fails(a, api.OpUpdate, api.UpdateArgs{Task: loose, Parent: &p}, api.CodeConflict)
		}
		if n := w.count(`SELECT count(*) FROM task`); n != 3 {
			t.Errorf("%d tasks after refused adds, want 3", n)
		}
	})
	t.Run("reopening a child reopens its done ancestors", func(t *testing.T) {
		w := newWorld(t)
		maria := w.person("maria")
		top := maria.file("top goal")
		mid := maria.file("sub-goal", withParent(top))
		leaf := maria.file("leaf", withParent(mid))
		w.agent("worker").done(leaf)
		w.agent("checker-1").done(mid)
		w.agent("checker-2").done(top)

		res := maria.reopen(leaf, "it regressed")
		if !equal(res.Reopened, []string{mid, top}) {
			t.Errorf("reopened ancestors %v, want %v", res.Reopened, []string{mid, top})
		}
		for _, id := range []string{mid, top} {
			d := maria.show(id).Task
			if d.State != api.StateGoal || d.Outcome != "" || d.Evidence != "" || d.ClosedAt != nil || d.ClosedBy != "" {
				t.Errorf("%s after the cascade: %+v", id, d)
			}
			if d.Bounces != 0 {
				t.Errorf("%s: the cascade counted as %d bounces", id, d.Bounces)
			}
			got := w.one(`SELECT json_extract(data, '$.cascade'), json_extract(data, '$.from'), json_extract(data, '$.outcome')
			                FROM event WHERE task_id = ? AND op = 'reopen'`, num(id))
			if want := "1|" + itoa(num(leaf)) + "|" + id + " works"; got != want {
				t.Errorf("%s cascade event %q, want %q", id, got, want)
			}
		}
		// The goals get their checks again, in order.
		w.agent("worker").done(leaf)
		if got := maria.state(mid); got != api.StateReady {
			t.Errorf("sub-goal is %q once its child is closed again, want ready for its check", got)
		}
		if got := maria.state(top); got != api.StateGoal {
			t.Errorf("top goal is %q while the sub-goal is open", got)
		}
	})
	t.Run("the cascade stops at an ancestor that is not done", func(t *testing.T) {
		w := newWorld(t)
		maria := w.person("maria")
		top := maria.file("top goal")
		mid := maria.file("sub-goal", withParent(top))
		leaf := maria.file("leaf", withParent(mid))
		w.agent("worker").done(leaf)
		maria.cancel(mid, "dropped")
		w.agent("checker").done(top)
		res := maria.reopen(leaf, "it regressed")
		if len(res.Reopened) != 0 {
			t.Errorf("cascade went through a canceled ancestor: %v", res.Reopened)
		}
		if got := maria.state(top); got != api.StateDone {
			t.Errorf("top goal is %q, want it left done", got)
		}
	})
}

// Scenario 6: a goal has three children. When the last child closes the goal becomes
// ready. A session that did none of the children checks it; it either closes the goal
// with evidence or reopens work with the specific failure. After three failed rounds
// the tool raises a problem for the person and stops handing the goal out.
func TestRule5ThreeFailedRoundsRaiseAProblem(t *testing.T) {
	w := newWorld(t)
	maria := w.person("maria")
	goal := maria.file("Ship the export", withDoneWhen("csv and json both work"))
	var children []string
	for _, name := range []string{"csv", "json", "docs"} {
		children = append(children, maria.file(name, withParent(goal)))
	}
	worker := w.agent("worker")
	for i, c := range children {
		worker.claim(c)
		res := worker.done(c)
		last := i == len(children)-1
		if got := ids(res.NowReady); last != equal(got, []string{goal}) {
			t.Errorf("closing child %d reports now ready %v", i+1, got)
		}
	}

	var raised []api.Question
	for round := 1; round <= 3; round++ {
		checker := w.agent("checker-" + itoa(int64(round)))
		res := checker.next()
		if !res.Claimed || res.Brief.Task.ID != goal || res.Check != api.CheckIndependent {
			t.Fatalf("round %d: claim --next gave %+v, want the goal as an independent check", round, res)
		}
		// The checker sees the children and their outcomes in the brief.
		if got := ids(res.Brief.Children); len(got) != 3 || res.Brief.Children[0].Outcome == "" {
			t.Errorf("round %d: brief children %v", round, res.Brief.Children)
		}
		out := checker.reopen(children[0], "round "+itoa(int64(round))+": csv export drops the header")
		if out.CheckFailed != goal {
			t.Fatalf("round %d: reopen did not fail the check: %+v", round, out)
		}
		raised = append(raised, out.Raised...)
		if round < 3 {
			worker.claim(children[0])
			worker.done(children[0])
		}
	}

	// Two problems: the goal failed its check three times, and the child was reopened
	// three times. Both are held until a person answers.
	if len(raised) != 2 {
		t.Fatalf("raised %d problems, want 2 (the child and the goal): %+v", len(raised), raised)
	}
	byTask := map[string]api.Question{}
	for _, q := range raised {
		byTask[q.Task] = q
		if q.Kind != api.QuestionKindProblem || q.Source != api.QuestionSourceRetryCap || !q.Open {
			t.Errorf("raised question %+v, want an open retry-cap problem", q)
		}
	}
	gq := byTask[goal]
	if !strings.HasPrefix(gq.Text, goal+" bounced 3 times (check failed 3). Last: \"round 3: csv export drops the header\".") {
		t.Errorf("goal problem text: %q", gq.Text)
	}
	if got := maria.state(goal); got != api.StateStuck {
		t.Errorf("goal is %q after three failed rounds, want stuck", got)
	}
	// It is no longer handed out, by --next or by name.
	// The child is stuck too: an agent may not close it, a person may (rule 6).
	fails(worker, api.OpDone, api.DoneArgs{Task: children[0], Outcome: "o", Evidence: "e"}, api.CodeRefused)
	maria.done(children[0])
	if got := maria.state(goal); got != api.StateStuck {
		t.Errorf("goal is %q with all children closed, want it still stuck", got)
	}
	if res := w.agent("checker-4").next(); res.Claimed {
		t.Errorf("claim --next handed out %s although it is held by the retry cap", res.Brief.Task.ID)
	}
	e := fails(w.agent("checker-4"), api.OpClaim, api.ClaimArgs{Task: goal}, api.CodeConflict)
	if !contains(e.Message, gq.ID) || !hasHint(e, "show "+gq.ID) {
		t.Errorf("claim of the stuck goal: %q, hints %q", e.Message, e.Hints)
	}
	// A person answers; the goal returns to the queue.
	ans := maria.answer(gq.ID, "The header is optional; accept it.")
	if ans.Task == nil || ans.Task.ID != goal || ans.Task.State != api.StateReady {
		t.Errorf("answer returns task %+v, want the goal ready again", ans.Task)
	}
	final := w.agent("checker-4").next()
	if !final.Claimed || final.Brief.Task.ID != goal {
		t.Fatalf("after the answer, claim --next gave %+v", final.Brief)
	}
	done := ok[api.DoneResult](w.agent("checker-4"), api.OpDone, api.DoneArgs{Task: goal, Outcome: "Export ships with csv and json", Evidence: "ran both exports on the sample store"})
	if done.Check != api.CheckIndependent || done.Task.State != api.StateDone {
		t.Errorf("closing the goal: %+v", done)
	}
}
