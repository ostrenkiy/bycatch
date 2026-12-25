package cli

import (
	"bytes"
	"fmt"
	"runtime"
	"strings"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/loop"
	"github.com/ostrenkiy/bycatch/internal/project"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

// The look is what a person sees where an agent gets plain text: the net in a terminal
// (brand/README.md). One diamond says how a thing stands, and orange is only ever on what
// was caught.
//
// It is on when stdout is a terminal and a person is calling. An agent, a pipe and --json
// get the plain text, which also holds the instructions that only an agent needs.
//
// Every other text of this package goes to the terminal through the sanitizer, which would
// spell out the escape sequences of a colour as well. So a look has a way of its own
// (output.look), and is safe for another reason: put is the only thing that writes into it,
// and put sanitises the text before it sets it in a style. A title can bring no colour of
// its own.

// mark is a diamond with its colour.
type mark struct{ sign, style string }

// The colours are of the table of 256, which every terminal in use has; Terminal on macOS
// knew no others for years. Both read on a dark and on a light background.
const (
	styleBold  = "1"
	styleQuiet = "2"
	styleBuoy  = "38;5;202"
	styleKelp  = "38;5;30"
)

var (
	markCaught = mark{"◆", styleBuoy}  // noted, not sorted yet
	markWaits  = mark{"◈", styleBuoy}  // only a person can settle it
	markHome   = mark{"◆", styleKelp}  // sent, placed or done
	markEmpty  = mark{"◇", styleQuiet} // dropped, or nothing there
)

// look builds the text for a person.
type look struct {
	b      strings.Builder
	width  int  // columns of the terminal
	colour bool // false with NO_COLOR: the diamonds stay
	old    bool // the classic console of Windows, whose font has no ◈
}

// look returns a look to write into, or nil where the plain text is wanted. who is the
// caller as the configuration resolved it.
func (c *Context) look(who api.Meta) *look {
	if c.JSON || who.Kind != api.KindPerson || c.Env.Get("TERM") == "dumb" {
		return nil
	}
	width := c.app.screen()
	if width <= 0 {
		return nil
	}
	return &look{width: max(width, 40), colour: c.Env.Get("NO_COLOR") == "", old: oldConsole(runtime.GOOS, c.Env.Get)}
}

// oldConsole reports whether this is the classic console of Windows. It draws ◈ as a small
// box with its own font (tried on Windows 11). Windows Terminal and the terminals of editors
// name themselves; one that does not gets the sign that every font has.
func oldConsole(goos string, get func(string) string) bool {
	return goos == "windows" && get("WT_SESSION") == "" && get("TERM_PROGRAM") == "" && get("TERM") == ""
}

// screen is the width of the terminal that stdout is, or 0 where it is none that can show
// a look.
func (a *App) screen() int {
	if a.whole != nil {
		return a.whole.screen()
	}
	if a.Screen != nil {
		return a.Screen()
	}
	return project.Screen(a.Stdout)
}

// show prints the look.
func (c *Context) show(k *look) { c.out.look(k.b.String()) }

// put writes text in a style; none is "".
func (k *look) put(style, text string) {
	var clean bytes.Buffer
	s := newSanitizer(&clean)
	s.Write([]byte(text))
	s.finish()
	if style == "" || !k.colour || clean.Len() == 0 {
		k.b.Write(clean.Bytes())
		return
	}
	// One line at a time: a style that runs over a line break colours the margin of some
	// terminals.
	for i, line := range strings.Split(clean.String(), "\n") {
		if i > 0 {
			k.b.WriteByte('\n')
		}
		if line != "" {
			k.b.WriteString("\x1b[" + style + "m" + line + "\x1b[0m")
		}
	}
}

func (k *look) mark(m mark) {
	if k.old && m == markWaits {
		m.sign = "?"
	}
	k.put(m.style, m.sign)
	k.put("", " ")
}

// fit cuts text to what is left of a line behind a margin.
func (k *look) fit(text string, margin int) string { return cutPrinted(text, k.width-margin) }

// lookFull is how many items get their reason under them, and lookMost how many are listed:
// either way a list fits on a screen of 24 lines.
const (
	lookFull = 7
	lookMost = 15
)

// lookList is the inbox for a person: what waits for them first.
func (k *look) list(l *loop.Loop, s loop.State) {
	waits := append(append([]loop.Entry(nil), s.Proposed...), s.Waiting...)
	listed := len(waits) + len(s.Unsorted)
	all := listed + s.Asleep
	if all == 0 {
		k.mark(markEmpty)
		k.put(styleBold, "Net is empty.")
		k.put("", "\n")
		k.put(styleQuiet, loopUnsent(s))
		return
	}
	k.mark(markCaught)
	k.put(styleBold, fmt.Sprintf("%d in the net", all))
	if n := len(waits); n > 0 {
		k.put("", "   ")
		k.mark(markWaits)
		k.put(styleBold, plural(n, "waits", "wait")+" for you")
	}
	if s.Stale > 0 {
		k.put(styleQuiet, fmt.Sprintf("   %d older than %s", s.Stale, span(s.AgeLimit())))
	}
	if s.Asleep > 0 {
		k.put(styleQuiet, fmt.Sprintf("   %d asleep", s.Asleep))
		if s.SeriousAsleep > 0 {
			k.put("", fmt.Sprintf(", %d of them serious", s.SeriousAsleep))
		}
	}
	k.put("", "\n\n")

	full := listed <= lookFull
	left := lookMost
	group := func(m mark, entries []loop.Entry) {
		for _, e := range readFirst(entries, left) {
			left--
			k.item(l, m, e, full, s.AgeLimit())
		}
	}
	group(markWaits, waits)
	group(markCaught, s.Unsorted)
	if more := listed - lookMost; more > 0 {
		k.put(styleQuiet, fmt.Sprintf("  and %d more: %s | cat\n", more, brand.Cmd("sort")))
	}

	k.put("", "\n")
	k.put(styleQuiet, loopUnsent(s))
	for _, u := range s.Undecided {
		// On two lines in a narrow window: a command that is cut or broken cannot be copied.
		gap := " "
		if len("No home chosen yet for . Choose: ")+len(u.Words)+len(u.Record) > k.width {
			gap = "\n"
		}
		k.put("", "No home chosen yet for "+u.Words+"."+gap+"Choose: "+u.Record+"\n")
	}
	if len(s.Proposed) > 0 {
		k.put(styleQuiet, "Yes or no    ")
		k.put("", brand.Cmd("sort", s.Proposed[0].Ref, "--yes")+", or --no\n")
	}
	if len(s.Waiting) > 0 {
		k.put(styleQuiet, "Answer       ")
		k.put("", brand.Cmd("sort", s.Waiting[0].Ref, "--answer", "TEXT")+"\n")
	}
	if len(s.Unsorted) > 0 {
		k.put(styleQuiet, lookRest(len(waits)))
	}
}

// item is one entry: its title, and its kind, age and reason under it where there is room.
func (k *look) item(l *loop.Loop, m mark, e loop.Entry, full bool, limit time.Duration) {
	const margin = 4
	pad := strings.Repeat(" ", margin+len(e.Ref)+2)
	k.put("", "  ")
	k.mark(m)
	k.put(styleQuiet, e.Ref)
	k.put("", "  ")
	k.put(styleBold, k.fit(flat(e.Title), len(pad)))
	k.put("", "\n")
	if !full {
		return
	}
	about := []string{loopKind(e.Item), loopAge(e)}
	about = append(about, loopFacts(e, limit)...)
	k.put(styleQuiet, pad+k.fit(facts(append(about, readPlain(e.Why))...), len(pad))+"\n")
	more := func(label, text string) {
		if text = readPlain(text); text != "" {
			k.put("", pad+k.fit(label+text, len(pad))+"\n")
		}
	}
	if e.Proposed() {
		more("", lookGoes(l.Rules, e.Item))
	}
	more("answer: ", e.Answer)
	more("came back: ", e.Back)
	if e.Failure != "" {
		more("not sent, and still here: ", e.Failure)
	}
}

// lookGoes is what a yes to a prepared item does.
func lookGoes(r *rules.Rules, it buffer.Item) string {
	var parts []string
	if kind, ok := r.Kind(it.Kind); ok {
		parts = append(parts, "a yes puts it here: "+loopGoes(kind))
	}
	if it.Owner != "" {
		parts = append(parts, "owner "+it.Owner)
	}
	return facts(parts...)
}

// result is the answer to a command about one item: text is the plain answer, whose first
// line begins with "+ " where something was done. The diamond takes the place of the plus,
// and what follows is quiet. An answer that asks for more is left as it is.
func (k *look) result(m mark, text string) {
	rest, done := strings.CutPrefix(text, "+ ")
	if !done {
		k.put("", text)
		return
	}
	first, more, _ := strings.Cut(rest, "\n")
	k.mark(m)
	k.put("", first+"\n")
	k.put(styleQuiet, more)
}

// lookMark says how the item of a result stands now.
func lookMark(res loop.Result) mark {
	switch it := res.Item; {
	case res.Proposed || res.Waits:
		return markWaits
	case it.Open():
		return markCaught
	case it.Outcome == buffer.Dropped:
		return markEmpty
	}
	return markHome
}

// printResult prints the answer to a sort, for whoever is reading.
func (c *Context) printResult(l *loop.Loop, res loop.Result, text string) {
	k := c.look(l.Who)
	if k == nil {
		c.Printf("%s", text)
		return
	}
	k.result(lookMark(res), text)
	c.show(k)
}

// lookRest tells a person that what is not sorted needs nothing from them.
func lookRest(waits int) string {
	these := "these"
	if waits > 0 {
		these = "the rest"
	}
	return "Your agent is asked to sort " + these + " before it stops.\n"
}
