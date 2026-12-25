// Package oldtracker reads what is left in the task tracker that Bycatch had until v0.6. Its file is
// opened for reading only: nothing in it is changed, moved or deleted, whatever a command does with
// what it says.
package oldtracker

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/project"
	"github.com/ostrenkiy/bycatch/internal/store"
)

// Left is what somebody may still want of a tracker: the tasks that were never closed, the
// questions nobody answered, and the lessons.
type Left struct {
	Tasks     int `json:"open_tasks"`
	Questions int `json:"open_questions"`
	Lessons   int `json:"lessons"`
}

// Any reports whether something is left.
func (l Left) Any() bool { return l.Tasks+l.Questions+l.Lessons > 0 }

// Path is the file of a project's old tracker, and "" where this computer has none.
func Path(dataDir, name string) string {
	if dataDir == "" {
		return ""
	}
	path := project.StorePath(dataDir, name)
	if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
		return ""
	}
	return path
}

// exportedFile marks that the tracker was written out, so that nobody is told of it any more.
const exportedFile = "old-tracker-exported"

// Exported reports whether a project's tracker was written out.
func Exported(dataDir, name string) bool {
	_, err := os.Lstat(filepath.Join(project.StoreDir(dataDir, name), exportedFile))
	return err == nil
}

// MarkExported remembers that it was.
func MarkExported(dataDir, name string, now time.Time) error {
	return os.WriteFile(filepath.Join(project.StoreDir(dataDir, name), exportedFile), []byte(now.UTC().Format(time.RFC3339)+"\n"), 0o600)
}

// Look counts what is left in the file at path.
func Look(ctx context.Context, path string) (Left, error) {
	var l Left
	err := read(ctx, path, func(q store.Queryer) error {
		return q.QueryRowContext(ctx, `SELECT
			(SELECT count(*) FROM tasks WHERE status IN ('open','active')),
			(SELECT count(*) FROM open_questions),
			(SELECT count(*) FROM lessons WHERE superseded_by IS NULL)`).Scan(&l.Tasks, &l.Questions, &l.Lessons)
	})
	return l, err
}

// Everything is all that somebody wrote into a tracker.
type Everything struct {
	Project   string     `json:"project"`
	Tasks     []Task     `json:"tasks"`
	Questions []Question `json:"questions"`
	Lessons   []Lesson   `json:"lessons"`
}

// Task is one task with what belongs to it. Priority 0 was the most urgent of four.
type Task struct {
	ID        string   `json:"id"`
	Title     string   `json:"title"`
	Why       string   `json:"why,omitempty"`
	State     string   `json:"state"`
	Priority  int      `json:"priority"`
	Parent    string   `json:"parent,omitempty"`
	DupOf     string   `json:"duplicate_of,omitempty"`
	DoneWhen  []string `json:"done_when,omitempty"`
	Labels    []string `json:"labels,omitempty"`
	Paths     []string `json:"paths,omitempty"`
	WaitsFor  []string `json:"waits_for,omitempty"`
	Related   []string `json:"related,omitempty"`
	Notes     []Note   `json:"notes,omitempty"`
	Outcome   string   `json:"outcome,omitempty"`
	Evidence  string   `json:"evidence,omitempty"`
	CreatedAt string   `json:"created_at"`
	ClosedAt  string   `json:"closed_at,omitempty"`
}

// Open reports whether nobody closed the task.
func (t Task) Open() bool { return t.ClosedAt == "" }

// Note is one entry in the log of a task.
type Note struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
	By   string `json:"by"`
	At   string `json:"at"`
}

// Question is one that was put to a person. Open says that it still waits for an answer.
type Question struct {
	ID     string `json:"id"`
	Task   string `json:"task,omitempty"`
	Text   string `json:"text"`
	Open   bool   `json:"open"`
	Answer string `json:"answer,omitempty"`
	At     string `json:"at"`
}

// Lesson is something a session learned. Replaced says that a later lesson took its place.
type Lesson struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Text     string `json:"text"`
	Task     string `json:"task,omitempty"`
	Paths    string `json:"paths,omitempty"`
	Replaced bool   `json:"replaced,omitempty"`
	At       string `json:"at"`
}

