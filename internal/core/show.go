package core

import (
	"github.com/ostrenkiy/bycatch/internal/api"
)

// showNames tells Dispatch which task show names, so that a holder's claim is renewed
// before the read: looking at one's task is a sign of life as much as writing to it.
func showNames(a *api.ShowArgs) []int64 {
	if prefix, n, err := api.ParseID(a.ID, 0); err == nil && prefix == api.PrefixTask {
		return []int64{n}
	}
	return nil
}

// checkShow refuses what show's arguments alone show to be wrong, before the holder's
// claim is renewed for looking.
func checkShow(a *api.ShowArgs) error {
	prefix, n, err := api.ParseID(a.ID, 0)
	if err != nil || prefix != api.PrefixTask {
		return err
	}
	return checkBriefArgs(n, a.MaxTokens, a.Notes)
}

// show returns one task as a brief, one question, or one lesson, by the id's prefix.
func (c *opCtx) show(a *api.ShowArgs) (*api.ShowResult, error) {
	prefix, n, err := api.ParseID(a.ID, 0)
	if err != nil {
		return nil, err
	}
	switch prefix {
	case api.PrefixQuestion:
		q, err := c.question(n)
		if err != nil {
			return nil, err
		}
		return &api.ShowResult{Question: q}, nil
	case api.PrefixLesson:
		ls, err := c.lessons([]int64{n})
		if err != nil {
			return nil, err
		}
		if len(ls) == 0 {
			return nil, noSuchLesson(n)
		}
		return &api.ShowResult{Lesson: &ls[0]}, nil
	}
	t, err := c.task(n)
	if err != nil {
		return nil, err
	}
	b, err := c.brief(t, a.MaxTokens, a.Notes)
	if err != nil {
		return nil, err
	}
	return &api.ShowResult{Brief: b}, nil
}

// defaultReadyLimit is how many rows ready lists when the caller sets no limit.
const defaultReadyLimit = 10

// ready lists the queue in hand-out order (rule 3). The rows, the total and the queue
// counts all come from the one pass over the open tasks.
func (c *opCtx) ready(a *api.ReadyArgs) (*api.ReadyResult, error) {
	if err := checkReady(a); err != nil {
		return nil, err
	}
	limit := a.Limit
	if limit == 0 {
		limit = defaultReadyLimit
	}
	labels, err := lineList("label", a.Labels)
	if err != nil {
		return nil, err
	}
	q, err := c.queue()
	if err != nil {
		return nil, err
	}
	rows := q.Ready
	if len(labels) > 0 {
		set, err := c.labelled(labels)
		if err != nil {
			return nil, err
		}
		rows = nil
		for _, r := range q.Ready {
			if set[r.ID] {
				rows = append(rows, r)
			}
		}
	}
	res := &api.ReadyResult{Tasks: []api.TaskSummary{}, Total: len(rows), Queue: q.Counts}
	if len(rows) > limit {
		rows = rows[:limit]
	}
	if len(rows) > 0 {
		if res.Tasks, err = c.queueSummaries(rows); err != nil {
			return nil, err
		}
	}
	return res, nil
}

func checkReady(a *api.ReadyArgs) error {
	if a.Limit < 0 {
		return usage("a limit cannot be negative").Hint("leave --limit out for the default of %d", defaultReadyLimit)
	}
	return nil
}
