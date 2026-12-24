package loop

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/ostrenkiy/tq/internal/home"
	"github.com/ostrenkiy/tq/internal/rules"
)

// Grooming is judgment, and the person's own agent does it. That every item is accounted for is
// arithmetic, and an agent that counts its own work can miss what it forgot. So the list of
// what is there comes from the homes, and the results are held against it: once before the
// person is asked, and once after the change.

// The results that an item can have. All but the first two take it off the list it stands on.
const (
	GroomStays  = "stays"
	GroomSleeps = "sleeps"
	GroomDetail = "detail"
	GroomMoves  = "moves"
	GroomFolded = "folded"
	GroomOver   = "over"
)

// GroomResults lists them, in the order of the guide.
var GroomResults = []string{GroomStays, GroomSleeps, GroomDetail, GroomMoves, GroomFolded, GroomOver}

// Groomed is one item and what grooming makes of it. In a fresh list the result is empty.
type Groomed struct {
	Place  string `json:"place"`
	Title  string `json:"title"`
	Result string `json:"result"`
	To     string `json:"to"`  // where it goes: needed for detail, moves and folded
	Why    string `json:"why"` // needed for all but stays
}

// Held is what the homes hold, as far as tq can read them.
type Held struct {
	Items  []Groomed `json:"items"`
	Unseen []string  `json:"unseen"` // places that were not read, or not to the end

	// read says for each home that was read whether a place is one of its own. An item that is
	// gone from such a place is missed, also when nothing else is left there.
	read []func(place string) bool
}

func (h Held) wasRead(place string) bool {
	return slices.ContainsFunc(h.read, func(own func(string) bool) bool { return own(place) })
}

// placeOf returns how to tell the places of a home. Where its path names a file or a folder it is
// that one, and otherwise the home knows its own by their form.
func placeOf(set home.Settings, h home.Home) func(string) bool {
	if path, _ := home.SplitDoc(set["path"]); path != "" {
		return func(place string) bool {
			return place == path || strings.HasPrefix(place, strings.TrimSuffix(path, "/")+"/")
		}
	}
	if q, ok := h.(home.Quiet); ok {
		return q.Holds
	}
	return func(string) bool { return false }
}

// Capped is a home.Reader that stops at a number of entries.
type Capped interface{ Most() int }

// Partial is a home.Reader that knows of lines that may be items and that it cannot read.
type Partial interface {
	Unread(ctx context.Context) (int, error)
}

// Held lists what the homes hold. It asks them, so a home on the network is asked over it.
func (l *Loop) Held(ctx context.Context) Held {
	out := Held{Items: []Groomed{}, Unseen: []string{}}
	seen := map[string]bool{}
	for _, k := range l.Rules.Kinds {
		if place := rules.Shown(k.Place); k.Home == rules.HomeAgent && place != "" && !slices.Contains(out.Unseen, place) {
			out.Unseen = append(out.Unseen, place)
		}
	}
	for _, k := range l.adapters() {
		set := home.Settings{}
		for key, v := range k.Set {
			set[key] = v
		}
		if open := k.Adapter().Open; open != nil && open(set) != "" {
			out.Unseen = append(out.Unseen, "the places of the kind "+k.Name+", which are named one by one")
			continue
		}
		where := flat(k.Adapter().Goes(set))
		h, err := l.Homes(k)
		if err != nil {
			out.Unseen = append(out.Unseen, where+" ("+flat(err.Error())+")")
			continue
		}
		r, ok := h.(home.Reader)
		if !ok {
			out.Unseen = append(out.Unseen, where)
			continue
		}
		entries, err := r.Entries(ctx)
		if err != nil {
			out.Unseen = append(out.Unseen, where+" ("+flat(home.AsError(err).Message)+")")
			continue
		}
		if c, ok := h.(Capped); ok && len(entries) >= c.Most() {
			out.Unseen = append(out.Unseen, fmt.Sprintf("%s, beyond the first %d", where, c.Most()))
		} else {
			out.read = append(out.read, placeOf(set, h))
		}
		if p, ok := h.(Partial); ok {
			if n, err := p.Unread(ctx); err == nil && n > 0 {
				out.Unseen = append(out.Unseen, fmt.Sprintf("%d lines or files that look like items, in a form that is not known (%s)", n, where))
			}
		}
		for _, e := range entries {
			if p := string(e.Pointer); !seen[p] {
				seen[p] = true
				out.Items = append(out.Items, Groomed{Place: p, Title: flat(e.Title)})
			}
		}
	}
	return out
}

// Counted is how the results hold up against what the homes hold.
type Counted struct {
	Held     int            `json:"held"`     // items that tq read
	Results  map[string]int `json:"results"`  // items by result
	Own      int            `json:"own"`      // items from places that tq did not read: only the agent counted them
	Problems []string       `json:"problems"` // empty when the numbers add up
	Unseen   []string       `json:"unseen"`
}

// groomKey tells items apart. The line of an entry in a file is left out, because it moves as
// soon as something above it goes.
func groomKey(g Groomed) (place, key string) {
	place = strings.TrimSpace(g.Place)
	if i := strings.LastIndexByte(place, ':'); i > 0 && i < len(place)-1 && strings.Trim(place[i+1:], "0123456789") == "" {
		place = place[:i]
	}
	return place, place + "\x00" + flat(g.Title)
}

// CountGroomed holds results against what the homes hold: before the change every item has to
// have one, and with applied what stays has to be there and everything else gone.
func CountGroomed(held Held, results []Groomed, applied bool) Counted {
	out := Counted{Held: len(held.Items), Results: map[string]int{}, Problems: []string{}, Unseen: held.Unseen}
	problem := func(g Groomed, format string, args ...any) {
		out.Problems = append(out.Problems, fmt.Sprintf("%s %q: ", g.Place, flat(g.Title))+fmt.Sprintf(format, args...))
	}
	there := map[string]int{}
	for _, g := range held.Items {
		_, key := groomKey(g)
		there[key]++
	}

	left := map[string]int{}
	for key, n := range there {
		left[key] = n
	}
	for _, g := range results {
		if !slices.Contains(GroomResults, g.Result) {
			if g.Result == "" {
				problem(g, "it has no result")
			} else {
				problem(g, "%q is not a result; the results are %s", g.Result, strings.Join(GroomResults, ", "))
			}
		} else {
			out.Results[g.Result]++
			if needsTo := g.Result == GroomDetail || g.Result == GroomMoves || g.Result == GroomFolded; needsTo && strings.TrimSpace(g.To) == "" {
				problem(g, "%s, and `to` does not say where", g.Result)
			}
			if g.Result != GroomStays && strings.TrimSpace(g.Why) == "" {
				problem(g, "%s, and `why` does not say why", g.Result)
			}
		}
		place, key := groomKey(g)
		keeps := g.Result == GroomStays || g.Result == GroomSleeps
		switch {
		case left[key] > 0 && applied && !keeps:
			left[key]--
			problem(g, "%s, and still on the list", g.Result)
		case left[key] > 0:
			left[key]--
		case applied && !keeps:
		case there[key] > 0:
			problem(g, "it has more than one result")
		case held.wasRead(place):
			problem(g, "it is not there: it changed, or is gone")
		default:
			out.Own++
		}
	}
	if !applied {
		for _, g := range held.Items {
			if _, key := groomKey(g); left[key] > 0 {
				left[key]--
				problem(g, "it is missing from the results")
			}
		}
	}
	return out
}
