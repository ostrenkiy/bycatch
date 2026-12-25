package core

import (
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
)

// A question needs a person while it is unanswered and its task is live (DESIGN
// section 3). Closing a task silences its questions without touching them; reopening it
// brings them back. Nothing closes a question as a side effect.
func TestQuestionOpenIsDerivedFromItsTask(t *testing.T) {
	cases := []struct {
		name   string
		close  func(w *world, a *actor, task string)
		reopen func(w *world, a *actor, task string)
	}{
		{"done, then reopened",
			func(w *world, a *actor, task string) { a.done(task) },
			func(w *world, a *actor, task string) { a.reopen(task, "not finished") }},
		{"canceled, then the cancel undone",
			func(w *world, a *actor, task string) { a.cancel(task, "not needed") },
			func(w *world, a *actor, task string) { a.reopen(task, "") }},
		{"merged, then the merge undone",
			func(w *world, a *actor, task string) { a.merge(task, a.file("survivor")) },
			func(w *world, a *actor, task string) { a.reopen(task, "") }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			a := w.agent("s1")
			task := a.file("task")
			q := a.ask(task, "Which way?").Question.ID
			row := func() string {
				return w.one(`SELECT status, answer IS NULL, answered_at IS NULL, answered_actor IS NULL FROM question WHERE id = ?`, num(q))
			}
			showQ := func() api.Question {
				return *ok[api.ShowResult](a, api.OpShow, api.ShowArgs{ID: q}).Question
			}
			if got := showQ(); !got.Open || got.Blocks != 1 || got.Status != api.QuestionOpen {
				t.Fatalf("a fresh question: %+v", got)
			}

			c.close(w, a, task)
			// The question row is exactly as it was: nothing closed it.
			if got := row(); got != "open|1|1|1" {
				t.Errorf("question row after the task closed: %q", got)
			}
			// But it no longer needs a person, and holds nothing up.
			if got := showQ(); got.Open || got.Blocks != 0 || got.Status != api.QuestionOpen {
				t.Errorf("question of a closed task: open %v, blocks %d, status %q", got.Open, got.Blocks, got.Status)
			}
			if got := w.count(`SELECT count(*) FROM open_questions`); got != 0 {
				t.Errorf("open_questions lists %d questions", got)
			}
			if n := w.count(`SELECT count(*) FROM event WHERE question_id = ? AND op <> 'ask'`, num(q)); n != 0 {
				t.Errorf("%d events touched the question", n)
			}

			c.reopen(w, a, task)
			if got := showQ(); !got.Open || got.Blocks != 1 {
				t.Errorf("question after its task came back: open %v, blocks %d", got.Open, got.Blocks)
			}
			if got := a.state(task); got != api.StateWaiting {
				t.Errorf("the task is %q again, want waiting on its question", got)
			}
			if got := row(); got != "open|1|1|1" {
				t.Errorf("question row after the task came back: %q", got)
			}
		})
	}
}

