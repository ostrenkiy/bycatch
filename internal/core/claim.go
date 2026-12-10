package core

import (
	"sort"

	"github.com/ostrenkiy/tq/internal/api"
)

// Reasons claim --next gives for passing a ready task over.
const (
	skipDidChildren = "you did its children"
	skipReleased    = "you released it"
)

// maxSkipped bounds the list of tasks claim --next reports as passed over.
const maxSkipped = 10

// claim takes one task, or with Next the first ready task the session may have.
// The check and the write are one immediate transaction (rule 2), so of any number of
// sessions claiming at once exactly one gets a given task.
func (c *opCtx) claim(a *api.ClaimArgs) (*api.ClaimResult, error) {
	switch {
	case a.Task != "" && a.Next:
		return nil, usage("a claim names a task or asks for the next one, not both").
			Hint("%s", cmd("claim", "--next")).Hint("%s", cmd("claim", a.Task))
	case a.Task == "" && !a.Next:
		return nil, usage("no task was named").
			Hint("%s takes the first ready task", cmd("claim", "--next")).
			Hint("%s lists the ready tasks", cmd("ready"))
	case a.TTLSeconds < 0 || a.TTLSeconds > int64(maxClaimTTL.Seconds()):
		return nil, usage("a claim cannot last %d seconds", a.TTLSeconds).
			Hint("give --ttl a duration between 1s and %s; the default is %s",
				span(int64(maxClaimTTL.Seconds())), span(int64(DefaultClaimTTL.Seconds())))
	case a.MaxTokens < 0:
		return nil, usage("a token budget cannot be negative").Hint("leave --max-tokens out for the default of %d", defaultBriefTokens)
	case len(a.Labels) > 0 && !a.Next:
		return nil, usage("--label narrows --next; a named task needs no filter").Hint("%s", cmd("claim", a.Task))
	}
	ttl := a.TTLSeconds
	if ttl == 0 {
		ttl = int64(DefaultClaimTTL.Seconds())
	}
	if a.Next {
		labels, err := cleanList("label", a.Labels)
		if err != nil {
			return nil, err
		}
		return c.claimNext(a, ttl, labels)
	}

	id, err := c.taskArg(a.Task)
	if err != nil {
		return nil, err
	}
	t, err := c.task(id)
	if err != nil {
		return nil, err
	}
	if t.ClaimSession == c.meta.Session {
		// A retry. Naming the task has renewed the claim; nothing else changes.
		check, err := c.claimCheck(id)
		if err != nil {
			return nil, err
		}
		res, err := c.claimResult(id, check, a.MaxTokens)
		if err != nil {
			return nil, err
		}
		res.Already = true
		return res, nil
	}
	state, err := c.state(id)
	if err != nil {
		return nil, err
	}
	if state != api.StateReady {
		return nil, c.notClaimable(t, state)
	}
	check, err := c.checkGate(t, a.SelfCheck, cmd("claim", ref(id), "--self-check"))
	if err != nil {
		return nil, err
	}
	if err := c.take(id, ttl, claimData{TTL: ttl, Check: check}); err != nil {
		return nil, err
	}
	return c.claimResult(id, check, a.MaxTokens)
}

// take writes the claim and its event.
func (c *opCtx) take(task, ttl int64, d claimData) error {
	if err := c.setClaim(task, ttl); err != nil {
		return err
	}
	summary := "claimed by " + short(c.meta.Session)
	switch d.Check {
	case api.CheckIndependent:
		summary += " for its completion check"
	case api.CheckSelf:
		summary += " for its completion check, as a self-check"
	}
	_, err := c.event(eventSpec{Op: evClaim, Task: task, Summary: summary, Data: d})
	return err
}

// claimResult builds what a successful claim returns: the brief, and what else the
// session holds (subagents share their parent's session id, so a session can rightly
// hold several tasks; the list keeps that visible).
func (c *opCtx) claimResult(task int64, check string, maxTokens int) (*api.ClaimResult, error) {
	t, err := c.task(task)
	if err != nil {
		return nil, err
	}
	brief, err := c.brief(t, maxTokens, 0)
	if err != nil {
		return nil, err
	}
	res := &api.ClaimResult{Claimed: true, Check: check, Brief: brief}
	if res.AlsoHeld, err = c.alsoHeld(task); err != nil {
		return nil, err
	}
	return res, nil
}

// alsoHeld lists the tasks the calling session holds, other than the given one.
func (c *opCtx) alsoHeld(except int64) ([]api.TaskSummary, error) {
	held, err := c.heldBy(c.meta.Session)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for _, id := range held {
		if id != except {
			ids = append(ids, id)
		}
	}
	return c.summaries(ids)
}

