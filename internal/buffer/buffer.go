// Package buffer is the inbox for what a session leaves behind: a leftover is noted
// here with one fast call, stays until it is sorted, and then leaves. A leftover is
// sorted when it was done on the spot, sent to its home, put in its place by the agent,
// or dropped.
//
// The buffer is a contract (Buffer) with one implementation, a SQLite file beside the
// project's store (Open). The contract, which buffertest.Run holds an implementation to:
//
//   - Only Add creates the buffer. Every other call finds a buffer that does not exist
//     yet empty and leaves it that way: List, Find, Ask and Ends return nothing, Get, Update
//     and Sort say that the item is not there, there are no copies, and EndSession
//     records nothing.
//
//   - Nothing that was added is lost, whoever else writes at the same moment: every
//     Add gets an id of its own, and ids only grow.
//
//   - An item is in the buffer until it is sorted. Sorting it takes its text away and
//     keeps what little says where it went: the outcome, the pointer, the kind, the
//     owner and the times. No history is kept.
//
//   - Where a sort says so (Sorting.Keep), a copy of the text stays behind for a while:
//     the home does not have it for certain yet, or the sort may have been a mistake. A
//     copy goes back into its item (Restore) or is erased (Erase), and the item, with its
//     id, outlives it either way. The buffer erases no copy by itself: when one is no
//     longer needed is decided above it. A copy has an id of its own, new with every sort,
//     so that whoever decided about an earlier one changes nothing.
//
//   - Every item has a key, which no other item has in any buffer: the number of an item is its
//     own in one buffer only. A note without one gets one.
//
//   - Where a note came from (Item.Origin) outlives the sort, but for the lines from around it.
//
//   - An item is sorted once. Sorting or changing it again changes nothing and returns
//     a *SortedError with the item as it was sorted, so a caller can tell a repeat from
//     a contradiction.
//
//   - Ask hands out each item once: the items a session noted and was not asked about,
//     marked as asked in the same step, so that two hooks of one session cannot both
//     ask about the same item.
//
//   - A note that arrives again is not a second item. Its sender gives it a key, and Add
//     returns the item that a note with that key has made, as it is now: also one that was
//     sorted since, so the key outlives the text.
//
//   - A reserved item is changed and sorted by its holder alone (Reserve); for anybody else
//     that changes nothing and returns a *ReservedError. Reading and Ask take no notice of
//     it. A reservation ends with a release, with the sort, or when its time is up, so that
//     a holder that died blocks nobody for long. From then on everybody may change the item,
//     the old holder included, until somebody reserves it anew.
//
// The buffer knows nothing about kinds, homes or rules. It keeps what it is told about
// an item; what a kind means is decided above it.
package buffer

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// The ways an item leaves the buffer.
const (
	Done    = "done"    // it was done on the spot
	Sent    = "sent"    // an adapter sent it to its home
	Placed  = "placed"  // the agent put it in its place and recorded where
	Dropped = "dropped" // it was not worth keeping
)

// Outcomes lists the ways an item leaves the buffer.
var Outcomes = []string{Done, Sent, Placed, Dropped}

