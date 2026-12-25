package core

// Rules 5, 6 and 7 (the independent check, the retry cap, reversible grooming): cases a
// review of the engine found worth pinning down beside the per-rule tests. Each quotes
// the sentence of SPEC or DESIGN it holds the engine to.

import (
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
)

// SPEC rule 5: "A parent's completion check is refused for a session that did any of
// its children, unless `--self-check` is given. The log records which happened."
// DESIGN section 4 rule 5: "`claim T` and `done T` by a session in W are refused
// (`refused`) unless `--self-check`. The event records `check: "independent"` or
// `check: "self"`."
//
// A session holding a goal on an independent check can come to do one of its children
// when another session reopens that child meanwhile: the checker claims and closes the
// child, then closes the goal. The gate is asked again at done, so that close is refused
// without --self-check, and with it the log says self.
func TestRule5ACheckerWhoThenDidAChildNoLongerChecksIndependently(t *testing.T) {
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
	// ...and now did a child of the goal.
	args := api.DoneArgs{Task: goal, Outcome: "goal works", Evidence: "ran it"}
	e := fails(checker, api.OpDone, args, api.CodeRefused)
	if !contains(e.Message, children[1]) || !hasHint(e, "--self-check") {
		t.Errorf("refusal %q, hints %q: want the child named and the override offered", e.Message, e.Hints)
	}
	if holder := w.one(`SELECT claim_session FROM task WHERE id = ?`, num(goal)); holder != "checker" {
		t.Errorf("the refused done left the goal held by %q", holder)
	}
	args.SelfCheck = true
	if res := ok[api.DoneResult](checker, api.OpDone, args); res.Check != api.CheckSelf {
		t.Errorf("done --self-check recorded %q, want self", res.Check)
	}
	if check := w.one(`SELECT json_extract(data, '$.check') FROM event WHERE task_id = ? AND op = 'done'`, num(goal)); check != api.CheckSelf {
		t.Errorf("the log records the check as %q, want self", check)
	}

	// A checker who did none of the children closes the goal as before, and a claim
	// taken with --self-check carries that consent to done.
	w2 := newWorld(t)
	goal2, _ := goalWithChildren(w2, "worker-1", "worker-2")
	fresh := w2.agent("fresh")
	fresh.claim(goal2)
	if res := fresh.done(goal2); res.Check != api.CheckIndependent {
		t.Errorf("an independent checker's done recorded %q", res.Check)
	}
	w3 := newWorld(t)
	goal3, _ := goalWithChildren(w3, "worker-1", "worker-2")
	own := w3.agent("worker-1")
	ok[api.ClaimResult](own, api.OpClaim, api.ClaimArgs{Task: goal3, SelfCheck: true})
	if res := own.done(goal3); res.Check != api.CheckSelf {
		t.Errorf("done after claim --self-check recorded %q, want self", res.Check)
	}
}