// checkGate is rule 5. Claiming or closing a task that has children is its completion
// check, and a session that did any of the children may not run it unless it says so
// with --self-check. It returns the kind of check to record: "" for a task that never
// had children, else independent or self. override is the command that would be allowed.
func (c *opCtx) checkGate(t *taskRow, selfCheck bool, override string) (string, error) {
	goal, err := c.hasChildren(t.ID)
	if err != nil || !goal {
		return "", err
	}
	did, err := c.workedUnder(t.ID, c.meta.Session)
	if err != nil {
		return "", err
	}
	switch {
	case did == 0:
		return api.CheckIndependent, nil
	case selfCheck:
		return api.CheckSelf, nil
	}
	return "", refused("%s is up for its completion check, and this session worked on %s under it; the check is for a session that did none of its children",
		ref(t.ID), ref(did)).
		Hint("leave the check to another session and take other work: %s", cmd("claim", "--next")).
		Hint("to check your own work all the same: %s", override)
}

// notClaimable says why a named task cannot be claimed and what to do about it.
func (c *opCtx) notClaimable(t *taskRow, state string) error {
	id := ref(t.ID)
	next := cmd("claim", "--next")
	switch state {
	case api.StateDone:
		return conflict("%s is done: %s", id, line(t.Outcome, 100)).
			Hint("%s takes the next ready task", next).
			Hint("if it is not finished after all: %s", cmd("reopen", id, "--because", someText))
	case api.StateCanceled:
		if t.DupOf != 0 {
			return conflict("%s was merged into %s", id, ref(t.DupOf)).
				Hint("%s", cmd("claim", ref(t.DupOf))).
				Hint("%s takes the next ready task", next)
		}
		reason, err := c.cancelReason(t.ID)
		if err != nil {
			return err
		}
		return conflict("%s was canceled: %s", id, line(reason, 100)).
			Hint("%s takes the next ready task", next).
			Hint("%s undoes the cancel", cmd("reopen", id))
	case api.StateActive:
		return c.heldByOther(t).
			Hint("%s", next).
			Hint("%s", cmd("show", id))
	case api.StateStuck, api.StateWaiting:
		source := api.QuestionSourceAsked
		if state == api.StateStuck {
			source = api.QuestionSourceRetryCap
		}
		var qid int64
		var text string
		if _, err := c.get([]any{&qid, &text}, `SELECT id, text FROM question
		     WHERE task_id = ? AND status = 'open' AND (source = ? OR ? = 'asked') ORDER BY id LIMIT 1`,
			t.ID, source, source); err != nil {
			return err
		}
		e := conflict("%s waits on %s: %s", id, qref(qid), quoted(text, 80))
		if state == api.StateStuck {
			e = conflict("%s keeps bouncing, so it is held until a person answers %s", id, qref(qid))
		}
		return e.Hint("%s takes the next ready task", next).Hint("%s", cmd("show", qref(qid)))
	case api.StateBlocked:
		blockers, err := c.liveBlockers(t.ID)
		if err != nil {
			return err
		}
		e := conflict("%s is blocked by %s", id, refList(blockers, 3))
		if first, err := c.firstReady(blockers); err != nil {
			return err
		} else if first != 0 {
			return e.Hint("%s is ready and comes first: %s", ref(first), cmd("claim", ref(first))).
				Hint("%s takes the next ready task", next)
		}
		return e.Hint("%s takes the next ready task", next).Hint("%s", cmd("show", ref(blockers[0])))
	case api.StateGoal:
		kids, err := c.liveChildren(t.ID)
		if err != nil {
			return err
		}
		e := conflict("%s has %s still open: %s; it is ready for its completion check when they are closed",
			id, plural(len(kids), "child", "children"), refList(kids, 3))
		if first, err := c.firstReady(kids); err != nil {
			return err
		} else if first != 0 {
			return e.Hint("%s is ready: %s", ref(first), cmd("claim", ref(first))).
				Hint("%s takes the next ready task", next)
		}
		return e.Hint("%s takes the next ready task", next).Hint("%s", cmd("show", ref(kids[0])))
	case api.StateNoCriteria:
		return conflict("%s has no done-when, so nobody can tell when it is finished", id).
			Hint("say when it is done, then claim it: %s", cmd("update", id, "--done-when", someText)).
			Hint("%s takes the next ready task", next)
	}
	return conflict("%s is %s and cannot be claimed", id, state).Hint("%s takes the next ready task", next)
}

// heldByOther is the conflict of meeting another session's claim: who holds the task,
// until when, and when the holder last gave a sign of life.
func (c *opCtx) heldByOther(t *taskRow) *api.Error {
	return conflict("%s is held by session %s (%s) until %s; last active %s ago",
		ref(t.ID), short(t.ClaimSession), t.ClaimActor, wallClock(t.ClaimExpires, c.now), about(c.now-t.lastActive()))
}

// firstReady returns the first of the given tasks that is ready, or 0.
func (c *opCtx) firstReady(ids []int64) (int64, error) {
	states, err := c.states(ids)
	if err != nil {
		return 0, err
	}
	for _, id := range ids {
		if states[id] == api.StateReady {
			return id, nil
		}
	}
	return 0, nil
}

