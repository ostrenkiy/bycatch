package cli

import (
	"io"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

// Most of what the command line prints is not its own text. Titles, notes, names,
// outcomes, the cells of a query and the messages of errors were written by other
// sessions and other people, or arrive from a server. That text is data and is printed
// as data (DESIGN section 7): a terminal must never receive an escape sequence that a
// task title carried, and a reader must never be shown text in another order, or less
// text, than is there.
//
// So everything written to stdout and stderr in text mode passes a sanitizer, and the
// JSON document passes escapeJSON. Both make the same runes visible instead of sending
// them as they are:
//
//	C0 controls and DEL        \x1b        every one but newline and tab; a carriage
//	                                       return is \x0d
//	C1 controls                \u0085      U+0080 to U+009F
//	format characters          \u202e      category Cf: the bidi controls, zero-width
//	                           \U000e0041  space and joiners, the byte order mark, the
//	                                       soft hyphen, the invisible tag characters
//	invisible characters       \u2065      what Unicode says is drawn as nothing: code
//	                           \u3164      points set aside for that, the Hangul fillers
//	                                       and three marks
//	Hangul vowels and finals   \u1161      where they are not part of a syllable, and are
//	                                       drawn as nothing
//	line and paragraph         \u2028      U+2028 and U+2029, which some terminals and
//	separator                              most editors treat as a line break
//	bytes that are not UTF-8   \xff        one escape per byte
//	variation selectors        \ufe01      all but U+FE0E and U+FE0F always, and
//	                           \U000e0101  those two where they select no presentation
//
// Everything else is printed unchanged: letters with accents, CJK, symbols, emoji,
// combining marks, and every kind of space that has a width. So is a code point that
// is not assigned and not reserved as invisible: it is drawn as a box, and may be a
// letter of a Unicode newer than this binary knows.
//
// There are no exceptions among the format characters. The zero-width joiner (U+200D)
// is one of them, so an emoji that is a joined sequence prints as its parts with \u200d
// between them, and the non-joiner that Persian and some Indic text use prints as
// \u200c. A rule that told a harmless format character from a harmful one by its
// neighbours would be a table to keep right; this one is a category. --json carries the
// same text exactly, escaped the way JSON escapes.
//
// The variation selectors are invisible marks, and there are 260 of them, so one behind
// each visible character carries a hidden text a byte at a time. Every one is escaped
// but the two that text in a terminal needs: U+FE0E and U+FE0F, which pick the text or
// the emoji presentation of a symbol. Those two are judged by where they stand (see
// styled): they pass directly behind a code point that has a registered presentation
// sequence (presentationBases), and U+FE0F passes in the middle of a keycap (a digit,
// # or *, then U+FE0F, then U+20E3). Everywhere else they are escaped too. The emoji keep
// their colour, and what is left to hide in is one bit behind a symbol that has a
// presentation of each kind.
//
// The escapes are for the eye, not for a parser: a backslash that was in the text is
// printed as it is, so the text `\x1b` and an escaped escape character look alike.

// escapes reports whether r is printed in escaped form.
func escapes(r rune) bool {
	switch {
	case r == '\n' || r == '\t':
		return false
	case r < 0x20 || r == 0x7f: // C0 controls and DEL
		return true
	case r < 0x80:
		return false
	case r <= 0x9f: // C1 controls
		return true
	case r < 0xad: // nothing below the soft hyphen is a format character
		return false
	case r == 0x2028 || r == 0x2029: // line separator, paragraph separator
		return true
	case r == textStyle || r == emojiStyle:
		return false // judged by where it stands: see styled
	}
	return selector(r) || unicode.Is(unicode.Cf, r) || invisible(r)
}

// invisible reports whether r is a code point that Unicode says is drawn as nothing and
// that is no format character. Default_Ignorable_Code_Point is the whole list. Beside the
// format characters it names ranges kept free for invisible characters to come (U+2065,
// U+FFF0 to U+FFF8, most of U+E0000 to U+E0FFF around the tag characters) and a few letters
// and marks: the four Hangul fillers, the combining grapheme joiner and two Khmer inherent
// vowels. Some old or scholarly text uses those, and prints with their escapes in it. A row
// of any of them carries a hidden text as well as tag characters do.
func invisible(r rune) bool {
	// Nearly all text is done here. A test holds this short cut, rune by rune, to the
	// property in the last line.
	switch {
	case r < 0x034f, r > 0x17b5 && r < 0x2065, r > 0x3164 && r < 0xfe00:
		return false
	}
	return unicode.Is(unicode.Other_Default_Ignorable_Code_Point, r)
}

// jamo reports whether r is a Hangul vowel or final that is written behind the letters
// before it. A leading consonant is drawn alone and is not meant; the vowel U+1160 is a
// filler, and always escaped.
func jamo(r rune) bool { return r >= 0x1161 && r <= 0x11ff || r >= 0xd7b0 && r <= 0xd7ff }

func jamoFinal(r rune) bool { return r >= 0x11a8 && r <= 0x11ff || r >= 0xd7cb && r <= 0xd7ff }

// jamoLead reports whether r is a leading consonant that is drawn: the filler U+115F is none.
func jamoLead(r rune) bool { return r >= 0x1100 && r < 0x115f || r >= 0xa960 && r <= 0xa97c }

// openSyllable reports whether r is a whole syllable in one character that has no final.
func openSyllable(r rune) bool { return r >= 0xac00 && r <= 0xd7a3 && (r-0xac00)%28 == 0 }

// joined reports whether the Hangul vowel or final r, standing behind prev2 and prev, is
// part of a syllable and is printed as it is. Anywhere else it is drawn as nothing or
// nearly nothing, and a row of them carries a hidden text.
//
//   - A vowel passes directly behind a leading consonant.
//   - A final passes directly behind such a pair, or behind a syllable without a final.
//
// One of each and no more: Korean in decomposed form, as macOS writes file names, needs no
// other sequence.
func joined(prev2, prev, r rune) bool {
	if !jamoFinal(r) {
		return jamoLead(prev)
	}
	return openSyllable(prev) || jamo(prev) && !jamoFinal(prev) && jamoLead(prev2)
}

// selector reports whether r is a variation selector, as the Unicode property
// Variation_Selector lists them: U+FE00 to U+FE0F, U+E0100 to U+E01EF, and the three
// and one that Mongolian has of its own (U+180B to U+180D, U+180F). A test holds the
// ranges here to the property, rune by rune. All of them are escaped but U+FE0E and
// U+FE0F, which escapes leaves to styled.
func selector(r rune) bool {
	// Two comparisons for nearly all text: what lies between the Mongolian selectors
	// and U+FE00, CJK included, is done after the first line.
	if r < 0xfe00 {
		return r <= 0x180f && r >= 0x180b && r != 0x180e // not the vowel separator, a format character
	}
	return r <= 0xfe0f || (r >= 0xe0100 && r <= 0xe01ef)
}

// The two style selectors, and the mark that ends a keycap.
const (
	textStyle  = 0xfe0e // VARIATION SELECTOR-15: text presentation
	emojiStyle = 0xfe0f // VARIATION SELECTOR-16: emoji presentation
	keycapMark = 0x20e3 // COMBINING ENCLOSING KEYCAP
)

// styleSelector reports whether r is U+FE0E or U+FE0F, the selectors that pass where
// they select a presentation.
func styleSelector(r rune) bool { return r == textStyle || r == emojiStyle }

// keycapBase reports whether r can start a keycap sequence: 0 to 9, # and *.
func keycapBase(r rune) bool { return r >= '0' && r <= '9' || r == '#' || r == '*' }

// waitsForNext reports whether a style selector sel behind prev can be judged only by
// the rune after it: U+FE0F behind a keycap base is part of a keycap, or nothing.
func waitsForNext(prev, sel rune) bool { return sel == emojiStyle && keycapBase(prev) }

// styled reports whether the style selector sel, standing between prev and next,
// selects a presentation and is printed as it is. prev and next are 0 at the ends of
// the text and for bytes that are no rune.
//
//   - Directly behind a code point of presentationBases, the code points that have a
//     registered emoji or text presentation sequence, either selector passes.
//   - U+FE0F passes in the middle of a keycap: a digit, # or *, then U+FE0F, then
//     U+20E3.
//
// Never anywhere else: not behind a letter, a blank, a line break, another selector, or
// anything that is itself escaped.
func styled(prev, sel, next rune) bool {
	if prev < 0x80 {
		return waitsForNext(prev, sel) && next == keycapMark
	}
	return unicode.Is(presentationBases, prev)
}

// runeAt returns the rune that starts data[i:], or 0 when nothing is there or the
// bytes there are no rune.
func runeAt(data []byte, i int) rune {
	r, size := utf8.DecodeRune(data[i:])
	if r == utf8.RuneError && size <= 1 {
		return 0
	}
	return r
}

// runeAtString is runeAt for a string.
func runeAtString(s string, i int) rune {
	r, size := utf8.DecodeRuneInString(s[i:])
	if r == utf8.RuneError && size <= 1 {
		return 0
	}
	return r
}

// runeBefore returns the rune that ends at data[:i], or 0 when nothing is there or the
// bytes there are no rune.
func runeBefore(data []byte, i int) rune {
	r, size := utf8.DecodeLastRune(data[:i])
	if r == utf8.RuneError && size <= 1 {
		return 0
	}
	return r
}

const hexDigits = "0123456789abcdef"

// appendEscaped appends the visible form of r for text: \x1b below U+0080, \u202e up
// to U+FFFF, \U000e0041 beyond.
func appendEscaped(dst []byte, r rune) []byte {
	switch {
	case r < 0x80:
		return appendEscapedByte(dst, byte(r))
	case r <= 0xffff:
		return appendHex4(append(dst, '\\', 'u'), r)
	default:
		return appendHex4(appendHex4(append(dst, '\\', 'U'), r>>16), r&0xffff)
	}
}

// appendEscapedByte appends \xNN: a control character, or a byte that belongs to no
// UTF-8 encoding.
func appendEscapedByte(dst []byte, b byte) []byte {
	return append(dst, '\\', 'x', hexDigits[b>>4], hexDigits[b&0xf])
}

func appendHex4(dst []byte, v rune) []byte {
	return append(dst, hexDigits[v>>12&0xf], hexDigits[v>>8&0xf], hexDigits[v>>4&0xf], hexDigits[v&0xf])
}

// escapedLen is the number of characters appendEscaped appends for r.
func escapedLen(r rune) int {
	switch {
	case r < 0x80:
		return len(`\x1b`)
	case r <= 0xffff:
		return len(`\u202e`)
	default:
		return len(`\U000e0041`)
	}
}

// printedLen returns how many characters s takes up once the writer has printed it:
// one for each rune that passes, and the length of its escape for each rune or byte
// that does not. What is lined up in columns is measured with this and not with the
// count of its runes: a cell with a soft hyphen in it comes out five characters longer
// than it went in, and everything behind it on the row would stand that far off.
//
// s is measured as it prints at the start of a line or behind a blank, which is where
// a cell, a title or a field stands: a variation selector at its very start has
// nothing to select there. At its end, a keycap that is cut off is no keycap.
func printedLen(s string) int {
	n := 0
	prev, prev2 := rune(0), rune(0)
	for i := 0; i < len(s); {
		b := s[i]
		if b < utf8.RuneSelf {
			if escapes(rune(b)) {
				n += escapedLen(rune(b))
			} else {
				n++
			}
			prev2, prev = prev, rune(b)
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == utf8.RuneError && size == 1:
			n += escapedLen(0) // a byte that belongs to no rune: \xNN
			r = 0
		case escapes(r) || (jamo(r) && !joined(prev2, prev, r)) || (styleSelector(r) && !styled(prev, r, runeAtString(s, i+size))):
			n += escapedLen(r)
		default:
			n++
		}
		prev2, prev = prev, r
		i += size
	}
	return n
}

// sanitizer is the writer in front of a terminal. It passes what it is given through,
// with the runes that escapes names replaced by their visible form.
//
// It keeps nothing back but the first bytes of a rune whose rest has not arrived, and a
// U+FE0F behind a digit, # or * that ends a Write: a writer above it (a buffer that
// fills up, a copy in chunks) may cut a rune in two, and the two halves must come out
// as the rune they are; and whether that U+FE0F is the middle of a keycap is told by
// the rune after it. A complete line that goes in comes out at once. It is not safe for
// concurrent use; output serialises its writers.
//
// It remembers two runes, the last it was given, because a variation selector is judged
// by the character in front of it, a Hangul final by two, and those may have come with the
// Write before.
type sanitizer struct {
	w    io.Writer
	held [2*utf8.UTFMax - 2]byte // a U+FE0F that waits for the rune after it, and the start of a rune that was cut off by the end of a Write
	n    int                     // how many bytes of held are in use
	last rune                    // the last rune of the Writes so far; 0 at the start and behind bytes that were none
	prev rune                    // the one before it
	buf  []byte                  // scratch for output that has escapes in it
}

func newSanitizer(w io.Writer) *sanitizer { return &sanitizer{w: w} }

// maxScratch is the largest scratch buffer kept between writes.
const maxScratch = 64 << 10

// Write implements io.Writer. A write that needs no escape is passed on as it is,
// without a copy.
func (s *sanitizer) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	data := p
	if s.n > 0 {
		// The start of a rune is waiting: put it in front of what came now.
		data = make([]byte, 0, s.n+len(p))
		data = append(append(data, s.held[:s.n]...), p...)
		s.n = 0
	}
	out, rest := s.visible(data, false)
	s.n = copy(s.held[:], rest)
	// The last rune is noted here and not where the bytes are walked: kept up to date
	// in that loop, it cost plain text a third of its speed.
	if seen := len(data) - len(rest); seen > 0 {
		s.prev, s.last = twoBefore(data, seen, s.prev, s.last)
	}
	if len(out) == 0 {
		return len(p), nil
	}
	if _, err := s.w.Write(out); err != nil {
		return 0, err
	}
	return len(p), nil
}

