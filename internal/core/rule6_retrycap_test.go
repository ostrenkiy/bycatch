package core

import (
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
)

// Rule 6: after three reopen or release events on one task, the tool raises a problem
// for the person and holds the task until it is answered.
//
// Bounces are release, expire, reopen (not the cascade) and check_failed. A release or
// an expiry is forgiven when the next claim on the task is by the same session. The
// count starts over after the answer to the task's last retry-cap problem.

// step is one move in a task's history. The steps are named so that a table of them
// reads as that history.
type step func(w *world, task string)

func claimBy(s string) step { return func(w *world, task string) { w.agent(s).claim(task) } }
func handoffBy(s string) step {
	return func(w *world, task string) { w.agent(s).handoff(task, "handoff from "+s) }
}
func releaseBy(s string) step { return func(w *world, task string) { w.agent(s).release(task) } }
func endOf(s string) step     { return func(w *world, task string) { w.agent(s).endSession() } }
func expire() step {
	return func(w *world, task string) {
		w.advance(DefaultClaimTTL + time.Second)
		w.agent("sweeper").ready()
	}
}
func doneBy(s string) step { return func(w *world, task string) { w.agent(s).done(task) } }
func doneByPerson() step {
	return func(w *world, task string) { w.person("maria").done(task) }
}
func reopenBy(s, why string) step {
	return func(w *world, task string) { w.agent(s).reopen(task, why) }
}
func parkBy(s string) step {
	return func(w *world, task string) {
		a := w.agent(s)
		q := a.ask(task, "Question from "+s+" at "+itoa(w.now().Unix())).Question.ID
		w.person("maria").answer(q, "Go on.")
	}
}
func splitBy(s string) step {
	return func(w *world, task string) {
		a := w.agent(s)
		child := a.file("part filed by "+s+" at step "+itoa(int64(w.count(`SELECT count(*) FROM event`))), withParent(task))
		w.agent("closer").done(child) // the parent is ready again, now as a goal
	}
}
func answerCap() step {
	return func(w *world, task string) {
		q := w.one(`SELECT 'Q-' || id FROM question WHERE task_id = ? AND source = 'retry_cap' AND status = 'open'`, num(task))
		w.person("maria").answer(q, "Try once more.")
	}
}

