package ownstore

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/health"
	"github.com/ostrenkiy/bycatch/internal/store"
)

func TestLoadReadsTasksAsItemsAndWritesNothing(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	day := func(n int) int64 { return now.AddDate(0, 0, -n).Unix() }
	path := filepath.Join(t.TempDir(), "store.db")
	s, err := store.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	err = s.Write(ctx, func(tx store.Tx) error {
		for _, q := range []struct {
			sql  string
			args []any
		}{
			{`INSERT INTO task(id, title, why, priority, origin_kind, origin_actor, created_at, updated_at) VALUES(1, 'Parent', 'why one', 0, 'agent', 'a', ?, ?)`, []any{day(50), day(40)}},
			{`INSERT INTO task(id, title, parent_id, origin_kind, origin_actor, created_at, updated_at) VALUES(2, 'Child', 1, 'agent', 'a', ?, ?)`, []any{day(30), day(30)}},
			// Claimed, and the claim still runs.
			{`INSERT INTO task(id, title, status, claim_session, claim_expires, origin_kind, origin_actor, created_at, updated_at) VALUES(3, 'Held', 'active', 's', ?, 'agent', 'a', ?, ?)`, []any{now.Unix() + 60, day(9), day(9)}},
			// Claimed, and the claim ran out: the next command would release it.
			{`INSERT INTO task(id, title, status, claim_session, claim_expires, origin_kind, origin_actor, created_at, updated_at) VALUES(4, 'Lapsed', 'active', 's', ?, 'agent', 'a', ?, ?)`, []any{now.Unix() - 60, day(9), day(9)}},
			{`INSERT INTO task(id, title, status, dup_of, origin_kind, origin_actor, created_at, updated_at, closed_at) VALUES(5, 'Merged', 'canceled', 1, 'agent', 'a', ?, ?, ?)`, []any{day(8), day(8), day(7)}},
			{`INSERT INTO criterion(task_id, pos, text) VALUES(2, 1, 'first'), (2, 3, 'third')`, nil},
			{`INSERT INTO tag(task_id, kind, value) VALUES(2, 'label', 'ci'), (2, 'keyword', 'not a label')`, nil},
			{`INSERT INTO link(src, dst, kind) VALUES(3, 2, 'blocks'), (1, 4, 'related')`, nil},
			{`INSERT INTO note(task_id, kind, body, auto, actor, actor_kind, created_at) VALUES(1, 'progress', 'by a session', 0, 'a', 'agent', ?), (2, 'handoff', 'by the tool', 1, 'a', 'agent', ?)`, []any{day(5), day(1)}},
		} {
			if _, err := tx.ExecContext(ctx, q.sql, q.args...); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	b, err := Load(ctx, path, "project x", now)
	if err != nil {
		t.Fatal(err)
	}
	at := func(n int) time.Time { return time.Unix(day(n), 0).UTC() }
	want := []health.Item{
		// The note a session wrote five days ago is the task's last change.
		{ID: "T-1", Title: "Parent", Body: "why one", Status: health.Open, Priority: 1, Created: at(50), Updated: at(5)},
		{ID: "T-2", Title: "Child", Status: health.Open, Priority: 3, Parent: "T-1", Criteria: []string{"first", "third"},
			Labels: []string{"ci"}, DependsOn: []string{"T-3"}, Created: at(30), Updated: at(30)},
		{ID: "T-3", Title: "Held", Status: health.Active, Priority: 3, Created: at(9), Updated: at(9)},
		{ID: "T-4", Title: "Lapsed", Status: health.Open, Priority: 3, Created: at(9), Updated: at(9)},
		{ID: "T-5", Title: "Merged", Status: health.Canceled, Priority: 3, Created: at(8), Updated: at(8)},
	}
	if !reflect.DeepEqual(b.Items, want) {
		t.Fatalf("items:\n got  %+v\n want %+v", b.Items, want)
	}
	if b.Store != Name() || b.Path != "project x" {
		t.Errorf("store %q at %q", b.Store, b.Path)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Error("reading changed the store file")
	}
	if _, err := Load(ctx, filepath.Join(t.TempDir(), "none.db"), "x", now); err == nil {
		t.Error("a store that is not there loads")
	}
}
