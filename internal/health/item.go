// Package health is a linter for backlogs that coding agents write to. It reads a
// backlog through an Adapter, which turns whatever a store keeps into normalized items,
// and reports seven kinds of finding and one score, all by fixed rules: no model call,
// no network call, and nothing written to the store or the working tree.
//
// The package is built to be reused. The report (this work), a block at filing time and
// proposed merges later are three uses of the same two things: an Adapter, which is the
// only code that knows a store's format, and the detector, which only knows items.
// Likely duplicates are ranked through rank.Ranker, the interface v1 reserves, so a
// different ranker can be compared without touching the rules.
package health

import (
	"context"
	"sort"
	"strings"
	"time"
	"unicode"
)

// Status is what a store's own status means, in the four words every store reads into.
type Status string

const (
	Open     Status = "open"     // not started
	Active   Status = "active"   // marked in progress
	Done     Status = "done"     // finished
	Canceled Status = "canceled" // closed without being done: canceled, archived, dropped
)

// Live reports whether an item still asks for work: open or in progress. The findings
// are about live items, and "open items" in the output means these.
func (s Status) Live() bool { return s == Open || s == Active }

// Item is one backlog entry as every store can be read.
type Item struct {
	ID    string
	Title string
	// Body is what is written about the item besides its title and criteria:
	// description, plan, notes. Headings and markers of the store's format are left out.
	Body string
	// Criteria are the statements that say when the item is done, one each.
	Criteria []string
	Status   Status
	// Priority is 1 for the store's top level and grows as urgency falls; 0 when the
	// item has none.
	Priority int
	// Parent and DependsOn name other items by ID, spelled as the adapter spells IDs.
	Parent    string
	DependsOn []string
	Labels    []string
	// Created and Updated are zero when the store does not say.
	Created time.Time
	Updated time.Time
	// Shelved marks an entry the store keeps apart from the backlog proper (a draft).
	// Links to it resolve, and nothing is reported about it.
	Shelved bool
	// NoEnd marks an entry that is not asked when it is done, such as an idea.
	NoEnd bool
}

// Changed is when the item last changed, as far as the store says: the later of its two
// dates, the zero time when it has neither.
func (it Item) Changed() time.Time {
	if it.Updated.After(it.Created) {
		return it.Updated
	}
	return it.Created
}

// Skipped is something an adapter found and could not read as an item.
type Skipped struct {
	What string `json:"what"` // a file or a record, as the store names it
	Why  string `json:"why"`
}

// Backlog is what an adapter returns.
type Backlog struct {
	Store   string // the adapter's name
	Path    string // where it was read from, as shown to the reader
	Items   []Item
	Skipped []Skipped
	// Unchecked are the kinds of finding that this reading says nothing about, each with the
	// reason. They are left out of the score, because no finding would read as "all is well".
	Unchecked map[string]string
	// Suggest gives a store's own words for a fix, usually a command. It may be nil
	// and may return "" for a finding it has nothing better for.
	Suggest func(Finding) string
}

// Adapter reads one kind of store. It is the only place that knows the store's format,
// and it only reads.
type Adapter interface {
	// Name is the word the store is chosen by.
	Name() string
	// Find reports whether dir itself holds a backlog of this store.
	Find(dir string) bool
	// Load reads the backlog that Find saw in dir.
	Load(ctx context.Context, dir string) (*Backlog, error)
}

// LessID orders IDs the way a reader expects: task-9 before task-10, and task-10 before
// task-10.1. Runs of digits compare as numbers, everything else as lower-case text.
func LessID(a, b string) bool {
	x, y := strings.ToLower(a), strings.ToLower(b)
	for x != "" && y != "" {
		dx, dy := digits(x), digits(y)
		if dx > 0 && dy > 0 {
			nx, ny := strings.TrimLeft(x[:dx], "0"), strings.TrimLeft(y[:dy], "0")
			if len(nx) != len(ny) {
				return len(nx) < len(ny)
			}
			if nx != ny {
				return nx < ny
			}
			x, y = x[dx:], y[dy:]
			continue
		}
		if x[0] != y[0] {
			return x[0] < y[0]
		}
		x, y = x[1:], y[1:]
	}
	if x != y {
		return x == ""
	}
	return a < b
}

func digits(s string) int {
	n := 0
	for n < len(s) && s[n] >= '0' && s[n] <= '9' {
		n++
	}
	return n
}

// Words counts the words of a text: runs of letters and digits.
func Words(text string) int {
	n, in := 0, false
	for _, r := range text {
		word := unicode.IsLetter(r) || unicode.IsDigit(r)
		if word && !in {
			n++
		}
		in = word
	}
	return n
}

// sorted returns the items in ID order, each ID once: the first of two items with one
// ID stays and the other is listed as skipped. The input is not changed.
func sorted(b *Backlog) ([]Item, []Skipped) {
	items := append([]Item(nil), b.Items...)
	sort.SliceStable(items, func(i, j int) bool { return LessID(items[i].ID, items[j].ID) })
	skipped := append([]Skipped(nil), b.Skipped...)
	out := items[:0]
	for i, it := range items {
		if i > 0 && it.ID == out[len(out)-1].ID {
			skipped = append(skipped, Skipped{What: it.ID, Why: "a second item with this id"})
			continue
		}
		out = append(out, it)
	}
	return out, skipped
}
