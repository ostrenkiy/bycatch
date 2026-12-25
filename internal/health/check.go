package health

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/ostrenkiy/bycatch/internal/rank"
)

// The kinds of finding, in the order they are listed.
const (
	KindDuplicates = "likely-duplicates"
	KindNoCriteria = "no-criteria"
	KindVague      = "vague"
	KindUntouched  = "untouched"
	KindStalled    = "stalled"
	KindBrokenLink = "broken-link"
	KindPileUp     = "priority-pile-up"
)

// Version names the rules, the thresholds and the score formula together. A change to
// any of them changes it, so that two numbers are compared only when it is the same.
const Version = "health-3"

// The thresholds of the rules.
const (
	UntouchedDays = 30 // open and unchanged for this long
	StalledDays   = 14 // in progress and unchanged for this long
	VagueWords    = 8  // body and criteria together have fewer words than this
	PileUpMin     = 10 // live items with a priority before a pile-up is looked for
	// PileUpShare is the share of prioritized live items the top priority may hold: a
	// third, written as a fraction so the arithmetic stays in whole numbers.
	pileUpNum, pileUpDen = 1, 3
)

// Finding is one thing wrong with the backlog: about one item, a pair of items (likely
// duplicates) or the backlog as a whole (priority pile-up, which lists the items at the
// top priority).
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
	// Ranker ranks likely duplicates; nil means v1's lexical ranker.
	Ranker rank.Ranker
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
	// Candidates is every pair the ranker proposed, strong or not. The findings are the
	// strong ones that are no part of a series.
	Candidates []Candidate `json:"candidates"`
	Skipped    []Skipped   `json:"skipped"`
	Notes      []string    `json:"notes"`
}

// TopLimit is how many findings a report puts first when the caller does not say.
const TopLimit = 5

// Check lints a backlog. The same backlog, day and ranker give the same report.
func Check(ctx context.Context, b *Backlog, opt Options) (*Report, error) {
	if opt.Ranker == nil {
		opt.Ranker = rank.Default()
	}
	now := opt.Now.UTC()
	items, skipped := sorted(b)
	ids := make(map[string]int64, len(items))
	for i, it := range items {
		ids[it.ID] = int64(i + 1)
	}

	rep := &Report{
		Store: b.Store, Path: b.Path, Version: Version, AsOf: now.Format(time.DateOnly),
		Findings: []Finding{}, Candidates: []Candidate{}, Skipped: skipped, Notes: []string{}, Top: []Finding{},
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
	cands, err := candidates(ctx, opt.Ranker, items, ids, now)
	if err != nil {
		return nil, err
	}
	rep.Candidates = append(rep.Candidates, cands...)
	series := 0
	for _, p := range cands {
		if p.Series {
			series++
		}
	}
	if series > 0 {
		rep.Notes = append(rep.Notes, fmt.Sprintf("%d strongly alike pairs are not reported as duplicates: their items are alike to several others, as tasks cut from one template are", series))
	}

	found := map[string][]Finding{
		KindDuplicates: c.duplicates(cands),
		KindNoCriteria: c.noCriteria(),
		KindVague:      c.vague(),
		KindBrokenLink: c.brokenLinks(),
		KindPileUp:     c.pileUp(),
	}
	dated := c.dated()
	if dated > 0 {
		found[KindUntouched] = c.aged(Open, UntouchedDays, KindUntouched)
		found[KindStalled] = c.aged(Active, StalledDays, KindStalled)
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
			res.Affected = c.affected(k.Kind, fs)
		}
		rep.Kinds = append(rep.Kinds, res)
		rep.Findings = append(rep.Findings, fs...)
	}
	rep.Score = score(rep.Kinds, rep.Open)
	if opt.Top <= 0 {
		opt.Top = TopLimit
	}
	rep.Top = top(rep.Kinds, found, opt.Top)
	return rep, nil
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

func (c *checker) duplicates(cands []Candidate) []Finding {
	out := []Finding{}
	for _, p := range cands {
		if !p.Reported() {
			continue
		}
		reason := "look like the same work"
		if len(p.Reasons) > 0 {
			reason += ": " + strings.Join(p.Reasons, "; ")
		}
		out = append(out, c.finding(KindDuplicates, []string{p.A, p.B}, reason,
			"close one as a duplicate, or link them if they overlap"))
	}
	return out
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
	parents := c.containers()
	for _, i := range c.live {
		it := c.items[i]
		if len(it.Criteria) > 0 || parents[i] || it.NoEnd {
			continue
		}
		out = append(out, c.finding(KindNoCriteria, []string{it.ID}, "nothing checkable says when it is done",
			"add what must be true when it is done"))
	}
	return out
}

func (c *checker) vague() []Finding {
	out := []Finding{}
	for _, i := range c.live {
		it := c.items[i]
		n := Words(it.Body)
		for _, k := range it.Criteria {
			n += Words(k)
		}
		if n >= VagueWords {
			continue
		}
		reason := fmt.Sprintf("%d words beside the title: too little to act on", n)
		if n == 0 {
			reason = "a title and nothing else"
		} else if n == 1 {
			reason = "1 word beside the title: too little to act on"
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

// aged finds the live items of one status that have not changed for days or more,
// longest first.
func (c *checker) aged(status Status, days int, kind string) []Finding {
	type old struct {
		i, days int
	}
	var olds []old
	for _, i := range c.live {
		it := c.items[i]
		at := it.Changed()
		if it.Status != status || at.IsZero() {
			continue
		}
		if d := daysBetween(at, c.now); d >= days {
			olds = append(olds, old{i, d})
		}
	}
	sort.SliceStable(olds, func(a, b int) bool { return olds[a].days > olds[b].days })
	out := []Finding{}
	for _, o := range olds {
		it := c.items[o.i]
		if kind == KindStalled {
			out = append(out, c.finding(kind, []string{it.ID},
				fmt.Sprintf("in progress, unchanged for %d days (since %s)", o.days, it.Changed().UTC().Format(time.DateOnly)),
				"finish it, put it back to open with a note, or close it"))
			continue
		}
		out = append(out, c.finding(kind, []string{it.ID},
			fmt.Sprintf("open, unchanged for %d days (since %s)", o.days, it.Changed().UTC().Format(time.DateOnly)),
			"do it, re-plan it or close it"))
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
// number of items over the allowed third, which is what lowering them would take.
func (c *checker) affected(kind string, fs []Finding) int {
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
