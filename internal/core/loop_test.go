package core

import (
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
)

// DESIGN section 3, the "waits on" graph: a parent waits on its children, a task waits
// on its blockers, and no write may close a loop in that graph: add, update, merge and
// undo all refuse (or skip, for a merge's moved links) a parent or blocks link that
// would make a task wait on itself, directly or through any mix of the two kinds of
// edge.

// loopWorld files a small graph used by every case:
//
//	goal ── child ── grandchild        (parent links: goal waits on child waits on grandchild)
//	first ──blocks──▶ second ──blocks──▶ third     (third waits on second waits on first)
//	loose                               (no links)
func loopWorld(t *testing.T) (*world, *actor, map[string]string) {
	w := newWorld(t)
	a := w.agent("s1")
	id := map[string]string{}
	id["goal"] = a.file("goal")
	id["child"] = a.file("child", withParent(id["goal"]))
	id["grandchild"] = a.file("grandchild", withParent(id["child"]))
	id["first"] = a.file("first")
	id["second"] = a.file("second", blockedBy(id["first"]))
	id["third"] = a.file("third", blockedBy(id["second"]))
	id["loose"] = a.file("loose")
	return w, a, id
}

func TestLoopRuleOnUpdate(t *testing.T) {
	cases := []struct {
		name string
		args func(id map[string]string) api.UpdateArgs
		loop bool
	}{
		{"a task as its own parent", func(id map[string]string) api.UpdateArgs {
			return api.UpdateArgs{Task: id["loose"], Parent: ptr(id["loose"])}
		}, true},
		{"a task blocking itself", func(id map[string]string) api.UpdateArgs {
			return api.UpdateArgs{Task: id["loose"], AddBlocks: []string{id["loose"]}}
		}, true},
		{"a child as the parent of its parent", func(id map[string]string) api.UpdateArgs {
			return api.UpdateArgs{Task: id["goal"], Parent: ptr(id["child"])}
		}, true},
		{"a grandchild as the parent of its grandparent", func(id map[string]string) api.UpdateArgs {
			return api.UpdateArgs{Task: id["goal"], Parent: ptr(id["grandchild"])}
		}, true},
		{"blocks in a ring", func(id map[string]string) api.UpdateArgs {
			return api.UpdateArgs{Task: id["third"], AddBlocks: []string{id["first"]}}
		}, true},
		{"blocked-by in a ring", func(id map[string]string) api.UpdateArgs {
			return api.UpdateArgs{Task: id["first"], AddBlockedBy: []string{id["third"]}}
		}, true},
		// The review's case: a child blocked by its own ancestor passes a check of the
		// parent chain and a check of the blocks graph taken separately, and deadlocks:
		// the goal waits on the child, the child on the goal.
		{"a child blocked by its parent", func(id map[string]string) api.UpdateArgs {
			return api.UpdateArgs{Task: id["child"], AddBlockedBy: []string{id["goal"]}}
		}, true},
		{"a grandchild blocked by its grandparent", func(id map[string]string) api.UpdateArgs {
			return api.UpdateArgs{Task: id["grandchild"], AddBlockedBy: []string{id["goal"]}}
		}, true},
		{"a goal blocking its descendant, stated from the goal", func(id map[string]string) api.UpdateArgs {
			return api.UpdateArgs{Task: id["goal"], AddBlocks: []string{id["grandchild"]}}
		}, true},
		{"a mix: a blocker becomes a child of the task at the end of its chain", func(id map[string]string) api.UpdateArgs {
			// third already waits on first through second; as first's parent it waits
			// on first once more. Both edges point the same way.
			return api.UpdateArgs{Task: id["first"], Parent: ptr(id["third"])}
		}, false},
		{"a mix: a blocked task becomes a child of its own blocker", func(id map[string]string) api.UpdateArgs {
			// second waits on first; as first's child, first would wait on second.
			return api.UpdateArgs{Task: id["second"], Parent: ptr(id["first"])}
		}, true},
		{"a mix: through a parent and then a blocker", func(id map[string]string) api.UpdateArgs {
			// goal waits on child; with these two links child waits on first and first
			// waits on goal: goal -> child -> first -> goal.
			return api.UpdateArgs{Task: id["first"], AddBlockedBy: []string{id["goal"]}, AddBlocks: []string{id["child"]}}
		}, true},
		{"a child may block its parent: both edges point the same way", func(id map[string]string) api.UpdateArgs {
			return api.UpdateArgs{Task: id["child"], AddBlocks: []string{id["goal"]}}
		}, false},
		{"an unrelated link", func(id map[string]string) api.UpdateArgs {
			return api.UpdateArgs{Task: id["loose"], AddBlocks: []string{id["goal"]}, AddBlockedBy: []string{id["third"]}}
		}, false},
		{"moving a subtree elsewhere", func(id map[string]string) api.UpdateArgs {
			return api.UpdateArgs{Task: id["child"], Parent: ptr(id["loose"])}
		}, false},
		{"related links have no direction and never loop", func(id map[string]string) api.UpdateArgs {
			return api.UpdateArgs{Task: id["goal"], AddRelated: []string{id["grandchild"], id["child"]}}
		}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w, a, id := loopWorld(t)
			before := w.snapshot()
			args := c.args(id)
			if !c.loop {
				a.update(args)
				assertNoLoop(t, w)
				return
			}
			_, err := call[api.UpdateResult](a, api.OpUpdate, args)
			if err == nil {
				t.Fatalf("the update was accepted")
			}
			if err.Code != api.CodeConflict && err.Code != api.CodeUsage {
				t.Errorf("refused with %s, want conflict (or usage for a task linked to itself)", err.Code)
			}
			// Refused whole: an update that asks for several things does none of them.
			if after := w.snapshot(); after != before {
				t.Errorf("a refused update changed the store:\n%s", diffLines(before, after))
			}
		})
	}
}

