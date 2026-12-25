package core

import "github.com/ostrenkiy/bycatch/internal/store"

// The full-text tables are maintained here, by hand: after any change to a task's
// title, why or tags its row in task_search is rewritten, and a lesson gets its row in
// lesson_search when it is written. The ranker reads both, and reads the tag table
// beside them, so both tables always hold exactly what a rebuild from the tables would
// put there: one row per task and one per lesson, each written from what is stored,
// with the tags of each kind in the order they are read back (by value). A property
// test compares both, and the indexes behind them, with such a rebuild.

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

// indexLesson rewrites a lesson's full-text row from what is stored now. A lesson is
// never edited, so this runs once, when the lesson is written; the tags are read back
// from the table all the same, as reindex reads a task's, and not taken in the order the
// caller happened to give them.
func (c *opCtx) indexLesson(note int64) error {
	var body string
	if ok, err := c.get([]any{&body}, `SELECT body FROM note WHERE id = ? AND kind = 'lesson'`, note); err != nil || !ok {
		return err
	}
	tags := map[string][]string{}
	if err := pairs(c, func(kind, v string) { tags[kind] = append(tags[kind], v) }, sqlLessonTags, note); err != nil {
		return err
	}
	if err := c.exec(`DELETE FROM lesson_search WHERE rowid = ?`, note); err != nil {
		return err
	}
	return c.exec(`INSERT INTO lesson_search(rowid, body, tags) VALUES(?, ?, ?)`,
		note, body, store.SearchTags(tags["keyword"], tags["label"], tags["path"]))
}

// sqlLessonTags reads a lesson's tags in the order of its primary key: by kind, then by
// value.
const sqlLessonTags = `SELECT kind, value FROM note_tag WHERE note_id = ? ORDER BY kind, value`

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
