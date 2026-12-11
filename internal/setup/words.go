package setup

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// What init reports is read by a person, in a terminal, line by line. Some of the words
// in a note or an error come from the repository: the name of a file a link leads to, a
// key or a string of a settings file, what a parser says about a file. A repository may
// be someone else's, and a file name may hold line breaks and escape sequences, so such
// words could draw lines of their own into the report, made to look like other actions
// or like next steps. Notes run over several lines by design, so whoever prints them
// cannot take the line breaks out again. The words are therefore made harmless here,
// where they enter a sentence.

// printable reports whether a rune can stand in a line of a report as it is.
func printable(r rune) bool {
	return r != utf8.RuneError && unicode.IsPrint(r)
}

// wordLimit and pathLimit are how many characters of one word from the repository a
// report repeats: of a key, a string or a parser's message, and of a path. A file of a
// megabyte can hold one key that long, and a note that repeated it would bury every
// other line of the report. What is cut off is counted, so that nobody takes the rest
// for the whole.
const (
	wordLimit = 120
	pathLimit = 400
)

// brief cuts a word from the repository down to limit characters.
func brief(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	n := 0
	for i := range s {
		if n == limit {
			return fmt.Sprintf("%s… (%d bytes in all)", s[:i], len(s))
		}
		n++
	}
	return s
}

// shown spells a path that the file system gave: as it is when every character of it
// can be printed, and otherwise in quotes, with the others escaped.
func shown(name string) string {
	name = brief(name, pathLimit)
	for _, r := range name {
		if !printable(r) {
			return strconv.Quote(name)
		}
	}
	return name
}

// quoted spells a key or a string from a file, always in quotes.
func quoted(s string) string { return strconv.Quote(brief(s, wordLimit)) }

// plain spells running text from elsewhere, such as what the system says about a
// failure, on one line: whatever cannot be printed, a line break included, is escaped.
func plain(s string) string {
	s = brief(s, pathLimit)
	var b strings.Builder
	for len(s) > 0 {
		r, size := utf8.DecodeRuneInString(s)
		switch {
		case r == utf8.RuneError && size == 1:
			fmt.Fprintf(&b, `\x%02x`, s[0])
		case printable(r):
			b.WriteRune(r)
		default:
			q := strconv.QuoteRune(r)
			b.WriteString(q[1 : len(q)-1])
		}
		s = s[size:]
	}
	return b.String()
}

// listLimit is how many words from the repository one list in a report names.
const listLimit = 8

// few shortens a list of words to the first listLimit and the number of the rest.
func few(words []string) []string {
	if len(words) <= listLimit {
		return words
	}
	return append(words[:listLimit:listLimit], fmt.Sprintf("%d more", len(words)-listLimit))
}

// listed joins words into a phrase: "a", "a and b", "a, b and c".
func listed(words []string) string {
	if len(words) < 2 {
		return strings.Join(words, "")
	}
	return strings.Join(words[:len(words)-1], ", ") + " and " + words[len(words)-1]
}