// claimNext hands out the first ready task, in rule 3's order, that passes two filters:
// a goal whose completion check this session may not run is left for another session,
// and a task this session has just given up is not handed straight back. What was
// passed over is reported. It is not repeat-safe on purpose: subagents share a session
// id and each needs its own task.
func (c *opCtx) claimNext(a *api.ClaimArgs, ttl int64, labels []string) (*api.ClaimResult, error) {
	res := &api.ClaimResult{}
	check := ""
	// consider reports whether the session may have this ready task.
	consider := func(r queueRow) (bool, error) {
		goal, err := c.hasChildren(r.ID)
		if err != nil {
			return false, err
		}
		kind := ""
		if goal {
			did, err := c.workedUnder(r.ID, c.meta.Session)
			if err != nil {
				return false, err
			}
			switch {
			case did == 0:
				kind = api.CheckIndependent
			case a.SelfCheck:
				kind = api.CheckSelf
			default:
				skip(res, r.ID, skipDidChildren)
				return false, nil
			}
		}
		last, err := c.lastBounce(r.ID)
		if err != nil {
			return false, err
		}
		if last != nil && last.gaveUp(c.meta.Session) {
			skip(res, r.ID, skipReleased)
			return false, nil
		}
		check = kind
		return true, nil
	}

	var picked int64
	var w *walk
	if len(labels) > 0 {
		// With a label filter the candidates are few and known up front: no walk.
		rows, err := c.readyAmong(labels)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			ok, err := consider(r)
			if err != nil {
				return nil, err
			}
			if ok {
				picked = r.ID
				break
			}
		}
	} else {
		var err error
		if w, err = c.newWalk(); err != nil {
			return nil, err
		}
		for {
			r, more, err := w.next()
			if err != nil {
				return nil, err
			}
			if !more {
				break
			}
			ok, err := consider(r)
			if err != nil {
				return nil, err
			}
			if ok {
				picked = r.ID
				break
			}
		}
	}

	if picked == 0 {
		// Nothing to hand out is not an error: say where the live work is instead.
		var counts api.QueueCounts
		if w != nil {
			var err error
			if counts, err = w.finish(); err != nil {
				return nil, err
			}
		} else {
			q, err := c.queue()
			if err != nil {
				return nil, err
			}
			counts = q.Counts
		}
		res.Queue = &counts
		var err error
		if res.Held, err = c.heldByOthers(3); err != nil {
			return nil, err
		}
		if res.AlsoHeld, err = c.alsoHeld(0); err != nil {
			return nil, err
		}
		return res, nil
	}

	if err := c.name(picked); err != nil {
		return nil, err
	}
	if err := c.take(picked, ttl, claimData{TTL: ttl, Check: check, Next: true}); err != nil {
		return nil, err
	}
	out, err := c.claimResult(picked, check, a.MaxTokens)
	if err != nil {
		return nil, err
	}
	out.Skipped = res.Skipped
	return out, nil
}

// readyAmong returns the ready tasks that carry one of the labels, in hand-out order.
func (c *opCtx) readyAmong(labels []string) ([]queueRow, error) {
	set, err := c.labelled(labels)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(set))
	for id := range set {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	urg, err := c.urgency()
	if err != nil {
		return nil, err
	}
	var out []queueRow
	for len(ids) > 0 {
		n := min(len(ids), 500)
		in, args := inList(ids[:n])
		ids = ids[n:]
		rows, err := collect(c, func(s scanner) (queueRow, error) {
			var r queueRow
			err := s.Scan(&r.ID, &r.Priority, &r.Created, &r.State)
			return r, err
		}, `SELECT t.id, t.priority, t.created_at, s.state
		      FROM task t CROSS JOIN task_state s ON s.id = t.id
		     WHERE t.id IN (`+in+`) AND t.status = 'open'`, args...)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			if r.State == api.StateReady {
				r.Eff = effective(r.ID, r.Priority, urg)
				out = append(out, r)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].before(out[j]) })
	return out, nil
}

// heldByOthers lists up to n tasks that other sessions hold, most urgent first.
func (c *opCtx) heldByOthers(n int) ([]api.TaskSummary, error) {
	urg, err := c.urgency()
	if err != nil {
		return nil, err
	}
	rows, err := collect(c, func(s scanner) (queueRow, error) {
		var r queueRow
		err := s.Scan(&r.ID, &r.Priority, &r.Created)
		return r, err
	}, `SELECT id, priority, created_at FROM task INDEXED BY task_status
	     WHERE status = 'active' AND claim_session <> ?`, c.meta.Session)
	if err != nil {
		return nil, err
	}
	for i := range rows {
		rows[i].Eff = effective(rows[i].ID, rows[i].Priority, urg)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].before(rows[j]) })
	if len(rows) > n {
		rows = rows[:n]
	}
	ids := make([]int64, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	return c.summaries(ids)
}

// skip records a ready task that claim --next passed over, and why.
func skip(res *api.ClaimResult, task int64, reason string) {
	if len(res.Skipped) < maxSkipped {
		res.Skipped = append(res.Skipped, api.Skipped{ID: ref(task), Reason: reason})
	}
}
