package core

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/ostrenkiy/bycatch/internal/store"
)

// Stored text (DESIGN section 5, "Text that is stored"). Every text an operation stores
// goes through one of the four functions below, and nowhere else is a text argument
// trimmed or checked. Nothing that reaches the store can therefore carry an escape
// sequence into a terminal or into another session's context; the sanitising writer of
// the command line is the second layer, not the only one.
//
// A field is one of two kinds. A single-line field (a title, an outcome, a name, a
// label, a path, a keyword, the actor and the session) holds no control character at
// all, and no Unicode line or paragraph separator, which would break the line just the
// same. A multi-line field (a why, a done-when, the text of a note, a question or an
// answer, evidence, a reason) holds line breaks and tabs and no other control
// character; CRLF line ends are stored as LF. Surrounding white space is trimmed from
// both kinds. Apart from that the text is the caller's and is stored as written.
//
// Each kind has a size limit, checked here with the rest. A single-line field holds at
// most maxLineChars characters. A multi-line field holds at most storedTextLimit bytes,
// a quarter of the largest value the query connection reads (store.QueryValueLimit):
// query must read every stored text back, and SQLite holds a whole row it sorts (the
// ready view sorts rows of tasks) to that limit too, so a row of several long fields,
// a why and an evidence, has to fit as well. What the engine writes on its own from
// such texts (a merge note, an event's data) is cut to the same limit with the cut mark
// (fitStored, fitData) rather than failing the operation.

const (
	// maxLineChars is the most characters a single-line field holds.
	maxLineChars = 1000
	// storedTextLimit is the most bytes any stored text holds: 256 KiB.
	storedTextLimit = store.QueryValueLimit / 4
)

// isControl reports whether r is a control character: Unicode category Cc, which is C0
// (U+0000 to U+001F), DEL (U+007F) and C1 (U+0080 to U+009F).
func isControl(r rune) bool {
	return r < 0x20 || r >= 0x7f && r <= 0x9f
}

// breaksLine reports whether r ends a line: the line breaks among the control
// characters, and the two separators Unicode has outside them.
func breaksLine(r rune) bool {
	switch r {
	case '\n', '\v', '\f', '\r', 0x85, 0x2028, 0x2029:
		return true
	}
	return false
}

// isOneLine reports whether a text can stand on one line of a listing as it is: no
// control character and no line break of any kind.
func isOneLine(s string) bool {
	return !strings.ContainsFunc(s, func(r rune) bool { return isControl(r) || breaksLine(r) })
}

// oneLine trims a single-line field and checks it. what names the field in the error,
// in the words of the command line ("the title", "--for"); more says where text that
// does not fit on one line belongs.
func oneLine(what, s, more string) (string, error) {
	s = strings.TrimSpace(s)
	for _, r := range s {
		switch {
		case r == '\t' || breaksLine(r):
			return "", usage("%s is one line of text; this one holds %s", what, runeName(r)).Hint("%s", more)
		case isControl(r):
			return "", usage("%s holds %s; it is one line of text, and no control character is ever stored", what, runeName(r)).
				Hint("%s", noControlHint)
		}
	}
	if n := utf8.RuneCountInString(s); n > maxLineChars {
		return "", usage("%s is %d characters long; a field of one line holds at most %d", what, n, maxLineChars).
			Hint("%s", more)
	}
	return s, nil
}

// multiLine trims a multi-line field and checks it: line breaks and tabs are text, any
// other control character is refused. A CRLF line end becomes LF first, so that text
// pasted from a file with such line ends is stored like any other; a carriage return on
// its own is a control character.
func multiLine(what, s string) (string, error) {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
	for _, r := range s {
		if isControl(r) && r != '\n' && r != '\t' {
			return "", usage("%s holds %s; stored text may hold line breaks and tabs and no other control character", what, runeName(r)).
				Hint("%s", noControlHint)
		}
	}
	if len(s) > storedTextLimit {
		return "", usage("%s is %s long; stored text holds at most %s", what, size(len(s)), size(storedTextLimit)).
			Hint("shorten it: keep what the next reader needs, and point to a file in the repository for the rest")
	}
	return s, nil
}

// fitStored cuts a text the engine composed from stored texts, such as a merge note, to
// what a stored text may hold, and marks the cut.
func fitStored(s string) string {
	if len(s) <= storedTextLimit {
		return s
	}
	return cutBytes(s, storedTextLimit-len(cutMark))
}

// fitData returns an event's data, encoded, at most limit bytes long. Data that is longer
// carries the texts of the operation (an evidence, a why that was replaced, criteria):
// the longest strings in it are cut, each to the same length and with the cut mark, as
// little as makes it fit. Encoding can lengthen a text (a line break is two bytes in
// JSON), so the length is found by trying. The keys of an object come out in sorted
// order; readers decode by name.
func fitData(data []byte, limit int) []byte {
	if len(data) <= limit {
		return data
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return data
	}
	longest := 0
	capStrings(v, func(s string) string {
		longest = max(longest, len(s))
		return s
	})
	// The largest cap at which the encoding fits. Encoding is no shorter for a larger
	// cap, so the search is a bisection.
	var best []byte
	lo, hi := 0, longest
	for lo <= hi {
		mid := lo + (hi-lo)/2
		b, err := json.Marshal(capStrings(v, func(s string) string {
			if len(s) <= mid {
				return s
			}
			return cutBytes(s, max(mid-len(cutMark), 0))
		}))
		if err == nil && len(b) <= limit {
			best, lo = b, mid+1
		} else {
			hi = mid - 1
		}
	}
	if best == nil {
		// Only data with no room even for the marks lands here: more than limit bytes of
		// numbers and keys. No operation writes such data.
		return []byte(`{}`)
	}
	return best
}

