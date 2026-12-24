package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

// sanitised runs text through a sanitizer in one Write and returns what came out.
func sanitised(t *testing.T, text string) string {
	t.Helper()
	var out bytes.Buffer
	s := newSanitizer(&out)
	if n, err := s.Write([]byte(text)); n != len(text) || err != nil {
		t.Fatalf("Write(%q) = %d, %v", text, n, err)
	}
	if err := s.finish(); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// DESIGN section 7, "Output": a newline and a tab pass; every other non-printable rune
// is printed in escaped form.
func TestSanitizerEscapes(t *testing.T) {
	tests := []struct {
		name, in, want string
	}{
		{"plain text", "T-41  p1  \"Fix flaky login test\"   2h\n", "T-41  p1  \"Fix flaky login test\"   2h\n"},
		{"a newline and a tab pass", "one\n\ttwo\n", "one\n\ttwo\n"},
		{"an escape sequence", "\x1b[31mred\x1b[0m", `\x1b[31mred\x1b[0m`},
		{"clear the screen", "\x1b[2J\x1b[H", `\x1b[2J\x1b[H`},
		{"an OSC title sequence", "\x1b]0;owned\x07", `\x1b]0;owned\x07`},
		{"a carriage return", "safe\rEVIL", `safe\x0dEVIL`},
		{"a windows line end", "line\r\n", `line\x0d` + "\n"},
		{"the other C0 controls", "\x00\x01\x07\x08\x0b\x0c\x0e\x1a\x1f", `\x00\x01\x07\x08\x0b\x0c\x0e\x1a\x1f`},
		{"delete", "a\x7fb", `a\x7fb`},
		{"C1 controls", "a\u0080b\u0085c\u009bd\u009fe", `a\u0080b\u0085c\u009bd\u009fe`},
		{"a bidi override", "safe \u202eevil", `safe \u202eevil`},
		{"bidi embeddings and isolates", "\u202a\u202b\u202c\u202d\u2066\u2067\u2068\u2069", `\u202a\u202b\u202c\u202d\u2066\u2067\u2068\u2069`},
		{"bidi marks", "\u200e\u200f\u061c", `\u200e\u200f\u061c`},
		{"zero-width characters", "a\u200bb\u200cc\u200dd\u2060e\ufefff", `a\u200bb\u200cc\u200dd\u2060e\ufefff`},
		{"a soft hyphen", "co\u00adoperate", `co\u00adoperate`},
		{"invisible operators", "\u2061\u2062\u2063\u2064", `\u2061\u2062\u2063\u2064`},
		{"line and paragraph separators", "a\u2028b\u2029c", `a\u2028b\u2029c`},
		{"interlinear annotation", "\ufff9\ufffa\ufffb", `\ufff9\ufffa\ufffb`},
		{"tag characters beyond the BMP", "hi\U000e0001\U000e0041\U000e007f", `hi\U000e0001\U000e0041\U000e007f`},
		{"code points reserved as invisible", "a\u2065b\ufff0c\ufff8d", `a\u2065b\ufff0c\ufff8d`},
		{"the reserved ones around the tag characters", "\U000e0000\U000e0002\U000e001f\U000e0080\U000e00ff\U000e01f0\U000e0fff", `\U000e0000\U000e0002\U000e001f\U000e0080\U000e00ff\U000e01f0\U000e0fff`},
		{"other format characters beyond the BMP", "\U000110bd\U0001d173", `\U000110bd\U0001d173`},
		{"bytes that are not UTF-8", "a\xffb\xfec", `a\xffb\xfec`},
		{"a lead byte without its rest", "a\xc3(b", `a\xc3(b`},
		{"a rest without its lead byte", "a\x80\xbfb", `a\x80\xbfb`},
		{"an overlong encoding", "\xc0\xaf", `\xc0\xaf`},
		{"an encoded surrogate", "\xed\xa0\x80", `\xed\xa0\x80`},
		{"beyond the last code point", "\xf4\x90\x80\x80", `\xf4\x90\x80\x80`},
		{"a rune cut off by the end", "ab\xe2\x82", `ab\xe2\x82`},
		{"a backslash stays a backslash", `C:\x1b\u202e`, `C:\x1b\u202e`},

		// Printable text comes out unchanged, whatever the script.
		{"accents", "naïve café, Ångström, Dvořák", "naïve café, Ångström, Dvořák"},
		{"a combining mark", "e\u0301", "e\u0301"},
		{"CJK", "修正ログイン 测试 테스트", "修正ログイン 测试 테스트"},
		{"right-to-left letters", "שלום עולם مرحبا", "שלום עולם مرحبا"},
		{"symbols the output itself uses", "p3→p0 · … — ✓", "p3→p0 · … — ✓"},
		{"an emoji", "ship it 🚀", "ship it 🚀"},
		{"an emoji with a variation selector", "⚠️ careful ❤️", "⚠️ careful ❤️"},
		{"an emoji with a skin tone", "👍🏽", "👍🏽"},
		{"a flag", "🇳🇱", "🇳🇱"},
		{"a keycap", "1️⃣", "1️⃣"},
		{"spaces that have a width", "a\u00a0b\u2003c\u3000d\u202fe", "a\u00a0b\u2003c\u3000d\u202fe"},
		{"the replacement character itself", "a\ufffdb", "a\ufffdb"},
		{"a private-use character", "\ue000", "\ue000"},
		{"invisible letters and marks", "\u3164\u115f\uffa0 a\u034fb", `\u3164\u115f\uffa0 a\u034fb`},
		{"a variation selector beyond the BMP", "\u845b\U000e0100", "\u845b" + `\U000e0100`},
		{"a code point that is neither assigned nor reserved as invisible", "\u0378\U000e1000", "\u0378\U000e1000"},

		// The zero-width joiner is a format character like the others: an emoji that is
		// a joined sequence comes out as its parts, with the joiner visible between them.
		{"an emoji joined by U+200D", "👨\u200d👩\u200d👧", `👨\u200d👩\u200d👧`},
		{"a subdivision flag made of tag characters", "🏴\U000e0067\U000e0062\U000e007f", `🏴\U000e0067\U000e0062\U000e007f`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := sanitised(t, tt.in)
			if got != tt.want {
				t.Errorf("got  %q\nwant %q", got, tt.want)
			}
			// What comes out is plain: valid UTF-8 with nothing left to escape, so a
			// second pass changes nothing.
			if !utf8.ValidString(got) {
				t.Errorf("the output is not UTF-8: %q", got)
			}
			for _, r := range got {
				if escapes(r) {
					t.Errorf("%U reached the output of %q", r, tt.in)
				}
			}
			if again := sanitised(t, got); again != got {
				t.Errorf("a second pass changed %q into %q", got, again)
			}
		})
	}
}

