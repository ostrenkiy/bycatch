package seed

import (
	"fmt"
	"sort"
	"strings"

	"github.com/ostrenkiy/bycatch/internal/api"
)

// The plan: which tasks exist, what they say, how they hang together, and the status
// each is meant to end in. Histories are written afterwards, from the newest task to the
// oldest, and may still turn a task that was meant to be closed into a live one when
// there was no time, or no way, for it to have been closed.
//
// Every "waits on" edge points from an older task to a newer one: a parent is older
// than its children, and a blocker is newer than what it blocks. So no task can wait on
// itself, however the edges combine.

func (g *gen) plan() {
	n := g.o.Tasks
	g.tasks = make([]*task, n+1)
	for id := 1; id <= n; id++ {
		g.tasks[id] = g.newTask(int64(id))
	}
	g.planGoals()
	g.planStatuses()
	g.planLinks()
}

func (g *gen) priority() int {
	switch x := g.r.IntN(100); {
	case x < 3:
		return 0
	case x < 15:
		return 1
	case x < 85:
		return 2
	}
	return 3
}

func (g *gen) newTask(id int64) *task {
	n := int64(g.o.Tasks)
	t := &task{id: id, priority: g.priority()}
	// Ids are handed out in the order of filing, so creation times never run backwards.
	t.created = g.start + int64(float64(backlogAge)*(float64(id-1)+g.r.Float64())/float64(n))
	if t.created >= g.now {
		t.created = g.now - 1
	}
	ti := g.r.IntN(len(things))
	t.thing, t.qualifier = things[ti], g.pick(qualifiers)
	t.title = g.pick(verbs) + " " + t.thing + " " + t.qualifier
	area := areas[ti%len(areas)]
	if g.chance(70) {
		t.why = fmt.Sprintf("The %s %s %s. %s.", t.thing, g.pick(problems), t.qualifier, upperFirst(g.pick(cautions)))
	}

	// Who filed it: mostly agents, some people, and some agents on a person's behalf.
	byPerson := g.chance(12)
	if byPerson {
		t.origin = g.person()
	} else {
		t.origin = g.agentAt(t.created)
		if g.chance(4) {
			t.forWhom = g.pick(people)
		}
	}

	// Criteria on most tasks. A person's one-line filing is the one that tends to have
	// none.
	bare := g.chance(2)
	if byPerson {
		bare = g.chance(25)
	}
	if !bare {
		t.criteria = g.someCriteria(t, area, 1+g.r.IntN(3))
	}

	if g.chance(65) {
		t.labels = append(t.labels, area)
	}
	if g.chance(15) {
		t.labels = append(t.labels, g.pick(kinds))
	}
	if g.chance(40) {
		t.paths = append(t.paths, "internal/"+area+"/"+strings.Fields(t.thing)[0]+".go")
	}
	if g.chance(30) {
		for k := 1 + g.r.IntN(2); k > 0; k-- {
			if w := strings.Fields(g.pick(things))[0]; !contains(t.keywords, w) {
				t.keywords = append(t.keywords, w)
			}
		}
	}
	return t
}

func (g *gen) someCriteria(t *task, area string, n int) []string {
	all := []string{
		fmt.Sprintf("the %s works %s", t.thing, t.qualifier),
		fmt.Sprintf("a test covers the %s %s", t.thing, t.qualifier),
		fmt.Sprintf("go test ./internal/%s/... passes", area),
		fmt.Sprintf("no regression in the %s", t.thing),
	}
	g.r.Shuffle(len(all), func(i, j int) { all[i], all[j] = all[j], all[i] })
	return all[:n]
}

// planGoals turns some tasks into goals with three to eight children, taken from the
// tasks filed soon after them.
func (g *gen) planGoals() {
	n := g.o.Tasks
	for id := 1; id <= n; id++ {
		t := g.tasks[id]
		if !g.chance(5.5) {
			continue
		}
		want := 3 + g.r.IntN(6)
		var free []*task
		for j := id + 1; j <= n && j <= id+3*want+4; j++ {
			if g.tasks[j].parent == nil {
				free = append(free, g.tasks[j])
			}
		}
		if len(free) < 3 {
			continue
		}
		g.r.Shuffle(len(free), func(i, j int) { free[i], free[j] = free[j], free[i] })
		kids := free[:min(want, len(free))]
		sort.Slice(kids, func(i, j int) bool { return kids[i].id < kids[j].id })
		t.goal, t.children = true, kids
		for _, c := range kids {
			c.parent = t
			// Children are mostly filed by whoever filed the goal, in the same sitting.
			if c.created-t.created < 6*3600 && g.chance(60) {
				c.origin, c.forWhom = t.origin, t.forWhom
			}
		}
		// Now and then a goal comes about differently: a session holds a task, finds it
		// too big, and files its first part under it. The claim is then given back.
		first := kids[0]
		if len(t.criteria) > 0 && first.created-t.created >= 900 && g.chance(15) {
			t.splitBy = g.agentAt(first.created)
			first.origin, first.forWhom, first.while = t.splitBy, "", t
		}
	}
}

