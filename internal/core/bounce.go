package core

import (
	"fmt"
	"strings"

	"github.com/ostrenkiy/tq/internal/api"
	"github.com/ostrenkiy/tq/internal/brand"
)

// Rule 6: the retry cap. A task that keeps coming back is not getting done by being
// handed out again; after three bounces the tool asks a person and holds the task.

// retryCap is the number of unforgiven bounces at which a problem is raised.
const retryCap = 3

// bounce is one event that counts toward the retry cap.
type bounce struct {
	Event  int64
	Op     string // release, expire, reopen or check_failed
	By     string // the session the event is attributed to
	Holder string // release, expire and check_failed: the session whose claim ended
	Reason string // release: handoff, released or session_end
	Note   int64  // release with a handoff: the note
	Text   string // what happened, in one line
}

// gaveUp reports whether the bounce is the given session giving the task up of its own
// accord: its handoff, its plain release or its failed check. A session end or an
// expiry is not a decision, and neither is someone else freeing the session's claim.
func (b bounce) gaveUp(session string) bool {
	if b.By != session || b.Holder != session {
		return false
	}
	switch b.Op {
	case evRelease:
		return b.Reason == reasonHandoff || b.Reason == reasonReleased
	case evCheckFailed:
		return true
	}
	return false
}

// bounceEvents returns a task's bounce events after the given event id, oldest first,
// each marked forgiven or not. Bounces are release, expire, reopen (not the cascade
// that follows a descendant) and check_failed. A release or an expiry is forgiven when
// the next claim event on the task is by the session that held it: the session came
// back, as a person does who stops in the evening and resumes in the morning.
func (c *opCtx) bounceEvents(task, after int64) (all []bounce, forgiven []bool, err error) {
	rows, err := c.taskEvents(task, `id > ? AND op IN ('claim','release','expire','reopen','check_failed')`, false, 0, after)
	if err != nil {
		return nil, nil, err
	}
	for i, ev := range rows {
		b := bounce{Event: ev.ID, Op: ev.Op, By: ev.Session}
		switch ev.Op {
		case evClaim:
			continue
		case evReopen:
			var d reopenData
			if err := ev.decode(&d); err != nil {
				return nil, nil, err
			}
			if d.Cascade {
				continue
			}
			b.Text = d.Because
		default:
			var d releaseData
			if err := ev.decode(&d); err != nil {
				return nil, nil, err
			}
			b.Holder, b.Reason, b.Note = d.Holder, d.Reason, d.Note
			switch {
			case ev.Op == evCheckFailed && d.Because != "":
				b.Text = d.Because
			case ev.Op == evCheckFailed && d.Child != 0:
				b.Text = "its completion check found work missing: " + ref(d.Child)
			default:
				b.Text = ev.Summary
			}
		}
		ok := false
		if ev.Op == evRelease || ev.Op == evExpire {
			for _, later := range rows[i+1:] {
				if later.Op == evClaim {
					ok = later.Session == b.Holder
					break
				}
			}
		}
		all = append(all, b)
		forgiven = append(forgiven, ok)
	}
	return all, forgiven, nil
}

// bounces returns the bounces that count toward the retry cap right now: the unforgiven
// ones after the answer to the task's last retry-cap problem, or all of them when it
// never had one. "After" is by event id; the clock decides nothing here.
func (c *opCtx) bounces(task int64) ([]bounce, error) {
	since, err := c.getInt(sqlLastCapAnswer, task)
	if err != nil {
		return nil, err
	}
	all, forgiven, err := c.bounceEvents(task, since)
	if err != nil {
		return nil, err
	}
	var out []bounce
	for i, b := range all {
		if !forgiven[i] {
			out = append(out, b)
		}
	}
	return out, nil
}

// sqlLastCapAnswer finds the event that answered a task's last retry-cap problem.
const sqlLastCapAnswer = `
SELECT MAX(e.id) FROM event e INDEXED BY event_task CROSS JOIN question q ON q.id = e.question_id
 WHERE e.task_id = ? AND e.op = 'answer' AND q.source = 'retry_cap'`

// lastBounce returns a task's newest bounce event, forgiven or not, or nil.
// claim --next uses it: a session is not handed straight back what it has just given up.
func (c *opCtx) lastBounce(task int64) (*bounce, error) {
	all, _, err := c.bounceEvents(task, 0)
	if err != nil || len(all) == 0 {
		return nil, err
	}
	return &all[len(all)-1], nil
}

// bounced applies the retry cap after a bounce event was written: with three or more
// unforgiven bounces and no retry-cap problem open on the task, it raises one, asked by
// the tool itself. The task is then stuck until a person answers. It returns the
// question it raised, or nil.
func (c *opCtx) bounced(task int64) (*api.Question, error) {
	bs, err := c.bounces(task)
	if err != nil || len(bs) < retryCap {
		return nil, err
	}
	open, err := c.exists(`SELECT 1 FROM question WHERE task_id = ? AND source = 'retry_cap' AND status = 'open'`, task)
	if err != nil || open {
		return nil, err
	}
	d := retryCapData{Count: len(bs)}
	for _, b := range bs {
		switch b.Op {
		case evRelease:
			d.Released++
		case evExpire:
			d.Expired++
		case evReopen:
			d.Reopened++
		case evCheckFailed:
			d.Failed++
		}
	}
	last := bs[len(bs)-1]
	lastText := last.Text
	if last.Note != 0 {
		// A handoff's own words say more than "released with a handoff".
		var body string
		if ok, err := c.get([]any{&body}, `SELECT body FROM note WHERE id = ?`, last.Note); err != nil {
			return nil, err
		} else if ok {
			lastText = body
		}
	}
	text := fmt.Sprintf("%s bounced %d times (%s). Last: %s. Rewrite it, split it, cancel it, or say how to proceed.",
		ref(task), d.Count, d.breakdown(), quoted(lastText, 160))
	c.touchedState()
	qid, err := c.insert(`INSERT INTO question(task_id, kind, text, status, source, asked_actor, asked_kind, asked_session, asked_at)
	                      VALUES(?, 'problem', ?, 'open', 'retry_cap', ?, ?, '', ?)`,
		task, text, brand.SystemActor(), api.KindAgent, c.now)
	if err != nil {
		return nil, err
	}
	if _, err := c.event(eventSpec{
		Op: evRetryCap, Task: task, Question: qid, Tool: true,
		Summary: fmt.Sprintf("held after %d bounces (%s); %s asks a person how to proceed", d.Count, d.breakdown(), qref(qid)),
		Data:    d,
	}); err != nil {
		return nil, err
	}
	return c.question(qid)
}

// breakdown names the counts, for example "released 2, reopened 1".
func (d retryCapData) breakdown() string {
	var parts []string
	for _, p := range []struct {
		n    int
		word string
	}{{d.Released, "released"}, {d.Expired, "expired"}, {d.Reopened, "reopened"}, {d.Failed, "check failed"}} {
		if p.n > 0 {
			parts = append(parts, fmt.Sprintf("%s %d", p.word, p.n))
		}
	}
	return strings.Join(parts, ", ")
}

// raised appends a question the retry cap raised to a result's list.
func raised(list []api.Question, q *api.Question) []api.Question {
	if q == nil {
		return list
	}
	return append(list, *q)
}
