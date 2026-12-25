package cli

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ostrenkiy/bycatch/internal/api"
)

// The helpers in this file give every command the same text shapes (DESIGN section 7):
// a task line is `ID  pN  "title"` followed by facts, a priority raised by inheritance
// reads p3→p0, titles are cut to 80 characters in lists, and times are relative to the
// clock seam. Wording is each command's own; these shapes are not.
//
// The shapes also keep stored text in its place. A field that is one line by definition
// (a title, an outcome, a name, a label, a path, a keyword, an actor, a session) is
// printed on one line whatever it holds, here and in every command file: bare through
// flat, or in quotes through title or quote. A line break inside it can then not pass
// for the next line of the output, nor a tab for the next column. What any other
// character looks like is not decided here: the writer every command prints through
// makes control characters and invisible ones visible (sanitize.go).

// titleWidth is where a title is cut in a list.
const titleWidth = 80

// quote puts s in double quotes for display, on one line: quotes, backslashes, control
// characters and invisible ones are escaped (a line break reads \n, a tab \t),
// everything printable is kept as it is.
func quote(s string) string { return strconv.Quote(s) }

// oneLine folds s onto a single line: every run of white space that holds a line break
// becomes one space, and white space at either end goes. A tab stays: use oneLine for
// text that goes on into quote, where the tab reads \t, and flat for text that is
// printed bare.
func oneLine(s string) string {
	if !strings.ContainsAny(s, "\n\r") {
		return strings.TrimSpace(s)
	}
	lines := strings.FieldsFunc(s, func(r rune) bool { return r == '\n' || r == '\r' })
	kept := lines[:0]
	for _, l := range lines {
		if l = strings.TrimSpace(l); l != "" {
			kept = append(kept, l)
		}
	}
	return strings.Join(kept, " ")
}

// flat renders text that is printed bare on one line: every run of white space that
// holds a line break or a tab becomes one space, and white space at either end goes.
//
// A line break and a tab are the two characters the writer behind every command lets
// through as they are, and the two that would cut a line in two or push what follows
// out of its column; every other control character stays in the text and is printed in
// escaped form. Print every field that is one line by definition through flat (an
// outcome, a name, a label, a path, a keyword, an actor, a session), or in quotes
// through title or quote. It also puts free text on one line where a list has one line
// for it (a reason, the body of a lesson).
func flat(s string) string {
	s = oneLine(s)
	if !strings.Contains(s, "\t") {
		return s
	}
	parts := strings.Split(s, "\t")
	kept := parts[:0]
	for _, part := range parts {
		if part = strings.TrimSpace(part); part != "" {
			kept = append(kept, part)
		}
	}
	return strings.Join(kept, " ")
}

// cut shortens s to at most n characters; a string that was cut ends in "…". It counts
// the characters of s. What s takes on the screen is more when something in it is
// printed in escaped form: cutPrinted counts that.
func cut(s string, n int) string {
	if n <= 0 {
		return ""
	}
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	// By its bytes, so that one that is no rune stays the byte it is.
	end := 0
	for range n - 1 {
		_, size := utf8.DecodeRuneInString(s[end:])
		end += size
	}
	return strings.TrimRight(s[:end], " ") + "…"
}

// cutPrinted shortens s until it prints at most n characters wide (see printedLen); a
// string that was cut ends in "…". For text with nothing in it to escape that is what
// cut does. Use it where a line or a block has a budget on the screen: a character that
// the writer spells out takes four, six or ten places there, and text cut by the count
// of its characters can come out ten times as wide as it was allowed to be.
func cutPrinted(s string, n int) string { return cutToFit(s, n, printedLen) }

