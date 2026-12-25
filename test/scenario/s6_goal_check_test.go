package scenario

// Scenario 6 of docs/SPEC.md, "Goal completion check":
//
//	A goal has three child tasks. When the last child closes, the goal itself becomes
//	ready. A session that did none of the children claims it and checks the goal's own
//	criteria. It either closes the goal with evidence or reopens work with the specific
//	failure. After three failed rounds the tool raises a problem for the person and
//	stops handing the goal out.
//
// One test per path through that paragraph: the check that passes, the check that sends
// work back, and the three failed rounds. Three more cover what rule 5 adds to it: the
// override (SPEC: "unless --self-check is given. The log records which happened"), the
// other way DESIGN gives a checker to fail a goal (filing the work that is missing),
// and the goal that was closed and gets its check again when a child comes back. The
// last two take the paragraph's words further than the one-level goal it describes: a
// session that did a grandchild did part of the goal, and the three failed rounds may
// be of three kinds (a reopen, a checker whose claim expired, missing work).
//
// The spec shows no transcript for this scenario, so the tests assert on the typed
// results; the text is looked at only where a session with no memory has to read it.

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/bintest"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

// What the person asked for, and how to tell that it is done: the goal's own criteria.
const (
	s6GoalTitle     = "Ship the v2 API"
	s6GoalCriterion = "every v2 endpoint passes the contract suite"
)

// "When the last child closes, the goal itself becomes ready. A session that did none
// of the children claims it and checks the goal's own criteria. It ... closes the goal
// with evidence".
func TestS6GoalIsCheckedByASessionThatDidNoneOfItsChildren(t *testing.T) {
	bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
		ana := w.Actor("ana", api.KindPerson, "ana-term")
		w1 := w.Actor("claude-code", api.KindAgent, "sess-w1")
		w2 := w.Actor("codex", api.KindAgent, "sess-w2")
		w3 := w.Actor("codex", api.KindAgent, "sess-w3")
		checker := w.Actor("claude-code", api.KindAgent, "sess-check")

		// "A goal has three child tasks."
		goal, kids := s6Goal(t, w, ana)
		if got := s6Task(t, checker, goal); got.State != api.StateGoal || got.Status != api.StatusOpen {
			t.Errorf("the goal with three open children is %s (%s), want open and in state %q", got.State, got.Status, api.StateGoal)
		}

		// Rule 1: "A task is ready when it ... has ... no open children". While a child
		// is open the goal is in no queue, is handed to nobody, and cannot be taken by
		// name or closed.
		if ready := s6Ready(t, checker); !slices.Equal(s6IDs(ready.Tasks), kids) || ready.Queue.Goals != 1 {
			t.Errorf("with all children open the ready queue is %v with %d goals, want the three children %v and 1 goal", s6IDs(ready.Tasks), ready.Queue.Goals, kids)
		}
		notYet := s6Fails(t, checker.JSON(nil, "claim", goal), api.CodeConflict)
		if !strings.Contains(notYet.Message, kids[0]) {
			t.Errorf("the refused claim does not name an open child: %q", notYet.Message)
		}

		// Three sessions do the children, taking whatever claim --next hands them. It
		// is a child every time, never the goal.
		left := slices.Clone(kids)
		do := func(worker *bintest.Actor, outcome, evidence string) api.DoneResult {
			t.Helper()
			took := s6Run[api.ClaimResult](t, worker, "claim", "--next")
			if !took.Claimed || took.Brief == nil || !slices.Contains(left, took.Brief.Task.ID) {
				t.Fatalf("claim --next handed out %+v, want one of the open children %v", took.Brief, left)
			}
			// The child's brief names the goal it belongs to, with the goal's criteria.
			if gs := took.Brief.Goals; len(gs) != 1 || gs[0].ID != goal || len(gs[0].DoneWhen) != 1 || gs[0].DoneWhen[0].Text != s6GoalCriterion {
				t.Errorf("the brief of %s names the goals %+v, want %s with its done-when", took.Brief.Task.ID, gs, goal)
			}
			id := took.Brief.Task.ID
			left = slices.DeleteFunc(left, func(k string) bool { return k == id })
			return s6Run[api.DoneResult](t, worker, "done", id, "--outcome", outcome, "--evidence", evidence)
		}
		first := do(w1, "v2 routes are designed", "docs/v2-routes.md lists all 14 routes")
		second := do(w1, "v2 handlers are implemented", "go test ./api/v2 passes")
		for _, res := range []api.DoneResult{first, second} {
			if slices.Contains(s6IDs(res.NowReady), goal) {
				t.Errorf("closing %s made the goal ready although %v is still open", res.Task.ID, left)
			}
		}
		if got := s6Task(t, checker, goal); got.State != api.StateGoal {
			t.Errorf("with one child open the goal is %q, want %q", got.State, api.StateGoal)
		}
		s6Fails(t, checker.JSON(nil, "claim", goal), api.CodeConflict)
		// DESIGN 5, done: "Live children: conflict listing them."
		s6Fails(t, checker.JSON(nil, "done", goal, "--outcome", "v2 API shipped", "--evidence", "two of three children are closed"), api.CodeConflict)

		// One session starts on the last child and hands it off without finishing ...
		started := s6Run[api.ClaimResult](t, w3, "claim", "--next")
		if !started.Claimed || started.Brief == nil || !slices.Equal(left, []string{started.Brief.Task.ID}) {
			t.Fatalf("claim --next handed out %+v, want the last open child %v", started.Brief, left)
		}
		if note := s6Run[api.NoteResult](t, w3, "note", "The web client is migrated; the mobile client is left.", "--handoff"); !note.Released {
			t.Fatalf("the handoff did not give the claim back: %+v", note)
		}

		// ... and another finishes it. "When the last child closes, the goal itself
		// becomes ready."
		last := do(w2, "all clients call v2", "grep finds no /v1/ call in clients/")
		if !slices.Contains(s6IDs(last.NowReady), goal) {
			t.Errorf("closing the last child reports %v as now ready, want the goal %s (DESIGN 5: \"NowReady lists up to 3 tasks this made ready\")", s6IDs(last.NowReady), goal)
		}
		if ready := s6Ready(t, checker); !slices.Equal(s6IDs(ready.Tasks), []string{goal}) || ready.Queue.Goals != 0 {
			t.Errorf("after the last child closed the ready queue is %v with %d goals, want only the goal %s", s6IDs(ready.Tasks), ready.Queue.Goals, goal)
		}
		if got := s6Task(t, checker, goal); got.State != api.StateReady {
			t.Errorf("after the last child closed the goal is %q, want ready", got.State)
		}

		// "A session that did none of the children claims it". The sessions that did
		// them are passed over by claim --next (DESIGN 4, rule 5: "claim --next skips
		// such goals (\"you did its children\")") and refused when they name the goal
		// (rule 5: "A parent's completion check is refused for a session that did any of
		// its children"). That goes for the session that only started on one, too
		// (DECISIONS: "\"Did any of its children\" means any session with a claim or
		// done event on a descendant, not only the one that closed it").
		for _, worker := range []*bintest.Actor{w1, w2, w3} {
			passed := s6Run[api.ClaimResult](t, worker, "claim", "--next")
			if passed.Claimed {
				t.Fatalf("claim --next handed %s to a session that worked on one of the goal's children", passed.Brief.Task.ID)
			}
			if len(passed.Skipped) != 1 || passed.Skipped[0].ID != goal || passed.Skipped[0].Reason != "you did its children" {
				t.Errorf("claim --next by a session that worked on a child reports skipped %+v, want %s \"you did its children\"", passed.Skipped, goal)
			}
			s6Fails(t, worker.JSON(nil, "claim", goal), api.CodeRefused)
			s6Fails(t, worker.JSON(nil, "done", goal, "--outcome", "v2 API shipped", "--evidence", "I did the work"), api.CodeRefused)
		}
		if got := s6Task(t, checker, goal); got.State != api.StateReady || got.Claim != nil {
			t.Fatalf("after the refusals the goal is %q with claim %+v, want it still ready and unclaimed", got.State, got.Claim)
		}

		// A session that did none of them is handed the goal, as its completion check.
		check := s6Run[api.ClaimResult](t, checker, "claim", "--next")
		if !check.Claimed || check.Brief == nil || check.Brief.Task.ID != goal {
			t.Fatalf("claim --next by a session that did none of the children handed out %+v, want the goal %s", check.Brief, goal)
		}
		if check.Check != api.CheckIndependent {
			t.Errorf("the claim is recorded as check %q, want %q", check.Check, api.CheckIndependent)
		}
		// SPEC, Conventions: "Safe to retry: repeating claim or done from the same
		// session changes nothing."
		if retry := s6Run[api.ClaimResult](t, checker, "claim", goal); !retry.Claimed || !retry.Already || retry.Check != api.CheckIndependent {
			t.Errorf("the same claim again: claimed=%v already=%v check=%q, want it taken as a retry of the same check", retry.Claimed, retry.Already, retry.Check)
		}
		// "... and checks the goal's own criteria": the brief it was handed carries
		// them, and what each child came to.
		if dw := check.Brief.Task.DoneWhen; len(dw) != 1 || dw[0].Text != s6GoalCriterion {
			t.Errorf("the brief of the goal carries the criteria %+v, want %q", dw, s6GoalCriterion)
		}
		if got := s6IDs(check.Brief.Children); !s6SameSet(got, kids) {
			t.Errorf("the brief of the goal lists the children %v, want %v", got, kids)
		}
		for _, kid := range check.Brief.Children {
			if kid.Status != api.StatusDone || kid.Outcome == "" {
				t.Errorf("the brief of the goal shows child %s as %s with outcome %q, want done with its outcome", kid.ID, kid.Status, kid.Outcome)
			}
		}
		// The same in the text a session reads (DESIGN 7: "done when / 1. ...").
		if out := checker.Run("show", goal).OK().Stdout; !strings.Contains(out, "done when\n  1. "+s6GoalCriterion+"\n") {
			t.Errorf("show of the goal does not print its done-when:\n%s", out)
		}

		// "It ... closes the goal with evidence". Evidence is not optional.
		s6Fails(t, checker.JSON(nil, "done", goal, "--outcome", "v2 API shipped"), api.CodeUsage)
		closed := s6Run[api.DoneResult](t, checker, "done", goal, "--outcome", "v2 API shipped", "--evidence", "contract suite against staging: 212 passed, 0 failed")
		if closed.Task.Status != api.StatusDone || closed.Check != api.CheckIndependent {
			t.Errorf("done on the goal: status %q, check %q; want done, %q", closed.Task.Status, closed.Check, api.CheckIndependent)
		}
		if retry := s6Run[api.DoneResult](t, checker, "done", goal, "--outcome", "v2 API shipped", "--evidence", "contract suite against staging: 212 passed, 0 failed"); !retry.Already {
			t.Errorf("the same done again: %+v, want it taken as a retry", retry)
		}
		// DESIGN 5, done: "Another session on a done task: conflict showing the outcome."
		late := s6Fails(t, w1.JSON(nil, "done", goal, "--outcome", "v2 is out", "--evidence", "I saw it in production", "--self-check"), api.CodeConflict)
		if !strings.Contains(late.Message, "v2 API shipped") {
			t.Errorf("the refused second close does not show the outcome the goal was closed with: %q", late.Message)
		}
		final := s6Task(t, ana, goal)
		if final.Status != api.StatusDone || final.Outcome != "v2 API shipped" ||
			final.Evidence != "contract suite against staging: 212 passed, 0 failed" || final.ClosedBy != "sess-check" {
			t.Errorf("the closed goal: status %q, outcome %q, evidence %q, closed by %q", final.Status, final.Outcome, final.Evidence, final.ClosedBy)
		}
		if ready := s6Ready(t, w1); ready.Total != 0 {
			t.Errorf("after the goal closed the ready queue still holds %v", s6IDs(ready.Tasks))
		}
		// A goal that passed its check is finished: it takes no new work under it
		// (DESIGN 4, rule 5: "add --parent and update --parent refuse a closed parent").
		s6Fails(t, w1.JSON(nil, "add", "Add rate limits to the v2 API", "--parent", goal, "--done-when", "a burst of 100 requests gets 429"), api.CodeConflict)

		// Rule 5: "The log records which happened." DESIGN 4: "The claim (or the direct
		// done) event then records check ... \"independent\" or \"self\"".
		claims := s6Events(t, ana, goal, "claim")
		if n := len(claims); n == 0 || claims[n-1].Session != "sess-check" || s6Data(t, claims[n-1]).Check != api.CheckIndependent {
			t.Errorf("the log of the goal has the claims %+v, want the last one by sess-check recorded as an independent check", claims)
		}
	})
}