// escapes is the definition: every control character but newline and tab, every format
// character, the two separators that break a line, and every code point that Unicode
// says is drawn as nothing. The fast paths in it must not have moved a boundary.
//
// The last part is what the categories leave out. Unicode keeps the list of what is
// drawn as nothing in a property, Default_Ignorable_Code_Point, and the part of it that
// no category covers (Other_Default_Ignorable_Code_Point) holds a few letters and marks,
// the Hangul fillers among them, and thousands of code points that are not assigned: a
// text made of those is as hidden as one made of tag characters.
func TestEscapesIsTheUnicodeClasses(t *testing.T) {
	reserved := 0
	for r := rune(0); r <= unicode.MaxRune; r++ {
		invisible := unicode.Is(unicode.Other_Default_Ignorable_Code_Point, r)
		// Every variation selector but the two style selectors, which are judged by
		// where they stand (styled).
		vs := unicode.Is(unicode.Variation_Selector, r) && r != 0xfe0e && r != 0xfe0f
		want := (unicode.Is(unicode.Cc, r) && r != '\n' && r != '\t') ||
			unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Zl, r) || unicode.Is(unicode.Zp, r) || invisible || vs
		if got := escapes(r); got != want {
			t.Fatalf("escapes(%U) = %v, want %v", r, got, want)
		}
		if invisible && !unicode.IsPrint(r) {
			reserved++
		}
	}
	if reserved == 0 {
		t.Error("no code point is reserved as invisible: the tables of this Go no longer say which are")
	}
	// The ones the design names, spelt out.
	for _, r := range []rune{0x00, 0x1b, '\r', 0x7f, 0x80, 0x9f, 0x202e, 0x2066, 0x200b, 0x200d, 0xfeff, 0x2028, 0x2029, 0xe0001,
		0xfe00, 0xfe0d, 0xe0100, 0xe01ef, 0x180b, 0x180d, 0x180f} {
		if !escapes(r) {
			t.Errorf("escapes(%U) = false", r)
		}
	}
	// The reserved ones: one alone, a row after the specials, and what lies around the
	// tag characters and the variation selectors in their plane.
	for _, r := range []rune{0x2065, 0xfff0, 0xfff8, 0xe0000, 0xe0002, 0xe001f, 0xe0080, 0xe00ff, 0xe01f0, 0xe0fff} {
		if !escapes(r) {
			t.Errorf("escapes(%U) = false", r)
		}
	}
	// Invisible and assigned: the Hangul fillers, the combining grapheme joiner and two Khmer
	// inherent vowels.
	for _, r := range []rune{0x115f, 0x1160, 0x3164, 0xffa0, 0x034f, 0x17b4, 0x17b5} {
		if !escapes(r) {
			t.Errorf("escapes(%U) = false", r)
		}
	}
	// The two style selectors and the Hangul vowels and finals are not escaped as a class
	// but by where they stand (styled, joined). And not assigned but not invisible either:
	// drawn as a box, and perhaps a letter of a newer Unicode.
	for _, r := range []rune{0xfe0e, 0xfe0f, 0x1161, 0x11a8, 0xd7b0, 0xd7cb, 0x0378, 0xffff, 0xe1000, 0x10ffff, 0xe000} {
		if escapes(r) {
			t.Errorf("escapes(%U) = true", r)
		}
	}
	for _, r := range []rune{'\n', '\t', ' ', '~', 0xa0, 'é', '日', '🚀', 0xfe0f, 0x0301, 0xfffd} {
		if escapes(r) {
			t.Errorf("escapes(%U) = true", r)
		}
	}
}

// selector is the Unicode property Variation_Selector, and escapes names every one of
// them but the two style selectors.
func TestSelectorIsTheUnicodeProperty(t *testing.T) {
	n := 0
	for r := rune(0); r <= unicode.MaxRune; r++ {
		want := unicode.Is(unicode.Variation_Selector, r)
		if got := selector(r); got != want {
			t.Fatalf("selector(%U) = %v, want %v", r, got, want)
		}
		if !want {
			continue
		}
		n++
		if escapes(r) == styleSelector(r) || !unicode.IsMark(r) {
			t.Errorf("%U is a variation selector and escapes says %v, IsMark %v; want an escaped mark, unless it is U+FE0E or U+FE0F", r, escapes(r), unicode.IsMark(r))
		}
	}
	if n != 260 {
		t.Errorf("%d variation selectors, want the 260 of Unicode: 16, 240 and the four of Mongolian", n)
	}
}

