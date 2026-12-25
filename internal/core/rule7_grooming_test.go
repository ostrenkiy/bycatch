package core

import (
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
)

// Rule 7: cancel and merge can be undone and are logged. On a task filed by a person
// they need --for <person> or --confirmed <question id>.

func TestRule7Cancel(t *testing.T) {
	w := newWorld(t)
	a := w.agent("s1")
	task := a.file("not needed after all")
	child := a.file("child", withParent(task))
	closedChild := a.file("closed child", withParent(task))
	a.done(closedChild)
	q := a.ask(task, "Do we need this?").Question.ID
	answered := a.ask(task, "Which library?").Question.ID
	w.person("maria").answer(answered, "The standard one.")

	// A reason or --dup-of is required. The task to merge into is a blank in the hint.
	if e := fails(a, api.OpCancel, api.CancelArgs{Task: task}, api.CodeUsage); !hasHint(e, "bycatch cancel "+task+" --dup-of T") || hasHint(e, "T-41") {
		t.Errorf("cancel without a reason: hints %q", e.Hints)
	}

	res := a.cancel(task, "superseded by the new exporter")
	if res.Already || res.MergedInto != "" || res.Task.Status != api.StatusCanceled || res.Task.State != api.StateCanceled {
		t.Errorf("cancel result %+v", res)
	}
	if !equal(res.Orphans, []string{child}) {
		t.Errorf("orphans %v, want the live child %s only", res.Orphans, child)
	}
	if !equal(res.Questions, []string{q}) {
		t.Errorf("questions gone quiet %v, want the unanswered %s only", res.Questions, q)
	}
	if res.Undo != "bycatch reopen "+task {
		t.Errorf("undo command %q", res.Undo)
	}
	got := w.one(`SELECT status, closed_at, closed_by, claim_session IS NULL, dup_of IS NULL FROM task WHERE id = ?`, num(task))
	if want := "canceled|" + itoa(testEpoch.Unix()) + "|s1|1|1"; got != want {
		t.Errorf("stored task %q, want %q", got, want)
	}
	ev := w.one(`SELECT op, session, json_extract(data, '$.reason'), json_extract(data, '$.status'), summary FROM event WHERE task_id = ? ORDER BY id DESC LIMIT 1`, num(task))
	if want := "cancel|s1|superseded by the new exporter|open|canceled by s1: superseded by the new exporter"; ev != want {
		t.Errorf("event %q, want %q", ev, want)
	}
	// Live children stay where they are, and the question is silenced, not touched.
	if got := w.one(`SELECT parent_id, status FROM task WHERE id = ?`, num(child)); got != itoa(num(task))+"|open" {
		t.Errorf("child is %q", got)
	}
	if got := w.one(`SELECT status FROM question WHERE id = ?`, num(q)); got != "open" {
		t.Errorf("question status %q after the cancel, want it untouched", got)
	}

	// Again: nothing changes.
	again := a.cancel(task, "another reason")
	if !again.Already || again.Undo != res.Undo {
		t.Errorf("second cancel: %+v", again)
	}
	if n := w.eventCount(task, "cancel"); n != 1 {
		t.Errorf("%d cancel events after a repeat", n)
	}

	// Finished work is not canceled.
	e := fails(a, api.OpCancel, api.CancelArgs{Task: closedChild, Reason: "oops"}, api.CodeConflict)
	if !hasHint(e, "reopen "+closedChild) {
		t.Errorf("cancel of a done task: hints %q", e.Hints)
	}
}