func TestRule6RetryCapArithmetic(t *testing.T) {
	cases := []struct {
		name      string
		steps     []step
		bounces   int    // unforgiven bounces counted now
		questions int    // retry-cap problems raised in total
		state     string // state of the task at the end
	}{
		{
			name:    "two releases are below the cap",
			steps:   []step{claimBy("a"), handoffBy("a"), claimBy("b"), releaseBy("b")},
			bounces: 2, questions: 0, state: api.StateReady,
		},
		{
			name:    "the third release raises a problem",
			steps:   []step{claimBy("a"), handoffBy("a"), claimBy("b"), releaseBy("b"), claimBy("c"), endOf("c")},
			bounces: 3, questions: 1, state: api.StateStuck,
		},
		{
			name:    "three expiries",
			steps:   []step{claimBy("a"), expire(), claimBy("b"), expire(), claimBy("c"), expire()},
			bounces: 3, questions: 1, state: api.StateStuck,
		},
		{
			name: "three reopens",
			steps: []step{doneBy("a"), reopenBy("x", "wrong 1"), doneBy("b"), reopenBy("x", "wrong 2"),
				doneBy("c"), reopenBy("x", "wrong 3")},
			bounces: 3, questions: 1, state: api.StateStuck,
		},
		{
			name:    "a mix of release, expiry and reopen",
			steps:   []step{claimBy("a"), handoffBy("a"), claimBy("b"), expire(), doneBy("c"), reopenBy("x", "wrong")},
			bounces: 3, questions: 1, state: api.StateStuck,
		},
		{
			name: "a session that keeps coming back is forgiven every time",
			steps: []step{claimBy("a"), endOf("a"), claimBy("a"), endOf("a"), claimBy("a"), endOf("a"),
				claimBy("a"), endOf("a"), claimBy("a")},
			bounces: 0, questions: 0, state: api.StateActive,
		},
		{
			name:    "the release still counts until the session is back",
			steps:   []step{claimBy("a"), endOf("a"), claimBy("a"), endOf("a")},
			bounces: 1, questions: 0, state: api.StateReady,
		},
		{
			name:    "an expiry is forgiven when the same session claims next",
			steps:   []step{claimBy("a"), expire(), claimBy("a"), expire(), claimBy("a"), expire(), claimBy("a")},
			bounces: 0, questions: 0, state: api.StateActive,
		},
		{
			name: "a release is not forgiven when another session claims next",
			// a's release is followed by b's claim, b's by a's: neither came back first.
			steps:   []step{claimBy("a"), handoffBy("a"), claimBy("b"), handoffBy("b"), claimBy("a")},
			bounces: 2, questions: 0, state: api.StateActive,
		},
		{
			name: "forgiveness comes too late once the cap was reached",
			steps: []step{claimBy("a"), handoffBy("a"), claimBy("b"), handoffBy("b"), claimBy("c"), handoffBy("c"),
				answerCap(), claimBy("c")},
			bounces: 0, questions: 1, state: api.StateActive,
		},
		{
			name:    "a reopen is never forgiven",
			steps:   []step{claimBy("a"), doneBy("a"), reopenBy("a", "wrong"), claimBy("a"), doneBy("a"), reopenBy("a", "still wrong"), claimBy("a")},
			bounces: 2, questions: 0, state: api.StateActive,
		},
		{
			name:    "parking and splitting are not bounces",
			steps:   []step{claimBy("a"), parkBy("a"), claimBy("b"), parkBy("b"), claimBy("c"), parkBy("c"), claimBy("d"), splitBy("d")},
			bounces: 0, questions: 0, state: api.StateReady,
		},
		{
			name: "the count starts over after the answer",
			steps: []step{claimBy("a"), handoffBy("a"), claimBy("b"), handoffBy("b"), claimBy("c"), handoffBy("c"),
				answerCap(), claimBy("d"), handoffBy("d"), claimBy("e"), handoffBy("e")},
			bounces: 2, questions: 1, state: api.StateReady,
		},
		{
			name: "three more after the answer raise a second problem",
			steps: []step{claimBy("a"), handoffBy("a"), claimBy("b"), handoffBy("b"), claimBy("c"), handoffBy("c"),
				answerCap(), claimBy("d"), handoffBy("d"), claimBy("e"), handoffBy("e"), claimBy("f"), handoffBy("f")},
			bounces: 3, questions: 2, state: api.StateStuck,
		},
		{
			name: "a bounce while a problem is open raises no second one",
			// The task is stuck; a person can still close it, and anyone can reopen it.
			steps: []step{claimBy("a"), handoffBy("a"), claimBy("b"), handoffBy("b"), claimBy("c"), handoffBy("c"),
				doneByPerson(), reopenBy("y", "not done")},
			bounces: 4, questions: 1, state: api.StateStuck,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			task := w.person("maria").file("the task")
			for _, s := range c.steps {
				s(w, task)
			}
			d := w.agent("observer").show(task).Task
			if d.Bounces != c.bounces {
				t.Errorf("bounces = %d, want %d (events: %v)", d.Bounces, c.bounces, w.events(task))
			}
			if d.State != c.state {
				t.Errorf("state = %q, want %q", d.State, c.state)
			}
			if got := w.count(`SELECT count(*) FROM question WHERE task_id = ? AND source = 'retry_cap'`, num(task)); got != c.questions {
				t.Errorf("%d retry-cap problems, want %d", got, c.questions)
			}
			if got := w.eventCount(task, "retry_cap"); got != c.questions {
				t.Errorf("%d retry_cap events, want %d", got, c.questions)
			}
		})
	}
}

