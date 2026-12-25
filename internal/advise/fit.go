// Package advise says which home suits a kind of item, and why: what a kind needs, what a
// home offers, and how well the two match (this file; DESIGN section 11, "What makes a
// home fit"). It also looks at what a project uses already, so that init can advise a home
// that is there (look.go).
//
// It advises and decides nothing. The person chooses, also against the advice, and nothing
// here is specific to one project or to one tracker.
package advise

import (
	"strings"

	"github.com/ostrenkiy/bycatch/internal/homes"
)

// Need is what a kind of item needs from its home.
type Need struct {
	Ends    homes.Ending // the least that has to be possible; homes.EndsNever: it must not look over
	Reaches homes.Reader // one of these ways is enough
	OneCopy bool         // "taken" and "done" have to be true in every branch at once
}

// needs are the kinds whose home depends on the tools of a project. The others have theirs
// in the preset: a question waits for its person, a rule loads itself into every session, a
// procedure is a skill, and a plan stays with its change.
var needs = map[string]Need{
	"task":     {Ends: homes.EndsByWork, Reaches: homes.ReachLists, OneCopy: true},
	"idea":     {Ends: homes.EndsByHand, Reaches: homes.ReachLists | homes.ReachPeople, OneCopy: true},
	"decision": {Ends: homes.EndsNever, Reaches: homes.ReachCode},
	"fact":     {Ends: homes.EndsNever, Reaches: homes.ReachCode},
}

// Grade is how well a home suits a kind.
type Grade int

const (
	Poor Grade = iota
	Fair
	Good
)

func (g Grade) String() string { return [...]string{"poor", "fair", "good"}[g] }

// Match compares what a kind needs with what a home offers, and gives the reason in a few
// words: what speaks for the home when it fits, else what it lacks. ok is false for a kind
// whose needs are not known, such as one that a repository added.
func Match(kind string, o homes.Offer) (g Grade, why string, ok bool) {
	n, ok := needs[kind]
	if !ok {
		return Poor, "", false
	}
	var lacks []string
	switch {
	case n.Ends == homes.EndsNever && o.Ends == homes.EndsByWork && !o.Field:
		lacks = append(lacks, "once closed it looks over, although it still holds")
	case n.Ends > o.Ends && o.Ends == homes.EndsByHand:
		lacks = append(lacks, "the work cannot close it there")
	case n.Ends > o.Ends:
		lacks = append(lacks, "nothing there marks it as over")
	}
	if n.Reaches&o.Reaches == 0 {
		if n.Reaches&homes.ReachCode != 0 {
			lacks = append(lacks, "whoever changes the code does not meet it there")
		} else {
			lacks = append(lacks, "no list there shows what is open")
		}
	}
	if n.OneCopy && o.Branches {
		lacks = append(lacks, "every branch has a list of its own")
	}
	switch len(lacks) {
	case 0:
		if n.Ends == homes.EndsNever {
			return Good, "whoever changes the code finds it there, and it is reviewed with the change", true
		}
		return Good, "it can be closed, and everybody sees the same list", true
	case 1:
		return Fair, lacks[0], true
	}
	return Poor, strings.Join(lacks, "; "), true
}
