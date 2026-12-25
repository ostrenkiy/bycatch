package cli

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

func TestQuery(t *testing.T) {
	x := newTestCLI(t)
	x.Fake.Answer = func(op string, args json.RawMessage) (any, error) {
		// The core's reply as it comes off the wire: numbers of any size, a NULL, a text
		// with a line break and a tab.
		return json.RawMessage(`{"columns":["ref","state","n","note"],"rows":[
			["T-41","blocked",9007199254740993,null],
			["T-190","ready",1.5,"two\nlines\tand a tab"],
			["T-7","waiting",0,"back\\slash"]]}`), nil
	}

	r := x.run("query", "SELECT ref, state, n, note FROM tasks", "--limit", "3")
	if r.Code != api.ExitOK || r.Stderr != "" {
		t.Fatalf("exit %d, stderr %q", r.Code, r.Stderr)
	}
	var args api.QueryArgs
	x.Fake.only(t).decodeArgs(t, &args)
	if want := (api.QueryArgs{SQL: "SELECT ref, state, n, note FROM tasks", Limit: 3}); args != want || x.Fake.Calls[0].Op != api.OpQuery {
		t.Errorf("call = %+v, want %+v", x.Fake.Calls[0], want)
	}
	want := "ref    state    n                 note\n" +
		"T-41   blocked  9007199254740993  NULL\n" +
		"T-190  ready    1.5               two\\nlines\\tand a tab\n" +
		"T-7    waiting  0                 back\\\\slash\n"
	if r.Stdout != want {
		t.Errorf("stdout:\n%s\nwant:\n%s", r.Stdout, want)
	}

	// --json prints the typed result, numbers exact.
	r = x.run("query", "SELECT 1", "--json")
	var res struct {
		Columns []string            `json:"columns"`
		Rows    [][]json.RawMessage `json:"rows"`
	}
	oneJSON(t, r.Stdout, &res)
	if len(res.Rows) != 3 || string(res.Rows[0][2]) != "9007199254740993" || string(res.Rows[0][3]) != "null" || string(res.Rows[1][2]) != "1.5" {
		t.Errorf("--json rows = %s", r.Stdout)
	}
}

func TestQueryDefaultsAndStdin(t *testing.T) {
	x := newTestCLI(t)
	x.Fake.reply(api.OpQuery, api.QueryResult{Columns: []string{"n"}, Rows: [][]any{}})

	r := x.run("query", "SELECT 1 AS n WHERE 0")
	if r.Code != api.ExitOK || r.Stdout != "n\n" {
		t.Errorf("no rows: exit %d, stdout %q; want the header alone", r.Code, r.Stdout)
	}
	// No --limit leaves the default to the operation.
	if got := x.Fake.Calls[0].Args; got != `{"sql":"SELECT 1 AS n WHERE 0"}` {
		t.Errorf("args = %s", got)
	}

	x.Stdin = "SELECT ref\n  FROM tasks\n -- trailing comment\n\n"
	r = x.run("query", "-")
	if r.Code != api.ExitOK {
		t.Fatalf("query -: exit %d, stderr %q", r.Code, r.Stderr)
	}
	var args api.QueryArgs
	x.Fake.Calls[1].decodeArgs(t, &args)
	if args.SQL != "SELECT ref\n  FROM tasks\n -- trailing comment" {
		t.Errorf("SQL from stdin = %q", args.SQL)
	}
}

func TestQueryTruncated(t *testing.T) {
	x := newTestCLI(t)
	x.Fake.reply(api.OpQuery, api.QueryResult{Columns: []string{"n"}, Rows: [][]any{{1}, {2}}, Truncated: true})
	r := x.run("query", "SELECT n FROM big", "--limit", "2")
	if r.Code != api.ExitOK || r.Stdout != "n\n1\n2\n" {
		t.Errorf("exit %d, stdout %q", r.Code, r.Stdout)
	}
	if r.Stderr != "2 rows shown; there are more: raise --limit\n" {
		t.Errorf("stderr = %q", r.Stderr)
	}
	// With --json the flag in the document says it; stderr stays quiet.
	r = x.run("query", "SELECT n FROM big", "--limit", "2", "--json")
	var res api.QueryResult
	oneJSON(t, r.Stdout, &res)
	if !res.Truncated || r.Stderr != "" {
		t.Errorf("--json: truncated %v, stderr %q", res.Truncated, r.Stderr)
	}
}

