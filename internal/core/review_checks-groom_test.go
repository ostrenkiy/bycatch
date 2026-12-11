package core

// Review of rules 5, 6 and 7 against SPEC and DESIGN. The tests named TestReviewFinding*
// fail on the engine as it stands, by design: each proves one departure from the
// contract and quotes the sentence it breaks. The tests named TestReviewSpec* pass:
// they pin behaviour that was checked and found right but was not tested.

import (
	"testing"

	"github.com/ostrenkiy/tq/internal/api"
)

// SPEC rule 5: "A parent's completion check is refused for a session that did any of
// its children, unless `--self-check` is given. The log records which happened."
// DESIGN section 4 rule 5: "`claim T` and `done T` by a session in W are refused
// (`refused`) unless `--self-check`. The event records `check: "independent"` or
// `check: "self"`."
//
// A session holding a goal on an independent check can come to do one of its children
// when another session reopens that child meanwhile: the checker claims and closes the
// child, then closes the goal. The gate ran once, at the claim, so the close goes
// through without --self-check and the log calls it independent.
func TestReviewFindingCheckerWhoDidAChildClosesTheGoalAsIndependent(t *testing.T) {
	w := newWorld(t)
	goal, children := goalWithChildren(w, "worker-1", "worker-2")
	checker := w.agent("checker")
	if res := checker.claim(goal); res.Check != api.CheckIndependent {
		t.Fatalf("claim of the goal recorded check %q, want independent", res.Check)
	}
	// A second session finds child 2 wrong while the check is held.
	w.agent("reviewer").reopen(children[1], "export is empty")
	// The checker, still holding the goal, does the child itself...
	checker.claim(children[1])
	checker.done(children[1])
	// ...and now did a child of the goal. Closing it without --self-check must be refused.
	_, err := call[api.DoneResult](checker, api.OpDone, api.DoneArgs{Task: goal, Outcome: "goal works", Evidence: "ran it"})
	if err == nil {
		check := w.one(`SELECT json_extract(data, '$.check') FROM event WHERE task_id = ? AND op = 'done'`, num(goal))
		t.Fatalf("a session that did %s closed %s without --self-check; the log records the check as %q",
			children[1], goal, check)
	}
	if err.Code != api.CodeRefused {
		t.Errorf("done of the goal failed with %s (%s), want refused", err.Code, err.Message)
	}
}

// SPEC scenario 3: "`tq groom` lists each finding with ids, a reason and a suggested
// command. A session fixes them with ordinary commands, and `tq groom` then reports
// nothing". DESIGN section 5, groom table, orphaned: "`tq update T --parent none` ·
// `tq cancel T --reason "…"`"; the engine adds `tq update T --parent S` when the
// parent was merged into a live S.
//
// When a goal is merged into its own child (nothing forbids it: S must be "live or done,
// not T, and not itself merged away"), the child is the orphan and the survivor at once,
// and the first suggestion is `tq update C --parent C`, which fails.
func TestReviewFindingOrphanSuggestionMovesATaskUnderItself(t *testing.T) {
	w := newWorld(t)
	a := w.agent("groomer")
	goal := a.file("Rewrite the importer")
	child := a.file("Rewrite the importer: header row", withParent(goal))
	a.merge(goal, child)
	f := finding(t, a.groom(), api.FindingOrphaned, child)
	// The first suggestion is the one a session working down the list runs.
	if err := a.attempt(f.Suggest[0]); err != nil {
		t.Errorf("suggested %q fails: %s (%s)", f.Suggest[0], err.Message, err.Code)
	}
}

// DESIGN section 4 rule 7: "`reopen T` on a canceled task undoes it: T is open and
// unclaimed, `dup_of` is cleared, the alias is removed, ..." together with SPEC rule 7
// "`cancel` and merge can be undone": undoing one merge must not take away what another
// merge still relies on.
//
// Two reports with the same title are merged into one survivor. The first merge adds
// the alias, the second finds it there and records none. Undoing the first removes the
// alias, so the survivor no longer carries the title of the report still merged into it
// (and the next paraphrase of it no longer matches, which is what the alias is for).
func TestReviewFindingUndoDropsAnAliasAnotherMergeStillNeeds(t *testing.T) {
	w := newWorld(t)
	a := w.agent("groomer")
	survivor := a.file("Fix flaky login test")
	first := a.file("Login test fails randomly")
	second := a.file("Login test fails randomly")
	a.merge(first, survivor)
	a.merge(second, survivor)
	if got := a.show(survivor).Task.Aliases; !equal(got, []string{"Login test fails randomly"}) {
		t.Fatalf("aliases after both merges: %v", got)
	}
	a.reopen(first, "")
	if got := a.show(survivor).Task.Aliases; !equal(got, []string{"Login test fails randomly"}) {
		t.Errorf("after undoing the merge of %s, %s (still merged into %s) has lost its alias: aliases %v",
			first, second, survivor, got)
	}
}