// finish writes what is still held, when nothing more will be written. Bytes that
// waited for the rest of a rune that never came are not a rune: each comes out as \xNN.
// A U+FE0F that waited for the end of a keycap has none, and comes out escaped. The
// sanitizer can be written to again afterwards.
func (s *sanitizer) finish() error {
	if s.n == 0 {
		return nil
	}
	data := append([]byte(nil), s.held[:s.n]...)
	out, _ := s.visible(data, true)
	s.n, s.prev, s.last = 0, 0, 0
	_, err := s.w.Write(out)
	return err
}

// visible returns data in its printed form, and the bytes at its end that wait for the
// next Write: the start of a rune and nothing more yet, or a U+FE0F behind a keycap
// base with at most the start of a rune after it (at most six bytes). When final is
// set nothing more will come and nothing is kept back. When nothing has to be escaped
// the result is data itself.
func (s *sanitizer) visible(data []byte, final bool) (out, rest []byte) {
	buf := s.buf[:0]
	last := s.last
	copied := 0 // data[:copied] is in buf; meaningful once changed is set
	changed := false
	escape := func(i int) {
		buf = append(buf, data[copied:i]...)
		changed = true
	}

	i := 0
walk:
	for i < len(data) {
		b := data[i]
		if b < utf8.RuneSelf {
			if (b >= 0x20 && b != 0x7f) || b == '\n' || b == '\t' {
				i++
				continue
			}
			escape(i)
			buf = appendEscapedByte(buf, b)
			i++
			copied = i
			continue
		}
		if !final && !utf8.FullRune(data[i:]) {
			break // the rest of this rune comes with the next Write, or never
		}
		r, size := utf8.DecodeRune(data[i:])
		switch {
		case r == utf8.RuneError && size == 1:
			escape(i)
			buf = appendEscapedByte(buf, b)
			copied = i + size
		case escapes(r):
			escape(i)
			buf = appendEscaped(buf, r)
			copied = i + size
		case jamo(r):
			if prev2, prev := twoBefore(data, i, s.prev, last); !joined(prev2, prev, r) {
				escape(i)
				buf = appendEscaped(buf, r)
				copied = i + size
			}
		case styleSelector(r):
			prev := before(data, i, last)
			if !final && waitsForNext(prev, r) && !utf8.FullRune(data[i+size:]) {
				break walk // a keycap or not: the next Write says
			}
			if !styled(prev, r, runeAt(data, i+size)) {
				escape(i)
				buf = appendEscaped(buf, r)
				copied = i + size
			}
		}
		i += size
	}

	rest = data[i:]
	if !changed {
		return data[:i], rest
	}
	buf = append(buf, data[copied:i]...)
	if cap(buf) <= maxScratch {
		s.buf = buf[:0]
	} else {
		s.buf = nil
	}
	return buf, rest
}

