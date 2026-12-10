package rank

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"sort"
	"strings"
	"time"
)

// Default returns the ranker the binary uses.
func Default() Ranker { return lexical{margin: strongMargin} }

const (
	// strongMargin decides "likely the same work": the title terms two tasks share must
	// outweigh the title terms only one of them has by this much. A term weighs 1 when no
	// stored task mentions it and less the more of them do, so the margin reads as "one
	// and a bit rare words more in common than apart". Chosen by cross-validation on the
	// development fixture (TestMarginCrossValidation).
	strongMargin = 1.25

	searchLimit = 40 // candidates taken from the full-text index, best match first
	extraLimit  = 40 // siblings and tasks on the same path considered beside them
	resultLimit = 10 // matches returned, unless more than that are strong
)

// lexical ranks by concept-weighted term overlap. Text is reduced to terms (terms in
// text.go): stemmed words, with the synonyms of concepts.go mapped to one concept. Two
// tasks are compared by the terms of their titles; keywords, aliases, labels and paths
// count as further places where a title term may be found.
type lexical struct {
	margin float64
}

// doc is the normalised form of a task.
type doc struct {
	title []term            // distinct terms of the title, in order
	scope []string          // the first of them, when they stand before a colon: "orders table: ..."
	text  map[string]string // every term of the title and tags -> as written
	whole map[string]bool   // neighbouring words of the task, run together
}

func newDoc(title, tags string) doc {
	d := doc{text: map[string]string{}, whole: map[string]bool{}}
	add := func(t term) bool {
		for _, a := range t.alts {
			d.whole[a] = true
		}
		if _, ok := d.text[t.key]; ok {
			return false
		}
		d.text[t.key] = t.text
		return true
	}
	for _, t := range terms(title) {
		if add(t) {
			d.title = append(d.title, t)
		}
	}
	for _, t := range terms(tags) {
		add(t)
	}
	// "orders table: add an index" names its scope before the colon. More than three
	// words before a colon are a statement ("Scheduler test is flaky: ..."), not a scope.
	if head, _, ok := strings.Cut(title, ": "); ok && len(tokenize(head)) <= 3 {
		for i, t := range terms(head) {
			if i >= len(d.title) || d.title[i].key != t.key {
				break
			}
			d.scope = append(d.scope, t.key)
		}
	}
	return d
}

// has reports whether the task mentions t: by the same term, or written as one word
// where t's task writes two, or as two where it writes one.
func (d doc) has(t term) bool {
	if _, ok := d.text[t.key]; ok || d.whole[t.key] {
		return true
	}
	for _, a := range t.alts {
		if _, ok := d.text[a]; ok {
			return true
		}
	}
	return false
}

// overlap weighs the title terms of a against b: the weight of those b mentions, the
// weight of those it does not, and the shared words as a wrote them. The first skip
// terms are left out.
func overlap(a, b doc, skip int, weight func(term) float64) (shared, alone float64, words []string) {
	for _, t := range a.title[skip:] {
		if w := weight(t); b.has(t) {
			shared += w
			word := t.text
			if other, ok := b.text[t.key]; ok && stem(other) != stem(word) {
				word += "~" + other // a synonym: say what it was matched with
			}
			words = append(words, word)
		} else {
			alone += w
		}
	}
	return shared, alone, words
}

// sharedScope is the number of leading title terms to leave out of a comparison: a
// scope prefix that both titles carry ("orders table: ...") says where the work is, not
// what it is, so it is no evidence that the work is the same.
func sharedScope(a, b doc) int {
	n := len(a.scope)
	if n == 0 || n != len(b.scope) || n == len(a.title) || n == len(b.title) {
		return 0
	}
	for i, k := range a.scope {
		if b.scope[i] != k {
			return 0
		}
	}
	return n
}

// evidence is what speaks for and against one candidate being the same work.
type evidence struct {
	id            int64
	shared, alone float64  // weight of the title terms in common and apart, on the better side
	words         []string // the terms in common, as written
	path, sibling bool
}

// Duplicates implements Ranker. A candidate is strong when shared - alone reaches the
// margin; its score is shared / (shared + alone + margin), so strong is a score of at
// least one half.
func (r lexical) Duplicates(ctx context.Context, q Queryer, d Draft, closedSince time.Time) ([]Match, error) {
	found, err := r.evidence(ctx, q, d, closedSince)
	if err != nil {
		return nil, err
	}
	out := make([]Match, 0, len(found))
	for _, e := range found {
		m := Match{TaskID: e.id, Strong: e.shared-e.alone >= r.margin}
		if e.shared > 0 {
			m.Score = e.shared / (e.shared + e.alone + r.margin)
		}
		if len(e.words) > 0 {
			m.Reasons = append(m.Reasons, "shared words: "+strings.Join(e.words, ", "))
		}
		if e.path {
			m.Reasons = append(m.Reasons, "same path")
		} else if e.sibling {
			m.Reasons = append(m.Reasons, "same parent")
		}
		out = append(out, m)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].TaskID < out[j].TaskID
	})
	n := resultLimit
	for n < len(out) && out[n].Strong {
		n++
	}
	return out[:min(n, len(out))], nil
}

