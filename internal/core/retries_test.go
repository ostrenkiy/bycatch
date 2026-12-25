package core

import (
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
)

// SPEC, conventions: "Safe to retry: repeating claim or done from the same session
// changes nothing." DESIGN section 5 says what a repeat of each other command does.

// snapshot is everything in the store except what a renewal may touch, for "changes
// nothing" assertions.
func (w *world) snapshot() string {
	w.t.Helper()
	var b strings.Builder
	for _, q := range []string{
		`SELECT 'task', id, title, why, status, priority, parent_id, dup_of, claim_session, claimed_at, claim_ttl, outcome, evidence, closed_by, closed_at, updated_at FROM task ORDER BY id`,
		`SELECT 'criterion', task_id, pos, text FROM criterion ORDER BY task_id, pos`,
		`SELECT 'tag', task_id, kind, value FROM tag ORDER BY task_id, kind, value`,
		`SELECT 'link', kind, src, dst FROM link ORDER BY kind, src, dst`,
		`SELECT 'note', id, task_id, kind, body, auto, superseded_by FROM note ORDER BY id`,
		`SELECT 'question', id, task_id, kind, text, status, answer, answered_actor, answered_for, answered_at FROM question ORDER BY id`,
		`SELECT 'event', id, op, task_id, question_id, note_id, session, summary, data FROM event ORDER BY id`,
		`SELECT 'suspect', task_id, other_id FROM suspect ORDER BY task_id, other_id`,
		`SELECT 'search', rowid, title, why, tags FROM task_search ORDER BY rowid`,
	} {
		for _, r := range w.rows(q) {
			b.WriteString(r)
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func TestRetriesChangeNothing(t *testing.T) {
	cases := []struct {
		name  string
		setup func(w *world, a *actor) string
		// first runs the command once; again repeats it and reports whether the
		// result said Already.
		first func(a *actor, task string)
		again func(a *actor, task string) bool
	}{
		{
			name:  "claim T",
			setup: func(w *world, a *actor) string { return a.file("task") },
			first: func(a *actor, task string) { a.claim(task) },
			again: func(a *actor, task string) bool {
				res := a.claim(task)
				if !res.Claimed || res.Brief == nil || res.Brief.Task.ID != task {
					a.w.t.Errorf("repeated claim returned %+v, want the brief again", res)
				}
				return res.Already
			},
		},
		{
			name: "claim of a goal for its check",
			setup: func(w *world, a *actor) string {
				goal, _ := goalWithChildren(w, "worker")
				return goal
			},
			first: func(a *actor, task string) { a.claim(task) },
			again: func(a *actor, task string) bool {
				res := a.claim(task)
				if res.Check != api.CheckIndependent {
					a.w.t.Errorf("repeated claim reports check %q", res.Check)
				}
				return res.Already
			},
		},
		{
			name:  "done",
			setup: func(w *world, a *actor) string { id := a.file("task"); a.claim(id); return id },
			first: func(a *actor, task string) { a.done(task) },
			again: func(a *actor, task string) bool {
				// Even with other words: the first outcome stands.
				res := ok[api.DoneResult](a, api.OpDone, api.DoneArgs{Task: task, Outcome: "said differently", Evidence: "other proof"})
				if res.Task.Outcome != task+" works" {
					a.w.t.Errorf("repeated done changed the outcome to %q", res.Task.Outcome)
				}
				return res.Already
			},
		},
		{
			name:  "done without a claim",
			setup: func(w *world, a *actor) string { return a.file("task") },
			first: func(a *actor, task string) { a.done(task) },
			again: func(a *actor, task string) bool { return a.done(task).Already },
		},
		{
			name:  "reopen of a done task",
			setup: func(w *world, a *actor) string { id := a.file("task"); w.agent("worker").done(id); return id },
			first: func(a *actor, task string) { a.reopen(task, "export is empty") },
			again: func(a *actor, task string) bool { return a.reopen(task, "export is empty").Already },
		},
		{
			name:  "reopen of a canceled task",
			setup: func(w *world, a *actor) string { id := a.file("task"); a.cancel(id, "not needed"); return id },
			first: func(a *actor, task string) { a.reopen(task, "") },
			again: func(a *actor, task string) bool { return a.reopen(task, "").Already },
		},
		{
			name:  "cancel",
			setup: func(w *world, a *actor) string { return a.file("task") },
			first: func(a *actor, task string) { a.cancel(task, "not needed") },
			again: func(a *actor, task string) bool { return a.cancel(task, "not needed").Already },
		},
		{
			name:  "ask",
			setup: func(w *world, a *actor) string { id := a.file("task"); a.claim(id); return id },
			first: func(a *actor, task string) { a.ask(task, "Which way?") },
			again: func(a *actor, task string) bool {
				res := a.ask(task, "  Which way?  ")
				if res.Question.ID != "Q-1" || res.Parked != task || res.Released {
					a.w.t.Errorf("repeated ask returned %+v, want the existing question", res)
				}
				return res.Already
			},
		},
		{
			name:  "ask about no task",
			setup: func(w *world, a *actor) string { return "" },
			first: func(a *actor, task string) { a.ask("", "Is CI ours to change?") },
			again: func(a *actor, task string) bool { return a.ask("", "Is CI ours to change?").Already },
		},
		{
			name: "answer with the same text",
			setup: func(w *world, a *actor) string {
				id := a.file("task")
				a.ask(id, "Which way?")
				return id
			},
			first: func(a *actor, task string) { a.w.person("maria").answer("Q-1", "Left.") },
			again: func(a *actor, task string) bool { return a.w.person("maria").answer("Q-1", "Left.").Already },
		},
		{
			name: "withdraw",
			setup: func(w *world, a *actor) string {
				id := a.file("task")
				a.ask(id, "Which way?")
				return id
			},
			first: func(a *actor, task string) {
				ok[api.AnswerResult](a, api.OpAnswer, api.AnswerArgs{Question: "Q-1", Withdraw: true, Text: "found it"})
			},
			again: func(a *actor, task string) bool {
				return ok[api.AnswerResult](a, api.OpAnswer, api.AnswerArgs{Question: "Q-1", Withdraw: true, Text: "found it"}).Already
			},
		},
		{
			name:  "session end",
			setup: func(w *world, a *actor) string { id := a.file("task"); a.claim(id); return id },
			first: func(a *actor, task string) { a.endSession() },
			again: func(a *actor, task string) bool { return len(a.endSession().Released) == 0 },
		},
		{
			name:  "update --release",
			setup: func(w *world, a *actor) string { id := a.file("task"); a.claim(id); return id },
			first: func(a *actor, task string) { a.release(task) },
			again: func(a *actor, task string) bool { return !a.release(task).Released },
		},
		{
			name:  "update of fields, criteria, links and tags",
			setup: func(w *world, a *actor) string { a.file("other"); return a.file("task") },
			first: func(a *actor, task string) { a.update(everythingUpdate(task)) },
			again: func(a *actor, task string) bool { return len(a.update(everythingUpdate(task)).Changed) == 0 },
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			a := w.agent("s1")
			task := c.setup(w, a)
			c.first(a, task)
			before := w.snapshot()
			// The clock moves: a retry may come much later, and must still change nothing
			// but, for a held task, the claim's expiry.
			w.advance(10 * time.Minute)
			for i := 0; i < 2; i++ {
				if !c.again(a, task) {
					t.Errorf("repeat %d did not report that nothing was done", i+1)
				}
			}
			if after := w.snapshot(); after != before {
				t.Errorf("the repeat changed the store:\n%s", diffLines(before, after))
			}
		})
	}
}

func everythingUpdate(task string) api.UpdateArgs {
	title, why, p, none := "New title", "New why", 1, "none"
	return api.UpdateArgs{
		Task: task, Title: &title, Why: &why, Priority: &p, Parent: &none,
		AddDoneWhen: []string{"second criterion"}, DropDoneWhen: []int{1},
		AddBlocks: []string{"T-1"}, AddRelated: []string{"T-1"},
		AddLabels: []string{"ci"}, AddPaths: []string{"a/b.go"}, AddKeywords: []string{"word"},
	}
}

// A repeat that is not a retry is refused, with a hint that keeps what the caller had
// to say.
func TestRepeatsThatAreNotRetries(t *testing.T) {
	t.Run("done by another session shows the outcome", func(t *testing.T) {
		w := newWorld(t)
		a, b := w.agent("s1"), w.agent("s2")
		task := a.file("task")
		a.done(task)
		e := fails(b, api.OpDone, api.DoneArgs{Task: task, Outcome: "mine", Evidence: "mine"}, api.CodeConflict)
		if !contains(e.Message, task+" works") || !contains(e.Message, "s1") {
			t.Errorf("message %q, want the first session and its outcome", e.Message)
		}
	})
	t.Run("claim by another session", func(t *testing.T) {
		w := newWorld(t)
		a, b := w.agent("s1"), w.agent("s2")
		task := a.file("task")
		a.claim(task)
		fails(b, api.OpClaim, api.ClaimArgs{Task: task}, api.CodeConflict)
	})
	t.Run("reopen of a task that someone else made live", func(t *testing.T) {
		w := newWorld(t)
		a, b := w.agent("s1"), w.agent("s2")
		task := a.file("task")
		a.done(task)
		a.reopen(task, "first failure")
		e := fails(b, api.OpReopen, api.ReopenArgs{Task: task, Because: "second failure"}, api.CodeConflict)
		// The text would be lost; the hint says where to put it.
		if !hasHint(e, "bycatch note "+task+" --problem") {
			t.Errorf("hints %q", e.Hints)
		}
	})
	t.Run("reopen of a task that was never closed", func(t *testing.T) {
		w := newWorld(t)
		a := w.agent("s1")
		task := a.file("task")
		e := fails(a, api.OpReopen, api.ReopenArgs{Task: task, Because: "wrong"}, api.CodeConflict)
		if !contains(e.Message, "ready") || !hasHint(e, "bycatch note "+task+" --problem") {
			t.Errorf("message %q, hints %q", e.Message, e.Hints)
		}
	})
	t.Run("reopen after something else happened to the task", func(t *testing.T) {
		w := newWorld(t)
		a := w.agent("s1")
		task := a.file("task")
		a.done(task)
		a.reopen(task, "first failure")
		a.note(task, "looking into it")
		fails(a, api.OpReopen, api.ReopenArgs{Task: task, Because: "first failure"}, api.CodeConflict)
	})
	t.Run("reopen of a goal held for its check names the done children", func(t *testing.T) {
		w := newWorld(t)
		goal, children := goalWithChildren(w, "worker-1", "worker-2")
		checker := w.agent("checker")
		checker.claim(goal)
		e := fails(checker, api.OpReopen, api.ReopenArgs{Task: goal, Because: "the export is empty"}, api.CodeConflict)
		if hintIndex(e, "bycatch reopen "+children[0]+" --because") != 0 || !contains(e.Hints[0], children[1]) ||
			hintIndex(e, `bycatch add "..." --parent `+goal) != 1 || hintIndex(e, "bycatch note "+goal+" --problem") != 2 {
			t.Errorf("hints %q", e.Hints)
		}
	})
	t.Run("a reopened ancestor is not this session's own reopen", func(t *testing.T) {
		w := newWorld(t)
		maria := w.person("maria")
		goal := maria.file("goal")
		child := maria.file("child", withParent(goal))
		w.agent("worker").done(child)
		w.agent("checker").done(goal)
		maria.reopen(child, "regressed") // cascades to the goal
		fails(maria, api.OpReopen, api.ReopenArgs{Task: goal, Because: "the goal itself is wrong"}, api.CodeConflict)
	})
	t.Run("answer with other text shows the existing answer", func(t *testing.T) {
		w := newWorld(t)
		a := w.agent("s1")
		q := a.ask(a.file("task"), "Which way?").Question.ID
		w.person("maria").answer(q, "Left.")
		e := fails(w.person("olga"), api.OpAnswer, api.AnswerArgs{Question: q, Text: "Right."}, api.CodeConflict)
		if !contains(e.Message, "Left.") || !contains(e.Message, "maria") {
			t.Errorf("message %q, want the existing answer and who gave it", e.Message)
		}
		fails(a, api.OpAnswer, api.AnswerArgs{Question: q, Withdraw: true}, api.CodeConflict)
	})
	t.Run("answer to a withdrawn question", func(t *testing.T) {
		w := newWorld(t)
		a := w.agent("s1")
		q := a.ask(a.file("task"), "Which way?").Question.ID
		ok[api.AnswerResult](a, api.OpAnswer, api.AnswerArgs{Question: q, Withdraw: true})
		fails(w.person("maria"), api.OpAnswer, api.AnswerArgs{Question: q, Text: "Left."}, api.CodeConflict)
	})
	t.Run("the same question on another task is a new question", func(t *testing.T) {
		w := newWorld(t)
		a := w.agent("s1")
		one, two := a.file("one"), a.file("two")
		first := a.ask(one, "Which way?")
		second := a.ask(two, "Which way?")
		if second.Already || second.Question.ID == first.Question.ID {
			t.Errorf("second ask returned %+v", second)
		}
		// And once answered, asking again is a new question too.
		w.person("maria").answer(first.Question.ID, "Left.")
		if third := a.ask(one, "Which way?"); third.Already {
			t.Errorf("asking again after the answer returned the answered question")
		}
	})
}

// diffLines shows the lines that differ between two snapshots.
func diffLines(a, b string) string {
	as, bs := strings.Split(a, "\n"), strings.Split(b, "\n")
	in := map[string]int{}
	for _, l := range as {
		in[l]++
	}
	var out []string
	for _, l := range bs {
		if in[l] > 0 {
			in[l]--
			continue
		}
		out = append(out, "+ "+l)
	}
	for l, n := range in {
		for ; n > 0; n-- {
			out = append(out, "- "+l)
		}
	}
	return strings.Join(out, "\n")
}
