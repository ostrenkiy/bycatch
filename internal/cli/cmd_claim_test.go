package cli

import (
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/tq/internal/api"
	"github.com/ostrenkiy/tq/internal/brand"
	"github.com/ostrenkiy/tq/internal/project"
)

// claimDefaultTTL is the default claim lifetime as it travels: eight hours in seconds.
const claimDefaultTTL = 8 * 60 * 60

// claimProjectFile replaces the project named in the environment by a project file in
// the working directory, with the given claim_ttl.
func claimProjectFile(t *testing.T, x *testCLI, ttl string) {
	t.Helper()
	delete(x.Env, project.EnvProject)
	text := "project = \"demo-3fa9\"\nclaim_ttl = \"" + ttl + "\"\n"
	if err := os.WriteFile(filepath.Join(x.Dir, brand.ProjectFile()), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// `claim T | --next [--label L]… [--ttl DURATION] [--self-check] [--max-tokens N]`
// (DESIGN section 7). The lifetime is resolved here, on the client, and always sent:
// the flag, then the environment, then the project file, then eight hours.
func TestClaimArguments(t *testing.T) {
	tests := []struct {
		name  string
		args  []string
		setup func(t *testing.T, x *testCLI)
		want  api.ClaimArgs
	}{
		{name: "a task", args: []string{"claim", "T-41"}, want: api.ClaimArgs{Task: "T-41", TTLSeconds: claimDefaultTTL}},
		{name: "a bare number is a task here", args: []string{"claim", "41"}, want: api.ClaimArgs{Task: "T-41", TTLSeconds: claimDefaultTTL}},
		{name: "a task with its switches", args: []string{"claim", "t41", "--self-check", "--max-tokens", "800"},
			want: api.ClaimArgs{Task: "T-41", SelfCheck: true, MaxTokens: 800, TTLSeconds: claimDefaultTTL}},
		{name: "the top of the queue", args: []string{"claim", "--next"}, want: api.ClaimArgs{Next: true, TTLSeconds: claimDefaultTTL}},
		{name: "the top of the queue among labels", args: []string{"claim", "--next", "--label", "ci", "--label=flaky,slow"},
			want: api.ClaimArgs{Next: true, Labels: []string{"ci", "flaky,slow"}, TTLSeconds: claimDefaultTTL}},
		{name: "--next with --self-check goes through as given", args: []string{"claim", "--self-check", "--next"},
			want: api.ClaimArgs{Next: true, SelfCheck: true, TTLSeconds: claimDefaultTTL}},

		{name: "a lifetime in hours", args: []string{"claim", "T-41", "--ttl", "2h"}, want: api.ClaimArgs{Task: "T-41", TTLSeconds: 7200}},
		{name: "a lifetime in days", args: []string{"claim", "--next", "--ttl=3d"}, want: api.ClaimArgs{Next: true, TTLSeconds: 259200}},
		{name: "a lifetime in seconds", args: []string{"claim", "T-41", "--ttl", "90s"}, want: api.ClaimArgs{Task: "T-41", TTLSeconds: 90}},
		{name: "the environment sets the lifetime", args: []string{"claim", "T-41"},
			setup: func(t *testing.T, x *testCLI) { x.Env[project.EnvClaimTTL] = "90m" },
			want:  api.ClaimArgs{Task: "T-41", TTLSeconds: 5400}},
		{name: "the project file sets the lifetime", args: []string{"claim", "T-41"},
			setup: func(t *testing.T, x *testCLI) { claimProjectFile(t, x, "2h") },
			want:  api.ClaimArgs{Task: "T-41", TTLSeconds: 7200}},
		{name: "the environment wins over the project file", args: []string{"claim", "T-41"},
			setup: func(t *testing.T, x *testCLI) {
				claimProjectFile(t, x, "2h")
				x.Env[project.EnvClaimTTL] = "45m"
			},
			want: api.ClaimArgs{Task: "T-41", TTLSeconds: 2700}},
		{name: "the flag wins over both", args: []string{"claim", "T-41", "--ttl", "30m"},
			setup: func(t *testing.T, x *testCLI) {
				claimProjectFile(t, x, "2h")
				x.Env[project.EnvClaimTTL] = "45m"
			},
			want: api.ClaimArgs{Task: "T-41", TTLSeconds: 1800}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			x := newTestCLI(t)
			if tt.setup != nil {
				tt.setup(t, x)
			}
			x.Fake.reply(api.OpClaim, api.ClaimResult{Claimed: true, Brief: briefDesign()})
			r := x.run(tt.args...)
			if r.Code != api.ExitOK {
				t.Fatalf("exit %d\nstderr: %s", r.Code, r.Stderr)
			}
			call := x.Fake.only(t)
			var got api.ClaimArgs
			call.decodeArgs(t, &got)
			if call.Op != api.OpClaim || !reflect.DeepEqual(got, tt.want) {
				t.Errorf("%s %s\nwant %+v", call.Op, call.Args, tt.want)
			}
		})
	}
}

func TestClaimUsage(t *testing.T) {
	writeUsageTable(t, "claim", []writeUsageCase{
		{name: "neither a task nor --next", args: []string{"claim"}, wantErr: "missing task id, or --next for the top of the ready queue", wantHint: brand.Cmd("claim", "--next")},
		{name: "the queue is offered too", args: []string{"claim"}, wantErr: "missing task id", wantHint: brand.Cmd("ready")},
		{name: "a task and --next", args: []string{"claim", "--next", "T-41"}, wantErr: "--next takes the top of the ready queue; it does not go with the id T-41", wantHint: brand.Cmd("claim", "T-41")},
		{name: "a label with a task", args: []string{"claim", "T-41", "--label", "ci"}, wantErr: "--label chooses among ready tasks for --next; T-41 is named outright"},
		{name: "a blank label", args: []string{"claim", "--next", "--label", " "}, wantErr: "--label is empty"},
		{name: "a question id", args: []string{"claim", "Q-7"}, wantErr: `"Q-7" is not a task id`},
		{name: "the switch without its dashes", args: []string{"claim", "next"}, wantErr: `"next" is not an id`, wantHint: "for the top of the ready queue: " + brand.Cmd("claim", "--next")},
		{name: "two tasks", args: []string{"claim", "T-41", "T-42"}, wantErr: `unexpected argument "T-42"`},
		{name: "a lifetime that is no duration", args: []string{"claim", "T-41", "--ttl", "soon"}, wantErr: `--ttl: "soon" is not a duration`, wantHint: "30m, 8h, 36h or 3d"},
		{name: "a lifetime under a second", args: []string{"claim", "T-41", "--ttl", "500ms"}, wantErr: "--ttl: a claim has to last at least one second"},
		{name: "a negative lifetime", args: []string{"claim", "--next", "--ttl", "-2h"}, wantErr: "--ttl: a claim has to last at least one second"},
		{name: "a negative budget", args: []string{"claim", "T-41", "--max-tokens", "-1"}, wantErr: "--max-tokens cannot be negative"},
	})
}

// The transcript of DESIGN section 7: one line that says the task is the caller's and
// until when, then the same body as `show`.
func TestClaimText(t *testing.T) {
	claimed := api.ClaimResult{Claimed: true, Brief: briefDesign()}
	got := writeText(t, api.OpClaim, claimed, "claim", "--next")
	writeSame(t, "claim --next", got, "claimed T-41, yours until 22:10 UTC (8h)\n"+briefDesignText)

	body := writeText(t, api.OpShow, api.ShowResult{Brief: briefDesign()}, "show", "T-41")
	if _, rest, _ := strings.Cut(got, "\n"); rest != body {
		t.Errorf("after its first line claim does not print what show prints:\n--- claim\n%s--- show\n%s", rest, body)
	}

	// A claim that lasts into another day says which day; the lifetime shows its two
	// largest units.
	long := briefDesign()
	long.Task.Claim.ExpiresAt = testNow.Add(36*time.Hour + 30*time.Minute)
	got = writeText(t, api.OpClaim, api.ClaimResult{Claimed: true, Brief: long}, "claim", "T-41", "--ttl", "36h30m")
	if first, _, _ := strings.Cut(got, "\n"); first != "claimed T-41, yours until Jan 7 02:40 UTC (1d12h)" {
		t.Errorf("first line = %q", first)
	}
}

// The first line never invents a lifetime: it is printed only when the claim carries
// both of its times.
func TestClaimLine(t *testing.T) {
	brief := func(cl *api.Claim) *api.Brief {
		b := briefDesign()
		b.Task.Claim = cl
		return b
	}
	expires := testNow.Add(2 * time.Hour)
	tests := []struct {
		name string
		res  api.ClaimResult
		want string
	}{
		{"both times", api.ClaimResult{Claimed: true, Brief: brief(&api.Claim{ClaimedAt: testNow, ExpiresAt: expires, Yours: true})}, "claimed T-41, yours until 16:10 UTC (2h)"},
		{"no time of claiming", api.ClaimResult{Claimed: true, Brief: brief(&api.Claim{ExpiresAt: expires, Yours: true})}, "claimed T-41, yours until 16:10 UTC"},
		{"no claim in the brief", api.ClaimResult{Claimed: true, Brief: brief(nil)}, "claimed T-41"},
		{"already held, no claim in the brief", api.ClaimResult{Claimed: true, Already: true, Check: api.CheckSelf, Brief: brief(nil)}, "T-41 is already yours for its completion check (self)"},
		{"already held: the lifetime is the old claim's, so only the new expiry is said",
			api.ClaimResult{Claimed: true, Already: true, Brief: brief(&api.Claim{ClaimedAt: writeAgo(5 * time.Hour), ExpiresAt: expires, Yours: true})}, "T-41 is already yours; renewed until 16:10 UTC"},
	}
	for _, tt := range tests {
		if got := claimLine(testNow, tt.res); got != tt.want {
			t.Errorf("%s:\n got  %s\n want %s", tt.name, got, tt.want)
		}
	}
}

// Everything else a claim reports is printed after the brief: a goal taken for its
// completion check, a task that was the session's already, what else the session
// holds, and what --next passed over for it.
func TestClaimConsequences(t *testing.T) {
	also := []api.TaskSummary{
		{ID: "T-52", Title: "Bump parser dependency", Status: api.StatusActive, State: api.StateActive, Priority: 3, EffectivePriority: 0,
			Claim: &api.Claim{Session: testSession, Actor: testActor, ClaimedAt: writeAgo(time.Hour), ExpiresAt: testNow.Add(7 * time.Hour), Yours: true}},
		{ID: "T-190", Title: "Document the export flag", Status: api.StatusActive, State: api.StateActive, Priority: 2, EffectivePriority: 2,
			Claim: &api.Claim{Session: testSession, Actor: testActor, ClaimedAt: writeAgo(2 * time.Hour), ExpiresAt: testNow.Add(30 * time.Hour), Yours: true}},
	}
	skipped := []api.Skipped{{ID: "T-12", Reason: "you did its children"}, {ID: "T-40", Reason: "you released it"}}
	tail := `also held by this session
  T-52   p3→p0  "Bump parser dependency"    until 21:10 UTC
  T-190  p2     "Document the export flag"  until Jan 6 20:10 UTC
skipped  T-12  you did its children
         T-40  you released it
`
	tests := []struct {
		name string
		res  api.ClaimResult
		want string
	}{
		{"also held and skipped", api.ClaimResult{Claimed: true, Brief: briefDesign(), AlsoHeld: also, Skipped: skipped},
			"claimed T-41, yours until 22:10 UTC (8h)\n" + briefDesignText + tail},
		{"a goal taken for its completion check", api.ClaimResult{Claimed: true, Check: api.CheckIndependent, Brief: briefDesign()},
			"claimed T-41 for its completion check (independent), yours until 22:10 UTC (8h)\n" + briefDesignText},
		{"a check the session runs on its own work", api.ClaimResult{Claimed: true, Check: api.CheckSelf, Brief: briefDesign()},
			"claimed T-41 for its completion check (self), yours until 22:10 UTC (8h)\n" + briefDesignText},
		{"already the session's: nothing changed but the expiry", api.ClaimResult{Claimed: true, Already: true, Brief: briefDesign(), AlsoHeld: also[:1]},
			"T-41 is already yours; renewed until 22:10 UTC\n" + briefDesignText + "also held by this session\n  T-52  p3→p0  \"Bump parser dependency\"  until 21:10 UTC\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			writeSame(t, tt.name, writeText(t, api.OpClaim, tt.res, "claim", "--next"), tt.want)
		})
	}
}