// Item is one leftover.
type Item struct {
	ID    int64  `json:"-"`
	Ref   string `json:"id"` // the id as it is typed and printed: B-12
	Title string `json:"title,omitempty"`
	Why   string `json:"why,omitempty"`

	// Kind is what the item is, once somebody said so: when it was noted or when it is
	// sorted. Waits says that it waits for a person and is not a session's to sort.
	Kind  string `json:"kind,omitempty"`
	Waits bool   `json:"waits,omitempty"`

	// What a send needs beyond the title and the reason. It is kept with the item, so
	// that a send that failed is repeated without saying it all again.
	Owner    string `json:"owner,omitempty"`
	DoneWhen string `json:"done_when,omitempty"`
	To       string `json:"to,omitempty"`
	PartOf   string `json:"part_of,omitempty"`

	// Prepared says that everything a send needs was said and a person was to be asked first:
	// together with Waits, the item waits for their yes and not for an answer. Approved is the
	// person who gave it, to sending the item as it stands.
	Prepared bool   `json:"prepared,omitempty"`
	Approved string `json:"approved,omitempty"`

	// Answer is what a person answered, for an item that waited for one.
	Answer string `json:"answer,omitempty"`

	// Who noted it, and when.
	Actor   string    `json:"actor"`
	Session string    `json:"session"`
	NotedAt time.Time `json:"noted_at"`

	// AskedAt is when the session that noted the item was asked to sort it; zero until then.
	AskedAt time.Time `json:"asked_at,omitzero"`

	// Failure is what the last send that failed said, and FailedAt when; a later send
	// that works clears neither, because the item is gone by then.
	Failure  string    `json:"failure,omitempty"`
	FailedAt time.Time `json:"failed_at,omitzero"`

	// Outcome is empty while the item is in the buffer, and one of Outcomes after.
	// Pointer says where a sent or placed item went, and of a dropped one that a person said no
	// to, who that was.
	Outcome  string    `json:"outcome,omitempty"`
	Pointer  string    `json:"pointer,omitempty"`
	SortedAt time.Time `json:"sorted_at,omitzero"`

	// KeptUntil is how long at most a copy of a sorted item's text is kept; zero when
	// there is none. Back says why an item that was sorted is in the buffer again.
	KeptUntil time.Time `json:"kept_until,omitzero"`
	Back      string    `json:"back,omitempty"`

	// By and AnswerBy are the names of the keys that the note, and the answer or the yes, came
	// to a server with. The server says them. Actor, Session and Owner are what the sender says. Empty in
	// an inbox on this machine, and for a key without a name.
	By       string `json:"by,omitempty"`
	AnswerBy string `json:"answer_by,omitempty"`

	// AnsweredAt is when the answer or the yes arrived, by the buffer's own clock.
	AnsweredAt time.Time `json:"answered_at,omitzero"`

	// Origin is where it was noticed.
	Origin Origin `json:"origin,omitzero"`

	// Night is how it stands with the night shift.
	Night Night `json:"night,omitzero"`

	// Key is the item's id beyond this buffer, and Former the number it had in another one that it
	// came from.
	Key    string `json:"key,omitempty"`
	Former string `json:"former,omitempty"`

	// Sealed is the text of a note that was locked before it got here, which only the computers
	// that have the lock can read. Title is then one that gives nothing away, such as "Locked
	// note", and nothing else that can be read about the item is outside Sealed.
	Sealed string `json:"sealed,omitempty"`
}

// Locked reports whether the text of the item is locked.
func (it Item) Locked() bool { return it.Sealed != "" }

// Proposed reports whether the item waits for a person's yes.
func (it Item) Proposed() bool { return it.Waits && it.Prepared }

// Open reports whether the item is still in the buffer.
func (it Item) Open() bool { return it.Outcome == "" }

// Note is a leftover as it is noted.
type Note struct {
	// Key is an id that the sender made for this note, so that it can send the note again
	// when it does not know whether the first one arrived. Empty for a note that is sent once.
	Key string `json:"key,omitempty"`

	Title    string    `json:"title"`
	Why      string    `json:"why,omitempty"`
	Kind     string    `json:"kind,omitempty"`
	Waits    bool      `json:"waits,omitempty"`
	DoneWhen string    `json:"done_when,omitempty"`
	Actor    string    `json:"actor,omitempty"`
	Session  string    `json:"session,omitempty"`
	At       time.Time `json:"at,omitzero"`

	// By is the name of the key it came with (Item.By). A server fills it in, whatever a
	// client sent.
	By string `json:"by,omitempty"`

	Origin Origin `json:"origin,omitzero"`
	Former string `json:"former,omitempty"` // Item.Former
	Sealed string `json:"sealed,omitempty"` // Item.Sealed
}

