package core

import (
	"fmt"
	"strings"

	"github.com/ostrenkiy/bycatch/internal/api"
)

// update edits a task's fields, criteria, links and tags, and with Release gives a claim
// back. Anyone may update; the event records who. Everything it is asked to do happens
// or nothing does.
func (c *opCtx) update(a *api.UpdateArgs) (*api.UpdateResult, error) {
	id, err := c.taskArg(a.Task)
	if err != nil {
		return nil, err
	}
	t, err := c.task(id)
	if err != nil {
		return nil, err
	}
	lists := len(a.AddDoneWhen) + len(a.DropDoneWhen) + len(a.AddBlocks) + len(a.DropBlocks) +
		len(a.AddBlockedBy) + len(a.DropBlockedBy) + len(a.AddRelated) + len(a.DropRelated) +
		len(a.AddLabels) + len(a.DropLabels) + len(a.AddPaths) + len(a.DropPaths) +
		len(a.AddKeywords) + len(a.DropKeywords)
	forWhom, err := personName(a.For)
	switch {
	case err != nil:
		return nil, err
	case a.Title == nil && a.Why == nil && a.Priority == nil && a.Parent == nil && lists == 0 && !a.Release:
		return nil, usage("nothing to change was given").
			Hint("%s lists what can be changed", cmd("update", "--help"))
	case forWhom != "" && !a.Release:
		return nil, usage("--for goes with --release: it names the person who said to free a claim").
			Hint("%s", cmd("update", ref(id), "--release", "--for", "NAME"))
	}

	d := updateData{Was: map[string]any{}}
	changed := func(what string) {
		for _, have := range d.Changed {
			if have == what {
				return
			}
		}
		d.Changed = append(d.Changed, what)
	}
	searchable := false // title, why or a tag changed: the full-text row is rewritten

	if a.Title != nil {
		v, err := oneLine("the title", *a.Title, "put the rest in --why")
		switch {
		case err != nil:
			return nil, err
		case v == "":
			return nil, usage("a title cannot be empty").Hint("%s", cmd("update", ref(id), "--title", someText))
		case v != t.Title:
			if err := c.exec(`UPDATE task SET title = ? WHERE id = ?`, v, id); err != nil {
				return nil, err
			}
			d.Was["title"] = t.Title
			changed("title")
			searchable = true
		}
	}
	if a.Why != nil {
		v, err := multiLine("the why text", *a.Why)
		if err != nil {
			return nil, err
		}
		if v != t.Why {
			if err := c.exec(`UPDATE task SET why = ? WHERE id = ?`, v, id); err != nil {
				return nil, err
			}
			d.Was["why"] = t.Why
			changed("why")
			searchable = true
		}
	}
	if a.Priority != nil {
		p := *a.Priority
		if p < 0 || p > 3 {
			return nil, usage("priority %d is out of range", p).
				Hint("priorities run from 0 (most urgent) to 3; the default is %d", defaultPriority)
		}
		if p != t.Priority {
			c.touched()
			if err := c.exec(`UPDATE task SET priority = ? WHERE id = ?`, p, id); err != nil {
				return nil, err
			}
			d.Was["priority"] = t.Priority
			changed("priority")
		}
	}
	var newParent *taskRow // the task T was moved under, if any
	if a.Parent != nil {
		if newParent, err = c.updateParent(t, strings.TrimSpace(*a.Parent), &d, changed); err != nil {
			return nil, err
		}
	}
	if len(a.DropDoneWhen)+len(a.AddDoneWhen) > 0 {
		if err := c.updateCriteria(t, a, &d, changed); err != nil {
			return nil, err
		}
	}

	// Links. Every task named must exist, also in a drop: a mistyped id should not pass
	// as "nothing to drop".
	type linkEdit struct {
		what       string
		flag       string // the flag that adds a blocks link, which may not name a merged task
		drop, add  []string
		dropQ      string
		pair       func(other int64) (int64, int64)
		addRelated bool
	}
	for _, e := range []linkEdit{
		{what: "blocks", flag: "--blocks", drop: a.DropBlocks, add: a.AddBlocks, dropQ: `DELETE FROM link WHERE kind = 'blocks' AND src = ? AND dst = ?`,
			pair: func(o int64) (int64, int64) { return id, o }},
		{what: "blocked-by", flag: "--blocked-by", drop: a.DropBlockedBy, add: a.AddBlockedBy, dropQ: `DELETE FROM link WHERE kind = 'blocks' AND src = ? AND dst = ?`,
			pair: func(o int64) (int64, int64) { return o, id }},
		{what: "related", drop: a.DropRelated, add: a.AddRelated, dropQ: `DELETE FROM link WHERE kind = 'related' AND src = ? AND dst = ?`,
			pair: func(o int64) (int64, int64) { return min(id, o), max(id, o) }, addRelated: true},
	} {
		drops, err := c.existingTasks(e.drop)
		if err != nil {
			return nil, err
		}
		var adds []int64
		if e.flag != "" {
			adds, err = c.blockTargets(e.flag, e.add, id)
		} else {
			adds, err = c.existingTasks(e.add)
		}
		if err != nil {
			return nil, err
		}
		for _, other := range drops {
			src, dst := e.pair(other)
			n, err := c.execN(e.dropQ, src, dst)
			if err != nil {
				return nil, err
			}
			if n > 0 {
				c.touched()
				changed(e.what)
				d.remove(e.what, ref(other))
			}
		}
		for _, other := range adds {
			src, dst := e.pair(other)
			var isNew bool
			if e.addRelated {
				isNew, err = c.linkRelated(src, dst)
			} else {
				isNew, err = c.linkBlocks(src, dst)
			}
			if err != nil {
				return nil, err
			}
			if isNew {
				changed(e.what)
				d.add(e.what, ref(other))
			}
		}
	}

	for _, e := range []struct {
		what, kind string
		drop, add  []string
	}{
		{"labels", "label", a.DropLabels, a.AddLabels},
		{"paths", "path", a.DropPaths, a.AddPaths},
		{"keywords", "keyword", a.DropKeywords, a.AddKeywords},
	} {
		drops, err := lineList(e.kind, e.drop)
		if err != nil {
			return nil, err
		}
		adds, err := lineList(e.kind, e.add)
		if err != nil {
			return nil, err
		}
		gone, err := c.dropTags(id, e.kind, drops)
		if err != nil {
			return nil, err
		}
		fresh, err := c.addTags(id, e.kind, adds)
		if err != nil {
			return nil, err
		}
		if len(gone)+len(fresh) > 0 {
			changed(e.what)
			d.remove(e.what, gone...)
			d.add(e.what, fresh...)
			searchable = true
		}
	}
	if searchable {
		if err := c.reindex(id); err != nil {
			return nil, err
		}
	}

	res := &api.UpdateResult{}
	if a.Release {
		q, released, err := c.updateRelease(id, forWhom)
		if err != nil {
			return nil, err
		}
		res.Released = released
		res.Raised = raised(res.Raised, q)
		d.Released = released
	}

	if len(d.Changed) > 0 {
		if err := c.exec(`UPDATE task SET updated_at = ? WHERE id = ?`, c.now, id); err != nil {
			return nil, err
		}
		if len(d.Was) == 0 {
			d.Was = nil
		}
		if _, err := c.event(eventSpec{
			Op: evUpdate, Task: id,
			Summary: fmt.Sprintf("updated by %s: %s", short(c.meta.Session), strings.Join(d.Changed, ", ")),
			Data:    d,
		}); err != nil {
			return nil, err
		}
	}
	// Rule 5, as for add --parent: a live task moved under one the caller holds.
	if newParent != nil && !t.closed() {
		got, err := c.gainedChild(newParent, id, "moved under it:")
		if err != nil {
			return nil, err
		}
		res.Raised = raised(res.Raised, got.raised)
	}
	res.Changed = d.Changed
	if res.Task, err = c.summary(id); err != nil {
		return nil, err
	}
	return res, nil
}

