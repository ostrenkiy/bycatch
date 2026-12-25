package core

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
)

// Rules 1 to 4 (what is ready, claims, order, unblocking): cases a review of the engine
// found worth pinning down beside the per-rule tests.

// claimExpiry returns how many seconds after testEpoch the task's claim expires.
func claimExpiry(w *world, task string) int {
	w.t.Helper()
	return w.count(`SELECT claim_expires - ? FROM task WHERE id = ?`, testEpoch.Unix(), num(task))
}

// DESIGN section 4, rule 2: "Renewal: any operation by the holder that names the task,
// reads included, sets claim_expires = now + claim_ttl on it." DESIGN section 2: "An
// operation that writes runs entirely inside one immediate transaction: ... renewal,
// writes and events."
//
// So an operation that is refused renews nothing, whichever kind it is: a write's
// renewal is rolled back with the rest of its transaction, and a read is refused for
// its arguments before its renewal is written. An operation that goes through renews,
// a read as much as a write.
func TestRule2ARefusedOperationRenewsNothing(t *testing.T) {
	cases := []struct {
		name string
		run  func(a *actor, task string)
		want int // seconds after the claim at which it expires
	}{
		{"show with a bad budget (a read) is refused", func(a *actor, task string) {
			fails(a, api.OpShow, api.ShowArgs{ID: task, MaxTokens: -1}, api.CodeUsage)
		}, 3600},
		{"reopen of the live task it holds is refused", func(a *actor, task string) {
			fails(a, api.OpReopen, api.ReopenArgs{Task: task, Because: "again"}, api.CodeConflict)
		}, 3600},
		{"update that would make it block itself is refused", func(a *actor, task string) {
			_, e := call[api.UpdateResult](a, api.OpUpdate, api.UpdateArgs{Task: task, AddBlocks: []string{task}})
			if e == nil {
				a.w.t.Fatalf("a task was allowed to block itself")
			}
		}, 3600},
		{"show goes through", func(a *actor, task string) { a.show(task) }, 5400},
		{"a note goes through", func(a *actor, task string) { a.note(task, "still on it") }, 5400},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			a := w.agent("holder")
			task := a.file("held")
			ok[api.ClaimResult](a, api.OpClaim, api.ClaimArgs{Task: task, TTLSeconds: 3600})
			w.advance(30 * time.Minute)
			c.run(a, task)
			if got := claimExpiry(w, task); got != c.want {
				t.Errorf("claim expires %ds after the claim, want %ds", got, c.want)
			}
		})
	}
}

// Rule 2: "claim_expires < now" is released by the sweep. At the expiry second the
// claim still holds; one second later it is gone, and however many processes notice at
// once, the log gets exactly one expire event, attributed to the tool with the old
// holder's session, saying why.
func TestRule2ExpiryBoundaryAndOneExpireEvent(t *testing.T) {
	w := newWorld(t)
	a, b := w.agent("sa"), w.agent("sb")
	task := a.file("held")
	ok[api.ClaimResult](a, api.OpClaim, api.ClaimArgs{Task: task, TTLSeconds: 60})
	w.advance(59 * time.Second)
	fails(b, api.OpClaim, api.ClaimArgs{Task: task}, api.CodeConflict)
	w.advance(time.Second) // exactly at the expiry second
	fails(b, api.OpClaim, api.ClaimArgs{Task: task}, api.CodeConflict)
	w.advance(time.Second)

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		h := w.newHub()
		defer h.Close()
		x := w.agent(fmt.Sprintf("reader%d", i)).on(h)
		op, args := api.OpReady, any(api.ReadyArgs{})
		if i%2 == 0 {
			op, args = api.OpShow, api.ShowArgs{ID: task}
		}
		raw, _ := json.Marshal(args)
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := x.hub.Dispatch(context.Background(), testProject, op, x.meta, raw); err != nil {
				t.Errorf("%s: %v", op, err)
			}
		}()
	}
	wg.Wait()
	if got := w.rows(`SELECT actor || '|' || session || '|' || summary FROM event WHERE op = 'expire'`); len(got) != 1 ||
		got[0] != "bycatch|sa|claim by sa expired after 1m without a write" {
		t.Errorf("expire events %q", got)
	}
	if res := b.claim(task); !res.Claimed {
		t.Errorf("claim after expiry: %+v", res)
	}
}

