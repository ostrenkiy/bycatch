package core

// The "waits on" graph: a parent waits on its children, and a task waits on its
// blockers. Urgency flows along these edges (rule 3), a question holds up everything
// that waits on its task, and no write may close a loop in the graph.
//
// Every recursive query here names the recursive table first and joins with CROSS JOIN.
// Left to itself SQLite puts the recursive table last and walks a whole table per row,
// which turns milliseconds into seconds on a large store.

// sqlWaiters walks up from one task: its ancestors and the tasks it blocks, through any
// mix of the two, whatever their status. Structure, not state: a loop through a closed
// task would become a deadlock the day that task is reopened.
const sqlWaiters = `
WITH RECURSIVE up(id) AS (
  SELECT ?1
  UNION
  SELECT t.parent_id FROM up CROSS JOIN task t ON t.id = up.id WHERE t.parent_id IS NOT NULL
  UNION
  SELECT l.dst FROM up CROSS JOIN link l ON l.kind = 'blocks' AND l.src = up.id
)
SELECT 1 FROM up WHERE id = ?2 LIMIT 1`

// wouldLoop reports whether making waiter wait on dep would make a task wait on itself:
// it would when dep already waits on waiter, directly or through parents and blockers.
// add, update, merge and undo all ask this before they write a parent or a blocks link.
func (c *opCtx) wouldLoop(waiter, dep int64) (bool, error) {
	if waiter == dep {
		return true, nil
	}
	return c.exists(sqlWaiters, waiter, dep)
}

// loopError is the refusal of a link that would close a loop.
func loopError(waiter, dep int64) error {
	return conflict("%s already waits on %s through its children and blockers, so %s cannot wait on %s: neither could ever be ready",
		ref(dep), ref(waiter), ref(waiter), ref(dep)).
		Hint("%s shows what %s waits on", cmd("show", ref(dep)), ref(dep)).
		Hint("link them as related instead if neither has to come first")
}

// sqlAncestors lists a task's ancestors, nearest first. The depth bound only matters for
// a damaged store: the loop rule keeps parent chains finite.
const sqlAncestors = `
WITH RECURSIVE a(id, depth) AS (
  SELECT parent_id, 1 FROM task WHERE id = ?1 AND parent_id IS NOT NULL
  UNION ALL
  SELECT t.parent_id, a.depth + 1 FROM a CROSS JOIN task t ON t.id = a.id
   WHERE t.parent_id IS NOT NULL AND a.depth < 1000
)
SELECT id FROM a ORDER BY depth`

// ancestors returns the ids of a task's ancestors, nearest first.
func (c *opCtx) ancestors(task int64) ([]int64, error) {
	return c.ints(sqlAncestors, task)
}

// sqlDescendants is the common table expression for everything under one task.
const sqlDescendants = `
WITH RECURSIVE d(id) AS (
  SELECT c.id FROM task c INDEXED BY task_parent WHERE c.parent_id = ?1
  UNION
  SELECT c.id FROM d CROSS JOIN task c INDEXED BY task_parent ON c.parent_id = d.id
)`

// hasChildren reports whether a task is a goal: whether anything was ever filed under it.
func (c *opCtx) hasChildren(task int64) (bool, error) {
	return c.exists(`SELECT 1 FROM task INDEXED BY task_parent WHERE parent_id = ? LIMIT 1`, task)
}

// liveChildren lists the children of a task that are open or active, oldest first.
func (c *opCtx) liveChildren(task int64) ([]int64, error) {
	return c.ints(`SELECT id FROM task INDEXED BY task_parent
	                WHERE parent_id = ? AND status IN ('open','active') ORDER BY id`, task)
}

// workedUnder is rule 5's test of independence: it returns a descendant of the goal
// that the session has a claim or done event on, or 0 when the session did none of the
// goal's work. It reads the log, not the tasks: a reopened child forgets who closed it,
// and a session that claimed a child and handed it off still did part of it.
func (c *opCtx) workedUnder(goal int64, session string) (int64, error) {
	return c.getInt(sqlWorkedUnder, goal, session)
}

const sqlWorkedUnder = sqlDescendants + `
SELECT e.task_id FROM d CROSS JOIN event e INDEXED BY event_task ON e.task_id = d.id
 WHERE e.session = ?2 AND e.op IN ('claim','done')
 ORDER BY e.id LIMIT 1`

// sqlLiveWaiters is the common table expression w(src, id): for each of the given tasks
// that is live (src), the task itself and every live task that waits on it, through
// live tasks only, by parent links and blocks links in any mix. It is the walk
// task_urgency makes, started from a few tasks instead of from the whole store.
func sqlLiveWaiters(placeholders string) string {
	return `
WITH RECURSIVE w(src, id) AS (
  SELECT t.id, t.id FROM task t WHERE t.id IN (` + placeholders + `) AND t.status IN ('open','active')
  UNION
  SELECT w.src, p.id FROM w CROSS JOIN task c ON c.id = w.id CROSS JOIN task p ON p.id = c.parent_id
   WHERE p.status IN ('open','active')
  UNION
  SELECT w.src, d.id FROM w CROSS JOIN link l ON l.kind = 'blocks' AND l.src = w.id
                            CROSS JOIN task d ON d.id = l.dst
   WHERE d.status IN ('open','active')
)`
}

// sqlImpact counts, per task, the live tasks that wait on it, itself included.
func sqlImpact(placeholders string) string {
	return sqlLiveWaiters(placeholders) + `
SELECT src, count(*) FROM w GROUP BY src ORDER BY src`
}

// sqlInherited finds, per task, the most urgent priority among itself and the live
// tasks that wait on it: its effective priority (rule 3).
func sqlInherited(placeholders string) string {
	return sqlLiveWaiters(placeholders) + `
SELECT w.src, MIN(t.priority) FROM w CROSS JOIN task t ON t.id = w.id GROUP BY w.src ORDER BY w.src`
}

// impact counts, for each given task, the live tasks that cannot be ready while that
// task is held up: the task itself and everything that waits on it through live tasks,
// by parent links and blocks links in any mix. It is the "blocks N" of a question.
// A task that is not live holds nothing up and gets no entry.
func (c *opCtx) impact(tasks []int64) (map[int64]int, error) {
	out := map[int64]int{}
	err := eachChunk(tasks, func(part []int64) error {
		in, args := inList(part)
		return pairs(c, func(id int64, n int) { out[id] = n }, sqlImpact(in), args...)
	})
	return out, err
}

// liveBlockers lists the live tasks that block a task, oldest first.
func (c *opCtx) liveBlockers(task int64) ([]int64, error) {
	return c.ints(`SELECT b.id FROM link l CROSS JOIN task b ON b.id = l.src
	                WHERE l.kind = 'blocks' AND l.dst = ? AND b.status IN ('open','active') ORDER BY b.id`, task)
}

// dependents lists the tasks a task blocks, oldest first.
func (c *opCtx) dependents(task int64) ([]int64, error) {
	return c.ints(`SELECT dst FROM link WHERE kind = 'blocks' AND src = ? ORDER BY dst`, task)
}