// liveShare is the chance that the task at position x (0 the oldest, 1 the newest) is
// meant to be live: old tasks are mostly closed and new ones mostly live, and over the
// whole backlog the share is the one asked for.
func liveShare(share, x float64) float64 {
	if share <= 0.5 {
		return 2 * share * x
	}
	return 1 - 2*(1-share)*(1-x)
}

// planStatuses decides what each task is meant to end as, newest first, so that a goal
// knows its children: a goal with a live child is live, whatever else.
func (g *gen) planStatuses() {
	n := g.o.Tasks
	for id := n; id >= 1; id-- {
		t := g.tasks[id]
		if !t.goal {
			x := float64(id-1) / float64(max(n-1, 1))
			switch {
			case g.r.Float64() < liveShare(g.o.LiveShare, x):
				t.plan = api.StatusOpen
			case g.chance(10):
				t.plan = api.StatusCanceled
			default:
				t.plan = api.StatusDone
			}
			continue
		}
		anyLive := false
		for _, c := range t.children {
			anyLive = anyLive || c.plan == api.StatusOpen
		}
		switch {
		case g.o.LiveShare < 1 && g.chance(1.5):
			// A goal canceled over the heads of its children: the live ones are orphans.
			t.plan, t.cancelGoal = api.StatusCanceled, true
		case anyLive:
			t.plan = api.StatusOpen
		case g.chance(70):
			t.plan = api.StatusDone
		default:
			t.plan = api.StatusOpen // every child closed: it waits for its completion check
		}
	}
}

// planLinks adds what a task names when it is filed: an older task it has to be done
// before, an older task it relates to, an older task it was filed apart from although
// the duplicate check found them alike, the task its filer was working on.
func (g *gen) planLinks() {
	n := g.o.Tasks
	older := func(id, within int) *task { return g.tasks[int(g.between(int64(max(1, id-within)), int64(id-1)))] }
	for id := 2; id <= n; id++ {
		t := g.tasks[id]

		// A look-alike. Some are merged into the earlier task later, some are linked to
		// it, and the rest stay as they are for grooming to find.
		if !t.goal && t.splitByParent() == nil && g.chance(1.2) {
			a := older(id, 400)
			// (A report never matches a task it names itself, such as an ancestor.)
			if !t.under(a) && a.plan != api.StatusCanceled && a.mergeInto == nil {
				t.similar = []*task{a}
				t.thing, t.qualifier = a.thing, a.qualifier
				t.title = upperFirst(a.thing) + " " + g.pick(problems) + " " + a.qualifier
				switch {
				case t.plan == api.StatusCanceled || (t.plan == api.StatusDone && g.chance(40)):
					t.plan, t.mergeInto = api.StatusCanceled, a
				case g.chance(30):
					t.relateLater = a
				}
			}
		}

		// A newer task that has to be done first. A task that will be merged away blocks
		// nothing: a merge would have to move the link.
		if t.mergeInto == nil {
			for _, percent := range []float64{11, 1} {
				if !g.chance(percent) {
					break
				}
				dst := older(id, 150)
				if g.mayBlock(t, dst) {
					t.blocks = append(t.blocks, dst)
					dst.blockedBy = append(dst.blockedBy, t)
				}
			}
		}

		if g.chance(5) {
			if o := older(id, 300); !hasTask(t.related, o) && !hasTask(t.similar, o) && t.relateLater != o {
				t.related = append(t.related, o)
			}
		}

		// Filed while working on something else.
		if t.while == nil && t.origin.kind == api.KindAgent && g.chance(25) {
			t.while = older(id, 30)
		}
	}
}

// splitByParent returns the session that split this task's parent by filing this task
// as its first part, or nil: such a task's filing is already spoken for.
func (t *task) splitByParent() *who {
	if t.parent != nil && t.parent.splitBy != nil && t.parent.children[0] == t {
		return t.parent.splitBy
	}
	return nil
}

// under reports whether a is one of the task's ancestors.
func (t *task) under(a *task) bool {
	for p := t.parent; p != nil; p = p.parent {
		if p == a {
			return true
		}
	}
	return false
}

// mayBlock reports whether the newer task src may be filed as blocking dst.
func (g *gen) mayBlock(src, dst *task) bool {
	switch {
	case dst == src.parent, hasTask(src.blocks, dst), hasTask(src.similar, dst):
		return false
	case dst.splitBy != nil:
		// The goal was claimed before its first child was filed; a blocker filed in
		// between would have made that claim impossible.
		return false
	case dst.plan == api.StatusDone && src.plan == api.StatusOpen:
		// A done task with a live blocker is possible but odd; leave it out.
		return false
	}
	return true
}

func hasTask(list []*task, t *task) bool {
	for _, x := range list {
		if x == t {
			return true
		}
	}
	return false
}
