package core

import (
	"context"
	"fmt"
	"math/rand/v2"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/store"
)

// DESIGN section 3, cost rules: "A property test builds random stores and checks that
// whatever the core computes its own way (states, counts, effective priorities, queue
// order) equals what the views say."
//
// The core does not ask the tasks and ready views for these things, because they
// evaluate the urgency closure over the whole store: it reads task_state and
// task_urgency once each and puts the answers together itself (queue.go), and for
// claim --next it walks the head of the queue lazily. Those are the computations
// checked here, against the views and against a third, brute-force reading of the
// rules from the raw tables.

// simulation drives random operations by several sessions against one store.
type simulation struct {
	w      *world
	r      *rand.Rand
	actors []*actor
	maria  *actor
	titles int
}

func newSimulation(t *testing.T, seed uint64) *simulation {
	w := newWorld(t)
	s := &simulation{w: w, r: rand.New(rand.NewPCG(seed, 0x51ed)), maria: w.person("maria")}
	for _, name := range []string{"s1", "s2", "s3", "s4"} {
		s.actors = append(s.actors, w.agent(name))
	}
	s.actors = append(s.actors, s.maria)
	return s
}

// try runs an operation whose refusal is part of the game: conflicts, guards and
// duplicates are expected. The harness fails the test on an internal error.
func try[R any](a *actor, op string, args any) {
	call[R](a, op, args)
}

func (s *simulation) anyTask() string {
	n := s.w.count(`SELECT count(*) FROM task`)
	if n == 0 {
		return "T-1"
	}
	return ref(int64(1 + s.r.IntN(n)))
}

func (s *simulation) step() {
	a := s.actors[s.r.IntN(len(s.actors))]
	switch x := s.r.IntN(100); {
	case x < 30:
		s.titles++
		args := api.AddArgs{Title: "task number " + strconv.Itoa(s.titles), Priority: ptr(s.r.IntN(4))}
		if s.r.IntN(100) < 85 {
			args.DoneWhen = []string{"criterion"}
		}
		if s.r.IntN(100) < 35 {
			args.Parent = s.anyTask()
		}
		if s.r.IntN(100) < 20 {
			args.Blocks = []string{s.anyTask()}
		}
		if s.r.IntN(100) < 20 {
			args.BlockedBy = []string{s.anyTask()}
		}
		if s.r.IntN(100) < 10 {
			args.For = "maria"
		}
		try[api.AddResult](a, api.OpAdd, args)
	case x < 45:
		try[api.ClaimResult](a, api.OpClaim, api.ClaimArgs{Next: true, SelfCheck: s.r.IntN(4) == 0})
	case x < 50:
		try[api.ClaimResult](a, api.OpClaim, api.ClaimArgs{Task: s.anyTask(), TTLSeconds: int64(600 + s.r.IntN(40000))})
	case x < 65:
		task := s.anyTask()
		if held := s.w.rows(`SELECT 'T-' || id FROM task WHERE claim_session = ? ORDER BY id`, a.meta.Session); len(held) > 0 && s.r.IntN(4) != 0 {
			task = held[s.r.IntN(len(held))]
		}
		try[api.DoneResult](a, api.OpDone, api.DoneArgs{Task: task, Outcome: "done", Evidence: "seen", SelfCheck: s.r.IntN(3) == 0})
	case x < 69:
		try[api.NoteResult](a, api.OpNote, api.NoteArgs{Task: s.anyTask(), Kind: api.NoteHandoff, Body: "handing off"})
	case x < 73:
		try[api.UpdateResult](a, api.OpUpdate, api.UpdateArgs{Task: s.anyTask(), Release: true})
	case x < 76:
		try[api.SessionEndResult](a, api.OpSessionEnd, api.SessionEndArgs{})
	case x < 81:
		try[api.ReopenResult](a, api.OpReopen, api.ReopenArgs{Task: s.anyTask(), Because: "not right"})
	case x < 85:
		try[api.CancelResult](a, api.OpCancel, api.CancelArgs{Task: s.anyTask(), Reason: "dropped", For: []string{"", "maria"}[s.r.IntN(2)]})
	case x < 87:
		try[api.CancelResult](a, api.OpCancel, api.CancelArgs{Task: s.anyTask(), DupOf: s.anyTask(), For: "maria"})
	case x < 91:
		try[api.AskResult](a, api.OpAsk, api.AskArgs{Task: s.anyTask(), Text: "question " + strconv.Itoa(s.r.IntN(1000))})
	case x < 95:
		if open := s.w.rows(`SELECT 'Q-' || id FROM question WHERE status = 'open' ORDER BY id`); len(open) > 0 {
			try[api.AnswerResult](s.maria, api.OpAnswer, api.AnswerArgs{Question: open[s.r.IntN(len(open))], Text: "answer"})
		}
	case x < 99:
		args := api.UpdateArgs{Task: s.anyTask()}
		switch s.r.IntN(6) {
		case 0:
			args.Priority = ptr(s.r.IntN(4))
		case 1:
			args.Parent = ptr([]string{"none", s.anyTask()}[s.r.IntN(2)])
		case 2:
			args.AddBlocks = []string{s.anyTask()}
		case 3:
			args.AddBlockedBy = []string{s.anyTask()}
		case 4:
			args.DropDoneWhen = []int{1}
		case 5:
			args.AddDoneWhen = []string{"another criterion " + strconv.Itoa(s.r.IntN(5))}
		}
		try[api.UpdateResult](a, api.OpUpdate, args)
	default:
		s.w.advance(time.Duration(1+s.r.IntN(10)) * time.Hour)
	}
}

