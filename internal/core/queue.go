package core

import (
	"sort"

	"github.com/ostrenkiy/bycatch/internal/api"
)

// The ready queue and what it costs. The views are the definition of derived state, but
// they are not free: task_urgency is a closure over the store, and task_state probes
// several indexes per row. An operation therefore evaluates task_urgency at most once
// (c.urgency) and passes over the state of the open tasks at most once (c.queue, or
// c.newWalk for claim --next, which stops as soon as it has its answer). An operation
// that only shows a few tasks does neither: it reads their state from task_state by id
// and their effective priority by walking up from them (c.inherited).

// queueRow is an open task as the queue sees it.
type queueRow struct {
	ID       int64
	Priority int
	Eff      int // effective priority (rule 3)
	Created  int64
	State    string
	// Bare says the task has no done-when criterion at all. It is not the same as the
	// no-criteria state, which a blocker, live children or a question outrank: grooming
	// reports every open task without a criterion, whatever else holds it back.
	Bare bool
}

// before is rule 3's order: effective priority, then age, then id.
func (a queueRow) before(b queueRow) bool {
	if a.Eff != b.Eff {
		return a.Eff < b.Eff
	}
	if a.Created != b.Created {
		return a.Created < b.Created
	}
	return a.ID < b.ID
}

// urgency returns the priorities tasks inherit from live tasks that wait on them: the
// task_urgency view, evaluated once per operation. Only boosted tasks have an entry.
func (c *opCtx) urgency() (map[int64]int, error) {
	if c.urgSet {
		return c.urg, nil
	}
	c.cost.Urgency++
	rows, err := c.q.QueryContext(c.ctx, sqlUrgency)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	m := map[int64]int{}
	for rows.Next() {
		var id int64
		var p int
		if err := rows.Scan(&id, &p); err != nil {
			return nil, err
		}
		m[id] = p
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	c.urg, c.urgSet = m, true
	return m, nil
}

const sqlUrgency = `SELECT id, p FROM task_urgency`

// queue is the result of the one pass over the open tasks.
type queue struct {
	Ready  []queueRow // in hand-out order
	Counts api.QueueCounts
	// Bare lists the open tasks that have no criterion, in the order of the pass (own
	// priority, age, id). Grooming, the digest and the session briefing read it, so that
	// none of them passes over the open tasks a second time.
	Bare []int64
}

// sqlOpenStates reads every open task, in the order of the (status, priority,
// created_at, id) index, with the three facts of the task graph that its derived state
// depends on: whether a live task blocks it, whether it has live children, and whether
// it has a criterion. scanOpenState turns them into blocked, goal, no-criteria or
// ready, in the precedence of the task_state view. The two states that come from
// questions, stuck and waiting, outrank these and are laid over the rows afterwards
// (questionHolds): open questions are few, and probing for them once per open task was
// a third of the cost of the pass.
//
// The statement spells out what the view computes instead of joining it, which also
// saves a second lookup of every task row. The property tests hold the result to the
// view. The index is named so that the plan does not depend on statistics.
const sqlOpenStates = `
SELECT t.id, t.priority, t.created_at,
       EXISTS (SELECT 1 FROM link l CROSS JOIN task b ON b.id = l.src
                WHERE l.kind = 'blocks' AND l.dst = t.id AND b.status IN ('open','active')),
       EXISTS (SELECT 1 FROM task c INDEXED BY task_parent
                WHERE c.parent_id = t.id AND c.status IN ('open','active')),
       EXISTS (SELECT 1 FROM criterion k WHERE k.task_id = t.id)
  FROM task t INDEXED BY task_status
 WHERE t.status = 'open' AND (t.priority, t.created_at, t.id) > (?, ?, ?)
 ORDER BY t.priority, t.created_at, t.id`

// scanOpenState reads one row of sqlOpenStates.
func scanOpenState(s scanner) (queueRow, error) {
	var r queueRow
	var blocked, goal, criteria bool
	if err := s.Scan(&r.ID, &r.Priority, &r.Created, &blocked, &goal, &criteria); err != nil {
		return r, err
	}
	r.Bare = !criteria
	switch {
	case blocked:
		r.State = api.StateBlocked
	case goal:
		r.State = api.StateGoal
	case r.Bare:
		r.State = api.StateNoCriteria
	default:
		r.State = api.StateReady
	}
	return r, nil
}

// sqlQuestionHolds lists the tasks that have an open question, and whether one of
// their open questions is a problem the retry cap raised.
const sqlQuestionHolds = `
SELECT task_id, MAX(source = 'retry_cap') FROM question INDEXED BY question_open
 WHERE status = 'open' AND task_id IS NOT NULL GROUP BY task_id`

// questionHolds returns the state questions impose on tasks: stuck for a task with an
// open retry-cap problem, waiting for one with any other open question.
func (c *opCtx) questionHolds() (map[int64]string, error) {
	out := map[int64]string{}
	err := pairs(c, func(task int64, capped bool) {
		if capped {
			out[task] = api.StateStuck
		} else {
			out[task] = api.StateWaiting
		}
	}, sqlQuestionHolds)
	return out, err
}

// queue passes once over the open tasks and returns the queue counts and the ready
// tasks in hand-out order. Totals, the top of the queue and the counts all come from
// this one pass; it is kept for the rest of the operation.
func (c *opCtx) queue() (*queue, error) {
	if c.que != nil {
		return c.que, nil
	}
	urg, err := c.urgency()
	if err != nil {
		return nil, err
	}
	holds, err := c.questionHolds()
	if err != nil {
		return nil, err
	}
	c.cost.Scans++
	rows, err := c.q.QueryContext(c.ctx, sqlOpenStates, -1, 0, 0)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	q := &queue{}
	// The rows arrive in the order of their own priority, which is hand-out order for
	// every task but the ones that inherit a more urgent priority. Those few are set
	// aside, sorted, and merged back in: sorting the whole queue for their sake would
	// cost more than reading it.
	var plain, boosted []queueRow
	for rows.Next() {
		r, err := scanOpenState(rows)
		if err != nil {
			return nil, err
		}
		if held, ok := holds[r.ID]; ok {
			r.State = held
		}
		tally(&q.Counts, r.State)
		if r.Bare {
			q.Bare = append(q.Bare, r.ID)
		}
		if r.State != api.StateReady {
			continue
		}
		if r.Eff = effective(r.ID, r.Priority, urg); r.Eff < r.Priority {
			boosted = append(boosted, r)
		} else {
			plain = append(plain, r)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.Slice(boosted, func(i, j int) bool { return boosted[i].before(boosted[j]) })
	q.Ready = make([]queueRow, 0, len(plain)+len(boosted))
	for len(plain) > 0 && len(boosted) > 0 {
		if boosted[0].before(plain[0]) {
			q.Ready, boosted = append(q.Ready, boosted[0]), boosted[1:]
		} else {
			q.Ready, plain = append(q.Ready, plain[0]), plain[1:]
		}
	}
	q.Ready = append(append(q.Ready, plain...), boosted...)
	if q.Counts.Active, err = c.activeCount(); err != nil {
		return nil, err
	}
	c.que = q
	return q, nil
}

func (c *opCtx) activeCount() (int, error) {
	n, err := c.getInt(`SELECT count(*) FROM task INDEXED BY task_status WHERE status = 'active'`)
	return int(n), err
}

func tally(q *api.QueueCounts, state string) {
	switch state {
	case api.StateReady:
		q.Ready++
	case api.StateBlocked:
		q.Blocked++
	case api.StateWaiting:
		q.Waiting++
	case api.StateStuck:
		q.Stuck++
	case api.StateGoal:
		q.Goals++
	case api.StateNoCriteria:
		q.NoCriteria++
	case api.StateActive:
		q.Active++
	}
}

// labelled returns the set of tasks that carry at least one of the labels.
func (c *opCtx) labelled(labels []string) (map[int64]bool, error) {
	args := make([]any, len(labels))
	for i, l := range labels {
		args[i] = l
	}
	ids, err := c.ints(`SELECT DISTINCT task_id FROM tag WHERE kind = 'label' AND value IN (`+placeholders(len(labels))+`)`, args...)
	if err != nil {
		return nil, err
	}
	set := make(map[int64]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	return set, nil
}

// unblocks returns, for each task, the live tasks it blocks: what closing it would
// move. Queue listings show it.
func (c *opCtx) unblocks(ids []int64) (map[int64][]int64, error) {
	out := map[int64][]int64{}
	err := eachChunk(ids, func(part []int64) error {
		in, args := inList(part)
		return pairs(c, func(src, dst int64) { out[src] = append(out[src], dst) }, `
SELECT l.src, l.dst FROM link l CROSS JOIN task d ON d.id = l.dst
 WHERE l.kind = 'blocks' AND l.src IN (`+in+`) AND d.status IN ('open','active')
 ORDER BY l.src, l.dst`, args...)
	})
	return out, err
}

// queueSummaries loads rows of a queue listing: summaries that also say what each task
// unblocks.
func (c *opCtx) queueSummaries(rows []queueRow) ([]api.TaskSummary, error) {
	ids := make([]int64, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	sums, err := c.summaries(ids)
	if err != nil {
		return nil, err
	}
	un, err := c.unblocks(ids)
	if err != nil {
		return nil, err
	}
	for i := range sums {
		_, id, _ := api.ParseID(sums[i].ID, api.PrefixTask)
		for _, d := range un[id] {
			sums[i].Unblocks = append(sums[i].Unblocks, ref(d))
		}
	}
	return sums, nil
}

// ---------------------------------------------------------------------------------------
// The head of the queue, without scanning the store
// ---------------------------------------------------------------------------------------

// walk yields the ready tasks in hand-out order, lazily. claim --next needs the first
// one that passes its filters, which is nearly always among the first few, so reading
// the state of every open task for it would be waste. The candidates are the ready
// tasks that task_urgency boosts (read once, up front) merged with the ready rows of the
// (status, priority, created_at, id) index, which are fetched a chunk at a time.
type walk struct {
	c       *opCtx
	holds   map[int64]string // tasks an open question keeps out of the queue
	boosted []queueRow       // ready tasks with an inherited priority, in hand-out order
	isBoost map[int64]bool   // every task that has an inherited priority
	rows    []queueRow       // ready, unboosted rows of the current chunk, in index order
	last    queueRow         // the last index row read: where the next chunk starts
	size    int              // size of the next chunk
	done    bool             // the index is exhausted
	counts  api.QueueCounts
}

// sqlBoosted evaluates task_urgency once and reads, for each task it boosts, what the
// walk needs to place it.
const sqlBoosted = `
SELECT u.id, u.p, t.priority, t.created_at, s.state
  FROM task_urgency u CROSS JOIN task t ON t.id = u.id CROSS JOIN task_state s ON s.id = u.id`

// newWalk starts a walk. It counts as the operation's one pass over the open tasks,
// however far it gets.
func (c *opCtx) newWalk() (*walk, error) {
	w := &walk{c: c, isBoost: map[int64]bool{}, size: 64, last: queueRow{Priority: -1}}
	var err error
	if w.holds, err = c.questionHolds(); err != nil {
		return nil, err
	}
	c.cost.Scans++
	if c.urgSet {
		// Urgency is known already: only the states of the boosted tasks are missing.
		ids := make([]int64, 0, len(c.urg))
		for id := range c.urg {
			ids = append(ids, id)
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		rows, err := c.openRows(ids)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			w.addBoosted(r)
		}
	} else {
		c.cost.Urgency++
		rows, err := c.q.QueryContext(c.ctx, sqlBoosted)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		urg := map[int64]int{}
		for rows.Next() {
			var r queueRow
			var p int
			if err := rows.Scan(&r.ID, &p, &r.Priority, &r.Created, &r.State); err != nil {
				return nil, err
			}
			urg[r.ID] = p
			r.Eff = min(p, r.Priority)
			w.addBoosted(r)
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
		c.urg, c.urgSet = urg, true
	}
	sort.Slice(w.boosted, func(i, j int) bool { return w.boosted[i].before(w.boosted[j]) })
	return w, nil
}

// openRows reads the given tasks as the queue sees them, leaving out those that are not
// open. The effective priority is filled in from the operation's urgency.
func (c *opCtx) openRows(ids []int64) ([]queueRow, error) {
	urg, err := c.urgency()
	if err != nil {
		return nil, err
	}
	var out []queueRow
	err = eachChunk(ids, func(part []int64) error {
		in, args := inList(part)
		rows, err := collect(c, func(s scanner) (queueRow, error) {
			var r queueRow
			err := s.Scan(&r.ID, &r.Priority, &r.Created, &r.State)
			return r, err
		}, `SELECT t.id, t.priority, t.created_at, s.state
		      FROM task t CROSS JOIN task_state s ON s.id = t.id
		     WHERE t.id IN (`+in+`) AND t.status = 'open'`, args...)
		for _, r := range rows {
			r.Eff = effective(r.ID, r.Priority, urg)
			out = append(out, r)
		}
		return err
	})
	return out, err
}

func (w *walk) addBoosted(r queueRow) {
	w.isBoost[r.ID] = true
	if r.State == api.StateReady {
		w.boosted = append(w.boosted, r)
	}
}

// fill reads index chunks until one holds a ready task that urgency does not boost, or
// the index ends. Each chunk is four times the size of the one before: the head of the
// queue is usually in the first, and a long run of tasks that are not ready should not
// cost a query per handful.
func (w *walk) fill() error {
	for len(w.rows) == 0 && !w.done {
		c := w.c
		rows, err := collect(c, scanOpenState, sqlOpenStates+` LIMIT ?`, w.last.Priority, w.last.Created, w.last.ID, w.size)
		if err != nil {
			return err
		}
		if len(rows) < w.size {
			w.done = true
		}
		if len(rows) > 0 {
			w.last = rows[len(rows)-1]
		}
		for _, r := range rows {
			if held, ok := w.holds[r.ID]; ok {
				r.State = held
			}
			tally(&w.counts, r.State)
			if r.State == api.StateReady && !w.isBoost[r.ID] {
				r.Eff = r.Priority
				w.rows = append(w.rows, r)
			}
		}
		if w.size < 4096 {
			w.size *= 4
		}
	}
	return nil
}

// next returns the next ready task in hand-out order, or false when there is none left.
func (w *walk) next() (queueRow, bool, error) {
	if err := w.fill(); err != nil {
		return queueRow{}, false, err
	}
	switch {
	case len(w.boosted) > 0 && (len(w.rows) == 0 || w.boosted[0].before(w.rows[0])):
		r := w.boosted[0]
		w.boosted = w.boosted[1:]
		return r, true, nil
	case len(w.rows) > 0:
		r := w.rows[0]
		w.rows = w.rows[1:]
		return r, true, nil
	}
	return queueRow{}, false, nil
}

// finish reads whatever is left of the index and returns the queue counts. Only a walk
// that found nothing to hand out needs them, and by then it has read nearly everything.
func (w *walk) finish() (api.QueueCounts, error) {
	for !w.done {
		w.rows = nil
		if err := w.fill(); err != nil {
			return api.QueueCounts{}, err
		}
	}
	active, err := w.c.activeCount()
	w.counts.Active = active
	return w.counts, err
}
