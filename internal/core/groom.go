package core

import (
	"fmt"
	"sort"

	"github.com/ostrenkiy/bycatch/internal/api"
)

// Grooming: what is wrong with the backlog, as findings (DESIGN section 5). Three kinds
// an agent can put right with ordinary commands: pairs filed apart although the
// duplicate check found them alike, open tasks without a criterion, and live tasks whose
// parent was canceled. Two kinds wait on a person and are only reported: tasks the retry
// cap holds, and questions nobody has answered for three days. A clean backlog is one
// with none of the first three; the session briefing shows that count, and the digest
// lists the stuck tasks, so all three operations read the findings from here.

const (
	// defaultGroomLimit is how many findings groom lists when the caller sets no limit.
	defaultGroomLimit = 20
	// oldQuestionAge is how long a question may stay open before grooming reports it.
	oldQuestionAge = 3 * 24 * 3600
)

// suspectPair is two live tasks that were filed apart although the duplicate check
// found a strong match (add --new), and that nobody has linked as related since.
type suspectPair struct {
	Earlier, Later int64
}

// orphan is a live task whose parent was canceled. Into is the task the parent was
// merged into, or 0 when it was plainly canceled.
type orphan struct {
	Task, Parent, Into int64
}

// fixable holds the findings an agent can fix.
type fixable struct {
	Pairs   []suspectPair
	Bare    []int64 // open tasks with no criterion, in the order of the queue pass
	Orphans []orphan
}

func (f *fixable) total() int { return len(f.Pairs) + len(f.Bare) + len(f.Orphans) }

// sqlSuspectPairs reads the suspect table, which holds only pairs someone filed with
// --new over a strong match, and keeps the pairs that are still a finding: both tasks
// live and no related link between them. A related link is stored once, lower id first.
const sqlSuspectPairs = `
SELECT s.other_id, s.task_id
  FROM suspect s CROSS JOIN task b ON b.id = s.task_id CROSS JOIN task a ON a.id = s.other_id
 WHERE b.status IN ('open','active') AND a.status IN ('open','active')
   AND NOT EXISTS (SELECT 1 FROM link l
                    WHERE l.kind = 'related' AND l.src = MIN(s.task_id, s.other_id)
                      AND l.dst = MAX(s.task_id, s.other_id))
 ORDER BY s.task_id, s.other_id`

// sqlOrphans starts from the canceled tasks, through the status index, and probes each
// for live children: canceled tasks are few and nearly all of them have none.
const sqlOrphans = `
SELECT c.id, p.id, COALESCE(p.dup_of, 0)
  FROM task p INDEXED BY task_status CROSS JOIN task c INDEXED BY task_parent ON c.parent_id = p.id
 WHERE p.status = 'canceled' AND c.status IN ('open','active')
 ORDER BY c.id`

// fixable finds what an agent can fix. The tasks without a criterion come from the one
// pass over the open tasks (c.queue), so an operation that also lists the queue, as the
// session briefing does, still passes over them once.
func (c *opCtx) fixable() (*fixable, error) {
	q, err := c.queue()
	if err != nil {
		return nil, err
	}
	f := &fixable{Bare: q.Bare}
	if f.Pairs, err = collect(c, func(s scanner) (suspectPair, error) {
		var p suspectPair
		err := s.Scan(&p.Earlier, &p.Later)
		return p, err
	}, sqlSuspectPairs); err != nil {
		return nil, err
	}
	if f.Orphans, err = collect(c, func(s scanner) (orphan, error) {
		var o orphan
		err := s.Scan(&o.Task, &o.Parent, &o.Into)
		return o, err
	}, sqlOrphans); err != nil {
		return nil, err
	}
	return f, nil
}

// personFiled returns which of the given tasks a person filed, or an agent filed on a
// person's behalf.
func (c *opCtx) personFiled(ids []int64) (map[int64]bool, error) {
	out := map[int64]bool{}
	err := eachChunk(ids, func(part []int64) error {
		in, args := inList(part)
		found, err := c.ints(`SELECT id FROM task WHERE id IN (`+in+`) AND (origin_kind = 'person' OR origin_for IS NOT NULL)`, args...)
		for _, id := range found {
			out[id] = true
		}
		return err
	})
	return out, err
}

