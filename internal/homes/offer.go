package homes

import "github.com/ostrenkiy/bycatch/internal/home"

// What a home offers, by the questions of DESIGN section 11, "What makes a home fit".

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

// Offer is what a class of homes offers.
type Offer struct {
	Name     string // the class, in words
	Ends     Ending
	Reaches  Reader
	Field    bool        // the state is a field that people add, so an item that has to stay can do without it
	Branches bool        // every branch has a copy of its own, which changes and is reviewed with the code
	OpenTo   string      // who can read it
	Safe     home.Safety // by its nature; of what the agent puts there itself, Bycatch knows only the address
	Together bool        // two branches or people can add at the same moment without a conflict
	Asks     string      // what a program can ask it later
}

// The classes. A tool is judged by its class, whatever its name.
var (
	Tracker = Offer{Name: "an issue tracker", Ends: EndsByWork, Reaches: ReachLists | ReachPeople | ReachSearch,
		OpenTo: "whoever has access to the tracker", Safe: home.OnArrival, Together: true, Asks: "state, owner, labels, dates"}
	Wiki = Offer{Name: "a wiki", Ends: EndsByHand, Reaches: ReachPeople | ReachSearch,
		OpenTo: "whoever has access to the wiki", Safe: home.OnArrival, Together: true, Asks: "owner, last change"}
	Database = Offer{Name: "a database in a wiki, with a status", Ends: EndsByWork, Reaches: ReachLists | ReachPeople | ReachSearch, Field: true,
		OpenTo: "whoever has access to the wiki", Safe: home.OnArrival, Together: true, Asks: "state, owner, last change"}
	File = Offer{Name: "one file in the repository", Ends: EndsNever, Reaches: ReachCode, Branches: true,
		OpenTo: "whoever has the repository", Safe: home.Later, Asks: "the day and the owner in the entry"}
	Folder = Offer{Name: "a folder with one file for each", Ends: EndsNever, Reaches: ReachCode, Branches: true,
		OpenTo: "whoever has the repository", Safe: home.Later, Together: true, Asks: "the day and the owner in the file"}
)