// "Blocks N": the number of live tasks that cannot be ready until the question is
// answered: its task, everything that task blocks, and the ancestors of those.
func TestQuestionImpact(t *testing.T) {
	cases := []struct {
		name  string
		specs []spec
		close []string
		on    string // the task the question is asked on
		want  int
	}{
		{"a lone task", []spec{{name: "t"}}, nil, "t", 1},
		{"a task that blocks a chain", []spec{
			{name: "t"}, {name: "next", blockedBy: []string{"t"}}, {name: "after", blockedBy: []string{"next"}},
		}, nil, "t", 3},
		{"a child: its ancestors wait too", []spec{
			{name: "top"}, {name: "mid", parent: "top"}, {name: "t", parent: "mid"},
		}, nil, "t", 3},
		{"the ancestors of what it blocks", []spec{
			{name: "goal"}, {name: "t"}, {name: "blocked child", parent: "goal", blockedBy: []string{"t"}},
		}, nil, "t", 3},
		{"what its ancestor blocks", []spec{
			{name: "goal"}, {name: "t", parent: "goal"}, {name: "after the goal", blockedBy: []string{"goal"}},
		}, nil, "t", 3},
		{"a diamond is counted once", []spec{
			{name: "t"}, {name: "left", blockedBy: []string{"t"}}, {name: "right", blockedBy: []string{"t"}},
			{name: "join", blockedBy: []string{"left", "right"}},
		}, nil, "t", 4},
		{"closed tasks are not counted, and nothing waits through them", []spec{
			{name: "t"}, {name: "closed link", blockedBy: []string{"t"}}, {name: "beyond", blockedBy: []string{"closed link"}},
			{name: "live", blockedBy: []string{"t"}},
		}, []string{"closed link"}, "t", 2},
		{"tasks that the task waits on are not held up by it", []spec{
			{name: "blocker"}, {name: "t", blockedBy: []string{"blocker"}}, {name: "child of t", parent: "t"},
		}, nil, "t", 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			a := w.agent("s1")
			for i := range c.specs {
				c.specs[i].priority = 2
			}
			id := buildBacklog(w, a, c.specs)
			for _, name := range c.close {
				a.cancel(id[name], "dropped")
			}
			res := a.ask(id[c.on], "Which way?")
			if res.Question.Blocks != c.want {
				t.Errorf("ask reports blocks %d, want %d", res.Question.Blocks, c.want)
			}
			shown := ok[api.ShowResult](a, api.OpShow, api.ShowArgs{ID: res.Question.ID}).Question
			if shown.Blocks != c.want {
				t.Errorf("show reports blocks %d, want %d", shown.Blocks, c.want)
			}
			if in := a.show(id[c.on]).Questions; len(in) != 1 || in[0].Blocks != c.want {
				t.Errorf("the brief's question: %+v, want blocks %d", in, c.want)
			}
		})
	}
	t.Run("a question about no task blocks nothing", func(t *testing.T) {
		w := newWorld(t)
		a := w.agent("s1")
		a.file("some task")
		if res := a.ask("", "Is CI ours to change?"); res.Question.Blocks != 0 || !res.Question.Open || res.Question.Task != "" || res.Parked != "" {
			t.Errorf("task-less question %+v, parked %q", res.Question, res.Parked)
		}
	})
	t.Run("an answered question blocks nothing", func(t *testing.T) {
		w := newWorld(t)
		a := w.agent("s1")
		task := a.file("task")
		a.file("next", blockedBy(task))
		q := a.ask(task, "Which way?").Question.ID
		if res := w.person("maria").answer(q, "Left."); res.Question.Blocks != 0 || res.Question.Open {
			t.Errorf("answered question %+v", res.Question)
		}
	})
}

