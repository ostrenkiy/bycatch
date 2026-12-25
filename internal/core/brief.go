package core

import (
	"errors"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/rank"
	"github.com/ostrenkiy/bycatch/internal/store"
)

// A brief is everything a session with no memory needs to pick a task up: the task, the
// goals above it, what it waits on and what waits on it, the questions and their
// answers, the notes, the few lessons that match, and who held it before. show returns
// one, and claim returns the same one for the task it hands out.

const (
	// defaultBriefTokens is the budget of a brief when the caller sets none.
	defaultBriefTokens = 1500
	// Loading caps, applied before the budget: a goal with a thousand children or a
	// task with years of history must not make show slow. What they leave out is
	// counted in Omitted like everything else.
	maxHistoryLoaded = 20
	maxLinkedLoaded  = 50
	maxLessons       = 3
	// What the budget's cut order keeps (DESIGN section 5, show).
	keepHistory   = 3
	keepNotes     = 3
	keepLinked    = 10
	noteBodyLimit = 300
	// The start of a task's why always stays: cutting "the tail" must leave a head.
	keepWhy = 200
)

// historyOps are the events a brief's history shows: every change of who holds the task
// and every return from closed. Parking, splitting and a failed check end a claim just
// as a release does; an undo reopens just as a reopen does.
var historyOps = []string{evClaim, evRelease, evExpire, evPark, evSplit, evCheckFailed, evReopen, evUndo}

// checkBriefArgs refuses a token budget or a notes argument that no brief can be built
// with.
func checkBriefArgs(task int64, maxTokens, notes int) error {
	switch {
	case maxTokens < 0:
		return usage("a token budget cannot be negative").Hint("leave --max-tokens out for the default of %d", defaultBriefTokens)
	case notes < -1:
		return usage("--notes takes a count or \"all\"").Hint("%s", cmd("show", ref(task), "--notes", "all"))
	}
	return nil
}

// brief builds the brief of a task within a token budget. notes is the caller's notes
// argument: 0 for the default, a positive number to list at most that many, -1 to list
// all of them and exempt them from the budget.
func (c *opCtx) brief(t *taskRow, maxTokens, notes int) (*api.Brief, error) {
	if err := checkBriefArgs(t.ID, maxTokens, notes); err != nil {
		return nil, err
	}
	if maxTokens == 0 {
		maxTokens = defaultBriefTokens
	}
	var om api.Omitted
	b := &api.Brief{}

	d, err := c.detail(t)
	if err != nil {
		return nil, err
	}
	b.Task = *d

	if b.Goals, err = c.goals(t.ID); err != nil {
		return nil, err
	}
	for _, l := range []struct {
		into  *[]api.TaskSummary
		query string
	}{
		{&b.BlockedBy, `SELECT b.id FROM link l CROSS JOIN task b ON b.id = l.src
		                 WHERE l.kind = 'blocks' AND l.dst = ?1
		                 ORDER BY b.status IN ('open','active') DESC, b.id`},
		{&b.Blocks, `SELECT d.id FROM link l CROSS JOIN task d ON d.id = l.dst
		              WHERE l.kind = 'blocks' AND l.src = ?1
		              ORDER BY d.status IN ('open','active') DESC, d.id`},
		{&b.Children, `SELECT id FROM task INDEXED BY task_parent WHERE parent_id = ?1
		                ORDER BY status IN ('open','active') DESC, id`},
		{&b.Related, `SELECT o.id FROM (SELECT dst AS id FROM link WHERE kind = 'related' AND src = ?1
		                                 UNION
		                                 SELECT src FROM link WHERE kind = 'related' AND dst = ?1) r
		               CROSS JOIN task o ON o.id = r.id
		               ORDER BY o.status IN ('open','active') DESC, o.id`},
	} {
		ids, err := c.ints(l.query, t.ID)
		if err != nil {
			return nil, err
		}
		if len(ids) > maxLinkedLoaded {
			om.Links += len(ids) - maxLinkedLoaded
			ids = ids[:maxLinkedLoaded]
		}
		if *l.into, err = c.summaries(ids); err != nil {
			return nil, err
		}
	}

	// Open questions and answered ones with their answers; a withdrawn question was
	// moot and says nothing about the task.
	if b.Questions, err = c.questions(`q.task_id = ? AND q.status IN ('open','answered')`, t.ID); err != nil {
		return nil, err
	}

	if b.Notes, err = c.notes(t.ID); err != nil {
		return nil, err
	}
	if notes > 0 {
		kept := keepNewest(b.Notes, notes)
		om.Notes += len(b.Notes) - len(kept)
		b.Notes = kept
	}

	if b.Lessons, err = c.lessonsFor(draftFrom(t, d.Keywords, d.Labels, d.Paths), maxLessons); err != nil {
		return nil, err
	}

	and, args := opFilter(historyOps)
	history, err := c.taskEvents(t.ID, and, true, maxHistoryLoaded, args...)
	if err != nil {
		return nil, err
	}
	for _, ev := range history {
		b.History = append(b.History, ev.api())
	}
	if len(history) == maxHistoryLoaded {
		total, err := c.getInt(`SELECT count(*) FROM event INDEXED BY event_task WHERE task_id = ? AND `+and,
			append([]any{t.ID}, args...)...)
		if err != nil {
			return nil, err
		}
		om.History += int(total) - len(history)
	}

	fitBrief(b, maxTokens, notes == -1, &om)
	if om != (api.Omitted{}) {
		b.Omitted = &om
	}
	return b, nil
}