// cutToFit returns s if it is at most n wide by the measure width, and else the longest
// start of s that is, with the mark of a cut behind it. width counts at least one for
// every character, and never less for a longer text.
func cutToFit(s string, n int, width func(string) int) string {
	if width(s) <= n {
		return s
	}
	// Where the first runes of s end. No start of more than n runes can fit. A byte
	// that is no rune counts as one, and stays the byte it is.
	ends := make([]int, 0, 16)
	for i := 0; i < len(s) && len(ends) < n; {
		_, size := utf8.DecodeRuneInString(s[i:])
		i += size
		ends = append(ends, i)
	}
	start := func(k int) string {
		if k == 0 {
			return "…"
		}
		return strings.TrimRight(s[:ends[k-1]], " ") + "…"
	}
	// A longer start is never narrower, so the longest that fits is found by halving.
	k := sort.Search(len(ends)+1, func(k int) bool { return width(start(k)) > n })
	if k == 0 {
		return "" // not even the mark fits
	}
	return start(k - 1)
}

// title renders a task title for a list: on one line, cut to 80 characters, in quotes.
// A line break in it becomes a space; a tab, and anything else that is not printable,
// reads as its escape.
//
// The 80 characters are counted as titleLen counts them: a character that is spelt out
// in hexadecimal counts for the places that takes. A title is someone else's text, and
// one made of such characters (an escape character, a zero-width joiner, an invisible
// tag) would otherwise stand ten times as wide as any other in every list it is in,
// and use up what a block of a fixed size has for all its lines.
func title(s string) string {
	return quote(cutToFit(oneLine(s), titleWidth, titleLen))
}

// titleLen is the length a title is cut by: what s takes on the screen between the
// quotes that quote puts around it, with one exception. A character that quote writes
// as a backslash and one more (a quote, a backslash, a tab) counts as the one character
// it is. Text with quotes in it is ordinary, and it is cut where its own eightieth
// character is; the escapes that run to four, six and ten places are the ones that are
// counted in full. So a title prints at most twice 80 wide, and that only if it is
// made of quotes.
func titleLen(s string) int {
	n := printedLen(quote(s)) - len(`""`)
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '"', '\\', '\a', '\b', '\f', '\n', '\r', '\t', '\v':
			n-- // two places for one character
		}
	}
	return n
}

// prio renders a priority. One that inheritance raised shows both ends: p3→p0.
func prio(own, effective int) string {
	if effective < own {
		return fmt.Sprintf("p%d→p%d", own, effective)
	}
	return fmt.Sprintf("p%d", own)
}

// facts joins what is known about a task into the tail of its line, skipping blanks:
// "unblocks T-60 · 3d".
func facts(parts ...string) string {
	kept := parts[:0:0]
	for _, p := range parts {
		if p != "" {
			kept = append(kept, p)
		}
	}
	return strings.Join(kept, " · ")
}

// taskLine renders one task on one line: `T-52  p3→p0  "Bump parser dependency"` and
// then the facts, when there are any, after three spaces.
func taskLine(t api.TaskSummary, fact ...string) string {
	line := t.ID + "  " + prio(t.Priority, t.EffectivePriority) + "  " + title(t.Title)
	if tail := facts(fact...); tail != "" {
		line += "   " + tail
	}
	return line
}

// taskCells is taskLine for a table: the id, the priority and the title as separate
// cells, so that a list of tasks lines up.
func taskCells(t api.TaskSummary, fact ...string) []string {
	return []string{t.ID, prio(t.Priority, t.EffectivePriority), title(t.Title), facts(fact...)}
}

// questionLine renders one question on one line: `Q-7 "Keep v1 API?"  blocks 4`. A
// problem or an approval says so before the text: `Q-12 problem "T-52 bounced 3 times"`.
func questionLine(q api.Question, fact ...string) string {
	line := q.ID
	if q.Kind != "" && q.Kind != api.QuestionKindQuestion {
		line += " " + q.Kind
	}
	line += " " + title(q.Text)
	if tail := facts(fact...); tail != "" {
		line += "  " + tail
	}
	return line
}

