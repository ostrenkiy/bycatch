package buffer

import (
	"errors"
	"time"
)

// Night is how an item stands with the night shift: the work that a person lets an agent do on
// it while nobody watches. It is empty for every item that nobody let it have.
//
// Taking an item is a change like any other. Whoever takes one reserves it first, so that two runs
// never take the same.
type Night struct {
	State string `json:"state,omitempty"` // one of NightStates, or empty
	By    string `json:"by,omitempty"`    // the person who said yes

	// At is when they said it, and from the taking on when the item was taken. What came of it
	// does not move it, so that the hours of a night can be counted from it.
	At time.Time `json:"at,omitzero"`

	// Note is where the draft is, or why there is none. It leaves with the sort.
	Note string `json:"note,omitempty"`
}

// The states of an item in the night shift.
const (
	NightLet    = "let"    // a person said yes, and no run has taken it
	NightTaken  = "taken"  // a run works on it, or stopped without a word
	NightDraft  = "draft"  // a draft waits for a person
	NightFailed = "failed" // there is none, and Note says why
)

// NightStates lists them.
var NightStates = []string{NightLet, NightTaken, NightDraft, NightFailed}

// ErrNight is the error for a state that is none.
var ErrNight = errors.New("in the night shift an item is let, taken, a draft or failed")

// ValidNight reports whether s is a state, or the empty one that ends it.
func ValidNight(s string) bool {
	for _, one := range NightStates {
		if s == one {
			return true
		}
	}
	return s == ""
}