// Canceling a task another session holds is refused with a conflict; a person may
// override, and an agent with --for. The cancel clears the claim.
func TestRule7CancelOfAHeldTask(t *testing.T) {
	cases := []struct {
		name     string
		who      func(w *world) *actor
		forWhom  string
		conflict bool
	}{
		{"the holder", func(w *world) *actor { return w.agent("holder") }, "", false},
		{"another agent", func(w *world) *actor { return w.agent("other") }, "", true},
		{"another agent for a person", func(w *world) *actor { return w.agent("other") }, "maria", false},
		{"a person", func(w *world) *actor { return w.person("maria") }, "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			h := w.agent("holder")
			task := h.file("in progress")
			h.claim(task)
			w.advance(10 * time.Minute)
			args := api.CancelArgs{Task: task, Reason: "plans changed", For: c.forWhom}
			if c.conflict {
				e := fails(c.who(w), api.OpCancel, args, api.CodeConflict)
				if !contains(e.Message, "holder") || !contains(e.Hints[len(e.Hints)-1], "--for NAME") {
					t.Errorf("message %q, hints %q", e.Message, e.Hints)
				}
				if got := h.state(task); got != api.StateActive {
					t.Errorf("state %q after a refused cancel", got)
				}
				return
			}
			ok[api.CancelResult](c.who(w), api.OpCancel, args)
			got := w.one(`SELECT status, claim_session IS NULL, claim_expires IS NULL FROM task WHERE id = ?`, num(task))
			if got != "canceled|1|1" {
				t.Errorf("task %q, want canceled with the claim cleared", got)
			}
			if got := w.one(`SELECT json_extract(data, '$.holder'), json_extract(data, '$.status') FROM event WHERE task_id = ? AND op = 'cancel'`, num(task)); got != "holder|active" {
				t.Errorf("cancel event records %q, want the holder and the prior status", got)
			}
		})
	}
}