// lessonLine renders one lesson on one line: `L-3 gotcha: tests share a clock`.
func lessonLine(l api.Lesson) string {
	return l.ID + " " + l.Kind + ": " + flat(l.Body)
}

// noteLine renders one note with who wrote it and when, relative to now:
// `progress a3f2 5h ago: bisected to commit 4e1f`. Further lines of the body follow as
// they are; indent them with field. The author, a session or an actor, stays on the
// first line whatever it holds.
func noteLine(now time.Time, n api.Note) string {
	who := shortSession(n.Session)
	if who == "" {
		who = flat(n.Actor)
	}
	return n.Kind + " " + who + " " + ago(now, n.CreatedAt) + ": " + strings.TrimSpace(n.Body)
}

// shortSession renders a session id for a line of text. Harness session ids are 36
// characters of UUID; eight identify a session well enough to read, and --json carries
// the whole id. Short ids, such as the fallback wt-1a2b3c4d, stay as they are. A session
// is one line by definition and is printed as one.
//
// The lengths are counted as the id is printed, like a title's. An id is never cut to
// nothing: its first character stays, however wide it prints, so that a line which
// names a session does not come out naming none.
func shortSession(id string) string {
	const keep, longest = 8, 12
	id = flat(id)
	if printedLen(id) <= longest {
		return id
	}
	end := 0
	for end < len(id) {
		_, size := utf8.DecodeRuneInString(id[end:])
		if end > 0 && printedLen(id[:end+size]) > keep {
			break
		}
		end += size
	}
	return id[:end]
}

// plural renders a count with its noun: "1 day", "3 days".
func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

// field renders a labelled line of a brief, "why      Fails about 1 run in 10": the
// label padded to width, then the text, with further lines of the text indented under
// the first.
func field(width int, label, text string) string {
	pad := strings.Repeat(" ", width)
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	var b strings.Builder
	for i, line := range lines {
		if i == 0 {
			b.WriteString(padRight(label, width))
		} else {
			b.WriteString("\n" + pad)
		}
		b.WriteString(line)
	}
	return strings.TrimRight(b.String(), " ")
}

// padRight fills s up with blanks to width characters, as it will be printed (see
// printedLen).
func padRight(s string, width int) string {
	if n := printedLen(s); n < width {
		return s + strings.Repeat(" ", width-n)
	}
	return s
}

// ---------------------------------------------------------------------------------------
// Tables
// ---------------------------------------------------------------------------------------

// maxPad is the widest a table column grows to line cells up. A longer cell runs on
// without widening the column, so one long title does not push every other row's facts
// off the screen.
const maxPad = 40

// table lines rows up in columns separated by two spaces. The last cell of a row is
// never padded and trailing blanks are dropped.
//
// A row is one line. A cell is expected to arrive as one (through title, flat or the
// like); a line break or a tab that is still in it is printed as a space, so that a
// row stays a row and a column a column whatever a command hands in.
//
// A column is as wide as its cells are when printed. The writer behind every command
// spells out what has no place on a terminal (sanitize.go), so a cell that holds such
// a character comes out longer than it went in, and it is that length the columns go
// by: the rows line up on the screen, which is where they are read.
type table struct {
	rows [][]string
}

// inCell replaces what would take a cell off its row or out of its column.
var inCell = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ", "\t", " ")

func (t *table) add(cells ...string) {
	for i, cell := range cells {
		if !strings.ContainsAny(cell, "\n\r\t") {
			continue
		}
		// A copy: the caller's own slice stays as it was.
		cells = append([]string(nil), cells...)
		for j := i; j < len(cells); j++ {
			cells[j] = inCell.Replace(cells[j])
		}
		break
	}
	t.rows = append(t.rows, cells)
}

