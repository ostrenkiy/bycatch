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
	"unicode/utf8"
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
	// tasks, every pair of the development fixture is decided alone as it is among any
	// number of unrelated tasks (TestStoreSizeDoesNotDecide, TestPairsInSmallStores);
	// weighed as it is, seven are not. Any floor from 20 to 1,000 measures the same
	// there, and no floor brings a wrong stop to the replays (TestReplay): what a small
	// store must not stop is kept apart by shape (apart), not by weight.
	smallStore = 25

	searchLimit = 30 // candidates taken from the full-text index, best match first
	extraLimit  = 40 // siblings and tasks on the same path considered beside them
	sameLimit   = 10 // tasks with the report's own title considered beside them, oldest first
	resultLimit = 10 // matches returned, unless more than that are strong
	nameLimit   = 3  // terms that can be a mere name: a title of no more, or what two titles share and each adds to (apart)

	phraseLimit = 4    // leading words of a title that the index is asked for as one phrase
	quoteLimit  = 80   // characters of an alias quoted in a reason
	tie         = 1e-9 // two sums closer than this are the same weights added in another order
)

// lexical ranks by concept-weighted term overlap.
//
// Text is reduced to terms (text.go): stemmed words, with the synonyms of concepts.go
// mapped to one concept. Two tasks are compared by the terms of their titles. A keyword
// is a further place where a title term may be found; it is never held against a task.
// The why is not compared: it is context, and context mentions neighbouring work as
// readily as the work itself. Labels and paths are not compared either: a label routes
// and a path locates, and work in the same place is not the same work. An alias, the
// title of a report that was folded into a task, is another title of that task: a
// report is compared with the task once by each of its titles, each on its own, and the
// best score counts (readings).
//
// Each term has a weight between 0 and 1 that falls with the number of stored tasks
// that mention it (weigher); a store too small for such counts to mean much is weighed
// as a larger one (smallStore). For one title against the other task, shared is the weight
// of its terms the other task mentions and alone the weight of those it does not. A
// candidate is strong when shared - alone reaches the margin for either of the two
// titles: so a terse report matches a long title that restates it, and a long report a
// terse title, while two titles that each say something the other does not need all
// the more in common.
//
// How much two titles share does not settle it alone, because other work on the same
// thing shares its words too. Some shapes are never strong, whatever they weigh (apart):
// a title of up to three terms that is found whole in another that says more, titles
// that have nothing in common but one name, titles that say different things at the
// same place, titles that each name a number the other does not, and a title that says
// to stop or undo something where the other does not. A scope prefix that both titles
// carry is not counted as common ground either (sharedScope).
//
// None of this is asked when the report's title says the same as one of the task's
// (wording): a report that repeats a stored title is strong whatever the words weigh,
// and such a task is looked up by its title, not left to the search (sameTitle).
type lexical struct {
	margin   float64
	minTasks float64 // a store of fewer tasks is weighed as one of this many (smallStore)
	without  rule    // rules left out, for measuring what each of them costs (TestRuleCosts)
}

// rule is one of the things that can be held against a match (apart). The ranker
// applies them all.
type rule uint8

const (
	wholeTitle rule = 1 << iota // a title of at most three terms that is found whole in another that says more
	oneName                     // titles that share one name and each add to it
	manyGaps                    // titles that differ at one place, when one of them has other stretches of its own besides
	markWords                   // dropped words that still mark their place (marked)
	numbering                   // titles that each name a number the other does not
	undoing                     // a title that says to stop or undo something where the other does not
)

// doc is the normalised form of a task, read by one of its titles: the title it has, or
// an alias.
type doc struct {
	title []term            // distinct terms of the title, in order
	line  []term            // the same with the marks of the title among them (marked), each mark once
	scope []string          // the first of the terms, when they stand before a colon: "orders table: ..."
	text  map[string]string // every term of the title and of the keywords -> as written
	alts  map[string]bool   // what else those words may be read as (term.alts)
	row   *row              // what the full-text index holds of a stored task; nil for a report
}

// row is a stored task as the full-text index holds it: the stemmed words of its title
// and of its tags (indexStems).
type row struct{ title, tags []string }

// newDoc reads a report: its title, and the keywords where a term may be found beside it.
func newDoc(title string, keywords ...string) doc {
	return read(title, tokenize(title), keyTerms(keywords))
}

// keyTerms are the terms of a task's keywords. Each keyword is read on its own: the last
// word of one and the first of the next are no phrase. No more of them are read than of
// a title (tokenLimit).
func keyTerms(keywords []string) []term {
	var out []term
	for _, k := range keywords {
		if len(out) >= tokenLimit {
			break
		}
		out = append(out, terms(k)...)
	}
	return out[:min(len(out), tokenLimit)]
}