func TestLoopRuleOnAdd(t *testing.T) {
	cases := []struct {
		name string
		args func(id map[string]string) api.AddArgs
		loop bool
	}{
		{"blocked by a task it blocks", func(id map[string]string) api.AddArgs {
			return api.AddArgs{Blocks: []string{id["loose"]}, BlockedBy: []string{id["loose"]}}
		}, true},
		{"blocked by its own parent", func(id map[string]string) api.AddArgs {
			return api.AddArgs{Parent: id["goal"], BlockedBy: []string{id["goal"]}}
		}, true},
		{"blocked by an ancestor of its parent", func(id map[string]string) api.AddArgs {
			return api.AddArgs{Parent: id["grandchild"], BlockedBy: []string{id["goal"]}}
		}, true},
		{"between a blocker and what it blocks, the wrong way round", func(id map[string]string) api.AddArgs {
			// third waits on first already; the new task would block first and wait on third.
			return api.AddArgs{Blocks: []string{id["first"]}, BlockedBy: []string{id["third"]}}
		}, true},
		{"a child that blocks the head of a chain and waits on its tail", func(id map[string]string) api.AddArgs {
			// new -> third -> second -> first -> new.
			return api.AddArgs{Parent: id["goal"], BlockedBy: []string{id["third"]}, Blocks: []string{id["first"]}}
		}, true},
		{"between a blocker and what it blocks, the right way round", func(id map[string]string) api.AddArgs {
			return api.AddArgs{Blocks: []string{id["third"]}, BlockedBy: []string{id["first"]}}
		}, false},
		{"a child that blocks its parent", func(id map[string]string) api.AddArgs {
			return api.AddArgs{Parent: id["goal"], Blocks: []string{id["goal"]}}
		}, false},
		{"a child blocked by a sibling", func(id map[string]string) api.AddArgs {
			return api.AddArgs{Parent: id["goal"], BlockedBy: []string{id["child"]}}
		}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w, a, id := loopWorld(t)
			before := w.snapshot()
			args := c.args(id)
			args.Title, args.DoneWhen = "the new task", []string{"x"}
			if !c.loop {
				a.add(args)
				assertNoLoop(t, w)
				return
			}
			fails(a, api.OpAdd, args, api.CodeConflict)
			if after := w.snapshot(); after != before {
				t.Errorf("a refused add changed the store:\n%s", diffLines(before, after))
			}
			// The id the refused add would have taken is not burnt either.
			if next := a.file("after the refusal"); num(next) != 8 {
				t.Errorf("the next task got id %s, want T-8", next)
			}
		})
	}
}