// "It either closes the goal with evidence or reopens work with the specific failure."
// This is the second half: the child goes back with the failure in words, is redone, and
// the goal comes back for another check.
func TestS6FailedCheckReopensWorkWithTheSpecificFailure(t *testing.T) {
	bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
		ana := w.Actor("ana", api.KindPerson, "ana-term")
		w1 := w.Actor("claude-code", api.KindAgent, "sess-w1")
		w2 := w.Actor("codex", api.KindAgent, "sess-w2")
		checker := w.Actor("claude-code", api.KindAgent, "sess-check-1")
		second := w.Actor("codex", api.KindAgent, "sess-check-2")

		goal, kids := s6Goal(t, w, ana)
		s6Do(t, w1, kids[0], "v2 routes are designed", "docs/v2-routes.md lists all 14 routes")
		s6Do(t, w1, kids[1], "v2 handlers are implemented", "go test ./api/v2 passes")
		s6Do(t, w2, kids[2], "all clients call v2", "grep finds no /v1/ call in clients/")

		check := s6Run[api.ClaimResult](t, checker, "claim", "--next")
		if !check.Claimed || check.Brief == nil || check.Brief.Task.ID != goal || check.Check != api.CheckIndependent {
			t.Fatalf("the checker was handed %+v (check %q), want the goal %s as an independent check", check.Brief, check.Check, goal)
		}

		// "... reopens work with the specific failure". Without the failure there is
		// nothing for the next session to start from, so it is required (DESIGN 5,
		// reopen: "done → open: Because required"), and a refused command changes
		// nothing (api: "An operation that fails changes nothing").
		s6Fails(t, checker.JSON(nil, "reopen", kids[1]), api.CodeUsage)
		if got := s6Task(t, checker, kids[1]); got.Status != api.StatusDone {
			t.Fatalf("after a refused reopen the child is %q, want it still done", got.Status)
		}

		const failure = "POST /v2/items answers 500 when the body is empty; the contract says 400"
		reopened := s6Run[api.ReopenResult](t, checker, "reopen", kids[1], "--because", failure)
		if reopened.Task.ID != kids[1] || reopened.Task.Status != api.StatusOpen || reopened.Task.State != api.StateReady {
			t.Errorf("the reopened child: %+v, want %s open and ready", reopened.Task, kids[1])
		}
		// DESIGN 4, rule 5: "while a session holds a goal on a claim recorded as a
		// check, its reopen of a descendant ... releases the goal with event
		// check_failed (data: the failure text ...). That is a bounce on the goal."
		if reopened.CheckFailed != goal {
			t.Errorf("reopen reports the failed check of %q, want %s", reopened.CheckFailed, goal)
		}
		if len(reopened.Raised) != 0 {
			t.Errorf("one failed check raised a problem for the person: %+v", reopened.Raised)
		}
		// The same command again is a retry and fails nothing a second time (DESIGN 5,
		// reopen: "On a task that is already live: Already only when the latest event on
		// it is this session's own reopen (a retry)").
		if retry := s6Run[api.ReopenResult](t, checker, "reopen", kids[1], "--because", failure); !retry.Already || retry.CheckFailed != "" || len(retry.Raised) != 0 {
			t.Errorf("the same reopen again: %+v, want it taken as a retry that changes nothing", retry)
		}
		held := s6Task(t, checker, goal)
		if held.Status != api.StatusOpen || held.Claim != nil || held.State != api.StateGoal {
			t.Errorf("after the failed check the goal is %s (%s) with claim %+v, want open, unclaimed and waiting for its child", held.State, held.Status, held.Claim)
		}
		if held.Bounces != 1 {
			t.Errorf("after one failed check the goal counts %d bounces, want 1", held.Bounces)
		}
		failed := s6Events(t, ana, goal, "check_failed")
		if len(failed) != 1 || failed[0].Session != "sess-check-1" || s6Data(t, failed[0]).Because != failure {
			t.Errorf("the log of the goal has the failed checks %+v, want one by sess-check-1 with the failure text", failed)
		}

		// The child is the only work there is, and it carries the failure: the outcome
		// it was closed with is gone, and the checker's words are a problem note
		// (DESIGN 5, reopen: "appends a problem note with it; clears outcome,
		// evidence").
		if ready := s6Ready(t, w2); !slices.Equal(s6IDs(ready.Tasks), []string{kids[1]}) {
			t.Errorf("after the failed check the ready queue is %v, want only the reopened child %s", s6IDs(ready.Tasks), kids[1])
		}
		redo := s6Run[api.ClaimResult](t, w2, "claim", "--next")
		if !redo.Claimed || redo.Brief == nil || redo.Brief.Task.ID != kids[1] {
			t.Fatalf("claim --next handed out %+v, want the reopened child %s", redo.Brief, kids[1])
		}
		if redo.Brief.Task.Outcome != "" || redo.Brief.Task.Evidence != "" {
			t.Errorf("the reopened child still carries outcome %q and evidence %q", redo.Brief.Task.Outcome, redo.Brief.Task.Evidence)
		}
		var problems []api.Note
		for _, n := range redo.Brief.Notes {
			if n.Kind == api.NoteProblem {
				problems = append(problems, n)
			}
		}
		if len(problems) != 1 || problems[0].Body != failure || problems[0].Session != "sess-check-1" {
			t.Errorf("the brief of the reopened child has the notes %+v, want one problem note, by sess-check-1, with the failure", redo.Brief.Notes)
		}
		// The session that redoes it reads the failure in the text of the brief.
		if out := w2.Run("show", kids[1]).OK().Stdout; !strings.Contains(out, failure) {
			t.Errorf("show of the reopened child does not print the failure:\n%s", out)
		}

		// The child is redone, and the goal comes back for a check.
		fixed := s6Run[api.DoneResult](t, w2, "done", kids[1], "--outcome", "v2 handlers reject an empty body with 400", "--evidence", "TestItemsEmptyBody passes; curl -d '' answers 400")
		if !slices.Contains(s6IDs(fixed.NowReady), goal) {
			t.Errorf("closing the redone child reports %v as now ready, want the goal %s", s6IDs(fixed.NowReady), goal)
		}
		if ready := s6Ready(t, w2); !slices.Equal(s6IDs(ready.Tasks), []string{goal}) {
			t.Errorf("after the child was redone the ready queue is %v, want only the goal %s", s6IDs(ready.Tasks), goal)
		}

		// Not straight back to the session that has just failed it (DESIGN 4, rule 3:
		// "tasks whose latest bounce is this session's own voluntary release (handoff,
		// released or failed check): it just gave the task up, so it is not handed
		// straight back"), and still not to the sessions that did its children.
		again := s6Run[api.ClaimResult](t, checker, "claim", "--next")
		if again.Claimed || len(again.Skipped) != 1 || again.Skipped[0].ID != goal || again.Skipped[0].Reason != "you released it" {
			t.Errorf("claim --next by the session that failed the check: claimed=%v, skipped %+v; want nothing claimed and %s skipped, \"you released it\"", again.Claimed, again.Skipped, goal)
		}
		if again.Claimed {
			t.FailNow()
		}
		for _, worker := range []*bintest.Actor{w1, w2} {
			if passed := s6Run[api.ClaimResult](t, worker, "claim", "--next"); passed.Claimed {
				t.Fatalf("claim --next handed %s to a session that did one of the goal's children", passed.Brief.Task.ID)
			}
		}

		// Another session that did none of the children gets it, checks, and this time
		// closes it with evidence.
		recheck := s6Run[api.ClaimResult](t, second, "claim", "--next")
		if !recheck.Claimed || recheck.Brief == nil || recheck.Brief.Task.ID != goal || recheck.Check != api.CheckIndependent {
			t.Fatalf("the second checker was handed %+v (check %q), want the goal %s as an independent check", recheck.Brief, recheck.Check, goal)
		}
		closed := s6Run[api.DoneResult](t, second, "done", goal, "--outcome", "v2 API shipped", "--evidence", "contract suite against staging: 212 passed, 0 failed")
		if closed.Task.Status != api.StatusDone || closed.Check != api.CheckIndependent {
			t.Errorf("done on the goal: status %q, check %q; want done, %q", closed.Task.Status, closed.Check, api.CheckIndependent)
		}
		// One failed round is far from three: nobody asked the person anything.
		if dg := s6Run[api.DigestResult](t, ana, "digest"); dg.NeedsYouTotal != 0 || dg.StuckTotal != 0 {
			t.Errorf("after one failed round the digest has %d questions and %d stuck tasks, want none", dg.NeedsYouTotal, dg.StuckTotal)
		}
	})
}