// pending is a question that needs a person now, with the number of live tasks that
// cannot be ready until it is answered.
type pending struct {
	questionRow
	Blocks int
}

// holdsTask reports whether the question is the retry cap holding its task: the task is
// then stuck, in the words of the task_state view.
func (p pending) holdsTask() bool {
	return p.Source == api.QuestionSourceRetryCap && p.TaskStatus == api.StatusOpen
}

// sqlNeedsPerson is the open_questions view read from the tables: unanswered, and about
// no task or about a live one. It has no ORDER BY: the rows are few and are sorted
// here, which leaves the planner no reason to walk every question ever asked in id
// order instead of using the index on the status. The index is named all the same, so
// that no statistics left in the file can talk the planner into reading every question.
const sqlNeedsPerson = questionCols + ` FROM question q INDEXED BY question_open LEFT JOIN task t ON t.id = q.task_id
 WHERE q.status = 'open' AND (q.task_id IS NULL OR t.status IN ('open','active'))`

// needsPerson loads the questions that need a person now, oldest first, each with its
// impact. Grooming, the digest and the session briefing all start from this list.
func (c *opCtx) needsPerson() ([]pending, error) {
	rows, err := collect(c, scanQuestion, sqlNeedsPerson)
	if err != nil {
		return nil, err
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].ID < rows[j].ID })
	var tasks []int64
	seen := map[int64]bool{}
	for _, r := range rows {
		if r.Task != 0 && !seen[r.Task] {
			seen[r.Task] = true
			tasks = append(tasks, r.Task)
		}
	}
	impact, err := c.impact(tasks)
	if err != nil {
		return nil, err
	}
	out := make([]pending, len(rows))
	for i, r := range rows {
		out[i] = pending{questionRow: r, Blocks: impact[r.Task]}
	}
	return out, nil
}

// asQuestions turns pending questions into their api shape, ordered for a person: the
// ones that hold up the most work first, then the oldest.
func asQuestions(ps []pending) []api.Question {
	out := make([]api.Question, len(ps))
	for i, p := range ps {
		out[i] = p.api(p.Blocks)
	}
	mostBlocking(out)
	return out
}

// stuckReason says in words why the retry cap holds a task: how it bounced.
func (c *opCtx) stuckReason(task int64) (string, error) {
	bs, err := c.bounces(task)
	if err != nil {
		return "", err
	}
	return tallyBounces(bs).inWords(), nil
}

func checkGroom(a *api.GroomArgs) error {
	if a.Limit < 0 {
		return usage("a limit cannot be negative").Hint("leave --limit out for the default of %d", defaultGroomLimit)
	}
	return nil
}

