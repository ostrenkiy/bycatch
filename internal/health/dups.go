package health

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/ostrenkiy/bycatch/internal/rank"
	"github.com/ostrenkiy/bycatch/internal/store"
)

// Candidate is a pair of live items a ranker finds alike. Strong means "likely the
// same work" in the ranker's own terms; the rest are what a looser reading would add.
// None of them is a finding any more: they are for corpus/, which measures rankers
// (Options.Ranker). Of the strong pairs, those that stand alone are the ones a check would
// name (Reported).
type Candidate struct {
	A      string  `json:"a"`
	B      string  `json:"b"`
	Score  float64 `json:"score"`
	Strong bool    `json:"strong"`
	// Series marks a strong pair that would not be named: one of its items is strongly
	// alike to a third item as well. Two tasks filed for the same work are a pair;
	// tasks cut from one template are a family, each alike to several others. One
	// title on exactly two open items is a pair whatever else the two are alike to.
	Series  bool     `json:"series,omitempty"`
	Reasons []string `json:"reasons,omitempty"`
}

// Reported says whether a check would name the pair: strong, and no part of a series. Up to
// health-4 these were the findings.
func (c Candidate) Reported() bool { return c.Strong && !c.Series }

// index is the items in a store of v1's schema, held in memory, which is what a
// rank.Ranker reads. Building it writes no file.
type index struct {
	db *sql.DB
}

// newIndex loads the items. Row i+1 is items[i]; ids names each item's row.
func newIndex(ctx context.Context, items []Item, ids map[string]int64, now time.Time) (*index, error) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		return nil, err
	}
	// One connection: each connection to ":memory:" is a database of its own.
	db.SetMaxOpenConns(1)
	x := &index{db: db}
	if err := x.load(ctx, items, ids, now); err != nil {
		db.Close()
		return nil, err
	}
	return x, nil
}

func (x *index) Close() error { return x.db.Close() }

