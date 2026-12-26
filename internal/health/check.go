package health

import (
	"fmt"
	"strings"
	"time"
)

// The kinds of finding, in the order they are listed.
const (
	KindSameTitle  = "same-title"
	KindNoCriteria = "no-criteria"
	KindVague      = "vague"
	KindUntouched  = "untouched"
	KindStalled    = "stalled"
	KindBrokenLink = "broken-link"
	KindPileUp     = "priority-pile-up"
)

// Version names the rules, the thresholds and the score formula together. A change to
// any of them changes it, so that two numbers are compared only when it is the same.
const Version = "health-6"

// The thresholds of the rules.
const (
	UntouchedDays = 365 // unchanged for this long (ages.go says why a year)
	StalledDays   = 14  // in progress and unchanged for this long
	VagueWords    = 4   // title, body and criteria together have fewer telling words than this (telling.go)
	HabitMin      = 10  // items without criteria, and more than half of the list, are one finding
	PileUpMin     = 10  // live items with a priority before a pile-up is looked for
	// PileUpShare is the share of prioritized live items the top priority may hold: a
	// third, written as a fraction so the arithmetic stays in whole numbers.
	pileUpNum, pileUpDen = 1, 3
)

// Finding is one thing wrong with the backlog: about one item, a pair of items (one title
// twice) or the backlog as a whole (priority pile-up, which lists the items at the top
// priority, untouched, which lists the oldest to begin with, and no criteria where most items
// have none).
type Finding struct {
	Kind   string   `json:"kind"`
	IDs    []string `json:"ids"`
	Title  string   `json:"title,omitempty"` // of the first item named
	Reason string   `json:"reason"`
	Fix    string   `json:"fix"`
}

// Options are what a check may be told.
type Options struct {
	// Now is the day the ages are counted to.
	Now time.Time
	// Top is how many findings the report puts first; 0 means TopLimit.
	Top int
}

// Report is the result of one check.
type Report struct {
	Store    string       `json:"store"`
	Path     string       `json:"path"`
	Version  string       `json:"version"`
	AsOf     string       `json:"as_of"` // the day ages are counted to, UTC
	Items    int          `json:"items"`
	Open     int          `json:"open"` // live items: open or in progress
	Score    int          `json:"score"`
	Kinds    []KindResult `json:"kinds"`
	Top      []Finding    `json:"top"`
	Findings []Finding    `json:"findings"`
	// Ages is missing where no open item carries a date.
	Ages *Ages `json:"ages,omitempty"`
	// Alike are the pairs worded most alike: places to read, and no findings.
	Alike   [][2]Named `json:"alike"`
	Skipped []Skipped  `json:"skipped"`
	Notes   []string   `json:"notes"`
}

// TopLimit is how many findings a report puts first when the caller does not say.
const TopLimit = 5

