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
	"math/rand"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"

	"github.com/ostrenkiy/bycatch/internal/rank"
	"github.com/ostrenkiy/bycatch/internal/store"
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

// now is the moment every eval store lives in; closed tasks count as recent for 30 days.
var now = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

// open creates a throwaway store under dir and returns it with a function that files a
// task the way `add` would: the row, its tags and its line in the search index.
func open(ctx context.Context, dir string) (*sql.DB, func(Task) (int64, error), error) {
	db, err := sql.Open("sqlite", filepath.Join(dir, "eval.db"))
	if err != nil {
		return nil, nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.ExecContext(ctx, store.Throwaway); err != nil {
		db.Close()
		return nil, nil, fmt.Errorf("settings: %w", err)
	}
	if _, err := db.ExecContext(ctx, store.Schema); err != nil {
		db.Close()
		return nil, nil, fmt.Errorf("schema: %w", err)
	}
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
	return db, insert, nil
}

func draft(t Task) rank.Draft {
	return rank.Draft{Title: t.Title, Why: t.Why, Keywords: t.Keywords, Paths: t.Paths, Labels: t.Labels}
}

// Stop is one task the ranker would have refused to file during a replay.
type Stop struct {
	Title   string // the task being filed
	Against string // the title of the best strong match already in the store
}

// ReplayResult is the outcome of filing a backlog task by task.
type ReplayResult struct {
	Filed int
	Stops []Stop
}

func (r ReplayResult) String() string {
	return fmt.Sprintf("replay %d wrong stops in %d tasks filed", len(r.Stops), r.Filed)
}

// Replay files the fixture's background and stored tasks one after another into an empty
// store, asking the ranker about each before it goes in. They are all different pieces
// of work, so every Strong match is a wrong stop: the question `add` would have asked on
// an ordinary day about unrelated work. The pair protocol of Run cannot see these, since
// its stores are full before the first report arrives. Seed 0 keeps the file order; any
// other seed shuffles the tasks reproducibly.
func Replay(ctx context.Context, r rank.Ranker, f *Fixture, dir string, seed int64) (ReplayResult, error) {
	var res ReplayResult
	db, insert, err := open(ctx, dir)
	if err != nil {
		return res, err
	}
	defer db.Close()

	tasks := append([]Task{}, f.Background...)
	for _, p := range f.Paraphrases {
		tasks = append(tasks, p.Stored)
	}
	for _, p := range f.Unrelated {
		tasks = append(tasks, p.Stored)
	}
	if seed != 0 {
		rand.New(rand.NewSource(seed)).Shuffle(len(tasks), func(i, j int) { tasks[i], tasks[j] = tasks[j], tasks[i] })
	}
	titles := map[int64]string{}
	for _, t := range tasks {
		ms, err := r.Duplicates(ctx, db, draft(t), now.AddDate(0, 0, -30))
		if err != nil {
			return res, fmt.Errorf("replay %q: %w", t.Title, err)
		}
		for _, m := range ms {
			if m.Strong {
				res.Stops = append(res.Stops, Stop{Title: t.Title, Against: titles[m.TaskID]})
				break
			}
		}
		id, err := insert(t)
		if err != nil {
			return res, err
		}
		titles[id] = t.Title
		res.Filed++
	}
	return res, nil
}

// Run seeds a throwaway store under dir and scores the ranker against the fixture.
func Run(ctx context.Context, r rank.Ranker, f *Fixture, dir string) (Result, error) {
	var res Result
	db, insert, err := open(ctx, dir)
	if err != nil {
		return res, err
	}
	defer db.Close()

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
