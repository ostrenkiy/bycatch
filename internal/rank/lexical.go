package rank

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"sort"
	"strings"
	"time"
	"unicode"
)

// Default returns the ranker the binary uses.
func Default() Ranker { return lexical{margin: strongMargin, minTasks: smallStore} }

const (
	// strongMargin decides "likely the same work": the title terms two tasks share must
	// outweigh the title terms only one of them has by this much. A term weighs 1 when no
	// stored task mentions it and less the more of them do, so the margin reads as "one
	// and a bit rare words more in common than apart". On the development fixture every
	// value from 0.75 to 1.25 gives the same result; it stands at the cautious end
	// because a wrong stop costs more than a missed one (TestMarginCrossValidation).
	strongMargin = 1.25

	// smallStore is the least number of tasks a store is weighed as. A term weighs less
	// the larger the share of tasks that mention it, and in a store of a handful every
	// word of a stored task is in a large share of them: the rarest word of a task that
	// is alone in its store weighs 0.58, among two hundred tasks 0.87, so a report that
	// shares two words with it would pass in the one store and be stopped in the other.
	// Counts that small say nothing about which words are common. Weighed as twenty-five
	// tasks, every pair of the development fixture but one is decided alone as it is
	// among any number of unrelated tasks (TestStoreSizeDoesNotDecide,
	// TestPairsInSmallStores). From 34 up the last pair would be too, and one unrelated
	// report of TestOtherWording would be stopped in its store of 24 tasks: a wrong stop
	// costs more than a missed one, so the floor stays below that.
	smallStore = 25

	searchLimit = 30 // candidates taken from the full-text index, best match first
	extraLimit  = 40 // siblings and tasks on the same path considered beside them
	sameLimit   = 10 // tasks with the report's own title considered beside them, oldest first
	resultLimit = 10 // matches returned, unless more than that are strong

	phraseLimit = 8 // leading words of a title that the index is asked for as one phrase
)

// lexical ranks by concept-weighted term overlap.
//
// Text is reduced to terms (text.go): stemmed words, with the synonyms of concepts.go
// mapped to one concept. Two tasks are compared by the terms of their titles. Keywords,
// aliases, labels and paths are further places where a title term may be found; they
// are never held against a task. The why is not compared: it is context, and context
// mentions neighbouring work as readily as the work itself.
//
// Each term has a weight between 0 and 1 that falls with the number of stored tasks
// that mention it (weigher); a store too small for such counts to mean much is weighed
// as a larger one (smallStore). For one title against the other task, shared is the weight
// of its terms the other task mentions and alone the weight of those it does not. A
// candidate is strong when shared - alone reaches the margin for either of the two
// titles: so a terse report matches a long title that contains it, and a long report a
// terse title, while two titles that each say something the other does not need all
// the more in common. Two exceptions keep neighbouring work apart: a scope prefix
// that both titles carry is not counted as common ground (sharedScope), and titles
// that are one sentence with one stretch filled in differently are never strong.
//
// None of this is asked when the two titles say the same (wording): a report that
// repeats a stored title is strong whatever the words weigh, and such a task is looked
// up by its title, not left to the search (sameTitle).
type lexical struct {
	margin   float64
	minTasks float64 // a store of fewer tasks is weighed as one of this many (smallStore)
}

// doc is the normalised form of a task.
type doc struct {
	title []term            // distinct terms of the title, in order
	scope []string          // the first of them, when they stand before a colon: "orders table: ..."
	text  map[string]string // every term of the title and tags -> as written
	alts  map[string]bool   // what else its words may be read as (term.alts)
}