// A merge does not refuse: a link whose move would close a loop stays on the duplicate
// and is reported.
func TestLoopRuleOnMerge(t *testing.T) {
	cases := []struct {
		name  string
		build func(a *actor) (dup, survivor string, moved, left []string)
	}{
		{"the survivor waits on the task the duplicate blocks", func(a *actor) (string, string, []string, []string) {
			x := a.file("x")
			survivor := a.file("survivor", blockedBy(x))
			dup := a.file("dup", blocking(x))
			return dup, survivor, nil, []string{x}
		}},
		{"the survivor is a child of the task the duplicate blocks", func(a *actor) (string, string, []string, []string) {
			x := a.file("x")
			survivor := a.file("survivor", withParent(x)) // x waits on survivor already; survivor blocking x is fine
			dup := a.file("dup", blocking(x))
			return dup, survivor, []string{x}, nil
		}},
		{"the survivor is the parent of the task the duplicate blocks", func(a *actor) (string, string, []string, []string) {
			survivor := a.file("survivor")
			x := a.file("x", withParent(survivor)) // survivor waits on x; x must not wait on survivor
			dup := a.file("dup", blocking(x))
			return dup, survivor, nil, []string{x}
		}},
		{"the survivor is a descendant of the duplicate", func(a *actor) (string, string, []string, []string) {
			// The review's case: nothing is reparented, so no task becomes its own parent.
			dup := a.file("dup")
			survivor := a.file("survivor", withParent(dup))
			x := a.file("x", blockedBy(dup))
			return dup, survivor, []string{x}, nil
		}},
		{"the duplicate blocks the survivor through a chain", func(a *actor) (string, string, []string, []string) {
			dup := a.file("dup")
			mid := a.file("mid", blockedBy(dup))
			survivor := a.file("survivor", blockedBy(mid)) // survivor waits on mid; mid must not wait on survivor
			return dup, survivor, nil, []string{mid}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			a := w.agent("s1")
			dup, survivor, moved, left := c.build(a)
			res := a.merge(dup, survivor)
			var gotMoved, gotLeft []string
			for _, r := range w.rows(`SELECT 'T-' || value FROM event, json_each(json_extract(data, '$.moved')) WHERE task_id = ? AND op = 'merge'`, num(dup)) {
				gotMoved = append(gotMoved, r)
			}
			for _, r := range w.rows(`SELECT 'T-' || value FROM event, json_each(json_extract(data, '$.left')) WHERE task_id = ? AND op = 'merge'`, num(dup)) {
				gotLeft = append(gotLeft, r)
			}
			if !equal(gotMoved, moved) || !equal(gotLeft, left) {
				t.Errorf("moved %v, left %v; want moved %v, left %v (result: %+v)", gotMoved, gotLeft, moved, left, res)
			}
			if len(res.Left) != len(left) {
				t.Errorf("result reports %d links left behind, want %d", len(res.Left), len(left))
			}
			assertNoLoop(t, w)
			// And the undo puts everything back without a loop either.
			a.reopen(dup, "")
			assertNoLoop(t, w)
		})
	}
}

