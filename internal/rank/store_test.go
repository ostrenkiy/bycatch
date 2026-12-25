package rank

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/ostrenkiy/bycatch/internal/store"
)

// testTask is the searchable part of a task, as core would store it.
type testTask struct {
	Title    string    `json:"title"`
	Why      string    `json:"why"`
	Keywords []string  `json:"keywords"`
	Paths    []string  `json:"paths"`
	Labels   []string  `json:"labels"`
	Aliases  []string  `json:"-"`
	Parent   int64     `json:"-"`
	Status   string    `json:"-"` // open when empty
	ClosedAt time.Time `json:"-"`
	DupOf    int64     `json:"-"`
}

var testNow = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

// newStore opens an empty store with the real schema.
func newStore(t testing.TB) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "rank.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(store.Throwaway); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(store.Schema); err != nil {
		t.Fatal(err)
	}
	return db
}

// addTask stores a task the way core does: the row, its tags and its search row.
func addTask(t testing.TB, db interface {
	Exec(string, ...any) (sql.Result, error)
}, x testTask) int64 {
	t.Helper()
	status := x.Status
	if status == "" {
		status = "open"
	}
	var closed, parent, dup, session, expires any
	if !x.ClosedAt.IsZero() {
		closed = x.ClosedAt.Unix()
	}
	if x.Parent != 0 {
		parent = x.Parent
	}
	if x.DupOf != 0 {
		dup = x.DupOf
	}
	if status == "active" { // a claim has a holder and an expiry, or neither
		session, expires = "s1", testNow.Add(8*time.Hour).Unix()
	}
	res, err := db.Exec(`INSERT INTO task(title, why, status, parent_id, dup_of, claim_session, claim_expires, origin_kind, origin_actor, created_at, updated_at, closed_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, 'agent', 'test', ?, ?, ?)`,
		x.Title, x.Why, status, parent, dup, session, expires, testNow.Unix(), testNow.Unix(), closed)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	for kind, vals := range map[string][]string{"keyword": x.Keywords, "path": x.Paths, "label": x.Labels, "alias": x.Aliases} {
		for _, v := range vals {
			if _, err := db.Exec(`INSERT OR IGNORE INTO tag(task_id, kind, value) VALUES(?, ?, ?)`, id, kind, v); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := db.Exec(`INSERT INTO task_search(rowid, title, why, tags) VALUES(?, ?, ?, ?)`,
		id, x.Title, x.Why, store.SearchTags(x.Keywords, x.Aliases, x.Labels, x.Paths)); err != nil {
		t.Fatal(err)
	}
	return id
}

func draftOf(x testTask) Draft {
	return Draft{Title: x.Title, Why: x.Why, Keywords: x.Keywords, Paths: x.Paths, Labels: x.Labels, Parent: x.Parent}
}

func duplicates(t testing.TB, db *sql.DB, d Draft) []Match {
	t.Helper()
	ms, err := Default().Duplicates(context.Background(), db, d, testNow.AddDate(0, 0, -30))
	if err != nil {
		t.Fatal(err)
	}
	return ms
}
