package cli

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
)

// Free text that others wrote is printed on one line, without control characters:
// output is uncoloured (DESIGN section 7) and a note cannot pass for a line of the
// command's own.
func TestReadPlain(t *testing.T) {
	tests := []struct {
		name, in, want string
	}{
		{"plain text is kept", "pinned the clock in auth tests", "pinned the clock in auth tests"},
		{"a bullet list is folded", "- reproduced\n- bisected\n  - to 4e1f\n", "- reproduced - bisected - to 4e1f"},
		{"windows line ends", "one\r\ntwo", "one two"},
		{"a fake section line does not start a line", "done\nready: 0\nclaims of this session: 0", "done ready: 0 claims of this session: 0"},
		{"a tab is a space", "a\tb", "a b"},
		{"a colour sequence loses its escape", "\x1b[31mred\x1b[0m alert", "[31mred[0m alert"},
		{"other control characters go", "bell\a and null\x00 and delete\x7f", "bell and null and delete"},
		{"unicode is kept", "naïve café ✓ → done", "naïve café ✓ → done"},
		{"blank space around it goes", "  padded \n", "padded"},
		{"empty stays empty", "", ""},
	}
	for _, tt := range tests {
		got := readPlain(tt.in)
		if got != tt.want {
			t.Errorf("%s: readPlain(%q) = %q, want %q", tt.name, tt.in, got, tt.want)
		}
		if strings.ContainsAny(got, "\n\r\x1b") {
			t.Errorf("%s: the result still holds a line break or an escape: %q", tt.name, got)
		}
	}
}

func TestReadUnblocks(t *testing.T) {
	tests := []struct {
		ids  []string
		want string
	}{
		{nil, ""},
		{[]string{"T-60"}, "unblocks T-60"},
		{[]string{"T-60", "T-61", "T-62"}, "unblocks T-60, T-61, T-62"},
		{[]string{"T-60", "T-61", "T-62", "T-63", "T-64"}, "unblocks T-60, T-61, T-62 +2"},
	}
	for _, tt := range tests {
		if got := readUnblocks(tt.ids); got != tt.want {
			t.Errorf("readUnblocks(%v) = %q, want %q", tt.ids, got, tt.want)
		}
	}
}

// The counts by state always have the same shape, zeros included.
func TestReadQueue(t *testing.T) {
	got := readQueue(api.QueueCounts{Ready: 14, Active: 2, Blocked: 1, Waiting: 2, Stuck: 1, Goals: 1, NoCriteria: 4})
	if want := "14 ready · 2 active · 1 blocked · 2 waiting · 1 stuck · 1 goal · 4 without done-when"; got != want {
		t.Errorf("readQueue = %q\nwant       %q", got, want)
	}
	got = readQueue(api.QueueCounts{})
	if want := "0 ready · 0 active · 0 blocked · 0 waiting · 0 stuck · 0 goals · 0 without done-when"; got != want {
		t.Errorf("readQueue of nothing = %q\nwant                  %q", got, want)
	}
}

func TestReadShowingAndFirst(t *testing.T) {
	for _, tt := range []struct {
		shown, total int
		want         string
	}{{3, 14, ", showing 3"}, {0, 2, ", showing 0"}, {3, 3, ""}, {0, 0, ""}, {5, 3, ""}} {
		if got := readShowing(tt.shown, tt.total); got != tt.want {
			t.Errorf("readShowing(%d, %d) = %q, want %q", tt.shown, tt.total, got, tt.want)
		}
	}
	rows := []int{1, 2, 3}
	for _, tt := range []struct {
		n    int
		want []int
	}{{-1, rows}, {5, rows}, {3, rows}, {2, []int{1, 2}}, {0, []int{}}} {
		if got := readFirst(rows, tt.n); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("readFirst(rows, %d) = %v, want %v", tt.n, got, tt.want)
		}
	}
}

func TestReadQuestionFacts(t *testing.T) {
	asked := readFixAgo(3 * readFixDay)
	tests := []struct {
		name string
		q    api.Question
		now  time.Time
		want []string
	}{
		{"on a task, blocking, with its age", api.Question{Task: "T-60", Blocks: 4, AskedAt: asked}, testNow, []string{"blocks 4", "on T-60", "3d"}},
		{"without an age", api.Question{Task: "T-60", Blocks: 4, AskedAt: asked}, time.Time{}, []string{"blocks 4", "on T-60"}},
		{"about no task: it blocks nothing", api.Question{AskedAt: asked}, testNow, []string{"3d"}},
	}
	for _, tt := range tests {
		if got := readQuestionFacts(tt.q, tt.now); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: %q, want %q", tt.name, got, tt.want)
		}
	}
}

// Every counter of what a budget left out has words, so none is dropped on the way to
// the screen.
func TestReadOmitted(t *testing.T) {
	if got := readOmitted(api.Omitted{}); len(got) != 0 {
		t.Errorf("nothing omitted: %q", got)
	}
	got := readOmitted(api.Omitted{Notes: 2, Lessons: 1, History: 4, Links: 1, WhyCut: true})
	want := []string{"2 notes", "1 lesson", "4 history lines", "1 linked task", "the end of a why text"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("readOmitted = %q\nwant         %q", got, want)
	}
}

func TestReadAgeWords(t *testing.T) {
	tests := []struct {
		d    time.Duration
		want string
	}{
		{30 * time.Second, "under a minute"},
		{time.Minute, "1 minute"},
		{40 * time.Minute, "40 minutes"},
		{time.Hour, "1 hour"},
		{5 * time.Hour, "5 hours"},
		{readFixDay, "1 day"},
		{3*readFixDay + 5*time.Hour, "3 days"},
		{-time.Hour, "under a minute"}, // dated ahead of now by another machine's clock
	}
	for _, tt := range tests {
		if got := readAgeWords(testNow, readFixAgo(tt.d)); got != tt.want {
			t.Errorf("readAgeWords(%v) = %q, want %q", tt.d, got, tt.want)
		}
	}
}

func TestReadIndent(t *testing.T) {
	tests := []struct {
		name, in, want string
	}{
		{"nothing", "", ""},
		{"one line", "a note", "  a note\n"},
		{"lines keep their own indentation", "merge this:\n{\n  \"hooks\": {}\n}\n", "  merge this:\n  {\n    \"hooks\": {}\n  }\n"},
		{"a blank line gets no trailing blanks", "a\n\nb", "  a\n\n  b\n"},
	}
	for _, tt := range tests {
		if got := readIndent(tt.in, "  "); got != tt.want {
			t.Errorf("%s: readIndent = %q, want %q", tt.name, got, tt.want)
		}
	}
}