// updateParent moves a task under another parent, or with "none" under no parent.
// The new parent must be live, and the move must not make a task wait on itself. It
// returns the new parent when the task was moved under one.
func (c *opCtx) updateParent(t *taskRow, v string, d *updateData, changed func(string)) (*taskRow, error) {
	if strings.EqualFold(v, "none") {
		if t.Parent == 0 {
			return nil, nil
		}
		c.touched()
		d.Was["parent"] = ref(t.Parent)
		changed("parent")
		return nil, c.exec(`UPDATE task SET parent_id = NULL WHERE id = ?`, t.ID)
	}
	pid, err := c.taskArg(v)
	if err != nil {
		return nil, err
	}
	if pid == t.ID {
		return nil, usage("%s cannot be its own parent", ref(t.ID)).Hint("--parent none takes a task out from under its parent")
	}
	p, err := c.task(pid)
	if err != nil {
		return nil, err
	}
	if pid == t.Parent {
		return nil, nil
	}
	if p.closed() {
		return nil, closedParent(p)
	}
	if loop, err := c.wouldLoop(pid, t.ID); err != nil {
		return nil, err
	} else if loop {
		return nil, loopError(pid, t.ID)
	}
	c.touched()
	d.Was["parent"] = ref(t.Parent)
	changed("parent")
	return p, c.exec(`UPDATE task SET parent_id = ? WHERE id = ?`, pid, t.ID)
}

