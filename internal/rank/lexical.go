package rank

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"slices"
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

	phraseLimit = 4    // leading words of a title that the index is asked for as one phrase
	quoteLimit  = 80   // characters of an alias quoted in a reason
	tie         = 1e-9 // two sums closer than this are the same weights added in another order
)

// lexical ranks by concept-weighted term overlap.
//
// Text is reduced to terms (text.go): stemmed words, with the synonyms of concepts.go
// mapped to one concept. Two tasks are compared by the terms of their titles. Keywords,
// aliases, labels and paths are further places where a title term may be found; they
// are never held against a task. The why is not compared: it is context, and context
// mentions neighbouring work as readily as the work itself. An alias, the title of a
// report that was folded into a task, is another title of that task: a report is
// compared with the task once by each of its titles and the best score counts
// (readings).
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
// None of this is asked when the report's title says the same as one of the task's
// (wording): a report that repeats a stored title is strong whatever the words weigh,
// and such a task is looked up by its title, not left to the search (sameTitle).
type lexical struct {
	margin   float64
	minTasks float64 // a store of fewer tasks is weighed as one of this many (smallStore)
}

// doc is the normalised form of a task, read by one of its titles: the title it has, or
// an alias.
type doc struct {
	title []term            // distinct terms of the title, in order
	scope []string          // the first of them, when they stand before a colon: "orders table: ..."
	text  map[string]string // every term of the task, from its titles and its tags -> as written
	alts  map[string]bool   // what else its words may be read as (term.alts)
	row   *row              // what the full-text index holds of a stored task; nil for a report
}

// row is a stored task as the full-text index holds it: the stemmed words of its title
// and of its tags (indexStems).
type row struct{ title, tags []string }

// newDoc reads a report: its title, and the tags where a term may be found beside it.
func newDoc(title, tags string) doc {
	d := doc{text: map[string]string{}, alts: map[string]bool{}}
	d.title, d.scope = d.read(title, terms(title))
	for _, t := range terms(tags) {
		d.add(t)
	}
	return d
}

// readings reads a stored task once for each of its titles: first by the title it has,
// then by each alias, the title of a report that was folded into it. Every reading has
// the same text to find a term in (the title, the aliases and the other tags) and its
// own title to be found in a report.
func readings(title, tags string, aliases []string) []doc {
	head, rest := tokenize(title), tokenize(tags)
	d := doc{text: map[string]string{}, alts: map[string]bool{}, row: &row{indexStems(head), indexStems(rest)}}
	d.title, d.scope = d.read(title, termsOf(head))
	for _, t := range termsOf(rest) {
		d.add(t)
	}
	out := []doc{d}
	for _, alias := range aliases {
		r := d
		r.title, r.scope = d.read(alias, terms(alias))
		out = append(out, r)
	}
	return out
}

// add records a term of the task.
func (d doc) add(t term) {
	for _, a := range t.alts {
		if a != "" {
			d.alts[a] = true
		}
	}
	if _, ok := d.text[t.key]; !ok {
		d.text[t.key] = t.text
	}
}

