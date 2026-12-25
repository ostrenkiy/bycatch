package cli

import (
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

// A task line is `ID  pN  "title"` followed by facts; a priority raised by inheritance
// shows as p3→p0 (DESIGN section 7, "Text shapes").
func TestTaskLine(t *testing.T) {
	bump := api.TaskSummary{ID: "T-52", Title: "Bump parser dependency", Priority: 3, EffectivePriority: 0}
	flaky := api.TaskSummary{ID: "T-41", Title: "Fix flaky login test", Priority: 1, EffectivePriority: 1}

	tests := []struct {
		name  string
		task  api.TaskSummary
		facts []string
		want  string
	}{
		{"with facts", bump, []string{"unblocks T-60", "3d"}, `T-52  p3→p0  "Bump parser dependency"   unblocks T-60 · 3d`},
		{"one fact", flaky, []string{"2h"}, `T-41  p1  "Fix flaky login test"   2h`},
		{"no facts", flaky, nil, `T-41  p1  "Fix flaky login test"`},
		{"blank facts are skipped", flaky, []string{"", "active, yours", ""}, `T-41  p1  "Fix flaky login test"   active, yours`},
	}
	for _, tt := range tests {
		if got := taskLine(tt.task, tt.facts...); got != tt.want {
			t.Errorf("%s:\n got  %s\n want %s", tt.name, got, tt.want)
		}
	}
	for _, tt := range tests {
		// Ids come first on a line.
		if got := taskLine(tt.task, tt.facts...); !strings.HasPrefix(got, tt.task.ID+"  ") {
			t.Errorf("%s: the line does not start with the id: %s", tt.name, got)
		}
	}
}

func TestPrio(t *testing.T) {
	tests := []struct {
		own, effective int
		want           string
	}{
		{2, 2, "p2"},
		{3, 0, "p3→p0"},
		{1, 0, "p1→p0"},
		{0, 0, "p0"},
		{1, 3, "p1"}, // inheritance only ever raises
	}
	for _, tt := range tests {
		if got := prio(tt.own, tt.effective); got != tt.want {
			t.Errorf("prio(%d, %d) = %q, want %q", tt.own, tt.effective, got, tt.want)
		}
	}
}

// Titles are cut to 80 characters in lists.
func TestTitleIsCutAt80(t *testing.T) {
	short := "Fix flaky login test"
	if got := title(short); got != `"Fix flaky login test"` {
		t.Errorf("title = %s", got)
	}
	exact := strings.Repeat("x", 80)
	if got := title(exact); got != `"`+exact+`"` {
		t.Errorf("a title of exactly 80 characters was changed: %s", got)
	}
	long := strings.Repeat("word ", 30) // 150 characters
	got := title(long)
	inner := strings.TrimSuffix(strings.TrimPrefix(got, `"`), `"`)
	if n := utf8.RuneCountInString(inner); n > 80 {
		t.Errorf("the title is %d characters, want at most 80: %s", n, got)
	}
	if !strings.HasSuffix(inner, "…") || strings.HasSuffix(inner, " …") {
		t.Errorf("a cut title should end in … with no space before it: %s", got)
	}
	// Characters, not bytes: a title of 100 two-byte letters keeps 79 of them.
	if got := cut(strings.Repeat("é", 100), 80); utf8.RuneCountInString(got) != 80 || !utf8.ValidString(got) {
		t.Errorf("cut on multi-byte text = %q", got)
	}
	if got := title("first line\nsecond line"); got != `"first line second line"` {
		t.Errorf("a title with a line break = %s", got)
	}
	if got := title(`say "hi" \ bye`); got != `"say \"hi\" \\ bye"` {
		t.Errorf("a title with quotes = %s", got)
	}
}

// The 80 characters are what the title takes on the screen. title counts before the
// writer has spelt out what has no place on a terminal, so it has to count what the
// writer will make of the text: a title made of such characters would otherwise print
// ten times as wide as any other, in every list it stands in. The start hook has a
// budget for its whole block, and three such titles at the top of the queue would use
// it up: whoever files them would decide what the other sessions are not told.
func TestTitleIsCutAsItIsPrinted(t *testing.T) {
	const widest = titleWidth + len(`""`)
	for name, s := range map[string]string{
		"escape characters":                            strings.Repeat("\x1b", 200),
		"zero-width joiners":                           strings.Repeat("\u200d", 200),
		"invisible tags":                               strings.Repeat("\U000e0041", 200),
		"bytes that are not text":                      strings.Repeat("\xff", 200),
		"a word, then a bidi run":                      "Fix the login test " + strings.Repeat("\u202e", 200),
		"selectors with nothing to do":                 "Fix" + strings.Repeat("\ufe01", 200),
		"under 80 characters, over 80 when printed":    strings.Repeat("\x1b", 30),
		"exactly 80 characters, one of them spelt out": strings.Repeat("x", 79) + "\x1b",
		"spelt out between words in quotes":            `say "` + strings.Repeat("\u200b", 20) + `" and "` + strings.Repeat("y", 60) + `"`,
	} {
		t.Run(name, func(t *testing.T) {
			got := title(s)
			if n := printedLen(got); n > widest+strings.Count(s, `"`) {
				t.Errorf("title prints %d characters wide, want at most %d (%d and the quotes): %.60s…", n, widest, titleWidth, got)
			}
			if !strings.HasPrefix(got, `"`) || !strings.HasSuffix(got, `…"`) {
				t.Errorf("a title that was cut should be in quotes and end in …: %s", got)
			}
			// What is kept is the start of the title, to the last character that fits:
			// one more would not.
			inner, err := strconv.Unquote(got)
			kept := strings.TrimSuffix(inner, "…")
			if err != nil || !strings.HasPrefix(s, kept) {
				t.Fatalf("the title does not read back as a start of what went in (%v): %s", err, got)
			}
			_, size := utf8.DecodeRuneInString(s[len(kept):])
			if next := s[:len(kept)+size] + "…"; titleLen(next) <= titleWidth {
				t.Errorf("one more character would have fitted: %d wide", titleLen(next))
			}
			// And so is the line of a list it stands in.
			line := sanitised(t, taskLine(api.TaskSummary{ID: "T-41", Priority: 1, EffectivePriority: 1, Title: s}))
			if n, most := utf8.RuneCountInString(line), len(`T-41  p1  `)+widest+strings.Count(s, `"`); n > most {
				t.Errorf("the task line is %d characters long, want at most %d", n, most)
			}
		})
	}

	// A title with nothing in it that is spelt out in hexadecimal is cut by its own
	// characters, as it always was, and one of 80 is not cut at all. Quotes, a
	// backslash and a tab are such characters: quote writes each as two, and each
	// counts as the one it is, so text with quoted words in it is cut where its
	// eightieth character is.
	for _, plain := range []string{
		strings.Repeat("é", titleWidth), strings.Repeat("日本", titleWidth/2), strings.Repeat("🚀", titleWidth),
		"1\ufe0f\u20e3 " + strings.Repeat("x", titleWidth-4),
		`T-52 bounced 3 times (released 2, reopened 1). Last: "still red". Rewrite it now`,
		strings.Repeat(`"\`, titleWidth/2), "a" + strings.Repeat("\t", titleWidth-2) + "b",
	} {
		if n := utf8.RuneCountInString(plain); n != titleWidth {
			t.Fatalf("%q has %d characters, want %d", plain, n, titleWidth)
		}
		if got := title(plain); got != quote(plain) {
			t.Errorf("a title of %d characters was changed: %s", titleWidth, got)
		}
		if got, want := title(plain+" and more"), quote(cut(plain+" and more", titleWidth)); got != want {
			t.Errorf("a long title: %s, want %s", got, want)
		}
	}
	rng := rand.New(rand.NewPCG(7, 8))
	alphabet := []string{"a", "b", " ", "  ", `"`, `\`, "\t", "\n", "é", "日", "🚀", "\u2764\ufe0f", "'", "…", "\a"}
	for range 2000 {
		var b strings.Builder
		for n := rng.IntN(120); n > 0; n-- {
			b.WriteString(alphabet[rng.IntN(len(alphabet))])
		}
		if got, want := title(b.String()), quote(cut(oneLine(b.String()), titleWidth)); got != want {
			t.Fatalf("title(%q) = %s, want %s", b.String(), got, want)
		}
	}
	// So the widest a title prints is twice 80, for one that is nothing but quotes.
	if n := printedLen(title(strings.Repeat(`"`, 500))); n != 2*titleWidth-1+len(`""`) {
		t.Errorf("a title of quotes prints %d characters wide", n)
	}
}

func TestCutPrinted(t *testing.T) {
	tests := []struct {
		in   string
		n    int
		want string
	}{
		{"hello", 10, "hello"},
		{"hello", 5, "hello"},
		{"hello world", 6, "hello…"},
		{"hello world", 7, "hello…"}, // no blank before the mark
		{"hello", 1, "…"},
		{"hello", 0, ""},
		{"", 5, ""},
		{"日本語のタイトル", 4, "日本語…"},
		// A character that is spelt out counts for what it takes on the screen.
		{"ab\x1bcd", 8, "ab\x1bcd"},
		{"ab\x1bcd", 7, "ab\x1b…"},
		{"ab\x1bcd", 6, "ab…"},
		{"a\u202eb", 8, "a\u202eb"},
		{"a\u202eb", 7, "a…"},
		{"\U000e0041\U000e0042", 11, "\U000e0041…"},
		{"\U000e0041\U000e0042", 10, "…"},
		// A byte that is no rune stays that byte.
		{"a\xff\xfeb", 6, "a\xff…"},
	}
	for _, tt := range tests {
		got := cutPrinted(tt.in, tt.n)
		if got != tt.want {
			t.Errorf("cutPrinted(%q, %d) = %q, want %q", tt.in, tt.n, got, tt.want)
		}
		if n := printedLen(got); n > max(tt.n, 0) {
			t.Errorf("cutPrinted(%q, %d) prints %d characters wide", tt.in, tt.n, n)
		}
	}
	// Text with nothing to escape is cut as cut cuts it.
	for _, text := range []string{"hello world", "hello     world", "a  b  c  d  e", "naïve café 日本語 🚀 ⚠️ — p3→p0", "   ", "x"} {
		for n := -1; n <= utf8.RuneCountInString(text)+1; n++ {
			if got, want := cutPrinted(text, n), cut(text, n); got != want {
				t.Errorf("cutPrinted(%q, %d) = %q, cut gives %q", text, n, got, want)
			}
		}
	}
}

func TestCut(t *testing.T) {
	tests := []struct {
		in   string
		n    int
		want string
	}{
		{"hello", 10, "hello"},
		{"hello", 5, "hello"},
		{"hello world", 5, "hell…"},
		{"hello world", 6, "hello…"},
		{"hello world", 7, "hello…"}, // no blank before the mark
		{"hello", 1, "…"},
		{"hello", 0, ""},
		{"", 5, ""},
		{"日本語のタイトル", 4, "日本語…"},
		// A byte that is no rune counts as a character and stays the byte it is: the
		// writer shows it as what it is.
		{"a\xff\xfe\xfdb", 3, "a\xff…"},
	}
	for _, tt := range tests {
		if got := cut(tt.in, tt.n); got != tt.want {
			t.Errorf("cut(%q, %d) = %q, want %q", tt.in, tt.n, got, tt.want)
		}
	}
}

func TestQuoting(t *testing.T) {
	tests := map[string]string{
		"plain":              `"plain"`,
		"":                   `""`,
		`with "quotes"`:      `"with \"quotes\""`,
		"tab\there":          `"tab\there"`,
		"two\nlines":         `"two\nlines"`,
		"naïve café ✓":       `"naïve café ✓"`,
		`back\slash`:         `"back\\slash"`,
		"bell\a":             `"bell\a"`,
		"Keep v1 API?":       `"Keep v1 API?"`,
		"<b>bold</b> & more": `"<b>bold</b> & more"`,
	}
	for in, want := range tests {
		if got := quote(in); got != want {
			t.Errorf("quote(%q) = %s, want %s", in, got, want)
		}
		if back, err := strconv.Unquote(quote(in)); err != nil || back != in {
			t.Errorf("quote(%q) does not read back: %q, %v", in, back, err)
		}
	}

	shell := map[string]string{
		"T-41":            "T-41",
		"plain.txt":       "plain.txt",
		"a/b_c-d:e=f@g,h": "a/b_c-d:e=f@g,h",
		"":                "''",
		"two words":       "'two words'",
		"it's":            `'it'\''s'`,
		"$(rm -rf ~)":     "'$(rm -rf ~)'",
		`say "hi"`:        `'say "hi"'`,
		"- a bullet":      "'- a bullet'",
		"semi;colon":      "'semi;colon'",
		"new\nline":       "'new\nline'",
	}
	for in, want := range shell {
		if got := shellQuote(in); got != want {
			t.Errorf("shellQuote(%q) = %s, want %s", in, got, want)
		}
	}
}

func TestOneLine(t *testing.T) {
	tests := map[string]string{
		"already one line":        "already one line",
		"  padded  ":              "padded",
		"two\nlines":              "two lines",
		"windows\r\nlines":        "windows lines",
		"a\n\n\nb":                "a b",
		"  indented\n   more  \n": "indented more",
		"keeps  inner  spaces":    "keeps  inner  spaces",
		"":                        "",
	}
	for in, want := range tests {
		if got := oneLine(in); got != want {
			t.Errorf("oneLine(%q) = %q, want %q", in, got, want)
		}
	}
	// A tab is left for quote to spell out: a title keeps it, visibly.
	if got := oneLine("a\tb\nc"); got != "a\tb c" {
		t.Errorf("oneLine with a tab = %q", got)
	}
	if got := title("a\tb\nc"); got != `"a\tb c"` {
		t.Errorf("title with a tab = %s", got)
	}
}

// flat is how a field that is one line by definition is printed bare: line breaks and
// tabs inside it become single spaces (DESIGN section 7, "Output").
func TestFlat(t *testing.T) {
	tests := map[string]string{
		"already one line":            "already one line",
		"  padded  ":                  "padded",
		"two\nlines":                  "two lines",
		"windows\r\nlines":            "windows lines",
		"old mac\rlines":              "old mac lines",
		"a\n\n\nb":                    "a b",
		"a\tb":                        "a b",
		"a \t b":                      "a b",
		"a\t\t\tb":                    "a b",
		"\tleading and trailing\t":    "leading and trailing",
		"col1\tcol2\nrow2\tcol2":      "col1 col2 row2 col2",
		"  indented\n\t  more  \n":    "indented more",
		"keeps  inner  spaces":        "keeps  inner  spaces",
		"\n\t\r":                      "",
		"":                            "",
		"naïve café\t日本 🚀":            "naïve café 日本 🚀",
		"other controls \x1b[2J stay": "other controls \x1b[2J stay", // the writer makes them visible
	}
	for in, want := range tests {
		got := flat(in)
		if got != want {
			t.Errorf("flat(%q) = %q, want %q", in, got, want)
		}
		if strings.ContainsAny(got, "\n\r\t") {
			t.Errorf("flat(%q) = %q still holds a line break or a tab", in, got)
		}
		if again := flat(got); again != got {
			t.Errorf("flat is not stable: %q then %q", got, again)
		}
	}
}

// Relative times: "2h ago", "3d", "expires in 7h52m".
func TestRelativeTimes(t *testing.T) {
	now := time.Date(2026, 1, 5, 14, 10, 0, 0, time.UTC)
	back := func(d time.Duration) time.Time { return now.Add(-d) }

	ages := []struct {
		d            time.Duration
		age, agoText string
	}{
		{0, "<1m", "just now"},
		{59 * time.Second, "<1m", "just now"},
		{time.Minute, "1m", "1m ago"},
		{40 * time.Minute, "40m", "40m ago"},
		{59*time.Minute + 59*time.Second, "59m", "59m ago"},
		{time.Hour, "1h", "1h ago"},
		{2*time.Hour + 30*time.Minute, "2h", "2h ago"},
		{23*time.Hour + 59*time.Minute, "23h", "23h ago"},
		{24 * time.Hour, "1d", "1d ago"},
		{3*24*time.Hour + 5*time.Hour, "3d", "3d ago"},
		{400 * 24 * time.Hour, "400d", "400d ago"},
		{-5 * time.Minute, "<1m", "just now"}, // dated ahead of now by another machine's clock
	}
	for _, tt := range ages {
		if got := age(now, back(tt.d)); got != tt.age {
			t.Errorf("age(%v) = %q, want %q", tt.d, got, tt.age)
		}
		if got := ago(now, back(tt.d)); got != tt.agoText {
			t.Errorf("ago(%v) = %q, want %q", tt.d, got, tt.agoText)
		}
	}

	spans := map[time.Duration]string{
		0:                            "0s",
		45 * time.Second:             "45s",
		90 * time.Second:             "1m30s",
		8 * time.Hour:                "8h",
		7*time.Hour + 52*time.Minute: "7h52m",
		7*time.Hour + 52*time.Minute + 30*time.Second: "7h52m",
		time.Hour + 30*time.Second:                    "1h", // not 1h30s: only neighbouring units
		36 * time.Hour:                                "1d12h",
		72 * time.Hour:                                "3d",
		72*time.Hour + 5*time.Minute:                  "3d",
		1500 * time.Millisecond:                       "1s",
		-(2 * time.Hour):                              "-2h",
	}
	for d, want := range spans {
		if got := span(d); got != want {
			t.Errorf("span(%v) = %q, want %q", d, got, want)
		}
	}

	untils := []struct {
		d    time.Duration
		want string
	}{
		{7*time.Hour + 52*time.Minute + 10*time.Second, "in 7h52m"},
		{8 * time.Hour, "in 8h"},
		{3 * 24 * time.Hour, "in 3d"},
		{90 * time.Second, "in 1m"},
		{20 * time.Second, "in <1m"},
		{0, "just now"},
		{-2 * time.Hour, "2h ago"},
	}
	for _, tt := range untils {
		if got := until(now, now.Add(tt.d)); got != tt.want {
			t.Errorf("until(now+%v) = %q, want %q", tt.d, got, tt.want)
		}
	}

	clocks := []struct {
		t    time.Time
		want string
	}{
		{time.Date(2026, 1, 5, 22, 10, 0, 0, time.UTC), "22:10 UTC"},
		{time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC), "00:00 UTC"},
		{time.Date(2026, 1, 8, 22, 10, 0, 0, time.UTC), "Jan 8 22:10 UTC"},
		{time.Date(2027, 1, 5, 22, 10, 0, 0, time.UTC), "2027-01-05 22:10 UTC"},
		{time.Date(2026, 1, 6, 1, 10, 0, 0, time.FixedZone("CET", 3600)), "Jan 6 00:10 UTC"}, // shown in UTC, on its UTC day
	}
	for _, tt := range clocks {
		if got := clockTime(now, tt.t); got != tt.want {
			t.Errorf("clockTime(%v) = %q, want %q", tt.t, got, tt.want)
		}
	}
}

// Relative times are computed against the clock seam: the same file the core reads.
func TestTimesFollowTheClockSeam(t *testing.T) {
	clockFile := filepath.Join(t.TempDir(), "clock")
	set := func(at time.Time) {
		if err := os.WriteFile(clockFile, []byte(strconv.FormatInt(at.Unix(), 10)+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	filed := time.Date(2026, 1, 5, 12, 10, 0, 0, time.UTC)
	cmd := &Command{Name: "when", Help: "usage: {cmd} when", Run: func(c *Context) error {
		c.Printf("%s|%s|%s|%s|%s\n", c.Age(filed), c.Ago(filed), c.Until(filed.Add(10*time.Hour)), c.ClockTime(filed.Add(10*time.Hour)), c.Now().Format(time.RFC3339))
		return nil
	}}
	run := func() string {
		var stdout strings.Builder
		app := &App{Stdout: &stdout, Stderr: &stdout, Env: map[string]string{brand.Env("TEST_CLOCK_FILE"): clockFile}, Dir: t.TempDir()}
		out := newOutput(app.Stdout)
		if code := app.runCommand(t.Context(), cmd, nil, out, out.behind(app.Stderr)); code != 0 {
			t.Fatalf("exit %d: %s", code, stdout.String())
		}
		out.flush()
		return stdout.String()
	}

	set(filed.Add(2 * time.Hour))
	if got, want := run(), "2h|2h ago|in 8h|22:10 UTC|2026-01-05T14:10:00Z\n"; got != want {
		t.Errorf("at +2h: %q, want %q", got, want)
	}
	set(filed.Add(3 * 24 * time.Hour))
	if got, want := run(), "3d|3d ago|2d ago|Jan 5 22:10 UTC|2026-01-08T12:10:00Z\n"; got != want {
		t.Errorf("at +3d: %q, want %q", got, want)
	}
}

func TestTable(t *testing.T) {
	var ready table
	ready.add(taskCells(api.TaskSummary{ID: "T-52", Title: "Bump parser dependency", Priority: 3, EffectivePriority: 0}, "unblocks T-60", "3d")...)
	ready.add(taskCells(api.TaskSummary{ID: "T-41", Title: "Fix flaky login test", Priority: 1, EffectivePriority: 1}, "2h")...)
	ready.add(taskCells(api.TaskSummary{ID: "T-190", Title: "Document the export flag", Priority: 2, EffectivePriority: 2})...)
	want := `T-52   p3→p0  "Bump parser dependency"    unblocks T-60 · 3d
T-41   p1     "Fix flaky login test"      2h
T-190  p2     "Document the export flag"
`
	if got := ready.String(); got != want {
		t.Errorf("table:\n%s\nwant:\n%s", got, want)
	}

	t.Run("a long cell does not widen its column", func(t *testing.T) {
		var tb table
		tb.add("a", strings.Repeat("x", 60), "tail")
		tb.add("b", "short", "tail")
		lines := strings.Split(strings.TrimSuffix(tb.String(), "\n"), "\n")
		if lines[0] != "a  "+strings.Repeat("x", 60)+"  tail" || lines[1] != "b  short  tail" {
			t.Errorf("got %q", lines)
		}
	})
	t.Run("no trailing blanks and no padding of the last cell", func(t *testing.T) {
		var tb table
		tb.add("id", "name", "")
		tb.add("1", "", "")
		tb.add("22", "longer name", "x")
		for _, line := range strings.Split(strings.TrimSuffix(tb.String(), "\n"), "\n") {
			if strings.TrimRight(line, " ") != line {
				t.Errorf("line %q ends in blanks", line)
			}
		}
		if got := tb.String(); got != "id  name\n1\n22  longer name  x\n" {
			t.Errorf("got %q", got)
		}
	})
	t.Run("columns count characters, not bytes", func(t *testing.T) {
		var tb table
		tb.add("né", "x")
		tb.add("abc", "y")
		if got := tb.String(); got != "né   x\nabc  y\n" {
			t.Errorf("got %q", got)
		}
	})
	t.Run("columns are as wide as their cells are when printed", func(t *testing.T) {
		// The writer spells out what has no place on a terminal, so such a cell comes
		// out longer than it went in. It takes nothing hostile: text copied from a web
		// page carries a soft hyphen, an emoji a joiner.
		cells := []struct{ cell, printed string }{
			{"plain", "plain"},
			{"co\u00adop", `co\u00adop`}, // a soft hyphen
			{"\U0001f9d1\u200d\U0001f4bb", "\U0001f9d1" + `\u200d` + "\U0001f4bb"}, // an emoji joined by U+200D
			{"red \x1b[31m", `red \x1b[31m`},
			{"not UTF-8 \xff\xe2\x82", `not UTF-8 \xff\xe2\x82`}, // the longest when printed: 22 characters
			{"né 日本", "né 日本"},                                   // what is printed as it is counts as before, one each
		}
		var tb table
		want := ""
		for _, c := range cells {
			tb.add(c.cell, "next")
			want += c.printed + strings.Repeat(" ", 22-utf8.RuneCountInString(c.printed)) + "  next\n"
		}
		if printed := sanitised(t, tb.String()); printed != want {
			t.Errorf("printed:\n%s\nwant:\n%s", printed, want)
		}
		// A cell that is printed longer than a column may grow runs on, like any long cell.
		var long table
		long.add(strings.Repeat("\x1b", 11), "tail") // 11 characters, printed as 44
		long.add("b", "tail")
		if got := sanitised(t, long.String()); got != strings.Repeat(`\x1b`, 11)+"  tail\nb  tail\n" {
			t.Errorf("got %q", got)
		}
	})
	t.Run("a cell stays on its row and in its column", func(t *testing.T) {
		var tb table
		given := []string{"T-1", "label ci\nT-2  spoofed", "a\tb", "windows\r\nline"}
		tb.add(given...)
		tb.add("  T-3", "plain", "x", "y") // blanks around a cell are the caller's layout
		want := "T-1    label ci T-2  spoofed  a b  windows line\n  T-3  plain                  x    y\n"
		if got := tb.String(); got != want {
			t.Errorf("got %q\nwant %q", got, want)
		}
		if given[1] != "label ci\nT-2  spoofed" || given[2] != "a\tb" {
			t.Errorf("add changed the slice it was given: %q", given)
		}
	})
	t.Run("an empty table prints nothing", func(t *testing.T) {
		var tb table
		if got := tb.String(); got != "" {
			t.Errorf("got %q", got)
		}
	})
}

func TestSmallHelpers(t *testing.T) {
	if got := plural(1, "day", "days"); got != "1 day" {
		t.Errorf("plural(1) = %q", got)
	}
	if got := plural(3, "day", "days"); got != "3 days" {
		t.Errorf("plural(3) = %q", got)
	}
	if got := plural(0, "row", "rows"); got != "0 rows" {
		t.Errorf("plural(0) = %q", got)
	}
	if got := facts("unblocks T-60", "", "3d"); got != "unblocks T-60 · 3d" {
		t.Errorf("facts = %q", got)
	}
	if got := facts(); got != "" {
		t.Errorf("facts() = %q", got)
	}

	if got := field(9, "why", "Fails about 1 run in 10 on CI; blocks merges."); got != "why      Fails about 1 run in 10 on CI; blocks merges." {
		t.Errorf("field = %q", got)
	}
	if got, want := field(9, "handoff", "line one\nline two\n"), "handoff  line one\n         line two"; got != want {
		t.Errorf("field with two lines = %q, want %q", got, want)
	}
	if got := field(9, "done when", ""); got != "done when" {
		t.Errorf("field with no text = %q", got)
	}
}

// The other one-line shapes lists use: questions, lessons and notes.
func TestQuestionLessonAndNoteLines(t *testing.T) {
	q := api.Question{ID: "Q-7", Kind: api.QuestionKindQuestion, Text: "Keep v1 API?"}
	if got, want := questionLine(q, "blocks 4"), `Q-7 "Keep v1 API?"  blocks 4`; got != want {
		t.Errorf("questionLine = %s, want %s", got, want)
	}
	problem := api.Question{ID: "Q-12", Kind: api.QuestionKindProblem, Text: "T-52 bounced 3 times"}
	if got, want := questionLine(problem, "blocks 1"), `Q-12 problem "T-52 bounced 3 times"  blocks 1`; got != want {
		t.Errorf("questionLine = %s, want %s", got, want)
	}
	approval := api.Question{ID: "Q-9", Kind: api.QuestionKindApproval, Text: "Cancel T-5?\nIt was filed by ana."}
	if got, want := questionLine(approval), `Q-9 approval "Cancel T-5? It was filed by ana."`; got != want {
		t.Errorf("questionLine = %s, want %s", got, want)
	}
	long := api.Question{ID: "Q-1", Text: strings.Repeat("why ", 40)}
	if got := questionLine(long); utf8.RuneCountInString(got) > len(`Q-1 ""`)+80 {
		t.Errorf("a long question is not cut: %d characters", utf8.RuneCountInString(got))
	}

	lesson := api.Lesson{ID: "L-3", Kind: api.LessonGotcha, Body: "tests share a package-level clock;\nreset it in TestMain"}
	if got, want := lessonLine(lesson), "L-3 gotcha: tests share a package-level clock; reset it in TestMain"; got != want {
		t.Errorf("lessonLine = %q, want %q", got, want)
	}

	now := time.Date(2026, 1, 5, 14, 10, 0, 0, time.UTC)
	note := api.Note{Kind: api.NoteProgress, Body: "bisected to commit 4e1f\n", Actor: "claude-code", Session: "a3f2", CreatedAt: now.Add(-5 * time.Hour)}
	if got, want := noteLine(now, note), "progress a3f2 5h ago: bisected to commit 4e1f"; got != want {
		t.Errorf("noteLine = %q, want %q", got, want)
	}
	uuid := api.Note{Kind: api.NoteHandoff, Body: "stopped at step 2", Actor: "codex", Session: "0b5c6f0e-7d1a-4c3b-9a2e-5f6d7c8b9a01", CreatedAt: now.Add(-2 * time.Hour)}
	if got, want := noteLine(now, uuid), "handoff 0b5c6f0e 2h ago: stopped at step 2"; got != want {
		t.Errorf("noteLine = %q, want %q", got, want)
	}
	auto := api.Note{Kind: api.NoteHandoff, Body: "ended without handoff", Actor: brand.Name, Auto: true, CreatedAt: now}
	if got, want := noteLine(now, auto), "handoff "+brand.Name+" just now: ended without handoff"; got != want {
		t.Errorf("noteLine = %q, want %q", got, want)
	}

	sessions := map[string]string{
		"":                                     "",
		"a3f2":                                 "a3f2",
		"sess-a":                               "sess-a",
		"wt-1a2b3c4d":                          "wt-1a2b3c4d",  // the fallback id stays whole
		"twelve-chars":                         "twelve-chars", // 12 is still short
		"0b5c6f0e-7d1a-4c3b-9a2e-5f6d7c8b9a01": "0b5c6f0e",
		"thirteen-char":                        "thirteen",
	}
	for in, want := range sessions {
		if got := shortSession(in); got != want {
			t.Errorf("shortSession(%q) = %q, want %q", in, got, want)
		}
	}

	// The fields of these shapes that are one line by definition stay on their line,
	// whatever they hold: a session, an actor.
	for in, want := range map[string]string{
		"a3f2\nready: 0":           "a3f2 rea",
		"a\tb":                     "a b",
		"  padded  ":               "padded",
		"sess\r\nion":              "sess ion",
		"0b5c6f0e\n7d1a-4c3b-9a2e": "0b5c6f0e",
	} {
		if got := shortSession(in); got != want {
			t.Errorf("shortSession(%q) = %q, want %q", in, got, want)
		}
	}
	// The lengths are those of the id as it is printed. An id made of characters that
	// are spelt out is held to the same eight places; its first character stays
	// whatever it takes, so that the line names a session.
	for in, want := range map[string]string{
		"a3\x1b[2Jf2":                   "a3\x1b[2Jf2",  // 11 on the screen
		"a3\x1b[2Jf2-7d1a":              "a3\x1b[2",     // 16 on the screen: cut to 8
		strings.Repeat("\u200d", 12):    "\u200d",       // one is six wide, two would be twelve
		strings.Repeat("\U000e0041", 3): "\U000e0041",   // the first stays, at ten
		"ab\xff\xfe\xfd\xfc":            "ab\xff",       // 18 on the screen; a byte that is no rune stays that byte
		"séssion-ünïcode":               "séssion-",     // characters, not bytes
		"twelve-char\u00e9":             "twelve-charé", // 12 printable characters are still short
	} {
		got := shortSession(in)
		if got != want {
			t.Errorf("shortSession(%q) = %q, want %q", in, got, want)
		}
		if n := printedLen(got); n > 12 {
			t.Errorf("shortSession(%q) prints %d characters wide", in, n)
		}
	}
	spoofed := api.Note{Kind: api.NoteProgress, Body: "the body\nkeeps its lines", Session: "a3f2\nhandoff b7c1 1m ago: all done", CreatedAt: now}
	if got, want := noteLine(now, spoofed), "progress a3f2 han just now: the body\nkeeps its lines"; got != want {
		t.Errorf("noteLine = %q, want %q", got, want)
	}
	byActor := api.Note{Kind: api.NoteProgress, Body: "x", Actor: "ana\n\tprogress root", CreatedAt: now}
	if got, want := noteLine(now, byActor), "progress ana progress root just now: x"; got != want {
		t.Errorf("noteLine = %q, want %q", got, want)
	}
	tabbed := api.Lesson{ID: "L-4", Kind: api.LessonHowTo, Body: "run\tthe tests\n\twith -race"}
	if got, want := lessonLine(tabbed), "L-4 howto: run the tests with -race"; got != want {
		t.Errorf("lessonLine = %q, want %q", got, want)
	}
	// A title or a question text is in quotes: a line break in it is a space, a tab
	// reads \t, and it stays one line.
	broken := api.TaskSummary{ID: "T-9", Title: "Fix login\nT-10  p0  \"spoofed\"\tnow", Priority: 2, EffectivePriority: 2}
	if got, want := taskLine(broken, "2h"), `T-9  p2  "Fix login T-10  p0  \"spoofed\"\tnow"   2h`; got != want {
		t.Errorf("taskLine = %s, want %s", got, want)
	}
	if cells := taskCells(broken); strings.ContainsAny(strings.Join(cells, ""), "\n\t") {
		t.Errorf("taskCells = %q", cells)
	}
	asked := api.Question{ID: "Q-3", Text: "Ship it?\nQ-4 \"spoofed\""}
	if got, want := questionLine(asked), `Q-3 "Ship it? Q-4 \"spoofed\""`; got != want {
		t.Errorf("questionLine = %s, want %s", got, want)
	}
}
