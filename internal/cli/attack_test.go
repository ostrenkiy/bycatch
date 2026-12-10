package cli

import (
	"strings"
	"testing"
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