// A variation selector can carry hidden data, one per visible character. So only the
// two style selectors pass, and only where they select a presentation: directly behind
// a code point with a registered emoji or text presentation sequence, or in the middle
// of a keycap. Every other selector is escaped wherever it stands.
func TestSelectorsPassOnlyWhereTheySelect(t *testing.T) {
	tests := []struct {
		name, in, want string
	}{
		// What text uses.
		{"an emoji with its presentation selector", "done \u2764\ufe0f and \u2702\ufe0f", "done \u2764\ufe0f and \u2702\ufe0f"},
		{"a text presentation selector", "arrow \u2194\ufe0e", "arrow \u2194\ufe0e"},
		{"a keycap", "step 1\ufe0f\u20e3, then #\ufe0f\u20e3 and *\ufe0f\u20e3", "step 1\ufe0f\u20e3, then #\ufe0f\u20e3 and *\ufe0f\u20e3"},
		{"an emoji beyond the BMP", "\U0001f3f3\ufe0f", "\U0001f3f3\ufe0f"},
		{"a joined emoji keeps its selector and shows its joiner", "\u2764\ufe0f\u200d\U0001f525", "\u2764\ufe0f" + `\u200d` + "\U0001f525"},
		{"copyright as an emoji", "\u00a9\ufe0f", "\u00a9\ufe0f"},
		{"a wavy dash", "\u3030\ufe0f", "\u3030\ufe0f"},

		// What carries a hidden text: one selector behind each letter of a word.
		{"a selector behind each letter", "w\ufe0fo\ufe0er\ufe00d\U000e0100s\u180b", "w" + `\ufe0f` + "o" + `\ufe0e` + "r" + `\ufe00` + "d" + `\U000e0100` + "s" + `\u180b`},
		{"a selector behind each letter of a word that is not ASCII", "\u00e9\ufe0f\u00e8\ufe0e\u65e5\ufe0f", "\u00e9" + `\ufe0f` + "\u00e8" + `\ufe0e` + "\u65e5" + `\ufe0f`},
		{"a run behind a letter", "Fix\ufe01\ufe02\U000e0155", `Fix\ufe01\ufe02\U000e0155`},
		{"one behind ASCII punctuation", "done.\ufe0f \"\ufe0e", `done.\ufe0f "\ufe0e`},
		{"at the start of the text", "\ufe0fx", `\ufe0fx`},
		{"at the start of a line", "a\n\ufe0f", "a\n" + `\ufe0f`},
		{"behind a blank", "a \ufe0f\t\ufe0f\u00a0\ufe0f", "a " + `\ufe0f` + "\t" + `\ufe0f` + "\u00a0" + `\ufe0f`},
		{"a second one behind a character that takes one", "\u2764\ufe0f\ufe0f\ufe0e", "\u2764\ufe0f" + `\ufe0f\ufe0e`},
		{"behind a combining mark", "e\u0301\ufe0f", "e\u0301" + `\ufe0f`},
		{"behind something that is itself spelt out", "\u202e\ufe0f\x1b\ufe0f", `\u202e\ufe0f\x1b\ufe0f`},
		{"behind a byte that is no rune", "\xff\ufe0f", `\xff\ufe0f`},
		{"behind a letter that is not ASCII", "\u00e9\ufe0f \u65e5\ufe0e \u3042\ufe0f", "\u00e9" + `\ufe0f ` + "\u65e5" + `\ufe0e ` + "\u3042" + `\ufe0f`},
		{"behind a symbol with no presentation sequence", "\u2229\ufe0f", "\u2229" + `\ufe0f`},

		// A digit, # or * takes U+FE0F only as the middle of a keycap.
		{"a digit with a selector and no keycap mark", "1\ufe0f 2\ufe0fx #\ufe0e", "1" + `\ufe0f` + " 2" + `\ufe0f` + "x #" + `\ufe0e`},
		{"a keycap with the text selector", "1\ufe0e\u20e3", "1" + `\ufe0e` + "\u20e3"},
		{"a keycap mark behind a letter", "a\ufe0f\u20e3", "a" + `\ufe0f` + "\u20e3"},
		{"a digit at the very end", "x 1\ufe0f", "x 1" + `\ufe0f`},

		// The other selectors, wherever they stand: the variants of a zero, of a
		// mathematical symbol, of an ideograph, of a Mongolian letter.
		{"a zero with a stroke", "0\ufe00", "0" + `\ufe00`},
		{"a mathematical variant", "\u2229\ufe00", "\u2229" + `\ufe00`},
		{"an ideographic variation sequence", "\u845b\U000e0100\u57ce", "\u845b" + `\U000e0100` + "\u57ce"},
		{"a compatibility variant of an ideograph", "\u4e0d\ufe00", "\u4e0d" + `\ufe00`},
		{"a Mongolian letter with a free variation selector", "\u1820\u180b", "\u1820" + `\u180b`},
		{"selectors behind an emoji that takes U+FE0F", "\u2764\ufe00\ufe0d", "\u2764" + `\ufe00\ufe0d`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := sanitised(t, tt.in)
			if got != tt.want {
				t.Errorf("got  %+q\nwant %+q", got, tt.want)
			}
			if again := sanitised(t, got); again != got {
				t.Errorf("a second pass changed %+q into %+q", got, again)
			}
			if n := utf8.RuneCountInString(got); printedLen(tt.in) != n {
				t.Errorf("printedLen = %d, the writer prints %d characters", printedLen(tt.in), n)
			}
			// The same text in a JSON document: escaped where the writer would escape
			// it, so that the writer has nothing left to do, and the same value.
			doc, err := encodeJSON(tt.in, "")
			if err != nil {
				t.Fatal(err)
			}
			escaped := string(escapeJSON(doc))
			if again := sanitised(t, escaped); again != escaped {
				t.Errorf("the writer would change the document %+q into %+q", escaped, again)
			}
			var before, after string
			if err := json.Unmarshal(doc, &before); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal([]byte(escaped), &after); err != nil || after != before {
				t.Errorf("the document %+q decodes to %+q (%v), want %+q", escaped, after, err, before)
			}
			if before != strings.ToValidUTF8(tt.in, "\ufffd") {
				t.Errorf("the document decodes to %+q, want the original %+q", before, tt.in)
			}
		})
	}

	// The character in front may have come with the Write before, whole or in pieces,
	// and the keycap mark behind may come with the Write after.
	var out bytes.Buffer
	w := newSanitizer(&out)
	for _, part := range []string{"\u2764", "\ufe0f", "\ufe0f", " 1", "\ufe0f", "\u20e3 a", "\ufe0f", "\xe2\x9d", "\xa4\xef\xb8", "\x8f", "\xe2", "\ufe0f",
		" 2", "\ufe0f", "\xe2\x83", "\xa3", " 3", "\ufe0f", "x", " 4\ufe0f", "\xe2"} {
		w.Write([]byte(part))
	}
	w.finish()
	w.Write([]byte("5\ufe0f"))
	w.finish()
	want := "\u2764\ufe0f" + `\ufe0f` + " 1\ufe0f\u20e3 a" + `\ufe0f` + "\u2764\ufe0f" + `\xe2\ufe0f` +
		" 2\ufe0f\u20e3 3" + `\ufe0f` + "x 4" + `\ufe0f\xe2` + "5" + `\ufe0f`
	if got := out.String(); got != want {
		t.Errorf("in pieces:\n got  %+q\n want %+q", got, want)
	}
}