// read records the terms of a title of the task and returns them, each once and in
// order, and its scope: "orders table: add an index" names its scope before the colon.
// More than three words before a colon are a statement ("Scheduler test is flaky:
// ..."), not a scope.
func (d doc) read(title string, ts []term) (distinct []term, scope []string) {
next:
	for _, t := range ts {
		d.add(t)
		for i := range distinct {
			if distinct[i].key == t.key {
				distinct[i].alts = append(distinct[i].alts[:len(distinct[i].alts):len(distinct[i].alts)], t.alts...)
				continue next
			}
		}
		distinct = append(distinct, t)
	}
	if head, _, ok := strings.Cut(title, ": "); ok && len(tokenize(head)) <= 3 {
		for i, t := range terms(head) {
			if i >= len(distinct) || distinct[i].key != t.key {
				break
			}
			scope = append(scope, t.key)
		}
	}
	return distinct, scope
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

// says reports whether the title itself mentions t, as has does for the whole task.
func (d doc) says(t term) bool {
	for _, own := range d.title {
		if own.key == t.key || slices.Contains(own.alts, t.key) || slices.Contains(t.alts, own.key) {
			return true
		}
	}
	return false
}

// finds reports whether the full-text index finds t in the row, in the title or in the
// tags: what matchTerm asks the index, answered for one row.
func (r *row) finds(t term) bool {
	if fs, ok := formStems[t.key]; ok {
		for _, f := range fs {
			if within(r.title, f) || within(r.tags, f) {
				return true
			}
		}
		return false
	}
	if strings.ContainsAny(t.text, ".,") { // a number with its points: several words to the index
		f := indexStems(tokenize(t.text))
		return within(r.title, f) || within(r.tags, f)
	}
	for _, word := range spellings(t.text) {
		if s := stem(word); slices.Contains(r.title, s) || slices.Contains(r.tags, s) {
			return true
		}
	}
	return false
}

// within reports whether the words of phrase stand in text, one after the other.
func within(text, phrase []string) bool {
	for i := 0; i+len(phrase) <= len(text); i++ {
		if len(phrase) > 0 && slices.Equal(text[i:i+len(phrase)], phrase) {
			return true
		}
	}
	return false
}

// cover is how far the title of one task is found in another.
type cover struct {
	shared, alone float64  // weight of the title terms the other task mentions, and of the rest
	said          float64  // weight of those that the other title itself mentions
	words         []string // the shared terms as written, with the other task's word after "~" where it differs
	gaps          int      // runs of consecutive terms the other title does not mention
	before, after string   // the terms around the last such run
	elsewhere     bool     // a term the other title does not mention is found in its tags or under another of its titles
}

// overlap weighs the title terms of a against b, leaving out the first skip terms. One
// of the two is a stored task and the other the report. The terms b lacks are looked up
// in the store only while the title can still reach floor (shared - alone >= floor); past
// that each counts in full, as a term never seen: the title is out of the running then,
// and that saves the queries.
func overlap(a, b doc, skip int, w *weigher, floor float64) cover {
	// A term that the stored task mentions is weighed against that task (against): all
	// of a's when a is the stored one, else those found in b.
	stored := b
	if a.row != nil {
		stored = a
	}
	var c cover
	var lacking []term
	inGap := false
	for i, t := range a.title {
		if i < skip {
			continue
		}
		found, weight := b.has(t), 0.0
		if found {
			weight = w.against(stored, t)
			c.shared += weight
			word := t.text
			if other, ok := b.text[t.key]; ok && stem(other) != stem(word) {
				word += "~" + other
			}
			c.words = append(c.words, word)
		} else {
			lacking = append(lacking, t)
		}
		if b.says(t) {
			c.said += weight
			if inGap {
				c.after = t.key
			}
			inGap = false
			continue
		}
		c.elsewhere = c.elsewhere || found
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
		switch {
		case c.shared-c.alone < floor:
			c.alone++
		case a.row != nil:
			c.alone += w.against(a, t)
		default:
			c.alone += w.weight(t)
		}
	}
	return c
}

// score is 0 with nothing in common and reaches one half exactly when shared - alone
// reaches the margin.
func (c cover) score(margin float64) float64 {
	if c.shared <= 0 {
		return 0
	}
	return c.shared / (c.shared + c.alone + margin)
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

// evidence is what speaks for one candidate being the same work.
type evidence struct {
	id            int64
	score         float64  // 0 to 1; one half or more is a strong match
	lead          float64  // the largest margin at which the match would still be strong
	same          bool     // a title of the task says the same as the report's
	alias         string   // the alias that says the same, or that the report resembles more than the title; else ""
	words         []string // the terms in common, as written
	path, sibling bool
}

// verdict is the outcome of comparing a report with a stored task by one of its titles.
type verdict struct {
	score, lead float64  // as in evidence
	resembles   float64  // how far that title and the report's are found in each other
	words       []string // the terms in common, as written
}

// compare weighs the report against one reading of a stored task.
//
// The reading's title is held against the report, and under the title the task has
// also the report's title against the task: the better covered of the two makes the
// case, so a long report can match a terse title and a terse report a long one. Under an
// alias only the alias counts, as far as it is found in the report. What the report
// finds in the task is counted under the task's own title alone, where the rule about
// parallel titles can speak against it: counted again under every alias, it would get
// past that rule by an alias that has nothing to do with the report.
//
// "Post a message when a deploy fails" against "Post a message when a trial starts",
// "... into French" against "... into Spanish": two titles that are equal but for one
// stretch at the same place are one sentence filled in twice. That is parallel work,
// however much the sentence shares, unless one task mentions the other's filling
// somewhere else (a keyword, a path, another of its titles): then it is about that too.
func (r lexical) compare(draft, other doc, alias bool, w *weigher) verdict {
	skip := sharedScope(draft, other)
	mine := overlap(draft, other, skip, w, math.Inf(-1))
	theirs := overlap(other, draft, skip, w, r.margin)
	v := verdict{score: theirs.score(r.margin), lead: theirs.shared - theirs.alone, words: mine.words}
	v.resembles = v.score
	if mine.shared > 0 {
		v.resembles = max(v.resembles, mine.said/(mine.shared+mine.alone+r.margin))
	}
	if !alias {
		v.score, v.lead = max(v.score, mine.score(r.margin)), max(v.lead, mine.shared-mine.alone)
	}
	if mine.gaps == 1 && theirs.gaps == 1 && mine.before == theirs.before && mine.after == theirs.after &&
		!mine.elsewhere && !theirs.elsewhere {
		v.score, v.lead = v.score/2, math.Inf(-1)
	}
	if len(v.words) == 0 {
		v.words = theirs.words
	}
	return v
}

// Duplicates implements Ranker. A candidate is strong when its score is one half or
// more. Reasons say "same title", or name the shared words as the report wrote them,
// with "~" and the stored task's word where the two differ; they quote the alias when
// it was an alias that matched, and say when a candidate is on the same path or under
// the same parent.
func (r lexical) Duplicates(ctx context.Context, q Queryer, d Draft, closedSince time.Time) ([]Match, error) {
	found, err := r.evidence(ctx, q, d, closedSince)
	if err != nil {
		return nil, err
	}
	out := make([]Match, 0, len(found))
	for _, e := range found {
		m := Match{TaskID: e.id, Score: e.score, Strong: e.score >= 0.5}
		if words := e.words; e.same && e.alias == "" {
			m.Reasons = append(m.Reasons, "same title")
		} else if len(words) > 0 {
			if len(words) > 6 {
				words = append(words[:6:6], "…")
			}
			m.Reasons = append(m.Reasons, "shared words: "+strings.Join(words, ", "))
		}
		if e.alias != "" {
			alias := []rune(e.alias)
			if len(alias) > quoteLimit {
				alias = append(alias[:quoteLimit:quoteLimit], '…')
			}
			m.Reasons = append(m.Reasons, `also reported as "`+string(alias)+`"`)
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
//
// A candidate is compared once for each of its titles, the one it has and its aliases,
// and the best score counts. Giving a task one more alias therefore never lowers its
// score for any report: the comparisons it had are still made, none of them comes out
// worse for the words the alias adds (compare, weigher.against), and the task does not
// fall behind in the search (candidates).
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
		e := evidence{id: c.id, path: c.path, sibling: c.sibling, lead: math.Inf(-1)}
		if alias, ok := c.says(said); ok {
			e.same, e.alias, e.score, e.lead = true, alias, 1, math.Inf(1)
			out = append(out, e)
			continue
		}
		// The alias to name in a reason is the one the report resembles most, when that
		// is more than it resembles the title the task has.
		resembles := 0.0
		for i, other := range readings(c.title, c.tags, c.aliases) {
			v := r.compare(draft, other, i > 0, w)
			e.score, e.lead = max(e.score, v.score), max(e.lead, v.lead)
			if len(e.words) == 0 {
				e.words = v.words
			}
			if i > 0 && v.resembles > resembles+tie {
				e.alias = c.aliases[i-1]
			}
			resembles = max(resembles, v.resembles)
		}
		if len(e.words) > 0 || c.path || c.sibling {
			out = append(out, e)
		}
	}
	return out, w.err
}

// candidate is a stored task to compare with a report.
type candidate struct {
	id            int64
	title, tags   string
	aliases       []string
	sibling, path bool
}

// says reports whether one of the task's titles has the wording said, and which alias
// when it is not the title it has.
func (c candidate) says(said string) (alias string, ok bool) {
	if said == "" {
		return "", false
	}
	if wording(c.title) == said {
		return "", true
	}
	for _, a := range c.aliases {
		if wording(a) == said {
			return a, true
		}
	}
	return "", false
}

// live is the condition under which a task t is compared with a report at all: open,
// active or closed since closedSince (?2, in unix seconds), and neither d.Exclude (?1)
// nor a task merged into another (its title lives on as an alias of the survivor).
const live = `t.id <> ?1 AND t.dup_of IS NULL AND (t.status IN ('open','active') OR t.closed_at >= ?2)`

// candidates reads the tasks to compare with d, each with its aliases: the best
// full-text matches of query, the siblings of d.Parent, the tasks filed with one of
// d.Paths or with a directory above it, and the tasks listed in same; among them only
// those that are live.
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
                  AND g.value IN (SELECT value FROM json_each(?4))),
       a.value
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
  LEFT JOIN tag a ON a.task_id = t.id AND a.kind = 'alias'
 WHERE `+live+`
 ORDER BY t.id, a.value`, d.Exclude, closedSince.Unix(), d.Parent, withParents(d.Paths), query, searchLimit, extraLimit, string(listed))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []candidate
	for rows.Next() {
		var c candidate
		var alias sql.NullString
		if err := rows.Scan(&c.id, &c.title, &c.tags, &c.sibling, &c.path, &alias); err != nil {
			return nil, err
		}
		if n := len(out); n == 0 || out[n-1].id != c.id {
			out = append(out, c)
		}
		if alias.Valid {
			out[len(out)-1].aliases = append(out[len(out)-1].aliases, alias.String)
		}
	}
	return out, rows.Err()
}

// plainWords are the runs of letters and digits in a title, as written: what is left of
// it when spacing and punctuation are set aside. A combining mark belongs to its letter,
// and so does a plus or hash sign that ends a word: C++ and C# are not C.
func plainWords(title string) []string {
	var words []string
	start := -1 // where the word that is being read began
	for i, r := range title {
		in := unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r) || unicode.Is(unicode.Co, r) ||
			start >= 0 && (r == '+' || r == '#')
		switch {
		case in && start < 0:
			start = i
		case !in && start >= 0:
			words, start = append(words, title[start:i]), -1
		}
	}
	if start >= 0 {
		words = append(words, title[start:])
	}
	return words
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

// sameTitle finds the live tasks one of whose titles, the one it has or an alias, says
// the same as d.Title: at most sameLimit of them, oldest first.
//
// The search cannot be trusted to bring them: a title made of words that every report
// uses ("Fix it") leaves it nothing to look for, and a title of common words has more
// matches than it reads. So the index is asked for the title's leading words as a phrase
// in a title or among the tags, which every task with a title of the same wording
// matches along with some that have none, and their titles are compared here. A few
// words are enough for that: every further word is one more list of tasks for the index
// to walk. A title without a word is not in the index at all; the stored titles and
// aliases are read for it instead.
func sameTitle(ctx context.Context, q Queryer, d Draft, closedSince time.Time) ([]int64, error) {
	said := wording(d.Title)
	if said == "" {
		return nil, nil
	}
	var rows *sql.Rows
	var err error
	if ws := plainWords(d.Title); len(ws) > 0 {
		phrase := `"` + strings.Join(ws[:min(len(ws), phraseLimit)], " ") + `"`
		rows, err = q.QueryContext(ctx, `
SELECT t.id, t.title, a.value
  FROM task_search s
  JOIN task t ON t.id = s.rowid
  LEFT JOIN tag a ON a.task_id = t.id AND a.kind = 'alias'
 WHERE task_search MATCH ?3 AND `+live+`
 ORDER BY s.rowid`, d.Exclude, closedSince.Unix(), "{title tags} : "+phrase)
	} else {
		rows, err = q.QueryContext(ctx, `
SELECT t.id, t.title, NULL FROM task t WHERE trim(t.title) = ?3 AND `+live+`
UNION ALL
SELECT t.id, t.title, a.value FROM tag a JOIN task t ON t.id = a.task_id
 WHERE a.kind = 'alias' AND trim(a.value) = ?3 AND `+live+`
 ORDER BY 1`, d.Exclude, closedSince.Unix(), said)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var c candidate
		var alias sql.NullString
		if err := rows.Scan(&c.id, &c.title, &alias); err != nil {
			return nil, err
		}
		if n := len(ids); n > 0 && ids[n-1] == c.id {
			continue
		}
		if alias.Valid {
			c.aliases = []string{alias.String}
		}
		if _, ok := c.says(said); !ok {
			continue
		}
		if len(ids) == sameLimit {
			break
		}
		ids = append(ids, c.id)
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
	tasks float64            // tasks in the store, or smallStore when it holds fewer
	known map[string]float64 // what was asked for (asked) -> tasks whose title or tags mention it
	err   error
}

// asked names what matchTerm looks for when it looks for t: the term, and for a word
// with a British spelling that spelling too. Words of one stem are one question to the
// index, but "organ" and "organization" are not: only the second is also "organisation".
func asked(t term) string {
	if _, concept := forms[t.key]; !concept && strings.Contains(t.text, "i") {
		if ss := spellings(t.text); len(ss) > 1 {
			return t.key + " " + stem(ss[1])
		}
	}
	return t.key
}

// count asks the full-text index how many stored tasks mention t, once for each thing
// to ask for.
func (w *weigher) count(t term) float64 {
	key := asked(t)
	df, ok := w.known[key]
	if !ok {
		err := w.q.QueryRowContext(w.ctx, `SELECT count(*) FROM task_search WHERE task_search MATCH ?`,
			"{title tags} : ("+matchTerm(t)+")").Scan(&df)
		if err != nil && w.err == nil {
			w.err = err
		}
		w.known[key] = df
	}
	return df
}

// weight is inverse document frequency scaled to 0..1: 1 for a term no stored task
// mentions, one half for a term in a hundred tasks of ten thousand, near 0 for a term in
// all of them. On this scale weights add up to "as rare as": two terms of weight one half
// are together as telling as one term never seen.
func (w *weigher) weight(t term) float64 { return w.of(w.count(t)) }

// of is the weight of a term that df tasks mention.
func (w *weigher) of(df float64) float64 {
	return math.Log(1+w.tasks/(1+df)) / math.Log(1+w.tasks)
}

// against is the weight of t in a comparison with the stored task d, which mentions t.
// The task is one of the tasks that mention the term even where the index cannot see
// it in the task's row: "TestParseConfig" holds no word "config" for the index, nor
// "clean it up" the phrase "clean up". It is counted in then. So what a term weighs
// against a task does not depend on how the task's row spells it, and an alias that
// spells it out does not make it any commoner.
func (w *weigher) against(d doc, t term) float64 {
	df := w.count(t)
	if d.row != nil && !d.row.finds(t) {
		df++
	}
	return w.of(df)
}

// matchTerm is the full-text expression that finds a term: any of the ways the concept
// table writes it, or the word itself in either spelling. A plain multi-word MATCH would
// be an AND.
func matchTerm(t term) string {
	fs, ok := forms[t.key]
	if !ok {
		fs = spellings(t.text)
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
		if sum += w.of(parts[common].count); sum >= margin {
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
