package core

import (
	"fmt"

	"github.com/ostrenkiy/bycatch/internal/api"
)

// Rule 2: claims. A claim is taken in one immediate transaction, renewed by any
// operation of its holder that names the task, and ended by a release, by expiry, by
// parking, by a split, by a failed check, or when the task closes.

// sweep releases every claim whose expiry has passed. It runs first in every operation,
// inside the operation's write transaction: the rows are selected under the write lock,
// so two processes can never release the same expired claim twice, and a stored status
// of 'active' always means claimed and not expired. The former holder's own command
// gets the same treatment: a late write does not revive a claim.
func (c *opCtx) sweep() error {
	type expired struct {
		id                 int64
		session, actor     string
		ttl, claimed, when int64
	}
	rows, err := collect(c, func(s scanner) (expired, error) {
		var x expired
		err := s.Scan(&x.id, &x.session, &x.actor, &x.ttl, &x.claimed, &x.when)
		return x, err
	}, sqlSweep, c.now)
	if err != nil {
		return err
	}
	for _, x := range rows {
		check, err := c.claimCheck(x.id)
		if err != nil {
			return err
		}
		if err := c.clearClaim(x.id); err != nil {
			return err
		}
		if _, err := c.event(eventSpec{
			Op: evExpire, Task: x.id, Tool: true, Session: x.session,
			Summary: fmt.Sprintf("claim by %s expired after %s without a write", short(x.session), span(x.ttl)),
			Data:    releaseData{Holder: x.session, Actor: x.actor, TTL: x.ttl, Check: check, Claimed: x.claimed},
		}); err != nil {
			return err
		}
		// An expiry is a bounce; the third one in a row raises a problem (rule 6).
		if _, err := c.bounced(x.id); err != nil {
			return err
		}
	}
	return nil
}

// sqlSweep selects the claims whose expiry has passed, through the index on the expiry:
// it runs in every operation and must not read the task table to find nothing.
const sqlSweep = `
SELECT id, claim_session, COALESCE(claim_actor, ''), COALESCE(claim_ttl, 0), COALESCE(claimed_at, 0), claim_expires
  FROM task INDEXED BY task_expiry WHERE claim_expires < ? ORDER BY id`

// sqlAnyExpired is the cheap check a read operation makes before it opens a write
// transaction for the sweep.
const sqlAnyExpired = `SELECT 1 FROM task INDEXED BY task_expiry WHERE claim_expires < ? LIMIT 1`

// renew extends the caller's claim on each of the given tasks to now plus the claim's
// own TTL. Any operation by the holder that names a task is a sign of life, reads
// included. Nothing is logged, and a renewal never shortens a claim.
func (c *opCtx) renew(tasks []int64) error {
	if len(tasks) == 0 {
		return nil
	}
	in, args := inList(tasks)
	args = append([]any{c.now}, args...)
	args = append(args, c.meta.Session, c.now)
	return c.exec(`UPDATE task SET claim_expires = ? + claim_ttl
	                WHERE id IN (`+in+`) AND claim_session = ? AND claim_expires < ? + claim_ttl`, args...)
}

// renewSession extends every claim the calling session holds. The session-start hook
// uses it: a session that starts or resumes is alive.
func (c *opCtx) renewSession() error {
	return c.exec(`UPDATE task INDEXED BY task_claim SET claim_expires = ? + claim_ttl
	                WHERE claim_session = ? AND claim_expires < ? + claim_ttl`, c.now, c.meta.Session, c.now)
}

// clearClaim makes a task open and unclaimed. The caller writes the event that says why.
func (c *opCtx) clearClaim(task int64) error {
	c.touchedState()
	return c.exec(`UPDATE task SET status = 'open', claim_session = NULL, claim_actor = NULL, claimed_at = NULL,
	                      claim_ttl = NULL, claim_expires = NULL, updated_at = ?
	                WHERE id = ?`, c.now, task)
}

