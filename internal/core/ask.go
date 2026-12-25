package core

import (
	"fmt"

	"github.com/ostrenkiy/bycatch/internal/api"
)

var questionKinds = map[string]bool{
	api.QuestionKindQuestion: true, api.QuestionKindProblem: true, api.QuestionKindApproval: true,
}

// ask raises a question for a person and parks a task on it: the task leaves the ready
// queue until the question is answered, and the caller's claim on it is given back.
// Parking is not a bounce; the session did not fail, it needs a person.
func (c *opCtx) ask(a *api.AskArgs) (*api.AskResult, error) {
	text, err := multiLine("the question", a.Text)
	if err != nil {
		return nil, err
	}
	kind := a.Kind
	if kind == "" {
		kind = api.QuestionKindQuestion
	}
	switch {
	case text == "":
		return nil, usage("the question has no text").Hint("%s", cmd("ask", someTask, someText))
	case !questionKinds[kind]:
		return nil, usage("%q is not a kind of question", kind).Hint("the kinds are question, problem and approval")
	case a.General && a.Task != "":
		return nil, usage("--general asks about no task, but %s was named", a.Task).
			Hint("drop --general to park %s on the question", a.Task).
			Hint("drop the task to ask a general question")
	}

	// Which task: the one named; else the one task this session holds; else none.
	var t *taskRow
	switch {
	case a.General:
	case a.Task != "":
		id, err := c.taskArg(a.Task)
		if err != nil {
			return nil, err
		}
		if t, err = c.task(id); err != nil {
			return nil, err
		}
	default:
		held, err := c.heldBy(c.meta.Session)
		if err != nil {
			return nil, err
		}
		switch len(held) {
		case 0:
		case 1:
			if err := c.name(held[0]); err != nil {
				return nil, err
			}
			if t, err = c.task(held[0]); err != nil {
				return nil, err
			}
		default:
			e := usage("this session holds %d tasks (%s); say which one the question is about", len(held), refList(held, 5))
			for i, id := range held {
				if i == 2 {
					break
				}
				e.Hint("%s", cmd("ask", ref(id), someText))
			}
			return nil, e.Hint("for a question about none of them: %s", cmd("ask", someText, "--general"))
		}
	}
	if t != nil && t.closed() {
		// Reopening a done task needs the reason; undoing a cancel does not.
		reopen := cmd("reopen", ref(t.ID))
		if t.Status == api.StatusDone {
			reopen = cmd("reopen", ref(t.ID), "--because", someText)
		}
		return nil, conflict("%s is %s; a question on a closed task is never shown to anyone", ref(t.ID), t.Status).
			Hint("ask it without a task: %s", cmd("ask", someText, "--general")).
			Hint("%s makes the task live again first", reopen)
	}

	// The same question again on the same task is a retry, not a second question.
	var existing int64
	if t != nil {
		existing, err = c.getInt(`SELECT id FROM question WHERE status = 'open' AND task_id = ? AND text = ? ORDER BY id LIMIT 1`, t.ID, text)
	} else {
		existing, err = c.getInt(`SELECT id FROM question WHERE status = 'open' AND task_id IS NULL AND text = ? ORDER BY id LIMIT 1`, text)
	}
	if err != nil {
		return nil, err
	}
	res := &api.AskResult{}
	if t != nil {
		res.Parked = ref(t.ID)
	}
	if existing != 0 {
		// Nothing is asked twice, but the caller's claim is parked on the question
		// all the same: somebody else may have asked it while this session held the
		// task, and the task waits on a person either way.
		if t != nil && t.ClaimSession == c.meta.Session {
			c.touchedState()
			if err := c.giveBack(t, evPark, releaseData{Question: existing},
				fmt.Sprintf("parked by %s on %s", short(c.meta.Session), qref(existing))); err != nil {
				return nil, err
			}
			res.Released = true
			if err := c.exec(`UPDATE task SET updated_at = ? WHERE id = ?`, c.now, t.ID); err != nil {
				return nil, err
			}
		}
		q, err := c.question(existing)
		if err != nil {
			return nil, err
		}
		res.Question, res.Already = *q, true
		return res, nil
	}

	var taskID int64
	if t != nil {
		taskID = t.ID
	}
	c.touchedState()
	qid, err := c.insert(`INSERT INTO question(task_id, kind, text, status, source, asked_actor, asked_kind, asked_session, asked_at)
	                      VALUES(?, ?, ?, 'open', 'asked', ?, ?, ?, ?)`,
		nullID(taskID), kind, text, c.meta.Actor, c.meta.Kind, c.meta.Session, c.now)
	if err != nil {
		return nil, err
	}
	parked := t != nil && t.ClaimSession == c.meta.Session
	if _, err := c.event(eventSpec{
		Op: evAsk, Task: taskID, Question: qid,
		Summary: fmt.Sprintf("%s asked by %s: %s", qref(qid), short(c.meta.Session), line(text, 100)),
		Data:    askData{Kind: kind, Parked: parked},
	}); err != nil {
		return nil, err
	}
	if parked {
		if err := c.giveBack(t, evPark, releaseData{Question: qid},
			fmt.Sprintf("parked by %s on %s", short(c.meta.Session), qref(qid))); err != nil {
			return nil, err
		}
		res.Released = true
	}
	if t != nil {
		if err := c.exec(`UPDATE task SET updated_at = ? WHERE id = ?`, c.now, t.ID); err != nil {
			return nil, err
		}
	}
	q, err := c.question(qid)
	if err != nil {
		return nil, err
	}
	res.Question = *q
	return res, nil
}

