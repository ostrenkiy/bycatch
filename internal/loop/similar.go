package loop

import (
	"context"
	"time"

	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/home"
	"github.com/ostrenkiy/bycatch/internal/rank"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

// Before an item gets an entry of its own, whoever sorts it can see which entries are closest to it
// in words. They are places to read, and never stand in the way: the same words are often other
// work, and the same work often has other words.

// Similar is what the homes hold that is worded most like an item, the closest first.
type Similar struct {
	Entries []home.Entry `json:"entries"`

	// Unseen are the places that were not looked through, with the reason where one failed.
	Unseen []string `json:"unseen,omitempty"`
}

const (
	similarMost  = 5 // entries shown
	similarWords = 2 // words that two titles share at least, to count as sharing any (shared)
)

// entry is an entry with what is written under its title, where the home tells it.
type entry struct {
	home.Entry
	text    string
	created time.Time // zero where the home does not know
}

// Similar looks for the entries closest to an item, in the home of its kind, or in all of them while
// it has none. Titles, and texts where the home tells them, are compared here, so no text of the item goes to a home. In a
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
func (l *Loop) reader(ctx context.Context) func(rules.Kind) (entries []entry, ok bool, err error) {
	type answer struct {
		entries []entry
		ok      bool
		err     error
	}
	had := map[string]answer{}
	return func(k rules.Kind) ([]entry, bool, error) {
		a, asked := had[k.Name]
		if !asked {
			if h, err := l.Homes(k); err == nil {
				var r home.Reader
				if r, a.ok = h.(home.Reader); a.ok {
					a.entries, a.err = entriesOf(ctx, h, r)
				}
			}
			had[k.Name] = a
		}
		return a.entries, a.ok, a.err
	}
}

// entriesOf lists what a home holds. A text that cannot be had is no reason to show nothing.
func entriesOf(ctx context.Context, h home.Home, r home.Reader) ([]entry, error) {
	list, err := r.Entries(ctx)
	if err != nil {
		return nil, err
	}
	texts := map[home.Pointer]home.Told{}
	if t, ok := h.(home.Teller); ok {
		if told, _, err := t.Tell(ctx); err == nil {
			for _, e := range told {
				texts[e.Pointer] = e
			}
		}
	}
	out := make([]entry, len(list))
	for i, e := range list {
		out[i] = entry{e, texts[e.Pointer].Text, texts[e.Pointer].Created}
	}
	return out, nil
}

func (l *Loop) similar(it buffer.Item, read func(rules.Kind) ([]entry, bool, error)) *Similar {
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

	var found []home.Entry
	var texts []rank.Text
	seen := map[home.Pointer]bool{}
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
			if !seen[e.Pointer] {
				seen[e.Pointer] = true
				found = append(found, e.Entry)
				texts = append(texts, rank.Text{Title: e.Title, Body: e.text})
			}
		}
	}
	for _, i := range rank.NewClosest(texts).To(rank.Text{Title: it.Title, Body: it.Why}, -1, similarMost) {
		out.Entries = append(out.Entries, found[i])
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
