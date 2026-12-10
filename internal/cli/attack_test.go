package cli

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/ostrenkiy/tq/internal/api"
)

// The tests in this file were written against the change that closed four security
// rules. Each one shows something the change left open or broke in this package.
// THEY FAIL BY DESIGN until the code is fixed: do not weaken them, fix what they show.

// A table measures its cells before the writer escapes them, so a row with an escaped
// character in it is wider than the column that was made for it, and everything after
// that cell is out of line. It takes nothing hostile: the soft hyphen that text copied
// from a web page carries, a zero-width space, the joiner of an emoji such as the
// technologist, a byte order mark. Before the change the same rows lined up. `query`
// is where it shows, because its cells are printed bare; a list of tasks is safe only
// because title has escaped the cell by the time the table sees it.
//
//	title                COL2
//	plain title          COL2
//	red \x1b[31malert\x1b[0m   COL2
//	ends the table       COL2
func TestAttackQueryColumnsLineUpWhenACellIsEscaped(t *testing.T) {
	x := newTestCLI(t)
	x.Fake.reply(api.OpQuery, api.QueryResult{
		Columns: []string{"title", "COL2"},
		Rows: [][]any{
			{"plain title", "COL2"},
			{"co\U000000adoperate", "COL2"},                 // a soft hyphen
			{"zero\U0000200bwidth space", "COL2"},           // a zero-width space
			{"pair \U0001f9d1\U0000200d\U0001f4bb", "COL2"}, // an emoji joined by U+200D
			{"\U0000feffstarts with a mark", "COL2"},        // a byte order mark
			{"red \x1b[31malert\x1b[0m", "COL2"},            // and the hostile kind
			{"ends the table", "COL2"},
		},
	})
	r := x.run("query", "SELECT title, state FROM tasks")
	if r.Code != api.ExitOK || r.Stderr != "" {
		t.Fatalf("exit %d, stderr %q", r.Code, r.Stderr)
	}
	lines := strings.Split(strings.TrimSuffix(r.Stdout, "\n"), "\n")
	if len(lines) != 8 {
		t.Fatalf("%d lines, want 8:\n%s", len(lines), r.Stdout)
	}
	// Where the second column starts, counted in characters as the table counts them.
	column := func(line string) int {
		i := strings.LastIndex(line, "COL2")
		if i < 0 {
			t.Fatalf("a line without its second cell: %q", line)
		}
		return utf8.RuneCountInString(line[:i])
	}
	want := column(lines[0])
	for _, line := range lines[1:] {
		if got := column(line); got != want {
			t.Errorf("the second column starts at %d, in the header at %d: %q", got, want, line)
		}
	}
	if t.Failed() {
		t.Logf("the table as printed:\n%s", r.Stdout)
	}
}

// DESIGN section 7, "Output": "a newline and a tab pass, every other non-printable rune
// (control characters, escape sequences, bidi and zero-width format characters, invalid
// UTF-8) is printed in escaped form", so that, in the words of sanitize.go, a reader is
// never shown less text than is there.
//
// The writer escapes by category: Cc, Cf and the two separators. Unicode keeps a second
// list for exactly the characters that are drawn as nothing, Default_Ignorable_Code_Point,
// and that list is wider than the category. 3,769 of its code points are not assigned
// at all (U+2065, U+FFF0 to U+FFF8, U+E0000, U+E0002 to U+E001F, U+E0080 to U+E00FF,
// U+E01F0 to U+E0FFF): they are reserved as invisible, no text has a use for them, a
// terminal that follows Unicode draws nothing for them, and they pass the writer and
// the JSON document as they are. The tag characters among them (U+E0020 to U+E007F)
// are escaped; the 128 code points right after those carry a hidden message as well.
//
// The house's own quote, which is strconv.Quote, does escape them: a title in a list
// shows the escape, the same text in a note body, in a query cell or in an error
// message shows nothing.
//
// Fixing this widens the definition that TestEscapesIsTheUnicodeClasses pins rune by
// rune; that test has to move with it, on purpose. Left out here, because they are
// assigned characters and a decision of their own (the report of the change names the
// first two kinds): the variation selectors (U+FE00 to U+FE0F, U+E0100 to U+E01EF,
// U+180B to U+180D, U+180F), the Hangul fillers (U+115F, U+1160, U+3164, U+FFA0), the
// combining grapheme joiner (U+034F) and the Khmer inherent vowels (U+17B4, U+17B5).
func TestAttackInvisibleCodePointsThatAreNotFormatCharacters(t *testing.T) {
	var open []rune
	for r := rune(0); r <= unicode.MaxRune; r++ {
		if unicode.Is(unicode.Other_Default_Ignorable_Code_Point, r) && !unicode.IsPrint(r) && !escapes(r) {
			open = append(open, r)
		}
	}
	if len(open) > 0 {
		var examples []string
		for _, r := range []rune{open[0], open[len(open)/2], open[len(open)-1]} {
			examples = append(examples, fmt.Sprintf("%U", r))
		}
		t.Errorf("%d code points that are unassigned and drawn as nothing by definition are printed as they are, for example %s",
			len(open), strings.Join(examples, ", "))
	}

	// What it means for a reader: a line that says more than it shows.
	hidden := "\U000e0080\U000e0081\U000e00fe\U00002065\U0000fff0\U000e0000\U000e01f0"
	note := "ran the migration" + hidden + ", nothing else"
	raw := func(what, text string) {
		t.Helper()
		for _, r := range hidden {
			if strings.ContainsRune(text, r) {
				t.Errorf("%s holds %U as itself: %+q", what, r, text)
				return
			}
		}
	}

	x := newTestCLI(t)
	x.Fake.fail(api.OpQuery, api.Errorf(api.CodeConflict, "T-41 is held: %s", note).Hint("see the note: %s", note))
	r := x.run("query", "SELECT 1")
	raw("the error on stderr", r.Stderr)

	x = newTestCLI(t)
	x.Fake.reply(api.OpQuery, api.QueryResult{Columns: []string{"body"}, Rows: [][]any{{note}}})
	r = x.run("query", "SELECT body FROM notes")
	raw("the cell of a query", r.Stdout)

	// With --json the same runes are escaped inside the document, which decodes to
	// the same value.
	r = x.run("query", "SELECT body FROM notes", "--json")
	raw("the JSON document", r.Stdout)
	var res api.QueryResult
	if err := json.Unmarshal([]byte(r.Stdout), &res); err != nil || len(res.Rows) != 1 || res.Rows[0][0] != note {
		t.Errorf("the document does not decode to the note: %v\n%+q", err, r.Stdout)
	}

	// The two layers of this package disagree: what quote shows, the writer hides.
	if q := title(note); !strings.Contains(q, `\U000e0080`) {
		t.Errorf("title(note) = %s; this test assumes that quote escapes U+E0080", q)
	}
}