// "After three failed rounds the tool raises a problem for the person and stops handing
// the goal out." Rule 6 gives the rest: the tool "holds the task until it is answered".
func TestS6ThreeFailedRoundsRaiseAProblemForThePerson(t *testing.T) {
	bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
		ana := w.Actor("ana", api.KindPerson, "ana-term")
		worker := w.Actor("codex", api.KindAgent, "sess-work")
		// A session that did none of the children and never failed a check: whenever
		// the goal can be handed out at all, it can be handed to this one.
		idle := w.Actor("claude-code", api.KindAgent, "sess-idle")

		goal, kids := s6Goal(t, w, ana)
		for i, kid := range kids {
			s6Do(t, worker, kid, s6Outcomes[i], "checked by hand")
		}

		// Three rounds. In each a session that did none of the children is handed the
		// goal, finds one child wanting and reopens it with the specific failure; the
		// child is redone; the goal is ready again.
		failures := []string{
			"docs/v2-routes.md lists DELETE /v2/items, which the router does not have",
			"POST /v2/items answers 500 when the body is empty; the contract says 400",
			"the mobile client still calls /v1/login",
		}
		var raised []api.Question
		for round, failure := range failures {
			checker := w.Actor("claude-code", api.KindAgent, []string{"sess-check-1", "sess-check-2", "sess-check-3"}[round])
			check := s6Run[api.ClaimResult](t, checker, "claim", "--next")
			if !check.Claimed || check.Brief == nil || check.Brief.Task.ID != goal || check.Check != api.CheckIndependent {
				t.Fatalf("round %d: the checker was handed %+v (check %q), want the goal %s as an independent check", round+1, check.Brief, check.Check, goal)
			}
			if check.Brief.Task.Bounces != round {
				t.Errorf("round %d: the goal counts %d bounces when it is handed out, want %d", round+1, check.Brief.Task.Bounces, round)
			}
			reopened := s6Run[api.ReopenResult](t, checker, "reopen", kids[round], "--because", failure)
			if reopened.CheckFailed != goal {
				t.Errorf("round %d: reopen reports the failed check of %q, want %s", round+1, reopened.CheckFailed, goal)
			}
			if round < 2 {
				// Not after one failed round and not after two.
				if len(reopened.Raised) != 0 {
					t.Fatalf("round %d: a problem was raised before the third failed round: %+v", round+1, reopened.Raised)
				}
				redone := s6Do(t, worker, kids[round], s6Outcomes[round]+", again", "checked by hand after the fix")
				if !slices.Contains(s6IDs(redone.NowReady), goal) {
					t.Errorf("round %d: closing the redone child reports %v as now ready, want the goal %s", round+1, s6IDs(redone.NowReady), goal)
				}
				continue
			}
			raised = reopened.Raised
		}

		// "... the tool raises a problem for the person". DESIGN 4, rule 6: "kind
		// problem, source retry_cap, asked by actor Bycatch, text naming the counts and the
		// last reason".
		if len(raised) != 1 {
			t.Fatalf("the third failed round raised %d problems, want one: %+v", len(raised), raised)
		}
		problem := raised[0]
		if problem.Kind != api.QuestionKindProblem || problem.Source != api.QuestionSourceRetryCap || problem.Task != goal ||
			!problem.Open || problem.AskedBy != brand.SystemActor() {
			t.Errorf("the problem raised: %+v, want an open problem on %s from the retry cap, asked by %s", problem, goal, brand.SystemActor())
		}
		for _, part := range []string{goal, "3 times", failures[2]} {
			if !strings.Contains(problem.Text, part) {
				t.Errorf("the text of the problem does not mention %q: %q", part, problem.Text)
			}
		}
		if got := s6Task(t, idle, goal); got.State != api.StateStuck || got.Claim != nil {
			t.Errorf("after three failed rounds the goal is %q with claim %+v, want stuck and unclaimed", got.State, got.Claim)
		}

		// "... and stops handing the goal out." The third child is redone as the others
		// were, so nothing but the problem stands between the goal and the queue.
		redone := s6Do(t, worker, kids[2], s6Outcomes[2]+", again", "checked by hand after the fix")
		if slices.Contains(s6IDs(redone.NowReady), goal) {
			t.Errorf("closing the last redone child reports the goal as now ready although a person has to look first")
		}
		if ready := s6Ready(t, idle); ready.Total != 0 || len(ready.Tasks) != 0 || ready.Queue.Stuck != 1 {
			t.Errorf("the ready queue is %v (total %d) and counts %d stuck, want it empty with 1 stuck", s6IDs(ready.Tasks), ready.Total, ready.Queue.Stuck)
		}
		nothing := s6Run[api.ClaimResult](t, idle, "claim", "--next")
		if nothing.Claimed {
			t.Fatalf("claim --next handed out %s although the retry cap holds it", nothing.Brief.Task.ID)
		}
		// DESIGN 5, claim: "--next with nothing to hand out: Claimed=false, no error,
		// Queue counts".
		if nothing.Queue == nil || nothing.Queue.Stuck != 1 || nothing.Queue.Ready != 0 {
			t.Errorf("claim --next with nothing to hand out reports the queue %+v, want 0 ready and 1 stuck", nothing.Queue)
		}
		// Nor is it to be had by name (DESIGN 5, claim: "An explicit claim of a task that
		// is not ready fails with conflict and says why and what to do (the blocker,
		// the question, ...)").
		byName := s6Fails(t, idle.JSON(nil, "claim", goal), api.CodeConflict)
		if !strings.Contains(byName.Message, problem.ID) {
			t.Errorf("the refused claim does not name the problem %s: %q", problem.ID, byName.Message)
		}
		// Nor does the session that did the children get it, as before.
		if passed := s6Run[api.ClaimResult](t, worker, "claim", "--next"); passed.Claimed {
			t.Fatalf("claim --next handed %s to the session that did the goal's children", passed.Brief.Task.ID)
		}
		// And insisting on a self-check does not get around the hold: --self-check
		// overrides rule 5, not rule 6 ("holds the task until it is answered").
		if insist := s6Run[api.ClaimResult](t, worker, "claim", "--next", "--self-check"); insist.Claimed {
			t.Fatalf("claim --next --self-check handed out %s although the retry cap holds it", insist.Brief.Task.ID)
		}
		s6Fails(t, worker.JSON(nil, "claim", goal, "--self-check"), api.CodeConflict)
		if got := s6Task(t, idle, goal); got.State != api.StateStuck || got.Claim != nil {
			t.Fatalf("after the refused claims the goal is %q with claim %+v, want it still stuck and unclaimed", got.State, got.Claim)
		}

		// The person finds it in the digest, under what needs them and under stuck ...
		dg := s6Run[api.DigestResult](t, ana, "digest")
		if dg.NeedsYouTotal != 1 || len(dg.NeedsYou) != 1 || dg.NeedsYou[0].ID != problem.ID || dg.NeedsYou[0].Kind != api.QuestionKindProblem {
			t.Errorf("the digest needs the person for %+v (total %d), want the problem %s", dg.NeedsYou, dg.NeedsYouTotal, problem.ID)
		}
		if dg.StuckTotal != 1 || len(dg.Stuck) != 1 || dg.Stuck[0].Task.ID != goal || dg.Stuck[0].Question != problem.ID || !strings.Contains(dg.Stuck[0].Reason, "3 times") {
			t.Errorf("the digest lists as stuck %+v (total %d), want the goal %s, held by %s, with a reason that counts 3 times", dg.Stuck, dg.StuckTotal, goal, problem.ID)
		}
		text := ana.Run("digest").OK().Stdout
		if first, _, _ := strings.Cut(text, "\n"); !strings.HasPrefix(first, "NEEDS YOU 1 ") || !strings.Contains(first, problem.ID+" problem ") {
			t.Errorf("the digest does not begin with the problem %s under NEEDS YOU 1:\n%s", problem.ID, text)
		}
		if line := s6Line(text, "STUCK 1"); !strings.Contains(line, goal+" ") {
			t.Errorf("the digest does not show the goal %s under STUCK 1:\n%s", goal, text)
		}
		// ... and every session sees it in its briefing (SPEC, Commands: prime shows
		// "your claims, the top of the queue, open questions, grooming count").
		pr := s6Run[api.PrimeResult](t, idle, "prime")
		if pr.QuestionsOpen != 1 || len(pr.Questions) != 1 || pr.Questions[0].ID != problem.ID || pr.Questions[0].Task != goal {
			t.Errorf("prime lists the open questions %+v (total %d), want the problem %s on %s", pr.Questions, pr.QuestionsOpen, problem.ID, goal)
		}
		if pr.ReadyTotal != 0 || len(pr.Ready) != 0 || pr.Queue.Stuck != 1 {
			t.Errorf("prime shows %d ready (%v) and %d stuck, want none ready and 1 stuck", pr.ReadyTotal, s6IDs(pr.Ready), pr.Queue.Stuck)
		}
		if out := idle.Run("prime").OK().Stdout; !strings.Contains(out, problem.ID+" problem ") {
			t.Errorf("the prime text does not show the problem %s:\n%s", problem.ID, out)
		}

		// Rule 6: the tool "holds the task until it is answered", and the answer has to
		// be a person's. An agent can neither give one nor retire the problem (DESIGN
		// 4, rule 6: "A retry-cap question cannot be withdrawn").
		s6Fails(t, idle.JSON(nil, "answer", problem.ID, "Looks fine now, carry on"), api.CodeRefused)
		s6Fails(t, idle.JSON(nil, "answer", problem.ID, "No longer needed", "--withdraw"), api.CodeRefused)
		if got := s6Task(t, idle, goal); got.State != api.StateStuck {
			t.Fatalf("after an agent's refused answers the goal is %q, want it still stuck", got.State)
		}

		// The person answers, and the goal is handed out again.
		const answer = "The contract suite is the bar. Check against it and nothing else."
		answered := s6Run[api.AnswerResult](t, ana, "answer", problem.ID, answer)
		if answered.Question.Status != api.QuestionAnswered || answered.Question.Open || answered.Question.AnsweredBy != "ana" {
			t.Errorf("the answered problem: %+v", answered.Question)
		}
		if answered.Task == nil || answered.Task.ID != goal || answered.Task.State != api.StateReady {
			t.Errorf("answer returned the task %+v, want the goal %s, ready", answered.Task, goal)
		}
		if ready := s6Ready(t, idle); !slices.Equal(s6IDs(ready.Tasks), []string{goal}) || ready.Queue.Stuck != 0 {
			t.Errorf("after the answer the ready queue is %v with %d stuck, want the goal %s and none stuck", s6IDs(ready.Tasks), ready.Queue.Stuck, goal)
		}
		check := s6Run[api.ClaimResult](t, idle, "claim", "--next")
		if !check.Claimed || check.Brief == nil || check.Brief.Task.ID != goal || check.Check != api.CheckIndependent {
			t.Fatalf("after the answer claim --next handed out %+v (check %q), want the goal %s as an independent check", check.Brief, check.Check, goal)
		}
		// The checker reads what the person said, and the count starts again (DESIGN 4,
		// rule 6: "Answering resets the count").
		var seen bool
		for _, q := range check.Brief.Questions {
			seen = seen || (q.ID == problem.ID && q.Answer == answer)
		}
		if !seen {
			t.Errorf("the brief of the goal carries the questions %+v, want %s with the person's answer", check.Brief.Questions, problem.ID)
		}
		if check.Brief.Task.Bounces != 0 {
			t.Errorf("after the answer the goal counts %d bounces, want 0", check.Brief.Task.Bounces)
		}
		closed := s6Run[api.DoneResult](t, idle, "done", goal, "--outcome", "v2 API shipped", "--evidence", "contract suite against staging: 212 passed, 0 failed")
		if closed.Task.Status != api.StatusDone || closed.Check != api.CheckIndependent {
			t.Errorf("done on the goal: status %q, check %q; want done, %q", closed.Task.Status, closed.Check, api.CheckIndependent)
		}
		if after := s6Run[api.DigestResult](t, ana, "digest"); after.NeedsYouTotal != 0 || after.StuckTotal != 0 {
			t.Errorf("after the goal closed the digest has %d questions and %d stuck tasks, want none", after.NeedsYouTotal, after.StuckTotal)
		}
	})
}

