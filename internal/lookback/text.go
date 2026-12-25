package lookback

import (
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Part is as much as an agent takes in with one command.
type Part struct {
	Text string
	// From and To are the times of its oldest and newest message.
	From, To time.Time
}

// The size of a part. Claude Code shows an agent 30,000 characters of what a command prints and
// Codex about 10,000 tokens, which it takes for 40,000 bytes. What does not fit is cut out of the
// middle, so a part stays well below both, with room for its first and last lines.
const (
	partChars = 24_000
	partBytes = 34_000
	// headRoom is what the lines above a message can take, and worth the least room in which a
	// long message is begun.
	headRoom = 1_000
	worth    = 2_000
)

// What is shortened, and to how much. Code and pasted text are long and seldom hold a wish.
const (
	codeLines   = 12
	codeKept    = 4
	pasteLength = 800
	pasteKept   = 400
	// typedLength is for a message of a person without any mark of pasting. Nobody types that much.
	typedLength = 6_000
	typedStart  = 3_000
	typedEnd    = 1_500
)

var (
	fence  = regexp.MustCompile("(?m)^[ \t]*(```|~~~)[^\n]*$")
	pasted = regexp.MustCompile(`(?s)<pasted_content[^>]*>(.*?)</pasted_content[^>]*>`)
	blank  = regexp.MustCompile(`\n[ \t]*(?:\n[ \t]*)+`)
)

// readable drops what no reader needs: control characters, and empty lines after the first.
func readable(text string) string {
	text = strings.ToValidUTF8(strings.ReplaceAll(text, "\r\n", "\n"), "")
	text = strings.Map(func(r rune) rune {
		if r != '\n' && r != '\t' && unicode.IsControl(r) {
			return -1
		}
		return r
	}, text)
	return strings.TrimSpace(blank.ReplaceAllString(text, "\n"))
}

// line puts a name that a record holds on one line.
func line(name string) string { return strings.Join(strings.Fields(readable(name)), " ") }

// shorten cuts long code and long pasted text, and leaves a line in the place that says how much
// is missing.
func shorten(text string, person bool) (short string, cuts int) {
	text = pasted.ReplaceAllStringFunc(text, func(s string) string {
		inner := strings.TrimSpace(pasted.FindStringSubmatch(s)[1])
		if n := utf8.RuneCountInString(inner); n > pasteLength {
			cuts++
			return fmt.Sprintf("(pasted) %s [%d more characters of pasted text left out]", firstRunes(inner, pasteKept), n-pasteKept)
		}
		return "(pasted) " + inner
	})
	var b strings.Builder
	for {
		open := fence.FindStringIndex(text)
		if open == nil {
			break
		}
		mark := strings.TrimSpace(text[open[0]:open[1]])[:3]
		end := -1
		for _, at := range fence.FindAllStringIndex(text[open[1]:], -1) {
			if strings.TrimSpace(text[open[1]+at[0]:open[1]+at[1]]) == mark {
				end = open[1] + at[0]
				break
			}
		}
		if end < 0 {
			break // never closed: it may be anything, so it stays
		}
		lines := strings.Split(strings.Trim(text[open[1]:end], "\n"), "\n")
		b.WriteString(text[:open[1]])
		if len(lines) > codeLines {
			cuts++
			b.WriteString("\n" + strings.Join(lines[:codeKept], "\n") + fmt.Sprintf("\n[%d more lines of code left out]\n", len(lines)-codeKept))
		} else {
			b.WriteString(text[open[1]:end])
		}
		b.WriteString(mark)
		text = text[end+strings.Index(text[end:], mark)+len(mark):]
	}
	b.WriteString(text)
	text = b.String()
	if n := utf8.RuneCountInString(text); person && n > typedLength {
		cuts++
		text = fmt.Sprintf("%s\n[%d characters left out]\n%s", firstRunes(text, typedStart), n-typedStart-typedEnd, lastRunes(text, typedEnd))
	}
	return text, cuts
}

func firstRunes(s string, n int) string {
	for i := range s {
		if n == 0 {
			return s[:i]
		}
		n--
	}
	return s
}

func lastRunes(s string, n int) string {
	i := len(s)
	for ; i > 0 && n > 0; n-- {
		_, size := utf8.DecodeLastRuneInString(s[:i])
		i -= size
	}
	return s[i:]
}

// Tokens estimates how many tokens a model reads for a text: four letters of English to one,
// two of another alphabet, and one for each character of Chinese, Japanese or Korean. A count for
// one model would be no better for the next.
func Tokens(text string) int {
	quarters := 0
	for _, r := range text {
		switch {
		case r < 0x80:
			quarters++
		case unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul):
			quarters += 4
		default:
			quarters += 2
		}
	}
	return (quarters + 3) / 4
}

