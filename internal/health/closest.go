package health

import (
	"strings"

	"github.com/ostrenkiy/bycatch/internal/rank"
)

// ClosestMost is how many places to read are named for an item.
const ClosestMost = 5

// Close is an item, or a new one that is on no list yet, with the open items worded most like it.
type Close struct {
	ID    string  `json:"id,omitempty"`
	Title string  `json:"title"`
	To    []Named `json:"to"`
}

// Named is an item by its place and title.
type Named struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// Lookup finds the closest items of one backlog. They are places to read and no findings: the words
// cannot tell one matter reported twice from other work on the same thing.
type Lookup struct {
	items []Item
	texts []rank.Text
	ids   map[string]int
	close *rank.Closest
}

// NewLookup reads the live items of a backlog.
func NewLookup(b *Backlog) *Lookup {
	l := &Lookup{ids: map[string]int{}}
	all, _ := sorted(b)
	for _, it := range all {
		if it.Shelved || !it.Status.Live() {
			continue
		}
		l.ids[it.ID] = len(l.items)
		l.items = append(l.items, it)
		l.texts = append(l.texts, rank.Text{Title: it.Title, Body: it.Body + "\n" + strings.Join(it.Criteria, "\n")})
	}
	l.close = rank.NewClosest(l.texts)
	return l
}

// Of returns what is closest to the item with an ID.
func (l *Lookup) Of(id string) (Close, bool) {
	i, ok := l.ids[id]
	if !ok {
		return Close{}, false
	}
	return Close{ID: id, Title: l.items[i].Title, To: l.to(l.texts[i], i)}, true
}

// New returns what is closest to an item that is not on the list.
func (l *Lookup) New(title, body string) Close {
	return Close{Title: title, To: l.to(rank.Text{Title: title, Body: body}, -1)}
}

// All does it for every live item, in the order of the backlog.
func (l *Lookup) All() []Close {
	out := make([]Close, len(l.items))
	for i, it := range l.items {
		out[i], _ = l.Of(it.ID)
	}
	return out
}

// A report names the pairs worded most alike of a list that a reader can still go through: a pair for
// every five items. In lists of about 100 tasks of real projects these pairs held more than half of
// the known doubles. In lists of many hundreds they held few, so there none is named.
const (
	PairsFrom  = 10
	PairsUpTo  = 200
	pairsShare = 5
	pairsMost  = 20
)

// Pairs names the pairs of live items that are worded most alike, the closest first. Like the rest
// here they are places to read.
func (l *Lookup) Pairs() [][2]Named {
	out := [][2]Named{}
	if n := len(l.items); n < PairsFrom || n > PairsUpTo {
		return out
	}
	named := func(i int) Named { return Named{l.items[i].ID, l.items[i].Title} }
	for _, p := range l.close.Pairs(l.texts, min(len(l.items)/pairsShare, pairsMost)) {
		out = append(out, [2]Named{named(p[0]), named(p[1])})
	}
	return out
}

func (l *Lookup) to(t rank.Text, self int) []Named {
	out := []Named{}
	for _, i := range l.close.To(t, self, ClosestMost) {
		out = append(out, Named{l.items[i].ID, l.items[i].Title})
	}
	return out
}