// presentationBases is the table it says it is: the Unicode of the Go this is built
// with, no ASCII, and only code points that are assigned and printed. styled lets a
// style selector stand behind those and, for a keycap, behind a digit, # or * alone.
func TestStyledFollowsThePresentationTable(t *testing.T) {
	if unicode.Version != "17.0.0" {
		t.Errorf("Go's Unicode is %s and presentationBases follows emoji-variation-sequences.txt of 17.0: update the table to the file of %s", unicode.Version, unicode.Version)
	}
	n := 0
	for prev := rune(0); prev <= unicode.MaxRune; prev++ {
		in := unicode.Is(presentationBases, prev)
		if in {
			n++
			if prev < 0x80 || !unicode.IsPrint(prev) || escapes(prev) {
				t.Errorf("%U is in the table and is ASCII, not printed or escaped", prev)
			}
		}
		for _, sel := range []rune{0xfe0e, 0xfe0f} {
			if got := styled(prev, sel, 'x'); got != in {
				t.Fatalf("styled(%U, %U, 'x') = %v, want %v", prev, sel, got, in)
			}
		}
	}
	// emoji-variation-sequences.txt of 17.0 names 371 code points; twelve are the keycap
	// bases of ASCII, which the table leaves out.
	if n != 371-12 {
		t.Errorf("the table holds %d code points, want 359", n)
	}
	for _, prev := range "0123456789#*" {
		if !styled(prev, 0xfe0f, 0x20e3) || styled(prev, 0xfe0e, 0x20e3) || styled(prev, 0xfe0f, 0) {
			t.Errorf("behind %q only U+FE0F followed by U+20E3 passes", prev)
		}
	}
}

// corpus is text with every kind of rune in it: what passes, what is escaped, in every
// encoded length, and bytes that are no rune at all.
const corpus = "plain é 日本 🚀 \x1b[31m \u0085 \u202e \u200d \U000e0041 \xff \xe2\x82 tail\n\ttab ⚠️ 👨\u200d👩 \r" +
	" 1\ufe0f\u20e3 x\ufe01\ufe02 \u845b\U000e0100\U000e0101 \xff\ufe0f é\ufe00 end"

// A rune that is split across two Write calls, or across any number of them, comes out
// as the rune it is.
func TestSanitizerSplitWrites(t *testing.T) {
	want := sanitised(t, corpus)

	write := func(parts ...string) string {
		t.Helper()
		var out bytes.Buffer
		s := newSanitizer(&out)
		for _, p := range parts {
			if n, err := s.Write([]byte(p)); n != len(p) || err != nil {
				t.Fatalf("Write(%q) = %d, %v", p, n, err)
			}
		}
		if err := s.finish(); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}

	// Every way to cut the text in two.
	for i := 0; i <= len(corpus); i++ {
		if got := write(corpus[:i], corpus[i:]); got != want {
			t.Fatalf("cut at byte %d:\n got  %q\n want %q", i, got, want)
		}
	}
	// Every way to cut it in three.
	for i := 0; i <= len(corpus); i++ {
		for j := i; j <= len(corpus); j++ {
			if got := write(corpus[:i], corpus[i:j], corpus[j:]); got != want {
				t.Fatalf("cut at bytes %d and %d:\n got  %q\n want %q", i, j, got, want)
			}
		}
	}
	// One byte at a time.
	bytewise := make([]string, len(corpus))
	for i := 0; i < len(corpus); i++ {
		bytewise[i] = corpus[i : i+1]
	}
	if got := write(bytewise...); got != want {
		t.Errorf("byte by byte:\n got  %q\n want %q", got, want)
	}
	// With empty writes in between, which change nothing.
	if got := write("", corpus[:7], "", "", corpus[7:], ""); got != want {
		t.Errorf("with empty writes:\n got  %q\n want %q", got, want)
	}
}

