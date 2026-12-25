package loop

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/ostrenkiy/bycatch/internal/buffer"
)

// Caught is what a stretch of time brought, counted in the inbox (issue 138). It holds numbers
// and nothing that somebody wrote: the text of an item is gone once it is sorted.
type Caught struct {
	Since time.Time `json:"since"`
	Until time.Time `json:"until"`

	// What was noted in this time, and what has become of it: the parts of Now add up to Noted.
	Noted int    `json:"caught"`
	Kinds []Many `json:"kinds"` // "" for items whose kind nobody has said
	Now   Fate   `json:"now"`

	// Older is what left the inbox in this time and was noted before it.
	Older Fate `json:"older"`

	Places []Many `json:"places"` // where all that went home went, as the caller names a pointer

	// How the inbox stands at Until, whenever an item was noted.
	Open   int `json:"in_the_net"`
	Waits  int `json:"waiting"`          // of these, for a person
	Unsent int `json:"unsent,omitempty"` // notes that wait on this machine for a server, counted nowhere else

	// Cleaned are the clean-ups that were carried out from this machine in this time, oldest first.
	// The lists that they kept say it, so the inbox knows nothing of them.
	Cleaned []Cleaned `json:"cleaned,omitempty"`
}

// Cleaned is what a clean-up made of the places it was about.
type Cleaned struct {
	At     time.Time `json:"at"`
	Only   []string  `json:"only,omitempty"` // the kinds it was about, when it was not about all
	Before int       `json:"before"`
	After  int       `json:"after"`
	Moved  int       `json:"moved,omitempty"` // of those that went, how many stand on another list now
}

// Fate counts items by what became of them.
type Fate struct {
	Home    int `json:"home"` // sent, or put there and recorded
	Done    int `json:"done"` // on the spot
	Dropped int `json:"dropped"`
	Open    int `json:"in_the_net,omitempty"`
}

func (f *Fate) add(outcome string) {
	switch outcome {
	case "":
		f.Open++
	case buffer.Done:
		f.Done++
	case buffer.Dropped:
		f.Dropped++
	default:
		f.Home++
	}
}

// Many is a name with how many items it stands for.
type Many struct {
	Name  string `json:"name"`
	Items int    `json:"items"`
}

// Caught counts what was noted and what was sorted since then. place names where a pointer leads.
func (l *Loop) Caught(ctx context.Context, since time.Time, place func(pointer string) string) (Caught, error) {
	// The inbox keeps whole seconds.
	since = since.Truncate(time.Second)
	n := Caught{Since: since.UTC(), Until: l.Now.UTC()}
	kinds, places := map[string]int{}, map[string]int{}
	for f := (buffer.Filter{Since: since}); ; {
		items, err := l.Buffer.Find(ctx, f)
		if err != nil {
			return Caught{}, err
		}
		for _, it := range items {
			f.After = it.ID
			if Joined(it) {
				continue // the older one counts, as noted again
			}
			switch {
			case !it.NotedAt.Before(since):
				n.Noted++
				kinds[it.Kind]++
				n.Now.add(it.Outcome)
			case !it.Open():
				n.Older.add(it.Outcome)
			}
			if it.Outcome == buffer.Sent || it.Outcome == buffer.Placed {
				places[place(it.Pointer)]++
			}
		}
		if len(items) < buffer.FindMost {
			break
		}
	}
	n.Kinds, n.Places = most(kinds), most(places)

	st, err := l.State(ctx)
	if err != nil {
		return Caught{}, err
	}
	n.Waits = len(st.Waiting) + len(st.Proposed)
	n.Open, n.Unsent = n.Waits+len(st.Unsorted), st.Unsent
	return n, nil
}

// most lists the counts, the largest first, and equal ones by name.
func most(counts map[string]int) []Many {
	out := []Many{}
	for _, name := range slices.Sorted(maps.Keys(counts)) {
		out = append(out, Many{name, counts[name]})
	}
	slices.SortStableFunc(out, func(a, b Many) int { return b.Items - a.Items })
	return out
}
