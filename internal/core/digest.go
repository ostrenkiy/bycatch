package core

import (
	"github.com/ostrenkiy/bycatch/internal/api"
)

// The digest is what a person reads instead of opening a tracker: what needs them
// first, then what was finished, what is stuck, what agents filed and what was groomed.
// "Needs you", "yours" and "stuck" are the state of the backlog now; the rest is what
// happened inside the window, read from the tasks and from the event log.

const (
	// defaultDigestWindow matches a daily cron.
	defaultDigestWindow = 24 * 3600
	// defaultDigestLimit bounds each list of the digest when the caller sets no limit.
	// The totals beside the lists are never bounded.
	defaultDigestLimit = 10
)

// sqlDoneSince lists the tasks that are done now and were closed inside the window,
// newest first. The window is a matter of timestamps; "newest" is decided by the id of
// the closing event, because the clock may stand still between two closes.
const sqlDoneSince = `
SELECT t.id FROM task t INDEXED BY task_closed
 WHERE t.closed_at >= ? AND t.status = 'done'
 ORDER BY (SELECT e.id FROM event e INDEXED BY event_task
            WHERE e.task_id = t.id AND e.op = 'done' ORDER BY e.id DESC LIMIT 1) DESC, t.id DESC`

// sqlNewByAgents counts the tasks agents filed on their own account inside the window,
// and how many of those are of the most urgent priority.
const sqlNewByAgents = `
SELECT count(*), COALESCE(SUM(priority = 0), 0) FROM task INDEXED BY task_created
 WHERE created_at >= ? AND origin_kind = 'agent' AND origin_for IS NULL`

// sqlGroomed counts the cancels and merges of the window that still stand. One that was
// undone has an undo event later in its task's log; later is by event id.
const sqlGroomed = `
SELECT e.op, count(*) FROM event e INDEXED BY event_op
 WHERE e.op IN ('cancel','merge') AND e.at >= ?
   AND NOT EXISTS (SELECT 1 FROM event u INDEXED BY event_task
                    WHERE u.task_id = e.task_id AND u.id > e.id AND u.op = 'undo')
 GROUP BY e.op`

func checkDigest(a *api.DigestArgs) error {
	switch {
	case a.SinceSeconds < 0:
		return usage("the digest window cannot be negative").
			Hint("--since takes a duration such as 36h or 7d; leave it out for the last %s", span(defaultDigestWindow))
	case a.Limit < 0:
		return usage("a limit cannot be negative").Hint("leave --limit out for the default of %d", defaultDigestLimit)
	}
	return nil
}

// digest summarises the backlog for a person. The window is SinceSeconds long and ends
// now.
func (c *opCtx) digest(a *api.DigestArgs) (*api.DigestResult, error) {
	if err := checkDigest(a); err != nil {
		return nil, err
	}
	window, limit := a.SinceSeconds, a.Limit
	if window == 0 {
		window = defaultDigestWindow
	}
	if limit == 0 {
		limit = defaultDigestLimit
	}
	// A window longer than time itself starts at the beginning.
	since := max(c.now-window, 0)
	res := &api.DigestResult{
		Project: c.proj.name, Since: unix(since), Until: unix(c.now),
		NeedsYou: []api.Question{}, Unready: []api.TaskSummary{}, Done: []api.TaskSummary{}, Stuck: []api.StuckTask{},
	}
	first := func(ids []int64) []int64 { return ids[:min(len(ids), limit)] }

	// The one pass over the open tasks: it finds the tasks without a criterion, and
	// knows the urgency every summary below shows.
	q, err := c.queue()
	if err != nil {
		return nil, err
	}

	// Needs you: every open question, the one that holds up the most work first.
	pend, err := c.needsPerson()
	if err != nil {
		return nil, err
	}
	var stuck []pending // oldest first, as loaded
	for _, p := range pend {
		if p.holdsTask() {
			stuck = append(stuck, p)
		}
	}
	res.NeedsYouTotal = len(pend)
	res.NeedsYou = asQuestions(pend)
	res.NeedsYou = res.NeedsYou[:min(len(res.NeedsYou), limit)]

	// Yours: what a person filed that is not handed out for want of a done-when.
	byPerson, err := c.personFiled(q.Bare)
	if err != nil {
		return nil, err
	}
	var unready []int64
	for _, id := range q.Bare {
		if byPerson[id] {
			unready = append(unready, id)
		}
	}
	res.UnreadyTotal = len(unready)
	if len(unready) > 0 {
		if res.Unready, err = c.summaries(first(unready)); err != nil {
			return nil, err
		}
	}

	// Done in the window, with outcomes.
	done, err := c.ints(sqlDoneSince, since)
	if err != nil {
		return nil, err
	}
	res.DoneTotal = len(done)
	if len(done) > 0 {
		if res.Done, err = c.summaries(first(done)); err != nil {
			return nil, err
		}
	}

	// Stuck: the tasks the retry cap holds, the longest held first.
	res.StuckTotal = len(stuck)
	for _, p := range stuck[:min(len(stuck), limit)] {
		sum, err := c.summary(p.Task)
		if err != nil {
			return nil, err
		}
		reason, err := c.stuckReason(p.Task)
		if err != nil {
			return nil, err
		}
		res.Stuck = append(res.Stuck, api.StuckTask{Task: sum, Reason: reason, Question: qref(p.ID)})
	}

	if _, err := c.get([]any{&res.NewByAgents, &res.NewUrgent}, sqlNewByAgents, since); err != nil {
		return nil, err
	}
	if err := pairs(c, func(op string, n int) {
		if op == evMerge {
			res.Merged = n
		} else {
			res.Canceled = n
		}
	}, sqlGroomed, since); err != nil {
		return nil, err
	}
	return res, nil
}