// Change says what to change about an item that is in the buffer. A nil field stays as
// it is, with two exceptions, which also hold for a client of a server that is too old to know
// of them. A change that says whether the item waits, and not whether it is prepared, leaves it
// not prepared. And a yes is to the item as it was: a change that gives another kind, owner,
// done-when, doc or larger item, and does not say yes itself, takes the yes back. The yes for the
// night shift goes with another done-when, as long as no run has taken the item.
type Change struct {
	Kind     *string `json:"kind,omitempty"`
	Waits    *bool   `json:"waits,omitempty"`
	Owner    *string `json:"owner,omitempty"`
	DoneWhen *string `json:"done_when,omitempty"`
	To       *string `json:"to,omitempty"`
	PartOf   *string `json:"part_of,omitempty"`
	Prepared *bool   `json:"prepared,omitempty"`
	Approved *string `json:"approved,omitempty"` // the empty text takes a yes back
	Answer   *string `json:"answer,omitempty"`

	// Failure records a send that failed, at FailedAt.
	Failure  *string   `json:"failure,omitempty"`
	FailedAt time.Time `json:"failed_at,omitzero"`

	// Night replaces all that is said about the night shift; an empty one ends it. Without it, another
	// done-when or a person's word takes back what was let and not begun.
	Night *Night `json:"night,omitempty"`

	// Again is what a later note of the same matter said. It goes under the reason, and AgainAt is
	// when that was: the item counts as noted then. What a person said yes to was the text before, so
	// it takes a yes back.
	Again   string    `json:"again,omitempty"`
	AgainAt time.Time `json:"again_at,omitzero"`

	// Unask forgets that the item's session was asked about it, so that it is asked
	// about again. An answer does that: the item is news once more.
	Unask bool `json:"unask,omitempty"`

	// AnswerBy is the name of the key that Answer or a yes (Approved) came with, filled in by a
	// server like Note.By. Without either it means nothing.
	AnswerBy string `json:"answer_by,omitempty"`

	// Holder is who changes the item, where it is reserved.
	Holder string `json:"holder,omitempty"`
}

// Says reports whether the change brings a person's word: an answer, or a yes.
func (ch Change) Says() bool { return ch.Answer != nil || ch.Approved != nil && *ch.Approved != "" }

// Sorting says how an item leaves the buffer.
type Sorting struct {
	Outcome string    `json:"outcome"`           // one of Outcomes
	Pointer string    `json:"pointer,omitempty"` // where it went; for Dropped, who said no
	At      time.Time `json:"at,omitzero"`       // when

	// Keep, when set, leaves a copy of the text behind, to be kept until then at most.
	// Trace is stored with it, as it is: what the caller needs to look for the item where
	// it went.
	Keep  time.Time `json:"keep,omitzero"`
	Trace string    `json:"trace,omitempty"`

	// NotWaiting refuses, with ErrWaits, an item that waits for a person: for a sort that
	// nobody asked for. It is looked at in the step that sorts, so nothing comes between.
	NotWaiting bool `json:"not_waiting,omitempty"`

	// Holder is who sorts the item, where it is reserved.
	Holder string `json:"holder,omitempty"`
}

// Kept is the copy of an item that was sorted.
type Kept struct {
	ID    int64     `json:"id"`              // the copy's own id
	Item  Item      `json:"item"`            // the item as it was sorted, with the text it had
	Trace string    `json:"trace,omitempty"` // as the sort gave it
	Until time.Time `json:"until,omitzero"`  // how long to keep it at most

	// Missed is when the item was first looked for and not found; zero when it was not.
	Missed time.Time `json:"missed,omitzero"`

	// Back is set once the text is back in its item, which is then in the buffer again.
	// What is left of the copy then says how the item was sorted; the text of Item is empty.
	Back string `json:"back,omitempty"`
}

// End is the record of one session that closed.
type End struct {
	Session string    `json:"session"`
	Actor   string    `json:"actor"`
	Reason  string    `json:"reason,omitempty"` // what the harness said about the end
	At      time.Time `json:"ended_at"`

	// Left is how many of the items the session noted were still in the buffer.
	Left int `json:"left"`
}