// answer resolves a question. Questions exist so that a person looks, so an agent may
// only pass on a person's answer (--for) or retire a question that no longer matters
// (--withdraw). A problem the retry cap raised cannot be retired: the task stays held
// until a person says how to proceed.
func (c *opCtx) answer(a *api.AnswerArgs) (*api.AnswerResult, error) {
	_, qid, err := api.ParseID(a.Question, api.PrefixQuestion)
	if err != nil {
		return nil, err
	}
	rows, err := collect(c, scanQuestion, questionSelect+` WHERE q.id = ?`, qid)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, noSuchQuestion(qid)
	}
	q := rows[0]
	text, err := multiLine("the answer", a.Text)
	if err != nil {
		return nil, err
	}
	forWhom, err := personName(a.For)
	if err != nil {
		return nil, err
	}
	id := qref(qid)
	if text == "" && !a.Withdraw {
		return nil, usage("the answer has no text").Hint("%s", cmd("answer", id, someText))
	}
	result := func(already bool) (*api.AnswerResult, error) {
		out, err := c.question(qid)
		if err != nil {
			return nil, err
		}
		res := &api.AnswerResult{Question: *out, Already: already}
		if q.Task != 0 {
			sum, err := c.summary(q.Task)
			if err != nil {
				return nil, err
			}
			res.Task = &sum
		}
		return res, nil
	}

	switch q.Status {
	case api.QuestionAnswered:
		if !a.Withdraw && text == q.Answer {
			return result(true)
		}
		by := q.AnsweredBy
		if q.AnsweredFor != "" {
			by += " for " + q.AnsweredFor
		}
		return nil, conflict("%s was already answered by %s: %s", id, by, quoted(q.Answer, 120)).
			Hint("%s", cmd("show", id)).
			Hint("if that answer no longer holds, ask again: %s", cmd("ask", someText))
	case api.QuestionWithdrawn:
		if a.Withdraw {
			return result(true)
		}
		return nil, conflict("%s was withdrawn; it no longer wants an answer", id).
			Hint("%s", cmd("show", id)).
			Hint("if it matters after all, ask it again: %s", cmd("ask", someText))
	}

	status, op := api.QuestionAnswered, evAnswer
	switch {
	case a.Withdraw && q.Source == api.QuestionSourceRetryCap:
		e := refused("%s was raised by the retry cap and cannot be withdrawn: %s stays held until a person says how to proceed",
			id, ref(q.Task)).
			Hint("leave it for a person; %s takes other work meanwhile", cmd("claim", "--next"))
		return nil, e.Hint("if a person told you how to proceed, pass it on: %s", cmd("answer", id, someText, "--for", "NAME"))
	case a.Withdraw:
		status, op = api.QuestionWithdrawn, evWithdraw
	case !c.isPerson() && forWhom == "":
		e := refused("%s is a question for a person; an agent can pass an answer on but not give one", id).
			Hint("leave it for a person; %s takes other work meanwhile", cmd("claim", "--next")).
			Hint("if a person gave you the answer, pass it on: %s", cmd("answer", id, someText, "--for", "NAME"))
		if q.Source != api.QuestionSourceRetryCap {
			e.Hint("if the question no longer matters: %s", cmd("answer", id, "--withdraw", someText))
		}
		return nil, e
	}

	c.touchedState()
	if err := c.exec(`UPDATE question SET status = ?, answer = ?, answered_actor = ?, answered_for = ?, answered_at = ?
	                   WHERE id = ?`,
		status, nullable(text), c.meta.Actor, nullable(forWhom), c.now, qid); err != nil {
		return nil, err
	}
	summary := fmt.Sprintf("%s answered by %s", id, c.meta.Actor)
	if op == evWithdraw {
		summary = fmt.Sprintf("%s withdrawn by %s", id, short(c.meta.Session))
	}
	if forWhom != "" {
		summary += " for " + forWhom
	}
	if _, err := c.event(eventSpec{
		Op: op, Task: q.Task, Question: qid, Summary: summary,
		Data: answerData{For: forWhom, Source: q.Source},
	}); err != nil {
		return nil, err
	}
	if q.Task != 0 {
		if err := c.exec(`UPDATE task SET updated_at = ? WHERE id = ?`, c.now, q.Task); err != nil {
			return nil, err
		}
	}
	return result(false)
}