// --next with nothing to hand out is not an error: exit 0, and where the live work is.
func TestClaimNothingToHandOut(t *testing.T) {
	held := []api.TaskSummary{
		{ID: "T-41", Title: "Fix flaky login test", Status: api.StatusActive, State: api.StateActive, Priority: 1, EffectivePriority: 1,
			Claim: &api.Claim{Session: "b7c1", Actor: "codex", ClaimedAt: writeAgo(time.Hour), ExpiresAt: testNow.Add(8 * time.Hour)}},
		{ID: "T-52", Title: "Bump parser dependency", Status: api.StatusActive, State: api.StateActive, Priority: 3, EffectivePriority: 3,
			Claim: &api.Claim{Session: "0b5c6f0e-7d1a-4c3b-9a2e-5f6d7c8b9a01", Actor: "claude-code", ClaimedAt: writeAgo(time.Hour), ExpiresAt: testNow.Add(2 * time.Hour)}},
	}
	res := api.ClaimResult{
		Queue: &api.QueueCounts{Ready: 1, Active: 2, Blocked: 1, Waiting: 3, Stuck: 1, Goals: 2, NoCriteria: 4},
		AlsoHeld: []api.TaskSummary{{ID: "T-190", Title: "Document the export flag", Status: api.StatusActive, State: api.StateActive, Priority: 2, EffectivePriority: 2,
			Claim: &api.Claim{Session: testSession, Actor: testActor, ClaimedAt: writeAgo(time.Hour), ExpiresAt: testNow.Add(7 * time.Hour), Yours: true}}},
		Held:    held,
		Skipped: []api.Skipped{{ID: "T-12", Reason: "you did its children"}},
	}
	writeSame(t, "claim --next", writeText(t, api.OpClaim, res, "claim", "--next"), `nothing to claim
queue    ready 1 · active 2 · blocked 1 · waiting 3 · stuck 1 · goals 2 · no-criteria 4
held by this session
  T-190  p2  "Document the export flag"  until 21:10 UTC
held by other sessions
  T-41  p1  "Fix flaky login test"    b7c1 (codex) until 22:10 UTC
  T-52  p3  "Bump parser dependency"  0b5c6f0e (claude-code) until 16:10 UTC
skipped  T-12  you did its children
`)

	// An empty backlog: the counts are printed all the same, zeros included.
	empty := api.ClaimResult{Queue: &api.QueueCounts{}}
	writeSame(t, "claim --next --label", writeText(t, api.OpClaim, empty, "claim", "--next", "--label", "ci", "--label", "docs"), `nothing to claim with label ci or docs
queue    ready 0 · active 0 · blocked 0 · waiting 0 · stuck 0 · goals 0 · no-criteria 0
`)
}