// The guard: when the actor is an agent and the task was filed by a person, cancel (with
// or without --dup-of) is refused unless --for PERSON or --confirmed Q-n.
func TestRule7Guard(t *testing.T) {
	type world7 struct {
		w              *world
		agent          *actor
		task, survivor string
	}
	cases := []struct {
		name    string
		filedBy func(w *world) string          // files the task under test
		args    func(x *world7) api.CancelArgs // on top of Task
		refused bool
		check   func(t *testing.T, x *world7, e *api.Error)
	}{
		{
			name:    "an agent's own task needs nothing",
			filedBy: func(w *world) string { return w.agent("filer").file("agent task") },
		},
		{
			name:    "a person's task is refused",
			filedBy: func(w *world) string { return w.person("maria").file("maria's task") },
			refused: true,
			check: func(t *testing.T, x *world7, e *api.Error) {
				// Asking comes first; naming the person who said so comes last.
				if len(e.Hints) != 2 || !contains(e.Hints[0], "ask "+x.task+" --approval") || !contains(e.Hints[1], "--for NAME") {
					t.Errorf("hints %q", e.Hints)
				}
				if !contains(e.Message, "maria") {
					t.Errorf("message %q does not say who filed it", e.Message)
				}
			},
		},
		{
			name:    "a task an agent filed for a person is refused too",
			filedBy: func(w *world) string { return w.agent("filer").file("on maria's behalf", filedFor("maria")) },
			refused: true,
		},
		{
			name:    "a merge of a person's task is refused as well",
			filedBy: func(w *world) string { return w.person("maria").file("maria's task") },
			args:    func(x *world7) api.CancelArgs { return api.CancelArgs{DupOf: x.survivor} },
			refused: true,
		},
		{
			name:    "with --for",
			filedBy: func(w *world) string { return w.person("maria").file("maria's task") },
			args:    func(x *world7) api.CancelArgs { return api.CancelArgs{For: "maria"} },
			check: func(t *testing.T, x *world7, _ *api.Error) {
				got := x.w.one(`SELECT json_extract(data, '$.for'), summary FROM event WHERE task_id = ? AND op = 'cancel'`, num(x.task))
				if got != "maria|canceled by agent: no longer wanted, for maria" {
					t.Errorf("event %q does not record who said so", got)
				}
			},
		},
		{
			name:    "an approval already asked for is pointed at, not asked again",
			filedBy: func(w *world) string { return w.person("maria").file("maria's task") },
			args: func(x *world7) api.CancelArgs {
				ok[api.AskResult](x.agent, api.OpAsk, api.AskArgs{Task: x.task, Text: "May I cancel this?", Kind: api.QuestionKindApproval})
				x.w.advance(2 * 24 * time.Hour)
				return api.CancelArgs{}
			},
			refused: true,
			check: func(t *testing.T, x *world7, e *api.Error) {
				if !contains(e.Hints[0], "already asked: Q-1, 2d ago") || !contains(e.Hints[1], "--for NAME") {
					t.Errorf("hints %q", e.Hints)
				}
			},
		},
		{
			name:    "an approval that was answered is offered as --confirmed",
			filedBy: func(w *world) string { return w.person("maria").file("maria's task") },
			args: func(x *world7) api.CancelArgs {
				q := ok[api.AskResult](x.agent, api.OpAsk, api.AskArgs{Task: x.task, Text: "May I cancel this?", Kind: api.QuestionKindApproval}).Question.ID
				x.w.person("maria").answer(q, "Yes.")
				return api.CancelArgs{}
			},
			refused: true,
			check: func(t *testing.T, x *world7, e *api.Error) {
				if !contains(e.Hints[0], "--confirmed Q-1") || !contains(e.Hints[1], "--for NAME") {
					t.Errorf("hints %q", e.Hints)
				}
			},
		},
		{
			name:    "--confirmed with a question a person answered about the task",
			filedBy: func(w *world) string { return w.person("maria").file("maria's task") },
			args: func(x *world7) api.CancelArgs {
				q := ok[api.AskResult](x.agent, api.OpAsk, api.AskArgs{Task: x.task, Text: "May I cancel this?", Kind: api.QuestionKindApproval}).Question.ID
				x.w.person("maria").answer(q, "Yes.")
				return api.CancelArgs{Confirmed: q}
			},
			check: func(t *testing.T, x *world7, _ *api.Error) {
				got := x.w.one(`SELECT json_extract(data, '$.confirmed'), question_id FROM event WHERE task_id = ? AND op = 'cancel'`, num(x.task))
				if got != "1|1" {
					t.Errorf("event %q does not record the confirming question", got)
				}
			},
		},
		{
			name:    "--confirmed with a question answered for a person by an agent",
			filedBy: func(w *world) string { return w.person("maria").file("maria's task") },
			args: func(x *world7) api.CancelArgs {
				q := x.agent.ask(x.task, "May I cancel this?").Question.ID
				ok[api.AnswerResult](x.agent, api.OpAnswer, api.AnswerArgs{Question: q, Text: "She said yes.", For: "maria"})
				return api.CancelArgs{Confirmed: q}
			},
		},
		{
			name:    "--confirmed with a question about no task",
			filedBy: func(w *world) string { return w.person("maria").file("maria's task") },
			args: func(x *world7) api.CancelArgs {
				q := ok[api.AskResult](x.agent, api.OpAsk, api.AskArgs{Text: "May I clean up the old export tasks?", General: true}).Question.ID
				x.w.person("maria").answer(q, "Yes.")
				return api.CancelArgs{Confirmed: q}
			},
		},
		{
			name:    "--confirmed with a question about the surviving task of a merge",
			filedBy: func(w *world) string { return w.person("maria").file("maria's task") },
			args: func(x *world7) api.CancelArgs {
				q := x.agent.ask(x.survivor, "Is maria's task the same as this?").Question.ID
				x.w.person("maria").answer(q, "Yes, merge them.")
				return api.CancelArgs{DupOf: x.survivor, Confirmed: q}
			},
		},
		{
			name:    "--confirmed with a question that is still open",
			filedBy: func(w *world) string { return w.person("maria").file("maria's task") },
			args: func(x *world7) api.CancelArgs {
				return api.CancelArgs{Confirmed: x.agent.ask(x.task, "May I cancel this?").Question.ID}
			},
			refused: true,
		},
		{
			name:    "--confirmed with a withdrawn question",
			filedBy: func(w *world) string { return w.person("maria").file("maria's task") },
			args: func(x *world7) api.CancelArgs {
				q := x.agent.ask(x.task, "May I cancel this?").Question.ID
				ok[api.AnswerResult](x.agent, api.OpAnswer, api.AnswerArgs{Question: q, Withdraw: true})
				return api.CancelArgs{Confirmed: q}
			},
			refused: true,
		},
		{
			name:    "--confirmed with a question about another task",
			filedBy: func(w *world) string { return w.person("maria").file("maria's task") },
			args: func(x *world7) api.CancelArgs {
				elsewhere := x.agent.file("unrelated")
				q := x.agent.ask(elsewhere, "May I cancel this one?").Question.ID
				x.w.person("maria").answer(q, "Yes.")
				return api.CancelArgs{Confirmed: q}
			},
			refused: true,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			x := &world7{w: w, agent: w.agent("agent")}
			x.task = c.filedBy(w)
			x.survivor = w.agent("filer").file("the surviving task")
			args := api.CancelArgs{}
			if c.args != nil {
				args = c.args(x)
			}
			args.Task = x.task
			if args.DupOf == "" {
				args.Reason = "no longer wanted"
			}
			var e *api.Error
			if c.refused {
				e = fails(x.agent, api.OpCancel, args, api.CodeRefused)
				if got := w.one(`SELECT status FROM task WHERE id = ?`, num(x.task)); got != "open" {
					t.Errorf("task is %q after a refused cancel", got)
				}
			} else {
				ok[api.CancelResult](x.agent, api.OpCancel, args)
				if got := w.one(`SELECT status FROM task WHERE id = ?`, num(x.task)); got != "canceled" {
					t.Errorf("task is %q, want canceled", got)
				}
			}
			if c.check != nil {
				c.check(t, x, e)
			}
		})
	}
	t.Run("a person acting directly needs neither", func(t *testing.T) {
		w := newWorld(t)
		task := w.person("maria").file("maria's task")
		w.person("olga").cancel(task, "we talked about it")
	})
	t.Run("--for and --confirmed together are a usage error", func(t *testing.T) {
		w := newWorld(t)
		a := w.agent("s1")
		task := a.file("task")
		fails(a, api.OpCancel, api.CancelArgs{Task: task, Reason: "x", For: "maria", Confirmed: "Q-1"}, api.CodeUsage)
	})
}