// Rule 5: "A parent's completion check is refused for a session that did any of its
// children, unless --self-check is given. The log records which happened."
// It can say so when it takes the goal, or when it closes the goal without taking it
// first (DESIGN 4, rule 5: "claiming it or closing it is its completion check. The claim
// (or the direct done) event then records check").
func TestS6SelfCheckIsAllowedOnRequestAndLogged(t *testing.T) {
	const outcome, evidence = "v2 API shipped", "contract suite against staging: 212 passed, 0 failed"
	for _, way := range []struct {
		name  string
		event string // the log entry that records the check
		close func(t *testing.T, solo *bintest.Actor, goal string) api.DoneResult
	}{
		{
			name:  "by claiming the goal",
			event: "claim",
			close: func(t *testing.T, solo *bintest.Actor, goal string) api.DoneResult {
				own := s6Run[api.ClaimResult](t, solo, "claim", goal, "--self-check")
				if !own.Claimed || own.Brief == nil || own.Brief.Task.ID != goal || own.Check != api.CheckSelf {
					t.Fatalf("claim --self-check: %+v (check %q), want the goal %s claimed as a self-check", own.Brief, own.Check, goal)
				}
				return s6Run[api.DoneResult](t, solo, "done", goal, "--outcome", outcome, "--evidence", evidence)
			},
		},
		{
			name:  "by closing the goal directly",
			event: "done",
			close: func(t *testing.T, solo *bintest.Actor, goal string) api.DoneResult {
				return s6Run[api.DoneResult](t, solo, "done", goal, "--outcome", outcome, "--evidence", evidence, "--self-check")
			},
		},
	} {
		t.Run(way.name, func(t *testing.T) {
			bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
				ana := w.Actor("ana", api.KindPerson, "ana-term")
				solo := w.Actor("claude-code", api.KindAgent, "sess-solo")

				goal, kids := s6Goal(t, w, ana)
				for i, kid := range kids {
					s6Do(t, solo, kid, s6Outcomes[i], "checked by hand")
				}

				// The session that did all of it is not handed the goal and may neither
				// take nor close it ...
				passed := s6Run[api.ClaimResult](t, solo, "claim", "--next")
				if passed.Claimed || len(passed.Skipped) != 1 || passed.Skipped[0].ID != goal {
					t.Fatalf("claim --next by the session that did the children: claimed=%v, skipped %+v; want the goal %s skipped", passed.Claimed, passed.Skipped, goal)
				}
				for _, refused := range []*api.Error{
					s6Fails(t, solo.JSON(nil, "claim", goal), api.CodeRefused),
					s6Fails(t, solo.JSON(nil, "done", goal, "--outcome", outcome, "--evidence", evidence), api.CodeRefused),
				} {
					// ... and the refusal says how to insist.
					if !strings.Contains(strings.Join(refused.Hints, "\n"), "--self-check") {
						t.Errorf("the refusal does not mention --self-check: %+v", refused.Hints)
					}
				}
				if got := s6Task(t, solo, goal); got.Status != api.StatusOpen || got.Claim != nil {
					t.Fatalf("after the refusals the goal is %s with claim %+v, want it open and unclaimed", got.Status, got.Claim)
				}

				// ... unless it says so.
				closed := way.close(t, solo, goal)
				if closed.Task.Status != api.StatusDone || closed.Check != api.CheckSelf {
					t.Errorf("done on the goal: status %q, check %q; want done, %q", closed.Task.Status, closed.Check, api.CheckSelf)
				}

				// "The log records which happened."
				events := s6Events(t, ana, goal, way.event)
				if n := len(events); n == 0 || events[n-1].Session != "sess-solo" || s6Data(t, events[n-1]).Check != api.CheckSelf {
					t.Errorf("the log of the goal has the %s events %+v, want the last one by sess-solo recorded as a self-check", way.event, events)
				}
			})
		})
	}
}