// goals returns the ancestors of a task, nearest first, each with its own criteria: a
// session works toward the goal, not just the task.
func (c *opCtx) goals(task int64) ([]api.GoalRef, error) {
	ids, err := c.ancestors(task)
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	rows, err := c.tasksByID(ids)
	if err != nil {
		return nil, err
	}
	in, args := inList(ids)
	crit := map[int64][]api.Criterion{}
	crows, err := c.q.QueryContext(c.ctx,
		`SELECT task_id, pos, text FROM criterion WHERE task_id IN (`+in+`) ORDER BY task_id, pos`, args...)
	if err != nil {
		return nil, err
	}
	defer crows.Close()
	for crows.Next() {
		var id int64
		var k api.Criterion
		if err := crows.Scan(&id, &k.N, &k.Text); err != nil {
			return nil, err
		}
		crit[id] = append(crit[id], k)
	}
	if err := crows.Err(); err != nil {
		return nil, err
	}
	var out []api.GoalRef
	for _, id := range ids {
		if g := rows[id]; g != nil {
			out = append(out, api.GoalRef{ID: ref(id), Title: g.Title, Status: g.Status, Why: g.Why, DoneWhen: crit[id]})
		}
	}
	return out, nil
}

// draftFrom describes a stored task to the ranker.
func draftFrom(t *taskRow, keywords, labels, paths []string) rank.Draft {
	return rank.Draft{Title: t.Title, Why: t.Why, Keywords: keywords, Labels: labels, Paths: paths, Parent: t.Parent, Exclude: t.ID}
}

// draftOf loads a stored task's tags and describes it to the ranker.
func (c *opCtx) draftOf(t *taskRow) (rank.Draft, error) {
	tags, err := c.allTags(t.ID)
	return draftFrom(t, tags["keyword"], tags["label"], tags["path"]), err
}

// lessonsFor returns the few unsuperseded lessons that bear on a draft, best first, as
// the ranker sees it. show and the session briefing surface them.
//
// Lessons are an aid. A ranker that fails to name any costs a brief its lessons and
// nothing else: a task must not become impossible to show, to claim or to start a
// session on because the match of its lessons broke. Only the store being busy, or the
// caller's time running out, is passed on, as it is from every other statement.
func (c *opCtx) lessonsFor(d rank.Draft, limit int) ([]api.Lesson, error) {
	ids, err := c.hub.opts.Ranker.Lessons(c.ctx, c.q, d, limit)
	if err != nil {
		var ae *api.Error
		if err = store.Classify(c.ctx, err); errors.As(err, &ae) {
			return nil, err
		}
		return nil, nil
	}
	return c.matchingLessons(ids, limit)
}

// matchingLessons loads the lessons a ranker picked, best first, at most limit of them.
// A ranker promises unsuperseded lessons; a superseded one is dropped here all the same,
// because showing a lesson that was replaced is worse than showing one fewer.
func (c *opCtx) matchingLessons(ids []int64, limit int) ([]api.Lesson, error) {
	all, err := c.lessons(ids)
	if err != nil {
		return nil, err
	}
	var out []api.Lesson
	for _, l := range all {
		if l.SupersededBy == "" && len(out) < limit {
			out = append(out, l)
		}
	}
	return out, nil
}

// protectedNote is the index of the note that is never cut: the latest handoff an actor
// wrote. It is what the next session resumes from. -1 when there is none.
func protectedNote(notes []api.Note) int {
	for i, n := range notes {
		if n.Kind == api.NoteHandoff && !n.Auto {
			return i
		}
	}
	return -1
}