// Check lints a backlog. The same backlog and day give the same report.
func Check(b *Backlog, opt Options) *Report {
	now := opt.Now.UTC()
	items, skipped := sorted(b)
	ids := make(map[string]int64, len(items))
	for i, it := range items {
		ids[it.ID] = int64(i + 1)
	}

	rep := &Report{
		Store: b.Store, Path: b.Path, Version: Version, AsOf: now.Format(time.DateOnly),
		Findings: []Finding{}, Skipped: skipped, Notes: []string{}, Top: []Finding{},
	}
	if rep.Skipped == nil {
		rep.Skipped = []Skipped{}
	}
	var live []int
	for i, it := range items {
		if it.Shelved {
			continue
		}
		rep.Items++
		if it.Status.Live() {
			live = append(live, i)
		}
	}
	rep.Open = len(live)

	c := &checker{items: items, ids: ids, live: live, now: now, suggest: b.Suggest}
	rep.Ages = c.ages()
	rep.Alike = NewLookup(b).Pairs()

	found := map[string][]Finding{
		KindSameTitle:  c.sameTitles(),
		KindNoCriteria: c.noCriteria(),
		KindVague:      c.vague(),
		KindBrokenLink: c.brokenLinks(),
		KindPileUp:     c.pileUp(),
	}
	dated := c.dated()
	if dated > 0 {
		found[KindUntouched] = c.untouched(rep.Ages)
		found[KindStalled] = c.stalled()
	}
	if undated := len(live) - dated; undated > 0 && len(live) > 0 {
		if dated == 0 {
			rep.Notes = append(rep.Notes, "no open item carries a date: untouched and stalled were not checked and do not count in the score")
		} else {
			rep.Notes = append(rep.Notes, fmt.Sprintf("%d of %d open items carry no date and were not checked for untouched or stalled", undated, len(live)))
		}
	}

	for kind := range b.Unchecked {
		delete(found, kind)
	}
	for _, k := range formula {
		fs, checked := found[k.Kind]
		res := KindResult{Kind: k.Kind, Checked: checked, Why: b.Unchecked[k.Kind], Weight: k.Weight, FullAt: k.FullAt, Findings: len(fs)}
		if checked {
			res.Affected = c.affected(k.Kind, fs, rep.Ages)
		}
		rep.Kinds = append(rep.Kinds, res)
		rep.Findings = append(rep.Findings, fs...)
	}
	rep.Score = score(rep.Kinds, rep.Open)
	if opt.Top <= 0 {
		opt.Top = TopLimit
	}
	rep.Top = top(rep.Kinds, found, opt.Top)
	return rep
}

// checker holds what the rules read.
type checker struct {
	items   []Item
	ids     map[string]int64
	live    []int
	now     time.Time
	suggest func(Finding) string
}

// finding builds a finding and lets the store put its own words on the fix.
func (c *checker) finding(kind string, ids []string, reason, fix string) Finding {
	f := Finding{Kind: kind, IDs: ids, Reason: reason, Fix: fix}
	if i, ok := c.ids[ids[0]]; ok {
		f.Title = c.items[i-1].Title
	}
	if c.suggest != nil {
		if s := c.suggest(f); s != "" {
			f.Fix = s
		}
	}
	return f
}

// containers are the items that have a live child: the completion of such an item is its
// children's, and it is not asked for criteria of its own.
func (c *checker) containers() map[int]bool {
	out := map[int]bool{}
	for _, i := range c.live {
		if p, ok := c.ids[c.items[i].Parent]; ok {
			out[int(p)-1] = true
		}
	}
	return out
}

func (c *checker) noCriteria() []Finding {
	out := []Finding{}
	var ids []string
	parents := c.containers()
	for _, i := range c.live {
		it := c.items[i]
		if len(it.Criteria) > 0 || parents[i] || it.NoEnd {
			continue
		}
		ids = append(ids, it.ID)
		out = append(out, c.finding(KindNoCriteria, []string{it.ID}, "nothing checkable says when it is done",
			"add what must be true when it is done"))
	}
	// Where most items lack it, that is how the project writes its tasks. A finding for each would
	// bury the few that are about one task.
	if len(ids) >= HabitMin && 2*len(ids) > len(c.live) {
		return []Finding{c.finding(KindNoCriteria, ids,
			fmt.Sprintf("%d of %d open items do not say when they are done", len(ids), len(c.live)),
			"a habit of the project and no fault of each: agree on it for new items")}
	}
	return out
}

func (c *checker) vague() []Finding {
	out := []Finding{}
	for _, i := range c.live {
		it := c.items[i]
		if telling(append([]string{it.Title, it.Body}, it.Criteria...)...) >= VagueWords {
			continue
		}
		reason := "title and text say too little to act on"
		if Words(it.Body+" "+strings.Join(it.Criteria, " ")) == 0 {
			reason = "a short title and nothing else"
		}
		out = append(out, c.finding(KindVague, []string{it.ID}, reason,
			"say what is wanted or wrong and where, or close it"))
	}
	return out
}

