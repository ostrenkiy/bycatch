package cli

import (
	"strings"
	"unicode"
)

// The helpers in this file are shared by the commands that print text which other sessions and
// people wrote.

// readPlain puts free text that someone else wrote on one line and takes out control
// characters. A reason is printed without quotes, so a line break
// in it could pass for the next line of the output and an escape sequence would reach
// the reader's terminal; titles are quoted instead, which escapes
// both.
func readPlain(s string) string {
	s = oneLine(s)
	if !strings.ContainsFunc(s, unicode.IsControl) {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\t':
			b.WriteByte(' ')
		case unicode.IsControl(r):
			// Dropped. What follows an escape character stays visible, which is enough
			// to tell that something was there.
		default:
			b.WriteRune(r)
		}
	}
	return strings.TrimSpace(b.String())
}

// readFirst returns at most n of the rows; a negative n means all of them.
func readFirst[T any](rows []T, n int) []T {
	if n < 0 || n >= len(rows) {
		return rows
	}
	return rows[:n]
}

// readIndent puts prefix in front of every line of a block of text.
func readIndent(text, prefix string) string {
	if text == "" {
		return ""
	}
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight(prefix+line, " ")
	}
	return strings.Join(lines, "\n") + "\n"
}
