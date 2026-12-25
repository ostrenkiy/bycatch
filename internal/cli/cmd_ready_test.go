package cli

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

// readFixReady is the queue of the DESIGN section 7 transcript: three of fourteen ready
// tasks, the first one urgent only through the task it blocks.
func readFixReady() api.ReadyResult {
	p := readFixPrime()
	return api.ReadyResult{Tasks: p.Ready, Total: 14, Queue: p.Queue}
}

// The flags of DESIGN section 7 become the operation's arguments.
func TestReadyArgs(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want map[string]any
	}{
		{"no flags leave the defaults to the core", []string{"ready"}, map[string]any{}},
		{"--limit", []string{"ready", "--limit", "25"}, map[string]any{"limit": readFixNum(25)}},
		{"--label repeats: any of them", []string{"ready", "--label", "backend", "--label=ci"}, map[string]any{"labels": []any{"backend", "ci"}}},
		{"a label with a comma is one label", []string{"ready", "--label", "ci,slow"}, map[string]any{"labels": []any{"ci,slow"}}},
		{"a label that starts with a dash", []string{"ready", "--label", "-urgent"}, map[string]any{"labels": []any{"-urgent"}}},
		{"blank space around a label goes", []string{"ready", "--label", " docs ", "--limit=3", "--json"}, map[string]any{"labels": []any{"docs"}, "limit": readFixNum(3)}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			x := newTestCLI(t)
			x.Fake.reply(api.OpReady, readFixReady())
			if r := x.run(tt.args...); r.Code != api.ExitOK || r.Stderr != "" {
				t.Fatalf("exit %d, stderr %q", r.Code, r.Stderr)
			}
			if got := readFixArgs(t, x, api.OpReady); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("arguments = %v, want %v", got, tt.want)
			}
		})
	}
}

// The shape of DESIGN section 7: the count, then one task per line in hand-out order
// with what it unblocks and its age, a priority raised by inheritance shown as p3→p0.
func TestReadyText(t *testing.T) {
	x := newTestCLI(t)
	x.Fake.reply(api.OpReady, readFixReady())
	r := x.run("ready")
	want := `ready 14, showing 3
T-52  p3→p0  "Bump parser dependency"    unblocks T-60 · 3d
T-45  p1     "Speed up the importer"     2h
T-90  p2     "Document the export flag"  5d
live tasks: 14 ready · 2 active · 1 blocked · 2 waiting · 1 stuck · 3 goals · 0 without done-when
`
	if r.Code != api.ExitOK || r.Stderr != "" || r.Stdout != want {
		t.Errorf("exit %d, stderr %q, stdout:\n%s\nwant:\n%s", r.Code, r.Stderr, r.Stdout, want)
	}
	// Ids come first on a line.
	for _, line := range strings.Split(strings.TrimSuffix(r.Stdout, "\n"), "\n")[1:4] {
		if !strings.HasPrefix(line, "T-") {
			t.Errorf("a task line does not start with its id: %q", line)
		}
	}
}

func TestReadyTextVariants(t *testing.T) {
	queue := "live tasks: 0 ready · 2 active · 1 blocked · 0 waiting · 0 stuck · 1 goal · 0 without done-when\n"
	counts := api.QueueCounts{Active: 2, Blocked: 1, Goals: 1}

	labelled := readFixTask("T-7", "Cache the schema", 2, 40*time.Minute)
	labelled.Labels = []string{"backend"}
	many := readFixTask("T-8", "Unblock the release", 0, readFixDay)
	many.Labels = []string{"release", "ci"}
	many.Unblocks = []string{"T-20", "T-21", "T-22", "T-23"}
	long := readFixTask("T-9", strings.Repeat("word ", 30), 2, 0)

	tests := []struct {
		name   string
		res    api.ReadyResult
		labels []string
		want   string
	}{
		{
			name: "nothing ready: the last line says where the live work is",
			res:  api.ReadyResult{Queue: counts},
			want: "ready 0\n" + queue,
		},
		{
			name: "everything shown: no showing",
			res:  api.ReadyResult{Tasks: []api.TaskSummary{labelled}, Total: 1, Queue: counts},
			want: "ready 1\n" + `T-7  p2  "Cache the schema"  label backend · 40m` + "\n" + queue,
		},
		{
			name:   "a label filter is repeated in the count",
			res:    api.ReadyResult{Tasks: []api.TaskSummary{many, labelled}, Total: 5, Queue: counts},
			labels: []string{"backend", "release"},
			want: "ready 5 with label backend or release, showing 2\n" +
				`T-8  p0  "Unblock the release"  unblocks T-20, T-21, T-22 +1 · labels release, ci · 1d` + "\n" +
				`T-7  p2  "Cache the schema"     label backend · 40m` + "\n" + queue,
		},
		{
			name:   "a filter that matches nothing",
			res:    api.ReadyResult{Queue: counts},
			labels: []string{"docs"},
			want:   "ready 0 with label docs\n" + queue,
		},
		{
			name: "a label is one word of its line whatever it holds",
			res: func() api.ReadyResult {
				odd := readFixTask("T-6", "Tidy", 2, readFixDay)
				odd.Labels = []string{"two\nlines", "bold\x1b[1m"}
				return api.ReadyResult{Tasks: []api.TaskSummary{odd}, Total: 1, Queue: counts}
			}(),
			want: "ready 1\n" + `T-6  p2  "Tidy"  labels two lines, bold[1m · 1d` + "\n" + queue,
		},
		{
			name: "a title is cut at 80 characters",
			res:  api.ReadyResult{Tasks: []api.TaskSummary{long}, Total: 1, Queue: counts},
			want: "ready 1\n" + `T-9  p2  "` + strings.TrimSuffix(strings.Repeat("word ", 16), " ") + `…"  <1m` + "\n" + queue,
		},
	}
	for _, tt := range tests {
		if got := readyText(tt.res, tt.labels, testNow); got != tt.want {
			t.Errorf("%s:\n%s\nwant:\n%s", tt.name, got, tt.want)
		}
	}
}

