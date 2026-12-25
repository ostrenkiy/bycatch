package core

import (
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
)

// Rule 4: closing a blocker frees its dependents; closing the last child makes the
// parent ready for its completion check. No write does this: state is derived, and
// `done` only reports what became ready.
func TestRule4Unblocking(t *testing.T) {
	cases := []struct {
		name     string
		specs    []spec
		close    string            // the task closed with done
		nowReady []string          // what done reports, in hand-out order
		states   map[string]string // states afterwards
	}{
		{
			name: "closing a blocker frees its dependent",
			specs: []spec{
				{name: "blocker", priority: 2},
				{name: "dependent", priority: 2, blockedBy: []string{"blocker"}},
			},
			close: "blocker", nowReady: []string{"dependent"},
			states: map[string]string{"dependent": api.StateReady},
		},
		{
			name: "one of two blockers closed frees nothing",
			specs: []spec{
				{name: "blocker a", priority: 2},
				{name: "blocker b", priority: 2},
				{name: "dependent", priority: 2, blockedBy: []string{"blocker a", "blocker b"}},
			},
			close:  "blocker a",
			states: map[string]string{"dependent": api.StateBlocked},
		},
		{
			name: "a chain frees one link at a time",
			specs: []spec{
				{name: "first", priority: 2},
				{name: "second", priority: 2, blockedBy: []string{"first"}},
				{name: "third", priority: 2, blockedBy: []string{"second"}},
			},
			close: "first", nowReady: []string{"second"},
			states: map[string]string{"second": api.StateReady, "third": api.StateBlocked},
		},
		{
			name: "closing the last child makes the parent ready",
			specs: []spec{
				{name: "goal", priority: 2},
				{name: "only child", priority: 2, parent: "goal"},
			},
			close: "only child", nowReady: []string{"goal"},
			states: map[string]string{"goal": api.StateReady},
		},
		{
			name: "a child closed while a sibling is open leaves the parent a goal",
			specs: []spec{
				{name: "goal", priority: 2},
				{name: "child a", priority: 2, parent: "goal"},
				{name: "child b", priority: 2, parent: "goal"},
			},
			close:  "child a",
			states: map[string]string{"goal": api.StateGoal},
		},
		{
			name: "a dependent that lacks criteria is freed but not ready",
			specs: []spec{
				{name: "blocker", priority: 2},
				{name: "vague dependent", priority: 2, blockedBy: []string{"blocker"}, noDone: true},
			},
			close:  "blocker",
			states: map[string]string{"vague dependent": api.StateNoCriteria},
		},
		{
			name: "at most three are reported, most urgent first",
			specs: []spec{
				{name: "blocker", priority: 2, age: time.Hour},
				{name: "p3", priority: 3, blockedBy: []string{"blocker"}, age: time.Hour},
				{name: "p2 old", priority: 2, blockedBy: []string{"blocker"}, age: time.Hour},
				{name: "p0", priority: 0, blockedBy: []string{"blocker"}, age: time.Hour},
				{name: "p2 new", priority: 2, blockedBy: []string{"blocker"}, age: time.Hour},
			},
			close: "blocker", nowReady: []string{"p0", "p2 old", "p2 new"},
			states: map[string]string{"p3": api.StateReady},
		},
		{
			name: "a task that is both child and blocker of its parent's dependent",
			specs: []spec{
				{name: "goal", priority: 2},
				{name: "after", priority: 2},
				{name: "child", priority: 2, parent: "goal", blocks: []string{"after"}},
			},
			close: "child", nowReady: []string{"goal", "after"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			a := w.agent("s1")
			id := buildBacklog(w, a, c.specs)
			// Closing by an independent session: the filer did none of the work.
			res := w.agent("closer").done(id[c.close])
			var want []string
			for _, name := range c.nowReady {
				want = append(want, id[name])
			}
			if got := ids(res.NowReady); !equal(got, want) {
				t.Errorf("now ready: %v, want %v", got, want)
			}
			for _, s := range res.NowReady {
				if s.State != api.StateReady {
					t.Errorf("%s is reported as now ready with state %q", s.ID, s.State)
				}
			}
			for name, state := range c.states {
				if got := a.state(id[name]); got != state {
					t.Errorf("%s: state %q, want %q", name, got, state)
				}
			}
			// Nothing was written to the freed tasks: only the closed task has new events.
			for name := range c.states {
				if got := w.events(id[name]); !equal(got, []string{"add"}) {
					t.Errorf("%s has events %v; unblocking is derived, not written", name, got)
				}
			}
		})
	}
}

// A canceled blocker frees its dependents as a done one does.
func TestRule4CanceledBlockerFrees(t *testing.T) {
	w := newWorld(t)
	a := w.agent("s1")
	blocker := a.file("blocker")
	dependent := a.file("dependent", blockedBy(blocker))
	a.cancel(blocker, "turned out not to be needed")
	if got := a.state(dependent); got != api.StateReady {
		t.Errorf("dependent of a canceled blocker: %q, want ready", got)
	}
	// Undoing the cancel blocks it again, with no write to the dependent either.
	a.reopen(blocker, "")
	if got := a.state(dependent); got != api.StateBlocked {
		t.Errorf("dependent after the cancel was undone: %q, want blocked", got)
	}
}