func TestPropertyCoreAgreesWithViews(t *testing.T) {
	seeds, steps := 24, 140
	if testing.Short() || raceEnabled {
		seeds, steps = 4, 80
	}
	for seed := 1; seed <= seeds; seed++ {
		t.Run("seed "+strconv.Itoa(seed), func(t *testing.T) {
			s := newSimulation(t, uint64(seed))
			for i := 1; i <= steps; i++ {
				s.step()
				if i%20 == 0 || i == steps {
					checkAgainstViews(t, s.w, fmt.Sprintf("after step %d", i))
					checkInvariants(t, s.w)
				}
			}
			if n := s.w.count(`SELECT count(*) FROM task`); n < 10 {
				t.Errorf("the simulation only filed %d tasks; it does not exercise much", n)
			}
		})
	}
}

// The same checks on stores no sequence of operations would build: random graphs
// written straight into the tables, with closed parents over live children, closed
// blockers, and questions on everything. The views define state for any store, and the
// core must agree with them on any store.
func TestPropertyOnArbitraryStores(t *testing.T) {
	seeds := 20
	if testing.Short() || raceEnabled {
		seeds = 4
	}
	for seed := 1; seed <= seeds; seed++ {
		t.Run("seed "+strconv.Itoa(seed), func(t *testing.T) {
			w := newWorld(t)
			r := rand.New(rand.NewPCG(uint64(seed), 0xabc))
			n := 20 + r.IntN(120)
			now := w.now().Unix()
			ctx := context.Background()
			err := w.store().Write(ctx, func(tx store.Tx) error {
				exec := func(q string, args ...any) {
					if _, err := tx.ExecContext(ctx, q, args...); err != nil {
						t.Fatalf("%s %v: %v", q, args, err)
					}
				}
				for id := 1; id <= n; id++ {
					status := []string{"open", "open", "open", "active", "done", "canceled"}[r.IntN(6)]
					var parent, session, expires, ttl, closed any
					if id > 1 && r.IntN(100) < 45 {
						parent = 1 + r.IntN(id-1)
					}
					if status == "active" {
						session, expires, ttl = "holder", now+3600, 3600
					}
					if status == "done" || status == "canceled" {
						closed = now
					}
					exec(`INSERT INTO task(id, title, status, priority, parent_id, origin_kind, origin_actor, claim_session,
					                       claim_actor, claimed_at, claim_ttl, claim_expires, created_at, updated_at, closed_at)
					      VALUES(?, ?, ?, ?, ?, 'agent', 'gen', ?, ?, ?, ?, ?, ?, ?, ?)`,
						id, "task "+strconv.Itoa(id), status, r.IntN(4), parent, session, session, expires, ttl, expires,
						now-int64(r.IntN(5))*3600, now, closed)
					if r.IntN(100) < 80 {
						exec(`INSERT INTO criterion(task_id, pos, text) VALUES(?, 1, 'c')`, id)
					}
					// A blocker is a later task: all waits-on edges point from lower to higher ids.
					for k := 0; k < 2; k++ {
						if id > 1 && r.IntN(100) < 25 {
							exec(`INSERT OR IGNORE INTO link(src, dst, kind) VALUES(?, ?, 'blocks')`, id, 1+r.IntN(id-1))
						}
					}
					if r.IntN(100) < 12 {
						source := []string{"asked", "asked", "retry_cap"}[r.IntN(3)]
						exec(`INSERT INTO question(task_id, kind, text, status, source, asked_actor, asked_kind, asked_at)
						      VALUES(?, 'question', 'q', 'open', ?, 'gen', 'agent', ?)`, id, source, now)
					}
					if r.IntN(100) < 6 {
						exec(`INSERT INTO question(task_id, kind, text, status, answer, source, asked_actor, asked_kind, asked_at, answered_actor, answered_at)
						      VALUES(?, 'question', 'q', 'answered', 'a', 'asked', 'gen', 'agent', ?, 'maria', ?)`, id, now, now)
					}
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			checkAgainstViews(t, w, fmt.Sprintf("%d tasks", n))
		})
	}
}

// checkAgainstViews compares what the core reports with what the views say, and both
// with a brute-force reading of the rules.
func checkAgainstViews(t *testing.T, w *world, when string) {
	t.Helper()
	observer := w.agent("observer")

	// The views.
	type row struct {
		state string
		eff   int
	}
	view := map[string]row{}
	for _, r := range w.rows(`SELECT ref, state, effective_priority FROM tasks ORDER BY id`) {
		f := strings.Split(r, "|")
		eff, _ := strconv.Atoi(f[2])
		view[f[0]] = row{f[1], eff}
	}
	viewReady := w.rows(`SELECT ref FROM ready`)

	// A third opinion: the rules of DESIGN section 3 and 4, applied to the raw tables.
	brute := bruteForce(w)
	for id, v := range view {
		if b := brute[id]; b.state != v.state || b.eff != v.eff {
			t.Errorf("%s: %s: the views say %s p%d, the rules read from the tables say %s p%d", when, id, v.state, v.eff, b.state, b.eff)
		}
	}

	// ready: the queue in hand-out order, the total, and the counts.
	res := ok[api.ReadyResult](observer, api.OpReady, api.ReadyArgs{Limit: 100000})
	if got := ids(res.Tasks); !equal(got, viewReady) {
		t.Errorf("%s: ready lists\n  %v\nthe ready view lists\n  %v", when, got, viewReady)
	}
	if res.Total != len(viewReady) {
		t.Errorf("%s: ready total %d, the view has %d", when, res.Total, len(viewReady))
	}
	want := api.QueueCounts{}
	for _, v := range view {
		tally(&want, v.state)
	}
	if res.Queue != want {
		t.Errorf("%s: queue counts %+v, the views give %+v", when, res.Queue, want)
	}
	for _, s := range res.Tasks {
		if v := view[s.ID]; s.State != v.state || s.EffectivePriority != v.eff {
			t.Errorf("%s: ready reports %s as %s p%d, the views say %s p%d", when, s.ID, s.State, s.EffectivePriority, v.state, v.eff)
		}
	}
	// A short listing is the head of the long one.
	if short := ok[api.ReadyResult](observer, api.OpReady, api.ReadyArgs{Limit: 3}); !equal(ids(short.Tasks), viewReady[:min(3, len(viewReady))]) || short.Total != len(viewReady) {
		t.Errorf("%s: ready --limit 3 lists %v of %d", when, ids(short.Tasks), short.Total)
	}

	// The lazy walk that claim --next uses yields the same order, and its counts are
	// the same counts.
	var walked []string
	var counts api.QueueCounts
	w.inRead(observer, func(c *opCtx) error {
		wk, err := c.newWalk()
		if err != nil {
			return err
		}
		for {
			r, more, err := wk.next()
			if err != nil {
				return err
			}
			if !more {
				break
			}
			walked = append(walked, ref(r.ID))
			if v := view[ref(r.ID)]; r.Eff != v.eff {
				t.Errorf("%s: the walk gives %s priority %d, the views say %d", when, ref(r.ID), r.Eff, v.eff)
			}
		}
		counts, err = wk.finish()
		return err
	})
	if !equal(walked, viewReady) {
		t.Errorf("%s: the walk yields\n  %v\nthe ready view lists\n  %v", when, walked, viewReady)
	}
	if counts != want {
		t.Errorf("%s: the walk's counts %+v, the views give %+v", when, counts, want)
	}
	// The same walk when the operation already knows the urgency.
	walked = nil
	w.inRead(observer, func(c *opCtx) error {
		if _, err := c.urgency(); err != nil {
			return err
		}
		wk, err := c.newWalk()
		if err != nil {
			return err
		}
		for {
			r, more, err := wk.next()
			if err != nil || !more {
				return err
			}
			walked = append(walked, ref(r.ID))
		}
	})
	if !equal(walked, viewReady) {
		t.Errorf("%s: the walk with urgency known yields\n  %v\nthe ready view lists\n  %v", when, walked, viewReady)
	}

	// Single tasks: state and effective priority as show reports them. (A sample: one
	// in three, and always the first and the last.)
	all := make([]string, 0, len(view))
	for id := range view {
		all = append(all, id)
	}
	sort.Slice(all, func(i, j int) bool { return num(all[i]) < num(all[j]) })
	for i, id := range all {
		if i%3 != 0 && i != len(all)-1 {
			continue
		}
		d := observer.show(id).Task
		if v := view[id]; d.State != v.state || d.EffectivePriority != v.eff {
			t.Errorf("%s: show reports %s as %s p%d, the views say %s p%d", when, id, d.State, d.EffectivePriority, v.state, v.eff)
		}
	}

	// Question impact: the live tasks that wait on the question's task.
	for _, q := range w.rows(`SELECT ref, task FROM open_questions WHERE task IS NOT NULL ORDER BY id`) {
		f := strings.Split(q, "|")
		got := ok[api.ShowResult](observer, api.OpShow, api.ShowArgs{ID: f[0]}).Question
		task, _ := strconv.ParseInt(f[1], 10, 64)
		if want := bruteImpact(w, task); got.Blocks != want || !got.Open {
			t.Errorf("%s: %s on T-%d: blocks %d (open %v), counting from the tables gives %d", when, f[0], task, got.Blocks, got.Open, want)
		}
	}
	if n := w.count(`SELECT count(*) FROM open_questions`); n > 0 {
		closedQ := w.rows(`SELECT ref FROM questions WHERE status = 'open' AND NOT open ORDER BY id LIMIT 2`)
		for _, q := range closedQ {
			if got := ok[api.ShowResult](observer, api.OpShow, api.ShowArgs{ID: q}).Question; got.Open || got.Blocks != 0 {
				t.Errorf("%s: %s belongs to a closed task but shows open %v, blocks %d", when, q, got.Open, got.Blocks)
			}
		}
	}
}

// inRead runs fn inside a read transaction, as a read operation runs.
func (w *world) inRead(a *actor, fn func(c *opCtx) error) {
	w.t.Helper()
	ctx := context.Background()
	p, err := w.hub.open(ctx, testProject)
	if err != nil {
		w.t.Fatal(err)
	}
	if err := p.st.Read(ctx, func(q store.Queryer) error {
		return fn(w.hub.newCtx(ctx, p, a.meta, w.now().Unix(), q, nil))
	}); err != nil {
		w.t.Fatal(err)
	}
}

type bruteTask struct {
	id       int64
	status   string
	priority int
	parent   int64
	state    string
	eff      int
}

// bruteForce derives state and effective priority for every task directly from the
// tables, by the wording of DESIGN sections 3 and 4 and with no SQL beyond SELECT *.
func bruteForce(w *world) map[string]bruteTask {
	tasks := map[int64]*bruteTask{}
	var order []int64
	for _, r := range w.rows(`SELECT id, status, priority, COALESCE(parent_id, 0) FROM task ORDER BY id`) {
		f := strings.Split(r, "|")
		id, _ := strconv.ParseInt(f[0], 10, 64)
		p, _ := strconv.Atoi(f[2])
		parent, _ := strconv.ParseInt(f[3], 10, 64)
		tasks[id] = &bruteTask{id: id, status: f[1], priority: p, parent: parent, eff: p}
		order = append(order, id)
	}
	live := func(id int64) bool {
		t := tasks[id]
		return t != nil && (t.status == "open" || t.status == "active")
	}
	blockers := map[int64][]int64{} // task -> tasks that block it
	for _, r := range w.rows(`SELECT src, dst FROM link WHERE kind = 'blocks'`) {
		f := strings.Split(r, "|")
		src, _ := strconv.ParseInt(f[0], 10, 64)
		dst, _ := strconv.ParseInt(f[1], 10, 64)
		blockers[dst] = append(blockers[dst], src)
	}
	children := map[int64][]int64{}
	for _, id := range order {
		if p := tasks[id].parent; p != 0 {
			children[p] = append(children[p], id)
		}
	}
	question, capped := map[int64]bool{}, map[int64]bool{}
	for _, r := range w.rows(`SELECT task_id, source FROM question WHERE status = 'open' AND task_id IS NOT NULL`) {
		f := strings.Split(r, "|")
		id, _ := strconv.ParseInt(f[0], 10, 64)
		question[id] = true
		if f[1] == "retry_cap" {
			capped[id] = true
		}
	}
	criteria := map[int64]bool{}
	for _, r := range w.rows(`SELECT DISTINCT task_id FROM criterion`) {
		id, _ := strconv.ParseInt(r, 10, 64)
		criteria[id] = true
	}

	anyLive := func(ids []int64) bool {
		for _, id := range ids {
			if live(id) {
				return true
			}
		}
		return false
	}
	for _, id := range order {
		t := tasks[id]
		switch {
		case t.status != "open":
			t.state = t.status
		case capped[id]:
			t.state = "stuck"
		case question[id]:
			t.state = "waiting"
		case anyLive(blockers[id]):
			t.state = "blocked"
		case anyLive(children[id]):
			t.state = "goal"
		case !criteria[id]:
			t.state = "no-criteria"
		default:
			t.state = "ready"
		}
	}
	// Effective priority: the minimum of the task's own priority and the priority of
	// every live task that waits on it, transitively. Propagate until nothing changes.
	for changed := true; changed; {
		changed = false
		for _, id := range order {
			if !live(id) {
				continue
			}
			waiter := tasks[id]
			for _, dep := range append(append([]int64{}, children[id]...), blockers[id]...) {
				if live(dep) && tasks[dep].eff > waiter.eff {
					tasks[dep].eff = waiter.eff
					changed = true
				}
			}
		}
	}
	out := map[string]bruteTask{}
	for id, t := range tasks {
		out[ref(id)] = *t
	}
	return out
}

// bruteImpact counts the live tasks that wait on a task, itself included.
func bruteImpact(w *world, task int64) int {
	status := map[int64]string{}
	parent := map[int64]int64{}
	for _, r := range w.rows(`SELECT id, status, COALESCE(parent_id, 0) FROM task`) {
		f := strings.Split(r, "|")
		id, _ := strconv.ParseInt(f[0], 10, 64)
		status[id] = f[1]
		parent[id], _ = strconv.ParseInt(f[2], 10, 64)
	}
	blocks := map[int64][]int64{}
	for _, r := range w.rows(`SELECT src, dst FROM link WHERE kind = 'blocks'`) {
		f := strings.Split(r, "|")
		src, _ := strconv.ParseInt(f[0], 10, 64)
		dst, _ := strconv.ParseInt(f[1], 10, 64)
		blocks[src] = append(blocks[src], dst)
	}
	live := func(id int64) bool { return status[id] == "open" || status[id] == "active" }
	if !live(task) {
		return 0
	}
	seen := map[int64]bool{task: true}
	queue := []int64{task}
	for len(queue) > 0 {
		x := queue[0]
		queue = queue[1:]
		next := append([]int64{}, blocks[x]...)
		if p := parent[x]; p != 0 {
			next = append(next, p)
		}
		for _, y := range next {
			if live(y) && !seen[y] {
				seen[y] = true
				queue = append(queue, y)
			}
		}
	}
	return len(seen)
}

// checkInvariants checks what the operations promise about the store as a whole.
func checkInvariants(t *testing.T, w *world) {
	t.Helper()
	assertNoLoop(t, w)
	for name, q := range map[string]string{
		// DESIGN section 4, rule 5: a done task has no live children.
		"done tasks with live children": `SELECT count(*) FROM task p JOIN task c ON c.parent_id = p.id
		                                    WHERE p.status = 'done' AND c.status IN ('open','active')`,
		// Every operation begins with the sweep; the check runs right after an operation.
		"claims past their expiry after an operation": `SELECT count(*) FROM task WHERE claim_expires < ` + strconv.FormatInt(w.now().Unix(), 10),
		// DESIGN section 3: every note, answer and release has an event.
		"notes without an event":     `SELECT count(*) FROM note n WHERE NOT EXISTS (SELECT 1 FROM event e WHERE e.note_id = n.id)`,
		"answers without an event":   `SELECT count(*) FROM question q WHERE q.status <> 'open' AND NOT EXISTS (SELECT 1 FROM event e WHERE e.question_id = q.id AND e.op IN ('answer','withdraw'))`,
		"tasks without an add event": `SELECT count(*) FROM task t WHERE NOT EXISTS (SELECT 1 FROM event e WHERE e.task_id = t.id AND e.op = 'add')`,
		"closed tasks without a closing event": `SELECT count(*) FROM task t WHERE t.status IN ('done','canceled')
		                                    AND NOT EXISTS (SELECT 1 FROM event e WHERE e.task_id = t.id AND e.op IN ('done','cancel','merge'))`,
		"active tasks whose last claim event is not their holder's": `SELECT count(*) FROM task t WHERE t.status = 'active' AND t.claim_session <>
		                                    (SELECT e.session FROM event e WHERE e.task_id = t.id AND e.op = 'claim' ORDER BY e.id DESC LIMIT 1)`,
		// A merged task points at its survivor and is canceled.
		"dup_of on a task that is not canceled": `SELECT count(*) FROM task WHERE dup_of IS NOT NULL AND status <> 'canceled'`,
		// The search row is rewritten whenever a title changes.
		"search rows out of step":                `SELECT count(*) FROM task t LEFT JOIN task_search s ON s.rowid = t.id WHERE s.title IS NOT t.title`,
		"events with an empty summary":           `SELECT count(*) FROM event WHERE summary = ''`,
		"events whose data is not a JSON object": `SELECT count(*) FROM event WHERE json_type(data) IS NOT 'object'`,
		// Rule 6: three or more unforgiven bounces never go without a problem, and the
		// cap never holds a task with two.
		"stuck tasks with more than one open retry-cap problem": `SELECT count(*) FROM (SELECT task_id FROM question WHERE source = 'retry_cap' AND status = 'open' GROUP BY task_id HAVING count(*) > 1)`,
	} {
		if n := w.count(q); n != 0 {
			t.Errorf("%s: %d", name, n)
		}
	}
	// DESIGN section 5: no stored text holds a control character but line breaks and tabs.
	checkStoredText(t, w)
	// Rule 6, the count itself: every live task with three unforgiven bounces is held.
	observer := w.agent("observer")
	for _, id := range w.rows(`SELECT 'T-' || id FROM task WHERE status = 'open' ORDER BY id`) {
		d := observer.show(id).Task
		if d.Bounces >= retryCap && d.State != api.StateStuck {
			t.Errorf("%s has %d bounces and is %s, not stuck", id, d.Bounces, d.State)
		}
	}
}
