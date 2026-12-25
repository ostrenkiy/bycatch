// Package inbox carries the buffer contract (package buffer) over a connection: Hub answers
// its calls from the files of a server, and New returns a buffer that makes them. Each call
// of the contract is one operation with an envelope like the tracker's (package api), so a
// key, a project and every limit of the transport are checked as they are there.
//
// The server only keeps the items. It sends none home and knows no rules: what a kind means,
// and who may settle a question, is decided by the loop on the caller's side.
//
// The package reaches no network. It is handed the line to use (Caller).
package inbox

import (
	"encoding/json"
	"errors"
	"time"

	"github.com/ostrenkiy/bycatch/internal/buffer"
)

// The operations, one for each call of buffer.Buffer.
const (
	opAdd        = "inbox_add"
	opList       = "inbox_list"
	opFind       = "inbox_find"
	opGet        = "inbox_get"
	opUpdate     = "inbox_update"
	opReserve    = "inbox_reserve"
	opRelease    = "inbox_release"
	opSort       = "inbox_sort"
	opKept       = "inbox_kept"
	opMissed     = "inbox_missed"
	opRestore    = "inbox_restore"
	opErase      = "inbox_erase"
	opAsk        = "inbox_ask"
	opEndSession = "inbox_end_session"
	opEnds       = "inbox_ends"
	opPut        = "inbox_put"
)

// Adds reports whether an operation makes a new item, and Grows whether it leaves anything new at
// all behind. A server that shares its disk among people checks their limits before these.
func Adds(op string) bool  { return op == opAdd || op == opPut }
func Grows(op string) bool { return Adds(op) || op == opEndSession }

// Brings is how many unsorted notes an operation that Adds would bring to an inbox with these. The
// operation itself refuses arguments that cannot be read, so here they count as one note.
func Brings(op string, args json.RawMessage, here []buffer.Item) int {
	var a putArgs
	if op != opPut || json.Unmarshal(args, &a) != nil {
		return 1
	}
	there := map[string]bool{}
	for _, it := range here {
		there[it.Key] = true
	}
	n := 0
	for _, w := range a.Items {
		if w.Item.Open() && !there[w.Item.Key] {
			n++
		}
	}
	return n
}

// What each operation takes. The server refuses a field it does not know: an older server
// that passed over a newer guard would do what the caller wanted to rule out. The facts about
// where a note came from are the exception (buffer.Origin).
type (
	noArgs  struct{}
	addArgs struct {
		Note buffer.Note `json:"note"`
	}
	findArgs struct {
		Filter buffer.Filter `json:"filter"`
	}
	idArgs struct {
		ID int64 `json:"id"`
	}
	updateArgs struct {
		ID     int64         `json:"id"`
		Change buffer.Change `json:"change"`
	}
	reserveArgs struct {
		ID     int64  `json:"id"`
		Holder string `json:"holder"`
		ForMS  int64  `json:"for_ms"`
	}
	releaseArgs struct {
		ID     int64  `json:"id"`
		Holder string `json:"holder"`
	}
	sortArgs struct {
		ID      int64          `json:"id"`
		Sorting buffer.Sorting `json:"sorting"`
	}
	missedArgs struct {
		Copy int64     `json:"copy"`
		At   time.Time `json:"at"`
	}
	restoreArgs struct {
		Copy int64  `json:"copy"`
		Back string `json:"back"`
	}
	eraseArgs struct {
		Copy int64 `json:"copy"`
	}
	askArgs struct {
		Session string    `json:"session"`
		Min     int       `json:"min"`
		At      time.Time `json:"at"`
	}
	putArgs struct {
		Items []buffer.Whole `json:"items"`
	}
	endArgs struct {
		End buffer.End `json:"end"`
	}
)

// Reply is what every operation answers with; each fills the part it has.
type Reply struct {
	Item  *buffer.Item  `json:"item,omitempty"`
	Items []buffer.Item `json:"items,omitempty"`
	Kept  []buffer.Kept `json:"kept,omitempty"`
	Added int           `json:"added,omitempty"` // of Items, how many are new
	End   *buffer.End   `json:"end,omitempty"`
	Ends  []buffer.End  `json:"ends,omitempty"`

	// Problem is the error of the contract that the call came to. Such an answer is part of
	// the contract, with the item it is about, and no failure of the server.
	Problem string    `json:"problem,omitempty"`
	Until   time.Time `json:"until,omitzero"` // with problemReserved
}

const (
	problemSorted   = "sorted"
	problemReserved = "reserved"
)

// problems are the errors of the contract that say nothing beyond themselves.
var problems = map[string]error{
	"not_found": buffer.ErrNotFound,
	"not_kept":  buffer.ErrNotKept,
	"waits":     buffer.ErrWaits,
	"outcome":   buffer.ErrOutcome,
	"holder":    buffer.ErrHolder,
	"filter":    buffer.ErrFilter,
}

// asProblem puts an error of the contract into a reply. Any other error stays one.
func asProblem(err error) (Reply, error) {
	var sorted *buffer.SortedError
	if errors.As(err, &sorted) {
		return Reply{Problem: problemSorted, Item: &sorted.Item}, nil
	}
	var held *buffer.ReservedError
	if errors.As(err, &held) {
		return Reply{Problem: problemReserved, Item: &held.Item, Until: held.Until}, nil
	}
	for name, known := range problems {
		if errors.Is(err, known) {
			return Reply{Problem: name}, nil
		}
	}
	return Reply{}, err
}
