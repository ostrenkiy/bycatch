// Package rank decides which stored tasks look like the same work as a new report, and
// which lessons bear on a task. It is the one interface behind duplicate detection and
// lesson matching, so a different ranker (for example opt-in embeddings in serve mode)
// can replace the lexical one without a schema change.
//
// A Ranker only reads. It may query the tables task, tag, link, note, note_tag and the
// full-text tables task_search and lesson_search (see internal/store/schema.sql).
package rank

import (
	"context"
	"database/sql"
	"time"
)

// Queryer is the read side of a database transaction.
type Queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Draft is the text and tags of a task, either about to be filed or already stored.
type Draft struct {
	Title    string
	Why      string
	Keywords []string
	Labels   []string
	Paths    []string
	Parent   int64 // 0 when it has none; siblings are candidates
	Exclude  int64 // a stored task to leave out of the results (the draft itself), or 0
}

// Match is one candidate with a score in [0,1]. Strong means "likely the same work":
// `add` stops and asks when any candidate is strong.
type Match struct {
	TaskID  int64
	Score   float64
	Strong  bool
	Reasons []string // short, human-readable: "shared words: login, flaky", "same path"
}

// Ranker finds duplicate candidates and relevant lessons.
type Ranker interface {
	// Duplicates returns stored tasks that may be the same work as d, best first.
	// It considers open and active tasks, tasks closed at or after closedSince, siblings
	// of d.Parent, and tasks that share a path with d.
	Duplicates(ctx context.Context, q Queryer, d Draft, closedSince time.Time) ([]Match, error)

	// Lessons returns the ids of unsuperseded lessons that bear on d, best first, at
	// most limit of them.
	Lessons(ctx context.Context, q Queryer, d Draft, limit int) ([]int64, error)
}