func (x *index) load(ctx context.Context, items []Item, ids map[string]int64, now time.Time) error {
	tx, err := x.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, store.Schema); err != nil {
		return fmt.Errorf("health index: %w", err)
	}
	task, err := tx.PrepareContext(ctx, `INSERT INTO task(id, title, why, status, claim_session, claim_expires,
		origin_kind, origin_actor, created_at, updated_at, closed_at) VALUES(?, ?, ?, ?, ?, ?, 'agent', 'health', ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer task.Close()
	search, err := tx.PrepareContext(ctx, `INSERT INTO task_search(rowid, title, why, tags) VALUES(?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer search.Close()
	tag, err := tx.PrepareContext(ctx, `INSERT OR IGNORE INTO tag(task_id, kind, value) VALUES(?, 'label', ?)`)
	if err != nil {
		return err
	}
	defer tag.Close()

	at := now.Unix()
	for i, it := range items {
		id := int64(i + 1)
		var session, expires, closed any
		status := string(it.Status)
		switch {
		case it.Shelved || it.Status == Canceled:
			// Out of the ranker's sight: a closed task is a candidate only when it
			// closed inside the window, and the window asked for is empty.
			status, closed = string(Canceled), at
		case it.Status == Done:
			closed = at
		case it.Status == Active: // a claim has a holder and an expiry, or neither
			session, expires = "health", at
		default:
			status = string(Open)
		}
		if _, err := task.ExecContext(ctx, id, it.Title, it.Body, status, session, expires, at, at, closed); err != nil {
			return fmt.Errorf("health index: item %s: %w", it.ID, err)
		}
		if _, err := search.ExecContext(ctx, id, it.Title, it.Body, store.SearchTags(it.Labels)); err != nil {
			return fmt.Errorf("health index: item %s: %w", it.ID, err)
		}
		for _, l := range it.Labels {
			if _, err := tag.ExecContext(ctx, id, l); err != nil {
				return err
			}
		}
	}
	// Parents go in once every row exists: an item may come before its parent.
	for i, it := range items {
		if p, ok := ids[it.Parent]; ok && p != int64(i+1) {
			if _, err := tx.ExecContext(ctx, `UPDATE task SET parent_id = ? WHERE id = ?`, p, i+1); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// candidates asks the ranker, for every live item, which other live items look like the
// same work, and returns each pair once with the better of its two scores. A pair the
// backlog itself ties together is left out, as v1 leaves out what a report names: an
// item and its ancestor, and an item and what it depends on.
func candidates(ctx context.Context, r rank.Ranker, items []Item, ids map[string]int64, now time.Time) ([]Candidate, error) {
	x, err := newIndex(ctx, items, ids, now)
	if err != nil {
		return nil, err
	}
	defer x.Close()

	// Nothing closed is a candidate: the window opens after every closing time.
	never := now.AddDate(100, 0, 0)
	type key struct{ a, b int }
	found := map[key]Candidate{}
	for i, it := range items {
		if !it.Status.Live() || it.Shelved {
			continue
		}
		d := rank.Draft{Title: it.Title, Why: it.Body, Labels: it.Labels, Parent: ids[it.Parent], Exclude: int64(i + 1)}
		matches, err := r.Duplicates(ctx, x.db, d, never)
		if err != nil {
			return nil, fmt.Errorf("duplicate check of %s: %w", it.ID, err)
		}
		for _, m := range matches {
			j := int(m.TaskID) - 1
			if j < 0 || j >= len(items) || j == i || !items[j].Status.Live() || items[j].Shelved {
				continue
			}
			if tied(items, ids, i, j) {
				continue
			}
			k := key{min(i, j), max(i, j)}
			c, seen := found[k]
			if !seen || m.Score > c.Score {
				c = Candidate{A: items[k.a].ID, B: items[k.b].ID, Score: m.Score, Strong: c.Strong, Reasons: m.Reasons}
			}
			c.Strong = c.Strong || m.Strong
			found[k] = c
		}
	}
	// How many others each item is strongly alike to. More than one, and what looks like
	// a duplicate is one of a series: on real backlogs most strong pairs are tasks cut
	// from one template, the same sentence with another module or another date in it.
	partners := map[string]int{}
	for _, c := range found {
		if c.Strong {
			partners[c.A]++
			partners[c.B]++
		}
	}
	// How many open items carry each title. One title twice is one report filed twice,
	// and stays a pair when both copies are alike to a third task as well; one title
	// three times or more is a family again.
	titled := map[string]int{}
	for _, it := range items {
		if w := wording(it.Title); w != "" && it.Status.Live() && !it.Shelved {
			titled[w]++
		}
	}
	out := make([]Candidate, 0, len(found))
	for k, c := range found {
		w := wording(items[k.a].Title)
		twice := titled[w] == 2 && w == wording(items[k.b].Title)
		c.Series = c.Strong && !twice && (partners[c.A] > 1 || partners[c.B] > 1)
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		switch {
		case a.Reported() != b.Reported():
			return a.Reported()
		case a.Strong != b.Strong:
			return a.Strong
		case a.Score != b.Score:
			return a.Score > b.Score
		case a.A != b.A:
			return LessID(a.A, b.A)
		}
		return LessID(a.B, b.B)
	})
	return out, nil
}

// wording is what two copies of one title share: its letters and digits in lower case,
// the words one space apart. A title without a letter or a digit has none.
func wording(title string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(title) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		} else {
			b.WriteByte(' ')
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// tied reports whether the backlog itself links items i and j: one is an ancestor of
// the other, or one depends on the other.
func tied(items []Item, ids map[string]int64, i, j int) bool {
	return above(items, ids, i, j) || above(items, ids, j, i) || depends(items[i], items[j]) || depends(items[j], items[i])
}

func depends(a, b Item) bool {
	for _, d := range a.DependsOn {
		if d == b.ID {
			return true
		}
	}
	return false
}

// above reports whether item anc is an ancestor of item i. The walk stops after as many
// steps as there are items, so a loop of parents ends.
func above(items []Item, ids map[string]int64, anc, i int) bool {
	for steps := 0; steps < len(items); steps++ {
		p, ok := ids[items[i].Parent]
		if !ok {
			return false
		}
		i = int(p) - 1
		if i == anc {
			return true
		}
	}
	return false
}

// sameTitles pairs the live items that carry one title, when they are exactly two and the backlog
// does not link them. That is a fact about the list and no guess. One title on three items or more is
// a series, such as a weekly report.
func (c *checker) sameTitles() []Finding {
	having := map[string][]int{}
	var said []string
	for _, i := range c.live {
		w := wording(c.items[i].Title)
		if w == "" {
			continue
		}
		if len(having[w]) == 0 {
			said = append(said, w)
		}
		having[w] = append(having[w], i)
	}
	out := []Finding{}
	for _, w := range said {
		if two := having[w]; len(two) == 2 && !tied(c.items, c.ids, two[0], two[1]) {
			out = append(out, c.finding(KindSameTitle, []string{c.items[two[0]].ID, c.items[two[1]].ID}, "two open items have this title",
				"read both; close one if they are the same work, or else rename one"))
		}
	}
	return out
}
