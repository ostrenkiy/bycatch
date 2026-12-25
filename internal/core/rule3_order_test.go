package core

import (
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
)

// Rule 3: claim --next orders by effective priority, then age, then id. A task inherits
// the most urgent priority among the live tasks that wait on it: its ancestors and the
// tasks it blocks, transitively and in any mix.

// build is a compact way to state a backlog in a table: each line files one task.
type spec struct {
	name      string
	priority  int
	parent    string
	blockedBy []string
	blocks    []string
	age       time.Duration // how long before the next task this one was filed
	noDone    bool
}

func buildBacklog(w *world, a *actor, specs []spec) map[string]string {
	ids := map[string]string{}
	for _, s := range specs {
		args := api.AddArgs{Title: s.name, Priority: &s.priority}
		if !s.noDone {
			args.DoneWhen = []string{s.name + " works"}
		}
		if s.parent != "" {
			args.Parent = ids[s.parent]
		}
		for _, b := range s.blockedBy {
			args.BlockedBy = append(args.BlockedBy, ids[b])
		}
		for _, b := range s.blocks {
			args.Blocks = append(args.Blocks, ids[b])
		}
		ids[s.name] = a.add(args).Created.ID
		w.advance(s.age)
	}
	return ids
}

func TestRule3Order(t *testing.T) {
	cases := []struct {
		name  string
		specs []spec
		close []string       // tasks closed after filing, to show that only live waiters count
		want  []string       // the ready queue, in hand-out order
		eff   map[string]int // effective priorities to check
	}{
		{
			name: "priority, then age",
			specs: []spec{
				{name: "p2 old", priority: 2, age: time.Hour},
				{name: "p0", priority: 0, age: time.Hour},
				{name: "p2 new", priority: 2, age: time.Hour},
				{name: "p1", priority: 1, age: time.Hour},
				{name: "p3", priority: 3},
			},
			want: []string{"p0", "p1", "p2 old", "p2 new", "p3"},
		},
		{
			name: "filed in the same second: the lower id first",
			specs: []spec{
				{name: "first", priority: 2},
				{name: "second", priority: 2},
				{name: "third", priority: 2},
			},
			want: []string{"first", "second", "third"},
		},
		{
			name: "a minor blocker inherits the urgency of what it blocks (scenario 5)",
			specs: []spec{
				{name: "ordinary", priority: 1, age: time.Hour},
				{name: "urgent", priority: 0, age: time.Hour},
				{name: "minor blocker", priority: 3, blocks: []string{"urgent"}},
			},
			want: []string{"minor blocker", "ordinary"},
			eff:  map[string]int{"minor blocker": 0, "urgent": 0, "ordinary": 1},
		},
		{
			name: "a child inherits from its parent and its grandparent",
			specs: []spec{
				{name: "ordinary", priority: 1, age: time.Hour},
				{name: "urgent goal", priority: 0, age: time.Hour},
				{name: "sub-goal", priority: 2, parent: "urgent goal", age: time.Hour},
				{name: "leaf", priority: 3, parent: "sub-goal"},
			},
			want: []string{"leaf", "ordinary"},
			eff:  map[string]int{"leaf": 0, "sub-goal": 0},
		},
		{
			name: "urgency passes through a mix: the blocker of a child of an urgent goal",
			specs: []spec{
				{name: "ordinary", priority: 1, age: time.Hour},
				{name: "urgent goal", priority: 0, age: time.Hour},
				{name: "child", priority: 2, parent: "urgent goal", age: time.Hour},
				{name: "blocker of the child", priority: 3, blocks: []string{"child"}, age: time.Hour},
				{name: "blocker of the blocker", priority: 3, blocks: []string{"blocker of the child"}},
			},
			want: []string{"blocker of the blocker", "ordinary"},
			eff:  map[string]int{"blocker of the blocker": 0, "blocker of the child": 0, "child": 0},
		},
		{
			name: "inheritance never makes a task less urgent",
			specs: []spec{
				{name: "relaxed goal", priority: 3, age: time.Hour},
				{name: "urgent child", priority: 0, parent: "relaxed goal", age: time.Hour},
				{name: "ordinary", priority: 1},
			},
			want: []string{"urgent child", "ordinary"},
			eff:  map[string]int{"urgent child": 0, "relaxed goal": 3},
		},
		{
			name: "a closed waiter passes nothing on",
			specs: []spec{
				{name: "ordinary", priority: 1, age: time.Hour},
				{name: "was urgent", priority: 0, age: time.Hour},
				{name: "its blocker", priority: 3, blocks: []string{"was urgent"}},
			},
			close: []string{"was urgent"},
			want:  []string{"ordinary", "its blocker"},
			eff:   map[string]int{"its blocker": 3},
		},
		{
			name: "among equals by inheritance, the older task first",
			specs: []spec{
				{name: "blocker a", priority: 3, age: time.Hour},
				{name: "blocker b", priority: 2, age: time.Hour},
				{name: "urgent", priority: 0, blockedBy: []string{"blocker a", "blocker b"}},
			},
			want: []string{"blocker a", "blocker b"},
			eff:  map[string]int{"blocker a": 0, "blocker b": 0},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			a := w.agent("filer")
			id := buildBacklog(w, a, c.specs)
			for _, name := range c.close {
				ok[api.CancelResult](a, api.OpCancel, api.CancelArgs{Task: id[name], Reason: "no longer needed"})
			}
			var want []string
			for _, name := range c.want {
				want = append(want, id[name])
			}

			// The listing, the view that defines the order, and claim --next agree.
			if got := a.readyIDs(); !equal(got, want) {
				t.Errorf("ready lists %v, want %v", got, want)
			}
			var view []string
			for _, r := range w.rows(`SELECT ref FROM ready`) {
				view = append(view, r)
			}
			if !equal(view, want) {
				t.Errorf("the ready view lists %v, want %v", view, want)
			}
			sums := map[string]api.TaskSummary{}
			for _, s := range a.ready().Tasks {
				sums[s.ID] = s
			}
			for name, eff := range c.eff {
				got := a.show(id[name]).Task
				if got.EffectivePriority != eff {
					t.Errorf("%s: effective priority %d, want %d", name, got.EffectivePriority, eff)
				}
				if s, in := sums[id[name]]; in && s.EffectivePriority != eff {
					t.Errorf("%s: ready lists effective priority %d, want %d", name, s.EffectivePriority, eff)
				}
			}
			var handed []string
			claimer := w.agent("claimer")
			for range want {
				handed = append(handed, claimer.nextID())
			}
			if !equal(handed, want) {
				t.Errorf("claim --next handed out %v, want %v", handed, want)
			}
		})
	}
}

