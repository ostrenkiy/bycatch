// Package home is the contract for the places a sorted leftover goes to: a tracker, a
// decisions file, a doc. The buffer holds an item for hours or days; its home keeps it.
//
// A home does one thing: Send takes an item and returns a pointer to where it went. The
// content lives in the home from then on, and the buffer keeps the pointer alone.
//
// The contract, which hometest.Run holds every adapter to:
//
//   - An item that is sent has the whole shape of a kept item: a kind, a title, an owner,
//     a reason and a date, and for work the way to tell that it is done. A home refuses
//     an item that lacks any of them, in an error that names every part that is missing
//     (Check does that; an adapter calls it first).
//   - A send either puts the whole item into the home and returns a pointer that leads
//     to it, or returns an error and leaves the home as it was. Where the answer of a home
//     can get lost on its way, the error says that the item may be there all the same.
//   - An error says which of two things happened. The home refused the item: it will
//     not take this item as it is, and sending it again unchanged gets the same answer.
//     Or the home could not be reached: the item is fine, and the same send may go
//     through later. Whoever called keeps the item in both cases.
//   - A home says whether an item is safe there as soon as it has arrived (Safety). Where
//     it is safe only later, the home can be asked what became of an item (Checker), and
//     where nobody can tell, it says that. The sender keeps a copy until then. It goes by
//     these answers alone, and not by which home it is.
//   - A home makes no judgement about the item beyond its shape. Which kind goes to
//     which home is the rules file's to say, not the adapter's.
//
// Adapters live in packages below this one. Neither this package nor an adapter starts a process
// or opens a connection: a tool on the network is filled by the agent, with its own tools.
package home

