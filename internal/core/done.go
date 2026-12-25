package core

import (
	"fmt"
	"sort"

	"github.com/ostrenkiy/bycatch/internal/api"
)

// maxNowReady is how many newly ready tasks done reports.
const maxNowReady = 3

// done closes a task with a one-line outcome, written for a person, and the evidence
// for it. It is allowed on a task the session holds and on an open task nobody holds (a
// direct close, logged as such). Closing a goal is its completion check (rule 5).
// Nothing else needs writing: what waited on the task becomes ready by derivation
// (rule 4).
func (c *opCtx) done(a *api.DoneArgs) (*api.DoneResult, error) {
	id, err := c.taskArg(a.Task)
	if err != nil {
		return nil, err
	}
	t, err := c.task(id)
	if err != nil {
		return nil, err
	}
	outcome, err := oneLine("the outcome", a.Outcome, "put the detail in --evidence, or in a note first")
	if err != nil {
		return nil, err
	}
	evidence, err := multiLine("the evidence", a.Evidence)
	if err != nil {
		return nil, err
	}
	example := cmd("done", ref(id), "--outcome", `"what is true now, in one line"`, "--evidence", `"what proves it"`)
	switch {
	case outcome == "":
		return nil, usage("done needs an outcome: one line, written for a person, saying what is true now").Hint("%s", example)
	case evidence == "":
		return nil, usage("done needs evidence: what proves the outcome").Hint("%s", example)
	}

	switch t.Status {
	case api.StatusDone:
		if t.ClosedBy == c.meta.Session {
			// A retry by the session that closed it: nothing changes.
			sum, err := c.summary(id)
			if err != nil {
				return nil, err
			}
			res := &api.DoneResult{Task: sum, Already: true}
			if ev, err := c.latestEvent(id, evDone); err != nil {
				return nil, err
			} else if ev != nil {
				var d doneData
				if err := ev.decode(&d); err != nil {
					return nil, err
				}
				res.Check = d.Check
			}
			return res, nil
		}
		return nil, conflict("%s was already closed by session %s: %s", ref(id), short(t.ClosedBy), line(t.Outcome, 100)).
			Hint("%s", cmd("show", ref(id))).
			Hint("if it is not finished after all: %s", cmd("reopen", ref(id), "--because", someText))
	case api.StatusCanceled:
		reason, err := c.cancelReason(id)
		if err != nil {
			return nil, err
		}
		return nil, conflict("%s was canceled: %s", ref(id), line(reason, 100)).
			Hint("%s undoes the cancel; it can be closed as done after that", cmd("reopen", ref(id)))
	case api.StatusActive:
		if t.ClaimSession != c.meta.Session {
			return nil, c.heldByOther(t).
				Hint("%s", cmd("show", ref(id))).
				Hint("if the work is done, tell its holder in a note: %s", cmd("note", ref(id), someText))
		}
	}
	held := t.ClaimSession == c.meta.Session

	// A done task has no live children.
	kids, err := c.liveChildren(id)
	if err != nil {
		return nil, err
	}
	if len(kids) > 0 {
		e := conflict("%s has %s still open: %s", ref(id), plural(len(kids), "child", "children"), refList(kids, 5))
		if first, err := c.firstReady(kids); err != nil {
			return nil, err
		} else if first != 0 {
			e.Hint("%s is ready: %s", ref(first), cmd("claim", ref(first)))
		}
		return nil, e.Hint("%s", cmd("show", ref(kids[0]))).
			Hint("a child that is no longer needed: %s", cmd("cancel", ref(kids[0]), "--reason", someText))
	}

	// Rule 6. A task that keeps bouncing is held for a person: while its retry-cap
	// question is open an agent may not close it, because that would take the problem
	// out of the digest before anybody had seen it. A person closing it has seen it.
	if !c.isPerson() {
		var qid int64
		if found, err := c.get([]any{&qid}, `SELECT id FROM question
		     WHERE task_id = ? AND source = 'retry_cap' AND status = 'open' ORDER BY id LIMIT 1`, id); err != nil {
			return nil, err
		} else if found {
			return nil, refused("%s keeps bouncing, so it is held until a person answers %s; an agent cannot close it meanwhile",
				ref(id), qref(qid)).
				Hint("%s", cmd("show", qref(qid))).
				Hint("a person answers %s or closes %s; say what you found in a note: %s", qref(qid), ref(id), cmd("note", ref(id), someText)).
				Hint("%s takes the next ready task", cmd("claim", "--next"))
		}
	}

	// Rule 5. Closing a task that has children is its completion check, and the gate
	// is asked here and now even when the claim was taken as a check: a session that
	// held the goal as an independent check may have done one of its children since
	// (another session reopened the child meanwhile), and the log must not call that
	// close independent. A claim taken with --self-check carries its consent to done.
	check := ""
	if held {
		if check, err = c.claimCheck(id); err != nil {
			return nil, err
		}
	}
	override := cmd("done", ref(id), "--outcome", someText, "--evidence", someText, "--self-check")
	gate, err := c.checkGate(t, a.SelfCheck || check == api.CheckSelf, override)
	if err != nil {
		return nil, err
	}
	if gate != "" || check == "" {
		check = gate
	}

	// What waits on this task, noted before the write: the tasks it blocks, and its parent.
	waiters, err := c.dependents(id)
	if err != nil {
		return nil, err
	}
	if t.Parent != 0 {
		isBlocked := false
		for _, w := range waiters {
			isBlocked = isBlocked || w == t.Parent
		}
		if !isBlocked {
			waiters = append(waiters, t.Parent)
		}
	}

	c.touched()
	if err := c.exec(`UPDATE task SET status = 'done', outcome = ?, evidence = ?, closed_by = ?, closed_at = ?,
	                         claim_session = NULL, claim_actor = NULL, claimed_at = NULL, claim_ttl = NULL,
	                         claim_expires = NULL, updated_at = ?
	                   WHERE id = ?`, outcome, evidence, c.meta.Session, c.now, c.now, id); err != nil {
		return nil, err
	}
	summary := fmt.Sprintf("closed by %s: %s", short(c.meta.Session), outcome)
	if !held {
		summary = fmt.Sprintf("closed directly by %s, without a claim: %s", short(c.meta.Session), outcome)
	}
	switch check {
	case api.CheckIndependent:
		summary += " (completion check)"
	case api.CheckSelf:
		summary += " (completion check, as a self-check)"
	}
	if _, err := c.event(eventSpec{
		Op: evDone, Task: id, Summary: summary,
		Data: doneData{Outcome: outcome, Evidence: evidence, Direct: !held, Check: check},
	}); err != nil {
		return nil, err
	}

	res := &api.DoneResult{Check: check}
	if res.Task, err = c.summary(id); err != nil {
		return nil, err
	}
	sums, err := c.summaries(waiters)
	if err != nil {
		return nil, err
	}
	for _, s := range sums {
		// Each of these waited on the task a moment ago, so one that is ready now was
		// made ready by this close.
		if s.State == api.StateReady {
			res.NowReady = append(res.NowReady, s)
		}
	}
	sort.SliceStable(res.NowReady, func(i, j int) bool {
		x, y := res.NowReady[i], res.NowReady[j]
		if x.EffectivePriority != y.EffectivePriority {
			return x.EffectivePriority < y.EffectivePriority
		}
		if !x.CreatedAt.Equal(y.CreatedAt) {
			return x.CreatedAt.Before(y.CreatedAt)
		}
		return taskNumber(x.ID) < taskNumber(y.ID)
	})
	if len(res.NowReady) > maxNowReady {
		res.NowReady = res.NowReady[:maxNowReady]
	}
	return res, nil
}

func taskNumber(id string) int64 {
	_, n, _ := api.ParseID(id, api.PrefixTask)
	return n
}