// Scenario 5: a low-priority task blocks an urgent one. claim --next hands out the
// blocker first, and closing it makes the urgent task ready with no manual step.
func TestRule3BlockerFirstThenTheUrgentTask(t *testing.T) {
	w := newWorld(t)
	a := w.agent("s1")
	urgent := a.file("urgent", withPriority(0))
	w.advance(time.Hour)
	routine := a.file("routine", withPriority(1))
	w.advance(time.Hour)
	blocker := a.file("minor blocker", withPriority(3), blocking(urgent))

	listed := a.ready().Tasks
	if len(listed) != 2 || listed[0].ID != blocker || listed[0].Priority != 3 || listed[0].EffectivePriority != 0 {
		t.Fatalf("ready = %+v, want the blocker first with priority 3 raised to 0", listed)
	}
	// A queue row says what closing it moves.
	if !equal(listed[0].Unblocks, []string{urgent}) || len(listed[1].Unblocks) != 0 {
		t.Errorf("unblocks: %v and %v, want [%s] and none", listed[0].Unblocks, listed[1].Unblocks, urgent)
	}
	if got := a.nextID(); got != blocker {
		t.Fatalf("claim --next handed out %s, want the blocker %s", got, blocker)
	}
	res := a.done(blocker)
	if got := ids(res.NowReady); !equal(got, []string{urgent}) {
		t.Errorf("done reports now ready %v, want [%s]", got, urgent)
	}
	if got := a.nextID(); got != urgent {
		t.Errorf("next claim got %s, want the urgent task %s", got, urgent)
	}
	if got := a.readyIDs(); !equal(got, []string{routine}) {
		t.Errorf("queue is %v, want [%s]", got, routine)
	}
}