// A goal that passed its check does not stay closed over work that came back. DESIGN 4,
// rule 5: "A done task has no live children: ... making a task live again (reopen of a
// done task, undo of a cancel) reopens each done ancestor with it (event reopen with
// cascade: true, not a bounce), so the goal gets its check again." Along the way: a
// canceled child closes like a done one (DESIGN 3: `"closed" means done or canceled`).
func TestS6AClosedGoalIsCheckedAgainWhenAChildComesBack(t *testing.T) {
	bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
		ana := w.Actor("ana", api.KindPerson, "ana-term")
		worker := w.Actor("codex", api.KindAgent, "sess-work")
		checker := w.Actor("claude-code", api.KindAgent, "sess-check-1")
		late := w.Actor("claude-code", api.KindAgent, "sess-late")
		second := w.Actor("codex", api.KindAgent, "sess-check-2")

		goal, kids := s6Goal(t, w, ana)
		s6Do(t, worker, kids[0], s6Outcomes[0], "checked by hand")
		s6Do(t, worker, kids[1], s6Outcomes[1], "checked by hand")
		// The last child is not done but dropped. That closes it, and the goal is ready.
		if got := s6Task(t, worker, goal); got.State != api.StateGoal {
			t.Fatalf("with one child open the goal is %q, want %q", got.State, api.StateGoal)
		}
		s6Run[api.CancelResult](t, worker, "cancel", kids[2], "--reason", "the vendor migrates the clients; nothing is left for us to do")
		if ready := s6Ready(t, checker); !slices.Equal(s6IDs(ready.Tasks), []string{goal}) {
			t.Fatalf("after the last child was canceled the ready queue is %v, want only the goal %s", s6IDs(ready.Tasks), goal)
		}

		check := s6Run[api.ClaimResult](t, checker, "claim", "--next")
		if !check.Claimed || check.Brief == nil || check.Brief.Task.ID != goal || check.Check != api.CheckIndependent {
			t.Fatalf("the checker was handed %+v (check %q), want the goal %s as an independent check", check.Brief, check.Check, goal)
		}
		s6Run[api.DoneResult](t, checker, "done", goal, "--outcome", "v2 API shipped", "--evidence", "contract suite against staging: 212 passed, 0 failed")

		// A week later a session finds that one of the children did not hold.
		w.Advance(7 * 24 * time.Hour)
		const failure = "since the proxy upgrade PUT /v2/items/{id} answers 404; the contract suite fails on it"
		back := s6Run[api.ReopenResult](t, late, "reopen", kids[1], "--because", failure)
		if !slices.Equal(back.Reopened, []string{goal}) {
			t.Errorf("reopening a child of a done goal reports the reopened ancestors %v, want the goal %s", back.Reopened, goal)
		}
		// Nobody held the goal on a check, so no check has failed and nothing bounced.
		if back.CheckFailed != "" || len(back.Raised) != 0 {
			t.Errorf("reopening a child of a done goal reports a failed check %q and problems %+v, want neither", back.CheckFailed, back.Raised)
		}
		again := s6Task(t, late, goal)
		if again.Status != api.StatusOpen || again.State != api.StateGoal || again.Outcome != "" || again.Evidence != "" {
			t.Errorf("the goal above the reopened child is %s (%s) with outcome %q, want it open again, waiting for its child, its result cleared", again.State, again.Status, again.Outcome)
		}
		if again.Bounces != 0 {
			t.Errorf("the goal counts %d bounces for being reopened with its child, want 0", again.Bounces)
		}

		// The child is redone, and the goal gets its check again, from a session that
		// did none of the children.
		redone := s6Do(t, worker, kids[1], s6Outcomes[1]+", behind the new proxy too", "contract suite: PUT /v2/items/{id} passes")
		if !slices.Contains(s6IDs(redone.NowReady), goal) {
			t.Errorf("closing the redone child reports %v as now ready, want the goal %s", s6IDs(redone.NowReady), goal)
		}
		if passed := s6Run[api.ClaimResult](t, worker, "claim", "--next"); passed.Claimed {
			t.Fatalf("claim --next handed %s to the session that did the goal's children", passed.Brief.Task.ID)
		}
		recheck := s6Run[api.ClaimResult](t, second, "claim", "--next")
		if !recheck.Claimed || recheck.Brief == nil || recheck.Brief.Task.ID != goal || recheck.Check != api.CheckIndependent {
			t.Fatalf("the second checker was handed %+v (check %q), want the goal %s as an independent check", recheck.Brief, recheck.Check, goal)
		}
		closed := s6Run[api.DoneResult](t, second, "done", goal, "--outcome", "v2 API shipped, behind the new proxy too", "--evidence", "contract suite against staging: 212 passed, 0 failed")
		if closed.Task.Status != api.StatusDone || closed.Check != api.CheckIndependent {
			t.Errorf("done on the goal: status %q, check %q; want done, %q", closed.Task.Status, closed.Check, api.CheckIndependent)
		}
	})
}