// Read returns all of the file at path.
func Read(ctx context.Context, path, name string) (*Everything, error) {
	all := &Everything{Project: name, Tasks: []Task{}, Questions: []Question{}, Lessons: []Lesson{}}
	err := read(ctx, path, func(q store.Queryer) error {
		at := map[string]int{} // id → index in all.Tasks
		rows := func(query string, scan func(row func(...any) error) error) error {
			r, err := q.QueryContext(ctx, query)
			if err != nil {
				return err
			}
			defer r.Close()
			for r.Next() {
				if err := scan(r.Scan); err != nil {
					return err
				}
			}
			return r.Err()
		}
		if err := rows(`SELECT ref, title, why, CASE WHEN status IN ('done','canceled') THEN status ELSE state END, priority,
				COALESCE('T-' || parent, ''), COALESCE('T-' || dup_of, ''), COALESCE(outcome, ''), COALESCE(evidence, ''), created_at, COALESCE(closed_at, '')
				FROM tasks ORDER BY id`, func(row func(...any) error) error {
			var t Task
			if err := row(&t.ID, &t.Title, &t.Why, &t.State, &t.Priority, &t.Parent, &t.DupOf, &t.Outcome, &t.Evidence, &t.CreatedAt, &t.ClosedAt); err != nil {
				return err
			}
			at[t.ID] = len(all.Tasks)
			all.Tasks = append(all.Tasks, t)
			return nil
		}); err != nil {
			return err
		}
		// Each of these gives the id of a task, a word and a text.
		pairs := func(query string, add func(t *Task, word, text string)) error {
			return rows(query, func(row func(...any) error) error {
				var id, word, text string
				if err := row(&id, &word, &text); err != nil {
					return err
				}
				if i, ok := at[id]; ok {
					add(&all.Tasks[i], word, text)
				}
				return nil
			})
		}
		if err := pairs(`SELECT 'T-' || task, '', text FROM criteria ORDER BY task, pos`, func(t *Task, _, text string) {
			t.DoneWhen = append(t.DoneWhen, text)
		}); err != nil {
			return err
		}
		if err := pairs(`SELECT 'T-' || task, kind, value FROM tags WHERE kind IN ('label','path') ORDER BY task, value`, func(t *Task, kind, value string) {
			if kind == "label" {
				t.Labels = append(t.Labels, value)
			} else {
				t.Paths = append(t.Paths, value)
			}
		}); err != nil {
			return err
		}
		if err := pairs(`SELECT 'T-' || dst, kind, 'T-' || src FROM links WHERE kind IN ('blocks','related') ORDER BY dst, src`, func(t *Task, kind, other string) {
			if kind == "blocks" {
				t.WaitsFor = append(t.WaitsFor, other)
			} else {
				t.Related = append(t.Related, other)
			}
		}); err != nil {
			return err
		}
		if err := rows(`SELECT 'T-' || task, kind, body, actor, created_at FROM notes ORDER BY id`, func(row func(...any) error) error {
			var id string
			var n Note
			if err := row(&id, &n.Kind, &n.Text, &n.By, &n.At); err != nil {
				return err
			}
			if i, ok := at[id]; ok {
				all.Tasks[i].Notes = append(all.Tasks[i].Notes, n)
			}
			return nil
		}); err != nil {
			return err
		}
		if err := rows(`SELECT ref, COALESCE('T-' || task, ''), text, open, COALESCE(answer, ''), asked_at FROM questions ORDER BY id`, func(row func(...any) error) error {
			var x Question
			if err := row(&x.ID, &x.Task, &x.Text, &x.Open, &x.Answer, &x.At); err != nil {
				return err
			}
			all.Questions = append(all.Questions, x)
			return nil
		}); err != nil {
			return err
		}
		return rows(`SELECT ref, kind, body, COALESCE('T-' || task, ''), COALESCE(paths, ''), superseded_by IS NOT NULL, created_at FROM lessons ORDER BY id`, func(row func(...any) error) error {
			var x Lesson
			if err := row(&x.ID, &x.Kind, &x.Text, &x.Task, &x.Paths, &x.Replaced, &x.At); err != nil {
				return err
			}
			all.Lessons = append(all.Lessons, x)
			return nil
		})
	})
	if err != nil {
		return nil, err
	}
	return all, nil
}

func read(ctx context.Context, path string, fn func(q store.Queryer) error) error {
	db, err := store.OpenQuery(ctx, path)
	if err != nil {
		// To read such a file SQLite makes two small ones beside it, which it cannot where the folder may
		// only be read, as in a backup. A copy elsewhere is read then.
		copied, remove, copyErr := readableCopy(path)
		if copyErr != nil {
			return err
		}
		defer remove()
		var again error
		if db, again = store.OpenQuery(ctx, copied); again != nil {
			return err
		}
	}
	defer db.Close()
	return db.Do(ctx, fn)
}

// readableCopy copies a tracker into a folder of its own, with what was written last, which SQLite
// keeps in a second file until the tracker is closed.
func readableCopy(path string) (copied string, remove func(), err error) {
	dir, err := os.MkdirTemp("", brand.Name+"-old-tracker-*") // for this user alone
	if err != nil {
		return "", nil, err
	}
	remove = func() { os.RemoveAll(dir) }
	copied = filepath.Join(dir, filepath.Base(path))
	for _, end := range []string{"", "-wal"} {
		err := copyFile(copied+end, path+end)
		if err != nil && !(end != "" && errors.Is(err, fs.ErrNotExist)) {
			remove()
			return "", nil, err
		}
	}
	return copied, remove, nil
}

func copyFile(to, from string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}
