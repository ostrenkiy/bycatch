package core

import (
	"slices"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
)

// Rule 1: a task is ready when it is open, has criteria, has no open blocker, no open
// question and no open children, and is unclaimed or its claim has expired.
func TestRule1Ready(t *testing.T) {
	cases := []struct {
		name  string
		setup func(w *world, a *actor) string // builds the situation, returns the task under test
		state string
	}{
		{"a task with a criterion is ready", func(w *world, a *actor) string {
			return a.file("plain")
		}, api.StateReady},
		{"no criteria", func(w *world, a *actor) string {
			return a.file("vague", withoutCriteria())
		}, api.StateNoCriteria},
		{"criteria added later", func(w *world, a *actor) string {
			id := a.file("vague", withoutCriteria())
			a.update(api.UpdateArgs{Task: id, AddDoneWhen: []string{"it works"}})
			return id
		}, api.StateReady},
		{"last criterion dropped", func(w *world, a *actor) string {
			id := a.file("was clear")
			a.update(api.UpdateArgs{Task: id, DropDoneWhen: []int{1}})
			return id
		}, api.StateNoCriteria},
		{"an open blocker", func(w *world, a *actor) string {
			b := a.file("blocker")
			return a.file("held up", blockedBy(b))
		}, api.StateBlocked},
		{"a blocker someone is working on", func(w *world, a *actor) string {
			b := a.file("blocker")
			id := a.file("held up", blockedBy(b))
			w.agent("other").claim(b)
			return id
		}, api.StateBlocked},
		{"blocker done", func(w *world, a *actor) string {
			b := a.file("blocker")
			id := a.file("held up", blockedBy(b))
			a.done(b)
			return id
		}, api.StateReady},
		{"blocker canceled", func(w *world, a *actor) string {
			b := a.file("blocker")
			id := a.file("held up", blockedBy(b))
			a.cancel(b, "not needed")
			return id
		}, api.StateReady},
		{"one of two blockers still open", func(w *world, a *actor) string {
			b1, b2 := a.file("blocker one"), a.file("blocker two")
			id := a.file("held up", blockedBy(b1, b2))
			a.done(b1)
			return id
		}, api.StateBlocked},
		{"an open question", func(w *world, a *actor) string {
			id := a.file("unclear")
			a.ask(id, "Which way?")
			return id
		}, api.StateWaiting},
		{"question answered", func(w *world, a *actor) string {
			id := a.file("unclear")
			q := a.ask(id, "Which way?").Question.ID
			w.person("maria").answer(q, "Left.")
			return id
		}, api.StateReady},
		{"question withdrawn", func(w *world, a *actor) string {
			id := a.file("unclear")
			q := a.ask(id, "Which way?").Question.ID
			ok[api.AnswerResult](a, api.OpAnswer, api.AnswerArgs{Question: q, Withdraw: true, Text: "found out"})
			return id
		}, api.StateReady},
		{"one of two questions still open", func(w *world, a *actor) string {
			id := a.file("unclear")
			q := a.ask(id, "Which way?").Question.ID
			a.ask(id, "And how far?")
			w.person("maria").answer(q, "Left.")
			return id
		}, api.StateWaiting},
		{"an open child", func(w *world, a *actor) string {
			id := a.file("goal")
			a.file("part", withParent(id))
			return id
		}, api.StateGoal},
		{"a child someone is working on", func(w *world, a *actor) string {
			id := a.file("goal")
			c := a.file("part", withParent(id))
			w.agent("other").claim(c)
			return id
		}, api.StateGoal},
		{"last child done", func(w *world, a *actor) string {
			id := a.file("goal")
			c1, c2 := a.file("part one", withParent(id)), a.file("part two", withParent(id))
			a.done(c1)
			a.done(c2)
			return id
		}, api.StateReady},
		{"last child canceled", func(w *world, a *actor) string {
			id := a.file("goal")
			c := a.file("part", withParent(id))
			a.cancel(c, "not needed")
			return id
		}, api.StateReady},
		{"claimed", func(w *world, a *actor) string {
			id := a.file("taken")
			w.agent("other").claim(id)
			return id
		}, api.StateActive},
		{"claim expired", func(w *world, a *actor) string {
			id := a.file("taken")
			w.agent("other").claim(id)
			w.advance(DefaultClaimTTL + time.Second)
			return id
		}, api.StateReady},
		{"claim one second short of expiry", func(w *world, a *actor) string {
			id := a.file("taken")
			w.agent("other").claim(id)
			w.advance(DefaultClaimTTL)
			return id
		}, api.StateActive},
		{"done", func(w *world, a *actor) string {
			id := a.file("finished")
			a.done(id)
			return id
		}, api.StateDone},
		{"canceled", func(w *world, a *actor) string {
			id := a.file("dropped")
			a.cancel(id, "not needed")
			return id
		}, api.StateCanceled},
		// When several things hold a task back, the state names the one a person has to
		// act on first: stuck, then waiting, then blocked, then goal, then no criteria.
		{"question outranks blocker, child and missing criteria", func(w *world, a *actor) string {
			b := a.file("blocker")
			id := a.file("everything at once", withoutCriteria(), blockedBy(b))
			a.file("part", withParent(id))
			a.ask(id, "Which way?")
			return id
		}, api.StateWaiting},
		{"blocker outranks child and missing criteria", func(w *world, a *actor) string {
			b := a.file("blocker")
			id := a.file("several", withoutCriteria(), blockedBy(b))
			a.file("part", withParent(id))
			return id
		}, api.StateBlocked},
		{"child outranks missing criteria", func(w *world, a *actor) string {
			id := a.file("goal without criteria", withoutCriteria())
			a.file("part", withParent(id))
			return id
		}, api.StateGoal},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			a := w.agent("s1")
			id := c.setup(w, a)

			if got := a.state(id); got != c.state {
				t.Errorf("state = %q, want %q", got, c.state)
			}
			// The queue holds exactly the ready tasks.
			if in := slices.Contains(a.readyIDs(), id); in != (c.state == api.StateReady) {
				t.Errorf("in the ready queue: %v, with state %q", in, c.state)
			}
			// The view that defines the state agrees.
			if got := w.one(`SELECT state FROM task_state WHERE id = ?`, num(id)); got != c.state {
				t.Errorf("task_state view says %q, want %q", got, c.state)
			}
			// And only a ready task can be claimed.
			claimer := w.agent("claimer")
			_, err := call[api.ClaimResult](claimer, api.OpClaim, api.ClaimArgs{Task: id})
			switch {
			case c.state == api.StateReady && err != nil:
				t.Errorf("claim of a ready task failed: %s", err.Message)
			case c.state != api.StateReady && err == nil:
				t.Errorf("claim of a %s task succeeded", c.state)
			case err != nil && err.Code != api.CodeConflict:
				t.Errorf("claim of a %s task failed with %s, want conflict", c.state, err.Code)
			}
		})
	}
}

