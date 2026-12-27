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
	slices.SortStableFunc(others, l.sooner)
	for _, e := range others[:min(len(others), max(0, l.Rules.InView-len(shown)))] {
		shown[e.ID] = true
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
	return e.Answer != "" || e.Approved != "" || e.Failure != "" || e.Back != "" || e.Night.Note != "" ||
		e.Session != "" && e.Session == l.Who.Session
}

// sooner orders the items of a state: what stays in view, then the newest, and last what an agent
// advised to leave out.
func (l *Loop) sooner(a, b Entry) int {
	rank := func(e Entry) int {
		switch {
		case l.awake(e):
			return 0
		case Advice(e.Why) == AdviceDrop:
			return 2
		}
		return 1
	}
	return cmp.Or(cmp.Compare(rank(a), rank(b)), b.NotedAt.Compare(a.NotedAt), cmp.Compare(b.ID, a.ID))
}