// writeLog records each Write it receives.
type writeLog struct {
	writes []string
	fail   error
}

func (w *writeLog) Write(p []byte) (int, error) {
	if w.fail != nil {
		return 0, w.fail
	}
	w.writes = append(w.writes, string(p))
	return len(p), nil
}

// The sanitizer keeps nothing back but the start of a rune whose rest has not come: a
// line that goes in is out before Write returns, and nothing waits for a flush.
func TestSanitizerHoldsNoLines(t *testing.T) {
	log := &writeLog{}
	s := newSanitizer(log)

	s.Write([]byte("listening on http://127.0.0.1:7878\n"))
	if want := []string{"listening on http://127.0.0.1:7878\n"}; !reflect.DeepEqual(log.writes, want) {
		t.Fatalf("after one line: %q, want %q", log.writes, want)
	}
	// Text without a newline is out at once as well: the prompt of a long-running
	// command, half a line.
	s.Write([]byte("no newline yet"))
	s.Write([]byte(" \x1b[1mbold\x1b[0m"))
	if got := strings.Join(log.writes[1:], "|"); got != `no newline yet| \x1b[1mbold\x1b[0m` {
		t.Fatalf("writes = %q", log.writes)
	}

	// Only the first bytes of a rune wait, and only until the rest arrives.
	log.writes = nil
	s.Write([]byte("price: \xe2"))
	s.Write([]byte("\x82"))
	if got := strings.Join(log.writes, "|"); got != "price: " {
		t.Fatalf("with two bytes of a rune held: %q", log.writes)
	}
	s.Write([]byte("\xac 5\n"))
	if got := strings.Join(log.writes, "|"); got != "price: |€ 5\n" {
		t.Fatalf("after the rune was completed: %q", log.writes)
	}

	// At the end, what is still held was never a rune.
	log.writes = nil
	s.Write([]byte("cut \xf0\x9f\x9a"))
	if err := s.finish(); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(log.writes, "|"); got != `cut |\xf0\x9f\x9a` {
		t.Errorf("after finish: %q", log.writes)
	}
	if err := s.finish(); err != nil || len(log.writes) != 2 {
		t.Errorf("a second finish wrote again: %q, %v", log.writes, err)
	}
	// And it can be written to again.
	s.Write([]byte("more\n"))
	if got := log.writes[len(log.writes)-1]; got != "more\n" {
		t.Errorf("after finish, a write gave %q", got)
	}
}

func TestSanitizerWriteContract(t *testing.T) {
	// Text that needs nothing is handed on as it is, without a copy.
	var seen []byte
	s := newSanitizer(writerFunc(func(p []byte) (int, error) { seen = p; return len(p), nil }))
	clean := []byte("nothing to escape here: é 日本 🚀\n")
	if n, err := s.Write(clean); n != len(clean) || err != nil {
		t.Fatalf("Write = %d, %v", n, err)
	}
	if len(seen) != len(clean) || &seen[0] != &clean[0] {
		t.Errorf("a clean write was copied")
	}
	// The caller's bytes are never changed, escapes or not.
	dirty := []byte("a\x1bb\u202ec")
	before := string(dirty)
	s.Write(dirty)
	if string(dirty) != before {
		t.Errorf("Write changed its argument: %q", dirty)
	}
	if string(seen) != `a\x1bb\u202ec` {
		t.Errorf("escaped write = %q", seen)
	}

	// A failure below comes back up, and the count does not claim success.
	boom := errors.New("pipe closed")
	failing := newSanitizer(&writeLog{fail: boom})
	if n, err := failing.Write([]byte("x")); n != 0 || err != boom {
		t.Errorf("Write on a failing stream = %d, %v", n, err)
	}
	if n, err := failing.Write(nil); n != 0 || err != nil {
		t.Errorf("an empty Write on a failing stream = %d, %v", n, err)
	}
	failing.Write([]byte("\xe2"))
	if err := failing.finish(); err != boom {
		t.Errorf("finish on a failing stream = %v", err)
	}

	// Large and repeated writes: the scratch buffer is reused, and let go when one
	// write made it large.
	var out bytes.Buffer
	big := newSanitizer(&out)
	chunk := []byte(strings.Repeat("x\x1b", 100<<10))
	big.Write(chunk)
	if out.Len() != 100<<10*5 {
		t.Errorf("a large write produced %d bytes", out.Len())
	}
	if cap(big.buf) > maxScratch {
		t.Errorf("a scratch buffer of %d bytes was kept", cap(big.buf))
	}
}