// ask: which task the question is about, and what it does to the claim.
func TestAskResolvesItsTask(t *testing.T) {
	t.Run("no task named, one held: that one, and its claim is parked", func(t *testing.T) {
		w := newWorld(t)
		a := w.agent("s1")
		task := a.file("task")
		a.claim(task)
		res := a.ask("", "Which way?")
		if res.Question.Task != task || res.Parked != task || !res.Released || res.Question.TaskTitle != "task" {
			t.Errorf("ask result %+v", res)
		}
		if got := a.state(task); got != api.StateWaiting {
			t.Errorf("state %q, want waiting", got)
		}
	})
	t.Run("no task named, none held: about no task", func(t *testing.T) {
		w := newWorld(t)
		a := w.agent("s1")
		a.file("task")
		if res := a.ask("", "Which way?"); res.Question.Task != "" || res.Released {
			t.Errorf("ask result %+v", res)
		}
	})
	t.Run("no task named, several held: a usage error that lists them", func(t *testing.T) {
		w := newWorld(t)
		a := w.agent("s1")
		one, two := a.file("one"), a.file("two")
		a.claim(one)
		a.claim(two)
		e := fails(a, api.OpAsk, api.AskArgs{Text: "Which way?"}, api.CodeUsage)
		if !contains(e.Message, one) || !contains(e.Message, two) || !hasHint(e, "bycatch ask "+two) || !hasHint(e, "--general") {
			t.Errorf("message %q, hints %q", e.Message, e.Hints)
		}
	})
	t.Run("--general while holding a task: about no task, claim kept", func(t *testing.T) {
		w := newWorld(t)
		a := w.agent("s1")
		task := a.file("task")
		a.claim(task)
		res := ok[api.AskResult](a, api.OpAsk, api.AskArgs{Text: "Is CI ours to change?", General: true})
		if res.Question.Task != "" || res.Released || res.Parked != "" {
			t.Errorf("ask --general result %+v", res)
		}
		if got := a.state(task); got != api.StateActive {
			t.Errorf("state %q after a general question", got)
		}
	})
	t.Run("--general with a task is a usage error", func(t *testing.T) {
		w := newWorld(t)
		a := w.agent("s1")
		fails(a, api.OpAsk, api.AskArgs{Task: a.file("task"), Text: "x", General: true}, api.CodeUsage)
	})
	t.Run("a question on someone else's task leaves their claim alone", func(t *testing.T) {
		w := newWorld(t)
		a, b := w.agent("s1"), w.agent("s2")
		task := a.file("task")
		b.claim(task)
		res := a.ask(task, "Are you sure about the approach?")
		if res.Released || res.Parked != task {
			t.Errorf("ask result %+v", res)
		}
		if got := b.show(task).Task; got.State != api.StateActive || got.Claim == nil {
			t.Errorf("the holder's task: %+v", got)
		}
		// Once released, the task waits on the question.
		b.release(task)
		if got := a.state(task); got != api.StateWaiting {
			t.Errorf("state %q after release, want waiting", got)
		}
	})
	t.Run("a question on a closed task is refused", func(t *testing.T) {
		w := newWorld(t)
		a := w.agent("s1")
		task := a.file("task")
		a.done(task)
		e := fails(a, api.OpAsk, api.AskArgs{Task: task, Text: "Was this right?"}, api.CodeConflict)
		if hintIndex(e, "--general") != 0 {
			t.Errorf("hints %q", e.Hints)
		}
		// The way back is a command that runs as written: reopening a done task needs
		// its reason, undoing a cancel does not.
		if !hasHint(e, "reopen "+task+" --because ") {
			t.Errorf("hints for a done task %q: the reopen needs --because", e.Hints)
		}
		fails(a, api.OpReopen, api.ReopenArgs{Task: task}, api.CodeUsage)
		a.reopen(task, "the export is empty")
		a.ask(task, "Was this right?")

		dropped := a.file("dropped")
		a.cancel(dropped, "not needed")
		e = fails(a, api.OpAsk, api.AskArgs{Task: dropped, Text: "Still not needed?"}, api.CodeConflict)
		if !hasHint(e, "reopen "+dropped+" makes") || hasHint(e, "--because") {
			t.Errorf("hints for a canceled task %q: undoing a cancel takes no --because", e.Hints)
		}
		a.reopen(dropped, "")
		a.ask(dropped, "Still not needed?")
	})
	t.Run("kinds", func(t *testing.T) {
		w := newWorld(t)
		a := w.agent("s1")
		task := a.file("task")
		for _, kind := range []string{"", api.QuestionKindQuestion, api.QuestionKindProblem, api.QuestionKindApproval} {
			res := ok[api.AskResult](a, api.OpAsk, api.AskArgs{Task: task, Text: "kind " + kind, Kind: kind})
			want := kind
			if want == "" {
				want = api.QuestionKindQuestion
			}
			if res.Question.Kind != want || res.Question.Source != api.QuestionSourceAsked {
				t.Errorf("kind %q: question %+v", kind, res.Question)
			}
		}
		fails(a, api.OpAsk, api.AskArgs{Task: task, Text: "x", Kind: "rant"}, api.CodeUsage)
		// The task in the hint is a blank to fill in, not an id some task may have.
		if e := fails(a, api.OpAsk, api.AskArgs{Task: task, Text: "  "}, api.CodeUsage); len(e.Hints) != 1 || e.Hints[0] != `bycatch ask T "..."` {
			t.Errorf("a question without text: hints %q", e.Hints)
		}
	})
	t.Run("who asked is recorded", func(t *testing.T) {
		w := newWorld(t)
		a := w.codex("sess-9")
		q := a.ask(a.file("task"), "Which way?").Question
		if q.AskedBy != "codex" || q.AskedKind != api.KindAgent || q.AskedSession != "sess-9" || !q.AskedAt.Equal(testEpoch) {
			t.Errorf("question %+v", q)
		}
	})
}

