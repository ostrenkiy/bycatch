package core

import (
	"fmt"

	"github.com/ostrenkiy/bycatch/internal/api"
)

var noteKinds = map[string]bool{
	api.NoteProgress: true, api.NoteHandoff: true, api.NoteDecision: true, api.NoteProblem: true, api.NoteLesson: true,
}

var lessonKinds = map[string]bool{api.LessonDecision: true, api.LessonGotcha: true, api.LessonHowTo: true}

// note appends a note. Notes are never edited. A handoff also gives the caller's claim
// back in the same transaction: a session that hands off has stopped, and a claim kept
// after that would lock the task until the session ends or the claim expires.
func (c *opCtx) note(a *api.NoteArgs) (*api.NoteResult, error) {
	kind := a.Kind
	if kind == "" {
		kind = api.NoteProgress
	}
	body, err := multiLine("the note", a.Body)
	switch {
	case err != nil:
		return nil, err
	case !noteKinds[kind]:
		return nil, usage("%q is not a kind of note", kind).
			Hint("the kinds are progress, handoff, decision, problem and lesson")
	case body == "":
		return nil, usage("the note has no text").Hint("%s", cmd("note", someTask, someText))
	}
	if kind == api.NoteLesson {
		return c.noteLesson(a, body)
	}
	if a.LessonKind != "" || a.Supersedes != "" || len(a.Keywords)+len(a.Labels)+len(a.Paths) > 0 {
		return nil, usage("keywords, labels, paths and --supersedes belong to lessons").
			Hint("to keep this as a lesson: %s", cmd("note", someText, "--lesson", "gotcha", "--keyword", "WORD"))
	}

	var id int64
	if a.Task != "" {
		id, err = c.taskArg(a.Task)
	} else {
		// A note of another kind than progress keeps its kind in the hints.
		var flags []string
		if kind != api.NoteProgress {
			flags = []string{"--" + kind}
		}
		id, err = c.theOneHeld("note", flags...)
	}
	if err != nil {
		return nil, err
	}
	t, err := c.task(id)
	if err != nil {
		return nil, err
	}
	noteID, err := c.writeNote(t.ID, kind, body, false)
	if err != nil {
		return nil, err
	}
	res := &api.NoteResult{NoteID: noteID, Task: ref(t.ID), Kind: kind}
	if kind == api.NoteHandoff && t.ClaimSession == c.meta.Session {
		q, err := c.release(t, releaseData{Reason: reasonHandoff, Note: noteID},
			fmt.Sprintf("released by %s with a handoff", short(c.meta.Session)))
		if err != nil {
			return nil, err
		}
		res.Released = true
		res.Raised = raised(res.Raised, q)
	}
	return res, nil
}

// writeNote stores a note on a task with its log entry, and returns the note's id.
// auto marks a note the tool wrote on its own, as opposed to an actor's words.
func (c *opCtx) writeNote(task int64, kind, body string, auto bool) (int64, error) {
	id, err := c.insert(`INSERT INTO note(task_id, kind, body, auto, actor, actor_kind, session, created_at)
	                     VALUES(?,?,?,?,?,?,?,?)`,
		task, kind, body, flag(auto), c.meta.Actor, c.meta.Kind, c.meta.Session, c.now)
	if err != nil {
		return 0, err
	}
	if err := c.exec(`UPDATE task SET updated_at = ? WHERE id = ?`, c.now, task); err != nil {
		return 0, err
	}
	summary := fmt.Sprintf("%s note by %s", kind, short(c.meta.Session))
	if auto {
		summary = fmt.Sprintf("automatic %s note: %s", kind, line(body, 80))
	}
	_, err = c.event(eventSpec{Op: evNote, Task: task, Note: id, Summary: summary, Data: noteData{Kind: kind, Auto: auto}})
	return id, err
}