// Whatever bytes go in, in whatever pieces: what comes out is UTF-8 without a single
// character that escapes names, and text that had none of them comes out as it went in.
func TestSanitizerOnRandomInput(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	alphabet := []string{
		"a", " ", "\n", "\t", "é", "日", "🚀", "\ufe0f", "\x1b", "\r", "\x00", "\x7f", "\u0085", "\u202e", "\u200d",
		"\u2028", "\ufeff", "\U000e0041", "\xff", "\xc3", "\xe2\x82", "\xf0\x9f", "\x80", `\`, "x1b",
		"1", "\ufe00", "\U000e0100", "\u180b", "\u1820", "\u2764",
		"\u1112", "\u1161", "\u11ab", "\ud558", "\u115f", "\u1160",
	}
	for range 2000 {
		var in strings.Builder
		for n := rng.IntN(40); n > 0; n-- {
			in.WriteString(alphabet[rng.IntN(len(alphabet))])
		}
		text := in.String()

		var out bytes.Buffer
		s := newSanitizer(&out)
		for rest := text; rest != ""; {
			n := 1 + rng.IntN(len(rest))
			s.Write([]byte(rest[:n]))
			rest = rest[n:]
		}
		s.finish()
		got := out.String()

		if want := sanitised(t, text); got != want {
			t.Fatalf("%q in pieces gave %q, in one piece %q", text, got, want)
		}
		if !utf8.ValidString(got) {
			t.Fatalf("%q gave output that is not UTF-8: %q", text, got)
		}
		wantNothingToEscape(t, text, got)
		if harmless(text) && got != text {
			t.Fatalf("%q has nothing to escape and came out as %q", text, got)
		}
		if again := sanitised(t, got); again != got {
			t.Fatalf("%q: a second pass changed %q into %q", text, got, again)
		}
	}
}

// harmless reports whether text is one the writer has no reason to change: UTF-8 with
// no rune that escapes names and no variation selector at all.
func harmless(text string) bool {
	return utf8.ValidString(text) && !strings.ContainsFunc(text, func(r rune) bool { return escapes(r) || selector(r) || jamo(r) })
}

// wantNothingToEscape asserts that out, which the writer or escapeJSON made of in, holds
// no rune that escapes names and no style selector but where it selects a presentation.
func wantNothingToEscape(t *testing.T, in, out string) {
	t.Helper()
	prev, prev2 := rune(0), rune(0)
	for i, r := range out {
		if jamo(r) && !joined(prev2, prev, r) {
			t.Fatalf("%q let %U through behind %U %U, where it is not drawn: %+q", in, r, prev2, prev, out)
		}
		if escapes(r) {
			t.Fatalf("%q let %U through: %q", in, r, out)
		}
		if styleSelector(r) && !styled(prev, r, runeAtString(out, i+utf8.RuneLen(r))) {
			t.Fatalf("%q let %U through behind %U, where it selects nothing: %+q", in, r, prev, out)
		}
		prev2, prev = prev, r
	}
}

// printedLen is the length of what the writer prints, for any text: what is lined up
// with it lines up on the screen.
func TestPrintedLenIsWhatTheWriterPrints(t *testing.T) {
	check := func(text string) {
		t.Helper()
		if got, want := printedLen(text), utf8.RuneCountInString(sanitised(t, text)); got != want {
			t.Fatalf("printedLen(%q) = %d; the writer prints %d characters", text, got, want)
		}
	}
	for _, text := range []string{"", "plain", "né 日本 🚀", corpus, hostile, "cut off \xe2\x82", "\xff", "a\tb\nc"} {
		check(text)
	}
	// Every rune by itself: one character, or the length of its escape.
	for r := rune(0); r <= unicode.MaxRune; r++ {
		if !utf8.ValidRune(r) {
			continue
		}
		want := 1
		// A variation selector alone has nothing to select, and a Hangul vowel or final
		// alone nothing to join.
		if escapes(r) || selector(r) || jamo(r) {
			want = len(appendEscaped(nil, r))
			if escapedLen(r) != want {
				t.Fatalf("escapedLen(%U) = %d; the escape is %q", r, escapedLen(r), appendEscaped(nil, r))
			}
		}
		if got := printedLen(string(r)); got != want {
			t.Fatalf("printedLen of %U alone = %d, want %d", r, got, want)
		}
	}
	// Every byte that is no rune by itself.
	for b := 0x80; b <= 0xff; b++ {
		check(string([]byte{'a', byte(b), 'z'}))
	}
	rng := rand.New(rand.NewPCG(5, 6))
	alphabet := []string{
		"a", " ", "\n", "\t", "é", "日", "🚀", "\ufe0f", "\x1b", "\r", "\x00", "\x7f", "\u0085", "\u202e", "\u200d",
		"\u2028", "\ufeff", "\U000e0041", "\U000e0080", "\xff", "\xc3", "\xe2\x82", "\xf0\x9f", "\x80", `\`, "x1b",
		"1", "\ufe00", "\U000e0100", "\u180b", "\u1820", "\u2764",
		"\u1112", "\u1161", "\u11ab", "\ud558", "\u115f", "\u1160",
	}
	for range 2000 {
		var in strings.Builder
		for n := rng.IntN(40); n > 0; n-- {
			in.WriteString(alphabet[rng.IntN(len(alphabet))])
		}
		check(in.String())
	}
}

// The same properties for a fuzzer: any bytes, cut anywhere. Run it with
// go test -fuzz FuzzSanitizer ./internal/cli; the seeds run with every go test.
func FuzzSanitizer(f *testing.F) {
	f.Add([]byte(corpus), uint16(7))
	f.Add([]byte("plain text\n"), uint16(0))
	f.Add([]byte("\xe2\x80\xae\xf3\xa0\x81\x81\xff\x1b"), uint16(3))
	f.Add([]byte("1\ufe0f\u20e3 a\ufe01\ufe02 \u845b\U000e0100\U000e0101 \u2764\ufe0f"), uint16(11))
	f.Add([]byte("\u1112\u1161\u11ab \u1161\u11ab \ud558\u11ab\u11ab"), uint16(8))
	f.Fuzz(func(t *testing.T, data []byte, cut uint16) {
		whole := sanitised(t, string(data))
		if !utf8.ValidString(whole) {
			t.Fatalf("%q gave output that is not UTF-8: %q", data, whole)
		}
		wantNothingToEscape(t, string(data), whole)
		if harmless(string(data)) && whole != string(data) {
			t.Fatalf("%q has nothing to escape and came out as %q", data, whole)
		}
		if again := sanitised(t, whole); again != whole {
			t.Fatalf("%q: a second pass changed %q into %q", data, whole, again)
		}
		if got, want := printedLen(string(data)), utf8.RuneCountInString(whole); got != want {
			t.Fatalf("printedLen(%q) = %d; the writer prints %d characters", data, got, want)
		}
		// Cut in two at any byte, the output is the same.
		at := 0
		if len(data) > 0 {
			at = int(cut) % (len(data) + 1)
		}
		var out bytes.Buffer
		s := newSanitizer(&out)
		s.Write(data[:at])
		s.Write(data[at:])
		s.finish()
		if out.String() != whole {
			t.Fatalf("%q cut at %d gave %q, whole %q", data, at, out.String(), whole)
		}
		// The same bytes as the content of a JSON string decode to what they were.
		doc, err := encodeJSON(string(data), "")
		if err != nil {
			t.Fatal(err)
		}
		var before, after string
		if err := json.Unmarshal(doc, &before); err != nil {
			t.Fatal(err)
		}
		escaped := escapeJSON(doc)
		if err := json.Unmarshal(escaped, &after); err != nil || before != after {
			t.Fatalf("%q: escaped document %s decodes to %q (%v), want %q", data, escaped, after, err, before)
		}
		wantNothingToEscape(t, string(data), string(escaped))
		if again := sanitised(t, string(escaped)); again != string(escaped) {
			t.Fatalf("%q: the writer would change the document %q into %q", data, escaped, again)
		}
	})
}

// With --json the same runes are escaped the way JSON escapes, inside the strings they
// stand in, and the document decodes to the same values.
func TestEscapeJSON(t *testing.T) {
	type doc struct {
		Title string   `json:"title"`
		Notes []string `json:"notes"`
		N     int      `json:"n"`
	}
	in := doc{
		Title: "del\x7f c1\u0085 bidi\u202e zwj👨\u200d👩 bom\ufeff tag\U000e0041 sep\u2028 esc\x1b cr\r bad\xff plain é 日本 🚀 ⚠️",
		Notes: []string{"line one\nline two\ttabbed", `quote " and backslash \ and \u202e spelt out`},
		N:     7,
	}
	for _, indent := range []string{"", "  "} {
		plain, err := encodeJSON(in, indent)
		if err != nil {
			t.Fatal(err)
		}
		got := escapeJSON(plain)

		for _, r := range string(got) {
			if escapes(r) {
				t.Errorf("indent %q: %U is in the document as itself", indent, r)
			}
		}
		if !utf8.Valid(got) {
			t.Errorf("indent %q: the document is not UTF-8", indent)
		}
		for _, want := range []string{`del\u007f`, `c1\u0085`, `bidi\u202e`, `\u200d`, `bom\ufeff`, `tag\udb40\udc41`, `sep\u2028`, `esc\u001b`, `cr\r`, "plain é 日本 🚀 ⚠️"} {
			if !bytes.Contains(got, []byte(want)) {
				t.Errorf("indent %q: the document lacks %s:\n%s", indent, want, got)
			}
		}
		// It decodes to what the plain encoding decodes to.
		var before, after doc
		if err := json.Unmarshal(plain, &before); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(got, &after); err != nil {
			t.Fatalf("indent %q: the escaped document is not JSON: %v\n%s", indent, err, got)
		}
		if !reflect.DeepEqual(before, after) {
			t.Errorf("indent %q: the values changed:\n before %+v\n after  %+v", indent, before, after)
		}
		// Only the invalid byte differs from what went in: the encoder made it the
		// replacement character, which is printable and stays.
		wantTitle := strings.Replace(in.Title, "\xff", "\ufffd", 1)
		if after.Title != wantTitle || !reflect.DeepEqual(after.Notes, in.Notes) || after.N != in.N {
			t.Errorf("indent %q: decoded %+v", indent, after)
		}
	}

	// A document with nothing to escape is returned as it is, not copied, whatever
	// script it is written in.
	for _, title := range []string{"plain ascii", "naïve café 日本語 한국어 🚀 ⚠️ — p3→p0"} {
		clean, _ := encodeJSON(doc{Title: title, Notes: []string{"a"}}, "")
		if got := escapeJSON(clean); &got[0] != &clean[0] || len(got) != len(clean) {
			t.Errorf("a clean document was copied: %q", title)
		}
	}
	if got := escapeJSON(nil); got != nil {
		t.Errorf("escapeJSON(nil) = %q", got)
	}
	// Raw JSON inside a result is covered like the rest of the document.
	raw, _ := encodeJSON(map[string]any{"raw": json.RawMessage("[\"a\x7fb\u202e\"]")}, "")
	if got := string(escapeJSON(raw)); got != `{"raw":["a\u007fb\u202e"]}`+"\n" {
		t.Errorf("raw JSON = %s", got)
	}
}