// SPEC scenario 3: "`bycatch groom` lists each finding with ids, a reason and a suggested
// command. A session fixes them with ordinary commands, and `bycatch groom` then reports
// nothing". DESIGN section 5, groom table, orphaned: "`bycatch update T --parent none` ·
// `bycatch cancel T --reason "…"`"; the engine adds `bycatch update T --parent S` when the
// parent was merged into a live S.
//
// When a goal is merged into its own child (nothing forbids it: S must be "live or done,
// not T, and not itself merged away"), the child is the orphan and the survivor at once.
// Moving it under the survivor is then not offered: every suggestion runs as written.
func TestGroomOrphanSuggestionsRunWhenTheParentWasMergedIntoItsChild(t *testing.T) {
	w := newWorld(t)
	a := w.agent("groomer")
	goal := a.file("Rewrite the importer")
	child := a.file("Rewrite the importer: header row", withParent(goal))
	grandchild := a.file("Rewrite the importer: header row, quoted", withParent(child))
	a.merge(goal, grandchild)
	// The survivor is under the orphan: moving the orphan under it would be a loop.
	f := finding(t, a.groom(), api.FindingOrphaned, child)
	if len(f.Suggest) != 2 || !contains(f.Suggest[0], "--parent none") {
		t.Errorf("suggestions %q, want only --parent none and cancel", f.Suggest)
	}
	a.merge(child, grandchild)
	// Now the survivor is the orphan itself.
	f = finding(t, a.groom(), api.FindingOrphaned, grandchild)
	if len(f.Suggest) != 2 {
		t.Errorf("suggestions %q, want only --parent none and cancel", f.Suggest)
	}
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
// the alias, the second finds it there and records none. Undoing the first keeps the
// alias, because the report still merged into the survivor has that title (and the next
// paraphrase of it must still match, which is what the alias is for). The same holds
// for a report folded in with add --dup-of. Undoing the only merge removes the alias.
func TestRule7UndoKeepsAnAliasAnotherMergeStillNeeds(t *testing.T) {
	w := newWorld(t)
	a := w.agent("groomer")
	const title = "Login test fails randomly"
	survivor := a.file("Fix flaky login test")
	first := a.file(title)
	second := a.file(title)
	a.merge(first, survivor)
	a.merge(second, survivor)
	if got := a.show(survivor).Task.Aliases; !equal(got, []string{title}) {
		t.Fatalf("aliases after both merges: %v", got)
	}
	a.reopen(first, "")
	if got := a.show(survivor).Task.Aliases; !equal(got, []string{title}) {
		t.Errorf("after undoing the merge of %s, %s (still merged into %s) has lost its alias: aliases %v",
			first, second, survivor, got)
	}
	// The last report under the title to be undone takes the alias with it, although
	// its own merge found the alias there and added none.
	a.reopen(second, "")
	if got := a.show(survivor).Task.Aliases; len(got) != 0 {
		t.Errorf("aliases after both merges were undone: %v", got)
	}

	// A report folded in under the title keeps the alias too.
	other := a.file("Rotate the signing keys")
	dup := a.file("Signing keys are too old")
	a.merge(dup, other)
	a.add(api.AddArgs{Title: "Signing keys are too old", DupOf: other})
	a.reopen(dup, "")
	if got := a.show(other).Task.Aliases; !equal(got, []string{"Signing keys are too old"}) {
		t.Errorf("after undoing the merge, the report folded in under the same title has lost its alias: %v", got)
	}

	// With nothing else under the title, the undo takes the alias away (rule 7).
	third := a.file("Pin the clock in tests")
	only := a.file("Tests depend on the wall clock")
	a.merge(only, third)
	a.reopen(only, "")
	if got := a.show(third).Task.Aliases; len(got) != 0 {
		t.Errorf("aliases after undoing the only merge: %v", got)
	}
}

// SPEC rule 4 and scenario 6: "Closing the last child makes the parent ready for its
// completion check" holds when every child was canceled, and the check is still one:
// a session that claimed a canceled child may not run it.
func TestRule5GoalWhoseChildrenWereAllCanceled(t *testing.T) {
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
func TestRule5WorkOnAGrandchildCountsAgainstTheCheck(t *testing.T) {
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
func TestRule7MergeOfAClaimedTaskByItsHolder(t *testing.T) {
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

// DESIGN section 4 rule 5: "Failed check: while a session holds a goal on a claim
// recorded as a check, its `reopen` of a descendant, or its `add --parent G`, releases
// the goal with event `check_failed`" and "Split: when a session adds a child under a
// task it holds on an ordinary claim, ... its claim is given back with event `split`.
// Not a bounce."
//
// update T --parent G by the session that holds G gives G a live child just as add
// --parent G does, and is treated the same: a failed check when the claim on G is a
// completion check, a split otherwise. Before, the holder kept a claim on a goal it
// could no longer close, and the expiry of that claim later counted as a bounce.
func TestRule5MovingATaskUnderAHeldTaskIsLikeFilingOne(t *testing.T) {
	t.Run("a completion check fails", func(t *testing.T) {
		w := newWorld(t)
		goal, _ := goalWithChildren(w, "worker-1")
		checker := w.agent("checker")
		checker.claim(goal)
		missing := checker.file("the part nobody did")
		res := checker.update(api.UpdateArgs{Task: missing, Parent: ptr(goal)})
		if !equal(res.Changed, []string{"parent"}) {
			t.Errorf("update changed %v", res.Changed)
		}
		if got := checker.show(goal).Task; got.Claim != nil || got.State != api.StateGoal || got.Bounces != 1 {
			t.Errorf("goal after the failed check: claim %v, state %q, bounces %d; want unclaimed goal with one bounce",
				got.Claim, got.State, got.Bounces)
		}
		got := w.one(`SELECT session, json_extract(data, '$.holder'), json_extract(data, '$.child'), summary
		                FROM event WHERE task_id = ? AND op = 'check_failed'`, num(goal))
		if want := "checker|checker|" + itoa(num(missing)) + "|completion check by checker failed: work is missing, moved under it: " + missing; got != want {
			t.Errorf("check_failed event %q, want %q", got, want)
		}
		// The move itself is logged on the task that moved.
		if got := w.events(missing); !equal(got, []string{"add", "update"}) {
			t.Errorf("events of %s: %v", missing, got)
		}
	})
	t.Run("an ordinary claim is a split", func(t *testing.T) {
		w := newWorld(t)
		a := w.agent("s1")
		task := a.file("too big")
		a.claim(task)
		half := a.file("first half")
		res := a.update(api.UpdateArgs{Task: half, Parent: ptr(task)})
		if len(res.Raised) != 0 {
			t.Errorf("a split raised %+v", res.Raised)
		}
		if got := a.state(task); got != api.StateGoal {
			t.Errorf("split task is %q, want goal", got)
		}
		if got := w.events(task); !equal(got, []string{"add", "claim", "split"}) {
			t.Errorf("events %v", got)
		}
		if got := w.one(`SELECT json_extract(data, '$.child') FROM event WHERE task_id = ? AND op = 'split'`, num(task)); got != itoa(num(half)) {
			t.Errorf("split event names child %q, want %s", got, half)
		}
		// Nothing is left to expire: a day later the task has no bounce.
		w.advance(24 * time.Hour)
		if got := a.show(task).Task.Bounces; got != 0 {
			t.Errorf("the split counted as %d bounces", got)
		}
		a.claim(half)
	})
	t.Run("what is not a split", func(t *testing.T) {
		w := newWorld(t)
		a := w.agent("s1")
		held := a.file("held")
		a.claim(held)
		// A task that is done adds no work to the one it moves under.
		finished := a.file("finished")
		a.done(finished)
		a.update(api.UpdateArgs{Task: finished, Parent: ptr(held)})
		// Another session moving work under a task this one holds ends nobody's claim
		// (the holder can no longer close it, as when a person files a child).
		w.agent("s2").update(api.UpdateArgs{Task: w.agent("s2").file("someone else's"), Parent: ptr(held)})
		if got := w.eventCount(held, "split") + w.eventCount(held, "check_failed"); got != 0 {
			t.Errorf("%d split or check_failed events", got)
		}
		if got := a.show(held).Task.Claim; got == nil || !got.Yours {
			t.Errorf("the holder lost its claim: %+v", got)
		}
	})
}