// evidence finds the candidates for d and weighs each against it.
func (r lexical) evidence(ctx context.Context, q Queryer, d Draft, closedSince time.Time) ([]evidence, error) {
	draft := newDoc(d.Title, strings.Join(d.Keywords, " ")+" "+strings.Join(d.Labels, " ")+" "+strings.Join(d.Paths, " "))
	w := &weigher{ctx: ctx, q: q, known: map[string]float64{}}
	if err := q.QueryRowContext(ctx, `SELECT COALESCE(MAX(id), 0) FROM task`).Scan(&w.tasks); err != nil {
		return nil, err
	}
	if w.tasks == 0 {
		return nil, nil
	}
	cands, err := candidates(ctx, q, d, w.searchQuery(draft, r.margin), closedSince)
	if err != nil || w.err != nil {
		return nil, errors.Join(err, w.err)
	}
	var out []evidence
	for _, c := range cands {
		other := newDoc(c.title, c.tags)
		skip := sharedScope(draft, other)
		// The report's title against the candidate, then the candidate's title against
		// the report: whichever is better covered makes the case, so a terse report can
		// match a long title and the other way round.
		shared, alone, words := overlap(draft, other, skip, w.weight)
		s2, a2, words2 := overlap(other, draft, skip, w.guess)
		if s2 >= r.margin {
			// Only now is it worth asking the store how rare the candidate's own words are.
			s2, a2, words2 = overlap(other, draft, skip, w.weight)
		}
		if s2-a2 > shared-alone {
			shared, alone = s2, a2
		}
		if len(words) == 0 {
			words = words2
		}
		if len(words) > 0 || c.path || c.sibling {
			out = append(out, evidence{c.id, shared, alone, words, c.path, c.sibling})
		}
	}
	return out, w.err
}

type candidate struct {
	id            int64
	title, tags   string
	sibling, path bool
}