// answer: an agent needs --for (the person whose answer it relays) or --withdraw; a
// person needs neither.
func TestAnswerWhoMay(t *testing.T) {
	cases := []struct {
		name    string
		who     func(w *world) *actor
		args    api.AnswerArgs
		refused bool
		status  string
	}{
		{"a person", func(w *world) *actor { return w.person("maria") }, api.AnswerArgs{Text: "Left."}, false, api.QuestionAnswered},
		{"an agent", func(w *world) *actor { return w.agent("s2") }, api.AnswerArgs{Text: "Left."}, true, ""},
		{"an agent for a person", func(w *world) *actor { return w.agent("s2") }, api.AnswerArgs{Text: "Left.", For: "maria"}, false, api.QuestionAnswered},
		{"an agent withdrawing", func(w *world) *actor { return w.agent("s2") }, api.AnswerArgs{Withdraw: true, Text: "no longer matters"}, false, api.QuestionWithdrawn},
		{"an agent withdrawing without a reason", func(w *world) *actor { return w.agent("s2") }, api.AnswerArgs{Withdraw: true}, false, api.QuestionWithdrawn},
		{"a person withdrawing", func(w *world) *actor { return w.person("maria") }, api.AnswerArgs{Withdraw: true}, false, api.QuestionWithdrawn},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			a := w.agent("s1")
			task := a.file("task")
			q := a.ask(task, "Which way?").Question.ID
			args := c.args
			args.Question = q
			who := c.who(w)
			if c.refused {
				e := fails(who, api.OpAnswer, args, api.CodeRefused)
				// Leave it for a person; pass a person's answer on; or withdraw it.
				if len(e.Hints) != 3 || !contains(e.Hints[0], "leave it for a person") || !contains(e.Hints[1], "--for NAME") || !contains(e.Hints[2], "--withdraw") {
					t.Errorf("hints %q", e.Hints)
				}
				if got := a.state(task); got != api.StateWaiting {
					t.Errorf("state %q after a refused answer", got)
				}
				return
			}
			res := ok[api.AnswerResult](who, api.OpAnswer, args)
			if res.Question.Status != c.status || res.Question.Open || res.Question.AnsweredBy != who.meta.Actor ||
				res.Question.AnsweredFor != args.For || res.Question.AnsweredAt == nil || res.Question.Answer != args.Text {
				t.Errorf("question %+v", res.Question)
			}
			if res.Task == nil || res.Task.ID != task || res.Task.State != api.StateReady {
				t.Errorf("the parked task: %+v, want it ready again", res.Task)
			}
			op := "answer"
			if c.status == api.QuestionWithdrawn {
				op = "withdraw"
			}
			if got := w.one(`SELECT op, task_id, question_id, session FROM event ORDER BY id DESC LIMIT 1`); got != op+"|"+itoa(num(task))+"|"+itoa(num(q))+"|"+who.meta.Session {
				t.Errorf("last event %q", got)
			}
		})
	}
	t.Run("an answer needs text", func(t *testing.T) {
		w := newWorld(t)
		a := w.agent("s1")
		q := a.ask(a.file("task"), "Which way?").Question.ID
		fails(w.person("maria"), api.OpAnswer, api.AnswerArgs{Question: q, Text: " "}, api.CodeUsage)
		fails(w.person("maria"), api.OpAnswer, api.AnswerArgs{Question: "Q-99", Text: "x"}, api.CodeNotFound)
		fails(w.person("maria"), api.OpAnswer, api.AnswerArgs{Question: "T-1", Text: "x"}, api.CodeUsage)
	})
	t.Run("an answer to a question about no task returns no task", func(t *testing.T) {
		w := newWorld(t)
		q := w.agent("s1").ask("", "Is CI ours to change?").Question.ID
		if res := w.person("maria").answer(q, "Yes."); res.Task != nil {
			t.Errorf("task %+v", res.Task)
		}
	})
	t.Run("the task stays waiting while another question is open", func(t *testing.T) {
		w := newWorld(t)
		a := w.agent("s1")
		task := a.file("task")
		q1 := a.ask(task, "Which way?").Question.ID
		a.ask(task, "And how far?")
		if res := w.person("maria").answer(q1, "Left."); res.Task.State != api.StateWaiting {
			t.Errorf("task state %q, want waiting on the second question", res.Task.State)
		}
	})
}