// The help names the defaults, so it has to name the ones the code uses.
func TestClaimAndShowHelpNameTheDefaults(t *testing.T) {
	claim, show := commandHelp(registry["claim"]), commandHelp(registry["show"])
	if want := "else " + span(project.DefaultClaimTTL) + "."; !strings.Contains(claim, want) {
		t.Errorf("the help of claim does not give the default lifetime as %q", want)
	}
	budget := "(default " + strconv.Itoa(briefDefaultBudget) + ")"
	if !strings.Contains(claim, budget) || !strings.Contains(show, budget) {
		t.Errorf("the help of claim and of show should give the budget as %q", budget)
	}
	if claimDefaultTTL != int(project.DefaultClaimTTL/time.Second) {
		t.Errorf("the default lifetime is %v, the tests assume %d seconds", project.DefaultClaimTTL, claimDefaultTTL)
	}
}

func TestClaimJSON(t *testing.T) {
	writeJSON(t, api.OpClaim, api.ClaimResult{Claimed: true, Check: api.CheckIndependent, Brief: briefDesign(), Skipped: []api.Skipped{{ID: "T-12", Reason: "you did its children"}}}, "claim", "--next")
	writeJSON(t, api.OpClaim, api.ClaimResult{Queue: &api.QueueCounts{Active: 2}}, "claim", "--next")
}