// before returns the rune in front of data[i]: the one before it in data, or last, the
// last of the Write before, when data starts there.
func before(data []byte, i int, last rune) rune {
	if i == 0 {
		return last
	}
	return runeBefore(data, i)
}

// twoBefore returns the two runes in front of data[i]. prev and last are the last two of the
// Write before, for when data starts there.
func twoBefore(data []byte, i int, prev, last rune) (prev2, prev1 rune) {
	if i == 0 {
		return prev, last
	}
	_, size := utf8.DecodeLastRune(data[:i])
	return before(data, i-size, last), runeBefore(data, i)
}

// escapeJSON rewrites a JSON document so that it holds nothing the writer would print
// in escaped form: none of the runes that escapes names, no variation selector that has
// nothing to select and no Hangul part outside a syllable. The document is text on a terminal like any other, and
// it is as that text that a selector is judged: by the character in front of it in the
// document. encoding/json has taken care of the C0 controls and of bytes that are not
// UTF-8; DEL, the C1 controls and the format characters it writes as they are. They can
// only stand inside a string, where \uXXXX means the same rune, so the document decodes
// to the same values as before. A document that needs nothing is returned as it is.
func escapeJSON(doc []byte) []byte {
	i := nextJSONEscape(doc, 0)
	if i < 0 {
		return doc
	}
	out := make([]byte, 0, len(doc)+32)
	for last := 0; ; {
		out = append(out, doc[last:i]...)
		// A byte that is not UTF-8 decodes to the replacement character, which is what
		// the encoder would have made of it. The encoder leaves none; this is the net.
		r, size := utf8.DecodeRune(doc[i:])
		out = appendJSONEscape(out, r)
		last = i + size
		if i = nextJSONEscape(doc, last); i < 0 {
			return append(out, doc[last:]...)
		}
	}
}