// groom lists the findings: those an agent can fix first, which make up Total, then
// those that wait on a person, which count in Waiting only. Limit bounds the list, not
// the counts.
func (c *opCtx) groom(a *api.GroomArgs) (*api.GroomResult, error) {
	if err := checkGroom(a); err != nil {
		return nil, err
	}
	room := a.Limit
	if room == 0 {
		room = defaultGroomLimit
	}
	// take says how many of n findings still fit in the list.
	take := func(n int) int {
		k := min(n, room)
		room -= k
		return k
	}

	fix, err := c.fixable()
	if err != nil {
		return nil, err
	}
	pend, err := c.needsPerson()
	if err != nil {
		return nil, err
	}
	var stuck, old []pending
	for _, p := range pend {
		switch {
		case p.holdsTask():
			stuck = append(stuck, p)
		case p.Source != api.QuestionSourceRetryCap && c.now-p.AskedAt >= oldQuestionAge:
			old = append(old, p)
		}
	}
	res := &api.GroomResult{Findings: []api.Finding{}, Total: fix.total(), Waiting: len(stuck) + len(old)}

	// Duplicates: the pair, later task last, with both titles: the reader has to judge
	// whether they are the same work.
	pairs := fix.Pairs[:take(len(fix.Pairs))]
	var ids []int64
	for _, p := range pairs {
		ids = append(ids, p.Earlier, p.Later)
	}
	rows, err := c.tasksByID(ids)
	if err != nil {
		return nil, err
	}
	for _, p := range pairs {
		earlier, later := ref(p.Earlier), ref(p.Later)
		res.Findings = append(res.Findings, api.Finding{
			Kind: api.FindingDuplicates,
			IDs:  []string{earlier, later},
			Reason: fmt.Sprintf("%s %s was filed as new work although it looks like %s %s",
				later, quoted(rows[p.Later].Title, 60), earlier, quoted(rows[p.Earlier].Title, 60)),
			Suggest: []string{cmd("cancel", later, "--dup-of", earlier), cmd("update", later, "--related", earlier)},
		})
	}

	// No criteria: the tasks a person filed first. A person's one-line filing is the
	// one that waits unnoticed.
	byPerson, err := c.personFiled(fix.Bare)
	if err != nil {
		return nil, err
	}
	bare := make([]int64, 0, len(fix.Bare))
	for _, id := range fix.Bare {
		if byPerson[id] {
			bare = append(bare, id)
		}
	}
	for _, id := range fix.Bare {
		if !byPerson[id] {
			bare = append(bare, id)
		}
	}
	bare = bare[:take(len(bare))]
	if rows, err = c.tasksByID(bare); err != nil {
		return nil, err
	}
	for _, id := range bare {
		reason := "no done-when, so it is never handed out"
		if t := rows[id]; t.filedByPerson() {
			who := t.OriginFor
			if who == "" {
				who = t.OriginActor
			}
			reason += "; filed by " + line(who, 40)
		}
		res.Findings = append(res.Findings, api.Finding{
			Kind: api.FindingNoCriteria, IDs: []string{ref(id)}, Reason: reason,
			Suggest: []string{cmd("update", ref(id), "--done-when", someText)},
		})
	}

	// Orphaned: where the parent was merged away and the survivor is live, moving the
	// task under the survivor is the first thing to consider, where that is possible.
	orphans := fix.Orphans[:take(len(fix.Orphans))]
	ids = ids[:0]
	for _, o := range orphans {
		if o.Into != 0 {
			ids = append(ids, o.Into)
		}
	}
	if rows, err = c.tasksByID(ids); err != nil {
		return nil, err
	}
	for _, o := range orphans {
		id := ref(o.Task)
		f := api.Finding{Kind: api.FindingOrphaned, IDs: []string{id}}
		if o.Into != 0 {
			f.Reason = fmt.Sprintf("parent %s was merged into %s", ref(o.Parent), ref(o.Into))
			// Offered only when the command would run: the survivor may be the orphan
			// itself or a task under it (a goal merged into its own child).
			if s := rows[o.Into]; s != nil && s.live() {
				loop, err := c.wouldLoop(o.Into, o.Task)
				if err != nil {
					return nil, err
				}
				if !loop {
					f.Suggest = append(f.Suggest, cmd("update", id, "--parent", ref(o.Into)))
				}
			}
		} else {
			why, err := c.cancelReason(o.Parent)
			if err != nil {
				return nil, err
			}
			f.Reason = fmt.Sprintf("parent %s canceled", ref(o.Parent))
			if why != "" {
				f.Reason += ": " + line(why, 80)
			}
		}
		f.Suggest = append(f.Suggest, cmd("update", id, "--parent", "none"), cmd("cancel", id, "--reason", someText))
		res.Findings = append(res.Findings, f)
	}

	// Waiting on a person. Nothing here is for an agent to fix: the one suggestion shows
	// the question.
	for _, p := range stuck[:take(len(stuck))] {
		reason, err := c.stuckReason(p.Task)
		if err != nil {
			return nil, err
		}
		res.Findings = append(res.Findings, api.Finding{
			Kind: api.FindingStuck, IDs: []string{ref(p.Task)}, Reason: reason,
			Suggest: []string{cmd("show", qref(p.ID))}, WaitingOn: qref(p.ID),
		})
	}
	for _, p := range old[:take(len(old))] {
		reason := plural(int((c.now-p.AskedAt)/86400), "day", "days")
		if p.Task != 0 {
			reason += fmt.Sprintf(", blocks %d", p.Blocks)
		} else {
			reason += ", about no task"
		}
		res.Findings = append(res.Findings, api.Finding{
			Kind: api.FindingOldQuestion, IDs: []string{qref(p.ID)}, Reason: reason,
			Suggest: []string{cmd("show", qref(p.ID))}, WaitingOn: qref(p.ID),
		})
	}
	return res, nil
}