func TestQueryErrors(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		stdin   string
		wantErr string
	}{
		{"no SQL", []string{"query"}, "", "missing SQL"},
		{"empty SQL", []string{"query", " "}, "", "the SQL is empty"},
		{"two statements as two arguments", []string{"query", "SELECT 1", "SELECT 2"}, "", `unexpected argument "SELECT 2"`},
		{"a negative limit", []string{"query", "SELECT 1", "--limit", "-1"}, "", "--limit cannot be negative"},
		{"a limit that is not a number", []string{"query", "SELECT 1", "--limit", "all"}, "", "--limit takes a whole number"},
		{"nothing on stdin", []string{"query", "-"}, "", "stdin is empty"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			x := newTestCLI(t)
			x.Stdin = tt.stdin
			r := x.run(tt.args...)
			if r.Code != api.ExitUsage || !strings.Contains(r.Stderr, tt.wantErr) || r.Stdout != "" {
				t.Errorf("exit %d, stdout %q, stderr %q; want a usage error about %q", r.Code, r.Stdout, r.Stderr, tt.wantErr)
			}
			if !strings.HasSuffix(r.Stderr, "  try: "+brand.Cmd("query", "--help")+"\n") {
				t.Errorf("stderr should end with the help hint: %q", r.Stderr)
			}
			if len(x.Fake.Calls) != 0 {
				t.Errorf("the operation ran")
			}
		})
	}

	t.Run("the core's refusal is printed as it is", func(t *testing.T) {
		x := newTestCLI(t)
		x.Fake.fail(api.OpQuery, api.Errorf(api.CodeUsage, "only one statement is allowed").Hint("drop everything after the first ;"))
		r := x.run("query", "SELECT 1; DROP TABLE task")
		want := "error: only one statement is allowed\n  try: drop everything after the first ;\n  try: " + brand.Cmd("query", "--help") + "\n"
		if r.Code != api.ExitUsage || r.Stderr != want {
			t.Errorf("exit %d, stderr %q", r.Code, r.Stderr)
		}
	})

	t.Run("no project", func(t *testing.T) {
		x := newTestCLI(t)
		delete(x.Env, brand.Env("PROJECT"))
		r := x.run("query", "SELECT 1")
		if r.Code != api.ExitNotFound || !strings.HasPrefix(r.Stderr, "error: no backlog found for "+x.Dir+"\n") {
			t.Errorf("exit %d, stderr %q", r.Code, r.Stderr)
		}
		if strings.Count(r.Stderr, "  try: ") != 3 || !strings.HasSuffix(r.Stderr, brand.Cmd("init")+"\n") {
			t.Errorf("want the three hints of a missing project, init last:\n%s", r.Stderr)
		}
	})
}

// The rows of a result line up whatever their cells hold. A cell is printed bare, so
// what the writer spells out in it (a soft hyphen that came with text from a web page,
// the joiner of an emoji, an escape sequence) makes it longer on the screen than in the
// store, and the columns go by what is on the screen.
func TestQueryColumnsLineUpWhenACellIsEscaped(t *testing.T) {
	x := newTestCLI(t)
	x.Fake.reply(api.OpQuery, api.QueryResult{
		Columns: []string{"title", "COL2"},
		Rows: [][]any{
			{"plain title", "COL2"},
			{"co\u00adoperate", "COL2"},                 // a soft hyphen
			{"zero\u200bwidth space", "COL2"},           // a zero-width space
			{"pair \U0001f9d1\u200d\U0001f4bb", "COL2"}, // an emoji joined by U+200D
			{"\ufeffstarts with a mark", "COL2"},        // a byte order mark
			{"hidden\U000e0080 text", "COL2"},           // a code point reserved as invisible
			{"red \x1b[31malert\x1b[0m", "COL2"},        // and the hostile kind
			{"ends the table", "COL2"},
		},
	})
	r := x.run("query", "SELECT title, state FROM tasks")
	if r.Code != api.ExitOK || r.Stderr != "" {
		t.Fatalf("exit %d, stderr %q", r.Code, r.Stderr)
	}
	want := "title                     COL2\n" +
		"plain title               COL2\n" +
		`co\u00adoperate           COL2` + "\n" +
		`zero\u200bwidth space     COL2` + "\n" +
		"pair \U0001f9d1" + `\u200d` + "\U0001f4bb             COL2\n" +
		`\ufeffstarts with a mark  COL2` + "\n" +
		`hidden\U000e0080 text     COL2` + "\n" +
		`red \x1b[31malert\x1b[0m  COL2` + "\n" +
		"ends the table            COL2\n"
	if r.Stdout != want {
		t.Errorf("stdout:\n%s\nwant:\n%s", r.Stdout, want)
	}
	// Where the second column starts, counted in characters as the table counts them.
	lines := strings.Split(strings.TrimSuffix(r.Stdout, "\n"), "\n")
	for _, line := range lines {
		i := strings.LastIndex(line, "COL2")
		if i < 0 {
			t.Fatalf("a line without its second cell: %q", line)
		}
		if at := utf8.RuneCountInString(line[:i]); at != 26 {
			t.Errorf("the second column starts at %d, in the header at 26: %q", at, line)
		}
	}
}

func TestQueryCell(t *testing.T) {
	tests := []struct {
		in   any
		want string
	}{
		{nil, "NULL"},
		{"plain", "plain"},
		{"", ""},
		{"a\nb", `a\nb`},
		{"a\r\nb", `a\r\nb`},
		{"a\tb", `a\tb`},
		{`a\b`, `a\\b`},
		{json.Number("42"), "42"},
		{json.Number("9007199254740993"), "9007199254740993"},
		{json.Number("1.50"), "1.50"},
		{true, "true"},
		{float64(2.5), "2.5"},
		{[]any{json.Number("1"), "x"}, `[1,"x"]`},
	}
	for _, tt := range tests {
		if got := queryCell(tt.in); got != tt.want {
			t.Errorf("queryCell(%#v) = %q, want %q", tt.in, got, tt.want)
		}
	}
}