// nextJSONEscape returns the index, at or after from, of the first rune of a JSON
// document that escapeJSON rewrites, or -1. Nothing below DEL is its business: outside
// strings that is the syntax of the document, inside them the encoder has escaped it.
func nextJSONEscape(doc []byte, from int) int {
	for i := from; i < len(doc); {
		if doc[i] < 0x7f {
			i++
			continue
		}
		r, size := utf8.DecodeRune(doc[i:])
		if (r == utf8.RuneError && size == 1) || escapes(r) || (jamo(r) && !joinedIn(doc, i, r)) || (styleSelector(r) && !styled(runeBefore(doc, i), r, runeAt(doc, i+size))) {
			return i
		}
		i += size
	}
	return -1
}

// joinedIn is joined for the rune at doc[i].
func joinedIn(doc []byte, i int, r rune) bool {
	prev2, prev := twoBefore(doc, i, 0, 0)
	return joined(prev2, prev, r)
}

// appendJSONEscape appends r as JSON spells an escaped rune: \uXXXX, and a surrogate
// pair beyond U+FFFF.
func appendJSONEscape(dst []byte, r rune) []byte {
	if r > 0xffff {
		hi, lo := utf16.EncodeRune(r)
		return appendHex4(append(appendHex4(append(dst, '\\', 'u'), hi), '\\', 'u'), lo)
	}
	return appendHex4(append(dst, '\\', 'u'), r)
}
