package core

import (
	"fmt"

	"github.com/ostrenkiy/bycatch/internal/api"
)

// cancel cancels a task, or with DupOf merges it into another (rule 7). Both are logged
// with what reopen needs to undo them. On a task a person filed, an agent needs the
// name of the person who said so or a question a person answered: a guardrail and an
// audit trail, not access control.
func (c *opCtx) cancel(a *api.CancelArgs) (*api.CancelResult, error) {
	id, err := c.taskArg(a.Task)
	if err != nil {
		return nil, err
	}
	t, err := c.task(id)
	if err != nil {
		return nil, err
	}
	reason, err := multiLine("the reason", a.Reason)
	if err != nil {
		return nil, err
	}
	forWhom, err := personName(a.For)
	if err != nil {
		return nil, err
	}
	undo := cmd("reopen", ref(id))

	var s *taskRow
	if a.DupOf != "" {
		sid, err := c.taskArg(a.DupOf)
		if err != nil {
			return nil, err
		}
		if sid == id {
			return nil, usage("%s cannot be merged into itself", ref(id)).Hint("name the task that should survive")
		}
		if s, err = c.task(sid); err != nil {
			return nil, err
		}
	}
	switch {
	case reason == "" && s == nil:
		return nil, usage("say why %s is canceled, or which task it duplicates", ref(id)).
			Hint("%s", cmd("cancel", ref(id), "--reason", someText)).
			Hint("%s", cmd("cancel", ref(id), "--dup-of", someTask))
	case forWhom != "" && a.Confirmed != "":
		return nil, usage("--for and --confirmed are two ways to say the same thing; give one").
			Hint("--for NAME when a person told you; --confirmed Q-n when a person answered a question about it")
	}

	switch t.Status {
	case api.StatusCanceled:
		// A retry, or someone got there first: either way there is nothing to do.
		sum, err := c.summary(id)
		if err != nil {
			return nil, err
		}
		return &api.CancelResult{Task: sum, Already: true, MergedInto: ref(t.DupOf), Undo: undo}, nil
	case api.StatusDone:
		return nil, conflict("%s is done (%s); finished work is not canceled", ref(id), line(t.Outcome, 80)).
			Hint("if it is not finished after all: %s", cmd("reopen", ref(id), "--because", someText))
	}
	if s != nil {
		switch {
		case s.DupOf != 0:
			return nil, conflict("%s was itself merged into %s", ref(s.ID), ref(s.DupOf)).
				Hint("merge into the task that survived: %s", cmd("cancel", ref(id), "--dup-of", ref(s.DupOf)))
		case s.Status == api.StatusCanceled:
			return nil, conflict("%s is canceled; a task is merged into one that is live or done", ref(s.ID)).
				Hint("%s", cmd("cancel", ref(id), "--reason", someText)).
				Hint("%s undoes the cancel of %s first", cmd("reopen", ref(s.ID)), ref(s.ID))
		}
		if reason == "" {
			reason = "duplicate of " + ref(s.ID)
		}
	}

	// Rule 7's guard.
	var confirmed int64
	if a.Confirmed != "" {
		if confirmed, err = c.confirmedBy(a.Confirmed, t, s); err != nil {
			return nil, err
		}
	}
	if !c.isPerson() && t.filedByPerson() && forWhom == "" && confirmed == 0 {
		return nil, c.guardRefusal(t, s)
	}
	// Another session is working on it.
	if t.ClaimSession != "" && t.ClaimSession != c.meta.Session && !c.isPerson() && forWhom == "" {
		return nil, c.heldByOther(t).
			Hint("tell its holder why it should stop: %s", cmd("note", ref(id), "--problem", someText)).
			Hint("if a person told you to cancel it anyway, add --for NAME")
	}

	orphans, err := c.liveChildren(id)
	if err != nil {
		return nil, err
	}
	quiet, err := c.ints(`SELECT id FROM question WHERE task_id = ? AND status = 'open' ORDER BY id`, id)
	if err != nil {
		return nil, err
	}

	c.touched()
	var dupOf int64
	if s != nil {
		dupOf = s.ID
	}
	if err := c.exec(`UPDATE task SET status = 'canceled', dup_of = ?, closed_by = ?, closed_at = ?,
	                         claim_session = NULL, claim_actor = NULL, claimed_at = NULL, claim_ttl = NULL,
	                         claim_expires = NULL, updated_at = ?
	                   WHERE id = ?`, nullID(dupOf), c.meta.Session, c.now, c.now, id); err != nil {
		return nil, err
	}
	res := &api.CancelResult{Undo: undo}
	d := cancelData{Reason: reason, For: forWhom, Confirmed: confirmed, Status: t.Status, Holder: t.ClaimSession, Into: dupOf}
	op := evCancel
	summary := fmt.Sprintf("canceled by %s: %s", short(c.meta.Session), reason)
	if s != nil {
		op = evMerge
		summary = fmt.Sprintf("merged into %s by %s", ref(s.ID), short(c.meta.Session))
		if err := c.merge(t, s, &d, res); err != nil {
			return nil, err
		}
		res.MergedInto = ref(s.ID)
	}
	switch {
	case forWhom != "":
		summary += ", for " + forWhom
	case confirmed != 0:
		summary += ", confirmed by " + qref(confirmed)
	}
	if _, err := c.event(eventSpec{Op: op, Task: id, Question: confirmed, Note: d.Note, Summary: summary, Data: d}); err != nil {
		return nil, err
	}
	for _, o := range orphans {
		res.Orphans = append(res.Orphans, ref(o))
	}
	for _, q := range quiet {
		res.Questions = append(res.Questions, qref(q))
	}
	if res.Task, err = c.summary(id); err != nil {
		return nil, err
	}
	return res, nil
}

