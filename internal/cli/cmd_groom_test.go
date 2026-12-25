package cli

import (
	"reflect"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

// readFixGroom is the messy backlog of the DESIGN section 7 transcript: three findings
// an agent can fix, with the commands the core suggests, and two that wait on a person.
func readFixGroom() api.GroomResult {
	return api.GroomResult{
		Findings: []api.Finding{
			{Kind: api.FindingDuplicates, IDs: []string{"T-41", "T-87"}, Reason: "",
				Suggest: []string{brand.Cmd("cancel", "T-87", "--dup-of", "T-41"), brand.Cmd("update", "T-87", "--related", "T-41")}},
			{Kind: api.FindingNoCriteria, IDs: []string{"T-90"},
				Suggest: []string{brand.Cmd("update", "T-90", "--done-when", `"..."`)}},
			{Kind: api.FindingOrphaned, IDs: []string{"T-66"}, Reason: "parent T-60 canceled",
				Suggest: []string{brand.Cmd("update", "T-66", "--parent", "none"), brand.Cmd("cancel", "T-66", "--reason", `"..."`)}},
			{Kind: api.FindingStuck, IDs: []string{"T-52"}, Reason: "released 3 times",
				Suggest: []string{brand.Cmd("show", "Q-12")}, WaitingOn: "Q-12"},
			{Kind: api.FindingOldQuestion, IDs: []string{"Q-7"}, Reason: "3 days, blocks 4",
				Suggest: []string{brand.Cmd("show", "Q-7")}, WaitingOn: "Q-7"},
		},
		Total:   3,
		Waiting: 2,
	}
}

const readFixGroomText = `duplicates?   T-41 ~ T-87
              {cmd} cancel T-87 --dup-of T-41
              {cmd} update T-87 --related T-41
no criteria   T-90
              {cmd} update T-90 --done-when "..."
orphaned      T-66   parent T-60 canceled
              {cmd} update T-66 --parent none
              {cmd} cancel T-66 --reason "..."
waiting on a person
stuck         T-52   released 3 times · {cmd} show Q-12
old question  Q-7    3 days, blocks 4 · {cmd} show Q-7
`

func TestGroomArgs(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want map[string]any
	}{
		{"no flags leave the default to the core", []string{"groom"}, map[string]any{}},
		{"--limit", []string{"groom", "--limit", "50"}, map[string]any{"limit": readFixNum(50)}},
		{"--check is the command line's own: it changes the exit code, not the question", []string{"groom", "--check", "--limit=5"}, map[string]any{"limit": readFixNum(5)}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			x := newTestCLI(t)
			x.run(tt.args...)
			if got := readFixArgs(t, x, api.OpGroom); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("arguments = %v, want %v", got, tt.want)
			}
		})
	}
}

// The shape of DESIGN section 7: each finding with its ids and reason, a fixable one
// followed by its commands, and the findings that wait on a person last under their
// own line.
func TestGroomText(t *testing.T) {
	x := newTestCLI(t)
	x.Fake.reply(api.OpGroom, readFixGroom())
	r := x.run("groom")
	if want := expand(readFixGroomText); r.Stdout != want {
		t.Errorf("stdout:\n%s\nwant:\n%s", r.Stdout, want)
	}
	// `groom` exits 0 whenever it ran: findings are its result, not a failure.
	if r.Code != api.ExitOK || r.Stderr != "" {
		t.Errorf("exit %d, stderr %q", r.Code, r.Stderr)
	}
}

// Spec, scenario 3: once the findings are fixed, groom reports nothing and exits 0.
func TestGroomOnACleanBacklogReportsNothing(t *testing.T) {
	x := newTestCLI(t)
	x.Fake.reply(api.OpGroom, api.GroomResult{Findings: []api.Finding{}})
	for _, args := range [][]string{{"groom"}, {"groom", "--check"}} {
		if r := x.run(args...); r.Code != api.ExitOK || r.Stdout != "" || r.Stderr != "" {
			t.Errorf("%v: exit %d, stdout %q, stderr %q; want exit 0 and no output", args, r.Code, r.Stdout, r.Stderr)
		}
	}
	// With --json the document says the same: nothing to fix, nothing waiting.
	r := x.run("groom", "--json")
	if r.Code != api.ExitOK || r.Stdout != `{"findings":[],"total":0,"waiting":0}`+"\n" {
		t.Errorf("--json: exit %d, stdout %q", r.Code, r.Stdout)
	}
}

