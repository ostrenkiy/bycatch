package health

import (
	"fmt"
	"slices"
	"time"
)

// Up to health-4 every item that was open and unchanged for 30 days was a finding of its own. In ten
// lists of public projects that were 95% of 8,899 tasks, so it said nothing. What the age does say:
// of those touched in the last month 31% were solved later, up to a year 20%, up to three years 8%,
// and beyond 4%. So the ages are shown in these steps, what is over a year counts, and the oldest
// are named as the place to begin
// (docs/decisions/2026-12-25-the-age-of-tasks-is-shown-in-steps.md).

// ageSteps are the steps, each up to a number of days.
var ageSteps = []struct {
	step string
	days int // the first day that is no longer in it; 0 for the last step
}{
	{"under a month", 30},
	{"a month to a year", UntouchedDays},
	{"one to three years", 3 * 365},
	{"over three years", 0},
}

// OldestMost is how many items are named as the place to begin.
const OldestMost = 5

// Ages says how long ago the items that are open, and that nobody has started, last changed.
type Ages struct {
	Steps  []AgeStep `json:"steps"`
	Oldest []Aged    `json:"oldest"` // the first OldestMost, none that changed in the last month
}

// AgeStep is one step with the number of its items.
type AgeStep struct {
	Step  string `json:"step"`
	Items int    `json:"items"`
}

// Aged is an item with the day it last changed.
type Aged struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Since string `json:"since"`
}

// over counts the items that nobody touched for UntouchedDays or more.
func (a *Ages) over() int {
	n := 0
	for i, s := range ageSteps {
		if s.days == 0 || s.days > UntouchedDays {
			n += a.Steps[i].Items
		}
	}
	return n
}

// aged is a live item with the days since it changed.
type aged struct{ i, days int }

// byAge lists the live items of one status that carry a date, the longest unchanged first.
func (c *checker) byAge(status Status) []aged {
	var out []aged
	for _, i := range c.live {
		if at := c.items[i].Changed(); c.items[i].Status == status && !at.IsZero() {
			out = append(out, aged{i, daysBetween(at, c.now)})
		}
	}
	slices.SortStableFunc(out, func(a, b aged) int { return b.days - a.days })
	return out
}

func (c *checker) ages() *Ages {
	if c.dated() == 0 {
		return nil
	}
	out := &Ages{Oldest: []Aged{}}
	for _, s := range ageSteps {
		out.Steps = append(out.Steps, AgeStep{Step: s.step})
	}
	for _, o := range c.byAge(Open) {
		at := slices.IndexFunc(ageSteps, func(s struct {
			step string
			days int
		}) bool {
			return s.days == 0 || o.days < s.days
		})
		out.Steps[at].Items++
		if it := c.items[o.i]; at > 0 && len(out.Oldest) < OldestMost {
			out.Oldest = append(out.Oldest, Aged{it.ID, it.Title, it.Changed().UTC().Format(time.DateOnly)})
		}
	}
	return out
}

// untouched is one finding for all items over a year. It names the oldest, as the place to begin.
func (c *checker) untouched(a *Ages) []Finding {
	n := a.over()
	if n == 0 {
		return []Finding{}
	}
	var ids []string
	for _, o := range a.Oldest[:min(n, len(a.Oldest))] {
		ids = append(ids, o.ID)
	}
	reason := fmt.Sprintf("%d unchanged for over a year", n)
	if long := a.Steps[len(a.Steps)-1].Items; long > 0 {
		reason += fmt.Sprintf(", %d of them for over three", long)
	}
	return []Finding{c.finding(KindUntouched, ids, reason, "begin with the oldest: do it, or close what no longer holds")}
}