// noteLesson stores a lesson: a note worth keeping beyond its task, with tags of its
// own, found later by the ranker. It may stand without a task. A lesson is never
// edited; a newer one supersedes it.
func (c *opCtx) noteLesson(a *api.NoteArgs, body string) (*api.NoteResult, error) {
	if !lessonKinds[a.LessonKind] {
		return nil, usage("a lesson is a decision, a gotcha or a howto, not %q", a.LessonKind).
			Hint("%s", cmd("note", someText, "--lesson", "gotcha"))
	}
	keywords, err := lineList("keyword", a.Keywords)
	if err != nil {
		return nil, err
	}
	labels, err := lineList("label", a.Labels)
	if err != nil {
		return nil, err
	}
	paths, err := lineList("path", a.Paths)
	if err != nil {
		return nil, err
	}

	// A lesson needs no task. Without one named it attaches to the single task the
	// session holds, if there is exactly one, and otherwise stands alone.
	var task int64
	if a.Task != "" {
		if task, err = c.taskArg(a.Task); err != nil {
			return nil, err
		}
		if _, err := c.task(task); err != nil {
			return nil, err
		}
	} else {
		held, err := c.heldBy(c.meta.Session)
		if err != nil {
			return nil, err
		}
		if len(held) == 1 {
			task = held[0]
			if err := c.name(task); err != nil {
				return nil, err
			}
		}
	}

	var old int64
	if a.Supersedes != "" {
		if _, old, err = api.ParseID(a.Supersedes, api.PrefixLesson); err != nil {
			return nil, err
		}
		var by int64
		found, err := c.get([]any{&by}, `SELECT COALESCE(superseded_by, 0) FROM note WHERE id = ? AND kind = 'lesson'`, old)
		if err != nil {
			return nil, err
		}
		if !found {
			return nil, noSuchLesson(old)
		}
		if by != 0 {
			return nil, conflict("%s is already superseded by %s", lref(old), lref(by)).
				Hint("supersede the newer one instead: --supersedes %s", lref(by)).
				Hint("%s", cmd("show", lref(by)))
		}
	}

	id, err := c.insert(`INSERT INTO note(task_id, kind, body, lesson_kind, auto, actor, actor_kind, session, created_at)
	                     VALUES(?, 'lesson', ?, ?, 0, ?, ?, ?, ?)`,
		nullID(task), body, a.LessonKind, c.meta.Actor, c.meta.Kind, c.meta.Session, c.now)
	if err != nil {
		return nil, err
	}
	for _, tags := range []struct {
		kind   string
		values []string
	}{{"keyword", keywords}, {"label", labels}, {"path", paths}} {
		for _, v := range tags.values {
			if err := c.exec(`INSERT OR IGNORE INTO note_tag(note_id, kind, value) VALUES(?,?,?)`, id, tags.kind, v); err != nil {
				return nil, err
			}
		}
	}
	if err := c.indexLesson(id); err != nil {
		return nil, err
	}
	if _, err := c.event(eventSpec{
		Op: evLesson, Task: task, Note: id,
		Summary: fmt.Sprintf("lesson %s (%s) by %s", lref(id), a.LessonKind, short(c.meta.Session)),
		Data:    lessonData{Lesson: id, Kind: a.LessonKind, Supersedes: old},
	}); err != nil {
		return nil, err
	}
	res := &api.NoteResult{NoteID: id, Task: ref(task), Kind: api.NoteLesson, Lesson: lref(id)}
	if old != 0 {
		if err := c.exec(`UPDATE note SET superseded_by = ? WHERE id = ?`, id, old); err != nil {
			return nil, err
		}
		if _, err := c.event(eventSpec{
			Op: evSupersede, Note: old,
			Summary: fmt.Sprintf("%s superseded by %s", lref(old), lref(id)),
			Data:    lessonData{Lesson: old, By: id},
		}); err != nil {
			return nil, err
		}
		res.Superseded = lref(old)
	}
	return res, nil
}
