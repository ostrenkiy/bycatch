package rank

import (
	"context"
	"sort"
	"strings"
	"time"
	"unicode"
)

// Default returns the ranker the binary uses.
func Default() Ranker { return baseline{} }

// baseline is a deliberately plain ranker: full-text retrieval with OR between terms,
// then word-set overlap. It exists so the rest of the system has something to run
// against; the tuned lexical ranker replaces it behind the same constructor.
type baseline struct{}

var baselineStop = map[string]bool{
	"a": true, "an": true, "the": true, "and": true, "or": true, "of": true, "to": true,
	"in": true, "on": true, "for": true, "with": true, "is": true, "it": true, "be": true,
	"when": true, "should": true, "fix": true, "add": true, "make": true,
}

func words(s string) []string {
	fields := strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	seen := map[string]bool{}
	var out []string
	for _, f := range fields {
		if len(f) < 2 || baselineStop[f] || seen[f] {
			continue
		}
		seen[f] = true
		out = append(out, f)
	}
	return out
}

// matchQuery builds an FTS5 query that matches any of the words. A plain multi-word
// MATCH is an AND, which would miss every paraphrase.
func matchQuery(ws []string) string {
	quoted := make([]string, len(ws))
	for i, w := range ws {
		quoted[i] = `"` + w + `"`
	}
	return strings.Join(quoted, " OR ")
}

func overlap(a, b []string) (score float64, shared []string) {
	if len(a) == 0 || len(b) == 0 {
		return 0, nil
	}
	set := map[string]bool{}
	for _, w := range a {
		set[w] = true
	}
	union := len(set)
	for _, w := range b {
		if set[w] {
			shared = append(shared, w)
		} else {
			union++
		}
	}
	return float64(len(shared)) / float64(union), shared
}

func (baseline) Duplicates(ctx context.Context, q Queryer, d Draft, closedSince time.Time) ([]Match, error) {
	ws := words(d.Title + " " + strings.Join(d.Keywords, " "))
	if len(ws) == 0 {
		return nil, nil
	}
	rows, err := q.QueryContext(ctx, `
SELECT t.id, t.title
  FROM task_search s JOIN task t ON t.id = s.rowid
 WHERE task_search MATCH ?
   AND t.id <> ?
   AND (t.status IN ('open','active') OR t.closed_at >= ?)
 ORDER BY bm25(task_search) LIMIT 20`, matchQuery(ws), d.Exclude, closedSince.Unix())
	if err != nil {
		return nil, err
	}
	type found struct {
		id    int64
		title string
	}
	var cands []found
	for rows.Next() {
		var f found
		if err := rows.Scan(&f.id, &f.title); err != nil {
			rows.Close()
			return nil, err
		}
		cands = append(cands, f)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	var out []Match
	for _, f := range cands {
		// The report is scored against the title, against the title with the task's
		// keywords, labels and paths, and against each alias by itself; the best
		// score counts. An alias is another report's wording of the same work: joined
		// to the title it would only dilute both, and every report folded into a
		// task would make the next match weaker.
		aliases, others, err := tagsOf(ctx, q, f.id)
		if err != nil {
			return nil, err
		}
		score, shared := overlap(ws, words(f.title))
		for _, text := range append([]string{f.title + " " + strings.Join(others, " ")}, aliases...) {
			if s, sh := overlap(ws, words(text)); s > score {
				score, shared = s, sh
			}
		}
		if score <= 0 {
			continue
		}
		m := Match{TaskID: f.id, Score: score, Strong: score >= 0.6}
		if len(shared) > 0 {
			m.Reasons = []string{"shared words: " + strings.Join(shared, ", ")}
		}
		out = append(out, m)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	return out, nil
}

// tagsOf returns a task's aliases, and its other tags (keywords, labels, paths).
func tagsOf(ctx context.Context, q Queryer, task int64) (aliases, others []string, err error) {
	rows, err := q.QueryContext(ctx, `SELECT kind, value FROM tag WHERE task_id = ? ORDER BY kind, value`, task)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var kind, value string
		if err := rows.Scan(&kind, &value); err != nil {
			return nil, nil, err
		}
		if kind == "alias" {
			aliases = append(aliases, value)
		} else {
			others = append(others, value)
		}
	}
	return aliases, others, rows.Err()
}

func (baseline) Lessons(ctx context.Context, q Queryer, d Draft, limit int) ([]int64, error) {
	ws := words(d.Title + " " + strings.Join(d.Keywords, " ") + " " + strings.Join(d.Labels, " "))
	if len(ws) == 0 || limit <= 0 {
		return nil, nil
	}
	rows, err := q.QueryContext(ctx, `
SELECT n.id
  FROM lesson_search s JOIN note n ON n.id = s.rowid
 WHERE lesson_search MATCH ? AND n.kind = 'lesson' AND n.superseded_by IS NULL
 ORDER BY bm25(lesson_search) LIMIT ?`, matchQuery(ws), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
