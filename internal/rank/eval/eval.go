// Package eval measures a Ranker's duplicate check against fixtures of paraphrased and
// unrelated task pairs. It is the fixed measuring stick: every ranker is scored by the
// same protocol, on a development set it may be tuned against and on a held-out set it
// has never seen.
//
// Protocol. One store is seeded with every pair's `stored` task plus the background
// tasks, all open. Then, one report at a time and without storing it:
//
//   - a paraphrase pair counts as a hit when its stored task comes back as a Strong
//     match for its report (recall = hits / paraphrase pairs);
//   - an unrelated pair counts as a false positive when its report gets any Strong match
//     at all, because that is the moment `add` would stop and ask for nothing
//     (false-positive rate = false positives / unrelated pairs).
//
// Fixture authors guarantee that no report is the same work as any stored or background
// task other than the stored task of its own paraphrase pair.
package eval

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"

	"github.com/ostrenkiy/tq/internal/rank"
	"github.com/ostrenkiy/tq/internal/store"
)

// Task is the searchable part of a task as a filer would write it.
type Task struct {
	Title    string   `json:"title"`
	Why      string   `json:"why,omitempty"`
	Keywords []string `json:"keywords,omitempty"`
	Aliases  []string `json:"aliases,omitempty"` // titles of earlier reports folded into this task
	Paths    []string `json:"paths,omitempty"`
	Labels   []string `json:"labels,omitempty"`
}

// Pair is a task already in the backlog and a later report.
type Pair struct {
	ID     string `json:"id"`
	Stored Task   `json:"stored"`
	Report Task   `json:"report"`
	Note   string `json:"note,omitempty"` // why the pair is interesting
}

// Fixture is one eval set.
type Fixture struct {
	About       string `json:"about"`
	Background  []Task `json:"background"`  // filler tasks that make the store realistic
	Paraphrases []Pair `json:"paraphrases"` // the same work in different words
	Unrelated   []Pair `json:"unrelated"`   // different work, many of them near misses
}

// Result is the outcome of one run.
type Result struct {
	Paraphrases    int
	Hits           int
	Unrelated      int
	FalsePositives int
	Missed         []string // ids of paraphrase pairs that were not caught
	FalseAlarms    []string // ids of unrelated pairs that were stopped
	StrayStrong    int      // strong matches on paraphrase reports other than the expected task
	Stored         int      // tasks in the seeded store
}

// Recall is the share of paraphrase pairs caught.
func (r Result) Recall() float64 {
	if r.Paraphrases == 0 {
		return 0
	}
	return float64(r.Hits) / float64(r.Paraphrases)
}

// FalsePositiveRate is the share of unrelated reports that would have been stopped.
func (r Result) FalsePositiveRate() float64 {
	if r.Unrelated == 0 {
		return 0
	}
	return float64(r.FalsePositives) / float64(r.Unrelated)
}

func (r Result) String() string {
	return fmt.Sprintf("recall %.1f%% (%d/%d)  false-positive rate %.1f%% (%d/%d)  store %d tasks",
		100*r.Recall(), r.Hits, r.Paraphrases, 100*r.FalsePositiveRate(), r.FalsePositives, r.Unrelated, r.Stored)
}

// Load reads a fixture file.
func Load(path string) (*Fixture, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var f Fixture
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &f, nil
}

// Run seeds a throwaway store under dir and scores the ranker against the fixture.
func Run(ctx context.Context, r rank.Ranker, f *Fixture, dir string) (Result, error) {
	var res Result
	db, err := sql.Open("sqlite", filepath.Join(dir, "eval.db"))
	if err != nil {
		return res, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.ExecContext(ctx, store.Schema); err != nil {
		return res, fmt.Errorf("schema: %w", err)
	}

	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	insert := func(t Task) (int64, error) {
		x, err := db.ExecContext(ctx,
			`INSERT INTO task(title, why, origin_kind, origin_actor, created_at, updated_at)
			 VALUES(?, ?, 'agent', 'eval', ?, ?)`, t.Title, t.Why, now.Unix(), now.Unix())
		if err != nil {
			return 0, err
		}
		id, _ := x.LastInsertId()
		for kind, vals := range map[string][]string{"keyword": t.Keywords, "alias": t.Aliases, "path": t.Paths, "label": t.Labels} {
			for _, v := range vals {
				if _, err := db.ExecContext(ctx,
					`INSERT OR IGNORE INTO tag(task_id, kind, value) VALUES(?, ?, ?)`, id, kind, v); err != nil {
					return 0, err
				}
			}
		}
		_, err = db.ExecContext(ctx,
			`INSERT INTO task_search(rowid, title, why, tags) VALUES(?, ?, ?, ?)`,
			id, t.Title, t.Why, store.SearchTags(t.Keywords, t.Aliases, t.Labels, t.Paths))
		return id, err
	}

	for _, t := range f.Background {
		if _, err := insert(t); err != nil {
			return res, err
		}
		res.Stored++
	}
	expected := map[string]int64{}
	for _, p := range append(append([]Pair{}, f.Paraphrases...), f.Unrelated...) {
		id, err := insert(p.Stored)
		if err != nil {
			return res, err
		}
		expected[p.ID] = id
		res.Stored++
	}

	draft := func(t Task) rank.Draft {
		return rank.Draft{Title: t.Title, Why: t.Why, Keywords: t.Keywords, Paths: t.Paths, Labels: t.Labels}
	}
	closedSince := now.AddDate(0, 0, -30)

	res.Paraphrases = len(f.Paraphrases)
	for _, p := range f.Paraphrases {
		ms, err := r.Duplicates(ctx, db, draft(p.Report), closedSince)
		if err != nil {
			return res, fmt.Errorf("pair %s: %w", p.ID, err)
		}
		hit := false
		for _, m := range ms {
			if !m.Strong {
				continue
			}
			if m.TaskID == expected[p.ID] {
				hit = true
			} else {
				res.StrayStrong++
			}
		}
		if hit {
			res.Hits++
		} else {
			res.Missed = append(res.Missed, p.ID)
		}
	}

	res.Unrelated = len(f.Unrelated)
	for _, p := range f.Unrelated {
		ms, err := r.Duplicates(ctx, db, draft(p.Report), closedSince)
		if err != nil {
			return res, fmt.Errorf("pair %s: %w", p.ID, err)
		}
		for _, m := range ms {
			if m.Strong {
				res.FalsePositives++
				res.FalseAlarms = append(res.FalseAlarms, p.ID)
				break
			}
		}
	}
	return res, nil
}