// claim --next hands out the first ready task that passes two filters, and reports what
// it passed over with the reason. A named claim still works for a task --next skips.
func TestRule3NextSkipsWhatTheSessionGaveUp(t *testing.T) {
	cases := []struct {
		name   string
		giveUp func(a *actor, task string)
		skip   bool
	}{
		{"its own handoff", func(a *actor, task string) { a.handoff(task, "stopping here") }, true},
		{"its own plain release", func(a *actor, task string) { a.release(task) }, true},
		{"its own session end", func(a *actor, task string) { a.endSession() }, false},
		{"its claim expiring", func(a *actor, task string) { a.w.advance(DefaultClaimTTL + time.Second) }, false},
		{"a person freeing its claim", func(a *actor, task string) { a.w.person("maria").release(task) }, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			a := w.agent("s1")
			first := a.file("first", withPriority(0))
			second := a.file("second", withPriority(2))
			a.claim(first)
			c.giveUp(a, first)

			res := a.next()
			if c.skip {
				if !res.Claimed || res.Brief.Task.ID != second {
					t.Fatalf("claim --next handed out %+v, want %s", res.Brief, second)
				}
				if len(res.Skipped) != 1 || res.Skipped[0].ID != first || res.Skipped[0].Reason != skipReleased {
					t.Errorf("skipped = %+v, want %s: %q", res.Skipped, first, skipReleased)
				}
				// The session may still take it by name; another session gets it from the queue.
				if got := w.agent("s2").nextID(); got != first {
					t.Errorf("another session's claim --next got %q, want %s", got, first)
				}
				w.agent("s2").release(first)
				if got := a.claim(first); !got.Claimed {
					t.Errorf("claim by name of a task --next skipped: %+v", got)
				}
				return
			}
			if !res.Claimed || res.Brief.Task.ID != first || len(res.Skipped) != 0 {
				t.Errorf("claim --next: claimed %v, skipped %+v; want %s handed back", res.Claimed, res.Skipped, first)
			}
		})
	}
	t.Run("only the latest bounce counts", func(t *testing.T) {
		w := newWorld(t)
		a, b := w.agent("s1"), w.agent("s2")
		task := a.file("only task")
		a.claim(task)
		a.handoff(task, "stopping")
		b.claim(task)
		b.endSession() // the latest bounce is now someone else's
		if got := a.nextID(); got != task {
			t.Errorf("claim --next got %q, want %s back once another session bounced it", got, task)
		}
	})
	t.Run("nothing but skipped tasks", func(t *testing.T) {
		w := newWorld(t)
		a := w.agent("s1")
		task := a.file("only task")
		a.claim(task)
		a.release(task)
		res := a.next()
		if res.Claimed || len(res.Skipped) != 1 || res.Queue == nil || res.Queue.Ready != 1 {
			t.Errorf("claim --next: %+v, queue %+v; want nothing claimed, one skipped, one ready", res, res.Queue)
		}
	})
}

// With nothing to hand out, claim --next is not an error: it says where the live work
// is and which tasks other sessions hold, most urgent first.
func TestRule3NextWithNothingToHandOut(t *testing.T) {
	w := newWorld(t)
	a := w.agent("s1")
	res := a.next()
	if res.Claimed || res.Brief != nil || res.Queue == nil || *res.Queue != (api.QueueCounts{}) || len(res.Held) != 0 {
		t.Fatalf("on an empty store: %+v", res)
	}

	blocker := a.file("blocker", withPriority(3))
	a.file("blocked", blockedBy(blocker))
	a.file("vague", withoutCriteria())
	goal := a.file("goal")
	child := a.file("child", withParent(goal), withPriority(1))
	parked := a.file("parked")
	a.ask(parked, "Which way?")
	urgent := a.file("urgent", withPriority(0))
	extra := a.file("extra", withPriority(2))
	others := w.agent("s2")
	for _, id := range []string{blocker, child, urgent, extra} {
		others.claim(id)
	}

	res = a.next()
	if res.Claimed {
		t.Fatalf("claimed %s with nothing ready", res.Brief.Task.ID)
	}
	want := api.QueueCounts{Active: 4, Blocked: 1, Waiting: 1, Goals: 1, NoCriteria: 1}
	if *res.Queue != want {
		t.Errorf("queue = %+v, want %+v", *res.Queue, want)
	}
	// Up to three, most urgent first, by effective priority: p0, then the p1 child, then
	// the p3 blocker, which inherits p2 from the task it blocks and is older than the
	// plain p2 task.
	if got := ids(res.Held); !equal(got, []string{urgent, child, blocker}) {
		t.Errorf("held = %v, want %v", got, []string{urgent, child, blocker})
	}
	for _, h := range res.Held {
		if h.Claim == nil || h.Claim.Session != "s2" || h.Claim.Yours {
			t.Errorf("held task %s has claim %+v", h.ID, h.Claim)
		}
	}
	// The session's own claims are listed apart, not under what others hold.
	mine := others.next()
	if mine.Claimed || len(mine.Held) != 0 || len(mine.AlsoHeld) != 4 {
		t.Errorf("holder's own claim --next: held %v, also held %v", ids(mine.Held), ids(mine.AlsoHeld))
	}
}