// The problem the cap raises: asked by the tool, of kind problem, naming the counts and
// the last reason. The operation whose bounce reached the cap returns it.
func TestRule6ProblemText(t *testing.T) {
	cases := []struct {
		name  string
		steps []step
		last  func(w *world, task string) []api.Question // the bounce that reaches the cap
		text  string
	}{
		{
			name:  "last is a handoff: its own words",
			steps: []step{claimBy("a"), releaseBy("a"), doneBy("b"), reopenBy("x", "wrong"), claimBy("c")},
			last: func(w *world, task string) []api.Question {
				return w.agent("c").handoff(task, "Could not reproduce;\nthe fixture is missing.").Raised
			},
			text: `T-1 bounced 3 times (released 2, reopened 1). Last: "Could not reproduce; the fixture is missing.". Rewrite it, split it, cancel it, or say how to proceed.`,
		},
		{
			name:  "last is a plain release",
			steps: []step{claimBy("a"), handoffBy("a"), claimBy("b"), handoffBy("b"), claimBy("c")},
			last:  func(w *world, task string) []api.Question { return w.agent("c").release(task).Raised },
			text:  `T-1 bounced 3 times (released 3). Last: "released by c without a note". Rewrite it, split it, cancel it, or say how to proceed.`,
		},
		{
			name:  "last is a reopen: the failure",
			steps: []step{claimBy("a"), handoffBy("a"), claimBy("b"), handoffBy("b"), doneBy("c")},
			last: func(w *world, task string) []api.Question {
				return w.agent("x").reopen(task, "export is empty").Raised
			},
			text: `T-1 bounced 3 times (released 2, reopened 1). Last: "export is empty". Rewrite it, split it, cancel it, or say how to proceed.`,
		},
		{
			name:  "last is an expiry",
			steps: []step{claimBy("a"), handoffBy("a"), claimBy("b"), handoffBy("b"), claimBy("c")},
			last: func(w *world, task string) []api.Question {
				expire()(w, task)
				return nil // the sweep raised it; no operation's result carries it
			},
			text: `T-1 bounced 3 times (released 2, expired 1). Last: "claim by c expired after 8h without a write". Rewrite it, split it, cancel it, or say how to proceed.`,
		},
		{
			name:  "last is a session end without handoff",
			steps: []step{claimBy("a"), handoffBy("a"), claimBy("b"), handoffBy("b"), claimBy("c")},
			last: func(w *world, task string) []api.Question {
				w.agent("c").endSession()
				return nil
			},
			text: `T-1 bounced 3 times (released 3). Last: "ended without handoff". Rewrite it, split it, cancel it, or say how to proceed.`,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			task := w.person("maria").file("the task")
			for _, s := range c.steps {
				s(w, task)
			}
			raised := c.last(w, task)
			got := w.rows(`SELECT kind, source, status, asked_actor, asked_kind, asked_session, text FROM question WHERE task_id = ?`, num(task))
			want := "problem|retry_cap|open|bycatch|agent||" + c.text
			if len(got) != 1 || got[0] != want {
				t.Fatalf("question:\n got %q\nwant %q", got, want)
			}
			if raised != nil {
				if len(raised) != 1 || raised[0].Text != c.text || raised[0].Task != task || !raised[0].Open || raised[0].Blocks != 1 {
					t.Errorf("the operation returned %+v", raised)
				}
			}
			ev := w.one(`SELECT actor, summary FROM event WHERE task_id = ? AND op = 'retry_cap'`, num(task))
			if !strings.HasPrefix(ev, "bycatch|held after 3 bounces") {
				t.Errorf("retry_cap event: %q", ev)
			}
		})
	}
}

// The task is held until a person answers: an agent may pass a person's answer on, but
// may neither answer nor withdraw, and nobody can withdraw a retry-cap problem.
func TestRule6HeldUntilAPersonAnswers(t *testing.T) {
	setup := func(t *testing.T) (w *world, task, q string) {
		w = newWorld(t)
		task = w.person("maria").file("the task")
		for _, s := range []step{claimBy("a"), handoffBy("a"), claimBy("b"), handoffBy("b"), claimBy("c"), handoffBy("c")} {
			s(w, task)
		}
		return w, task, w.one(`SELECT 'Q-' || id FROM question WHERE task_id = ?`, num(task))
	}
	t.Run("stuck tasks are not handed out", func(t *testing.T) {
		w, task, q := setup(t)
		d := w.agent("d")
		if res := d.next(); res.Claimed || res.Queue.Stuck != 1 {
			t.Errorf("claim --next: claimed %v, queue %+v", res.Claimed, res.Queue)
		}
		e := fails(d, api.OpClaim, api.ClaimArgs{Task: task}, api.CodeConflict)
		if !contains(e.Message, q) {
			t.Errorf("claim error %q does not name %s", e.Message, q)
		}
	})
	t.Run("an agent cannot answer it", func(t *testing.T) {
		w, task, q := setup(t)
		e := fails(w.agent("d"), api.OpAnswer, api.AnswerArgs{Question: q, Text: "just retry"}, api.CodeRefused)
		if len(e.Hints) != 2 || !contains(e.Hints[0], "leave it for a person") || !contains(e.Hints[1], "--for NAME") {
			t.Errorf("hints %q: want leaving it first, --for second, and no --withdraw", e.Hints)
		}
		if got := w.agent("d").state(task); got != api.StateStuck {
			t.Errorf("state %q after a refused answer", got)
		}
	})
	t.Run("nobody can withdraw it", func(t *testing.T) {
		w, task, q := setup(t)
		for _, who := range []*actor{w.agent("d"), w.person("maria")} {
			e := fails(who, api.OpAnswer, api.AnswerArgs{Question: q, Withdraw: true, Text: "moot"}, api.CodeRefused)
			if !contains(e.Message, "cannot be withdrawn") {
				t.Errorf("%s: message %q", who.meta.Actor, e.Message)
			}
		}
		if got := w.agent("d").state(task); got != api.StateStuck {
			t.Errorf("state %q after refused withdrawals", got)
		}
	})
	t.Run("an agent passes a person's answer on", func(t *testing.T) {
		w, task, q := setup(t)
		res := ok[api.AnswerResult](w.agent("d"), api.OpAnswer, api.AnswerArgs{Question: q, Text: "Split it in two.", For: "maria"})
		if res.Question.Status != api.QuestionAnswered || res.Question.AnsweredBy != "claude-code" || res.Question.AnsweredFor != "maria" {
			t.Errorf("answered question %+v", res.Question)
		}
		if res.Task == nil || res.Task.ID != task || res.Task.State != api.StateReady {
			t.Errorf("answer returns %+v, want the task ready", res.Task)
		}
		if got := w.agent("d").show(task).Task.Bounces; got != 0 {
			t.Errorf("bounces after the answer: %d, want the count reset", got)
		}
	})
	t.Run("a person answers it", func(t *testing.T) {
		w, task, q := setup(t)
		res := w.person("maria").answer(q, "Rewritten; try again.")
		if res.Task.State != api.StateReady || res.Question.Open {
			t.Errorf("after the answer: task %q, question open %v", res.Task.State, res.Question.Open)
		}
		if got := w.agent("d").nextID(); got != task {
			t.Errorf("claim --next after the answer got %q", got)
		}
	})
}

