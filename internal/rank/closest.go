package rank

import (
	"cmp"
	"maps"
	"math"
	"slices"
	"unicode/utf8"
)

// Text is an entry of a list, as it is held against the others.
type Text struct{ Title, Body string }

// Closest finds the entries of a list that are worded most like a text: places to read before
// somebody calls it new or the same as another. It never says that two are the same. In lists of
// real projects a check that did was right for one pair in five, while the entry that the
// maintainers named later was among the five closest for about two reports in three
// (docs/decisions/2026-12-25-the-agent-reads-the-closest-tasks.md).
//
// It is BM25 over the words of title and text (terms). The text is read too, because two people report one
// matter under titles without a word in common.
type Closest struct {
	entries []wordCount
	having  map[string][]int // word -> the entries that have it
	mean    float64          // length of an entry
}

// wordCount is how often an entry says each word. A word of the title counts closeTitle times.
type wordCount struct {
	of   map[string]float64
	size float64
}

// The numbers were chosen on ten lists and tested on ten others.
const (
	closeSoon  = 1.2 // how soon a repeated word stops adding (k1 of BM25)
	closeLong  = 0.6 // how much a long entry is held back (b of BM25)
	closeTitle = 5.0 // a word of a title, beside one of the text
	closeWords = 400 // words of a text that are read: the rest is mostly a log
	closeRare  = 20  // words of the text that are asked for, the rarest first
	closeText  = 0.3 // what such a word adds, beside one of the title
	closeBytes = 20 * closeWords
)

func wordsOf(text string) []string {
	if len(text) > closeBytes {
		cut := closeBytes
		for cut > 0 && !utf8.RuneStart(text[cut]) {
			cut--
		}
		text = text[:cut]
	}
	toks := tokenize(text)
	return terms(toks[:min(len(toks), closeWords)])
}

// NewClosest reads a list.
func NewClosest(list []Text) *Closest {
	c := &Closest{having: map[string][]int{}}
	for i, t := range list {
		e := wordCount{of: map[string]float64{}}
		add := func(words []string, counts float64) {
			for _, w := range words {
				e.of[w] += counts
				e.size += counts
			}
		}
		add(wordsOf(t.Title), closeTitle)
		add(wordsOf(t.Body), 1)
		c.entries = append(c.entries, e)
		c.mean += e.size / float64(len(list))
		for w := range e.of {
			c.having[w] = append(c.having[w], i)
		}
	}
	return c
}

// To returns the places in the list of the entries closest to t, the closest first and most of
// them at most. One that shares no word with t is not close. self is the place of t, or -1.
func (c *Closest) To(t Text, self, most int) []int {
	score := c.score(t, self)
	out := make([]int, 0, len(score))
	for i := range score {
		out = append(out, i)
	}
	slices.SortFunc(out, func(a, b int) int {
		return cmp.Or(cmp.Compare(score[b], score[a]), cmp.Compare(a, b))
	})
	return out[:min(len(out), most)]
}

// Pairs returns the pairs of the list that are worded most alike, the closest first and most of
// them at most. list is what the Closest was made of. A pair is as close as the closer of its two
// directions.
func (c *Closest) Pairs(list []Text, most int) [][2]int {
	near := map[[2]int]float64{}
	for i, t := range list {
		for j, s := range c.score(t, i) {
			pair := [2]int{min(i, j), max(i, j)}
			near[pair] = max(near[pair], s)
		}
	}
	out := slices.Collect(maps.Keys(near))
	slices.SortFunc(out, func(a, b [2]int) int {
		return cmp.Or(cmp.Compare(near[b], near[a]), cmp.Compare(a[0], b[0]), cmp.Compare(a[1], b[1]))
	})
	return out[:min(len(out), most)]
}

// score says how close each entry is to t, for those that share a word with it. self is left out.
func (c *Closest) score(t Text, self int) map[int]float64 {
	asked := map[string]float64{}
	var words []string
	add := func(from []string, counts float64) {
		for _, w := range from {
			if asked[w] == 0 && len(c.having[w]) > 0 {
				asked[w] = counts
				words = append(words, w)
			}
		}
	}
	add(wordsOf(t.Title), 1)
	var body []string
	for _, w := range wordsOf(t.Body) {
		// A word that only t itself has finds nothing and takes no room.
		if n := len(c.having[w]); asked[w] == 0 && (n > 1 || n == 1 && c.having[w][0] != self) {
			body = append(body, w)
		}
	}
	slices.SortFunc(body, func(a, b string) int {
		return cmp.Or(cmp.Compare(len(c.having[a]), len(c.having[b])), cmp.Compare(a, b))
	})
	body = slices.Compact(body)
	add(body[:min(len(body), closeRare)], closeText)

	score := map[int]float64{}
	for _, w := range words {
		n := float64(len(c.having[w]))
		rare := math.Log(1 + (float64(len(c.entries))-n+0.5)/(n+0.5))
		for _, i := range c.having[w] {
			if i != self {
				e := c.entries[i]
				says := e.of[w]
				score[i] += asked[w] * rare * says * (closeSoon + 1) / (says + closeSoon*(1-closeLong+closeLong*e.size/c.mean))
			}
		}
	}
	return score
}