// dated counts the live items that carry a date.
func (c *checker) dated() int {
	n := 0
	for _, i := range c.live {
		if !c.items[i].Changed().IsZero() {
			n++
		}
	}
	return n
}

// stalled finds the items in progress that have not changed for StalledDays or more, the longest first.
func (c *checker) stalled() []Finding {
	out := []Finding{}
	for _, o := range c.byAge(Active) {
		if o.days < StalledDays {
			break
		}
		it := c.items[o.i]
		out = append(out, c.finding(KindStalled, []string{it.ID},
			fmt.Sprintf("in progress, unchanged for %d days (since %s)", o.days, it.Changed().UTC().Format(time.DateOnly)),
			"finish it, put it back to open with a note, or close it"))
	}
	return out
}

// daysBetween counts whole calendar days in UTC, so that the answer does not depend on
// the hour the check runs at.
func daysBetween(from, to time.Time) int {
	day := func(t time.Time) time.Time {
		y, m, d := t.UTC().Date()
		return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	}
	return int(day(to).Sub(day(from)).Hours() / 24)
}

// brokenLinks finds live items whose parent or dependency is no longer there to wait
// for: a parent that is missing or closed, a dependency that is missing or canceled. A
// dependency that is done is a dependency met, and is not a finding.
func (c *checker) brokenLinks() []Finding {
	out := []Finding{}
	const fix = "point it at a live item or drop the link"
	for _, i := range c.live {
		it := c.items[i]
		var broken []string
		if it.Parent != "" {
			switch p, ok := c.ids[it.Parent]; {
			case !ok:
				broken = append(broken, "parent "+it.Parent+" is missing")
			case c.items[p-1].Shelved:
			case c.items[p-1].Status == Canceled:
				broken = append(broken, "parent "+it.Parent+" was canceled")
			case c.items[p-1].Status == Done:
				broken = append(broken, "parent "+it.Parent+" is done and this is still open")
			}
		}
		for _, d := range it.DependsOn {
			switch p, ok := c.ids[d]; {
			case !ok:
				broken = append(broken, "depends on "+d+", which is missing")
			case c.items[p-1].Shelved:
			case c.items[p-1].Status == Canceled:
				broken = append(broken, "depends on "+d+", which was canceled")
			}
		}
		if len(broken) > 0 {
			out = append(out, c.finding(KindBrokenLink, []string{it.ID}, strings.Join(broken, "; "), fix))
		}
	}
	return out
}

// pileUp reports, as one finding, a top priority that holds more than a third of the
// live items that have a priority. A priority that most items carry orders nothing.
func (c *checker) pileUp() []Finding {
	var ranked, top []string
	for _, i := range c.live {
		switch it := c.items[i]; {
		case it.Priority == 1:
			top = append(top, it.ID)
			fallthrough
		case it.Priority > 1:
			ranked = append(ranked, it.ID)
		}
	}
	if len(ranked) < PileUpMin || len(top)*pileUpDen <= len(ranked)*pileUpNum {
		return []Finding{}
	}
	reason := fmt.Sprintf("%d of %d open items with a priority are at the top one", len(top), len(ranked))
	return []Finding{c.finding(KindPileUp, top, reason,
		"keep the top priority for what must come first")}
}

// affected is how many live items a kind's findings touch. For a pile-up it is the
// number of items over the allowed third, which is what lowering them would take. For
// untouched it is all of them, though the finding names only the first.
func (c *checker) affected(kind string, fs []Finding, ages *Ages) int {
	if kind == KindUntouched {
		return ages.over()
	}
	if kind == KindPileUp {
		if len(fs) == 0 {
			return 0
		}
		ranked := 0
		for _, i := range c.live {
			if c.items[i].Priority > 0 {
				ranked++
			}
		}
		return len(fs[0].IDs) - ranked*pileUpNum/pileUpDen
	}
	seen := map[string]bool{}
	for _, f := range fs {
		for _, id := range f.IDs {
			seen[id] = true
		}
	}
	return len(seen)
}
