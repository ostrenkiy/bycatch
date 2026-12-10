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
SELECT t.id, t.title, s.tags
  FROM task_search s JOIN task t ON t.id = s.rowid
 WHERE task_search MATCH ?
   AND t.id <> ?
   AND (t.status IN ('open','active') OR t.closed_at >= ?)
 ORDER BY bm25(task_search) LIMIT 20`, matchQuery(ws), d.Exclude, closedSince.Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Match
	for rows.Next() {
		var id int64
		var title, tags string
		if err := rows.Scan(&id, &title, &tags); err != nil {
			return nil, err
		}
		score, shared := overlap(ws, words(title+" "+tags))
		if score <= 0 {
			continue
		}
		m := Match{TaskID: id, Score: score, Strong: score >= 0.6}
		if len(shared) > 0 {
			m.Reasons = []string{"shared words: " + strings.Join(shared, ", ")}
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	return out, nil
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
