package loop

import (
	"context"
	"regexp"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/home"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

// Things that serve one purpose are found together only if they know of each other. So an entry
// that is part of a larger one names it, and the larger one gets a line back, which is a detail.
// Whether two things belong together is for whoever sorts to find out and to say.

// Back is the line that a larger item gets about an entry that is part of it.
type Back struct {
	Place string `json:"place"` // the larger item, as it was named
	Line  string `json:"line"`

	// Pointer is where the line was written. Without one it is the agent's to write, because no
	// home knows the place, or because of what Failed says.
	Pointer string `json:"pointer,omitempty"`
	Failed  string `json:"failed,omitempty"`

	// Next is what makes the line safe.
	Next string `json:"next,omitempty"`
}

var bareNumber = regexp.MustCompile(`^\d+$`)

// larger checks the name of a larger item. A bare number gets the sign that trackers link by.
func larger(place string) (string, *api.Error) {
	place, err := oneLine("larger item", place, MaxPointer)
	if err == nil && bareNumber.MatchString(place) {
		place = "#" + place
	}
	return place, err
}

// back gives the larger item its line about an entry that has just gone home. The entry is there
// by then, so nothing here is an error: what did not work is said, with the line to add by hand.
// Where the repository keeps no details, nothing is written into the larger item.
func (l *Loop) back(ctx context.Context, partOf, title, where string, date time.Time) *Back {
	if partOf == "" || l.Rules.Details != rules.DetailsQuiet {
		return nil
	}
	if date.IsZero() {
		date = l.Now
	}
	d := home.Detail{Text: "Part: " + flat(title) + " (" + where + ")", Date: date}
	b := &Back{Place: partOf, Line: d.Line()}
	h := l.quiet(partOf)
	if h == nil {
		return b
	}
	added, err := h.AddDetail(ctx, partOf, d)
	if err != nil {
		b.Failed = flat(home.AsError(err).Message)
		return b
	}
	b.Pointer, b.Next = string(added.Pointer), added.Next
	return b
}