// A merge moves to the surviving task only what cannot be derived: the duplicate's
// title as an alias, a note, and the tasks that waited on the duplicate.
func TestRule7Merge(t *testing.T) {
	w := newWorld(t)
	a := w.agent("s1")
	survivor := a.file("Fix flaky login test", withLabels("ci"), withKeywords("auth"))
	dup := a.file("Login test fails randomly", withWhy("Fails about 1 run in 10 on CI."), withLabels("flaky"), withKeywords("random"))
	waiter := a.file("release 1.2", blockedBy(dup))
	shared := a.file("needs both", blockedBy(dup, survivor))
	// survivor waits on `cycle`, so cycle must not come to wait on survivor.
	cycle := a.file("would loop", blockedBy(dup), blocking(survivor))
	a.update(api.UpdateArgs{Task: dup, AddBlocks: []string{survivor}})
	child := a.file("child of the duplicate", withParent(dup))

	res := a.merge(dup, survivor)
	if res.MergedInto != survivor || res.Task.Status != api.StatusCanceled {
		t.Errorf("merge result %+v", res)
	}
	if want := []string{"title, as an alias", "blocks " + waiter}; !equal(res.Moved, want) {
		t.Errorf("moved %q, want %q", res.Moved, want)
	}
	wantLeft := []string{
		"blocks " + survivor + " (that is the surviving task itself)",
		"blocks " + shared + " (" + survivor + " blocks it already)",
		"blocks " + cycle + " (moving it would make " + cycle + " wait on itself)",
	}
	if !equal(res.Left, wantLeft) {
		t.Errorf("left %q,\n want %q", res.Left, wantLeft)
	}
	if !equal(res.Orphans, []string{child}) {
		t.Errorf("orphans %v, want %v: children are not moved", res.Orphans, []string{child})
	}
	if got := w.one(`SELECT dup_of FROM task WHERE id = ?`, num(dup)); got != itoa(num(survivor)) {
		t.Errorf("dup_of = %q", got)
	}

	s := a.show(survivor)
	if !equal(s.Task.Aliases, []string{"Login test fails randomly"}) {
		t.Errorf("survivor aliases %v", s.Task.Aliases)
	}
	// No tags are copied.
	if !equal(s.Task.Labels, []string{"ci"}) || !equal(s.Task.Keywords, []string{"auth"}) {
		t.Errorf("survivor tags changed: labels %v, keywords %v", s.Task.Labels, s.Task.Keywords)
	}
	if len(s.Notes) != 1 || !s.Notes[0].Auto || s.Notes[0].Kind != api.NoteProgress ||
		s.Notes[0].Body != "merged "+dup+": Login test fails randomly — Fails about 1 run in 10 on CI." {
		t.Errorf("survivor notes %+v", s.Notes)
	}
	if got := ids(s.Blocks); !equal(got, []string{waiter, shared}) {
		t.Errorf("survivor blocks %v, want %v", got, []string{waiter, shared})
	}
	// The alias is searchable, so the next paraphrase finds the survivor.
	if got := w.one(`SELECT tags FROM task_search WHERE rowid = ?`, num(survivor)); got != "auth Login test fails randomly ci" {
		t.Errorf("survivor search tags %q", got)
	}
	// The waiter now waits on the survivor only.
	if got := ids(a.show(waiter).BlockedBy); !equal(got, []string{survivor}) {
		t.Errorf("waiter is blocked by %v", got)
	}
	// The event records exactly what an undo needs.
	ev := w.one(`SELECT json_extract(data, '$.into'), json_extract(data, '$.alias'), json_extract(data, '$.moved'), json_extract(data, '$.left'), summary
	               FROM event WHERE task_id = ? AND op = 'merge'`, num(dup))
	want := itoa(num(survivor)) + "|Login test fails randomly|[" + itoa(num(waiter)) + "]|[" +
		itoa(num(survivor)) + "," + itoa(num(shared)) + "," + itoa(num(cycle)) + "]|merged into " + survivor + " by s1"
	if ev != want {
		t.Errorf("merge event\n got %q\nwant %q", ev, want)
	}
}

