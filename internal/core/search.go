package core

import "github.com/ostrenkiy/tq/internal/store"

// The full-text tables are maintained here, by hand: after any change to a task's
// title, why or tags its row in task_search is rewritten, and a lesson gets its row in
// lesson_search when it is written. The ranker reads both.

// reindex rewrites a task's full-text row from what is stored now.
func (c *opCtx) reindex(task int64) error {
	var title, why string
	if ok, err := c.get([]any{&title, &why}, `SELECT title, why FROM task WHERE id = ?`, task); err != nil || !ok {
		return err
	}
	tags, err := c.allTags(task)
	if err != nil {
		return err
	}
	if err := c.exec(`DELETE FROM task_search WHERE rowid = ?`, task); err != nil {
		return err
	}
	return c.exec(`INSERT INTO task_search(rowid, title, why, tags) VALUES(?, ?, ?, ?)`,
		task, title, why, store.SearchTags(tags["keyword"], tags["alias"], tags["label"], tags["path"]))
}

// indexLesson writes a new lesson's full-text row.
func (c *opCtx) indexLesson(note int64, body string, keywords, labels, paths []string) error {
	return c.exec(`INSERT INTO lesson_search(rowid, body, tags) VALUES(?, ?, ?)`,
		note, body, store.SearchTags(keywords, labels, paths))
}

// addTags stores tags of one kind on a task and returns the ones that were new.
func (c *opCtx) addTags(task int64, kind string, values []string) ([]string, error) {
	var added []string
	for _, v := range values {
		n, err := c.execN(`INSERT OR IGNORE INTO tag(task_id, kind, value) VALUES(?, ?, ?)`, task, kind, v)
		if err != nil {
			return nil, err
		}
		if n > 0 {
			added = append(added, v)
		}
	}
	return added, nil
}

// dropTags removes tags of one kind from a task and returns the ones that were there.
func (c *opCtx) dropTags(task int64, kind string, values []string) ([]string, error) {
	var dropped []string
	for _, v := range values {
		n, err := c.execN(`DELETE FROM tag WHERE task_id = ? AND kind = ? AND value = ?`, task, kind, v)
		if err != nil {
			return nil, err
		}
		if n > 0 {
			dropped = append(dropped, v)
		}
	}
	return dropped, nil
}
