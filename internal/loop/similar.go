package loop

import (
	"context"
	"sort"

	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/home"
	"github.com/ostrenkiy/bycatch/internal/rank"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

// Before an item gets an entry of its own, whoever sorts it can see what is there already that
// is worded like it. It is shown and never stands in the way: the same words are often other
// work, and the same work often has other words.

// Similar is what the homes hold that is worded like an item.
type Similar struct {
	Entries []home.Entry `json:"entries"`

	// Unseen are the places that were not looked through, with the reason where one failed.
	Unseen []string `json:"unseen,omitempty"`
}

const (
	similarMost  = 5   // entries shown
	similarWords = 2   // words that two titles share at least
	similarShare = 0.5 // of the words of the shorter title, that the two share at least
)

// Similar looks for entries that are worded like an item, in the home of its kind, or in all of
// them while it has none. Titles are compared here, so no text of the item goes to a home. In a
// repository where details have no place of their own nothing is looked for, as before.
func (l *Loop) Similar(ctx context.Context, it buffer.Item) *Similar {
	return l.similar(it, l.reader(ctx))
}

// SimilarToEach is Similar for several items, and asks each home once.
func (l *Loop) SimilarToEach(ctx context.Context, items []buffer.Item) []*Similar {
	read := l.reader(ctx)
	out := make([]*Similar, len(items))
	for i, it := range items {
		out[i] = l.similar(it, read)
	}
	return out
}

// reader returns what lists the entries in the home of a kind, and remembers the answer. ok is
// false for a home that cannot be read.
func (l *Loop) reader(ctx context.Context) func(rules.Kind) (entries []home.Entry, ok bool, err error) {
	type answer struct {
		entries []home.Entry
		ok      bool
		err     error
	}
	had := map[string]answer{}
	return func(k rules.Kind) ([]home.Entry, bool, error) {
		a, asked := had[k.Name]
		if !asked {
			if h, err := l.Homes(k); err == nil {
				var r home.Reader
				if r, a.ok = h.(home.Reader); a.ok {
					a.entries, a.err = r.Entries(ctx)
				}
			}
			had[k.Name] = a
		}
		return a.entries, a.ok, a.err
	}
}

func (l *Loop) similar(it buffer.Item, read func(rules.Kind) ([]home.Entry, bool, error)) *Similar {
	if !it.Open() || it.Waits || l.Rules.Details == rules.DetailsEntry || l.Homes == nil {
		return nil
	}
	out := &Similar{Entries: []home.Entry{}}
	look := l.adapters()
	if k, ok := l.Rules.Kind(it.Kind); ok {
		switch {
		case k.Home == rules.HomeAgent:
			look = nil
			if place := rules.Shown(k.Place); place != "" {
				out.Unseen = append(out.Unseen, place)
			}
		case k.Adapter() != nil:
			look = []rules.Kind{k}
		}
	} else {
		seen := map[string]bool{}
		for _, t := range rules.Topics {
			for _, name := range t.Kinds {
				if k, ok := l.Rules.Kind(name); ok && k.Home == rules.HomeAgent && k.Place != "" && !seen[k.Place] {
					seen[k.Place] = true
					out.Unseen = append(out.Unseen, rules.Shown(k.Place))
				}
			}
		}
	}

	type scored struct {
		home.Entry
		share float64
	}
	var found []scored
	seen := map[home.Pointer]bool{}
	words := rank.Words(it.Title)
	for _, k := range look {
		entries, ok, err := read(k)
		if !ok {
			continue
		}
		if err != nil {
			out.Unseen = append(out.Unseen, k.Home+" ("+flat(home.AsError(err).Message)+")")
			continue
		}
		for _, e := range entries {
			if s := shared(words, rank.Words(e.Title)); s >= similarShare && !seen[e.Pointer] {
				seen[e.Pointer] = true
				found = append(found, scored{e, s})
			}
		}
	}
	sort.SliceStable(found, func(i, j int) bool { return found[i].share > found[j].share })
	for _, f := range found[:min(len(found), similarMost)] {
		out.Entries = append(out.Entries, f.Entry)
	}
	return out
}

// shared is how much of the shorter of two titles the other one says too, from 0 to 1.
func shared(a, b []string) float64 {
	has := map[string]bool{}
	for _, w := range a {
		has[w] = true
	}
	n := 0
	for _, w := range b {
		if has[w] {
			n++
		}
	}
	if n < similarWords {
		return 0
	}
	return float64(n) / float64(min(len(a), len(b)))
}