func (t *table) String() string {
	var widths []int
	for _, row := range t.rows {
		for i, cell := range row {
			if i == len(widths) {
				widths = append(widths, 0)
			}
			if n := printedLen(cell); n > widths[i] && n <= maxPad {
				widths[i] = n
			}
		}
	}
	var b strings.Builder
	for _, row := range t.rows {
		last := len(row) - 1
		for last >= 0 && row[last] == "" {
			last--
		}
		for i := 0; i <= last; i++ {
			if i == last {
				b.WriteString(row[i])
				break
			}
			b.WriteString(padRight(row[i], widths[i]))
			b.WriteString("  ")
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// ---------------------------------------------------------------------------------------
// Times
// ---------------------------------------------------------------------------------------

// age renders how long ago something happened, in its largest unit: "<1m", "40m", "2h",
// "3d". Something dated after now (two machines' clocks) reads as just happened.
func age(now, t time.Time) string {
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "<1m"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d/time.Minute))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d/time.Hour))
	default:
		return fmt.Sprintf("%dd", int(d/(24*time.Hour)))
	}
}

// ago is age as a phrase: "2h ago", or "just now" within the first minute.
func ago(now, t time.Time) string {
	if now.Sub(t) < time.Minute {
		return "just now"
	}
	return age(now, t) + " ago"
}

// span renders a length of time in its two largest units: "8h", "7h52m", "3d", "1d12h".
func span(d time.Duration) string {
	if d < 0 {
		return "-" + span(-d)
	}
	d = d.Truncate(time.Second)
	units := []struct {
		name string
		size time.Duration
	}{{"d", 24 * time.Hour}, {"h", time.Hour}, {"m", time.Minute}, {"s", time.Second}}
	out := ""
	shown := 0
	for _, u := range units {
		n := d / u.size
		d -= n * u.size
		if n == 0 {
			if shown > 0 {
				break // only neighbouring units: "1d5m" would hide that the hours are zero
			}
			continue
		}
		out += fmt.Sprintf("%d%s", n, u.name)
		if shown++; shown == 2 {
			break
		}
	}
	if out == "" {
		return "0s"
	}
	return out
}

// until renders a moment ahead of now as "in 7h52m"; one that has passed reads as ago
// does.
func until(now, t time.Time) string {
	if !t.After(now) {
		return ago(now, t)
	}
	left := t.Sub(now)
	if left < time.Minute {
		return "in <1m"
	}
	return "in " + span(left.Truncate(time.Minute))
}

// clockTime renders a moment as a time of day in UTC, "22:10 UTC", with the date in
// front when it is not today's.
func clockTime(now, t time.Time) string {
	now, t = now.UTC(), t.UTC()
	switch {
	case t.Year() == now.Year() && t.YearDay() == now.YearDay():
		return t.Format("15:04 UTC")
	case t.Year() == now.Year():
		return t.Format("Jan 2 15:04 UTC")
	default:
		return t.Format("2006-01-02 15:04 UTC")
	}
}

// Age, Ago, Until and ClockTime are the helpers above against this invocation's clock.

// Age renders how long ago t was: "3d".
func (c *Context) Age(t time.Time) string { return age(c.Now(), t) }

// Ago renders how long ago t was as a phrase: "2h ago".
func (c *Context) Ago(t time.Time) string { return ago(c.Now(), t) }

// Until renders a moment ahead: "in 7h52m".
func (c *Context) Until(t time.Time) string { return until(c.Now(), t) }

// ClockTime renders a moment as a time of day: "22:10 UTC".
func (c *Context) ClockTime(t time.Time) string { return clockTime(c.Now(), t) }

// shellQuote makes s safe to paste into a shell as one argument, for commands shown in
// suggestions. Plain words stay bare; anything else goes in single quotes.
func shellQuote(s string) string {
	if s == "" {
		return "''"
	}
	plain := true
	for _, r := range s {
		ok := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || strings.ContainsRune("-_./:=@%+,", r)
		if !ok {
			plain = false
			break
		}
	}
	if plain {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
