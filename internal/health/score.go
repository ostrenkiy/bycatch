package health

import (
	"fmt"
	"sort"
	"strings"
)

// The score, in full:
//
//	rate(kind)  = live items the kind's findings touch / live items
//	lost(kind)  = weight(kind) × min(1, rate(kind) / full(kind))
//	score       = round(100 × (1 − Σ lost / Σ weight)), over the kinds that were checked
//
// Rates, not counts: a large backlog does not score worse for being large. Each kind has
// a weight, the points it can cost, and a rate at which all of them are lost; below that
// rate the loss is proportional, so every point lost is one kind's share of the open
// items and nothing else. A kind that could not be checked (no dates in the store) is
// left out of both sums rather than counted as clean.
//
// The weights say what a mess costs the next session that picks up work. Duplicates cost
// the most: the same work is done twice or split between two half-done items. Missing
// criteria and vague items come next: the work cannot be handed out or checked. Stale
// and stalled items hide what is really open. Broken links and a priority that most
// items carry spoil the order of work.
type weight struct {
	Kind   string
	Weight int     // points this kind can cost
	FullAt float64 // the rate at which it costs all of them
}

var formula = []weight{
	{KindDuplicates, 25, 0.20},
	{KindNoCriteria, 20, 0.50},
	{KindVague, 15, 0.30},
	{KindUntouched, 15, 0.50},
	{KindStalled, 10, 0.10},
	{KindBrokenLink, 10, 0.10},
	{KindPileUp, 5, 0.50},
}

// KindResult is one kind's line of the score.
type KindResult struct {
	Kind     string  `json:"kind"`
	Checked  bool    `json:"checked"`
	Why      string  `json:"why,omitempty"` // it was not checked, where the reading knows the reason
	Findings int     `json:"findings"`
	Affected int     `json:"affected"` // live items the findings touch
	Rate     float64 `json:"rate"`     // Affected / live items
	Weight   int     `json:"weight"`
	FullAt   float64 `json:"full_at"`
	Lost     float64 `json:"lost"` // points, before the sum is rounded
}

// score fills in the rates and losses and returns the score. A backlog with no live
// item has nothing to lint and scores 100.
func score(kinds []KindResult, live int) int {
	var lost, weights float64
	for i := range kinds {
		k := &kinds[i]
		if !k.Checked {
			continue
		}
		weights += float64(k.Weight)
		if live == 0 {
			continue
		}
		k.Rate = float64(k.Affected) / float64(live)
		k.Lost = float64(k.Weight) * min(1, k.Rate/k.FullAt)
		lost += k.Lost
	}
	if weights == 0 {
		return 100
	}
	// Half a point rounds up, on integers scaled by a thousand so that the last bit of
	// a float never decides it.
	return int((100_000 - int64(100_000*lost/weights+0.5) + 500) / 1000)
}

// top picks the findings to show first: the kinds in order of points lost, one finding
// from each in turn, each kind's findings in their own order. A reader sees what costs
// most first and sees more than one kind of problem.
func top(kinds []KindResult, found map[string][]Finding, limit int) []Finding {
	order := append([]KindResult(nil), kinds...)
	sort.SliceStable(order, func(i, j int) bool { return order[i].Lost > order[j].Lost })
	out := []Finding{}
	for round := 0; len(out) < limit; round++ {
		took := false
		for _, k := range order {
			if fs := found[k.Kind]; round < len(fs) && len(out) < limit {
				out = append(out, fs[round])
				took = true
			}
		}
		if !took {
			break
		}
	}
	return out
}

// Explain is the formula in words, with the numbers in use.
func Explain() string {
	var b strings.Builder
	b.WriteString("score " + Version + "\n")
	b.WriteString("  rate  = open items a kind of finding touches / open items\n")
	b.WriteString("  lost  = weight × min(1, rate / full-loss rate)\n")
	b.WriteString("  score = round(100 × (1 − sum of lost / sum of weights))\n")
	b.WriteString("  a kind that could not be checked is left out of both sums\n\n")
	b.WriteString("  kind               weight  full loss at\n")
	for _, k := range formula {
		fmt.Fprintf(&b, "  %-18s %6d  %3.0f%% of open items\n", k.Kind, k.Weight, k.FullAt*100)
	}
	b.WriteString("\nrules\n")
	fmt.Fprintf(&b, "  %-18s two open items the duplicate ranker finds strongly alike,\n", KindDuplicates)
	fmt.Fprintf(&b, "  %-18s each of them to no third item (that would be a series),\n", "")
	fmt.Fprintf(&b, "  %-18s or the only two that carry one title\n", "")
	fmt.Fprintf(&b, "  %-18s an open item with no completion criteria and no open child\n", KindNoCriteria)
	fmt.Fprintf(&b, "  %-18s title, body and criteria together have fewer than %d\n", KindVague, VagueWords)
	fmt.Fprintf(&b, "  %-18s different words that say something\n", "")
	fmt.Fprintf(&b, "  %-18s open and unchanged for %d days or more\n", KindUntouched, UntouchedDays)
	fmt.Fprintf(&b, "  %-18s in progress and unchanged for %d days or more\n", KindStalled, StalledDays)
	fmt.Fprintf(&b, "  %-18s a parent that is missing or closed, or a dependency\n", KindBrokenLink)
	fmt.Fprintf(&b, "  %-18s that is missing or canceled\n", "")
	fmt.Fprintf(&b, "  %-18s over a third of %d or more prioritized open items are\n", KindPileUp, PileUpMin)
	fmt.Fprintf(&b, "  %-18s at the top priority; the items over the third count\n", "")
	b.WriteString("\n\"open\" means open or in progress. Findings are likely, not certain.\n")
	return b.String()
}

// FormulaDoc is the formula as data, for a caller that reads JSON.
type FormulaDoc struct {
	Version       string       `json:"version"`
	Kinds         []KindWeight `json:"kinds"`
	UntouchedDays int          `json:"untouched_days"`
	StalledDays   int          `json:"stalled_days"`
	VagueWords    int          `json:"vague_words"`
	PileUpMin     int          `json:"pile_up_min"`
	PileUpShare   float64      `json:"pile_up_share"`
	Text          string       `json:"text"`
}

// KindWeight is one kind's part in the formula.
type KindWeight struct {
	Kind   string  `json:"kind"`
	Weight int     `json:"weight"`
	FullAt float64 `json:"full_at"`
}

// Formula returns the weights, the thresholds and the explanation.
func Formula() FormulaDoc {
	doc := FormulaDoc{
		Version: Version, UntouchedDays: UntouchedDays, StalledDays: StalledDays, VagueWords: VagueWords,
		PileUpMin: PileUpMin, PileUpShare: float64(pileUpNum) / float64(pileUpDen), Text: Explain(),
	}
	for _, k := range formula {
		doc.Kinds = append(doc.Kinds, KindWeight{Kind: k.Kind, Weight: k.Weight, FullAt: k.FullAt})
	}
	return doc
}
