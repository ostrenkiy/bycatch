package core

import (
	"sort"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/store"
)

// export returns everything in the store: every task with its criteria, tags, links and
// notes, every question, every lesson and the whole event log, each in id order, so
// that the same store always gives the same document.
//
// It reads each table once, from end to end, and puts the records together in memory:
// loading ten thousand tasks one by one through the loaders show uses would be a hundred
// thousand statements. The records have the same shapes all the same; a test holds each
// exported task to what show reports for it.
func (c *opCtx) export(_ *api.ExportArgs) (*api.ExportResult, error) {
	res := &api.ExportResult{
		Project: c.proj.name, SchemaVersion: store.SchemaVersion, ExportedAt: unix(c.now),
		Tasks: []api.ExportTask{}, Questions: []api.Question{}, Lessons: []api.Lesson{}, Events: []api.Event{},
	}

	// Questions, with the impact of the ones that need a person.
	questions, err := collect(c, scanQuestion, questionSelect+` ORDER BY q.id`)
	if err != nil {
		return nil, err
	}
	capQuestion := map[int64]bool{} // the problems the retry cap raised
	var waitedOn []int64
	seen := map[int64]bool{}
	for _, q := range questions {
		capQuestion[q.ID] = q.Source == api.QuestionSourceRetryCap
		if q.open() && q.Task != 0 && !seen[q.Task] {
			seen[q.Task] = true
			waitedOn = append(waitedOn, q.Task)
		}
	}
	impact, err := c.impact(waitedOn)
	if err != nil {
		return nil, err
	}
	for _, q := range questions {
		n := 0
		if q.open() {
			n = impact[q.Task]
		}
		res.Questions = append(res.Questions, q.api(n))
	}

	// The log. Each task's bounce count is read from it as detail reads it for one
	// task: the unforgiven bounces after the answer to its last retry-cap problem.
	events, err := collect(c, scanEvent, `SELECT `+eventCols+` FROM event ORDER BY id`)
	if err != nil {
		return nil, err
	}
	turns := map[int64][]eventRow{} // per task: its claims and bounces since that answer
	for _, ev := range events {
		res.Events = append(res.Events, ev.api())
		switch ev.Op {
		case evAnswer:
			if capQuestion[ev.Question] {
				delete(turns, ev.Task)
			}
		case evClaim, evRelease, evExpire, evReopen, evCheckFailed:
			turns[ev.Task] = append(turns[ev.Task], ev)
		}
	}

	// Notes: those of a task go with the task, oldest first; lessons stand on their own.
	notes, err := collect(c, scanNote, `SELECT `+noteCols+` FROM note ORDER BY id`)
	if err != nil {
		return nil, err
	}
	noteTags := map[int64]map[string][]string{}
	if err := c.eachTag(`SELECT note_id, kind, value FROM note_tag ORDER BY note_id, kind, value`, noteTags); err != nil {
		return nil, err
	}
	taskNotes := map[int64][]api.Note{}
	for _, n := range notes {
		if n.Kind != api.NoteLesson {
			taskNotes[n.Task] = append(taskNotes[n.Task], n.api())
			continue
		}
		tags := noteTags[n.ID]
		res.Lessons = append(res.Lessons, api.Lesson{
			ID: lref(n.ID), Kind: n.LessonKind, Body: n.Body, Task: ref(n.Task),
			Keywords: tags["keyword"], Labels: tags["label"], Paths: tags["path"],
			SupersededBy: lref(n.SupersededBy), Actor: n.Actor, Session: n.Session, CreatedAt: unix(n.CreatedAt),
		})
	}

	// What hangs on the tasks.
	tags := map[int64]map[string][]string{}
	if err := c.eachTag(`SELECT task_id, kind, value FROM tag ORDER BY task_id, kind, value`, tags); err != nil {
		return nil, err
	}
	criteria := map[int64][]api.Criterion{}
	crows, err := c.q.QueryContext(c.ctx, `SELECT task_id, pos, text FROM criterion ORDER BY task_id, pos`)
	if err != nil {
		return nil, err
	}
	defer crows.Close()
	for crows.Next() {
		var task int64
		var k api.Criterion
		if err := crows.Scan(&task, &k.N, &k.Text); err != nil {
			return nil, err
		}
		criteria[task] = append(criteria[task], k)
	}
	if err := crows.Err(); err != nil {
		return nil, err
	}
	blocks, related := map[int64][]int64{}, map[int64][]int64{}
	lrows, err := c.q.QueryContext(c.ctx, `SELECT src, dst, kind FROM link ORDER BY kind, src, dst`)
	if err != nil {
		return nil, err
	}
	defer lrows.Close()
	for lrows.Next() {
		var src, dst int64
		var kind string
		if err := lrows.Scan(&src, &dst, &kind); err != nil {
			return nil, err
		}
		if kind == "blocks" {
			blocks[src] = append(blocks[src], dst)
		} else {
			// A related link has no direction: each side lists the other.
			related[src] = append(related[src], dst)
			related[dst] = append(related[dst], src)
		}
	}
	if err := lrows.Err(); err != nil {
		return nil, err
	}

	// Derived state and effective priority of every task: the task_state view read once
	// and the urgency closure evaluated once, which is all an operation is allowed.
	c.cost.Scans++
	states := map[int64]string{}
	if err := pairs(c, func(id int64, state string) { states[id] = state }, `SELECT id, state FROM task_state`); err != nil {
		return nil, err
	}
	urg, err := c.urgency()
	if err != nil {
		return nil, err
	}

	tasks, err := collect(c, scanTask, `SELECT `+taskCols+` FROM task ORDER BY id`)
	if err != nil {
		return nil, err
	}
	for _, t := range tasks {
		tg := tags[t.ID]
		all, forgiven, err := bouncesIn(turns[t.ID])
		if err != nil {
			return nil, err
		}
		bounces := 0
		for i := range all {
			if !forgiven[i] {
				bounces++
			}
		}
		out := api.ExportTask{
			TaskDetail: api.TaskDetail{
				TaskSummary: c.toSummary(t, states[t.ID], tg["label"], urg),
				Why:         t.Why,
				DoneWhen:    criteria[t.ID],
				Paths:       tg["path"],
				Keywords:    tg["keyword"],
				Aliases:     tg["alias"],
				Origin: api.Origin{
					Kind: t.OriginKind, Actor: t.OriginActor, For: t.OriginFor,
					Session: t.OriginSession, Task: ref(t.OriginTask),
				},
				DupOf:     ref(t.DupOf),
				Evidence:  t.Evidence,
				ClosedBy:  t.ClosedBy,
				Bounces:   bounces,
				UpdatedAt: unix(t.UpdatedAt),
			},
			Notes: taskNotes[t.ID],
		}
		for _, id := range blocks[t.ID] {
			out.Blocks = append(out.Blocks, ref(id))
		}
		others := related[t.ID]
		sort.Slice(others, func(i, j int) bool { return others[i] < others[j] })
		for _, id := range others {
			out.Related = append(out.Related, ref(id))
		}
		res.Tasks = append(res.Tasks, out)
	}
	return res, nil
}

// eachTag reads a whole tag table (owner, kind, value) into owner -> kind -> values.
func (c *opCtx) eachTag(query string, into map[int64]map[string][]string) error {
	rows, err := c.q.QueryContext(c.ctx, query)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var owner int64
		var kind, value string
		if err := rows.Scan(&owner, &kind, &value); err != nil {
			return err
		}
		if into[owner] == nil {
			into[owner] = map[string][]string{}
		}
		into[owner][kind] = append(into[owner][kind], value)
	}
	return rows.Err()
}
