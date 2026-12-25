package core

import (
	"errors"
	"fmt"
	"strconv"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/rank"
	"github.com/ostrenkiy/bycatch/internal/store"
)

// dupWindow is how long a closed task stays a duplicate candidate (rule 8): long enough
// to catch a regression filed as new work, short enough that old history does not stop
// every new report.
const dupWindow = 30 * 24 * 3600

// maxCandidates is how many likely duplicates a stopped add lists.
const maxCandidates = 3

const defaultPriority = 2

// add files a task (rule 8 decides whether it may). Exactly one of three things
// happens: the task is created; the report is folded into an existing task (--dup-of);
// or nothing is created and the likely duplicates are listed.
func (c *opCtx) add(a *api.AddArgs) (*api.AddResult, error) {
	title, err := oneLine("the title", a.Title, "put the rest in --why")
	switch {
	case err != nil:
		return nil, err
	case title == "":
		return nil, usage("a task needs a title").
			Hint("%s", cmd("add", `"what has to be done"`, "--done-when", `"how to tell that it is done"`))
	case a.New && a.DupOf != "":
		return nil, usage("--new and --dup-of contradict each other").
			Hint("use --dup-of when it is the same work as an existing task, --new when it is not")
	}
	why, err := multiLine("the why text", a.Why)
	if err != nil {
		return nil, err
	}
	priority := defaultPriority
	if a.Priority != nil {
		if priority = *a.Priority; priority < 0 || priority > 3 {
			return nil, usage("priority %d is out of range", priority).
				Hint("priorities run from 0 (most urgent) to 3; the default is %d", defaultPriority)
		}
	}
	doneWhen, err := textList("done-when", a.DoneWhen)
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
	keywords, err := lineList("keyword", a.Keywords)
	if err != nil {
		return nil, err
	}
	forWhom, err := personName(a.For)
	if err != nil {
		return nil, err
	}

	// Every task the report names must exist. Naming one also renews the caller's claim
	// on it.
	var parent *taskRow
	if a.Parent != "" {
		id, err := c.taskArg(a.Parent)
		if err != nil {
			return nil, err
		}
		if parent, err = c.task(id); err != nil {
			return nil, err
		}
	}
	blocks, err := c.blockTargets("--blocks", a.Blocks, 0)
	if err != nil {
		return nil, err
	}
	blockedBy, err := c.blockTargets("--blocked-by", a.BlockedBy, 0)
	if err != nil {
		return nil, err
	}
	related, err := c.existingTasks(a.Related)
	if err != nil {
		return nil, err
	}

	// The task this report comes from: the one named, else the one the session holds
	// (the most recently claimed if it holds several). The holder's claim is renewed:
	// filing a follow-up is a sign of life.
	var origin int64
	if a.While != "" {
		if origin, err = c.taskArg(a.While); err != nil {
			return nil, err
		}
		if _, err := c.task(origin); err != nil {
			return nil, err
		}
	} else {
		held, err := c.heldBy(c.meta.Session)
		if err != nil {
			return nil, err
		}
		if len(held) > 0 {
			origin = held[0]
			if err := c.name(origin); err != nil {
				return nil, err
			}
		}
	}

	report := report{
		title: title, why: why, doneWhen: doneWhen, priority: a.Priority, labels: labels, paths: paths,
		keywords: keywords, forWhom: forWhom, parent: parent, blocks: blocks, blockedBy: blockedBy, related: related,
	}
	if a.DupOf != "" {
		return c.addDup(a.DupOf, report)
	}

	if parent != nil && parent.closed() {
		return nil, closedParent(parent)
	}

	// Rule 8. The ranker proposes; the core drops what the report names itself and what
	// was merged away, and stops the add on any strong candidate the caller did not
	// acknowledge by name.
	draft := rank.Draft{Title: title, Why: why, Keywords: keywords, Labels: labels, Paths: paths}
	exclude := map[int64]bool{}
	if parent != nil {
		draft.Parent = parent.ID
		exclude[parent.ID] = true
		up, err := c.ancestors(parent.ID)
		if err != nil {
			return nil, err
		}
		for _, id := range up {
			exclude[id] = true
		}
	}
	for _, id := range append(append([]int64{}, blocks...), blockedBy...) {
		exclude[id] = true
	}
	strong, err := c.strongCandidates(draft, exclude)
	var unchecked *duplicateCheckFailed
	if errors.As(err, &unchecked) {
		// The check is a guard, and a guard that is out of order does not take the
		// backlog down with it: the caller is told, and --new, which says the report is
		// new work whatever the check would find, files it without one.
		if !a.New {
			return nil, unchecked.refusal()
		}
		strong, err = nil, nil
	}
	if err != nil {
		return nil, err
	}
	acknowledged := map[int64]bool{}
	for _, id := range related {
		acknowledged[id] = true
	}
	var unnamed []candidate
	for _, s := range strong {
		if !acknowledged[s.task.ID] {
			unnamed = append(unnamed, s)
		}
	}
	if len(unnamed) > 0 && !a.New {
		return nil, c.candidatesError(unnamed)
	}

	// Create it.
	c.touched()
	id, err := c.insert(`INSERT INTO task(title, why, priority, parent_id, origin_kind, origin_actor, origin_for,
	                                     origin_session, origin_task, created_at, updated_at)
	                     VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
		title, why, priority, parentID(parent), c.meta.Kind, c.meta.Actor, nullable(forWhom),
		c.meta.Session, nullID(origin), c.now, c.now)
	if err != nil {
		return nil, err
	}
	for i, text := range doneWhen {
		if err := c.exec(`INSERT INTO criterion(task_id, pos, text) VALUES(?,?,?)`, id, i+1, text); err != nil {
			return nil, err
		}
	}
	for _, tags := range []struct {
		kind   string
		values []string
	}{{"label", labels}, {"path", paths}, {"keyword", keywords}} {
		if _, err := c.addTags(id, tags.kind, tags.values); err != nil {
			return nil, err
		}
	}
	if err := c.reindex(id); err != nil {
		return nil, err
	}
	for _, dst := range blocks {
		if _, err := c.linkBlocks(id, dst); err != nil {
			return nil, err
		}
	}
	for _, src := range blockedBy {
		if _, err := c.linkBlocks(src, id); err != nil {
			return nil, err
		}
	}
	for _, other := range related {
		if _, err := c.linkRelated(id, other); err != nil {
			return nil, err
		}
	}
	res := &api.AddResult{}
	data := addData{Parent: parentID64(parent), For: forWhom, While: origin, Blocks: blocks, BlockedBy: blockedBy, Related: related}
	for _, s := range unnamed {
		// Filed although it looks like these: grooming reports each pair until it is
		// merged, linked as related, or one of the two closes.
		if err := c.exec(`INSERT OR IGNORE INTO suspect(task_id, other_id, score, at) VALUES(?,?,?,?)`,
			id, s.task.ID, s.match.Score, c.now); err != nil {
			return nil, err
		}
		data.Similar = append(data.Similar, s.task.ID)
		res.Similar = append(res.Similar, s.api)
	}
	summary := "filed by " + short(c.meta.Session)
	if forWhom != "" {
		summary += " for " + forWhom
	}
	if origin != 0 {
		summary += " while working on " + ref(origin)
	}
	if _, err := c.event(eventSpec{Op: evAdd, Task: id, Summary: summary, Data: data}); err != nil {
		return nil, err
	}

	// Rule 5: the caller may have filed it under a task it holds.
	if parent != nil {
		got, err := c.gainedChild(parent, id, "filed as")
		if err != nil {
			return nil, err
		}
		res.Raised = raised(res.Raised, got.raised)
		switch {
		case got.checkFailed:
			res.CheckFailed = ref(parent.ID)
			res.Hints = append(res.Hints, fmt.Sprintf("the completion check of %s failed with this new work; it returns to the queue once %s is closed",
				ref(parent.ID), ref(id)))
		case got.split:
			res.Split = ref(parent.ID)
			res.Hints = append(res.Hints, fmt.Sprintf("%s now has children, so your claim on it was given back; to carry on: %s",
				ref(parent.ID), cmd("claim", ref(id))))
		}
	}

	created, err := c.summary(id)
	if err != nil {
		return nil, err
	}
	res.Created = &created
	if unchecked != nil {
		res.Hints = append(res.Hints, fmt.Sprintf("%s was filed without a duplicate check: the check failed (%s), so look-alikes are not recorded for %s",
			created.ID, line(unchecked.cause.Error(), 120), cmd("groom")))
	}
	// Say when the new task will not be handed out, and the one command that fixes it.
	if len(doneWhen) == 0 {
		res.Hints = append(res.Hints, fmt.Sprintf("%s is not ready: it has no done-when, so nobody can tell when it is finished. Add one: %s",
			created.ID, cmd("update", created.ID, "--done-when", someText)))
	}
	if created.State == api.StateBlocked {
		live, err := c.liveBlockers(id)
		if err != nil {
			return nil, err
		}
		verb := "close"
		if len(live) == 1 {
			verb = "closes"
		}
		res.Hints = append(res.Hints, fmt.Sprintf("%s is not ready until %s %s", created.ID, refList(live, 3), verb))
	}
	return res, nil
}

// report is what add was given, after validation.
type report struct {
	title, why, forWhom        string
	doneWhen                   []string
	priority                   *int
	labels, paths, keywords    []string
	parent                     *taskRow
	blocks, blockedBy, related []int64
}

// gained is what rule 5 did when a task gained a live child.
type gained struct {
	split, checkFailed bool
	raised             *api.Question // the retry cap, after a failed check
}

// gainedChild applies rule 5 to a parent that has just gained the live child child, by
// add --parent or update --parent; how says which, in a summary: "filed as". When the
// caller holds the parent it can no longer close it. If the claim was a completion check,
// the check has failed: work is missing, and that is a bounce. Otherwise the task was
// split, which is no failure: the claim is given back without a bounce.
func (c *opCtx) gainedChild(parent *taskRow, child int64, how string) (gained, error) {
	if parent.ClaimSession != c.meta.Session {
		return gained{}, nil
	}
	check, err := c.claimCheck(parent.ID)
	if err != nil {
		return gained{}, err
	}
	if check != "" {
		q, err := c.failCheck(parent, releaseData{Child: child}, "work is missing, "+how+" "+ref(child))
		return gained{checkFailed: true, raised: q}, err
	}
	err = c.giveBack(parent, evSplit, releaseData{Child: child},
		fmt.Sprintf("claim given back by %s: split, first child %s", short(c.meta.Session), ref(child)))
	return gained{split: true}, err
}

// existingTasks parses task ids and checks that each task exists.
func (c *opCtx) existingTasks(list []string) ([]int64, error) {
	ids, err := c.taskArgs(list)
	if err != nil {
		return nil, err
	}
	rows, err := c.tasksByID(ids)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		if rows[id] == nil {
			return nil, noSuchTask(id)
		}
	}
	return ids, nil
}

// blockTargets parses the tasks named with --blocks or --blocked-by (flag) and checks
// each: it must exist, and it must not have been merged into another task. A canceled
// task blocks nothing, so a link to one that was merged away would let the waiting task
// be handed out before the work that survived the merge is done. Such a link is
// refused, naming the survivor. A task that was plainly canceled, or is done, is linked
// as before: there is no other task its work went to. self is the task the links are
// made for, when it exists already (update), else 0.
func (c *opCtx) blockTargets(flag string, list []string, self int64) ([]int64, error) {
	ids, err := c.taskArgs(list)
	if err != nil {
		return nil, err
	}
	rows, err := c.tasksByID(ids)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		switch t := rows[id]; {
		case t == nil:
			return nil, noSuchTask(id)
		case t.DupOf != 0 && t.DupOf == self:
			return nil, conflict("%s was merged into %s itself; a %s link to it would hold nothing back", ref(id), ref(self), flag).
				Hint("rerun without %s %s: its work is part of %s now", flag, ref(id), ref(self))
		case t.DupOf != 0:
			return nil, conflict("%s was merged into %s; a %s link to it would hold nothing back", ref(id), ref(t.DupOf), flag).
				Hint("link the task that survived: rerun with %s %s in place of %s %s", flag, ref(t.DupOf), flag, ref(id)).
				Hint("%s shows it", cmd("show", ref(t.DupOf)))
		}
	}
	return ids, nil
}

func parentID(p *taskRow) any {
	if p == nil {
		return nil
	}
	return p.ID
}

func parentID64(p *taskRow) int64 {
	if p == nil {
		return 0
	}
	return p.ID
}

// closedParent refuses a child under a closed task: a done task has no live children
// (rule 5), and work under a canceled one would be an orphan from its first day.
func closedParent(p *taskRow) error {
	e := conflict("%s is %s; a closed task takes no new work under it", ref(p.ID), p.Status).
		Hint("file it on its own and link it: --related %s", ref(p.ID))
	if p.Status == api.StatusDone {
		return e.Hint("if %s is not finished after all: %s", ref(p.ID), cmd("reopen", ref(p.ID), "--because", someText))
	}
	return e.Hint("%s undoes the cancel", cmd("reopen", ref(p.ID)))
}

// linkBlocks makes src block dst, so that dst waits on src. It reports whether the link
// is new, and refuses one that would make a task wait on itself.
func (c *opCtx) linkBlocks(src, dst int64) (bool, error) {
	if src == dst {
		return false, usage("%s cannot block itself", ref(src)).Hint("name a different task")
	}
	if has, err := c.exists(`SELECT 1 FROM link WHERE kind = 'blocks' AND src = ? AND dst = ?`, src, dst); err != nil || has {
		return false, err
	}
	if loop, err := c.wouldLoop(dst, src); err != nil {
		return false, err
	} else if loop {
		return false, loopError(dst, src)
	}
	c.touched()
	return true, c.exec(`INSERT INTO link(src, dst, kind) VALUES(?, ?, 'blocks')`, src, dst)
}

// linkRelated links two tasks as related. The link has no direction and is stored once,
// lower id first. It reports whether the link is new.
func (c *opCtx) linkRelated(a, b int64) (bool, error) {
	if a == b {
		return false, usage("%s cannot be related to itself", ref(a)).Hint("name a different task")
	}
	if a > b {
		a, b = b, a
	}
	n, err := c.execN(`INSERT OR IGNORE INTO link(src, dst, kind) VALUES(?, ?, 'related')`, a, b)
	return n > 0, err
}

// ---------------------------------------------------------------------------------------
// Rule 8: duplicates
// ---------------------------------------------------------------------------------------

// candidate is a stored task the ranker thinks may be the same work as a report.
type candidate struct {
	task  *taskRow
	match rank.Match
	api   api.Candidate
}

// strongCandidates asks the ranker for likely duplicates of a draft and returns the
// strong ones, best first. Scoring is the ranker's business (it scores a draft against a
// task's title and each of its aliases). The core drops what cannot be a duplicate by
// construction: the tasks the report names itself, and tasks that were merged away,
// whose survivor carries their title as an alias.
//
// What the ranker is given is rule 8's pool: the draft as it will be filed, with its
// parent so that siblings can be proposed, and the start of the 30-day window for tasks
// that are closed. A ranker that fails is reported as a *duplicateCheckFailed, unless
// the failure is the store being busy or the caller's time running out.
func (c *opCtx) strongCandidates(d rank.Draft, exclude map[int64]bool) ([]candidate, error) {
	matches, err := c.hub.opts.Ranker.Duplicates(c.ctx, c.q, d, unix(c.now-dupWindow))
	if err != nil {
		var ae *api.Error
		if err = store.Classify(c.ctx, err); errors.As(err, &ae) {
			return nil, err
		}
		return nil, &duplicateCheckFailed{cause: err}
	}
	var ids []int64
	seen := map[int64]bool{}
	var strong []rank.Match
	for _, m := range matches {
		if !m.Strong || exclude[m.TaskID] || seen[m.TaskID] {
			continue
		}
		seen[m.TaskID] = true
		strong = append(strong, m)
		ids = append(ids, m.TaskID)
	}
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := c.tasksByID(ids)
	if err != nil {
		return nil, err
	}
	states, err := c.states(ids)
	if err != nil {
		return nil, err
	}
	var out []candidate
	for _, m := range strong {
		t := rows[m.TaskID]
		if t == nil || t.DupOf != 0 {
			continue
		}
		cand := candidate{task: t, match: m, api: api.Candidate{
			ID: ref(t.ID), Title: t.Title, Status: t.Status, State: states[t.ID], Score: m.Score, Reasons: m.Reasons,
			Actor: t.OriginActor, Session: t.OriginSession, FiledAt: unix(t.CreatedAt), Outcome: t.Outcome,
		}}
		if t.ClosedAt != 0 {
			at := unix(t.ClosedAt)
			cand.api.ClosedAt = &at
		}
		if t.Status == api.StatusCanceled {
			if cand.api.Reason, err = c.cancelReason(t.ID); err != nil {
				return nil, err
			}
		}
		out = append(out, cand)
	}
	return out, nil
}

// duplicateCheckFailed is the ranker failing to answer the duplicate check of rule 8.
type duplicateCheckFailed struct {
	cause error
}

func (e *duplicateCheckFailed) Error() string { return "duplicate check: " + e.cause.Error() }

// refusal is what an add without --new answers when its duplicate check could not run:
// nothing was created, why, and what to do, the step that keeps the guard first.
func (e *duplicateCheckFailed) refusal() *api.Error {
	return api.Errorf(api.CodeInternal, "nothing was created: the duplicate check failed (%s)", line(e.cause.Error(), 200)).
		Hint("look for the work among the tasks there are: %s", cmd("query", `"SELECT ref, state, title FROM tasks ORDER BY id DESC LIMIT 50"`)).
		Hint("if it is not there, rerun with --new: that files the report without the check").
		Hint("report this message: the fault is in the duplicate check, not in the report")
}

// cancelReason returns why a canceled task was canceled, from the log.
func (c *opCtx) cancelReason(task int64) (string, error) {
	ev, err := c.latestEvent(task, evCancel, evMerge)
	if err != nil || ev == nil {
		return "", err
	}
	var d cancelData
	return d.Reason, ev.decode(&d)
}

// candidatesError is the stop of rule 8: nothing was created. It lists up to three
// candidates and says, guard first, what the caller can do: fold the report into the
// match, reopen a closed match that is back, link them, or insist that it is new.
func (c *opCtx) candidatesError(found []candidate) error {
	if len(found) > maxCandidates {
		found = found[:maxCandidates]
	}
	ids := make([]int64, len(found))
	for i, f := range found {
		ids[i] = f.task.ID
	}
	e := api.Errorf(api.CodeCandidates, "nothing was created: this looks like %s", refList(ids, maxCandidates))
	for _, f := range found {
		e.Candidates = append(e.Candidates, f.api)
	}
	// The first candidate that was not canceled is the one to fold into or to link to.
	// A canceled one is neither: a report added to it would not be seen again, and
	// naming it with --related leaves the next candidate to stop the add once more.
	var standing *candidate
	for i := range found {
		if found[i].task.Status != api.StatusCanceled {
			standing = &found[i]
			break
		}
	}
	if standing != nil {
		e.Hint("same work as %s %s: rerun with --dup-of %s, and the report becomes a note on it",
			ref(standing.task.ID), quoted(standing.task.Title, 60), ref(standing.task.ID))
	}
	for _, f := range found {
		switch f.task.Status {
		case api.StatusDone:
			e.Hint("%s is done (%s); if the problem is back: %s", ref(f.task.ID), quoted(f.task.Outcome, 80),
				cmd("reopen", ref(f.task.ID), "--because", someText))
		case api.StatusCanceled:
			e.Hint("%s was canceled (%s); if that still holds, there is nothing to file", ref(f.task.ID), quoted(f.api.Reason, 80))
		}
	}
	if standing != nil {
		// Naming one candidate answers for that one only (rule 8). With more than one, the
		// rerun needs --new as well, or the next candidate stops it again.
		also := ""
		if len(found) > 1 {
			also = " --new"
		}
		e.Hint("separate work that belongs with %s: rerun with --related %s%s", ref(standing.task.ID), ref(standing.task.ID), also)
	}
	e.Hint("unrelated work: rerun with --new")
	return e
}

// addDup folds a report into an existing task instead of creating one: the task gets a
// note with the report, the report's title as an alias (so the next paraphrase finds it)
// and the report's keywords. Nothing else is copied; NotApplied says what was left out
// and the command that would apply it.
func (c *opCtx) addDup(target string, r report) (*api.AddResult, error) {
	sid, err := c.taskArg(target)
	if err != nil {
		return nil, err
	}
	s, err := c.task(sid)
	if err != nil {
		return nil, err
	}
	switch {
	case s.DupOf != 0:
		return nil, conflict("%s was merged into %s", ref(s.ID), ref(s.DupOf)).
			Hint("add the report to the task that survived: rerun with --dup-of %s", ref(s.DupOf))
	case s.Status == api.StatusCanceled:
		reason, err := c.cancelReason(s.ID)
		if err != nil {
			return nil, err
		}
		return nil, conflict("%s was canceled (%s); a report added to it would not be seen again", ref(s.ID), line(reason, 80)).
			Hint("rerun without --dup-of to see what else it matches").
			Hint("%s undoes the cancel, and --dup-of %s works after that", cmd("reopen", ref(s.ID)), ref(s.ID))
	}

	body := "reported again as " + quoted(r.title, 200)
	if r.why != "" {
		body += ": " + r.why
	}
	tail := ""
	if r.forWhom != "" {
		tail = " (reported for " + r.forWhom + ")"
	}
	// A why at the size limit leaves no room for the rest: it is cut, and whom the
	// report was for stays.
	if len(body)+len(tail) > storedTextLimit {
		body = cutBytes(body, storedTextLimit-len(tail)-len(cutMark))
	}
	body += tail
	note, err := c.insert(`INSERT INTO note(task_id, kind, body, auto, actor, actor_kind, session, created_at)
	                       VALUES(?, 'progress', ?, 0, ?, ?, ?, ?)`,
		s.ID, body, c.meta.Actor, c.meta.Kind, c.meta.Session, c.now)
	if err != nil {
		return nil, err
	}
	data := addDupData{Title: r.title, Why: r.why, For: r.forWhom}
	if r.title != s.Title {
		added, err := c.addTags(s.ID, "alias", []string{r.title})
		if err != nil {
			return nil, err
		}
		data.Alias = len(added) > 0
	}
	if data.Keywords, err = c.addTags(s.ID, "keyword", r.keywords); err != nil {
		return nil, err
	}
	if err := c.reindex(s.ID); err != nil {
		return nil, err
	}
	if err := c.exec(`UPDATE task SET updated_at = ? WHERE id = ?`, c.now, s.ID); err != nil {
		return nil, err
	}
	if _, err := c.event(eventSpec{
		Op: evAddDup, Task: s.ID, Note: note,
		Summary: fmt.Sprintf("report %s added by %s", quoted(r.title, 80), short(c.meta.Session)),
		Data:    data,
	}); err != nil {
		return nil, err
	}

	sum, err := c.summary(s.ID)
	if err != nil {
		return nil, err
	}
	// A link from the task to itself is not something left to apply.
	r.blocks, r.blockedBy, r.related = without(r.blocks, s.ID), without(r.blockedBy, s.ID), without(r.related, s.ID)
	if r.parent != nil && r.parent.ID == s.ID {
		r.parent = nil
	}
	res := &api.AddResult{Noted: &api.Noted{Task: sum, NoteID: note}, NotApplied: r.notApplied(s.ID)}
	if s.Status == api.StatusDone {
		res.Hints = append(res.Hints, fmt.Sprintf("%s is done (%s); if the problem is back: %s",
			ref(s.ID), quoted(s.Outcome, 80), cmd("reopen", ref(s.ID), "--because", someText)))
	}
	return res, nil
}

// without returns ids with one id taken out.
func without(ids []int64, drop int64) []int64 {
	var out []int64
	for _, id := range ids {
		if id != drop {
			out = append(out, id)
		}
	}
	return out
}

// notApplied lists the parts of a report that --dup-of did not copy to the task, each
// with the update command that would.
func (r report) notApplied(task int64) []string {
	var out []string
	say := func(what string, flags ...string) {
		out = append(out, what+" not copied: "+cmd(append([]string{"update", ref(task)}, flags...)...))
	}
	repeat := func(flag string, vals []string) []string {
		var fl []string
		for _, v := range vals {
			fl = append(fl, flag, shellQuote(v))
		}
		return fl
	}
	refs := func(flag string, ids []int64) []string {
		var fl []string
		for _, id := range ids {
			fl = append(fl, flag, ref(id))
		}
		return fl
	}
	if len(r.doneWhen) > 0 {
		say("done-when", repeat("--done-when", r.doneWhen)...)
	}
	if r.priority != nil {
		say("priority "+strconv.Itoa(*r.priority), "--priority", strconv.Itoa(*r.priority))
	}
	if r.parent != nil {
		say("parent", "--parent", ref(r.parent.ID))
	}
	if len(r.blocks) > 0 {
		say("blocks", refs("--blocks", r.blocks)...)
	}
	if len(r.blockedBy) > 0 {
		say("blocked-by", refs("--blocked-by", r.blockedBy)...)
	}
	if len(r.related) > 0 {
		say("related", refs("--related", r.related)...)
	}
	if len(r.labels) > 0 {
		say("labels", repeat("--label", r.labels)...)
	}
	if len(r.paths) > 0 {
		say("paths", repeat("--path", r.paths)...)
	}
	return out
}