func TestRule7MergeTargets(t *testing.T) {
	w := newWorld(t)
	a := w.agent("s1")
	live, finished, canceled := a.file("live"), a.file("finished"), a.file("canceled")
	a.done(finished)
	a.cancel(canceled, "not needed")
	merged := a.file("already merged")
	a.merge(merged, live)

	t.Run("into itself", func(t *testing.T) {
		d := a.file("dup one")
		fails(a, api.OpCancel, api.CancelArgs{Task: d, DupOf: d}, api.CodeUsage)
	})
	t.Run("into a task that was merged away: the error names its survivor", func(t *testing.T) {
		d := a.file("dup two")
		e := fails(a, api.OpCancel, api.CancelArgs{Task: d, DupOf: merged}, api.CodeConflict)
		if !contains(e.Message, live) || !hasHint(e, "--dup-of "+live) {
			t.Errorf("message %q, hints %q; want the survivor %s named", e.Message, e.Hints, live)
		}
	})
	t.Run("into a canceled task", func(t *testing.T) {
		d := a.file("dup three")
		fails(a, api.OpCancel, api.CancelArgs{Task: d, DupOf: canceled}, api.CodeConflict)
	})
	t.Run("into a task that does not exist", func(t *testing.T) {
		d := a.file("dup four")
		fails(a, api.OpCancel, api.CancelArgs{Task: d, DupOf: "T-999"}, api.CodeNotFound)
	})
	t.Run("into a done task", func(t *testing.T) {
		d := a.file("dup five")
		if res := a.merge(d, finished); res.MergedInto != finished {
			t.Errorf("merge into a done task: %+v", res)
		}
	})
	t.Run("a repeated merge changes nothing", func(t *testing.T) {
		d := a.file("dup six")
		a.merge(d, live)
		res := a.merge(d, live)
		if !res.Already || res.MergedInto != live {
			t.Errorf("second merge: %+v", res)
		}
		if n := w.count(`SELECT count(*) FROM note WHERE task_id = ? AND body LIKE 'merged ' || ? || ':%'`, num(live), d); n != 1 {
			t.Errorf("%d merge notes on the survivor after a repeat", n)
		}
	})
}

