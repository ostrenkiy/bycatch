package core

import (
	"sort"

	"github.com/ostrenkiy/bycatch/internal/api"
)

// This file loads rows in the shapes api.go defines. Every operation, also the ones
// added later (groom, digest, prime, export), reads tasks, questions, notes and lessons
// through these functions, so the shapes cannot drift between commands.
//
// Single tasks are read from the task table plus task_state for the ids at hand, never
// through the tasks or ready views: those evaluate the urgency closure over the whole
// store for one row.

// taskRow is one row of the task table. NULL columns arrive as zero values: an id of 0
// and an empty session both mean "none".
type taskRow struct {
	ID            int64
	Title         string
	Why           string
	Status        string
	Priority      int
	Parent        int64
	DupOf         int64
	OriginKind    string
	OriginActor   string
	OriginFor     string
	OriginSession string
	OriginTask    int64
	ClaimSession  string
	ClaimActor    string
	ClaimedAt     int64
	ClaimTTL      int64
	ClaimExpires  int64
	Outcome       string
	Evidence      string
	ClosedBy      string
	CreatedAt     int64
	UpdatedAt     int64
	ClosedAt      int64
}

const taskCols = `id, title, why, status, priority, COALESCE(parent_id, 0), COALESCE(dup_of, 0),
	origin_kind, origin_actor, COALESCE(origin_for, ''), origin_session, COALESCE(origin_task, 0),
	COALESCE(claim_session, ''), COALESCE(claim_actor, ''), COALESCE(claimed_at, 0), COALESCE(claim_ttl, 0),
	COALESCE(claim_expires, 0), COALESCE(outcome, ''), COALESCE(evidence, ''), COALESCE(closed_by, ''),
	created_at, updated_at, COALESCE(closed_at, 0)`

func scanTask(s scanner) (*taskRow, error) {
	t := &taskRow{}
	err := s.Scan(&t.ID, &t.Title, &t.Why, &t.Status, &t.Priority, &t.Parent, &t.DupOf,
		&t.OriginKind, &t.OriginActor, &t.OriginFor, &t.OriginSession, &t.OriginTask,
		&t.ClaimSession, &t.ClaimActor, &t.ClaimedAt, &t.ClaimTTL, &t.ClaimExpires,
		&t.Outcome, &t.Evidence, &t.ClosedBy, &t.CreatedAt, &t.UpdatedAt, &t.ClosedAt)
	return t, err
}

// live means open or active; closed means done or canceled.
func (t *taskRow) live() bool   { return t.Status == api.StatusOpen || t.Status == api.StatusActive }
func (t *taskRow) closed() bool { return !t.live() }

// filedByPerson is rule 7's test: a person filed it, or an agent did on a person's behalf.
func (t *taskRow) filedByPerson() bool {
	return t.OriginKind == api.KindPerson || t.OriginFor != ""
}

// lastActive is when the holder last gave a sign of life: any operation of the holder
// that names the task renews the claim, so the last renewal is expiry minus the TTL.
func (t *taskRow) lastActive() int64 { return t.ClaimExpires - t.ClaimTTL }

// task loads one task, or fails with not_found.
func (c *opCtx) task(id int64) (*taskRow, error) {
	rows, err := collect(c, scanTask, `SELECT `+taskCols+` FROM task WHERE id = ?`, id)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, noSuchTask(id)
	}
	return rows[0], nil
}

// taskArg parses a task id from an operation's arguments and records that the caller
// named it, which renews the caller's claim on it (rule 2).
func (c *opCtx) taskArg(s string) (int64, error) {
	_, id, err := api.ParseID(s, api.PrefixTask)
	if err != nil {
		return 0, err
	}
	return id, c.name(id)
}