func TestGroomTextVariants(t *testing.T) {
	stuck := api.Finding{Kind: api.FindingStuck, IDs: []string{"T-52"}, Reason: "released 3 times", Suggest: []string{brand.Cmd("show", "Q-12")}, WaitingOn: "Q-12"}
	tests := []struct {
		name string
		res  api.GroomResult
		want string
	}{
		{
			name: "a clean backlog reports nothing",
			res:  api.GroomResult{Findings: []api.Finding{}},
			want: "",
		},
		{
			name: "only findings that wait on a person: nothing above their line",
			res:  api.GroomResult{Findings: []api.Finding{stuck}, Waiting: 1},
			want: "waiting on a person\nstuck         T-52   released 3 times · {cmd} show Q-12\n",
		},
		{
			name: "the limit cut the list: what is behind it, and how to see it",
			res: api.GroomResult{
				Findings: []api.Finding{{Kind: api.FindingNoCriteria, IDs: []string{"T-90"}, Suggest: []string{brand.Cmd("update", "T-90", "--done-when", `"..."`)}}},
				Total:    7, Waiting: 2,
			},
			want: "no criteria   T-90\n              {cmd} update T-90 --done-when \"...\"\n" +
				"not shown: 6 to fix, 2 waiting on a person · {cmd} groom --limit 9\n",
		},
		{
			name: "the limit cut only the waiting ones",
			res:  api.GroomResult{Findings: []api.Finding{stuck}, Total: 0, Waiting: 4},
			want: "waiting on a person\nstuck         T-52   released 3 times · {cmd} show Q-12\n" +
				"not shown: 3 waiting on a person · {cmd} groom --limit 4\n",
		},
		{
			name: "reasons line up after ids of different lengths; a pair does not set the width",
			res: api.GroomResult{Findings: []api.Finding{
				{Kind: api.FindingDuplicates, IDs: []string{"T-1041", "T-1087"}, Reason: "filed with --new over a strong match"},
				{Kind: api.FindingOrphaned, IDs: []string{"T-6"}, Reason: "parent T-1060 canceled"},
				{Kind: api.FindingNoCriteria, IDs: []string{"T-1090"}, Reason: "filed by ana"},
			}, Total: 3},
			want: "duplicates?   T-1041 ~ T-1087   filed with --new over a strong match\n" +
				"orphaned      T-6      parent T-1060 canceled\n" +
				"no criteria   T-1090   filed by ana\n",
		},
		{
			name: "a finding that waits on a question its line does not name gets the question",
			res: api.GroomResult{Findings: []api.Finding{
				{Kind: api.FindingStuck, IDs: []string{"T-52"}, Reason: "released 3 times", WaitingOn: "Q-12"},
			}, Waiting: 1},
			want: "waiting on a person\nstuck         T-52   released 3 times · waits on Q-12\n",
		},
		{
			name: "another question's id that only starts the same does not count as naming it",
			res: api.GroomResult{Findings: []api.Finding{
				{Kind: api.FindingStuck, IDs: []string{"T-52"}, Reason: "released 3 times", Suggest: []string{brand.Cmd("show", "Q-12")}, WaitingOn: "Q-1"},
			}, Waiting: 1},
			want: "waiting on a person\nstuck         T-52   released 3 times · {cmd} show Q-12 · waits on Q-1\n",
		},
		{
			name: "a kind from a newer server keeps its name and its line",
			res: api.GroomResult{Findings: []api.Finding{
				{Kind: "stale-claim-of-a-dead-session", IDs: []string{"T-3"}, Reason: "idle 7h", Suggest: []string{brand.Cmd("show", "T-3")}},
			}, Total: 1},
			want: "stale-claim-of-a-dead-session  T-3   idle 7h\n              {cmd} show T-3\n",
		},
		{
			name: "a reason is one line whatever it quotes",
			res: api.GroomResult{Findings: []api.Finding{
				{Kind: api.FindingOrphaned, IDs: []string{"T-66"}, Reason: "parent \"Ship\nit\" canceled"},
			}, Total: 1},
			want: "orphaned      T-66   parent \"Ship it\" canceled\n",
		},
	}
	for _, tt := range tests {
		if got, want := groomText(tt.res), expand(tt.want); got != want {
			t.Errorf("%s:\n%s\nwant:\n%s", tt.name, got, want)
		}
	}
}