// reopen on a canceled task undoes the cancel or the merge.
func TestRule7Undo(t *testing.T) {
	t.Run("of a cancel", func(t *testing.T) {
		w := newWorld(t)
		a := w.agent("s1")
		goal := a.file("goal")
		task := a.file("task", withParent(goal))
		a.claim(task)
		q := a.ask(task, "Keep it?").Question.ID
		a.cancel(task, "not needed")
		w.agent("checker").done(goal) // the goal closes while its only child is canceled

		res := a.reopen(task, "")
		if res.Undid != "cancel" || res.Already || len(res.Restored) != 0 {
			t.Errorf("undo result %+v", res)
		}
		// Open and unclaimed, whatever it was before; its question is back; the done
		// ancestor is live again.
		if got := w.one(`SELECT status, claim_session IS NULL, closed_at IS NULL, closed_by IS NULL FROM task WHERE id = ?`, num(task)); got != "open|1|1|1" {
			t.Errorf("task after the undo: %q", got)
		}
		if !equal(res.Reopened, []string{goal}) {
			t.Errorf("reopened ancestors %v, want [%s]", res.Reopened, goal)
		}
		if res.Task.State != api.StateWaiting {
			t.Errorf("state %q: the question %s should hold the task again", res.Task.State, q)
		}
		if got := w.events(task); got[len(got)-1] != "undo" {
			t.Errorf("events %v, want undo last", got)
		}
		// An undo is not a bounce.
		if got := a.show(task).Task.Bounces; got != 0 {
			t.Errorf("the undo counted as %d bounces", got)
		}
		// Retrying the undo changes nothing.
		if again := a.reopen(task, ""); !again.Already {
			t.Errorf("second undo: %+v", again)
		}
	})
	t.Run("of a merge whose survivor lost a moved link since", func(t *testing.T) {
		w := newWorld(t)
		a := w.agent("s1")
		survivor, dup := a.file("survivor"), a.file("duplicate")
		w1, w2 := a.file("waiter one", blockedBy(dup)), a.file("waiter two", blockedBy(dup))
		a.merge(dup, survivor)
		a.update(api.UpdateArgs{Task: survivor, DropBlocks: []string{w2}}) // someone removed one link meanwhile

		res := a.reopen(dup, "they are different after all")
		if res.Undid != "merge" || !equal(res.Restored, []string{"blocks " + w1}) {
			t.Errorf("undo result: undid %q, restored %v; want only the link the survivor still had", res.Undid, res.Restored)
		}
		if got := ids(a.show(dup).Blocks); !equal(got, []string{w1}) {
			t.Errorf("duplicate blocks %v after the undo", got)
		}
		s := a.show(survivor)
		if len(s.Blocks) != 0 || len(s.Task.Aliases) != 0 {
			t.Errorf("survivor after the undo: blocks %v, aliases %v", ids(s.Blocks), s.Task.Aliases)
		}
		if len(s.Notes) != 2 || !s.Notes[0].Auto || !contains(s.Notes[0].Body, "merge of "+dup+" undone") {
			t.Errorf("survivor notes %+v, want a note that the merge was undone", s.Notes)
		}
	})
	t.Run("of a merge whose link can no longer go back", func(t *testing.T) {
		w := newWorld(t)
		a := w.agent("s1")
		survivor, dup := a.file("survivor"), a.file("duplicate")
		waiter := a.file("waiter", blockedBy(dup))
		a.merge(dup, survivor)
		// Since the merge, the duplicate has come to wait on the waiter.
		a.update(api.UpdateArgs{Task: dup, AddBlockedBy: []string{waiter}})
		e := fails(a, api.OpReopen, api.ReopenArgs{Task: dup}, api.CodeConflict)
		if hintIndex(e, "update "+survivor+" --no-blocks "+waiter) != 0 {
			t.Errorf("hints %q, want the command that drops the link first", e.Hints)
		}
		if got := w.one(`SELECT status FROM task WHERE id = ?`, num(dup)); got != "canceled" {
			t.Errorf("a refused undo left the task %q", got)
		}
	})
}