// ---------------------------------------------------------------------------------------
// Checked and found right; pinned here.
// ---------------------------------------------------------------------------------------

// SPEC rule 4 and scenario 6: "Closing the last child makes the parent ready for its
// completion check" holds when every child was canceled, and the check is still one:
// a session that claimed a canceled child may not run it.
func TestReviewSpecGoalWhoseChildrenWereAllCanceled(t *testing.T) {
	w := newWorld(t)
	maria := w.person("maria")
	goal := maria.file("goal")
	var kids []string
	for _, s := range []string{"one", "two", "three"} {
		kids = append(kids, maria.file("part "+s, withParent(goal)))
	}
	w.agent("tried").claim(kids[0])
	w.agent("tried").release(kids[0])
	for _, k := range kids {
		maria.cancel(k, "not needed")
	}
	if st := maria.state(goal); st != api.StateReady {
		t.Fatalf("goal with every child canceled is %q, want ready", st)
	}
	fails(w.agent("tried"), api.OpClaim, api.ClaimArgs{Task: goal}, api.CodeRefused)
	if res := w.agent("fresh").claim(goal); res.Check != api.CheckIndependent {
		t.Errorf("fresh session's claim recorded check %q", res.Check)
	}
}

// DESIGN section 4 rule 5: W is the sessions with "a `claim` or `done` event on any
// descendant of the goal": a grandchild counts, and so does a claim given back.
func TestReviewSpecWorkOnAGrandchildCountsAgainstTheCheck(t *testing.T) {
	w := newWorld(t)
	maria := w.person("maria")
	goal := maria.file("goal")
	mid := maria.file("middle", withParent(goal))
	leaf := maria.file("leaf", withParent(mid))
	w.agent("deep").claim(leaf)
	w.agent("deep").handoff(leaf, "stopped halfway")
	w.agent("closer").claim(leaf)
	w.agent("closer").done(leaf)
	w.agent("closer2").claim(mid)
	w.agent("closer2").done(mid)
	fails(w.agent("deep"), api.OpClaim, api.ClaimArgs{Task: goal}, api.CodeRefused)
	fails(w.agent("deep"), api.OpDone, api.DoneArgs{Task: goal, Outcome: "o", Evidence: "e"}, api.CodeRefused)
	if res := w.agent("deep").next(); res.Claimed {
		t.Errorf("claim --next handed %s to a session that claimed a grandchild", res.Brief.Task.ID)
	}
	res := ok[api.ClaimResult](w.agent("deep"), api.OpClaim, api.ClaimArgs{Task: goal, SelfCheck: true})
	if res.Check != api.CheckSelf {
		t.Errorf("--self-check recorded %q", res.Check)
	}
}

// DESIGN section 4 rule 7: "S must be live or done, not T". Merging a claimed task by
// its holder clears the claim and is no bounce; undo gives it back unclaimed.
func TestReviewSpecMergeOfAClaimedTaskByItsHolder(t *testing.T) {
	w := newWorld(t)
	a := w.agent("s1")
	survivor := a.file("Fix flaky login test")
	dup := a.file("Login test fails randomly")
	a.claim(dup)
	a.merge(dup, survivor)
	if got := w.one(`SELECT COALESCE(claim_session, '-') FROM task WHERE id = ?`, num(dup)); got != "-" {
		t.Errorf("merged task still claimed by %s", got)
	}
	a.reopen(dup, "")
	if got := a.show(dup).Task; got.Claim != nil || got.Bounces != 0 || got.State != api.StateReady {
		t.Errorf("after undo: claim %v, bounces %d, state %s", got.Claim, got.Bounces, got.State)
	}
}