// Exit codes (DESIGN section 7): `groom` exits 0 whenever it ran; `groom --check`
// exits 7 when there are findings an agent can fix, and only then.
func TestGroomExitCodes(t *testing.T) {
	waitingOnly := api.GroomResult{Findings: readFixGroom().Findings[3:], Waiting: 2}
	tests := []struct {
		name string
		res  api.GroomResult
		args []string
		want int
	}{
		{"findings, no --check", readFixGroom(), []string{"groom"}, api.ExitOK},
		{"findings, --check", readFixGroom(), []string{"groom", "--check"}, api.ExitFindings},
		{"only findings that wait on a person, --check", waitingOnly, []string{"groom", "--check"}, api.ExitOK},
		{"clean, --check", api.GroomResult{Findings: []api.Finding{}}, []string{"groom", "--check"}, api.ExitOK},
		{"findings, --check=false", readFixGroom(), []string{"groom", "--check=false"}, api.ExitOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			x := newTestCLI(t)
			x.Fake.reply(api.OpGroom, tt.res)
			text := x.run(tt.args...)
			if text.Code != tt.want || text.Stderr != "" {
				t.Errorf("exit %d, want %d; stderr %q", text.Code, tt.want, text.Stderr)
			}
			// The result is printed whatever the exit code says.
			if want := groomText(tt.res); text.Stdout != want {
				t.Errorf("stdout:\n%s\nwant:\n%s", text.Stdout, want)
			}

			asJSON := x.run(append(tt.args, "--json")...)
			var got api.GroomResult
			oneJSON(t, asJSON.Stdout, &got)
			if asJSON.Code != tt.want || asJSON.Stderr != "" || !reflect.DeepEqual(got, tt.res) {
				t.Errorf("--json: exit %d, want %d; stderr %q; result %+v", asJSON.Code, tt.want, asJSON.Stderr, got)
			}
		})
	}
	if api.ExitFindings != 7 {
		t.Errorf("ExitFindings = %d, want 7", api.ExitFindings)
	}
}

func TestGroomErrors(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		wantErr string
	}{
		{"an argument it does not take", []string{"groom", "T-41"}, `unexpected argument "T-41"`},
		{"a negative limit", []string{"groom", "--limit", "-1"}, "--limit cannot be negative"},
		{"--check with a value that is not a switch", []string{"groom", "--check=maybe"}, "--check is a switch"},
		{"a flag it does not have", []string{"groom", "--fix"}, "unknown flag --fix"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			x := newTestCLI(t)
			r := x.run(tt.args...)
			if r.Code != api.ExitUsage || r.Stdout != "" || !strings.Contains(r.Stderr, "error: "+tt.wantErr) {
				t.Errorf("exit %d, stdout %q, stderr %q", r.Code, r.Stdout, r.Stderr)
			}
			if !strings.HasSuffix(r.Stderr, "  try: "+brand.Cmd("groom", "--help")+"\n") {
				t.Errorf("stderr should end with the help hint: %q", r.Stderr)
			}
			if len(x.Fake.Calls) != 0 {
				t.Errorf("the operation ran")
			}
		})
	}

	// A failure is a failure with or without --check: 7 means findings, nothing else.
	for _, args := range [][]string{{"groom"}, {"groom", "--check"}} {
		x := newTestCLI(t)
		x.Fake.fail(api.OpGroom, api.Errorf(api.CodeUnavailable, "the store is busy").Hint("try again in a moment"))
		r := x.run(args...)
		if r.Code != api.ExitFailure || r.Stdout != "" || r.Stderr != "error: the store is busy\n  try: try again in a moment\n" {
			t.Errorf("%v: exit %d, stdout %q, stderr %q", args, r.Code, r.Stdout, r.Stderr)
		}
	}
}