func newDoc(title, tags string) doc {
	d := doc{text: map[string]string{}, alts: map[string]bool{}}
	add := func(t term) bool {
		for _, a := range t.alts {
			if a != "" {
				d.alts[a] = true
			}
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

// has reports whether the task mentions t: by the same term, or by another reading of
// its own words or of t.
func (d doc) has(t term) bool {
	if _, ok := d.text[t.key]; ok || d.alts[t.key] {
		return true
	}
	for _, a := range t.alts {
		if _, ok := d.text[a]; ok {
			return true
		}
	}
	return false
}

// cover is how far the title of one task is found in another.
type cover struct {
	shared, alone float64  // weight of the title terms the other task mentions, and of the rest
	words         []string // the shared terms as written, with the other task's word after "~" where it differs
	gaps          int      // runs of consecutive terms the other task does not mention
	before, after string   // the terms around the last such run
}

// overlap weighs the title terms of a against b, leaving out the first skip terms. The
// terms b lacks are looked up in the store only while the title can still reach floor
// (shared - alone >= floor); past that their weights are guessed, which saves the
// queries for candidates that are out of the running anyway.
func overlap(a, b doc, skip int, w *weigher, floor float64) cover {
	var c cover
	var lacking []term
	inGap := false
	for i, t := range a.title {
		if i < skip {
			continue
		}
		if b.has(t) {
			c.shared += w.weight(t)
			word := t.text
			if other, ok := b.text[t.key]; ok && stem(other) != stem(word) {
				word += "~" + other
			}
			c.words = append(c.words, word)
			if inGap {
				c.after = t.key
			}
			inGap = false
			continue
		}
		lacking = append(lacking, t)
		if !inGap {
			c.gaps++
			c.before, c.after = "", ""
			if i > 0 {
				c.before = a.title[i-1].key
			}
		}
		inGap = true
	}
	for _, t := range lacking {
		if c.shared-c.alone >= floor {
			c.alone += w.weight(t)
		} else {
			c.alone += w.guess(t)
		}
	}
	return c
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
	same          bool     // its title says the same as the report's
	shared, alone float64  // weight of the title terms in common and apart, on the better side
	parallel      bool     // the titles are one sentence with one stretch filled in differently
	words         []string // the terms in common, as written
	path, sibling bool
}

// score is 0 with nothing in common and reaches one half exactly when the candidate is
// strong: when shared - alone reaches the margin and the titles are not parallel. It is 1
// for the same title.
func (e evidence) score(margin float64) float64 {
	if e.same {
		return 1
	}
	if e.shared <= 0 {
		return 0
	}
	s := e.shared / (e.shared + e.alone + margin)
	if e.parallel {
		s /= 2
	}
	return s
}

// Duplicates implements Ranker. A candidate is strong when its score is one half or
// more (evidence.score). Reasons say "same title", or name the shared words as the
// report wrote them, with "~" and the stored task's word where the two differ, and say
// when a candidate is on the same path or under the same parent.
func (r lexical) Duplicates(ctx context.Context, q Queryer, d Draft, closedSince time.Time) ([]Match, error) {
	found, err := r.evidence(ctx, q, d, closedSince)
	if err != nil {
		return nil, err
	}
	out := make([]Match, 0, len(found))
	for _, e := range found {
		m := Match{TaskID: e.id, Score: e.score(r.margin)}
		m.Strong = m.Score >= 0.5
		if e.same {
			m.Reasons = append(m.Reasons, "same title")
		} else if words := e.words; len(words) > 0 {
			if len(words) > 6 {
				words = append(words[:6:6], "…")
			}
			m.Reasons = append(m.Reasons, "shared words: "+strings.Join(words, ", "))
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
	w.tasks = max(w.tasks, r.minTasks)
	same, err := sameTitle(ctx, q, d, closedSince)
	if err != nil {
		return nil, err
	}
	cands, err := candidates(ctx, q, d, w.searchQuery(draft, r.margin), same, closedSince)
	if err != nil || w.err != nil {
		return nil, errors.Join(err, w.err)
	}
	said := wording(d.Title)
	var out []evidence
	for _, c := range cands {
		if said != "" && wording(c.title) == said {
			out = append(out, evidence{id: c.id, same: true, path: c.path, sibling: c.sibling})
			continue
		}
		other := newDoc(c.title, c.tags)
		skip := sharedScope(draft, other)
		// The report's title against the candidate, then the candidate's title against
		// the report: whichever is better covered makes the case, so a terse report can
		// match a long title and the other way round.
		mine := overlap(draft, other, skip, w, math.Inf(-1))
		theirs := overlap(other, draft, skip, w, r.margin)
		e := evidence{id: c.id, shared: mine.shared, alone: mine.alone, words: mine.words, path: c.path, sibling: c.sibling}
		if theirs.shared-theirs.alone > mine.shared-mine.alone {
			e.shared, e.alone = theirs.shared, theirs.alone
		}
		if len(e.words) == 0 {
			e.words = theirs.words
		}
		// "Post a message when a deploy fails" against "Post a message when a trial
		// starts", "... into French" against "... into Spanish": two titles that are
		// equal but for one stretch at the same place are one sentence filled in twice.
		// That is parallel work, however much the sentence shares.
		e.parallel = mine.gaps == 1 && theirs.gaps == 1 && mine.before == theirs.before && mine.after == theirs.after
		if len(e.words) > 0 || c.path || c.sibling {
			out = append(out, e)
		}
	}
	return out, w.err
}

type candidate struct {
	id            int64
	title, tags   string
	sibling, path bool
}

// live is the condition under which a task t is compared with a report at all: open,
// active or closed since closedSince (?2, in unix seconds), and neither d.Exclude (?1)
// nor a task merged into another (its title lives on as an alias of the survivor).
const live = `t.id <> ?1 AND t.dup_of IS NULL AND (t.status IN ('open','active') OR t.closed_at >= ?2)`

// candidates reads the tasks to compare with d: the best full-text matches of query,
// the siblings of d.Parent, the tasks filed with one of d.Paths or with a directory
// above it, and the tasks listed in same; among them only those that are live.
//
// The best matches are those that mention the most telling of the terms asked for, the
// newest first among equals. How long a task's row is does not count, nor how often it
// repeats a term: bm25 is given column weights so large that one mention saturates it,
// and rounding drops what is left of the difference. So a long why or one more alias
// never moves a task down the list.
func candidates(ctx context.Context, q Queryer, d Draft, query string, same []int64, closedSince time.Time) ([]candidate, error) {
	if query == "" {
		query = `""` // matches nothing: siblings, paths and the same title may still find candidates
	}
	listed, _ := json.Marshal(append([]int64{}, same...))
	rows, err := q.QueryContext(ctx, `
SELECT t.id, t.title, COALESCE(s.tags, ''), COALESCE(t.parent_id = ?3, 0),
       EXISTS (SELECT 1 FROM tag g WHERE g.task_id = t.id AND g.kind = 'path'
                  AND g.value IN (SELECT value FROM json_each(?4)))
  FROM (SELECT id FROM (SELECT s.rowid AS id FROM task_search s JOIN task t ON t.id = s.rowid
                         WHERE task_search MATCH ?5 AND `+live+`
                         ORDER BY round(bm25(task_search, 1e30, 0.0, 1e30), 9), s.rowid DESC LIMIT ?6)
        UNION
        SELECT id FROM (SELECT id FROM task WHERE parent_id = ?3 ORDER BY id DESC LIMIT ?7)
        UNION
        SELECT id FROM (SELECT task_id AS id FROM tag
                         WHERE kind = 'path' AND value IN (SELECT value FROM json_each(?4))
                         ORDER BY task_id DESC LIMIT ?7)
        UNION
        SELECT value FROM json_each(?8)) hit
  JOIN task t ON t.id = hit.id
  JOIN task_search s ON s.rowid = t.id
 WHERE `+live+`
 ORDER BY t.id`, d.Exclude, closedSince.Unix(), d.Parent, withParents(d.Paths), query, searchLimit, extraLimit, string(listed))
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

// plainWords are the runs of letters and digits in a title, as written: what is left of
// it when spacing and punctuation are set aside. A combining mark belongs to its letter.
func plainWords(title string) []string {
	return strings.FieldsFunc(title, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r) && !unicode.IsMark(r) && !unicode.Is(unicode.Co, r)
	})
}

// wording is what a title says, whatever its case, spacing and punctuation: its words in
// lower case, in order. Two titles of one wording say the same. Nothing looser counts:
// one more word, another inflection or a synonym makes a paraphrase, and how much a
// paraphrase has in common is for the weights to say. A title without a letter or digit
// says only what it is, so it is taken as written; an empty one says nothing.
func wording(title string) string {
	if ws := plainWords(title); len(ws) > 0 {
		return strings.ToLower(strings.Join(ws, " "))
	}
	return strings.Trim(title, " ")
}

// sameTitle finds the live tasks whose title says the same as d.Title, at most sameLimit
// of them, oldest first.
//
// The search cannot be trusted to bring them: a title made of words that every report
// uses ("Fix it") leaves it nothing to look for, and a title of common words has more
// matches than it reads. So the index is asked for the title's leading words as a phrase
// that begins a title, which every title of the same wording matches along with those
// that merely begin so, and the titles it finds are compared here. A title without a
// word is not in the index at all; the stored titles are read for it instead.
func sameTitle(ctx context.Context, q Queryer, d Draft, closedSince time.Time) ([]int64, error) {
	said := wording(d.Title)
	if said == "" {
		return nil, nil
	}
	var rows *sql.Rows
	var err error
	if ws := plainWords(d.Title); len(ws) > 0 {
		phrase := `title : ^ "` + strings.Join(ws[:min(len(ws), phraseLimit)], " ") + `"`
		rows, err = q.QueryContext(ctx, `
SELECT t.id, t.title
  FROM task_search s JOIN task t ON t.id = s.rowid
 WHERE task_search MATCH ?3 AND `+live+`
 ORDER BY s.rowid`, d.Exclude, closedSince.Unix(), phrase)
	} else {
		rows, err = q.QueryContext(ctx, `
SELECT t.id, t.title FROM task t WHERE trim(t.title) = ?3 AND `+live+` ORDER BY t.id`,
			d.Exclude, closedSince.Unix(), said)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for len(ids) < sameLimit && rows.Next() {
		var id int64
		var title string
		if err := rows.Scan(&id, &title); err != nil {
			return nil, err
		}
		if wording(title) == said {
			ids = append(ids, id)
		}
	}
	return ids, rows.Err()
}

// withParents lists paths and the directories that enclose them, as a JSON array: what
// is filed for a directory shares a path with every file below it.
func withParents(paths []string) string {
	out := []string{}
	for _, p := range paths {
		for p = strings.TrimRight(p, "/"); p != ""; p = p[:max(strings.LastIndex(p, "/"), 0)] {
			out = append(out, p, p+"/")
		}
	}
	b, _ := json.Marshal(out)
	return string(b)
}

// weigher turns the number of stored tasks that mention a term into a weight.
type weigher struct {
	ctx   context.Context
	q     Queryer
	tasks float64            // tasks in the store
	known map[string]float64 // term -> tasks whose title or tags mention it
	err   error
}

// count asks the full-text index how many stored tasks mention t, once per term.
func (w *weigher) count(t term) float64 {
	df, ok := w.known[t.key]
	if !ok {
		err := w.q.QueryRowContext(w.ctx, `SELECT count(*) FROM task_search WHERE task_search MATCH ?`,
			"{title tags} : ("+matchTerm(t)+")").Scan(&df)
		if err != nil && w.err == nil {
			w.err = err
		}
		w.known[t.key] = df
	}
	return df
}

// weight is inverse document frequency scaled to 0..1: 1 for a term no stored task
// mentions, one half for a term in a hundred tasks of ten thousand, near 0 for a term in
// all of them. On this scale weights add up to "as rare as": two terms of weight one half
// are together as telling as one term never seen.
func (w *weigher) weight(t term) float64 {
	return math.Log(1+w.tasks/(1+w.count(t))) / math.Log(1+w.tasks)
}

// guess is weight without a query: a term not looked up yet counts as never seen.
func (w *weigher) guess(t term) float64 {
	if _, ok := w.known[t.key]; ok {
		return w.weight(t)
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
// thousands of rows through the ranking in a large store; a term that fewer tasks mention
// than the search reads anyway is never set aside.
func (w *weigher) searchQuery(d doc, margin float64) string {
	type part struct {
		match string
		count float64
	}
	var parts []part
	for key, text := range d.text {
		t := term{key: key, text: text}
		parts = append(parts, part{matchTerm(t), w.count(t)})
	}
	if len(parts) == 0 {
		return ""
	}
	sort.Slice(parts, func(i, j int) bool {
		if parts[i].count != parts[j].count {
			return parts[i].count > parts[j].count
		}
		return parts[i].match < parts[j].match
	})
	common, sum := 0, 0.0
	for ; common < len(parts)-1 && parts[common].count > searchLimit; common++ {
		if sum += math.Log(1+w.tasks/(1+parts[common].count)) / math.Log(1+w.tasks); sum >= margin {
			break
		}
	}
	var all, needed []string
	for i, p := range parts {
		all = append(all, p.match)
		if i >= common {
			needed = append(needed, p.match)
		}
	}
	for alt := range d.alts {
		if !strings.HasPrefix(alt, "=") {
			needed = append(needed, `"`+alt+`" *`) // "web socket" also finds websocket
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
 LIMIT ?5`, query, withParents(d.Paths), string(labels), searchLimit, limit)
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