func TestReadyJSON(t *testing.T) {
	x := newTestCLI(t)
	want := readFixReady()
	x.Fake.reply(api.OpReady, want)
	r := x.run("ready", "--json")
	var got api.ReadyResult
	oneJSON(t, r.Stdout, &got)
	if r.Code != api.ExitOK || r.Stderr != "" || !reflect.DeepEqual(got, want) {
		t.Errorf("exit %d, stderr %q\n got  %+v\n want %+v", r.Code, r.Stderr, got, want)
	}
}

func TestReadyErrors(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		wantErr  string
		wantHint string
	}{
		{"an argument it does not take", []string{"ready", "backend"}, `unexpected argument "backend"`, brand.Cmd("ready", "--help")},
		{"an empty label", []string{"ready", "--label", " "}, "--label is empty", "give --label a value, or leave the flag out"},
		{"a label without a value", []string{"ready", "--label"}, "--label needs a value", brand.Cmd("ready", "--help")},
		{"a negative limit", []string{"ready", "--limit", "-3"}, "--limit cannot be negative", brand.Cmd("ready", "--help")},
		{"a flag with one dash", []string{"ready", "-limit", "3"}, `unexpected argument "-limit"`, "flags take two dashes: --limit"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			x := newTestCLI(t)
			r := x.run(tt.args...)
			if r.Code != api.ExitUsage || r.Stdout != "" || !strings.Contains(r.Stderr, "error: "+tt.wantErr) || !strings.Contains(r.Stderr, "  try: "+tt.wantHint) {
				t.Errorf("exit %d, stdout %q, stderr %q", r.Code, r.Stdout, r.Stderr)
			}
			if len(x.Fake.Calls) != 0 {
				t.Errorf("the operation ran")
			}
		})
	}

	t.Run("the core's error is printed as it is", func(t *testing.T) {
		x := newTestCLI(t)
		x.Fake.fail(api.OpReady, api.Errorf(api.CodeUnavailable, "the store is busy").Hint("try again in a moment"))
		r := x.run("ready")
		if r.Code != api.ExitFailure || r.Stdout != "" || r.Stderr != "error: the store is busy\n  try: try again in a moment\n" {
			t.Errorf("exit %d, stdout %q, stderr %q", r.Code, r.Stdout, r.Stderr)
		}
	})
}

// Repeatable flags are read through pflag.SliceValue.GetSlice: a value with a comma or
// a quote in it is one value, never CSV-decoded, and an empty value is a usage error
// rather than a flag left out.
func TestRepeatableFlagsAreTakenAsGiven(t *testing.T) {
	x := newTestCLI(t)
	x.Fake.reply(api.OpReady, readFixReady())
	r := x.run("ready", "--label", `a,b`, "--label", `"q"`)
	if r.Code != api.ExitOK {
		t.Fatalf("exit %d, stderr %q", r.Code, r.Stderr)
	}
	if got, want := x.Fake.only(t).Args, `{"labels":["a,b","\"q\""]}`; got != want {
		t.Errorf("args = %s, want %s", got, want)
	}

	for _, args := range [][]string{{"ready", "--label", ""}, {"ready", "--label", "ci", "--label="}} {
		x := newTestCLI(t)
		r := x.run(args...)
		if r.Code != api.ExitUsage || !strings.Contains(r.Stderr, "error: --label is empty") || len(x.Fake.Calls) != 0 {
			t.Errorf("%q: exit %d, stderr %q, %d calls", args, r.Code, r.Stderr, len(x.Fake.Calls))
		}
	}
}