import (
	"context"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Item is a leftover on its way home.
type Item struct {
	Kind  string // what it is: one of the kinds of the rules file
	Title string // one line
	Why   string // the reason it is kept; may run over several lines
	Owner string // who answers for it

	// Noted is when the item was noted. A home whose answer can get lost knows by it which of
	// the things it holds cannot come from an earlier send of this item.
	Noted time.Time

	// Date is the day the item was sorted. A home writes it as a calendar day, in UTC.
	Date time.Time

	// DoneWhen says how to tell that the work is done. NeedsDoneWhen is set for a kind of
	// work, which has to say it; other kinds may leave it empty.
	DoneWhen      string
	NeedsDoneWhen bool

	// PartOf names the larger item that this one belongs to, if there is one. The home writes it
	// as it is, in a line of its own.
	PartOf string

	// Noticed says where the item was noticed: one line that begins with "Noticed " and a day, or
	// nothing. The home writes it as it is, in a line of its own.
	Noticed string

	// To names the place inside the home, for a home that has more than one: the doc a
	// fact goes to. A home with one place ignores it.
	To string
}

// Day is the item's date as a home writes it: 2026-12-22.
func (it Item) Day() string { return it.Date.UTC().Format(time.DateOnly) }

// Pointer says where an item went: the address of an issue, or a file and a line. It is
// all the buffer keeps of a sent item.
type Pointer string

// Home is one place items are sent to.
type Home interface {
	// Send puts the item into the home and returns where it went. The error, when there
	// is one, is an *Error.
	Send(ctx context.Context, it Item) (Pointer, error)

	// Safety says whether an item that arrived can still get lost. It is the same for
	// every item of the home. A home that answers Later is a Checker.
	Safety() Safety
}

// Safety is when an item is safe in a home.
type Safety int

const (
	// Unknown: the home cannot tell what becomes of an item. The sender keeps a copy for a
	// while, for a person who wants it back, and never takes the item for lost.
	Unknown Safety = iota
	// OnArrival: once Send has returned, nothing that happens on this machine loses the item.
	OnArrival
	// Later: something has to happen first, such as a commit. The home is a Checker.
	Later
)

// Checker is a home whose items are safe only later, and which can say what became of one.
type Checker interface {
	Home

	// Trace returns what Look needs to find an item again that Send has just put at p, and
	// one line that says what makes the item safe, for whoever sent it. The trace is stored
	// as it is and read by nobody else.
	Trace(it Item, p Pointer) (trace, next string)

	// Look says what became of items, one answer for each trace. Every brief asks this, so
	// it answers from what is at hand on this machine, at once. A trace that it cannot read,
	// such as one of another home, gets CannotTell.
	Look(ctx context.Context, traces []string) []Standing
}

// Files watches the files of the repository that an agent put an item into by hand. No home
// took the item, so none can be asked about it.
type Files interface {
	// Trace returns what Look needs to find out later whether the change to a file, named
	// by its path in the repository, got lost.
	Trace(file string) string

	// Look answers as Checker.Look does. What the agent wrote is not known, so at most it
	// says that the file stands.
	Look(ctx context.Context, traces []string) []Standing

	// Away reports whether a text that was put into a file is on another branch only, and which.
	// file is its path in the repository, and says tells whether the text of a file has it. trace
	// is what Trace or a Checker gave, or empty where the text was put there on another machine;
	// noted is then the branch to go by. Where nobody can tell, it is not away.
	Away(trace, file, noted string, says func(text string) bool) (branch string, away bool)
}

// Detail is a leftover that is worth keeping and too small for an entry of its own: one line
// under the larger item it belongs to.
type Detail struct {
	Text string    // one line
	Date time.Time // the day it was sorted
}

// MakeDetail puts a title and its reason on one line.
func MakeDetail(title, why string, date time.Time) Detail {
	title, why = strings.Join(strings.Fields(title), " "), strings.Join(strings.Fields(why), " ")
	switch {
	case why == "":
	case strings.HasSuffix(title, ".") || strings.HasSuffix(title, "!") || strings.HasSuffix(title, "?"):
		title += " " + why
	default:
		title += ". " + why
	}
	return Detail{Text: title, Date: date}
}

// Line is the detail as a home writes it, without what makes it an item of a list.
func (d Detail) Line() string { return d.Date.UTC().Format(time.DateOnly) + " · " + d.Text }

// Quiet is a home that has a place for details: out of its lists and out of the way of whoever
// reads the larger item, and there for whoever opens that item or searches the home.
type Quiet interface {
	// Holds reports whether the words name a place of this home. It goes by their form
	// alone: whether the place is there is found out by AddDetail.
	Holds(under string) bool

	// AddDetail adds a detail to the larger item that under names. A detail that is there
	// already is not added again, so a call whose answer got lost can be repeated. What else
	// the item says is left as it is, also where somebody changes it at the same moment. The
	// error, when there is one, is an *Error.
	AddDetail(ctx context.Context, under string, d Detail) (Added, error)
}

// Added is where a detail went.
type Added struct {
	Pointer Pointer
	Under   string // what the larger item is called, where the home knows

	// Trace and Next are those of a Checker, for a home where a detail is safe only later.
	// The trace is one that Files can read.
	Trace, Next string
}

// Entry is something a home holds already, for whoever wants to know before adding to it.
type Entry struct {
	Title   string  `json:"title"`
	Pointer Pointer `json:"pointer"`
}

// Reader is a home that can say what it holds.
type Reader interface {
	// Entries returns the entries, those that are over left out where the home knows. No text
	// of an item goes to the home for this. The error, when there is one, is an *Error.
	Entries(ctx context.Context) ([]Entry, error)
}

// Tester is a home that can show that it works, with a note of its own that it takes out again. A
// home that Bycatch reaches by itself should be one.
type Tester interface {
	// Test puts a note with this title into the home, reads it back from there and takes it out.
	// The error, when there is one, is an *Error. With a note that was made and could not be taken
	// out, Tested says so and there is no error, if it was read back.
	Test(ctx context.Context, title string) (Tested, error)
}

// Tested is what became of a test note.
type Tested struct {
	Site string  // what was reached, by its own name: the repository on GitHub, a folder
	At   Pointer // where the note was
	Left string  // what is left of it, in words; empty when it is gone
}

// Told is an entry with what is written about it, for checks of what a home holds. It is also the
// line of the list that an agent brings from a home that Bycatch cannot read.
type Told struct {
	Entry
	Text     string    `json:"text,omitempty"`      // without the title, and as Markdown where the home has it so
	DoneWhen string    `json:"done_when,omitempty"` // where it stands apart from the text
	Active   bool      `json:"active,omitempty"`    // somebody is at it
	Next     bool      `json:"next,omitempty"`      // a person marked it as what comes next, where the home has such a mark
	Waits    bool      `json:"waits,omitempty"`     // part of it is for a person to decide, where the home has such a mark
	Merge    bool      `json:"merge,omitempty"`     // no item but a change, such as a pull request, that is ready for a person's yes
	LookOn   time.Time `json:"look_on,omitzero"`    // the day somebody looks at it again
	Created  time.Time `json:"created,omitzero"`
	Updated  time.Time `json:"updated,omitzero"` // zero where the home does not know
	Kind     string    `json:"kind,omitempty"`   // of the rules file, where the item says it
	Type     string    `json:"type,omitempty"`   // the home's own word for what it is
}

// Teller is a home that can say what is written about the items it holds.
type Teller interface {
	// Tell returns the open items, and notes on what a reader has to know about them, such as
	// that there are more. The error, when there is one, is an *Error.
	Tell(ctx context.Context) (items []Told, notes []string, err error)
}

// noticedLine is a line that a home wrote from Item.Noticed.
var noticedLine = regexp.MustCompile(`^Noticed \d{4}-\d{2}-\d{2} (?:on branch|at commit|in) `)

// ownerThen is a line with an owner and more behind the name. The full stop of an initial, as in
// "Owner: J. Smith", ends no name.
var ownerThen = regexp.MustCompile(`^Owner: [^·]*?[^.·\s]{2}\.\s+(\S.*)$`)

// Tail reads the last lines that a home writes under an item, such as
// "Owner: ana · sorted 2026-12-24 · kind: task", and returns the text without them and the kind.
// A person may go on after the name: "Owner: ana. It is due on Monday." What follows is text.
func Tail(text string) (rest, kind string) {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	var keep []string
	for _, l := range lines {
		t := strings.TrimSpace(l)
		if noticedLine.MatchString(t) {
			continue
		}
		if !strings.HasPrefix(t, "Owner: ") {
			keep = append(keep, l)
			continue
		}
		if _, k, ok := strings.Cut(t, " · kind: "); ok {
			kind, _, _ = strings.Cut(k, " ")
		} else if m := ownerThen.FindStringSubmatch(t); m != nil {
			keep = append(keep, m[1])
		}
	}
	return strings.TrimSpace(strings.Join(keep, "\n")), kind
}

// Standing is what became of an item in its home.
type Standing int

const (
	CannotTell Standing = iota // the home cannot say: this is never a reason to call it lost
	Safe                       // it is there for good
	Stands                     // it is there, and can still get lost
	NotFound                   // it is not to be found, but may only be on its way
	Lost                       // it is gone
)

// Cause says why a send failed.
type Cause int

const (
	// Refused: the home will not take this item as it is.
	Refused Cause = iota + 1
	// Unreachable: the home could not be reached. The same item may go through later.
	Unreachable
)

func (c Cause) String() string {
	switch c {
	case Refused:
		return "refused"
	case Unreachable:
		return "unreachable"
	}
	return "unknown"
}

// The parts of an item's shape, as Error.Missing names them.
const (
	PartKind     = "kind"
	PartTitle    = "title"
	PartOwner    = "owner"
	PartReason   = "reason"
	PartDate     = "date"
	PartDoneWhen = "done-when"
)

// Error is the error of a send.
type Error struct {
	Cause   Cause
	Message string // one line, without a full stop

	// Missing lists the parts of its shape that a refused item lacks, in the order
	// kind, title, owner, reason, date, done-when. Empty when the refusal has another
	// reason.
	Missing []string

	// Hints say what to do next, most useful first; each is one line.
	Hints []string
}

func (e *Error) Error() string { return e.Message }

// Hint adds a next step and returns the error, for chaining.
func (e *Error) Hint(format string, args ...any) *Error {
	e.Hints = append(e.Hints, fmt.Sprintf(format, args...))
	return e
}

// Refuse is the error of a home that will not take the item as it is.
func Refuse(format string, args ...any) *Error {
	return &Error{Cause: Refused, Message: fmt.Sprintf(format, args...)}
}

// Unreached is the error of a home that could not be reached.
func Unreached(format string, args ...any) *Error {
	return &Error{Cause: Unreachable, Message: fmt.Sprintf(format, args...)}
}

// AsError returns err as an *Error. An error of another type is taken for a home that
// could not be reached: nothing says that the item is at fault.
func AsError(err error) *Error {
	if err == nil {
		return nil
	}
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	return Unreached("%v", err)
}

// IsRefused reports whether err is a home refusing the item.
func IsRefused(err error) bool {
	e := AsError(err)
	return e != nil && e.Cause == Refused
}

// IsUnreachable reports whether err is a home that could not be reached.
func IsUnreachable(err error) bool {
	e := AsError(err)
	return e != nil && e.Cause == Unreachable
}

// Missing lists the parts of its shape that an item lacks.
func Missing(it Item) []string {
	var missing []string
	for _, part := range []struct {
		name string
		gone bool
	}{
		{PartKind, strings.TrimSpace(it.Kind) == ""},
		{PartTitle, strings.TrimSpace(it.Title) == ""},
		{PartOwner, strings.TrimSpace(it.Owner) == ""},
		{PartReason, strings.TrimSpace(it.Why) == ""},
		{PartDate, it.Date.IsZero()},
		{PartDoneWhen, it.NeedsDoneWhen && strings.TrimSpace(it.DoneWhen) == ""},
	} {
		if part.gone {
			missing = append(missing, part.name)
		}
	}
	return missing
}

// Check refuses an item that lacks a part of its shape, naming every part that is
// missing. An adapter calls it before it does anything else.
func Check(it Item) error {
	missing := Missing(it)
	if len(missing) == 0 {
		return nil
	}
	e := Refuse("the item has no %s, and nothing is sent home without it", list(missing))
	e.Missing = missing
	return e
}

// Reachable returns the error of a context that has ended, as a home that could not be
// reached, or nil. An adapter asks before it writes: a send that was called off leaves
// the home as it was.
func Reachable(ctx context.Context) error {
	switch err := ctx.Err(); {
	case err == nil:
		return nil
	case errors.Is(err, context.DeadlineExceeded):
		return Unreached("the send ran out of time before it reached the home")
	default:
		return Unreached("the send was called off before it reached the home")
	}
}

// list joins words into a phrase: "a", "a and b", "a, b and c".
func list(words []string) string {
	if len(words) < 2 {
		return strings.Join(words, "")
	}
	return strings.Join(words[:len(words)-1], ", ") + " and " + words[len(words)-1]
}

// SplitDoc splits the name of a doc, "file.md" or "file.md#Heading", into the file and
// the heading.
func SplitDoc(doc string) (file, heading string) {
	file, heading, _ = strings.Cut(doc, "#")
	return strings.TrimSpace(file), strings.TrimSpace(heading)
}

// IsFolder reports whether a place in the repository is written as a folder, "docs/decisions/",
// where every entry gets a file of its own.
func IsFolder(place string) bool { return strings.HasSuffix(strings.TrimSpace(place), "/") }

// CheckPlace says what is wrong with the name of a place that entries go to, a doc (CheckDoc) or
// a folder of them, "docs/decisions/", or "" when nothing is.
func CheckPlace(place string) string {
	folder, heading, cut := strings.Cut(place, "#")
	if !IsFolder(folder) {
		return CheckDoc(place)
	}
	if cut {
		return "which gives a folder the heading " + ShowWord(strings.TrimSpace(heading)) + ": only a file has headings"
	}
	// The rules for a doc, for one that would lie in the folder.
	return CheckDoc(strings.TrimSuffix(folder, "/") + "/entry.md")
}

// CheckDoc says what is wrong with the name of a doc that an entry is added to,
// "file.md" or "file.md#Heading", or "" when nothing is. The words are the end of a
// sentence: "the path X, which leaves the repository".
//
// A doc is a Markdown file of the repository that people read (CheckPath says what a
// path inside the repository is). It is not any file a session cares to name: where a
// person has allowed it, the command that sends an item home runs without a prompt, and
// through it a session must not be able to add a line to a script, to a settings file,
// or to the instruction files that every later session takes its orders from. Those are written by hand, with
// whatever the harness asks before it lets a session edit a file.
func CheckDoc(doc string) string {
	file, _, _ := strings.Cut(doc, "#")
	if why := CheckPath(file); why != "" {
		return why
	}
	if len(doc) > 400 {
		return "which is longer than a path may be"
	}
	for _, part := range strings.Split(file, "/") {
		if strings.HasPrefix(part, ".") {
			return "which is hidden or lies in a hidden directory: a doc is a file people read"
		}
	}
	base := strings.ToLower(path.Base(file))
	switch path.Ext(base) {
	case ".md", ".markdown":
	default:
		return "which is not a Markdown file: its name ends in .md or .markdown"
	}
	for _, name := range instructionFiles {
		if base == name {
			return "which is an instruction file: what goes there is put there by hand"
		}
	}
	return ""
}

// instructionFiles are the names, in lower case, of the Markdown files that agent
// harnesses read as instructions.
var instructionFiles = []string{
	"agents.md", "agents.override.md", "claude.md", "claude.local.md", "gemini.md", "skill.md", "copilot-instructions.md",
}

// shortName is the form of the second name that Windows can give a file: CLAUDE~1 opens .claude,
// and AGENTS~1.MD opens agents.override.md, so what is checked would not be what is opened.
var shortName = regexp.MustCompile(`~[0-9]+(\.[^.]*)?$`)

// CheckPath says what is wrong with a path as the name of a file inside a repository,
// or "" when nothing is: it has to be relative, written with forward slashes, stay
// inside the repository and outside .git, and name a file.
func CheckPath(file string) string {
	switch {
	case strings.TrimSpace(file) == "":
		return "which names no file"
	case strings.ContainsAny(file, "\r\n\t\x00"):
		return "which is not one line"
	case len(file) > 400:
		return "which is longer than a path may be"
	case strings.Contains(file, `\`):
		return "which is written with backslashes: use forward slashes"
	case path.IsAbs(file) || filepath.IsAbs(file) || filepath.VolumeName(file) != "" || (len(file) > 1 && file[1] == ':'):
		return "which is not relative to the repository root"
	case strings.HasSuffix(file, "/"):
		return "which names a directory"
	case strings.TrimSpace(file) != file:
		return "which has blank space around the file's name"
	}
	for _, part := range strings.Split(file, "/") {
		switch part {
		case "..":
			return "which leaves the repository"
		case "", ".":
			return "which is not a plain path"
		case ".git":
			return "which lies inside .git"
		}
		if shortName.MatchString(part) {
			return "which has a part like NAME~1, the short form that Windows keeps of another name: write the name in full"
		}
	}
	return ""
}