// Buffer holds leftovers until they are sorted.
type Buffer interface {
	// Add notes a leftover and returns it with its id.
	Add(ctx context.Context, n Note) (Item, error)

	// List returns the items in the buffer, oldest first.
	List(ctx context.Context) ([]Item, error)

	// Find returns items in the buffer and sorted ones, oldest first. With no more than a limit to
	// go by it returns ErrFilter.
	Find(ctx context.Context, f Filter) ([]Item, error)

	// Get returns one item, in the buffer or sorted. ErrNotFound when there is none.
	Get(ctx context.Context, id int64) (Item, error)

	// Update changes an item that is in the buffer and returns it.
	Update(ctx context.Context, id int64, ch Change) (Item, error)

	// Reserve keeps an item that is in the buffer for one holder, for as long as d by the
	// buffer's own clock, and returns the item. The holder can reserve it again.
	Reserve(ctx context.Context, id int64, holder string, d time.Duration) (Item, error)

	// Release ends the reservation of a holder. Where that holder has none it does nothing.
	Release(ctx context.Context, id int64, holder string) error

	// Sort takes an item out of the buffer and returns what is kept of it.
	Sort(ctx context.Context, id int64, s Sorting) (Item, error)

	// Kept returns the copies, in the order of their items.
	Kept(ctx context.Context) ([]Kept, error)

	// Missed records when the item of a copy was first not found; the zero time takes
	// that back.
	Missed(ctx context.Context, copy int64, at time.Time) error

	// Restore puts the text of a copy back into its item, which is then in the buffer
	// again under its own id. With a reason, back, the item says why it is there, and the
	// copy goes on saying how it was sorted until it is sorted again; without one nothing
	// is left of the copy.
	Restore(ctx context.Context, copy int64, back string) (Item, error)

	// Erase deletes a copy. The item stays as it is.
	Erase(ctx context.Context, copy int64) error

	// Ask returns the items in the buffer that the session noted and has not been asked
	// about, oldest first, and marks them as asked at the given time. With fewer than
	// min such items it returns none and marks none.
	Ask(ctx context.Context, session string, min int, at time.Time) ([]Item, error)

	// EndSession records that a session closed, and returns the record with the number
	// of items the session left. On a buffer that does not exist it records nothing.
	EndSession(ctx context.Context, e End) (End, error)

	// Ends returns the records of closed sessions, oldest first.
	Ends(ctx context.Context) ([]End, error)

	// Put takes whole items that come from another buffer (All), all of them or none, and returns
	// how many are new. One that is here already, by its key, stays as
	// it is. An item keeps its number, or gets a new one where that is taken (Item.Former).
	Put(ctx context.Context, items []Whole) (added int, err error)

	// Close releases the buffer. The items stay.
	Close() error
}

// ErrNotFound is the error for an id that no item has.
var ErrNotFound = errors.New("no such item in the buffer")

// ErrFilter is the error of a Find that says neither a branch nor a time.
var ErrFilter = errors.New("say which items to find: those of a branch, or those since a time")

// ErrNotKept is the error for a copy that is not there, or that was restored already.
var ErrNotKept = errors.New("no such copy in the buffer")

// ErrWaits is the error of a sort with NotWaiting for an item that waits for a person.
var ErrWaits = errors.New("the item waits for a person")

// SortedError is the error of sorting or changing an item that left the buffer before.
type SortedError struct {
	Item Item // the item as it was sorted
}

func (e *SortedError) Error() string {
	return fmt.Sprintf("%s was sorted before: %s", e.Item.Ref, e.Item.Outcome)
}

// ReservedError is the error of reserving, changing or sorting an item that somebody else
// has reserved.
type ReservedError struct {
	Item  Item      // the item as it is
	Until time.Time // when the reservation runs out at the latest
}

func (e *ReservedError) Error() string {
	return fmt.Sprintf("%s is reserved until %s", e.Item.Ref, e.Until.UTC().Format(time.TimeOnly+" MST"))
}

// ErrHolder is the error of a reservation that does not say for whom it is.
var ErrHolder = errors.New("a reservation needs a holder")

// ErrOutcome is the error for a sorting whose outcome is none of Outcomes.
var ErrOutcome = errors.New("an item leaves the buffer as done, sent, placed or dropped")

// ValidOutcome reports whether s is a way an item leaves the buffer.
func ValidOutcome(s string) bool {
	for _, o := range Outcomes {
		if s == o {
			return true
		}
	}
	return false
}

// idPrefix is the letter of an item's id. Tasks, questions and lessons of the tracker
// have T, Q and L.
const idPrefix = 'B'

// Ref formats an id the one way it is printed: B-12.
func Ref(id int64) string { return string(idPrefix) + "-" + strconv.FormatInt(id, 10) }

// ParseRef reads an id as a person or a session types it: B-12, b-12, B12 or 12.
func ParseRef(s string) (int64, error) {
	t := strings.TrimSpace(s)
	if len(t) > 0 && (t[0] == idPrefix || t[0] == idPrefix+('a'-'A')) {
		t = strings.TrimPrefix(t[1:], "-")
	}
	if t == "" || len(t) > 18 {
		return 0, fmt.Errorf("%q is not the id of a leftover", s)
	}
	for _, c := range t {
		if c < '0' || c > '9' {
			return 0, fmt.Errorf("%q is not the id of a leftover", s)
		}
	}
	n, err := strconv.ParseInt(t, 10, 64)
	if err != nil || n < 1 {
		return 0, fmt.Errorf("%q is not the id of a leftover", s)
	}
	return n, nil
}
