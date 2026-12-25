package loop

import (
	"cmp"
	"slices"
)

// An inbox that nobody answers fills up. So the lists show the items that were noted last, as many as
// the rules file says, and the rest sleep: they ask for nothing, nothing is deleted, and an item
// that fits the file a session works on is looked for among all of them (Fitting). Why, and what
// was tried: docs/decisions/2026-12-25-twenty-notes-are-in-view-and-the-rest-sleep.md

// InView is s with only the items that are in view, and with the number of those that sleep.
// Those that never sleep (awake) can be more than the limit. keep names items of which only the
// caller knows that they must stay, such as a prepared clean-up.
func (l *Loop) InView(s State, keep ...string) State {
	total := len(s.Unsorted) + len(s.Waiting) + len(s.Proposed)
	if l.Rules.InView <= 0 || total <= l.Rules.InView {
		return s
	}
	var others []Entry
	shown := map[int64]bool{}
	for _, list := range [][]Entry{s.Unsorted, s.Waiting, s.Proposed} {
		for _, e := range list {
			if l.awake(e) || slices.Contains(keep, e.Ref) {
				shown[e.ID] = true
			} else {
				others = append(others, e)
			}
		}
	}
	slices.SortStableFunc(others, l.sooner(s))
	for _, e := range others[:min(len(others), max(0, l.Rules.InView-len(shown)))] {
		shown[e.ID] = true
	}
	for _, e := range others {
		if !shown[e.ID] && Serious(e.Why) {
			s.SeriousAsleep++
		}
	}
	// The lists of the caller are left as they are.
	only := func(list []Entry) []Entry {
		out := []Entry{}
		for _, e := range list {
			if shown[e.ID] {
				out = append(out, e)
			}
		}
		return out
	}
	s.Unsorted, s.Waiting, s.Proposed = only(s.Unsorted), only(s.Waiting), only(s.Proposed)
	s.Asleep = total - len(shown)
	s.Stale = 0
	for _, e := range s.Unsorted {
		if e.Stale {
			s.Stale++
		}
	}
	s.Undecided, s.ByAgent = l.undecidedIn(s.Unsorted), l.byAgent(s.Unsorted)
	return s
}

// awake reports whether an item is in view however old it is: a person has said something about it
// that is not carried out yet, something went wrong with it, or the caller's session noted it.
func (l *Loop) awake(e Entry) bool {
	return e.Answer != "" || e.Approved != "" || e.Failure != "" || e.Back != "" || e.Shift != "" ||
		e.Session != "" && e.Session == l.Who.Session
}

// seriousFirst is how many serious notes stand above the newest ones. Without a limit those that
// were solved long ago fill the list, because nobody told Bycatch.
const seriousFirst = 10

// sooner orders the lists of a state: what stays in view, then the newest serious notes, then the
// newest others, and last what an agent advised to leave out.
func (l *Loop) sooner(s State) func(a, b Entry) int {
	newest := func(a, b Entry) int {
		return cmp.Or(b.NotedAt.Compare(a.NotedAt), cmp.Compare(b.ID, a.ID))
	}
	var marked []Entry
	for _, list := range [][]Entry{s.Unsorted, s.Waiting, s.Proposed} {
		for _, e := range list {
			if Serious(e.Why) && !l.awake(e) {
				marked = append(marked, e)
			}
		}
	}
	slices.SortFunc(marked, newest)
	most := seriousFirst
	if l.Rules.InView > 0 {
		most = min(most, (l.Rules.InView+1)/2)
	}
	top := map[int64]bool{}
	for _, e := range marked[:min(len(marked), most)] {
		top[e.ID] = true
	}
	rank := func(e Entry) int {
		switch {
		case l.awake(e):
			return 0
		case top[e.ID]:
			return 1
		case Advice(e.Why) == AdviceDrop:
			return 3
		}
		return 2
	}
	return func(a, b Entry) int { return cmp.Or(cmp.Compare(rank(a), rank(b)), newest(a, b)) }
}