// Rule 2, resume: only the session's own session-end releases come back, and only
// while nobody has touched the task since. A handoff is a decision and stays given up.
func TestRule2ResumeTakesOnlyItsSessionEndReleases(t *testing.T) {
	w := newWorld(t)
	s, u := w.agent("s"), w.agent("u")
	kept, taken, handed := s.file("kept"), s.file("taken"), s.file("handed")
	for _, id := range []string{kept, taken, handed} {
		s.claim(id)
	}
	s.handoff(handed, "stopped here")
	s.endSession()
	u.claim(taken)
	u.release(taken)
	res := ok[api.PrimeResult](s, api.OpSessionStart, api.SessionStartArgs{Source: "resume"})
	if !equal(res.Reclaimed, []string{kept}) {
		t.Errorf("reclaimed %v, want [%s]", res.Reclaimed, kept)
	}
	if got := w.one(`SELECT claim_session FROM task WHERE id = ?`, num(handed)); got != "NULL" {
		t.Errorf("the handed-off task is held by %s", got)
	}
}

// Rule 3 and DESIGN section 4: with nothing else ready, claim --next does not hand the
// session back what it just released; it says so and still counts the task as ready.
func TestRule3NextWithOnlyItsOwnReleaseLeft(t *testing.T) {
	w := newWorld(t)
	s := w.agent("s")
	x := s.file("x")
	s.claim(x)
	s.release(x)
	res := s.next()
	if res.Claimed || len(res.Skipped) != 1 || res.Skipped[0].ID != x || res.Skipped[0].Reason != skipReleased ||
		res.Queue == nil || res.Queue.Ready != 1 {
		t.Errorf("claim --next: %+v (queue %+v)", res, res.Queue)
	}
	if got := s.claim(x); !got.Claimed {
		t.Errorf("claim %s by name after the release: %+v", x, got)
	}
}

// Rule 3: urgency flows through any mix of parent and blocks edges, any depth, and
// only through live tasks. show, ready and claim --next agree on it.
func TestRule3UrgencyThroughMixedChain(t *testing.T) {
	w := newWorld(t)
	a := w.agent("filer")
	r := a.file("ordinary", withPriority(1))
	urgent := a.file("urgent", withPriority(0))
	goal := a.file("goal", withPriority(3), withParent(urgent))
	blocker := a.file("blocker", withPriority(3))
	a.file("step", withPriority(3), withParent(goal), blockedBy(blocker))
	leaf := a.file("leaf", withPriority(3), withParent(blocker))
	// urgent waits on goal, goal on step, step on blocker, blocker on leaf.
	if got := a.show(leaf).Task.EffectivePriority; got != 0 {
		t.Errorf("show %s: effective priority %d, want 0", leaf, got)
	}
	if got := a.readyIDs(); !equal(got, []string{leaf, r}) {
		t.Errorf("ready %v, want [%s %s]", got, leaf, r)
	}
	if got := w.agent("worker").nextID(); got != leaf {
		t.Errorf("claim --next gave %s, want %s", got, leaf)
	}

	// A canceled parent no longer waits on anything, so it passes no urgency down.
	w2 := newWorld(t)
	b := w2.agent("filer")
	p := b.file("parent", withPriority(0))
	c := b.file("child", withPriority(3), withParent(p))
	b.cancel(p, "not needed")
	if got := b.show(c).Task.EffectivePriority; got != 3 {
		t.Errorf("child of a canceled parent: effective priority %d, want 3", got)
	}
}

// Rule 2: --ttl bounds. One second is a valid claim and lapses after it; one second
// past the maximum, or a negative value, is a usage error with a hint.
func TestRule2TTLBounds(t *testing.T) {
	w := newWorld(t)
	a, other := w.agent("s"), w.agent("other")
	x := a.file("x")
	fails(a, api.OpClaim, api.ClaimArgs{Task: x, TTLSeconds: int64(maxClaimTTL.Seconds()) + 1}, api.CodeUsage)
	fails(a, api.OpClaim, api.ClaimArgs{Task: x, TTLSeconds: -1}, api.CodeUsage)
	ok[api.ClaimResult](a, api.OpClaim, api.ClaimArgs{Task: x, TTLSeconds: 1})
	w.advance(time.Second)
	if got := other.state(x); got != api.StateActive {
		t.Errorf("at the expiry second: %s", got)
	}
	w.advance(time.Second)
	if got := other.state(x); got != api.StateReady {
		t.Errorf("a second after expiry: %s", got)
	}
}