func TestClaimErrors(t *testing.T) {
	t.Run("a conflict names the holder", func(t *testing.T) {
		// The error shape of DESIGN section 7: the message, then one try: line per hint.
		x := newTestCLI(t)
		x.Fake.fail(api.OpClaim, api.Errorf(api.CodeConflict, "T-41 is held by session b7c1 (codex) until 22:10 UTC; last write 40m ago").
			Hint("%s", brand.Cmd("claim", "--next")).Hint("%s", brand.Cmd("show", "T-41")))
		r := x.run("claim", "T-41")
		want := expand("error: T-41 is held by session b7c1 (codex) until 22:10 UTC; last write 40m ago\n  try: {cmd} claim --next\n  try: {cmd} show T-41\n")
		if r.Code != api.ExitConflict || r.Stdout != "" || r.Stderr != want {
			t.Errorf("exit %d, stdout %q, stderr:\n%s\nwant:\n%s", r.Code, r.Stdout, r.Stderr, want)
		}

		r = x.run("claim", "T-41", "--json")
		if e := errorDoc(t, r.Stdout); r.Code != api.ExitConflict || e.Code != api.CodeConflict || len(e.Hints) != 2 || r.Stderr != "" {
			t.Errorf("--json: exit %d, error %+v, stderr %q", r.Code, e, r.Stderr)
		}
	})

	t.Run("a refused completion check keeps its hints in order", func(t *testing.T) {
		x := newTestCLI(t)
		x.Fake.fail(api.OpClaim, api.Errorf(api.CodeRefused, "T-12 is up for its completion check and this session did T-13, one of its children").
			Hint("leave the check to another session: %s", brand.Cmd("claim", "--next")).
			Hint("to check your own work anyway, add --self-check"))
		r := x.run("claim", "T-12")
		want := expand("error: T-12 is up for its completion check and this session did T-13, one of its children\n" +
			"  try: leave the check to another session: {cmd} claim --next\n  try: to check your own work anyway, add --self-check\n")
		if r.Code != api.ExitRefused || r.Stdout != "" || r.Stderr != want {
			t.Errorf("exit %d, stdout %q, stderr:\n%s\nwant:\n%s", r.Code, r.Stdout, r.Stderr, want)
		}
	})

	t.Run("no project", func(t *testing.T) {
		// The lifetime comes from the configuration, so a missing project is found
		// before the core is asked; it is not a mistake in how claim was typed.
		x := newTestCLI(t)
		delete(x.Env, project.EnvProject)
		r := x.run("claim", "--next")
		if r.Code != api.ExitNotFound || !strings.HasPrefix(r.Stderr, "error: no backlog found for "+x.Dir+"\n") {
			t.Errorf("exit %d, stderr %q", r.Code, r.Stderr)
		}
		if strings.Contains(r.Stderr, brand.Cmd("claim", "--help")) || len(x.Fake.Calls) != 0 {
			t.Errorf("a missing project points at the help of claim, or the operation ran:\n%s", r.Stderr)
		}
	})

	t.Run("a bad lifetime in the environment names the variable", func(t *testing.T) {
		x := newTestCLI(t)
		x.Env[project.EnvClaimTTL] = "tomorrow"
		r := x.run("claim", "--next")
		if r.Code != api.ExitUsage || !strings.HasPrefix(r.Stderr, "error: "+project.EnvClaimTTL+": ") || len(x.Fake.Calls) != 0 {
			t.Errorf("exit %d, stderr %q", r.Code, r.Stderr)
		}
	})

	writeEmptyAnswer(t, api.OpClaim, api.ClaimResult{Claimed: true}, "claim", "T-41")
}
