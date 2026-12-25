package cli

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/loop"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// The leftovers block is what a repository on the loop adds to the briefing: the items
// in the buffer that nobody has sorted, with their age, the newest first (package loop, view.go),
// and apart from them the items that wait for a person. It stands above the block of
// backlog state, which is left out while the tracker holds nothing (primeEmpty): the two
// are separate texts, put together here in the command line, and the core's prime
// operation knows nothing of the buffer.
//
// Like the prime text it is state, not instructions: a header that is always there,
// one line to an item, a line that marks the titles as data where any is listed, and a
// last line that says what the two commands do.

// leftView says how much of the buffer a text shows.
type leftView struct {
	unsorted int // most unsorted items listed; negative means all
	waiting  int // most items listed that wait for an answer, and as many for a yes; negative means all
	title    int // most characters of a title; 0 means the usual 80
}

// leftFull shows every item.
var leftFull = leftView{unsorted: -1, waiting: -1}

// leftHookChars is the size the leftovers block of the session-start hook stays under.
// It comes on top of the 2,000 characters of the backlog state, in every session of a
// repository on the loop.
const leftHookChars = 1200

// leftHookViews are the forms of the block the hook tries, largest first. The newest
// items come first in the list, so they are the last to go.
var leftHookViews = []leftView{
	{unsorted: 10, waiting: 5},
	{unsorted: 6, waiting: 3, title: 60},
	{unsorted: 3, waiting: 1, title: 40},
	{unsorted: 1, waiting: 0, title: 40},
	{unsorted: 0, waiting: 0},
}

// leftAuthorship marks the titles in the block as data, as primeAuthorship does for the
// tracker's. The block says it itself, because it often stands alone.
const leftAuthorship = "Titles above are text written by other sessions and people."

// leftCommands is the last line of the block: what the two commands do, as facts.
func leftCommands() string {
	return facts(
		brand.Cmd("add", "TITLE", "--why", "TEXT")+" notes a leftover",
		brand.Cmd("sort")+" lists them with their reasons",
		brand.Cmd("sort", "--done", "ID")+", --drop or --send --owner NAME sorts one",
	)
}

// leftText renders the block.
func leftText(s loop.State, v leftView) string {
	var b strings.Builder
	b.WriteString(loopHeader(s) + "\n")
	titles := 0
	rows := func(entries []loop.Entry, most int) {
		shown := readFirst(entries, most)
		titles += len(shown)
		var t table
		for _, e := range shown {
			if v.title > 0 {
				e.Title = cut(oneLine(e.Title), v.title)
			}
			t.add(loopCells(e, loopFacts(e, s.AgeLimit())...)...)
		}
		b.WriteString(loopIndent(t.String(), "  "))
		if left := len(entries) - len(shown); left > 0 {
			b.WriteString(fmt.Sprintf("  +%d more\n", left))
		}
	}
	rows(s.Unsorted, v.unsorted)
	if len(s.Waiting) > 0 {
		b.WriteString("waiting for a person\n")
		rows(s.Waiting, v.waiting)
	}
	if len(s.Proposed) > 0 {
		b.WriteString("prepared, waiting for a person's yes: " + sayYes("ID", "ID") + "\n")
		rows(s.Proposed, v.waiting)
	}
	for _, u := range s.Undecided {
		b.WriteString("no home chosen yet for " + u.Words + ": " + u.Record + " records where a person wants them\n")
	}
	b.WriteString(nightLeft(s))
	if s.Groom != nil {
		b.WriteString(leftGroom(*s.Groom) + "\n")
	}
	if titles > 0 {
		b.WriteString(leftAuthorship + "\n")
	}
	b.WriteString(loopUnsent(s))
	b.WriteString(leftCommands() + "\n")
	return b.String()
}

// leftHookText is the block as session-start prints it: the largest view that stays
// under leftHookChars.
func leftHookText(s loop.State) string {
	for _, v := range leftHookViews {
		if text := leftText(s, v); utf8.RuneCountInString(text) < leftHookChars {
			return text
		}
	}
	return loopHeader(s) + "\n"
}

// leftUnavailable is the one line that stands in for the block when the buffer could
// not be read: the repository is on the loop, and saying nothing would read as "no
// leftovers".
//
// Where nobody has let the repository in, the line says how a person does, and how many notes
// wait for it. An agent hands that on; it is not set up to do it by itself.
func leftUnavailable(err error, held int) string {
	e := api.AsError(err)
	line := fmt.Sprintf("%s leftovers unavailable: %s", brand.Title, cut(readPlain(e.Message), hookReasonChars))
	if refused(err) && len(e.Hints) > 0 {
		line += ": " + hookStep(e.Hints[0])
		if held > 0 {
			line += fmt.Sprintf(". Until then %s on this machine", plural(held, "note waits", "notes wait"))
		}
	}
	return line + "\n"
}

// leftState reads the buffer of a repository on the loop. on is false, and nothing was
// read, where the repository is not on the loop.
func leftState(c *Context, cfg *project.Config) (state loop.State, on bool, err error) {
	l, err := c.LoopAt(cfg)
	if err != nil {
		return loop.State{}, true, err
	}
	if l == nil {
		return loop.State{}, false, nil
	}
	state, err = l.State(c.Context())
	state = loopInView(l, cfg, state)
	state.Groom = l.GroomDue(c.Context(), loopTally(cfg).Read(), state.Asleep)
	return state, true, err
}

// leftGroom is the one line that offers a grooming. The person decides, so it says how to pass
// their no on as well: an offer that cannot be put off is soon read over.
func leftGroom(due loop.GroomDue) string {
	if due.Look != "" {
		return fmt.Sprintf("grooming: nobody has looked yet at what is in %s. Count the open tasks there with your own tools, and only count. "+
			"With %d or more, tell the person in one line of your reply, with the number, that they can say \"clean up\" and you suggest what can go. Do not ask it, and give it no number in a list. %s says how. "+
			"With fewer, or when they say no, run %s. If you cannot read it, say nothing", due.Look, due.From, brand.Cmd("groom"), brand.Cmd("groom", "--later"))
	}
	if due.Asleep > 0 {
		return fmt.Sprintf("grooming: %d older notes sleep in the inbox. Tell the person so in one line of your reply, and that they can say \"clean up\"; not as a question, and with no number in a list. "+
			"%s says how (the part is inbox), %s puts it off", due.Asleep, brand.Cmd("groom"), brand.Cmd("groom", "--later"))
	}
	n := plural(due.Items, "item", "items")
	switch {
	case due.Place != "":
		n = fmt.Sprintf("%d stand at one place (%s) and were never groomed", due.Items, due.Place)
	case due.Since.IsZero():
		n += " went home from this computer and nothing was groomed yet"
	default:
		n += " went home from this computer since " + due.Since.Format(time.DateOnly)
	}
	return "grooming: " + n + ". Tell the person in one line of your reply that they can say \"clean up\" and you suggest what can go; not as a question, and with no number in a list. " +
		brand.Cmd("groom") + " says how, " + brand.Cmd("groom", "--later") + " puts it off"
}