// taskArgs parses a list of task ids, dropping repeats.
func (c *opCtx) taskArgs(list []string) ([]int64, error) {
	var out []int64
	seen := map[int64]bool{}
	for _, s := range list {
		id, err := c.taskArg(s)
		if err != nil {
			return nil, err
		}
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out, nil
}

// name records that the caller named a task, by id or by implication (the one task it
// holds, the task a report was filed from). In a write operation the caller's claim on
// it is renewed at once, so everything the operation reads afterwards shows the new
// expiry; a read operation's names were renewed before its read transaction began.
func (c *opCtx) name(id int64) error {
	for _, n := range c.named {
		if n == id {
			return nil
		}
	}
	c.named = append(c.named, id)
	if c.tx == nil {
		return nil
	}
	return c.renew([]int64{id})
}

// tasksByID loads several tasks; ids that do not exist are absent from the map.
func (c *opCtx) tasksByID(ids []int64) (map[int64]*taskRow, error) {
	out := make(map[int64]*taskRow, len(ids))
	err := eachChunk(ids, func(part []int64) error {
		in, args := inList(part)
		rows, err := collect(c, scanTask, `SELECT `+taskCols+` FROM task WHERE id IN (`+in+`)`, args...)
		for _, t := range rows {
			out[t.ID] = t
		}
		return err
	})
	return out, err
}

// pairs runs a query that yields two columns and calls fn for each row.
func pairs[A, B any](c *opCtx, fn func(A, B), query string, args ...any) error {
	rows, err := c.q.QueryContext(c.ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var a A
		var b B
		if err := rows.Scan(&a, &b); err != nil {
			return err
		}
		fn(a, b)
	}
	return rows.Err()
}

// states returns the derived state of each task, from the task_state view.
func (c *opCtx) states(ids []int64) (map[int64]string, error) {
	out := make(map[int64]string, len(ids))
	err := eachChunk(ids, func(part []int64) error {
		in, args := inList(part)
		return pairs(c, func(id int64, state string) { out[id] = state },
			`SELECT id, state FROM task_state WHERE id IN (`+in+`)`, args...)
	})
	return out, err
}

// state returns the derived state of one task.
func (c *opCtx) state(id int64) (string, error) {
	m, err := c.states([]int64{id})
	return m[id], err
}

// tagsOf returns the tags of one kind for each task, in a stable order.
func (c *opCtx) tagsOf(ids []int64, kind string) (map[int64][]string, error) {
	out := map[int64][]string{}
	err := eachChunk(ids, func(part []int64) error {
		in, args := inList(part)
		return pairs(c, func(id int64, v string) { out[id] = append(out[id], v) },
			`SELECT task_id, value FROM tag WHERE task_id IN (`+in+`) AND kind = ? ORDER BY task_id, value`,
			append(args, kind)...)
	})
	return out, err
}

// summaries loads the one-line form of each task, in the order of ids. Ids that do not
// exist are left out. The effective priority comes from the operation's single
// evaluation of task_urgency.
func (c *opCtx) summaries(ids []int64) ([]api.TaskSummary, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := c.tasksByID(ids)
	if err != nil {
		return nil, err
	}
	return c.summariesOf(ids, rows)
}

func (c *opCtx) summariesOf(ids []int64, rows map[int64]*taskRow) ([]api.TaskSummary, error) {
	states, err := c.states(ids)
	if err != nil {
		return nil, err
	}
	labels, err := c.tagsOf(ids, "label")
	if err != nil {
		return nil, err
	}
	urg, err := c.inherited(ids)
	if err != nil {
		return nil, err
	}
	out := make([]api.TaskSummary, 0, len(ids))
	for _, id := range ids {
		t := rows[id]
		if t == nil {
			continue
		}
		out = append(out, c.toSummary(t, states[id], labels[id], urg))
	}
	return out, nil
}

// summary loads the one-line form of one task that is known to exist.
func (c *opCtx) summary(id int64) (api.TaskSummary, error) {
	list, err := c.summaries([]int64{id})
	if err != nil {
		return api.TaskSummary{}, err
	}
	if len(list) == 0 {
		return api.TaskSummary{}, noSuchTask(id)
	}
	return list[0], nil
}

func (c *opCtx) toSummary(t *taskRow, state string, labels []string, urg map[int64]int) api.TaskSummary {
	s := api.TaskSummary{
		ID:                ref(t.ID),
		Title:             t.Title,
		Status:            t.Status,
		State:             state,
		Priority:          t.Priority,
		EffectivePriority: effective(t.ID, t.Priority, urg),
		Parent:            ref(t.Parent),
		Labels:            labels,
		FiledByPerson:     t.filedByPerson(),
		Outcome:           t.Outcome,
		CreatedAt:         unix(t.CreatedAt),
	}
	if t.ClaimSession != "" {
		s.Claim = &api.Claim{
			Session:   t.ClaimSession,
			Actor:     t.ClaimActor,
			ClaimedAt: unix(t.ClaimedAt),
			ExpiresAt: unix(t.ClaimExpires),
			Yours:     t.ClaimSession == c.meta.Session,
		}
	}
	if t.ClosedAt != 0 {
		at := unix(t.ClosedAt)
		s.ClosedAt = &at
	}
	return s
}

// inherited returns the priorities the given tasks inherit from live tasks that wait on
// them, for effective(). An operation that lists the queue has evaluated task_urgency
// for the whole store and that answer is used. An operation that shows a handful of
// tasks does not pay for the whole closure: it walks up from just those tasks, which
// costs as much as they have waiters. The property tests hold both to the view.
func (c *opCtx) inherited(ids []int64) (map[int64]int, error) {
	if c.urgSet {
		return c.urg, nil
	}
	if c.inh == nil {
		c.inh, c.inhDone = map[int64]int{}, map[int64]bool{}
	}
	var need []int64
	for _, id := range ids {
		if !c.inhDone[id] {
			c.inhDone[id] = true
			need = append(need, id)
		}
	}
	err := eachChunk(need, func(part []int64) error {
		in, args := inList(part)
		return pairs(c, func(id int64, p int) { c.inh[id] = p }, sqlInherited(in), args...)
	})
	return c.inh, err
}

// effective is rule 3's effective priority: the task's own, or the more urgent one it
// inherits from a live task that waits on it.
func effective(id int64, own int, urg map[int64]int) int {
	if p, ok := urg[id]; ok && p < own {
		return p
	}
	return own
}

// detail loads the full record of one task.
func (c *opCtx) detail(t *taskRow) (*api.TaskDetail, error) {
	sum, err := c.summariesOf([]int64{t.ID}, map[int64]*taskRow{t.ID: t})
	if err != nil {
		return nil, err
	}
	d := &api.TaskDetail{
		TaskSummary: sum[0],
		Why:         t.Why,
		Origin: api.Origin{
			Kind: t.OriginKind, Actor: t.OriginActor, For: t.OriginFor,
			Session: t.OriginSession, Task: ref(t.OriginTask),
		},
		DupOf:     ref(t.DupOf),
		Evidence:  t.Evidence,
		ClosedBy:  t.ClosedBy,
		UpdatedAt: unix(t.UpdatedAt),
	}
	if d.DoneWhen, err = c.criteria(t.ID); err != nil {
		return nil, err
	}
	tags, err := c.allTags(t.ID)
	if err != nil {
		return nil, err
	}
	d.Paths, d.Keywords, d.Aliases = tags["path"], tags["keyword"], tags["alias"]
	bs, err := c.bounces(t.ID)
	if err != nil {
		return nil, err
	}
	d.Bounces = len(bs)
	return d, nil
}

func (c *opCtx) criteria(task int64) ([]api.Criterion, error) {
	return collect(c, func(s scanner) (api.Criterion, error) {
		var k api.Criterion
		err := s.Scan(&k.N, &k.Text)
		return k, err
	}, `SELECT pos, text FROM criterion WHERE task_id = ? ORDER BY pos`, task)
}

// allTags returns a task's tags by kind (label, path, keyword, alias).
func (c *opCtx) allTags(task int64) (map[string][]string, error) {
	out := map[string][]string{}
	err := pairs(c, func(kind, v string) { out[kind] = append(out[kind], v) },
		`SELECT kind, value FROM tag WHERE task_id = ? ORDER BY kind, value`, task)
	return out, err
}

// ---------------------------------------------------------------------------------------
// Notes and lessons
// ---------------------------------------------------------------------------------------

type noteRow struct {
	ID           int64
	Task         int64
	Kind         string
	Body         string
	LessonKind   string
	SupersededBy int64
	Auto         bool
	Actor        string
	ActorKind    string
	Session      string
	CreatedAt    int64
}

const noteCols = `id, COALESCE(task_id, 0), kind, body, COALESCE(lesson_kind, ''), COALESCE(superseded_by, 0),
                  auto, actor, actor_kind, session, created_at`

func scanNote(s scanner) (noteRow, error) {
	var n noteRow
	err := s.Scan(&n.ID, &n.Task, &n.Kind, &n.Body, &n.LessonKind, &n.SupersededBy, &n.Auto,
		&n.Actor, &n.ActorKind, &n.Session, &n.CreatedAt)
	return n, err
}

func (n noteRow) api() api.Note {
	return api.Note{
		ID: n.ID, Task: ref(n.Task), Kind: n.Kind, Body: n.Body, Auto: n.Auto,
		Actor: n.Actor, ActorKind: n.ActorKind, Session: n.Session, CreatedAt: unix(n.CreatedAt),
	}
}

// notes loads the notes of a task that are not lessons, newest first. Newest is by id.
func (c *opCtx) notes(task int64) ([]api.Note, error) {
	rows, err := collect(c, scanNote,
		`SELECT `+noteCols+` FROM note WHERE task_id = ? AND kind <> 'lesson' ORDER BY id DESC`, task)
	if err != nil {
		return nil, err
	}
	out := make([]api.Note, len(rows))
	for i, r := range rows {
		out[i] = r.api()
	}
	return out, nil
}

// lastActorNote returns the newest note of the given kinds that an actor wrote on a
// task (not one the tool wrote), or nil. The session briefing resumes from it.
func (c *opCtx) lastActorNote(task int64, kinds ...string) (*api.Note, error) {
	args := []any{task}
	for _, k := range kinds {
		args = append(args, k)
	}
	rows, err := collect(c, scanNote,
		`SELECT `+noteCols+` FROM note WHERE task_id = ? AND auto = 0 AND kind IN (`+placeholders(len(kinds))+`)
		  ORDER BY id DESC LIMIT 1`, args...)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	n := rows[0].api()
	return &n, nil
}

// lessons loads lessons by note id, in the order given. Ids that are not lessons are
// left out.
func (c *opCtx) lessons(ids []int64) ([]api.Lesson, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	in, args := inList(ids)
	rows, err := collect(c, scanNote, `SELECT `+noteCols+` FROM note WHERE kind = 'lesson' AND id IN (`+in+`)`, args...)
	if err != nil {
		return nil, err
	}
	byID := map[int64]noteRow{}
	for _, r := range rows {
		byID[r.ID] = r
	}
	tags := map[int64]map[string][]string{}
	trows, err := c.q.QueryContext(c.ctx,
		`SELECT note_id, kind, value FROM note_tag WHERE note_id IN (`+in+`) ORDER BY note_id, kind, value`, args...)
	if err != nil {
		return nil, err
	}
	defer trows.Close()
	for trows.Next() {
		var id int64
		var kind, v string
		if err := trows.Scan(&id, &kind, &v); err != nil {
			return nil, err
		}
		if tags[id] == nil {
			tags[id] = map[string][]string{}
		}
		tags[id][kind] = append(tags[id][kind], v)
	}
	if err := trows.Err(); err != nil {
		return nil, err
	}
	var out []api.Lesson
	for _, id := range ids {
		r, ok := byID[id]
		if !ok {
			continue
		}
		out = append(out, api.Lesson{
			ID: lref(r.ID), Kind: r.LessonKind, Body: r.Body, Task: ref(r.Task),
			Keywords: tags[id]["keyword"], Labels: tags[id]["label"], Paths: tags[id]["path"],
			SupersededBy: lref(r.SupersededBy), Actor: r.Actor, Session: r.Session,
			CreatedAt: unix(r.CreatedAt),
		})
	}
	return out, nil
}

// ---------------------------------------------------------------------------------------
// Questions
// ---------------------------------------------------------------------------------------

type questionRow struct {
	ID          int64
	Task        int64
	Kind        string
	Text        string
	Status      string
	Answer      string
	Source      string
	AskedBy     string
	AskedKind   string
	AskedSess   string
	AskedAt     int64
	AnsweredBy  string
	AnsweredFor string
	AnsweredAt  int64
	TaskTitle   string
	TaskStatus  string
}

const questionSelect = questionCols + ` FROM question q LEFT JOIN task t ON t.id = q.task_id`

// questionCols are the columns scanQuestion reads, from question q and its task t.
const questionCols = `SELECT q.id, COALESCE(q.task_id, 0), q.kind, q.text, q.status, COALESCE(q.answer, ''), q.source,
	q.asked_actor, q.asked_kind, q.asked_session, q.asked_at, COALESCE(q.answered_actor, ''),
	COALESCE(q.answered_for, ''), COALESCE(q.answered_at, 0), COALESCE(t.title, ''), COALESCE(t.status, '')`

func scanQuestion(s scanner) (questionRow, error) {
	var q questionRow
	err := s.Scan(&q.ID, &q.Task, &q.Kind, &q.Text, &q.Status, &q.Answer, &q.Source, &q.AskedBy, &q.AskedKind,
		&q.AskedSess, &q.AskedAt, &q.AnsweredBy, &q.AnsweredFor, &q.AnsweredAt, &q.TaskTitle, &q.TaskStatus)
	return q, err
}

// open is the one definition of a question that needs a person, the same as the
// open_questions view: unanswered, and its task (if it has one) is live. Nothing closes
// a question as a side effect; a task that closes only silences it.
func (q questionRow) open() bool {
	return q.Status == api.QuestionOpen &&
		(q.Task == 0 || q.TaskStatus == api.StatusOpen || q.TaskStatus == api.StatusActive)
}

func (q questionRow) api(blocks int) api.Question {
	out := api.Question{
		ID: qref(q.ID), Task: ref(q.Task), TaskTitle: q.TaskTitle, Kind: q.Kind, Text: q.Text,
		Status: q.Status, Open: q.open(), Answer: q.Answer, Source: q.Source, Blocks: blocks,
		AskedBy: q.AskedBy, AskedKind: q.AskedKind, AskedSession: q.AskedSess, AskedAt: unix(q.AskedAt),
		AnsweredBy: q.AnsweredBy, AnsweredFor: q.AnsweredFor,
	}
	if q.AnsweredAt != 0 {
		at := unix(q.AnsweredAt)
		out.AnsweredAt = &at
	}
	return out
}

// questions loads questions in their api shape, newest first, each with its impact
// count ("blocks N"). where is a condition over the question table aliased q.
func (c *opCtx) questions(where string, args ...any) ([]api.Question, error) {
	rows, err := collect(c, scanQuestion, questionSelect+` WHERE `+where+` ORDER BY q.id DESC`, args...)
	if err != nil {
		return nil, err
	}
	var tasks []int64
	seen := map[int64]bool{}
	for _, r := range rows {
		if r.open() && r.Task != 0 && !seen[r.Task] {
			seen[r.Task] = true
			tasks = append(tasks, r.Task)
		}
	}
	impact, err := c.impact(tasks)
	if err != nil {
		return nil, err
	}
	out := make([]api.Question, len(rows))
	for i, r := range rows {
		n := 0
		if r.open() {
			n = impact[r.Task]
		}
		out[i] = r.api(n)
	}
	return out, nil
}

// question loads one question, or fails with not_found.
func (c *opCtx) question(id int64) (*api.Question, error) {
	list, err := c.questions(`q.id = ?`, id)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, noSuchQuestion(id)
	}
	return &list[0], nil
}

// mostBlocking orders questions for a person: the ones that hold up the most work
// first, then the oldest.
func mostBlocking(qs []api.Question) {
	sort.SliceStable(qs, func(i, j int) bool {
		if qs[i].Blocks != qs[j].Blocks {
			return qs[i].Blocks > qs[j].Blocks
		}
		return questionNumber(qs[i].ID) < questionNumber(qs[j].ID)
	})
}

func questionNumber(id string) int64 {
	_, n, _ := api.ParseID(id, api.PrefixQuestion)
	return n
}