// read reads a task by one title, whose words are toks, with the terms of its keywords
// beside it.
func read(title string, toks []token, beside []term) doc {
	d := doc{text: map[string]string{}, alts: map[string]bool{}}
next:
	for _, t := range termsOf(toks[:min(len(toks), tokenLimit)]) {
		for i := range d.line {
			if d.line[i].key == t.key && d.line[i].mark == t.mark {
				d.line[i].alts = append(d.line[i].alts[:len(d.line[i].alts):len(d.line[i].alts)], t.alts...)
				continue next
			}
		}
		d.line = append(d.line, t)
	}
	for _, t := range d.line {
		if !t.mark {
			d.add(t)
			d.title = append(d.title, t)
		}
	}
	for _, t := range beside {
		d.add(t)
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

// readings reads a stored task once for each of its titles: first by the title it has,
// then by each alias, the title of a report that was folded into it. A reading is that
// title and the task's keywords and nothing of the other titles: what a report shares
// with a task it shares with one of its titles, and words picked from two of them do
// not make a match that neither makes. So one more alias is one more reading and leaves
// the others as they were. tags is the task's tags as the index holds them.
func readings(title, tags string, keywords, aliases []string) []doc {
	head, beside := tokenize(title), keyTerms(keywords)
	index := &row{indexStems(head), indexStems(tokenize(tags))}
	out := make([]doc, 0, 1+len(aliases))
	for i, t := range append([]string{title}, aliases...) {
		toks := head
		if i > 0 {
			toks = tokenize(t)
		}
		d := read(t, toks, beside)
		d.row = index
		out = append(out, d)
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

// says reports whether the title itself mentions t, as has does for the whole task,
// and where: the place of the term that mentions it among the title's terms, or -1.
// A mark is mentioned by the same mark.
func (d doc) says(t term) (place int, ok bool) {
	if t.mark {
		for _, own := range d.line {
			if own.mark && own.key == t.key {
				return -1, true
			}
		}
		return -1, false
	}
	for i, own := range d.title {
		if own.key == t.key || slices.Contains(own.alts, t.key) || slices.Contains(t.alts, own.key) {
			return i, true
		}
	}
	return -1, false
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
	words         []string // the shared terms as written, with the other task's word after "~" where it differs
	gaps          []gap    // the stretches of the title that the other title does not mention
	said          [][2]int // the terms the other title does mention: their places in this title and in that one
	more          bool     // the title has a term that the other title does not mention
	elsewhere     bool     // and such a term is found in the other task's keywords
	adds          int      // the place of the term that follows the title's addMark; -1 when it has no such mark
}

// gap is a run of consecutive terms and marks of a title that the other title does not
// mention.
type gap struct {
	before, after string // what stands around it in the title; "" where the title begins or ends
	elsewhere     bool   // one of its terms is found in the other task's keywords
	number        bool   // one of its terms or marks is a number
	undoes        bool   // one of its terms says to stop or undo something (undoes)
}

// overlap weighs the title terms of a against b, leaving out the first skip terms. One
// of the two is a stored task and the other the report. The terms b lacks are looked up
// in the store only while the title can still reach floor (shared - alone >= floor); past
// that each counts in full, as a term never seen: the title is out of the running then,
// and that saves the queries.
func (r lexical) overlap(a, b doc, skip int, w *weigher, floor float64) cover {
	// A term that the stored task mentions is weighed against that task (against): all
	// of a's when a is the stored one, else those found in b.
	stored := b
	if a.row != nil {
		stored = a
	}
	c := cover{adds: -1}
	var lacking []term
	inGap, place, last := false, -1, ""
	for _, t := range a.line {
		if t.mark && r.without&markWords != 0 {
			continue
		}
		if !t.mark {
			place++
		} else if t.key == addMark {
			c.adds = place + 1
		}
		if place < skip-1 || place == skip-1 && !t.mark {
			last = t.key
			continue
		}
		at, said := b.says(t)
		if t.mark && said {
			continue // a mark that both titles carry tells nothing apart, wherever it stands
		}
		found := false
		if !t.mark {
			if found = b.has(t); found {
				c.shared += w.against(stored, t)
				word := t.text
				if other, ok := b.text[t.key]; ok && stem(other) != stem(word) {
					word += "~" + other
				}
				c.words = append(c.words, word)
			} else {
				lacking = append(lacking, t)
			}
		}
		if said {
			c.said = append(c.said, [2]int{place, at})
			if inGap {
				c.gaps[len(c.gaps)-1].after = t.key
			}
			inGap, last = false, t.key
			continue
		}
		if !inGap {
			c.gaps = append(c.gaps, gap{before: last})
		}
		g := &c.gaps[len(c.gaps)-1]
		g.elsewhere = g.elsewhere || found
		g.number = g.number || numeral(t.key)
		g.undoes = g.undoes || undoes[t.key]
		c.more = c.more || !t.mark
		c.elsewhere = c.elsewhere || found
		inGap, last = true, t.key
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

// numeral reports whether a term or mark is a number as a title writes one: 2, 4.17, 50k,
// v2. A name with a digit in it (s3, ipv6, utf8) is a word like any other.
func numeral(key string) bool {
	key = strings.TrimPrefix(key, "v")
	return key != "" && key[0] >= '0' && key[0] <= '9'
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

// apart reports whether two titles, each covered by the other, are other work on the
// same thing however much they share. The words of a feature are in the title of every
// task about it, so shared weight alone would stop its tests, its documentation and the
// next bug in it. Five shapes say "same thing, other work":
//
// One short title whole in the other. Every term of one title is in the other, in
// whatever order, the other says more, and the shorter title has at most three terms
// (nameLimit): "Search results page" against "Search results page is slow", "Profile
// photo upload" against "Uploading a profile photo fails on slow networks", "Add login
// page" against "Add tests for the login page". Up to three terms are the name of a
// thing, and the longer title is work on it: a bug, a follow-up, a part. It may as well
// be the same work said with one more detail ("Login test fails randomly", "... on CI
// after the runner upgrade"); the words cannot tell the two, and such a restatement is
// given up. A longer title that is found whole in another is left to the weights: four
// terms and more are a statement, and a report that repeats it and adds to it is
// stopped. A stop on a follow-up costs its filer one more command; a duplicate that is
// missed stays. What one title adds in words that are dropped ("Fix", "the", "is
// broken") is no more: titles of the same terms are left to the weights whatever their
// length.
//
// One name and nothing else, when each title says something the other does not. All
// that they share is terms that stand together and in the same order in both, as the
// name of a thing does. Then they are other work on the thing
//
//   - when the name is at most three terms (nameLimit): "Add tests for config file
//     loading" against "Config file loading ignores environment variables";
//   - when the titles differ about adding, whatever the length of the name: one says to
//     add the thing and the other does not, or both say to add and it is not the same
//     they add.
//
// A title that restates another in its own words moves them around, and four terms in a
// row are more than most names: those are left to the weights.
//
// Different things at the same place. "Post a message when a deploy fails" against
// "Post a message when a trial starts", "Enable tracing" against "Disable tracing",
// "shard A" against "shard B": each title has a stretch the other does not mention, and
// the two stretches stand between the same neighbours. That is one sentence filled in
// twice, whatever else one of the titles goes on to say ("Rotate the staging password",
// "Rotate the production password before the audit"). A paraphrase that keeps the
// sentence and puts a word the concept table does not know in the same place looks the
// same and is given up with it: "should support TOML files" against "rejects YAML
// files" cannot be told from "accepts" against "trims whitespace from".
//
// Different numbers. "Upgrade from 4.2 to 5.0" against "Upgrade from 5.0 to 5.1",
// "phase 1" against "phase 2": each title names a number the other does not, wherever it
// stands. A number is a version, a part or a case, and another number is another one.
//
// Undoing. One title says to stop, undo or restore something (undoes) and the other
// does not say so, wherever the word stands: "Stop caching sessions in Redis for
// guests" against "Cache sessions in Redis with a short TTL for guests", "Stop caching
// user sessions in Redis" against "Cache user sessions in Redis". Where it stands at
// the place of its counterpart the titles differ at one place already ("Start" and
// "Stop", "Add" and "Remove", "Enable" and "Disable").
//
// A stretch does not count when the other task mentions one of its terms in a keyword:
// then that task is about it too.
func (r lexical) apart(mine, theirs cover) bool {
	only := len(mine.gaps) == 1 && len(theirs.gaps) == 1
	for _, g := range mine.gaps {
		for _, h := range theirs.gaps {
			switch {
			case g.elsewhere || h.elsewhere:
			case g.before == h.before && g.after == h.after && (only || r.without&manyGaps == 0),
				g.number && h.number && r.without&numbering == 0:
				return true
			}
		}
	}
	for _, g := range slices.Concat(mine.gaps, theirs.gaps) {
		if g.undoes && !g.elsewhere && r.without&undoing == 0 {
			return true
		}
	}
	if mine.elsewhere || theirs.elsewhere || !mine.more && !theirs.more {
		return false
	}
	n := len(mine.said)
	if mine.more != theirs.more && r.without&wholeTitle == 0 {
		whole := mine // the title that is found whole in the other
		if mine.more {
			whole = theirs
		}
		if len(whole.said) <= nameLimit {
			return true
		}
	}
	if r.without&oneName != 0 || n < 2 {
		return false
	}
	for i := 1; i < n; i++ {
		if mine.said[i][0] != mine.said[i-1][0]+1 || mine.said[i][1] != mine.said[i-1][1]+1 {
			return false
		}
	}
	// The titles agree about adding when neither says to add, or both do and the term
	// that follows is the same in both.
	agree := mine.adds < 0 && theirs.adds < 0 || slices.Contains(mine.said, [2]int{mine.adds, theirs.adds})
	return !agree || n <= nameLimit && len(theirs.said) <= nameLimit
}

// evidence is what speaks for one candidate being the same work.
type evidence struct {
	id            int64
	score         float64  // 0 to 1; one half or more is a strong match
	lead          float64  // the largest margin at which the match would still be strong
	same          bool     // a title of the task says the same as the report's
	alias         string   // the alias that says the same, or that matches the report better than the title; else ""
	words         []string // the terms in common, as written
	path, sibling bool
}

// verdict is the outcome of comparing a report with a stored task by one of its titles.
type verdict struct {
	score, lead float64  // as in evidence
	words       []string // the terms in common, as written
}

// compare weighs the report against one reading of a stored task: the reading's title
// against the report and the report's title against the reading. The better covered of
// the two makes the case, so a long report can match a terse title and a terse report a
// long one, unless the two titles are other work on the same thing (apart).
func (r lexical) compare(draft, other doc, w *weigher) verdict {
	skip := sharedScope(draft, other)
	mine := r.overlap(draft, other, skip, w, math.Inf(-1))
	theirs := r.overlap(other, draft, skip, w, r.margin)
	v := verdict{score: max(mine.score(r.margin), theirs.score(r.margin)), words: mine.words}
	v.lead = max(mine.shared-mine.alone, theirs.shared-theirs.alone)
	if r.apart(mine, theirs) {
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
// score for any report: the comparisons it had are still made as they were (readings),
// no term weighs less against the task for the words the alias adds (weigher.against),
// and the task does not fall behind in the search (candidates).
func (r lexical) evidence(ctx context.Context, q Queryer, d Draft, closedSince time.Time) ([]evidence, error) {
	draft := newDoc(d.Title, d.Keywords...)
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
		// The words to show are those of the title that matched best, and that title is
		// quoted when it is an alias.
		best := -1.0
		for i, other := range readings(c.title, c.tags, c.keywords, c.aliases) {
			v := r.compare(draft, other, w)
			if v.score > best+tie {
				best, e.words, e.alias = v.score, v.words, ""
				if i > 0 {
					e.alias = c.aliases[i-1]
				}
			}
			e.score, e.lead = max(e.score, v.score), max(e.lead, v.lead)
		}
		if len(e.words) > 0 || c.path || c.sibling {
			out = append(out, e)
		}
	}
	return out, w.err
}

// candidate is a stored task to compare with a report.
type candidate struct {
	id                int64
	title, tags       string   // tags as the full-text index holds them
	keywords, aliases []string // aliases: its own, and the titles and aliases of tasks merged into it
	sibling, path     bool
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

// Every statement of the ranker is written so that its plan does not depend on what the
// planner believes about table sizes (sqlite_stat1). Statistics gathered when a store
// held one task say that reading the whole task table costs less than looking a row up,
// and a planner that believes them reads it once for every full-text match, or runs
// the full-text match once for every task. So:
//
//   - a task is never joined. It is looked up by its id in a scalar subquery, which is
//     planned on its own and always as a lookup, or read through an index named with
//     INDEXED BY;
//   - a full-text table is the only table of its SELECT, or the first of a CROSS JOIN,
//     which fixes the order;
//   - tags are read through an index named with INDEXED BY: tag_value by kind and value,
//     the primary key (sqlite_autoindex_tag_1) by task.
//
// TestPlansDoNotDependOnStatistics holds every statement to that.

// inWindow is the condition under which a task t is in the window of the duplicate
// check: open, active or closed since closedSince (?2, in unix seconds).
const inWindow = `(t.status IN ('open','active') OR t.closed_at >= ?2)`

// live is the condition that the task with the given id is in the window, is not
// d.Exclude (?1) and was not merged into another task: a merged task is no candidate,
// and its titles live on as titles of the task it was merged into (candidates).
func live(id string) string {
	return id + ` <> ?1 AND (SELECT ` + inWindow + ` AND t.dup_of IS NULL FROM task t WHERE t.id = ` + id + `)`
}

// liveOrMerged is live for a task that may also stand for the task it was merged into,
// however long ago.
func liveOrMerged(id string) string {
	return id + ` <> ?1 AND (SELECT t.dup_of IS NOT NULL OR ` + inWindow + ` FROM task t WHERE t.id = ` + id + `)`
}

// mergeDepth is how many merges are followed from a task to the one it ended up in.
const mergeDepth = 8

// candidates reads the tasks to compare with d, each with its keywords and aliases: the
// best full-text matches of query, the siblings of d.Parent, the tasks that share a
// path with d, and the tasks listed in same; among them only those that are live.
//
// The best matches are those that mention the most telling of the terms asked for, the
// newest first among equals. How long a task's row is does not count, nor how often it
// repeats a term: bm25 is given column weights so large that one mention saturates it,
// and rounding drops what is left of the difference. So a long why or one more alias
// never moves a task down the list.
//
// A match that was merged into another task stands for that task: the merge gave the
// survivor an alias with the merged task's title and nothing else (DESIGN, rule 7), so
// the reports folded into the merged task earlier would be forgotten. Its title and its
// aliases are read as aliases of the task it ended up in.
//
// Two tasks share a path when one is filed for the other's path, for a directory above
// it or for something below it. Siblings and path-sharers are taken newest first among
// the live ones, so tasks closed long ago do not crowd them out.
func candidates(ctx context.Context, q Queryer, d Draft, query string, same []int64, closedSince time.Time) ([]candidate, error) {
	if query == "" {
		query = `""` // matches nothing: siblings, paths and the same title may still find candidates
	}
	listed, _ := json.Marshal(append([]int64{}, same...))
	at, below := sharedPaths(d.Paths)
	rows, err := q.QueryContext(ctx, candidatesQuery,
		d.Exclude, closedSince.Unix(), d.Parent, at, query, searchLimit, extraLimit, string(listed), below, mergeDepth)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []candidate
	for rows.Next() {
		var id int64
		var title, tags, kind, value sql.NullString
		var sibling, path sql.NullBool
		if err := rows.Scan(&id, &title, &tags, &sibling, &path, &kind, &value); err != nil {
			return nil, err
		}
		if !kind.Valid { // the task itself, before its tags
			out = append(out, candidate{id: id, title: title.String, tags: tags.String, sibling: sibling.Bool, path: path.Bool})
			continue
		}
		if len(out) == 0 || out[len(out)-1].id != id || !value.Valid {
			continue // a tag of a task that is not live
		}
		// The tags of a task come in order, so one that is listed twice is listed twice
		// in a row.
		list := &out[len(out)-1].aliases
		if kind.String == "keyword" {
			list = &out[len(out)-1].keywords
		}
		if n := len(*list); n == 0 || (*list)[n-1] != value.String {
			*list = append(*list, value.String)
		}
	}
	return out, rows.Err()
}

// candidatesQuery reads the candidates (candidates): one row for each live task, then
// one for each of its keywords and aliases, in that order. Its parameters are the task
// to leave out (?1), the start of the window (?2), the parent (?3), the paths at and
// above the report's (?4), the full-text query (?5) and how many of its matches to read
// (?6), how many siblings and path-sharers (?7), the listed tasks (?8), the prefixes of
// what lies below the report's paths (?9) and how many merges to follow (?10).
var candidatesQuery = `
WITH RECURSIVE
found(id) AS (
  SELECT id FROM (SELECT s.rowid AS id FROM task_search s
                   WHERE task_search MATCH ?5 AND ` + liveOrMerged(`s.rowid`) + `
                   ORDER BY round(bm25(task_search, 1e30, 0.0, 1e30), 9), s.rowid DESC LIMIT ?6)
  UNION
  SELECT id FROM (SELECT t.id AS id FROM task t INDEXED BY task_parent
                   WHERE t.parent_id = ?3 AND t.id <> ?1 AND ` + inWindow + ` AND t.dup_of IS NULL
                   ORDER BY t.id DESC LIMIT ?7)
  UNION
  SELECT id FROM (SELECT g.task_id AS id FROM tag g INDEXED BY tag_value
                   WHERE g.kind = 'path' AND g.value IN (SELECT value FROM json_each(?4)) AND ` + live(`g.task_id`) + `
                   ORDER BY g.task_id DESC LIMIT ?7)
  UNION
  SELECT id FROM (SELECT g.task_id AS id FROM json_each(?9) j
                   CROSS JOIN tag g INDEXED BY tag_value
                      ON g.kind = 'path' AND g.value > j.value AND g.value < substr(j.value, 1, length(j.value) - 1) || '0'
                   WHERE ` + live(`g.task_id`) + `
                   ORDER BY g.task_id DESC LIMIT ?7)
  UNION
  SELECT value FROM json_each(?8)
),
walk(src, id, depth) AS MATERIALIZED (
  SELECT id, id, 0 FROM found
  UNION ALL
  SELECT w.src, (SELECT t.dup_of FROM task t WHERE t.id = w.id), w.depth + 1 FROM walk w
   WHERE w.depth < ?10 AND (SELECT t.dup_of FROM task t WHERE t.id = w.id) IS NOT NULL
)
SELECT hit.id, (SELECT t.title FROM task t WHERE t.id = hit.id), COALESCE(s.tags, ''),
       COALESCE((SELECT t.parent_id = ?3 FROM task t WHERE t.id = hit.id), 0),
       EXISTS (SELECT 1 FROM tag g INDEXED BY sqlite_autoindex_tag_1
                WHERE g.task_id = hit.id AND g.kind = 'path'
                  AND (g.value IN (SELECT value FROM json_each(?4))
                       OR EXISTS (SELECT 1 FROM json_each(?9) j WHERE g.value > j.value AND g.value < substr(j.value, 1, length(j.value) - 1) || '0'))),
       NULL, NULL
  FROM (SELECT DISTINCT id FROM walk) hit
 CROSS JOIN task_search s ON s.rowid = hit.id
 WHERE ` + live(`hit.id`) + `
UNION ALL
SELECT w.id, NULL, NULL, NULL, NULL, 'alias', g.value
  FROM walk w CROSS JOIN tag g INDEXED BY sqlite_autoindex_tag_1 ON g.task_id = w.src AND g.kind = 'alias'
UNION ALL
SELECT w.id, NULL, NULL, NULL, NULL, 'keyword', g.value
  FROM walk w CROSS JOIN tag g INDEXED BY sqlite_autoindex_tag_1 ON g.task_id = w.id AND g.kind = 'keyword'
 WHERE w.src = w.id
UNION ALL
SELECT w.id, NULL, NULL, NULL, NULL, 'alias', (SELECT m.title FROM task m WHERE m.id = w.src)
  FROM walk w WHERE w.src <> w.id
ORDER BY 1, 6, 7`

// plainWords are the words of a title as written: its runs of letters and digits, which
// is what is left of it when spacing and punctuation are set aside. A combining mark
// belongs to its letter. Some signs belong to the word they touch and are kept with
// it: a plus or hash that ends a word (C++ and C# are not C), a plus, minus or
// exclamation mark that begins one (-1 is not 1, and !ok is not ok), and the comparison
// signs (a != b is not a == b). A byte that is no valid text is read as a letter, as
// the full-text index reads it.
func plainWords(title string) []string {
	var words []string
	start := -1 // where the word that is being read began
	for i, r := range title {
		in := wordRune(r) || strings.ContainsRune("<>=", r) || start >= 0 && (r == '+' || r == '#')
		if !in && start < 0 && strings.ContainsRune("+-!", r) {
			// A sign begins a word when a word follows it at once and none stands before it.
			next, _ := utf8.DecodeRuneInString(title[i+1:])
			before, _ := utf8.DecodeLastRuneInString(title[:i])
			in = (wordRune(next) && i+1 < len(title) || r == '!' && next == '=') && (i == 0 || !wordRune(before) && before != r)
		}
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

// wordRune reports whether r is part of a word.
func wordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r) || unicode.Is(unicode.Co, r) || r == utf8.RuneError
}

// worded reports whether a title has a word at all: a letter or a digit that the
// full-text index can find it by.
func worded(title string) bool {
	return strings.IndexFunc(title, func(r rune) bool { return r != utf8.RuneError && wordRune(r) }) >= 0
}

// wording is what a title says, whatever its case, spacing and punctuation: its words in
// lower case, in order, each letter without its accents and in its usual width (fold).
// Two titles of one wording say the same. Nothing looser counts: one more word, another
// inflection or a synonym makes a paraphrase, and how much a paraphrase has in common is
// for the weights to say. A title without a letter or digit says only what it is, so it
// is taken as written; an empty one says nothing.
func wording(title string) string {
	if !worded(title) {
		return strings.Trim(title, " ")
	}
	said := strings.Join(plainWords(fold(title)), " ")
	if utf8.ValidString(said) {
		return strings.ToLower(said)
	}
	var b strings.Builder // lower case, with the bytes that are no text left as they are
	for i := 0; i < len(said); {
		r, size := utf8.DecodeRuneInString(said[i:])
		if r == utf8.RuneError && size == 1 {
			b.WriteByte(said[i])
		} else {
			b.WriteRune(unicode.ToLower(r))
		}
		i += size
	}
	return b.String()
}

// sameTitle finds the tasks one of whose titles, the one it has or an alias, says the
// same as d.Title: at most sameLimit of them, oldest first. A task that was merged into
// another counts for the task it ended up in. Whether a task found here is live is left
// to candidates.
//
// The search cannot be trusted to bring them: a title made of words that every report
// uses ("Fix it") leaves it nothing to look for, and a title of common words has more
// matches than it reads. So the index is asked for the title's leading words as a phrase
// in a title or among the tags, which every task with a title of the same wording
// matches along with some that have none, and their titles are compared here. A few
// words are enough for that: every further word is one more list of tasks for the index
// to walk. A title without a word is not in the index at all; the titles of the tasks in
// the window and the aliases are read for it instead (sameUnwordedQuery).
func sameTitle(ctx context.Context, q Queryer, d Draft, closedSince time.Time) ([]int64, error) {
	said := wording(d.Title)
	if said == "" {
		return nil, nil
	}
	var rows *sql.Rows
	var err error
	if worded(d.Title) {
		rows, err = q.QueryContext(ctx, sameWordedQuery, d.Exclude, closedSince.Unix(), "{title tags} : ("+titlePhrases(d.Title)+")")
	} else {
		rows, err = q.QueryContext(ctx, sameUnwordedQuery, d.Exclude, closedSince.Unix(), said)
	}
	if err != nil {
		return nil, err
	}
	var ids, merged []int64
	for rows.Next() {
		var c candidate
		var alias sql.NullString
		var gone bool
		if err := rows.Scan(&c.id, &c.title, &alias, &gone); err != nil {
			rows.Close()
			return nil, err
		}
		if slices.Contains(ids, c.id) || slices.Contains(merged, c.id) {
			continue
		}
		if alias.Valid {
			c.aliases = []string{alias.String}
		}
		if _, ok := c.says(said); !ok {
			continue
		}
		if len(ids)+len(merged) == sameLimit {
			break
		}
		if gone {
			merged = append(merged, c.id)
		} else {
			ids = append(ids, c.id)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// candidates follows a listed task to the one it was merged into.
	return append(ids, merged...), nil
}

// sameWordedQuery reads the tasks that the index finds for the leading words of a title
// (?3), each with its title, once for each of its aliases, and whether it was merged
// into another task.
var sameWordedQuery = `
SELECT s.rowid, (SELECT t.title FROM task t WHERE t.id = s.rowid), a.value,
       (SELECT t.dup_of IS NOT NULL FROM task t WHERE t.id = s.rowid)
  FROM task_search s
  LEFT JOIN tag a INDEXED BY sqlite_autoindex_tag_1 ON a.task_id = s.rowid AND a.kind = 'alias'
 WHERE task_search MATCH ?3 AND ` + liveOrMerged(`s.rowid`) + `
 ORDER BY s.rowid`

// sameUnwordedQuery reads the same for a title without a word (?3), which no index
// holds: the tasks in the window that have it as their title, and the tasks that have
// it as an alias. The tasks of the window are read through the indexes on status and on
// closing time, so what is read grows with the open tasks and not with the store. A
// task that was merged away before the window is not read by its title; it need not be,
// because the merge left its title as an alias on the task it was merged into.
var sameUnwordedQuery = `
SELECT t.id, t.title, NULL, t.dup_of IS NOT NULL FROM task t INDEXED BY task_status
 WHERE t.status IN ('open','active') AND trim(t.title) = ?3 AND t.id <> ?1
UNION ALL
SELECT t.id, t.title, NULL, t.dup_of IS NOT NULL FROM task t INDEXED BY task_closed
 WHERE t.closed_at >= ?2 AND trim(t.title) = ?3 AND t.id <> ?1
UNION ALL
SELECT a.task_id, (SELECT t.title FROM task t WHERE t.id = a.task_id), a.value,
       (SELECT t.dup_of IS NOT NULL FROM task t WHERE t.id = a.task_id)
  FROM tag a INDEXED BY tag_value
 WHERE a.kind = 'alias' AND trim(a.value) = ?3 AND ` + liveOrMerged(`a.task_id`) + `
 ORDER BY 1`

// titlePhrases is the full-text expression for the leading words of a title as one
// phrase: as written, and folded where that is something else, because the index knows
// accents but not letter widths.
func titlePhrases(title string) string {
	phrase := func(s string) string {
		var ws []string // the first words that the index holds: a sign alone is none
		for _, w := range plainWords(s) {
			if len(ws) < phraseLimit && worded(w) {
				ws = append(ws, w)
			}
		}
		return `"` + strings.Join(ws, " ") + `"`
	}
	as, folded := phrase(title), phrase(fold(title))
	if as == folded {
		return as
	}
	return as + " OR " + folded
}

// pathDepth is how many directories above a path are looked at, and pathLimit how many
// paths of one report.
const (
	pathDepth = 24
	pathLimit = 16
)

// sharedPaths lists what a stored path must be to be shared with one of paths, as two
// JSON arrays: at holds each path and the directories that enclose it, with and without
// a closing slash (what is filed for a directory shares a path with every file below
// it), and below holds each path with a closing slash, the prefix of everything filed
// below it.
func sharedPaths(paths []string) (at, below string) {
	exact, prefixes := []string{}, []string{}
	for _, p := range paths[:min(len(paths), pathLimit)] {
		p = strings.TrimRight(p, "/")
		if p != "" {
			prefixes = append(prefixes, p+"/")
		}
		for n := 0; p != "" && n <= pathDepth; n++ {
			exact = append(exact, p, p+"/")
			p = p[:max(strings.LastIndex(p, "/"), 0)]
		}
	}
	a, _ := json.Marshal(exact)
	b, _ := json.Marshal(prefixes)
	return string(a), string(b)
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
// more the better and among equals the one filed nearest to a path of d (for the file
// itself before its directory), then the lessons whose text matches best.
func (lexical) Lessons(ctx context.Context, q Queryer, d Draft, limit int) ([]int64, error) {
	if limit <= 0 {
		return nil, nil
	}
	var parts []string
	seen := map[string]bool{}
	for _, text := range append([]string{d.Title, d.Why}, d.Keywords...) {
		for _, t := range terms(text) {
			if !seen[t.key] {
				seen[t.key] = true
				parts = append(parts, matchTerm(t))
			}
		}
	}
	sort.Strings(parts)
	query := strings.Join(parts, " OR ")
	if query == "" {
		query = `""` // matches nothing: only paths and labels can find a lesson
	}
	labels, _ := json.Marshal(append([]string{}, d.Labels...))
	at, _ := sharedPaths(d.Paths)
	rows, err := q.QueryContext(ctx, lessonsQuery, query, at, string(labels), searchLimit, limit)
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

// lessonsQuery reads the lessons for Lessons: the best full-text matches of ?1, at most
// ?4 of them, and the lessons filed for one of the paths ?2 or labels ?3, each once
// with the number of such tags, the length of the longest such path and its full-text
// rank; at most ?5 of them, best first.
var lessonsQuery = `
WITH hit(id, rank) AS (
  SELECT s.rowid, s.rank FROM lesson_search s
   WHERE lesson_search MATCH ?1 AND ` + current(`s.rowid`) + `
   ORDER BY s.rank LIMIT ?4
), tagged(id, near) AS (
  SELECT g.note_id, length(rtrim(g.value, '/')) FROM note_tag g INDEXED BY note_tag_value
   WHERE g.kind = 'path' AND g.value IN (SELECT value FROM json_each(?2)) AND ` + current(`g.note_id`) + `
  UNION ALL
  SELECT g.note_id, 0 FROM note_tag g INDEXED BY note_tag_value
   WHERE g.kind = 'label' AND g.value IN (SELECT value FROM json_each(?3)) AND ` + current(`g.note_id`) + `
)
SELECT id FROM (SELECT id, 0 AS tags, 0 AS near, rank FROM hit
                UNION ALL
                SELECT id, 1, near, 0 FROM tagged)
 GROUP BY id
 ORDER BY sum(tags) DESC, max(near) DESC, min(rank), id DESC
 LIMIT ?5`

// current is the condition that the note with the given id is a lesson that no other
// has superseded.
func current(id string) string {
	return `(SELECT n.kind = 'lesson' AND n.superseded_by IS NULL FROM note n WHERE n.id = ` + id + `)`
}
