package core

import (
	"fmt"

	"github.com/ostrenkiy/bycatch/internal/api"
)

// reopen makes a closed task live again. A done task is sent back with the specific
// failure; a canceled one has its cancel or merge undone (rule 7). There is one verb for
// both, and the result of cancel prints the exact command.
func (c *opCtx) reopen(a *api.ReopenArgs) (*api.ReopenResult, error) {
	id, err := c.taskArg(a.Task)
	if err != nil {
		return nil, err
	}
	t, err := c.task(id)
	if err != nil {
		return nil, err
	}
	because, err := multiLine("the reason", a.Because)
	if err != nil {
		return nil, err
	}
	switch t.Status {
	case api.StatusDone:
		return c.reopenDone(t, because)
	case api.StatusCanceled:
		return c.undo(t, because)
	}
	return c.reopenLive(t)
}

// reopenLive answers a reopen of a task that is live already. It is a retry when the
// task's latest event is this session's own reopen, and then nothing changes. Anything
// else is a conflict rather than a silent success, because the text the caller gave
// would be lost: the hints say where to put it.
func (c *opCtx) reopenLive(t *taskRow) (*api.ReopenResult, error) {
	// The retry cap's own event may follow a reopen; it is not what was last done to
	// the task by anyone.
	rows, err := c.taskEvents(t.ID, `op <> 'retry_cap'`, true, 1)
	if err != nil {
		return nil, err
	}
	if len(rows) == 1 && rows[0].Session == c.meta.Session {
		retry := rows[0].Op == evUndo
		if rows[0].Op == evReopen {
			var d reopenData
			if err := rows[0].decode(&d); err != nil {
				return nil, err
			}
			retry = !d.Cascade
		}
		if retry {
			sum, err := c.summary(t.ID)
			if err != nil {
				return nil, err
			}
			return &api.ReopenResult{Task: sum, Already: true}, nil
		}
	}
	state, err := c.state(t.ID)
	if err != nil {
		return nil, err
	}
	e := conflict("%s is not closed (it is %s), so there is nothing to reopen", ref(t.ID), state)
	if t.ClaimSession == c.meta.Session {
		if check, err := c.claimCheck(t.ID); err != nil {
			return nil, err
		} else if check != "" {
			// The caller holds this goal for its completion check and found it wanting:
			// the way to say so is to reopen the child that is wrong, or to file what
			// is missing.
			kids, err := c.ints(`SELECT id FROM task INDEXED BY task_parent WHERE parent_id = ? AND status = 'done' ORDER BY id`, t.ID)
			if err != nil {
				return nil, err
			}
			if len(kids) > 0 {
				e.Hint("to fail the check, reopen the child that is wrong (%s): %s",
					refList(kids, 5), cmd("reopen", ref(kids[0]), "--because", someText))
			}
			e.Hint("or file what is missing: %s", cmd("add", someText, "--parent", ref(t.ID)))
		}
	}
	return nil, e.Hint("to record what is wrong with it: %s", cmd("note", ref(t.ID), "--problem", someText))
}

// reopenDone sends a done task back with the specific failure: the text becomes a
// problem note, the outcome and evidence are cleared (the event keeps them), and the
// reopen counts as a bounce (rule 6). If the caller holds an ancestor on a completion
// check, the check has failed (rule 5). Done ancestors become live again with it.
func (c *opCtx) reopenDone(t *taskRow, because string) (*api.ReopenResult, error) {
	if because == "" {
		return nil, usage("say what is wrong with %s: the next session starts from that", ref(t.ID)).
			Hint("%s", cmd("reopen", ref(t.ID), "--because", `"what failed, and how you saw it"`))
	}
	note, err := c.insert(`INSERT INTO note(task_id, kind, body, auto, actor, actor_kind, session, created_at)
	                       VALUES(?, 'problem', ?, 0, ?, ?, ?, ?)`,
		t.ID, because, c.meta.Actor, c.meta.Kind, c.meta.Session, c.now)
	if err != nil {
		return nil, err
	}
	if err := c.makeLive(t.ID); err != nil {
		return nil, err
	}
	if _, err := c.event(eventSpec{
		Op: evReopen, Task: t.ID, Note: note,
		Summary: fmt.Sprintf("reopened by %s: %s", short(c.meta.Session), because),
		Data: reopenData{Because: because, Outcome: t.Outcome, Evidence: t.Evidence, ClosedBy: t.ClosedBy,
			ClosedAt: t.ClosedAt, Note: note},
	}); err != nil {
		return nil, err
	}
	res := &api.ReopenResult{}
	q, err := c.bounced(t.ID)
	if err != nil {
		return nil, err
	}
	res.Raised = raised(res.Raised, q)
	if err := c.afterLive(t, because, res); err != nil {
		return nil, err
	}
	if res.Task, err = c.summary(t.ID); err != nil {
		return nil, err
	}
	return res, nil
}