func TestEscapeJSONOnRandomStrings(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 4))
	alphabet := []string{
		"a", `"`, `\`, "\n", "é", "🚀", "\x1b", "\x7f", "\u0085", "\u202e", "\u200d", "\u2028", "\U000e0041", "\U0001d173", "\xff", "\xe2\x82",
		"1", "日", "\ufe0f", "\ufe00", "\U000e0100", "\u2764",
		"\u1112", "\u1161", "\u11ab", "\ud558",
	}
	for range 2000 {
		values := make([]string, 1+rng.IntN(3))
		for i := range values {
			var b strings.Builder
			for n := rng.IntN(12); n > 0; n-- {
				b.WriteString(alphabet[rng.IntN(len(alphabet))])
			}
			values[i] = b.String()
		}
		plain, err := encodeJSON(values, "")
		if err != nil {
			t.Fatal(err)
		}
		got := escapeJSON(plain)
		var before, after []string
		if err := json.Unmarshal(plain, &before); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(got, &after); err != nil || !reflect.DeepEqual(before, after) {
			t.Fatalf("%q: escaped document %s decodes to %q (%v), want %q", values, got, after, err, before)
		}
		wantNothingToEscape(t, strings.Join(values, "|"), string(got))
		if again := sanitised(t, string(got)); again != string(got) {
			t.Fatalf("%q: the writer would change the document %s into %s", values, got, again)
		}
	}
}

// The source itself is text that people review. A file that defends terminals against
// bidi controls and invisible characters must not hold one, in a comment or in a
// string, where it would show a reviewer something other than what the compiler reads.
// This holds for every Go file of the module, tests included: such a character is
// written as its escape, and so is a variation selector that stands where the writer
// would spell it out.
func TestSourceFilesHoldNoInvisibleCharacters(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatalf("the module root is not two levels up: %v", err)
	}
	checked := 0
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			if path != root && (strings.HasPrefix(name, ".") || name == "dist" || name == "bin") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(name, ".go") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		checked++
		rel, _ := filepath.Rel(root, path)
		for n, line := range strings.Split(string(data), "\n") {
			prev, prev2 := rune(0), rune(0)
			for i, r := range line {
				if escapes(r) || (jamo(r) && !joined(prev2, prev, r)) || (styleSelector(r) && !styled(prev, r, runeAtString(line, i+utf8.RuneLen(r)))) {
					t.Errorf("%s:%d holds %U as itself: spell it as the escape %+q", rel, n+1, r, r)
				}
				prev2, prev = prev, r
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if checked < 20 {
		t.Errorf("only %d Go files were found under %s", checked, root)
	}
}

// The writer sits under every byte the command line prints, an export of a whole backlog
// included: text with nothing to escape has to pass at the speed of a copy.
func BenchmarkSanitizer(b *testing.B) {
	texts := map[string]string{
		"plain":   strings.Repeat("T-41  p1  \"Fix flaky login test\"   unblocks T-60 · 3d\n", 2000),
		"cjk":     strings.Repeat("T-41  p1  \"修正ログインテスト 日本語のタイトル\"   2h\n", 2000),
		"escapes": strings.Repeat("T-41  p1  \"Fix \x1b[31mflaky\x1b[0m login\"   2h\n", 2000),
	}
	for name, text := range texts {
		data := []byte(text)
		b.Run(name, func(b *testing.B) {
			s := newSanitizer(io.Discard)
			b.SetBytes(int64(len(data)))
			for b.Loop() {
				// In the pieces a buffered writer hands down.
				for i := 0; i < len(data); i += 4096 {
					s.Write(data[i:min(i+4096, len(data))])
				}
			}
		})
	}
	doc, _ := encodeJSON(map[string]string{"title": strings.Repeat("Fix flaky login test — 日本語 ", 4000)}, "")
	b.Run("json", func(b *testing.B) {
		b.SetBytes(int64(len(doc)))
		for b.Loop() {
			escapeJSON(doc)
		}
	})
}

// Hangul vowels and finals are drawn as nothing, or nearly, where they do not follow the
// letter they belong to, so a row of them carries a hidden text (issue 47). They pass in a
// syllable, which is how Korean is written in decomposed form, and nowhere else.
func TestHangulPartsPassOnlyInASyllable(t *testing.T) {
	const (
		lead, vowel, final = "\u1112", "\u1161", "\u11ab" // together one syllable
		oldVowel, oldFinal = "\ud7b0", "\ud7cb"
		open               = "\ud558" // a syllable without a final, in one character
		closed             = "\ud55c" // the same with one
	)
	for _, tt := range []struct{ name, in, want string }{
		{"ordinary Korean", "한국어 제목: 로그인 테스트 수정", "한국어 제목: 로그인 테스트 수정"},
		{"a syllable in parts", lead + vowel + final, lead + vowel + final},
		{"two of them", lead + vowel + final + lead + vowel, lead + vowel + final + lead + vowel},
		{"old letters", lead + oldVowel + oldFinal, lead + oldVowel + oldFinal},
		{"a final behind an open syllable", open + final, open + final},
		{"a lead alone, which is drawn", lead + "a", lead + "a"},
		{"a vowel alone", vowel, `\u1161`},
		{"parts behind a word", "fix" + vowel + final + vowel, `fix\u1161\u11ab\u1161`},
		{"a row behind a lead", lead + vowel + vowel + vowel, lead + vowel + `\u1161\u1161`},
		{"a row of finals", lead + vowel + final + final, lead + vowel + final + `\u11ab`},
		{"a final behind a lead", lead + final, lead + `\u11ab`},
		{"a final behind a closed syllable", closed + final, closed + `\u11ab`},
		{"a vowel behind a syllable", open + vowel, open + `\u1161`},
		{"old letters alone", oldVowel + oldFinal, `\ud7b0\ud7cb`},
		// The filler counts as a lead for Unicode and is invisible: it lets nothing through.
		{"parts behind a filler", "\u115f" + vowel + final, `\u115f\u1161\u11ab`},
		{"the other fillers", "\u1160\u3164\uffa0", `\u1160\u3164\uffa0`},
	} {
		if got := sanitised(t, tt.in); got != tt.want {
			t.Errorf("%s: %q comes out as %q, want %q", tt.name, tt.in, got, tt.want)
		}
	}
}