// updateCriteria drops criteria by number and adds new ones. A number is assigned once
// and never used again, so "drop criterion 2" means the same thing when the command is
// retried: dropping a number that was dropped before changes nothing, and a number that
// never existed is an error. The numbers ever used are read from the log, where each
// update records what it added and dropped.
func (c *opCtx) updateCriteria(t *taskRow, a *api.UpdateArgs, d *updateData, changed func(string)) error {
	have, err := c.criteria(t.ID)
	if err != nil {
		return err
	}
	present := map[int]string{}
	texts := map[string]bool{}
	high := 0
	for _, k := range have {
		present[k.N] = k.Text
		texts[k.Text] = true
		high = max(high, k.N)
	}
	dropped := map[int]bool{}
	past, err := c.taskEvents(t.ID, `op = 'update'`, false, 0)
	if err != nil {
		return err
	}
	for _, ev := range past {
		var u updateData
		if err := ev.decode(&u); err != nil {
			return err
		}
		for _, n := range u.CriteriaDropped {
			dropped[n] = true
			high = max(high, n)
		}
		for _, n := range u.CriteriaAdded {
			high = max(high, n)
		}
	}

	for _, n := range a.DropDoneWhen {
		text, isPresent := present[n]
		switch {
		case isPresent:
			if err := c.exec(`DELETE FROM criterion WHERE task_id = ? AND pos = ?`, t.ID, n); err != nil {
				return err
			}
			delete(present, n)
			delete(texts, text)
			d.CriteriaDropped = append(d.CriteriaDropped, n)
			d.remove("done-when", fmt.Sprintf("%d: %s", n, text))
			changed("done-when")
		case dropped[n]:
			// Dropped by an earlier run of the same command.
		default:
			var nums []string
			for _, k := range have {
				nums = append(nums, fmt.Sprint(k.N))
			}
			e := usage("%s has no criterion %d", ref(t.ID), n)
			if len(nums) > 0 {
				e = usage("%s has no criterion %d; its criteria are numbered %s", ref(t.ID), n, strings.Join(nums, ", "))
			}
			return e.Hint("%s shows them", cmd("show", ref(t.ID)))
		}
	}
	adds, err := textList("done-when", a.AddDoneWhen)
	if err != nil {
		return err
	}
	for _, text := range adds {
		if texts[text] {
			continue // the same criterion again: a retry
		}
		texts[text] = true
		high++
		if err := c.exec(`INSERT INTO criterion(task_id, pos, text) VALUES(?,?,?)`, t.ID, high, text); err != nil {
			return err
		}
		d.CriteriaAdded = append(d.CriteriaAdded, high)
		d.add("done-when", fmt.Sprintf("%d: %s", high, text))
		changed("done-when")
	}
	if len(d.CriteriaDropped)+len(d.CriteriaAdded) > 0 {
		c.touchedState()
	}
	return nil
}

// updateRelease gives a claim back (rule 2). The holder may; a person may release any
// claim; an agent releasing another session's claim needs the name of the person who
// said to. Releasing a task nobody holds changes nothing, so a retry is harmless.
func (c *opCtx) updateRelease(id int64, forWhom string) (*api.Question, bool, error) {
	t, err := c.task(id)
	if err != nil {
		return nil, false, err
	}
	me := short(c.meta.Session)
	var summary string
	switch {
	case t.ClaimSession == "":
		return nil, false, nil
	case t.ClaimSession == c.meta.Session:
		summary = fmt.Sprintf("released by %s without a note", me)
	case c.isPerson() || forWhom != "":
		summary = fmt.Sprintf("claim of %s released by %s", short(t.ClaimSession), me)
	default:
		return nil, false, refused("%s is held by session %s (%s); only its holder or a person may release it",
			ref(id), short(t.ClaimSession), t.ClaimActor).
			Hint("leave it: the claim ends by itself at %s if its holder stays silent; %s takes other work",
				wallClock(t.ClaimExpires, c.now), cmd("claim", "--next")).
			Hint("if a person told you to free it, add --for NAME")
	}
	if forWhom != "" {
		summary += " for " + forWhom
	}
	q, err := c.release(t, releaseData{Reason: reasonReleased, For: forWhom}, summary)
	return q, err == nil, err
}