// merge moves to the surviving task what cannot be derived: the duplicate's title
// becomes an alias (so the next paraphrase still matches), a note records the merge,
// and tasks that waited on the duplicate now wait on the survivor. Tags are not copied
// and children are not moved: less to move is less to undo. A blocks link stays on the
// duplicate when it points at the survivor itself, when the survivor already has it,
// or when moving it would make a task wait on itself.
func (c *opCtx) merge(t, s *taskRow, d *cancelData, res *api.CancelResult) error {
	if t.Title != s.Title {
		added, err := c.addTags(s.ID, "alias", []string{t.Title})
		if err != nil {
			return err
		}
		if len(added) > 0 {
			d.Alias = t.Title
			res.Moved = append(res.Moved, "title, as an alias")
		}
	}
	blocked, err := c.dependents(t.ID)
	if err != nil {
		return err
	}
	for _, x := range blocked {
		why := ""
		if x == s.ID {
			why = "that is the surviving task itself"
		} else if has, err := c.exists(`SELECT 1 FROM link WHERE kind = 'blocks' AND src = ? AND dst = ?`, s.ID, x); err != nil {
			return err
		} else if has {
			why = ref(s.ID) + " blocks it already"
		} else if loop, err := c.wouldLoop(x, s.ID); err != nil {
			return err
		} else if loop {
			why = "moving it would make " + ref(x) + " wait on itself"
		}
		if why != "" {
			d.Left = append(d.Left, x)
			res.Left = append(res.Left, fmt.Sprintf("blocks %s (%s)", ref(x), why))
			continue
		}
		if err := c.exec(`DELETE FROM link WHERE kind = 'blocks' AND src = ? AND dst = ?`, t.ID, x); err != nil {
			return err
		}
		if err := c.exec(`INSERT INTO link(src, dst, kind) VALUES(?, ?, 'blocks')`, s.ID, x); err != nil {
			return err
		}
		d.Moved = append(d.Moved, x)
		res.Moved = append(res.Moved, "blocks "+ref(x))
	}
	if err := c.reindex(s.ID); err != nil {
		return err
	}
	body := fmt.Sprintf("merged %s: %s", ref(t.ID), t.Title)
	if t.Why != "" {
		body += " — " + t.Why
	}
	note, err := c.writeNote(s.ID, api.NoteProgress, fitStored(body), true)
	d.Note = note
	return err
}

// confirmedBy checks the question named with --confirmed: it must have been answered by
// or for a person (an agent cannot answer one otherwise, and a withdrawn question
// approves nothing), and be about no task or about one of the two tasks involved.
func (c *opCtx) confirmedBy(arg string, t, s *taskRow) (int64, error) {
	_, qid, err := api.ParseID(arg, api.PrefixQuestion)
	if err != nil {
		return 0, err
	}
	var task int64
	var status string
	found, err := c.get([]any{&task, &status}, `SELECT COALESCE(task_id, 0), status FROM question WHERE id = ?`, qid)
	if err != nil {
		return 0, err
	}
	if !found {
		return 0, noSuchQuestion(qid)
	}
	switch {
	case status == api.QuestionOpen:
		return 0, refused("%s has not been answered yet, so it confirms nothing", qref(qid)).
			Hint("wait for a person to answer it: %s", cmd("show", qref(qid))).
			Hint("if a person told you to, add --for NAME instead")
	case status == api.QuestionWithdrawn:
		return 0, refused("%s was withdrawn, not answered, so it confirms nothing", qref(qid)).
			Hint("ask for approval: %s", cmd("ask", ref(t.ID), "--approval", someText)).
			Hint("if a person told you to, add --for NAME instead")
	case task != 0 && task != t.ID && (s == nil || task != s.ID):
		return 0, refused("%s is about %s, not about %s", qref(qid), ref(task), ref(t.ID)).
			Hint("ask for approval of this cancel: %s", cmd("ask", ref(t.ID), "--approval", someText)).
			Hint("if a person told you to, add --for NAME instead")
	}
	return qid, nil
}

// guardRefusal is rule 7 refusing an agent that cancels or merges a task a person
// filed. Its hints put the step that respects the guard first: an approval that was
// already given, one that is already asked for, or asking for one. Naming the person
// who said so comes last.
func (c *opCtx) guardRefusal(t, s *taskRow) error {
	who := t.OriginFor
	if who == "" {
		who = t.OriginActor
	}
	e := refused("%s was filed by a person (%s); canceling or merging it needs a person's word", ref(t.ID), who)
	tasks := []any{t.ID}
	in := "?"
	if s != nil {
		tasks = append(tasks, s.ID)
		in = "?,?"
	}
	var qid, at int64
	var status string
	found, err := c.get([]any{&qid, &status, &at}, `SELECT id, status, asked_at FROM question INDEXED BY question_task
	     WHERE task_id IN (`+in+`) AND kind = 'approval' AND status <> 'withdrawn' ORDER BY id DESC LIMIT 1`, tasks...)
	if err != nil {
		return err
	}
	switch {
	case found && status == api.QuestionAnswered:
		e.Hint("%s was answered; if it approves this, rerun with --confirmed %s (%s shows the answer)",
			qref(qid), qref(qid), cmd("show", qref(qid)))
	case found:
		e.Hint("already asked: %s, %s ago; it waits for a person (%s)", qref(qid), about(c.now-at), cmd("show", qref(qid)))
	default:
		e.Hint("ask first: %s", cmd("ask", ref(t.ID), "--approval", someText))
	}
	return e.Hint("if a person told you to, add --for NAME")
}