// The other way a check fails. DESIGN 4, rule 5: "while a session holds a goal on a
// claim recorded as a check, its reopen of a descendant, or its add --parent G, releases
// the goal with event check_failed (data: the failure text or the new child)". The goal
// then waits for the new child like for any other.
func TestS6MissingWorkFailsTheCheck(t *testing.T) {
	bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
		ana := w.Actor("ana", api.KindPerson, "ana-term")
		worker := w.Actor("codex", api.KindAgent, "sess-work")
		checker := w.Actor("claude-code", api.KindAgent, "sess-check-1")
		second := w.Actor("claude-code", api.KindAgent, "sess-check-2")

		goal, kids := s6Goal(t, w, ana)
		for i, kid := range kids {
			s6Do(t, worker, kid, s6Outcomes[i], "checked by hand")
		}
		check := s6Run[api.ClaimResult](t, checker, "claim", "--next")
		if !check.Claimed || check.Brief == nil || check.Brief.Task.ID != goal || check.Check != api.CheckIndependent {
			t.Fatalf("the checker was handed %+v (check %q), want the goal %s as an independent check", check.Brief, check.Check, goal)
		}

		// The contract suite needs a staging deployment that none of the children made.
		filed := s6Run[api.AddResult](t, checker, "add", "Deploy the v2 API to staging", "--parent", goal,
			"--why", "The goal's criterion is checked against staging, and staging still runs v1.",
			"--done-when", "staging answers on /v2/health")
		if filed.Created == nil {
			t.Fatalf("add --parent created nothing: %+v", filed)
		}
		missing := filed.Created.ID
		if filed.CheckFailed != goal || filed.Split != "" {
			t.Errorf("add --parent by the checker reports check_failed %q and split %q, want the failed check of %s", filed.CheckFailed, filed.Split, goal)
		}
		held := s6Task(t, checker, goal)
		if held.Status != api.StatusOpen || held.Claim != nil || held.State != api.StateGoal || held.Bounces != 1 {
			t.Errorf("after the failed check the goal is %s (%s), claim %+v, %d bounces; want open, unclaimed, waiting for its child, 1 bounce", held.State, held.Status, held.Claim, held.Bounces)
		}
		failed := s6Events(t, ana, goal, "check_failed")
		if len(failed) != 1 || failed[0].Session != "sess-check-1" || !s6Data(t, failed[0]).names(missing) {
			t.Errorf("the log of the goal has the failed checks %+v, want one by sess-check-1 that names the new child %s", failed, missing)
		}

		// The new child is done, and the goal comes back for a check by a session that
		// did none of the children: not the worker, and not the checker, which has just
		// given the goal up.
		done := s6Do(t, worker, missing, "v2 API runs on staging", "curl staging/v2/health answers 200")
		if !slices.Contains(s6IDs(done.NowReady), goal) {
			t.Errorf("closing the new child reports %v as now ready, want the goal %s", s6IDs(done.NowReady), goal)
		}
		for _, session := range []*bintest.Actor{worker, checker} {
			if passed := s6Run[api.ClaimResult](t, session, "claim", "--next"); passed.Claimed {
				t.Fatalf("claim --next handed %s to a session that worked on the goal or has just failed its check", passed.Brief.Task.ID)
			}
		}
		recheck := s6Run[api.ClaimResult](t, second, "claim", "--next")
		if !recheck.Claimed || recheck.Brief == nil || recheck.Brief.Task.ID != goal || recheck.Check != api.CheckIndependent {
			t.Fatalf("the second checker was handed %+v (check %q), want the goal %s as an independent check", recheck.Brief, recheck.Check, goal)
		}
		if got := s6IDs(recheck.Brief.Children); !s6SameSet(got, append(slices.Clone(kids), missing)) {
			t.Errorf("the brief of the goal lists the children %v, want the three and the new one %s", got, missing)
		}
		closed := s6Run[api.DoneResult](t, second, "done", goal, "--outcome", "v2 API shipped", "--evidence", "contract suite against staging: 212 passed, 0 failed")
		if closed.Task.Status != api.StatusDone || closed.Check != api.CheckIndependent {
			t.Errorf("done on the goal: status %q, check %q; want done, %q", closed.Task.Status, closed.Check, api.CheckIndependent)
		}
	})
}

