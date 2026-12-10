package core

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// clean trims a text argument. Only surrounding white space goes; the text is the
// caller's and is stored as written.
func clean(s string) string { return strings.TrimSpace(s) }

// isOneLine reports whether a text can stand on one line of a listing: no line break of
// any kind and no control character. Titles, outcomes, tags and names are held to it,
// because they are printed one per line into terminals and into other sessions'
// context, where a stray escape sequence or line break would forge output.
func isOneLine(s string) bool {
	return !strings.ContainsFunc(s, func(r rune) bool {
		return r < 0x20 && r != '\t' || r == 0x7f || r == 0x85 || r == 0x2028 || r == 0x2029
	})
}

// cleanList trims each value, drops repeats and keeps the first-seen order, so that the
// same arguments always store the same rows. It reports an empty value as an error.
func cleanList(what string, vals []string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, v := range vals {
		v = clean(v)
		if v == "" {
			return nil, usage("an empty %s was given", what).Hint("leave the flag out, or give it a value")
		}
		if !isOneLine(v) {
			return nil, usage("a %s must be one line", what).Hint("put longer text in the task's why or in a note")
		}
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out, nil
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
		if r < 0x20 || r == 0x7f || r == 0x85 || r == 0x2028 || r == 0x2029 {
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

func quoted(s string, max int) string {
	return `"` + line(s, max) + `"`
}
