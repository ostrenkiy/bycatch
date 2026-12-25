package core

import (
	"fmt"
	"strings"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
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
	return bouncesIn(rows)
}

// bouncesIn reads the bounces out of one task's events, oldest first, and says which of
// them are forgiven. The rows are the task's claim, release, expire, reopen and
// check_failed events after whatever point the count starts from; other events are
// passed over. Export counts the bounces of every task from the log it has already
// loaded, through this same function.
func bouncesIn(rows []eventRow) (all []bounce, forgiven []bool, err error) {
	for i, ev := range rows {
		b, isBounce, err := bounceOf(ev)
		if err != nil {
			return nil, nil, err
		}
		if !isBounce {
			continue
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

// bounceOf reads one event as a bounce. A claim is not one, and neither is the reopen of
// an ancestor that follows a descendant coming back.
func bounceOf(ev eventRow) (bounce, bool, error) {
	b := bounce{Event: ev.ID, Op: ev.Op, By: ev.Session}
	switch ev.Op {
	case evReopen:
		var d reopenData
		if err := ev.decode(&d); err != nil {
			return b, false, err
		}
		if d.Cascade {
			return b, false, nil
		}
		b.Text = d.Because
	case evRelease, evExpire, evCheckFailed:
		var d releaseData
		if err := ev.decode(&d); err != nil {
			return b, false, err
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
	default:
		return b, false, nil
	}
	return b, true, nil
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
// It reads the log from its end, a few events at a time: the answer is nearly always
// the first row, and only a run of cascade reopens makes it look further.
func (c *opCtx) lastBounce(task int64) (*bounce, error) {
	before := int64(1) << 62
	for {
		rows, err := c.taskEvents(task, `id < ? AND op IN ('release','expire','reopen','check_failed')`, true, 4, before)
		if err != nil || len(rows) == 0 {
			return nil, err
		}
		for _, ev := range rows {
			b, isBounce, err := bounceOf(ev)
			if err != nil {
				return nil, err
			}
			if isBounce {
				return &b, nil
			}
			before = ev.ID
		}
	}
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
	d := tallyBounces(bs)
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

// tallyBounces counts bounces by what they were.
func tallyBounces(bs []bounce) retryCapData {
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
	return d
}

// inWords says how a task bounced, for a person: "released 3 times" when every bounce
// was of one kind, else the count with its breakdown, "bounced 4 times (released 3,
// reopened 1)". Grooming and the digest give it as the reason a task is stuck.
func (d retryCapData) inWords() string {
	for _, p := range []struct {
		n    int
		verb string
	}{{d.Released, "released"}, {d.Expired, "expired"}, {d.Reopened, "reopened"}, {d.Failed, "failed its completion check"}} {
		if p.n == d.Count && p.n > 0 {
			return fmt.Sprintf("%s %s", p.verb, times(p.n))
		}
	}
	if d.Count == 0 {
		return "held by the retry cap"
	}
	return fmt.Sprintf("bounced %s (%s)", times(d.Count), d.breakdown())
}

func times(n int) string {
	if n == 1 {
		return "once"
	}
	return fmt.Sprintf("%d times", n)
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