// "A session that did none of the children claims it." A child of the goal can be a goal
// of its own, and whoever did a piece of it did part of the goal's work. DESIGN 4, rule
// 5: "Let W be the sessions that have a claim or done event on any descendant of the
// goal", not only on a direct child. A goal is ready only when every one of its children
// is closed, and the child that is a goal closes only after its own check.
func TestS6AGrandchildIsWorkOnTheGoalToo(t *testing.T) {
	bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
		ana := w.Actor("ana", api.KindPerson, "ana-term")
		worker := w.Actor("codex", api.KindAgent, "sess-work")
		subPlanner := w.Actor("claude-code", api.KindAgent, "sess-subplan")
		deep := w.Actor("codex", api.KindAgent, "sess-deep")
		subChecker := w.Actor("claude-code", api.KindAgent, "sess-subcheck")
		checker := w.Actor("claude-code", api.KindAgent, "sess-check")

		goal, kids := s6Goal(t, w, ana)
		// The third child turns out to be two pieces of work: a session takes it and
		// files them under it, which gives its claim back (a split).
		s6Run[api.ClaimResult](t, subPlanner, "claim", kids[2])
		var grandkids []string
		for _, g := range []struct{ title, doneWhen string }{
			{"Migrate the web client to v2", "clients/web calls no /v1/ path"},
			{"Migrate the mobile client to v2", "clients/mobile calls no /v1/ path"},
		} {
			res := s6Run[api.AddResult](t, subPlanner, "add", g.title, "--parent", kids[2], "--done-when", g.doneWhen)
			if res.Created == nil || res.Created.Parent != kids[2] {
				t.Fatalf("add --parent %s created %+v", kids[2], res.Created)
			}
			grandkids = append(grandkids, res.Created.ID)
		}

		// The first two children are done by one session, the grandchildren by another
		// that never touches a child of the goal itself.
		s6Do(t, worker, kids[0], s6Outcomes[0], "checked by hand")
		s6Do(t, worker, kids[1], s6Outcomes[1], "checked by hand")
		s6Do(t, deep, grandkids[0], "the web client calls v2", "grep finds no /v1/ call in clients/web")
		lastDeep := s6Do(t, deep, grandkids[1], "the mobile client calls v2", "grep finds no /v1/ call in clients/mobile")

		// "When the last child closes, the goal itself becomes ready": the third child
		// is not closed yet, it is only ready for its own check. The goal waits.
		if got := s6IDs(lastDeep.NowReady); !slices.Contains(got, kids[2]) || slices.Contains(got, goal) {
			t.Errorf("closing the last grandchild reports %v as now ready, want the child %s and not the goal %s", got, kids[2], goal)
		}
		if got := s6Task(t, checker, goal); got.State != api.StateGoal {
			t.Errorf("with its third child still open the goal is %q, want %q", got.State, api.StateGoal)
		}

		// The child's own check, by a session that did none of the grandchildren.
		sub := s6Run[api.ClaimResult](t, subChecker, "claim", "--next")
		if !sub.Claimed || sub.Brief == nil || sub.Brief.Task.ID != kids[2] || sub.Check != api.CheckIndependent {
			t.Fatalf("the sub-checker was handed %+v (check %q), want the child %s as an independent check", sub.Brief, sub.Check, kids[2])
		}
		closedKid := s6Run[api.DoneResult](t, subChecker, "done", kids[2], "--outcome", s6Outcomes[2], "--evidence", "both clients pass the v2 smoke test")
		if !slices.Contains(s6IDs(closedKid.NowReady), goal) {
			t.Errorf("closing the last child reports %v as now ready, want the goal %s", s6IDs(closedKid.NowReady), goal)
		}

		// The session that only did the grandchildren worked on the goal: it is passed
		// over and refused, as one that did a child is.
		passed := s6Run[api.ClaimResult](t, deep, "claim", "--next")
		if passed.Claimed {
			t.Fatalf("claim --next handed %s to a session that did two of the goal's grandchildren", passed.Brief.Task.ID)
		}
		if len(passed.Skipped) != 1 || passed.Skipped[0].ID != goal || passed.Skipped[0].Reason != "you did its children" {
			t.Errorf("claim --next by the session that did the grandchildren reports skipped %+v, want %s \"you did its children\"", passed.Skipped, goal)
		}
		s6Fails(t, deep.JSON(nil, "claim", goal), api.CodeRefused)
		s6Fails(t, deep.JSON(nil, "done", goal, "--outcome", "v2 API shipped", "--evidence", "I migrated the clients"), api.CodeRefused)
		// So are the sessions that split the child and that checked it: each has a claim
		// on a descendant of the goal.
		for _, worked := range []*bintest.Actor{worker, subPlanner, subChecker} {
			if p := s6Run[api.ClaimResult](t, worked, "claim", "--next"); p.Claimed {
				t.Fatalf("claim --next handed %s to a session with a claim under the goal", p.Brief.Task.ID)
			}
		}

		// A session that did none of it gets the goal as an independent check.
		check := s6Run[api.ClaimResult](t, checker, "claim", "--next")
		if !check.Claimed || check.Brief == nil || check.Brief.Task.ID != goal || check.Check != api.CheckIndependent {
			t.Fatalf("claim --next by a session that did none of the goal's work handed out %+v (check %q), want the goal %s as an independent check", check.Brief, check.Check, goal)
		}
		closed := s6Run[api.DoneResult](t, checker, "done", goal, "--outcome", "v2 API shipped", "--evidence", "contract suite against staging: 212 passed, 0 failed")
		if closed.Task.Status != api.StatusDone || closed.Check != api.CheckIndependent {
			t.Errorf("done on the goal: status %q, check %q; want done, %q", closed.Task.Status, closed.Check, api.CheckIndependent)
		}
	})
}

// "After three failed rounds the tool raises a problem for the person and stops handing
// the goal out." A round fails in more ways than one, and they add up. DESIGN 4, rule 6:
// "Bounce events on a task are release, expire, reopen (not the cascade) and
// check_failed"; rule 5: a checker's reopen of a descendant "or its add --parent G"
// fails the check; rule 2: a claim that expires "is a bounce". Here the first checker
// reopens a child, the second dies in the middle of its check and its claim expires,
// and the third finds work missing and files it.
func TestS6EveryKindOfFailedRoundCounts(t *testing.T) {
	bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
		ana := w.Actor("ana", api.KindPerson, "ana-term")
		worker := w.Actor("codex", api.KindAgent, "sess-work")
		idle := w.Actor("claude-code", api.KindAgent, "sess-idle")
		c1 := w.Actor("claude-code", api.KindAgent, "sess-check-1")
		c2 := w.Actor("codex", api.KindAgent, "sess-check-2")
		c3 := w.Actor("claude-code", api.KindAgent, "sess-check-3")

		goal, kids := s6Goal(t, w, ana)
		for i, kid := range kids {
			s6Do(t, worker, kid, s6Outcomes[i], "checked by hand")
		}
		handOut := func(round int, checker *bintest.Actor) api.ClaimResult {
			t.Helper()
			check := s6Run[api.ClaimResult](t, checker, "claim", "--next")
			if !check.Claimed || check.Brief == nil || check.Brief.Task.ID != goal || check.Check != api.CheckIndependent {
				t.Fatalf("round %d: the checker was handed %+v (check %q), want the goal %s as an independent check", round, check.Brief, check.Check, goal)
			}
			if check.Brief.Task.Bounces != round-1 {
				t.Errorf("round %d: the goal counts %d bounces when it is handed out, want %d", round, check.Brief.Task.Bounces, round-1)
			}
			return check
		}

		// Round 1: the check sends a child back with the specific failure.
		handOut(1, c1)
		r1 := s6Run[api.ReopenResult](t, c1, "reopen", kids[1], "--because", "POST /v2/items answers 500 when the body is empty")
		if r1.CheckFailed != goal || len(r1.Raised) != 0 {
			t.Fatalf("round 1: reopen reports check_failed %q and problems %+v, want the failed check of %s and no problem", r1.CheckFailed, r1.Raised, goal)
		}
		s6Do(t, worker, kids[1], s6Outcomes[1]+", again", "checked by hand after the fix")

		// Round 2: the checker dies without a word. Its claim runs out (SPEC, scenario 1:
		// "If A dies without a note, the claim expires, the task returns to the queue and
		// the log says why").
		second := handOut(2, c2)
		if second.Brief.Task.Claim == nil || !second.Brief.Task.Claim.ExpiresAt.After(w.Now()) {
			t.Fatalf("round 2: the checker's claim is %+v, want one that expires after %v", second.Brief.Task.Claim, w.Now())
		}
		w.Advance(second.Brief.Task.Claim.ExpiresAt.Sub(w.Now()) + time.Minute)
		if got := s6Task(t, idle, goal); got.Claim != nil || got.State != api.StateReady || got.Bounces != 2 {
			t.Errorf("round 2: after the checker's claim ran out the goal is %q with claim %+v and %d bounces, want it ready, unclaimed and 2 bounces", got.State, got.Claim, got.Bounces)
		}
		if expired := s6Events(t, ana, goal, "expire"); len(expired) != 1 || expired[0].Session != "sess-check-2" {
			t.Errorf("round 2: the log of the goal has the expiries %+v, want one, of sess-check-2's claim", expired)
		}
		if dg := s6Run[api.DigestResult](t, ana, "digest"); dg.NeedsYouTotal != 0 || dg.StuckTotal != 0 {
			t.Errorf("after two failed rounds the digest has %d questions and %d stuck tasks, want none", dg.NeedsYouTotal, dg.StuckTotal)
		}

		// Round 3: the check finds work that none of the children did, and files it.
		handOut(3, c3)
		filed := s6Run[api.AddResult](t, c3, "add", "Deploy the v2 API to staging", "--parent", goal,
			"--why", "The goal's criterion is checked against staging, and staging still runs v1.",
			"--done-when", "staging answers on /v2/health")
		if filed.Created == nil || filed.CheckFailed != goal {
			t.Fatalf("round 3: add --parent by the checker: %+v, want a new child and the failed check of %s", filed, goal)
		}
		missing := filed.Created.ID

		// "... the tool raises a problem for the person": three failed rounds of three
		// kinds, one problem, naming the count and the last failure.
		if len(filed.Raised) != 1 {
			t.Fatalf("after three failed rounds (a reopen, an expiry, missing work) %d problems were raised, want one: %+v", len(filed.Raised), filed.Raised)
		}
		problem := filed.Raised[0]
		if problem.Kind != api.QuestionKindProblem || problem.Source != api.QuestionSourceRetryCap || problem.Task != goal || !problem.Open {
			t.Errorf("the problem raised: %+v, want an open retry-cap problem on %s", problem, goal)
		}
		for _, part := range []string{goal, "3 times", missing} {
			if !strings.Contains(problem.Text, part) {
				t.Errorf("the text of the problem does not mention %q: %q", part, problem.Text)
			}
		}

		// "... and stops handing the goal out": not once the missing work is done either.
		done := s6Do(t, worker, missing, "v2 API runs on staging", "curl staging/v2/health answers 200")
		if slices.Contains(s6IDs(done.NowReady), goal) {
			t.Errorf("closing the missing work reports the goal as now ready although a person has to look first")
		}
		if got := s6Task(t, idle, goal); got.State != api.StateStuck {
			t.Errorf("after three failed rounds and the missing work done the goal is %q, want stuck", got.State)
		}
		for _, session := range []*bintest.Actor{idle, c2} {
			if p := s6Run[api.ClaimResult](t, session, "claim", "--next"); p.Claimed {
				t.Fatalf("claim --next handed out %s although the retry cap holds the goal", p.Brief.Task.ID)
			}
		}
		if dg := s6Run[api.DigestResult](t, ana, "digest"); dg.NeedsYouTotal != 1 || len(dg.NeedsYou) != 1 || dg.NeedsYou[0].ID != problem.ID {
			t.Errorf("the digest needs the person for %v (total %d), want the problem %s", dg.NeedsYou, dg.NeedsYouTotal, problem.ID)
		}
	})
}

