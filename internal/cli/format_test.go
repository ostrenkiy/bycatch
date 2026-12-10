package cli

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/ostrenkiy/tq/internal/api"
	"github.com/ostrenkiy/tq/internal/brand"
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
}