// A claim that cannot be made says why and what to do: the blocker, the question, the
// missing criteria, the open children, or the holder with its last sign of life.
func TestClaimOfUnreadyTaskSaysWhatToDo(t *testing.T) {
	w := newWorld(t)
	a, b := w.agent("s1"), w.codex("s2")

	blocker := a.file("blocker")
	blocked := a.file("blocked", blockedBy(blocker))
	e := fails(b, api.OpClaim, api.ClaimArgs{Task: blocked}, api.CodeConflict)
	if !contains(e.Message, blocker) || hintIndex(e, "claim "+blocker) != 0 {
		t.Errorf("blocked: message %q, hints %q; want the blocker named and its claim suggested first", e.Message, e.Hints)
	}

	goal := a.file("goal")
	child := a.file("child", withParent(goal))
	e = fails(b, api.OpClaim, api.ClaimArgs{Task: goal}, api.CodeConflict)
	if !contains(e.Message, child) || hintIndex(e, "claim "+child) != 0 {
		t.Errorf("goal: message %q, hints %q; want the open child named and its claim suggested first", e.Message, e.Hints)
	}

	vague := a.file("vague", withoutCriteria())
	e = fails(b, api.OpClaim, api.ClaimArgs{Task: vague}, api.CodeConflict)
	if hintIndex(e, "update "+vague+" --done-when") != 0 {
		t.Errorf("no criteria: hints %q; want the update command first", e.Hints)
	}

	parked := a.file("parked")
	q := a.ask(parked, "Which way?").Question.ID
	e = fails(b, api.OpClaim, api.ClaimArgs{Task: parked}, api.CodeConflict)
	if !contains(e.Message, q) || !contains(e.Message, "Which way?") || !hasHint(e, "show "+q) {
		t.Errorf("waiting: message %q, hints %q; want the question named and shown", e.Message, e.Hints)
	}

	taken := a.file("taken")
	a.claim(taken)
	w.advance(40 * time.Minute)
	e = fails(b, api.OpClaim, api.ClaimArgs{Task: taken}, api.CodeConflict)
	for _, want := range []string{taken, "s1", "claude-code", "17:00 UTC", "last active 40m ago"} {
		if !contains(e.Message, want) {
			t.Errorf("held: message %q lacks %q", e.Message, want)
		}
	}
	if hintIndex(e, "claim --next") != 0 || !hasHint(e, "show "+taken) {
		t.Errorf("held: hints %q; want claim --next first, then show", e.Hints)
	}

	finished := a.file("finished")
	b.done(finished)
	e = fails(a, api.OpClaim, api.ClaimArgs{Task: finished}, api.CodeConflict)
	if !contains(e.Message, finished+" works") || !hasHint(e, "reopen "+finished) {
		t.Errorf("done: message %q, hints %q; want the outcome and the reopen command", e.Message, e.Hints)
	}

	fails(a, api.OpClaim, api.ClaimArgs{Task: "T-999"}, api.CodeNotFound)
}