// setClaim makes the calling session the holder of an open task.
func (c *opCtx) setClaim(task, ttl int64) error {
	c.touchedState()
	n, err := c.execN(`UPDATE task SET status = 'active', claim_session = ?, claim_actor = ?, claimed_at = ?,
	                          claim_ttl = ?, claim_expires = ?, updated_at = ?
	                    WHERE id = ? AND status = 'open'`,
		c.meta.Session, c.meta.Actor, c.now, ttl, c.now+ttl, c.now, task)
	if err != nil {
		return err
	}
	if n != 1 {
		return fmt.Errorf("%s was not open when its claim was written", ref(task))
	}
	return nil
}

// currentClaim returns the event that recorded a task's present claim: its newest claim
// event. (Claiming a task one already holds writes no event.) Zero when there is none.
func (c *opCtx) currentClaim(task int64) (int64, claimData, error) {
	var d claimData
	ev, err := c.latestEvent(task, evClaim)
	if err != nil || ev == nil {
		return 0, d, err
	}
	return ev.ID, d, ev.decode(&d)
}

// claimCheck says whether a task's present claim was recorded as a completion check,
// and which kind: independent, self, or "" for an ordinary claim.
func (c *opCtx) claimCheck(task int64) (string, error) {
	_, d, err := c.currentClaim(task)
	return d.Check, err
}

// heldBy lists the tasks a session holds, most recently claimed first. "Most recently"
// is decided by the id of the claim event, not by the clock.
func (c *opCtx) heldBy(session string) ([]int64, error) {
	return c.ints(sqlHeldBy, session)
}

const sqlHeldBy = `
SELECT t.id FROM task t INDEXED BY task_claim
 WHERE t.claim_session = ?
 ORDER BY (SELECT MAX(e.id) FROM event e INDEXED BY event_task WHERE e.task_id = t.id AND e.op = 'claim') DESC, t.id DESC`

// sqlSessionClaims loads the tasks a session holds, in id order.
const sqlSessionClaims = `SELECT ` + taskCols + ` FROM task INDEXED BY task_claim WHERE claim_session = ? ORDER BY id`

// theOneHeld resolves an omitted task argument to the one task the session holds.
// With none or several it is a usage error that lists them, built by the caller's verb.
// flags go into every suggested command after the text: a hint that dropped them would
// run another operation than the one that was asked for (a note without --handoff is a
// progress note, which keeps the claim).
func (c *opCtx) theOneHeld(verb string, flags ...string) (int64, error) {
	held, err := c.heldBy(c.meta.Session)
	if err != nil {
		return 0, err
	}
	switch len(held) {
	case 1:
		return held[0], c.name(held[0])
	case 0:
		return 0, usage("no task was named and this session holds none").
			Hint("name the task: %s", cmd(append([]string{verb, someTask, someText}, flags...)...)).
			Hint("%s takes the next ready task", cmd("claim", "--next"))
	}
	e := usage("no task was named and this session holds %d: %s", len(held), refList(held, 5))
	for i, id := range held {
		if i == 3 {
			break
		}
		e.Hint("%s", cmd(append([]string{verb, ref(id), someText}, flags...)...))
	}
	return 0, e
}

// release ends the caller's or another session's claim on a task with a release event.
// A release is a bounce (rule 6), so it returns the problem the retry cap raised, if any.
func (c *opCtx) release(t *taskRow, d releaseData, summary string) (*api.Question, error) {
	check, err := c.claimCheck(t.ID)
	if err != nil {
		return nil, err
	}
	d.Holder, d.Actor, d.TTL, d.Check = t.ClaimSession, t.ClaimActor, t.ClaimTTL, check
	if err := c.clearClaim(t.ID); err != nil {
		return nil, err
	}
	if _, err := c.event(eventSpec{Op: evRelease, Task: t.ID, Note: d.Note, Summary: summary, Data: d}); err != nil {
		return nil, err
	}
	return c.bounced(t.ID)
}

// giveBack ends the caller's claim without a bounce: parking a task on a question, or
// splitting it into children. The claim did not fail; the task changed shape.
func (c *opCtx) giveBack(t *taskRow, op string, d releaseData, summary string) error {
	d.Holder, d.Actor, d.TTL = t.ClaimSession, t.ClaimActor, t.ClaimTTL
	if err := c.clearClaim(t.ID); err != nil {
		return err
	}
	_, err := c.event(eventSpec{Op: op, Task: t.ID, Question: d.Question, Summary: summary, Data: d})
	return err
}