// ---------------------------------------------------------------------------------------
// Helpers of this file
// ---------------------------------------------------------------------------------------

// s6Outcomes are what the three children come to, in the order s6Goal files them.
var s6Outcomes = [3]string{
	"v2 routes are designed",
	"v2 handlers are implemented",
	"all clients call v2",
}

// s6Run runs a command with --json, expects it to succeed and returns its typed result.
func s6Run[T any](t *testing.T, a *bintest.Actor, args ...string) T {
	t.Helper()
	var v T
	a.JSON(&v, args...).OK()
	return v
}

// s6Goal sets up "A goal has three child tasks" the way it comes about: a person files
// the goal with its own criteria; a planning session takes it, sees that it is three
// pieces of work and files them under it. That gives the planner's claim back (DESIGN
// 4, rule 5: "Split: ... its claim is given back with event split. Not a bounce."), so
// the goal starts every test unclaimed, with three ready children and no bounce.
// It returns the goal and the children in the order they were filed.
func s6Goal(t *testing.T, w *bintest.World, person *bintest.Actor) (goal string, kids []string) {
	t.Helper()
	planner := w.Actor("claude-code", api.KindAgent, "sess-plan")

	filed := s6Run[api.AddResult](t, person, "add", s6GoalTitle,
		"--why", "Partners integrate against v2 from next quarter.",
		"--done-when", s6GoalCriterion)
	if filed.Created == nil {
		t.Fatalf("add created no goal: %+v", filed)
	}
	goal = filed.Created.ID

	took := s6Run[api.ClaimResult](t, planner, "claim", "--next")
	if !took.Claimed || took.Brief == nil || took.Brief.Task.ID != goal || took.Check != "" {
		t.Fatalf("the planner was handed %+v (check %q), want the goal %s on an ordinary claim", took.Brief, took.Check, goal)
	}
	for i, child := range []struct{ title, doneWhen string }{
		{"Design v2 routes", "docs/v2-routes.md lists every route with its request and response"},
		{"Implement v2 handlers", "go test ./api/v2 passes"},
		{"Migrate clients to v2", "no client calls a /v1/ path"},
	} {
		res := s6Run[api.AddResult](t, planner, "add", child.title, "--parent", goal, "--done-when", child.doneWhen)
		if res.Created == nil || res.Created.Parent != goal {
			t.Fatalf("add --parent %s created %+v", goal, res.Created)
		}
		if i == 0 && res.Split != goal {
			t.Errorf("the first child filed under a held task reports split %q, want %s: the planner's claim goes back", res.Split, goal)
		}
		if res.CheckFailed != "" || len(res.Raised) != 0 {
			t.Errorf("filing a child under %s reports a failed check %q and problems %+v; splitting a task is neither", goal, res.CheckFailed, res.Raised)
		}
		kids = append(kids, res.Created.ID)
	}
	if got := s6Task(t, person, goal); got.Claim != nil || got.Bounces != 0 {
		t.Fatalf("after the split the goal has claim %+v and %d bounces, want it unclaimed with none", got.Claim, got.Bounces)
	}
	return goal, kids
}

// s6Do takes a task by name and finishes it.
func s6Do(t *testing.T, a *bintest.Actor, task, outcome, evidence string) api.DoneResult {
	t.Helper()
	s6Run[api.ClaimResult](t, a, "claim", task)
	res := s6Run[api.DoneResult](t, a, "done", task, "--outcome", outcome, "--evidence", evidence)
	if res.Task.Status != api.StatusDone {
		t.Fatalf("done %s left it %s", task, res.Task.Status)
	}
	return res
}

// s6Ready returns the ready queue, all of it.
func s6Ready(t *testing.T, a *bintest.Actor) api.ReadyResult {
	t.Helper()
	return s6Run[api.ReadyResult](t, a, "ready", "--limit", "100")
}

// s6Task returns one task as show sees it.
func s6Task(t *testing.T, a *bintest.Actor, task string) api.TaskDetail {
	t.Helper()
	res := s6Run[api.ShowResult](t, a, "show", task)
	if res.Brief == nil {
		t.Fatalf("show %s returned no brief", task)
	}
	return res.Brief.Task
}

// s6Fails checks a --json run that has to fail: the error class, the exit code that
// goes with it, and that the error says what to do next. It returns the error.
func s6Fails(t *testing.T, r bintest.Result, want api.Code) *api.Error {
	t.Helper()
	e := r.Err()
	if e == nil {
		t.Fatalf("exit %d and no error document, want a %s error\n--- stdout\n%s--- stderr\n%s", r.Code, want, r.Stdout, r.Stderr)
	}
	if e.Code != want || r.Code != want.ExitCode() {
		t.Errorf("failed as %s with exit %d, want %s with exit %d: %s", e.Code, r.Code, want, want.ExitCode(), e.Message)
	}
	if len(e.Hints) == 0 {
		t.Errorf("the error has no hint that says what to do next: %+v", e)
	}
	return e
}

func s6IDs(tasks []api.TaskSummary) []string {
	ids := make([]string, len(tasks))
	for i, task := range tasks {
		ids[i] = task.ID
	}
	return ids
}

// s6SameSet reports whether two lists of ids hold the same ids, in any order.
func s6SameSet(a, b []string) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(a, b)
}

// s6Line returns the line of a text that begins with prefix, or "".
func s6Line(text, prefix string) string {
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, prefix+" ") {
			return line
		}
	}
	return ""
}

// s6Events returns the log entries of one task with the given op, oldest first, read
// from the full dump (SPEC: "Every change is logged with actor, session and time").
func s6Events(t *testing.T, a *bintest.Actor, task, op string) []api.Event {
	t.Helper()
	dump := s6Run[api.ExportResult](t, a, "export")
	var out []api.Event
	for _, e := range dump.Events {
		if e.Task == task && e.Op == op {
			out = append(out, e)
		}
	}
	slices.SortFunc(out, func(x, y api.Event) int { return int(x.ID - y.ID) })
	return out
}

// s6EventData is the part of an event's data that rule 5 is about (DESIGN 4, rule 5):
// the kind of check a claim was recorded as, and what a failed check found.
type s6EventData struct {
	Check   string          `json:"check"`
	Because string          `json:"because"`
	Child   json.RawMessage `json:"child"`
}

func s6Data(t *testing.T, e api.Event) s6EventData {
	t.Helper()
	var d s6EventData
	if len(e.Data) > 0 {
		if err := json.Unmarshal(e.Data, &d); err != nil {
			t.Fatalf("the data of event %d (%s) is not a JSON object: %v\n%s", e.ID, e.Op, err, e.Data)
		}
	}
	return d
}

// names reports whether the event's data names the given task as its new child. The
// design says that it does, not how an id is written there: a number and the id as
// text both count.
func (d s6EventData) names(task string) bool {
	var n int64
	if json.Unmarshal(d.Child, &n) == nil {
		return api.TaskID(n) == task
	}
	var s string
	return json.Unmarshal(d.Child, &s) == nil && s == task
}