// keepNewest keeps the n newest notes (the list is newest first) and, wherever it is,
// the protected handoff.
func keepNewest(notes []api.Note, n int) []api.Note {
	if len(notes) <= n {
		return notes
	}
	keep := protectedNote(notes)
	out := append([]api.Note(nil), notes[:n]...)
	if keep >= n {
		out = append(out, notes[keep])
	}
	return out
}

// briefSize is the size of a brief in bytes of text: the sum over its text fields. The
// budget is this divided by four, counted here so that text, JSON and HTTP output get
// the same cut.
func briefSize(b *api.Brief) int {
	n := len(b.Task.Title) + len(b.Task.Why) + len(b.Task.Outcome) + len(b.Task.Evidence)
	for _, k := range b.Task.DoneWhen {
		n += len(k.Text)
	}
	for _, list := range [][]string{b.Task.Labels, b.Task.Paths, b.Task.Keywords, b.Task.Aliases} {
		for _, v := range list {
			n += len(v)
		}
	}
	for _, g := range b.Goals {
		n += len(g.Title) + len(g.Why)
		for _, k := range g.DoneWhen {
			n += len(k.Text)
		}
	}
	for _, list := range [][]api.TaskSummary{b.BlockedBy, b.Blocks, b.Children, b.Related} {
		for _, s := range list {
			n += len(s.Title) + len(s.Outcome)
		}
	}
	for _, q := range b.Questions {
		n += len(q.Text) + len(q.Answer)
	}
	for _, note := range b.Notes {
		n += len(note.Body)
	}
	for _, l := range b.Lessons {
		n += len(l.Body)
	}
	for _, e := range b.History {
		n += len(e.Summary)
	}
	return n
}

// fitBrief cuts a brief down to its budget, in the fixed order of DESIGN section 5, and
// stops as soon as it fits. The title, the criteria, the questions with their answers
// and the latest handoff an actor wrote are never cut. A brief that is still over
// budget after the last step is returned as it is.
func fitBrief(b *api.Brief, maxTokens int, notesExempt bool, om *api.Omitted) {
	limit := maxTokens * 4
	over := func() bool { return briefSize(b) > limit }

	// 1. Notes the tool wrote itself.
	if over() && !notesExempt {
		kept := b.Notes[:0:0]
		for _, n := range b.Notes {
			if n.Auto {
				om.Notes++
				continue
			}
			kept = append(kept, n)
		}
		b.Notes = kept
	}
	// 2. History beyond the three newest lines.
	if over() && len(b.History) > keepHistory {
		om.History += len(b.History) - keepHistory
		b.History = b.History[:keepHistory]
	}
	// 3. Lessons beyond three.
	if over() && len(b.Lessons) > maxLessons {
		om.Lessons += len(b.Lessons) - maxLessons
		b.Lessons = b.Lessons[:maxLessons]
	}
	// 4. Notes beyond the three newest.
	if over() && !notesExempt && len(b.Notes) > keepNotes {
		kept := keepNewest(b.Notes, keepNotes)
		om.Notes += len(b.Notes) - len(kept)
		b.Notes = kept
	}
	// 5. Linked-task lists beyond ten each.
	if over() {
		for _, list := range []*[]api.TaskSummary{&b.BlockedBy, &b.Blocks, &b.Children, &b.Related} {
			if len(*list) > keepLinked {
				om.Links += len(*list) - keepLinked
				*list = (*list)[:keepLinked]
			}
		}
	}
	// 6. The why of the ancestors; their titles and criteria stay.
	if over() {
		for i := range b.Goals {
			if b.Goals[i].Why != "" {
				b.Goals[i].Why = ""
				om.WhyCut = true
			}
		}
	}
	// 7. The bodies of the other notes.
	if over() && !notesExempt {
		keep := protectedNote(b.Notes)
		for i := range b.Notes {
			if i == keep {
				continue
			}
			if body, cut := cutMarked(b.Notes[i].Body, noteBodyLimit); cut {
				b.Notes[i].Body, b.Notes[i].Cut = body, true
			}
		}
	}
	// 8. The tail of the task's own why. The mark that says it was cut counts too.
	if excess := briefSize(b) - limit; excess > 0 {
		keep := max(len(b.Task.Why)-excess-len(cutMark), keepWhy)
		if keep < len(b.Task.Why) {
			b.Task.Why = cutBytes(b.Task.Why, keep)
			om.WhyCut = true
		}
	}
}

// cutMark ends a text that was shortened.
const cutMark = "…"

// cutBytes shortens s to at most max bytes plus the mark, without splitting a character.
func cutBytes(s string, max int) string {
	if len(s) <= max {
		return s
	}
	end := 0
	for i := range s {
		if i > max {
			break
		}
		end = i
	}
	return s[:end] + cutMark
}