// candidates reads the tasks to compare with d: the best full-text matches of query,
// the siblings of d.Parent and the tasks filed with one of d.Paths; among them only
// tasks that are open, active or closed since closedSince, and neither d.Exclude nor a
// task merged into another (its title lives on as an alias of the survivor).
func candidates(ctx context.Context, q Queryer, d Draft, query string, closedSince time.Time) ([]candidate, error) {
	const live = `t.id <> ? AND t.dup_of IS NULL AND (t.status IN ('open','active') OR t.closed_at >= ?)`
	paths, _ := json.Marshal(append([]string{}, d.Paths...))
	var sources []string
	var args []any
	if query != "" {
		sources = append(sources, `
SELECT id FROM (SELECT s.rowid AS id FROM task_search s JOIN task t ON t.id = s.rowid
                 WHERE task_search MATCH ? AND `+live+` ORDER BY s.rank LIMIT ?)`)
		args = append(args, query, d.Exclude, closedSince.Unix(), searchLimit)
	}
	if d.Parent != 0 {
		sources = append(sources, `
SELECT id FROM (SELECT id FROM task WHERE parent_id = ? ORDER BY id DESC LIMIT ?)`)
		args = append(args, d.Parent, extraLimit)
	}
	if len(d.Paths) > 0 {
		sources = append(sources, `
SELECT id FROM (SELECT task_id AS id FROM tag WHERE kind = 'path' AND value IN (SELECT value FROM json_each(?))
                 ORDER BY task_id DESC LIMIT ?)`)
		args = append(args, string(paths), extraLimit)
	}
	if len(sources) == 0 {
		return nil, nil
	}
	rows, err := q.QueryContext(ctx, `
SELECT t.id, t.title, s.tags, COALESCE(t.parent_id = ?, 0),
       EXISTS (SELECT 1 FROM tag g WHERE g.task_id = t.id AND g.kind = 'path'
                  AND g.value IN (SELECT value FROM json_each(?)))
  FROM (`+strings.Join(sources, " UNION ")+`) hit
  JOIN task t ON t.id = hit.id
  JOIN task_search s ON s.rowid = t.id
 WHERE `+live+`
 ORDER BY t.id`, append(append([]any{d.Parent, string(paths)}, args...), d.Exclude, closedSince.Unix())...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []candidate
	for rows.Next() {
		var c candidate
		if err := rows.Scan(&c.id, &c.title, &c.tags, &c.sibling, &c.path); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// weigher turns the number of stored tasks that mention a term into a weight.
type weigher struct {
	ctx   context.Context
	q     Queryer
	tasks float64 // tasks in the store
	known map[string]float64
	err   error
}

// weight is inverse document frequency scaled to 0..1: 1 for a term no stored task
// mentions, one half for a term in a hundred tasks of ten thousand, near 0 for a term in
// all of them. The count comes from the full-text index. On this scale weights add up to
// "as rare as": two terms of weight one half are together as telling as one unseen term.
func (w *weigher) weight(t term) float64 {
	if x, ok := w.known[t.key]; ok {
		return x
	}
	var df float64
	err := w.q.QueryRowContext(w.ctx, `SELECT count(*) FROM task_search WHERE task_search MATCH ?`,
		"{title tags} : ("+matchTerm(t)+")").Scan(&df)
	if err != nil && w.err == nil {
		w.err = err
	}
	x := math.Log(1+w.tasks/(1+df)) / math.Log(1+w.tasks)
	w.known[t.key] = x
	return x
}

// guess is weight without a query: a term not yet looked up counts as rare.
func (w *weigher) guess(t term) float64 {
	if x, ok := w.known[t.key]; ok {
		return x
	}
	return 1
}

// matchTerm is the full-text expression that finds a term: any of the ways the concept
// table writes it, or the word itself. A plain multi-word MATCH would be an AND.
func matchTerm(t term) string {
	fs, ok := forms[t.key]
	if !ok {
		fs = []string{t.text}
	}
	return `"` + strings.Join(fs, `" OR "`) + `"`
}

// searchQuery is the full-text query for the candidates of d: stored tasks whose title or
// tags mention a term of d's title or tags, best match over all the terms first.
//
// A strong candidate shares terms that weigh at least the margin. The commonest terms of
// d, as long as they weigh less than that together, therefore cannot make one alone, and
// a candidate must mention one of the others. That keeps "test" or "add" from pulling
// thousands of rows through the ranking in a large store.
func (w *weigher) searchQuery(d doc, margin float64) string {
	type part struct {
		match  string
		weight float64
	}
	var parts []part
	for key, text := range d.text {
		t := term{key: key, text: text}
		parts = append(parts, part{matchTerm(t), w.weight(t)})
	}
	if len(parts) == 0 {
		return ""
	}
	sort.Slice(parts, func(i, j int) bool {
		if parts[i].weight != parts[j].weight {
			return parts[i].weight < parts[j].weight
		}
		return parts[i].match < parts[j].match
	})
	common, sum := 0, 0.0
	for common < len(parts)-1 && sum+parts[common].weight < margin {
		sum += parts[common].weight
		common++
	}
	var all, needed []string
	for i, p := range parts {
		all = append(all, p.match)
		if i >= common {
			needed = append(needed, p.match)
		}
	}
	for whole := range d.whole {
		if !strings.HasPrefix(whole, "=") {
			needed = append(needed, `"`+whole+`" *`) // "web socket" also finds websocket
		}
	}
	sort.Strings(needed[len(parts)-common:])
	if common == 0 {
		return "{title tags} : (" + strings.Join(needed, " OR ") + ")"
	}
	return "{title tags} : ((" + strings.Join(needed, " OR ") + ") AND (" + strings.Join(all, " OR ") + "))"
}

// Lessons implements Ranker: lessons that share a path or a label with d come first, the
// more the better, then the lessons whose text matches best.
func (lexical) Lessons(ctx context.Context, q Queryer, d Draft, limit int) ([]int64, error) {
	if limit <= 0 {
		return nil, nil
	}
	var parts []string
	for key, text := range newDoc(d.Title, d.Why+" "+strings.Join(d.Keywords, " ")).text {
		parts = append(parts, matchTerm(term{key: key, text: text}))
	}
	sort.Strings(parts)
	query := strings.Join(parts, " OR ")
	if query == "" {
		query = `""` // matches nothing: only paths and labels can find a lesson
	}
	paths, _ := json.Marshal(append([]string{}, d.Paths...))
	labels, _ := json.Marshal(append([]string{}, d.Labels...))
	rows, err := q.QueryContext(ctx, `
WITH hit(id, rank) AS (
  SELECT s.rowid, s.rank
    FROM lesson_search s JOIN note n ON n.id = s.rowid
   WHERE lesson_search MATCH ?1 AND n.kind = 'lesson' AND n.superseded_by IS NULL
   ORDER BY s.rank LIMIT ?4
), tagged(id, tags) AS (
  SELECT g.note_id, count(*)
    FROM note_tag g
   WHERE g.kind = 'path' AND g.value IN (SELECT value FROM json_each(?2))
      OR g.kind = 'label' AND g.value IN (SELECT value FROM json_each(?3))
   GROUP BY g.note_id
)
SELECT n.id
  FROM (SELECT id FROM hit UNION SELECT id FROM tagged) c
  JOIN note n ON n.id = c.id
  LEFT JOIN hit ON hit.id = n.id
  LEFT JOIN tagged ON tagged.id = n.id
 WHERE n.kind = 'lesson' AND n.superseded_by IS NULL
 ORDER BY COALESCE(tagged.tags, 0) DESC, COALESCE(hit.rank, 0), n.id DESC
 LIMIT ?5`, query, string(paths), string(labels), searchLimit, limit)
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
