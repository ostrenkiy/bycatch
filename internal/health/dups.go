package health

import (
	"strings"
	"unicode"
)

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
