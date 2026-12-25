// Package ownstore reads this tool's own store for the health check. It opens the store
// file read-only, the way the query command does, so that nothing is swept, renewed or
// created: every other command begins by releasing expired claims, and a linter that
// did would change what it is looking at.
package ownstore

import (
	"context"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/health"
	"github.com/ostrenkiy/bycatch/internal/store"
)

// Name is the word the store is chosen by.
func Name() string { return brand.Name }

// Load reads the store file at path. shown is how the backlog is named to the reader.
// A stored claim that has run out by now counts as released, which is what the next
// command on the store would make of it.
func Load(ctx context.Context, path, shown string, now time.Time) (*health.Backlog, error) {
	db, err := store.OpenQuery(ctx, path)
	if err != nil {
		return nil, err
	}
	defer db.Close()

	b := &health.Backlog{Store: Name(), Path: shown, Suggest: suggest}
	err = db.Do(ctx, func(q store.Queryer) error {
		at := map[int64]int{} // task id → index in b.Items
		rows, err := q.QueryContext(ctx, `SELECT id, title, why, status, priority, COALESCE(parent_id, 0),
			COALESCE(claim_expires, 0), created_at, updated_at FROM task ORDER BY id`)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id, parent, expires, created, updated int64
			var title, why, status string
			var priority int
			if err := rows.Scan(&id, &title, &why, &status, &priority, &parent, &expires, &created, &updated); err != nil {
				rows.Close()
				return err
			}
			it := health.Item{
				ID: api.TaskID(id), Title: title, Body: why, Status: health.Status(status),
				Priority: priority + 1, // stored 0 is the most urgent
				Created:  time.Unix(created, 0).UTC(), Updated: time.Unix(updated, 0).UTC(),
			}
			if parent != 0 {
				it.Parent = api.TaskID(parent)
			}
			if it.Status == health.Active && expires <= now.Unix() {
				it.Status = health.Open
			}
			at[id] = len(b.Items)
			b.Items = append(b.Items, it)
		}
		if err := closeRows(rows); err != nil {
			return err
		}

		each := func(query string, fn func(it *health.Item, rows scanner) error) error {
			rows, err := q.QueryContext(ctx, query)
			if err != nil {
				return err
			}
			for rows.Next() {
				var id int64
				one := &first{rows: rows, id: &id}
				if err := one.peek(); err != nil {
					rows.Close()
					return err
				}
				i, ok := at[id]
				if !ok {
					continue
				}
				if err := fn(&b.Items[i], one); err != nil {
					rows.Close()
					return err
				}
			}
			return closeRows(rows)
		}

		if err := each(`SELECT task_id, text FROM criterion ORDER BY task_id, pos`, func(it *health.Item, r scanner) error {
			it.Criteria = append(it.Criteria, r.text())
			return nil
		}); err != nil {
			return err
		}
		if err := each(`SELECT task_id, value FROM tag WHERE kind = 'label' ORDER BY task_id, value`, func(it *health.Item, r scanner) error {
			it.Labels = append(it.Labels, r.text())
			return nil
		}); err != nil {
			return err
		}
		// src must close before dst is ready: dst depends on src.
		if err := each(`SELECT dst, CAST(src AS TEXT) FROM link WHERE kind = 'blocks' ORDER BY dst, src`, func(it *health.Item, r scanner) error {
			var n int64
			for _, c := range r.text() {
				n = n*10 + int64(c-'0')
			}
			it.DependsOn = append(it.DependsOn, api.TaskID(n))
			return nil
		}); err != nil {
			return err
		}
		// A note someone wrote is a change to the task, and the task row does not
		// record it. Notes the tool writes itself are not.
		return each(`SELECT task_id, CAST(MAX(created_at) AS TEXT) FROM note
			WHERE task_id IS NOT NULL AND kind <> 'lesson' AND auto = 0 GROUP BY task_id`, func(it *health.Item, r scanner) error {
			var n int64
			for _, c := range r.text() {
				n = n*10 + int64(c-'0')
			}
			if t := time.Unix(n, 0).UTC(); t.After(it.Updated) {
				it.Updated = t
			}
			return nil
		})
	})
	if err != nil {
		return nil, err
	}
	return b, nil
}

// scanner gives the second column of a two-column row whose first is a task id.
type scanner interface{ text() string }

type first struct {
	rows interface{ Scan(...any) error }
	id   *int64
	val  string
}

func (f *first) peek() error  { return f.rows.Scan(f.id, &f.val) }
func (f *first) text() string { return f.val }
func closeRows(rows interface {
	Close() error
	Err() error
}) error {
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	return rows.Close()
}

// suggest gives the fix as the command that makes it, where there is one.
func suggest(f health.Finding) string {
	switch f.Kind {
	case health.KindDuplicates:
		return brand.Cmd("cancel", f.IDs[1], "--dup-of", f.IDs[0]) + ", or " + brand.Cmd("update", f.IDs[1], "--related", f.IDs[0]) + " if both are needed"
	case health.KindNoCriteria:
		return brand.Cmd("update", f.IDs[0], "--done-when", `"what must be true when it is done"`)
	case health.KindVague:
		return brand.Cmd("update", f.IDs[0], "--why", `"what is wanted or wrong, and where"`) + ", or " + brand.Cmd("cancel", f.IDs[0])
	case health.KindPileUp:
		return brand.Cmd("update", "T", "--priority", "N") + " on the ones that can wait"
	}
	return ""
}