// An undo moves the merged task's links back. It refuses when a link has since become
// impossible to put back, and names the command that takes the link out of the way.
func TestLoopRuleOnUndo(t *testing.T) {
	cases := []struct {
		name string
		// since changes the graph between the merge and the undo. child is a task filed
		// under the duplicate before the merge.
		since func(a *actor, dup, survivor, waiter, child string)
		loop  bool
	}{
		{"nothing changed", func(a *actor, dup, survivor, waiter, child string) {}, false},
		{"the duplicate came to wait on the task it used to block", func(a *actor, dup, survivor, waiter, child string) {
			a.update(api.UpdateArgs{Task: dup, AddBlockedBy: []string{waiter}})
		}, true},
		{"the duplicate's child came to wait on the task the duplicate used to block", func(a *actor, dup, survivor, waiter, child string) {
			// The duplicate waits on its child, and the child now waits on the waiter.
			a.update(api.UpdateArgs{Task: child, AddBlockedBy: []string{waiter}})
		}, true},
		{"the duplicate moved under a task that the waiter blocks", func(a *actor, dup, survivor, waiter, child string) {
			// That task waits on the waiter and on the duplicate; the waiter waiting on
			// the duplicate again closes no loop.
			mid := a.file("mid", blockedBy(waiter))
			a.update(api.UpdateArgs{Task: dup, Parent: ptr(mid)})
		}, false},
		{"the survivor no longer has the link, so nothing is moved back", func(a *actor, dup, survivor, waiter, child string) {
			a.update(api.UpdateArgs{Task: survivor, DropBlocks: []string{waiter}})
			a.update(api.UpdateArgs{Task: dup, AddBlockedBy: []string{waiter}})
		}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			a := w.agent("s1")
			survivor, dup := a.file("survivor"), a.file("duplicate")
			waiter := a.file("waiter", blockedBy(dup))
			child := a.file("child of the duplicate", withParent(dup))
			a.merge(dup, survivor)
			c.since(a, dup, survivor, waiter, child)
			before := w.snapshot()
			if !c.loop {
				a.reopen(dup, "")
				assertNoLoop(t, w)
				return
			}
			e := fails(a, api.OpReopen, api.ReopenArgs{Task: dup}, api.CodeConflict)
			if hintIndex(e, "update "+survivor+" --no-blocks "+waiter) != 0 {
				t.Errorf("hints %q", e.Hints)
			}
			if after := w.snapshot(); after != before {
				t.Errorf("a refused undo changed the store:\n%s", diffLines(before, after))
			}
			// Following the hint makes the undo possible, and it leaves no loop.
			a.update(api.UpdateArgs{Task: survivor, DropBlocks: []string{waiter}})
			a.reopen(dup, "")
			assertNoLoop(t, w)
		})
	}
}

// assertNoLoop checks, by brute force over the stored graph, that no task waits on itself.
func assertNoLoop(t *testing.T, w *world) {
	t.Helper()
	waitsOn := map[string][]string{}
	for _, r := range w.rows(`SELECT parent_id || '>' || id FROM task WHERE parent_id IS NOT NULL
	                          UNION ALL SELECT dst || '>' || src FROM link WHERE kind = 'blocks'`) {
		var from, to string
		for i := range r {
			if r[i] == '>' {
				from, to = r[:i], r[i+1:]
			}
		}
		waitsOn[from] = append(waitsOn[from], to)
	}
	const (
		white = iota
		grey
		black
	)
	colour := map[string]int{}
	var visit func(n string) bool
	visit = func(n string) bool {
		colour[n] = grey
		for _, m := range waitsOn[n] {
			if colour[m] == grey || (colour[m] == white && visit(m)) {
				return true
			}
		}
		colour[n] = black
		return false
	}
	for n := range waitsOn {
		if colour[n] == white && visit(n) {
			t.Fatalf("the stored graph has a loop through task %s: %v", n, waitsOn)
		}
	}
}

func ptr[T any](v T) *T { return &v }