// SPEC rule 6: the tool "raises a problem for the person and holds the task until it is
// answered". While the retry-cap question is open an agent cannot close the task, which
// would take the problem out of the digest unseen; the refusal names the question. A
// person closes it as before, and a task that waits on an ordinary question can still
// be closed by anyone.
func TestRule6AStuckTaskIsHeldForThePerson(t *testing.T) {
	w := newWorld(t)
	maria := w.person("maria")
	task := maria.file("the task")
	for _, s := range []string{"a", "b", "c"} {
		w.agent(s).claim(task)
		w.agent(s).handoff(task, "handoff from "+s)
	}
	q := w.one(`SELECT 'Q-' || id FROM question WHERE task_id = ? AND source = 'retry_cap' AND status = 'open'`, num(task))
	args := api.DoneArgs{Task: task, Outcome: "it works", Evidence: "ran it"}
	events := w.count(`SELECT count(*) FROM event`)
	e := fails(w.agent("d"), api.OpDone, args, api.CodeRefused)
	if !contains(e.Message, q) || hintIndex(e, "show "+q) != 0 || !hasHint(e, "a person answers "+q+" or closes "+task) {
		t.Errorf("refusal %q, hints %q: want the question named and its show command first", e.Message, e.Hints)
	}
	if got := w.count(`SELECT count(*) FROM event`); got != events || maria.state(task) != api.StateStuck {
		t.Errorf("the refused done logged %d events and left the task %s", got-events, maria.state(task))
	}
	if stuck := ok[api.DigestResult](maria, api.OpDigest, api.DigestArgs{}).Stuck; len(stuck) != 1 {
		t.Errorf("the digest lists %d stuck tasks after the refused close, want 1", len(stuck))
	}
	// The person has seen the problem: their close goes through.
	if res := ok[api.DoneResult](maria, api.OpDone, args); res.Task.State != api.StateDone {
		t.Errorf("a person's done of the stuck task: %+v", res)
	}

	// Waiting on an ordinary question is not being stuck.
	other := maria.file("another task")
	maria.ask(other, "Which format?")
	if res := w.agent("d").done(other); res.Task.State != api.StateDone {
		t.Errorf("an agent's done of a task that waits on a question: %+v", res)
	}
	// Once a person answers the retry-cap question, an agent may close the task again.
	third := maria.file("a third task")
	for _, s := range []string{"a", "b", "c"} {
		w.agent(s).claim(third)
		w.agent(s).release(third)
	}
	fails(w.agent("d"), api.OpDone, api.DoneArgs{Task: third, Outcome: "o", Evidence: "e"}, api.CodeRefused)
	answerCap()(w, third)
	w.agent("d").done(third)
}