// split writes the conversations down and cuts them into parts. Every part says of what it shows
// from which day and session it is, also where one goes on from the part before.
func split(conversations []*conversation, zone *time.Location) []Part {
	if zone == nil {
		zone = time.UTC
	}
	var parts []Part
	var b strings.Builder
	var part Part
	chars := 0
	fits := func(s string) bool {
		return chars+utf8.RuneCountInString(s) <= partChars && b.Len()+len(s) <= partBytes
	}
	write := func(s string) {
		b.WriteString(s)
		chars += utf8.RuneCountInString(s)
	}
	finish := func() {
		if b.Len() > 0 {
			part.Text = b.String()
			parts = append(parts, part)
		}
		b.Reset()
		part, chars = Part{}, 0
	}
	for _, c := range conversations {
		day := ""
		head := func(branch string, at time.Time, on bool) string {
			top := "\n== " + at.In(zone).Format("2 Jan 2006") + ", " + c.harness + ", session " + line(c.id)
			if branch = line(branch); branch != "" {
				top += ", branch " + branch
			}
			if on {
				top += ", goes on"
			}
			return top + "\n"
		}
		begun := false
		for _, m := range c.messages {
			at := m.At.In(zone)
			who := "agent"
			if m.Person {
				who = "person"
			}
			text := at.Format("15:04") + " " + who + ": " + m.Text + "\n"
			for text != "" {
				top := ""
				switch today := at.Format("2006-01-02"); {
				case b.Len() == 0 || !begun:
					top, day = head(m.Branch, m.At, begun), today
				case day != today:
					top, day = "-- "+at.Format("2 Jan 2006")+"\n", today
				}
				piece := text
				if !fits(top + text) {
					// A message is only cut when it is too long for a part of its own. Then it
					// begins where there is room, if that is worth it.
					roomChars, roomBytes := partChars-chars-utf8.RuneCountInString(top), partBytes-b.Len()-len(top)
					long := utf8.RuneCountInString(text) > partChars-headRoom || len(text) > partBytes-headRoom
					if b.Len() > 0 && (!long || roomChars < worth || roomBytes < 2*worth) {
						finish()
						continue
					}
					piece = cutAt(text, roomChars, roomBytes)
				}
				write(top + piece)
				begun = true
				if part.From.IsZero() || m.At.Before(part.From) {
					part.From = m.At
				}
				if m.At.After(part.To) {
					part.To = m.At
				}
				text = text[len(piece):]
				if text != "" {
					finish()
				}
			}
		}
	}
	finish()
	return parts
}

// cutAt is the longest beginning of a text within both limits, up to the end of a line if there is
// one in its second half.
func cutAt(text string, chars, bytes int) string {
	piece := firstRunes(text, chars)
	for len(piece) > bytes {
		_, size := utf8.DecodeLastRuneInString(piece)
		piece = piece[:len(piece)-size]
	}
	if i := strings.LastIndexByte(piece, '\n'); i > len(piece)/2 {
		piece = piece[:i+1]
	}
	return piece
}