// failCheck releases a goal that the caller holds on a claim recorded as a completion
// check, because the caller found the goal's work wanting: it reopened a descendant or
// filed new work under the goal. That is a bounce on the goal (rules 5 and 6).
func (c *opCtx) failCheck(goal *taskRow, d releaseData, why string) (*api.Question, error) {
	d.Holder, d.Actor, d.TTL = goal.ClaimSession, goal.ClaimActor, goal.ClaimTTL
	if err := c.clearClaim(goal.ID); err != nil {
		return nil, err
	}
	if _, err := c.event(eventSpec{
		Op: evCheckFailed, Task: goal.ID,
		Summary: fmt.Sprintf("completion check by %s failed: %s", short(c.meta.Session), why),
		Data:    d,
	}); err != nil {
		return nil, err
	}
	return c.bounced(goal.ID)
}

// sqlReleasedBy finds the release events of a session that are still the last word on
// who holds their task: no claim, and no other end of a claim, came after.
const sqlReleasedBy = `
SELECT ` + eventCols + ` FROM event INDEXED BY event_session
 WHERE session = ? AND op = 'release'
   AND id = (SELECT MAX(x.id) FROM event x INDEXED BY event_task
              WHERE x.task_id = event.task_id AND x.op IN ('claim','release','expire','park','split','check_failed'))
 ORDER BY id DESC`

// releasedBy lists the tasks a session gave up (by a handoff, a plain release or its
// session ending) that nobody has claimed since and that are still open, most recently
// released first. The session briefing shows them: they are the session's unfinished
// business even though it no longer holds them.
func (c *opCtx) releasedBy(session string) ([]int64, error) {
	rows, err := collect(c, scanEvent, sqlReleasedBy, session)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for _, ev := range rows {
		var d releaseData
		if err := ev.decode(&d); err != nil {
			return nil, err
		}
		if d.Holder == session {
			ids = append(ids, ev.Task)
		}
	}
	tasks, err := c.tasksByID(ids)
	if err != nil {
		return nil, err
	}
	var out []int64
	for _, id := range ids {
		if t := tasks[id]; t != nil && t.Status == api.StatusOpen {
			out = append(out, id)
		}
	}
	return out, nil
}

// sqlResumable finds the release events of a session that are still the latest event of
// their task.
const sqlResumable = `
SELECT ` + eventCols + ` FROM event INDEXED BY event_session
 WHERE session = ? AND op = 'release'
   AND id = (SELECT MAX(x.id) FROM event x INDEXED BY event_task WHERE x.task_id = event.task_id)
 ORDER BY id`

// resume takes back, for the calling session, each task whose latest event is this
// session's own release at session end and which is ready now. The session-start hook
// calls it when a session resumes; the release is then forgiven by rule 6, because the
// next claim on the task is by the same session. It returns the tasks taken back.
func (c *opCtx) resume() ([]int64, error) {
	rows, err := collect(c, scanEvent, sqlResumable, c.meta.Session)
	if err != nil {
		return nil, err
	}
	var back []int64
	for _, ev := range rows {
		var d releaseData
		if err := ev.decode(&d); err != nil {
			return nil, err
		}
		if d.Reason != reasonSessionEnd || d.Holder != c.meta.Session {
			continue
		}
		state, err := c.state(ev.Task)
		if err != nil {
			return nil, err
		}
		if state != api.StateReady {
			continue
		}
		ttl := d.TTL
		if ttl <= 0 {
			ttl = int64(DefaultClaimTTL.Seconds())
		}
		if err := c.setClaim(ev.Task, ttl); err != nil {
			return nil, err
		}
		summary := fmt.Sprintf("claimed again by %s on resume", short(c.meta.Session))
		if _, err := c.event(eventSpec{
			Op: evClaim, Task: ev.Task, Summary: summary,
			Data: claimData{TTL: ttl, Check: d.Check, Resumed: true},
		}); err != nil {
			return nil, err
		}
		back = append(back, ev.Task)
	}
	return back, nil
}