// makeLive returns a closed task to open and unclaimed and clears what closing set.
func (c *opCtx) makeLive(task int64) error {
	c.touched()
	return c.exec(`UPDATE task SET status = 'open', outcome = NULL, evidence = NULL, closed_by = NULL, closed_at = NULL,
	                      dup_of = NULL, updated_at = ?
	                WHERE id = ?`, c.now, task)
}

// afterLive does what follows from a task becoming live again, whichever way it was
// closed: a completion check the caller holds on an ancestor fails, and done ancestors
// reopen so that each goal gets its check again.
func (c *opCtx) afterLive(t *taskRow, because string, res *api.ReopenResult) error {
	up, err := c.ancestors(t.ID)
	if err != nil {
		return err
	}
	rows, err := c.tasksByID(up)
	if err != nil {
		return err
	}
	// Rule 5: a failed check. Only a claim that was recorded as a completion check
	// counts; a session that merely holds an ancestor is not checking it.
	for _, id := range up {
		g := rows[id]
		if g == nil || g.ClaimSession != c.meta.Session {
			continue
		}
		check, err := c.claimCheck(id)
		if err != nil {
			return err
		}
		if check == "" {
			continue
		}
		why := fmt.Sprintf("%s reopened", ref(t.ID))
		if because != "" {
			why += ": " + because
		}
		q, err := c.failCheck(g, releaseData{Because: because, Reopened: t.ID}, why)
		if err != nil {
			return err
		}
		if res.CheckFailed == "" {
			res.CheckFailed = ref(id)
		}
		res.Raised = raised(res.Raised, q)
	}
	// The cascade: a done task has no live children, so each done ancestor reopens,
	// nearest first, up to the first one that is not done. This is not a bounce.
	for _, id := range up {
		g := rows[id]
		if g == nil || g.Status != api.StatusDone {
			break
		}
		if err := c.makeLive(id); err != nil {
			return err
		}
		if _, err := c.event(eventSpec{
			Op: evReopen, Task: id,
			Summary: fmt.Sprintf("reopened with %s by %s", ref(t.ID), short(c.meta.Session)),
			Data: reopenData{Cascade: true, From: t.ID, Outcome: g.Outcome, Evidence: g.Evidence,
				ClosedBy: g.ClosedBy, ClosedAt: g.ClosedAt},
		}); err != nil {
			return err
		}
		res.Reopened = append(res.Reopened, ref(id))
	}
	return nil
}

