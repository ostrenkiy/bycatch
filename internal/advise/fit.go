// Package advise says which home suits a kind of item, and why: what a kind needs, what a
// home offers, and how well the two match (this file; DESIGN section 11, "What makes a
// home fit"). It also looks at what a project uses already, so that init can advise a home
// that is there (look.go).
//
// It advises and decides nothing. The person chooses, also against the advice, and nothing
// here is specific to one project or to one tracker.
package advise

import "strings"

// Ending is how an item ends in a home.
type Ending int

const (
	EndsNever  Ending = iota // it stays as it is until somebody edits or removes it
	EndsByHand               // somebody marks it as over
	EndsByWork               // it has a state, and the work that settles it can close it
)

// Reader is a way an item comes to somebody.
type Reader int

const (
	ReachLists  Reader = 1 << iota // a list of what is open, for whoever looks for work
	ReachPeople                    // a person is told, by a mention or an assignment
	ReachCode                      // whoever changes the code finds it beside the code
	ReachSearch                    // a search in the tool
	ReachStart                     // every session loads it before it starts
	ReachJob                       // it loads when the job matches
)

// Safety is when an item that was added cannot get lost any more.
type Safety int

const (
	SafeOnArrival Safety = iota // as soon as the home has it
	SafeLater                   // once the change is on the main branch, which tq can check
	SafeUnknown                 // tq cannot check
)

// Offer is what a class of homes offers.
type Offer struct {
	Name     string // the class, in words
	Ends     Ending
	Reaches  Reader
	Branches bool   // every branch has a copy of its own, which changes and is reviewed with the code
	OpenTo   string // who can read it
	Safe     Safety
	Together bool   // two branches or people can add at the same moment without a conflict
	Asks     string // what a program can ask it later
}

// The classes. A tool is judged by its class, whatever its name.
var (
	Tracker = Offer{Name: "an issue tracker", Ends: EndsByWork, Reaches: ReachLists | ReachPeople | ReachSearch,
		OpenTo: "whoever has access to the tracker", Safe: SafeOnArrival, Together: true, Asks: "state, owner, labels, dates"}
	Wiki = Offer{Name: "a wiki", Ends: EndsByHand, Reaches: ReachPeople | ReachSearch,
		OpenTo: "whoever has access to the wiki", Safe: SafeOnArrival, Together: true, Asks: "owner, last change"}
	File = Offer{Name: "one file in the repository", Ends: EndsNever, Reaches: ReachCode, Branches: true,
		OpenTo: "whoever has the repository", Safe: SafeLater, Asks: "the day and the owner in the entry"}
	Folder = Offer{Name: "a folder with one file for each", Ends: EndsNever, Reaches: ReachCode, Branches: true,
		OpenTo: "whoever has the repository", Safe: SafeLater, Together: true, Asks: "the day and the owner in the file"}
)

// Need is what a kind of item needs from its home.
type Need struct {
	Ends    Ending // the least that has to be possible; EndsNever: it must not look over
	Reaches Reader // one of these ways is enough
	OneCopy bool   // "taken" and "done" have to be true in every branch at once
}

// needs are the kinds whose home depends on the tools of a project. The others have theirs
// in the preset: a question waits for its person, a rule loads itself into every session, a
// procedure is a skill, and a plan stays with its change.
var needs = map[string]Need{
	"task":     {Ends: EndsByWork, Reaches: ReachLists, OneCopy: true},
	"idea":     {Ends: EndsByHand, Reaches: ReachLists | ReachPeople, OneCopy: true},
	"decision": {Ends: EndsNever, Reaches: ReachCode},
	"fact":     {Ends: EndsNever, Reaches: ReachCode},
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
func Match(kind string, o Offer) (g Grade, why string, ok bool) {
	n, ok := needs[kind]
	if !ok {
		return Poor, "", false
	}
	var lacks []string
	switch {
	case n.Ends == EndsNever && o.Ends == EndsByWork:
		lacks = append(lacks, "once closed it looks over, although it still holds")
	case n.Ends > o.Ends && o.Ends == EndsByHand:
		lacks = append(lacks, "the work cannot close it there")
	case n.Ends > o.Ends:
		lacks = append(lacks, "nothing there marks it as over")
	}
	if n.Reaches&o.Reaches == 0 {
		if n.Reaches&ReachCode != 0 {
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
		if n.Ends == EndsNever {
			return Good, "whoever changes the code finds it there, and it is reviewed with the change", true
		}
		return Good, "it can be closed, and everybody sees the same list", true
	case 1:
		return Fair, lacks[0], true
	}
	return Poor, strings.Join(lacks, "; "), true
}
