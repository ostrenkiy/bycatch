package loop

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/home"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

// Grooming is judgment, and the person's own agent does it. That every item is accounted for is
// arithmetic, and an agent that counts its own work can miss what it forgot. So the list of
// what is there comes from the homes, and the results are held against it: once before the
// person is asked, and once after the change.

// The results that an item can have. All but the first three take it off the list it stands on.
const (
	GroomStays   = "stays"
	GroomChanges = "changes" // it stays, and its title, text, type or status is put right
	GroomSleeps  = "sleeps"
	GroomDetail  = "detail"
	GroomMoves   = "moves"
	GroomFolded  = "folded"
	GroomOver    = "over"
)

// GroomResults lists them, in the order of the guide.
var GroomResults = []string{GroomStays, GroomChanges, GroomSleeps, GroomDetail, GroomMoves, GroomFolded, GroomOver}

// Groomed is one item and what grooming makes of it. In a fresh list the result is empty.
type Groomed struct {
	Place  string `json:"place"`
	Title  string `json:"title"`
	Result string `json:"result"`
	To     string `json:"to"`     // where it goes, or what it becomes: needed for changes, detail, moves and folded
	Why    string `json:"why"`    // needed for all but stays
	Was    string `json:"was"`    // what stood where something is put right, to take it back
	Change int    `json:"change"` // the numbered change it belongs to (groom_ask.go)
	Doubt  string `json:"doubt"`  // why it may not belong there, which the person is told
}

// Held is what the homes hold, as far as Bycatch can read them.
type Held struct {
	Items  []Groomed `json:"items"`
	Unseen []string  `json:"unseen"` // places that were not read, or not to the end

	// Only are the kinds that were asked for, empty for all, and LeftOut the places of the others:
	// nothing is said about these.
	Only    []string `json:"only,omitempty"`
	LeftOut []string `json:"left_out,omitempty"`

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

// GroomInbox names the inbox among the kinds that a grooming can be about. What waits there has no
// home yet, or waits for a person.
const GroomInbox = "inbox"

var inboxRef = regexp.MustCompile(`^B-[0-9]+$`)

// Held lists what the homes and the inbox hold, or only what the kinds in only say. It asks the
// homes, so one on the network is asked over it. Kinds that share a place are read together.
func (l *Loop) Held(ctx context.Context, only ...string) (Held, error) {
	out := Held{Items: []Groomed{}, Unseen: []string{}, Only: only}
	spots := map[string]bool{}
	for _, name := range only {
		k, ok := l.Rules.Kind(name)
		switch {
		case name == GroomInbox, ok && (k.Home == rules.HomeBuffer || k.Home == rules.HomeUndecided):
			spots[GroomInbox] = true
		case ok:
			spots[k.Home+"\x00"+k.Spot()+"\x00"+k.Place] = true
		default:
			return Held{}, api.Errorf(api.CodeUsage, "%q is no kind of %s", name, brand.RulesFile()).
				Hint("name one or more of %s, or %s", strings.Join(l.Rules.KindNames(), ", "), GroomInbox)
		}
	}
	// wanted says whether a kind is asked for, and notes the place of one that is not.
	wanted := func(k rules.Kind, where string) bool {
		if len(only) == 0 || spots[k.Home+"\x00"+k.Spot()+"\x00"+k.Place] {
			return true
		}
		if !slices.Contains(out.LeftOut, where) {
			out.LeftOut = append(out.LeftOut, where)
		}
		return false
	}

	if len(only) == 0 || spots[GroomInbox] {
		items, err := l.Buffer.List(ctx)
		if err != nil {
			return Held{}, err
		}
		for _, it := range items {
			out.Items = append(out.Items, Groomed{Place: it.Ref, Title: flat(it.Title)})
		}
		out.read = append(out.read, inboxRef.MatchString)
	} else {
		out.LeftOut = append(out.LeftOut, "the inbox")
	}

	seen := map[string]bool{}
	for _, k := range l.Rules.Kinds {
		if place := rules.Shown(k.Place); k.Home == rules.HomeAgent && place != "" && wanted(k, place) && !slices.Contains(out.Unseen, place) {
			out.Unseen = append(out.Unseen, place)
		}
	}
	for _, k := range l.adapters() {
		set := home.Settings{}
		for key, v := range k.Set {
			set[key] = v
		}
		where := flat(k.Adapter().Goes(set))
		if !wanted(k, where) {
			continue
		}
		if open := k.Adapter().Open; open != nil && open(set) != "" {
			out.Unseen = append(out.Unseen, "the places of the kind "+k.Name+", which are named one by one")
			continue
		}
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
	return out, nil
}

// Counted is how the results hold up against what the homes hold.
type Counted struct {
	Held     int            `json:"held"`     // items that Bycatch read
	Results  map[string]int `json:"results"`  // items by result
	Own      int            `json:"own"`      // items from places that Bycatch did not read: only the agent counted them
	Problems []string       `json:"problems"` // empty when the numbers add up
	Unseen   []string       `json:"unseen"`
	Only     []string       `json:"only,omitempty"`
	LeftOut  []string       `json:"left_out,omitempty"`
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

// atLine reports whether the place of an item is a line of a file. Any other address stays with its
// item, whatever is done to the title.
func atLine(g Groomed) bool {
	place, _ := groomKey(g)
	return place != strings.TrimSpace(g.Place)
}

// CountGroomed holds results against what the homes hold: before the change every item has to
// have one, and with applied what stays has to be there and everything else gone.
func CountGroomed(held Held, results []Groomed, applied bool) Counted {
	out := Counted{Held: len(held.Items), Results: map[string]int{}, Problems: []string{}, Unseen: held.Unseen, Only: held.Only, LeftOut: held.LeftOut}
	problem := func(g Groomed, format string, args ...any) {
		out.Problems = append(out.Problems, fmt.Sprintf("%s %q: ", g.Place, flat(g.Title))+fmt.Sprintf(format, args...))
	}
	there, left, address := map[string]int{}, map[string]int{}, map[string]bool{}
	fresh := map[string]int{} // entries of a file that no result names: a title that was put right is one
	for _, g := range held.Items {
		place, key := groomKey(g)
		there[key]++
		left[key]++
		fresh[place]++
		if !atLine(g) {
			address[place] = true
		}
	}
	for _, g := range results {
		if place, key := groomKey(g); there[key] > 0 && fresh[place] > 0 {
			fresh[place]--
		}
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
			switch g.Result {
			case GroomChanges:
				if strings.TrimSpace(g.To) == "" {
					problem(g, "%s, and `to` does not say what is put right", g.Result)
				}
			case GroomDetail, GroomMoves, GroomFolded:
				if strings.TrimSpace(g.To) == "" {
					problem(g, "%s, and `to` does not say where", g.Result)
				}
			}
			if g.Result != GroomStays && strings.TrimSpace(g.Why) == "" {
				problem(g, "%s, and `why` does not say why", g.Result)
			}
		}
		place, key := groomKey(g)
		keeps := g.Result == GroomStays || g.Result == GroomChanges || g.Result == GroomSleeps
		switch {
		case left[key] > 0:
			left[key]--
			if applied && !keeps {
				problem(g, "%s, and still on the list", g.Result)
			}
		case applied && address[place] && there[key] == 0:
			// It has another title at the same address.
			if !keeps {
				problem(g, "%s, and still on the list under another title", g.Result)
			}
		case applied && g.Result == GroomChanges && fresh[place] > 0:
			fresh[place]--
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