// DESIGN section 4, rule 4: "A canceled blocker frees its dependents as a done one does";
// rule 7: a merge moves T's outgoing `blocks` links to S, and S must not be "itself
// merged away (the error names its survivor)".
//
// A blocks link made after the merge to the task that was merged away would be a link
// to a canceled task: it holds nothing back, and the waiting task is handed out before
// the surviving work is done. add and update refuse it with a conflict that names the
// survivor, and the first hint is the same command with the survivor in its place, as
// claim and add --dup-of do. A task that was plainly canceled, or is done, is linked as
// before.
func TestRule4ABlocksLinkToAMergedTaskIsRefused(t *testing.T) {
	w := newWorld(t)
	a := w.agent("s1")
	survivor := a.file("Fix the login test")
	merged := a.file("Login test fails randomly")
	a.merge(merged, survivor)
	dependent := a.file("Ship the release")
	before := w.snapshot()

	for _, c := range []struct {
		name, flag string
		op         string
		args       func(target string) any
	}{
		{"add --blocked-by", "--blocked-by", api.OpAdd, func(x string) any {
			return api.AddArgs{Title: "Deploy", DoneWhen: []string{"deployed"}, BlockedBy: []string{x}}
		}},
		{"add --blocks", "--blocks", api.OpAdd, func(x string) any {
			return api.AddArgs{Title: "Prepare", DoneWhen: []string{"prepared"}, Blocks: []string{x}}
		}},
		{"update --blocked-by", "--blocked-by", api.OpUpdate, func(x string) any {
			return api.UpdateArgs{Task: dependent, AddBlockedBy: []string{x}}
		}},
		{"update --blocks", "--blocks", api.OpUpdate, func(x string) any {
			return api.UpdateArgs{Task: dependent, AddBlocks: []string{x}}
		}},
	} {
		_, e := call[json.RawMessage](a, c.op, c.args(merged))
		if e == nil || e.Code != api.CodeConflict {
			t.Errorf("%s %s: %v, want a conflict", c.name, merged, e)
			continue
		}
		if !contains(e.Message, merged) || !contains(e.Message, survivor) {
			t.Errorf("%s: refusal %q does not name %s and its survivor %s", c.name, e.Message, merged, survivor)
		}
		if want := "rerun with " + c.flag + " " + survivor + " in place of " + c.flag + " " + merged; len(e.Hints) == 0 || !contains(e.Hints[0], want) {
			t.Errorf("%s: hints %q, want the first to say %q", c.name, e.Hints, want)
		}
		if after := w.snapshot(); after != before {
			t.Fatalf("the refused %s changed the store:\n%s", c.name, diffLines(before, after))
		}
	}

	// The hint's command works, and the dependent then waits on the surviving work.
	a.update(api.UpdateArgs{Task: dependent, AddBlockedBy: []string{survivor}})
	if got := a.state(dependent); got != api.StateBlocked {
		t.Errorf("%s waits on %s and is %q, want blocked", dependent, survivor, got)
	}
	a.claim(survivor)
	a.done(survivor)
	if got := a.state(dependent); got != api.StateReady {
		t.Errorf("after %s is done, %s is %q, want ready", survivor, dependent, got)
	}

	// A link to the task a merged one went into, from that task itself, has no survivor
	// to offer: the hint says to leave it out.
	e := fails(a, api.OpUpdate, api.UpdateArgs{Task: survivor, AddBlocks: []string{merged}}, api.CodeConflict)
	if len(e.Hints) == 0 || contains(e.Hints[0], "--blocks "+survivor) || !contains(e.Hints[0], "without --blocks "+merged) {
		t.Errorf("hints %q: want the first to say to leave the link out", e.Hints)
	}

	// A plainly canceled task and a done one are linked as before: they block nothing.
	canceled := a.file("Rewrite the importer")
	a.cancel(canceled, "not needed")
	for _, blocker := range []string{canceled, survivor} {
		res := a.add(api.AddArgs{Title: "After " + blocker, DoneWhen: []string{"done"}, BlockedBy: []string{blocker}})
		if res.Created.State != api.StateReady {
			t.Errorf("a task blocked by %s is %q, want ready", blocker, res.Created.State)
		}
	}
	other := a.file("Write the notes")
	a.update(api.UpdateArgs{Task: other, AddBlockedBy: []string{canceled}, AddBlocks: []string{survivor}})
}
