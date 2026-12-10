package core

import (
	"fmt"

	"github.com/ostrenkiy/tq/internal/api"
)

// noHandoffNote is the text of the note the tool writes when a session ends while
// holding a task it wrote no handoff for.
const noHandoffNote = "ended without handoff"

// sessionEnd releases every claim of the calling session (rule 2), whatever reason the
// harness gives: a session id nobody will use again must not sit on a task until its
// claim expires. A session that comes back with the same id takes its tasks back
// (resume) and the release is forgiven (rule 6). A task whose holder wrote no handoff
// note during this claim gets an automatic one, so the next session can tell an
// unfinished task from an untouched one.
func (c *opCtx) sessionEnd(a *api.SessionEndArgs) (*api.SessionEndResult, error) {
	res := &api.SessionEndResult{Released: []api.ReleasedClaim{}}
	held, err := collect(c, scanTask, `SELECT `+taskCols+` FROM task WHERE claim_session = ? ORDER BY id`, c.meta.Session)
	if err != nil {
		return nil, err
	}
	me := short(c.meta.Session)
	for _, t := range held {
		// "During this claim" is decided by event id: a handoff note whose event came
		// after the event that recorded the claim.
		claimed, _, err := c.currentClaim(t.ID)
		if err != nil {
			return nil, err
		}
		handoff, err := c.exists(`SELECT 1 FROM event e CROSS JOIN note n ON n.id = e.note_id
		                           WHERE e.task_id = ? AND e.id > ? AND e.session = ?
		                             AND n.kind = 'handoff' AND n.auto = 0 LIMIT 1`, t.ID, claimed, c.meta.Session)
		if err != nil {
			return nil, err
		}
		d := releaseData{Reason: reasonSessionEnd, Hook: line(a.Reason, 40), Handoff: handoff}
		summary := fmt.Sprintf("released at session end by %s, with a handoff", me)
		if !handoff {
			if d.Note, err = c.writeNote(t.ID, api.NoteHandoff, noHandoffNote, true); err != nil {
				return nil, err
			}
			summary = fmt.Sprintf("released at session end by %s, without a handoff", me)
		}
		if _, err := c.release(t, d, summary); err != nil {
			return nil, err
		}
		res.Released = append(res.Released, api.ReleasedClaim{Task: ref(t.ID), Handoff: handoff})
	}
	return res, nil
}