// claim --next is not repeat-safe on purpose: subagents share a session id and each
// needs its own task. The result shows what else the session holds.
func TestRule3NextTwiceTakesTwoTasks(t *testing.T) {
	w := newWorld(t)
	a := w.agent("shared")
	first, second := a.file("first"), a.file("second")
	one := a.next()
	two := a.next()
	if one.Brief.Task.ID != first || two.Brief.Task.ID != second {
		t.Fatalf("two claims handed out %s and %s", one.Brief.Task.ID, two.Brief.Task.ID)
	}
	if len(one.AlsoHeld) != 0 || !equal(ids(two.AlsoHeld), []string{first}) {
		t.Errorf("also held: %v then %v", ids(one.AlsoHeld), ids(two.AlsoHeld))
	}
}

// A label filter keeps the hand-out order: the outermost query states it, because a
// view's own order does not survive a join.
func TestRule3LabelFilterKeepsOrder(t *testing.T) {
	w := newWorld(t)
	a := w.agent("s1")
	// Filed so that id order, age order and priority order all differ.
	low := a.file("low", withPriority(3), withLabels("area-8"))
	w.advance(time.Hour)
	a.file("other label", withPriority(0), withLabels("area-9"))
	w.advance(time.Hour)
	mid := a.file("mid", withPriority(2), withLabels("area-8", "area-9"))
	w.advance(time.Hour)
	top := a.file("top", withPriority(0), withLabels("area-8"))
	w.advance(time.Hour)
	blocked := a.file("urgent but blocked", withPriority(0), withLabels("area-8"))
	boosted := a.file("blocker", withPriority(3), withLabels("area-8"), blocking(blocked))
	a.file("unlabelled", withPriority(0))

	// top (p0, older) comes before the blocker boosted to p0 (newer).
	want := []string{top, boosted, mid, low}
	res := ok[api.ReadyResult](a, api.OpReady, api.ReadyArgs{Labels: []string{"area-8"}})
	if got := ids(res.Tasks); !equal(got, want) {
		t.Errorf("ready --label lists %v, want %v", got, want)
	}
	if res.Total != len(want) || res.Queue.Ready != 6 {
		t.Errorf("total %d and queue.ready %d, want %d matching of 6 ready", res.Total, res.Queue.Ready, len(want))
	}
	// Any of several labels.
	both := ok[api.ReadyResult](a, api.OpReady, api.ReadyArgs{Labels: []string{"area-9", "no-such"}})
	if both.Total != 2 {
		t.Errorf("ready with two labels: total %d, want 2", both.Total)
	}
	var handed []string
	for range want {
		res := ok[api.ClaimResult](a, api.OpClaim, api.ClaimArgs{Next: true, Labels: []string{"area-8"}})
		handed = append(handed, res.Brief.Task.ID)
	}
	if !equal(handed, want) {
		t.Errorf("claim --next --label handed out %v, want %v", handed, want)
	}
	none := ok[api.ClaimResult](a, api.OpClaim, api.ClaimArgs{Next: true, Labels: []string{"area-8"}})
	if none.Claimed || none.Queue == nil || none.Queue.Ready != 2 {
		t.Errorf("after the labelled tasks are gone: claimed %v, queue %+v", none.Claimed, none.Queue)
	}
	fails(a, api.OpClaim, api.ClaimArgs{Task: low, Labels: []string{"area-8"}}, api.CodeUsage)
}

// ready honours its limit and reports the total and the counts from the same pass.
func TestReadyLimitTotalAndCounts(t *testing.T) {
	w := newWorld(t)
	a := w.agent("s1")
	for i := 0; i < 14; i++ {
		a.file("task " + itoa(int64(i)))
	}
	a.file("vague", withoutCriteria())
	w.agent("s2").next()

	res := ok[api.ReadyResult](a, api.OpReady, api.ReadyArgs{})
	if len(res.Tasks) != 10 || res.Total != 13 {
		t.Errorf("default: %d rows of %d, want 10 of 13", len(res.Tasks), res.Total)
	}
	if want := (api.QueueCounts{Ready: 13, Active: 1, NoCriteria: 1}); res.Queue != want {
		t.Errorf("queue = %+v, want %+v", res.Queue, want)
	}
	res = ok[api.ReadyResult](a, api.OpReady, api.ReadyArgs{Limit: 3})
	if len(res.Tasks) != 3 || res.Total != 13 {
		t.Errorf("limit 3: %d rows of %d", len(res.Tasks), res.Total)
	}
	fails(a, api.OpReady, api.ReadyArgs{Limit: -1}, api.CodeUsage)

	empty := newWorld(t)
	res = ok[api.ReadyResult](empty.agent("s1"), api.OpReady, api.ReadyArgs{})
	if res.Tasks == nil || len(res.Tasks) != 0 || res.Total != 0 {
		t.Errorf("empty store: tasks %v (nil: %v), total %d; want an empty list", res.Tasks, res.Tasks == nil, res.Total)
	}
}