// undo reverses a cancel or a merge (rule 7), using what the cancel or merge event
// recorded. The task comes back open and unclaimed, whatever it was before: giving a
// session back a claim it lost long ago would help nobody.
func (c *opCtx) undo(t *taskRow, because string) (*api.ReopenResult, error) {
	var d cancelData
	var undone int64
	ev, err := c.latestEvent(t.ID, evCancel, evMerge)
	if err != nil {
		return nil, err
	}
	if ev != nil {
		undone = ev.ID
		if err := ev.decode(&d); err != nil {
			return nil, err
		}
	}
	res := &api.ReopenResult{Undid: evCancel}
	data := undoData{Undid: evCancel, Event: undone, Because: because}
	if err := c.makeLive(t.ID); err != nil {
		return nil, err
	}
	summary := fmt.Sprintf("cancel undone by %s", short(c.meta.Session))

	if s := d.Into; s != 0 {
		res.Undid, data.Undid, data.Into = evMerge, evMerge, s
		summary = fmt.Sprintf("merge into %s undone by %s", ref(s), short(c.meta.Session))
		// The alias goes, unless another report under the same title is still part of
		// the survivor: a task still merged into it, or a report folded into it with
		// add --dup-of. Those found the alias there and recorded none of their own;
		// so the last of them to be undone takes it away, whichever merge added it.
		alias := d.Alias
		if alias == "" {
			alias = t.Title
		}
		needed, err := c.aliasStillNeeded(s, t.ID, alias)
		if err != nil {
			return nil, err
		}
		if !needed {
			if _, err := c.dropTags(s, "alias", []string{alias}); err != nil {
				return nil, err
			}
		}
		// Each link the merge moved goes back, if the survivor still has it.
		for _, x := range d.Moved {
			n, err := c.execN(`DELETE FROM link WHERE kind = 'blocks' AND src = ? AND dst = ?`, s, x)
			if err != nil {
				return nil, err
			}
			if n == 0 {
				continue
			}
			if loop, err := c.wouldLoop(x, t.ID); err != nil {
				return nil, err
			} else if loop {
				return nil, conflict("undoing the merge would make %s wait on itself: %s blocks it again, and %s has come to wait on %s since",
					ref(x), ref(t.ID), ref(t.ID), ref(x)).
					Hint("drop the link from the surviving task first, then undo: %s", cmd("update", ref(s), "--no-blocks", ref(x))).
					Hint("%s shows what %s waits on", cmd("show", ref(t.ID)), ref(t.ID))
			}
			if err := c.exec(`INSERT OR IGNORE INTO link(src, dst, kind) VALUES(?, ?, 'blocks')`, t.ID, x); err != nil {
				return nil, err
			}
			data.Restored = append(data.Restored, x)
			res.Restored = append(res.Restored, "blocks "+ref(x))
		}
		if err := c.reindex(s); err != nil {
			return nil, err
		}
		note, err := c.writeNote(s, api.NoteProgress, fmt.Sprintf("merge of %s undone: %s is a task of its own again", ref(t.ID), ref(t.ID)), true)
		if err != nil {
			return nil, err
		}
		data.Note = note
	}
	if because != "" {
		summary += ": " + because
	}
	if _, err := c.event(eventSpec{Op: evUndo, Task: t.ID, Summary: summary, Data: data}); err != nil {
		return nil, err
	}
	if err := c.afterLive(t, because, res); err != nil {
		return nil, err
	}
	if res.Task, err = c.summary(t.ID); err != nil {
		return nil, err
	}
	return res, nil
}

// aliasStillNeeded reports whether a survivor's alias is the title of a report other
// than the given task that is still folded into it: a task merged into it, or a report
// added to it with --dup-of (the survivor's own add_dup events).
func (c *opCtx) aliasStillNeeded(survivor, except int64, alias string) (bool, error) {
	merged, err := c.exists(sqlMergedUnderTitle, survivor, except, alias)
	if err != nil || merged {
		return merged, err
	}
	folds, err := c.taskEvents(survivor, `op = 'add_dup'`, false, 0)
	if err != nil {
		return false, err
	}
	for _, ev := range folds {
		var d addDupData
		if err := ev.decode(&d); err != nil {
			return false, err
		}
		if d.Title == alias {
			return true, nil
		}
	}
	return false, nil
}

// sqlMergedUnderTitle finds a task, other than ?2, that is merged into ?1 and has the
// title ?3. No index leads from a survivor to what was merged into it, so this reads the
// canceled tasks, and only them; undoing a merge is rare enough for that.
const sqlMergedUnderTitle = `
SELECT 1 FROM task INDEXED BY task_status
 WHERE status = 'canceled' AND dup_of = ?1 AND id <> ?2 AND title = ?3 LIMIT 1`