// capStrings returns a copy of a decoded JSON value with f applied to every string in
// it, keys excepted.
func capStrings(v any, f func(string) string) any {
	switch x := v.(type) {
	case string:
		return f(x)
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[k] = capStrings(e, f)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = capStrings(e, f)
		}
		return out
	}
	return v
}

// noControlHint is the next step for a text that was refused for a control character.
const noControlHint = "write the text without it and run the command again; escape sequences and other control characters are refused so that none can reach a terminal or another session"

// runeName names a character that a field may not hold, for an error.
func runeName(r rune) string {
	switch r {
	case '\n':
		return "a line break"
	case '\r':
		return "a carriage return (U+000D)"
	case '\t':
		return "a tab"
	case 0x1b:
		return "an escape character (U+001B)"
	case 0:
		return "a NUL character (U+0000)"
	case 0x2028, 0x2029:
		return fmt.Sprintf("a line separator (U+%04X)", r)
	}
	return fmt.Sprintf("the control character U+%04X", r)
}

// lineList checks a list of single-line values such as labels: it trims each value,
// drops repeats and keeps the first-seen order, so that the same arguments always store
// the same rows. An empty value is an error. what is the singular noun: "label".
func lineList(what string, vals []string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, v := range vals {
		v, err := oneLine("a "+what, v, "put longer text in the task's why or in a note")
		if err != nil {
			return nil, err
		}
		if v == "" {
			return nil, usage("an empty %s was given", what).Hint("leave the flag out, or give it a value")
		}
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out, nil
}

// textList checks a list of multi-line values such as done-when criteria. An empty
// value is an error.
func textList(what string, vals []string) ([]string, error) {
	out := make([]string, 0, len(vals))
	for _, v := range vals {
		v, err := multiLine("a "+what, v)
		if err != nil {
			return nil, err
		}
		if v == "" {
			return nil, usage("an empty %s was given", what).Hint("leave the flag out, or give it text")
		}
		out = append(out, v)
	}
	return out, nil
}

// personName checks the name of a person given with --for.
func personName(s string) (string, error) {
	return oneLine("--for", s, "give one name, on one line")
}

// cut shortens s to at most max characters, never splitting one, and marks the cut.
func cut(s string, max int) string {
	out, _ := cutMarked(s, max)
	return out
}

func cutMarked(s string, max int) (string, bool) {
	if max < 1 {
		max = 1
	}
	if utf8.RuneCountInString(s) <= max {
		return s, false
	}
	n := 0
	for i := range s {
		if n == max-1 {
			return strings.TrimRight(s[:i], " \t\n\r") + cutMark, true
		}
		n++
	}
	return s, false
}

// line folds text into one line of at most max characters, for event summaries and
// messages: those are printed as they are and must not break a line or carry a control
// character out of a note into someone's terminal.
func line(s string, max int) string {
	s = strings.Map(func(r rune) rune {
		if isControl(r) || breaksLine(r) {
			return ' '
		}
		return r
	}, s)
	return cut(strings.Join(strings.Fields(s), " "), max)
}

// span writes a duration exactly and compactly: 28800 is "8h", 5400 is "1h30m".
func span(sec int64) string {
	if sec <= 0 {
		return "0s"
	}
	var b strings.Builder
	for _, u := range []struct {
		n    int64
		unit string
	}{{86400, "d"}, {3600, "h"}, {60, "m"}, {1, "s"}} {
		if q := sec / u.n; q > 0 {
			fmt.Fprintf(&b, "%d%s", q, u.unit)
			sec -= q * u.n
		}
	}
	return b.String()
}

// about writes a duration to one unit, for "40m ago": readers want the size, not the
// seconds.
func about(sec int64) string {
	switch {
	case sec < 0:
		return "0s"
	case sec < 60:
		return fmt.Sprintf("%ds", sec)
	case sec < 3600:
		return fmt.Sprintf("%dm", sec/60)
	case sec < 2*86400:
		return fmt.Sprintf("%dh", sec/3600)
	default:
		return fmt.Sprintf("%dd", sec/86400)
	}
}

// wallClock writes a time for a message: the hour and minute in UTC, and the day too
// when it is not today.
func wallClock(at, now int64) string {
	t, n := unix(at), unix(now)
	if t.Year() == n.Year() && t.YearDay() == n.YearDay() {
		return t.Format("15:04 UTC")
	}
	return t.Format("Jan 2 15:04 UTC")
}

// short abbreviates a session id for summaries and messages. Harness session ids are
// long random strings; the first eight characters tell sessions apart on a page, and the
// whole id stays in the event's own column.
func short(session string) string {
	if utf8.RuneCountInString(session) <= 12 {
		return session
	}
	n := 0
	for i := range session {
		if n == 8 {
			return session[:i]
		}
		n++
	}
	return session
}

// shellQuote renders text as one argument of a POSIX shell command line, so that a
// command shown in a hint can be pasted and run as it is.
func shellQuote(s string) string {
	if s != "" && strings.IndexFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("_-./:=@%+,", r))
	}) < 0 {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

// refList writes task ids as "T-1, T-2, T-3", at most max of them, then how many more.
func refList(ids []int64, max int) string {
	var b strings.Builder
	for i, id := range ids {
		if i == max {
			fmt.Fprintf(&b, " and %d more", len(ids)-max)
			break
		}
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(ref(id))
	}
	return b.String()
}

// quoted puts stored text into a message or a hint as what it is: one line of at most
// max characters between double quotes, with a quote or a backslash of its own escaped
// as the command line escapes them in a title. Text another session wrote can then not
// end the quotes and go on in the words of the tool.
func quoted(s string, max int) string {
	return `"` + quoteEscaper.Replace(line(s, max)) + `"`
}

var quoteEscaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`)
