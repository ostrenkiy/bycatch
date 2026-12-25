package cli

import (
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

// reopenTask is the task a reopen answers with.
var reopenTask = api.TaskSummary{ID: "T-38", Title: "Stabilise auth tests", Status: api.StatusOpen, State: api.StateReady, Priority: 2, EffectivePriority: 2, CreatedAt: testNow}

// `reopen T [TEXT] [--because TEXT]`, with --reason as an alias (DESIGN section 7).
func TestReopenArguments(t *testing.T) {
	bullets := "- fails on CI since the clock change\n- passes locally"
	writeArgsTable(t, api.OpReopen, api.ReopenResult{Task: reopenTask}, []writeArgsCase[api.ReopenArgs]{
		{name: "the failure as an argument", args: []string{"reopen", "T-38", "fails again on CI since the clock change"},
			want: api.ReopenArgs{Task: "T-38", Because: "fails again on CI since the clock change"}},
		{name: "the failure with --because", args: []string{"reopen", "T-38", "--because", "fails again on CI"},
			want: api.ReopenArgs{Task: "T-38", Because: "fails again on CI"}},
		{name: "the failure with --reason, the flag of cancel", args: []string{"reopen", "--reason=fails again on CI", "38"},
			want: api.ReopenArgs{Task: "T-38", Because: "fails again on CI"}},
		{name: "no text: enough to undo a cancel or a merge", args: []string{"reopen", "t87"}, want: api.ReopenArgs{Task: "T-87"}},
		{name: "a failure that is a bullet list", args: []string{"reopen", "T-38", bullets}, want: api.ReopenArgs{Task: "T-38", Because: bullets}},
		{name: "a failure that starts with two dashes", args: []string{"reopen", "T-38", "--race still reports the data race"},
			want: api.ReopenArgs{Task: "T-38", Because: "--race still reports the data race"}},
		{name: "a flag value that starts with a dash", args: []string{"reopen", "T-38", "--because", "-count=50 fails"},
			want: api.ReopenArgs{Task: "T-38", Because: "-count=50 fails"}},
		{name: "the failure from stdin", args: []string{"reopen", "T-38", "-"}, stdin: bullets + "\n", want: api.ReopenArgs{Task: "T-38", Because: bullets}},
		{name: "the failure from stdin through the flag", args: []string{"reopen", "T-38", "--because", "-"}, stdin: "from a pipe\n",
			want: api.ReopenArgs{Task: "T-38", Because: "from a pipe"}},
	})
}

func TestReopenUsage(t *testing.T) {
	writeUsageTable(t, "reopen", []writeUsageCase{
		{name: "no task", args: []string{"reopen"}, wantErr: "missing task id"},
		{name: "the text and no task", args: []string{"reopen", "it fails again"}, wantErr: `"it fails again" is not an id`},
		{name: "the text twice: argument and flag", args: []string{"reopen", "T-38", "fails", "--because", "fails again"}, wantErr: "the text is given twice: as an argument and as --because", wantHint: "give it once"},
		{name: "the text twice: both flags", args: []string{"reopen", "T-38", "--because", "a", "--reason", "b"}, wantErr: "the text is given twice: as --because and as --reason"},
		{name: "an empty --because", args: []string{"reopen", "T-38", "--because", ""}, wantErr: "--because is empty"},
		{name: "a blank argument", args: []string{"reopen", "T-38", " "}, wantErr: "the text is empty"},
		{name: "text that was not quoted", args: []string{"reopen", "T-38", "fails", "again"}, wantErr: `unexpected argument "again"`, wantHint: "in quotes"},
		{name: "a question id", args: []string{"reopen", "Q-7"}, wantErr: `"Q-7" is not a task id`},
	})
}

func TestReopenText(t *testing.T) {
	undone := api.TaskSummary{ID: "T-87", Title: "Login test fails randomly", Status: api.StatusOpen, State: api.StateReady, Priority: 2, EffectivePriority: 2}
	tests := []struct {
		name string
		res  api.ReopenResult
		want string
	}{
		{"a done task sent back", api.ReopenResult{Task: reopenTask}, "reopened T-38 \"Stabilise auth tests\", now ready\n"},
		// Rule 5: a done task has no live children, so done goals above it come back,
		// and a goal held for its check fails it. Rule 6: the bounce may hit the cap.
		{"with everything it brings about", api.ReopenResult{Task: reopenTask, Reopened: []string{"T-12", "T-3"}, CheckFailed: "T-12", Raised: []api.Question{writeRaisedQ}},
			"reopened T-38 \"Stabilise auth tests\", now ready\n" +
				"  also reopened: T-12, T-3 (done above it; to be checked again)\n" +
				"  check failed: T-12 does not pass its completion check; your claim on it was released\n" +
				writeRaisedLine},
		{"a cancel undone", api.ReopenResult{Task: undone, Undid: "cancel"}, "reopened T-87 \"Login test fails randomly\" (cancel undone), now ready\n"},
		// Rule 7: every merge can be undone, and what was moved goes back.
		{"a merge undone", api.ReopenResult{Task: undone, Undid: "merge", Restored: []string{"blocks T-60 (back from T-41)", `alias "Login test fails randomly" removed from T-41`}},
			`reopened T-87 "Login test fails randomly" (merge undone), now ready
  restored: blocks T-60 (back from T-41)
  restored: alias "Login test fails randomly" removed from T-41
`},
		{"reopened again by the same session", api.ReopenResult{Task: reopenTask, Already: true}, "T-38 was already reopened by this session; nothing changed\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			writeSame(t, tt.name, writeText(t, api.OpReopen, tt.res, "reopen", tt.res.Task.ID, "it fails again"), tt.want)
		})
	}
}

func TestReopenJSON(t *testing.T) {
	writeJSON(t, api.OpReopen, api.ReopenResult{Task: reopenTask, Undid: "merge", Restored: []string{"blocks T-60"}, Reopened: []string{"T-12"}, CheckFailed: "T-12", Raised: []api.Question{writeRaisedQ}},
		"reopen", "T-38", "it fails again")
}

func TestReopenErrors(t *testing.T) {
	t.Run("a done task needs the failure", func(t *testing.T) {
		x := newTestCLI(t)
		x.Fake.fail(api.OpReopen, api.Errorf(api.CodeUsage, "T-38 is done: say what fails").
			Hint("%s", brand.Cmd("reopen", "T-38", "--because", `"..."`)))
		r := x.run("reopen", "T-38")
		want := expand("error: T-38 is done: say what fails\n  try: {cmd} reopen T-38 --because \"...\"\n  try: {cmd} reopen --help\n")
		if r.Code != api.ExitUsage || r.Stdout != "" || r.Stderr != want {
			t.Errorf("exit %d, stdout %q, stderr:\n%s\nwant:\n%s", r.Code, r.Stdout, r.Stderr, want)
		}
	})

	t.Run("a live task: the text would be lost, so the conflict says where to put it", func(t *testing.T) {
		x := newTestCLI(t)
		x.Fake.fail(api.OpReopen, api.Errorf(api.CodeConflict, "T-38 is already open").
			Hint("%s", brand.Cmd("note", "T-38", "--problem", `"..."`)))
		r := x.run("reopen", "T-38", "it fails again")
		want := expand("error: T-38 is already open\n  try: {cmd} note T-38 --problem \"...\"\n")
		if r.Code != api.ExitConflict || r.Stdout != "" || r.Stderr != want {
			t.Errorf("exit %d, stdout %q, stderr:\n%s\nwant:\n%s", r.Code, r.Stdout, r.Stderr, want)
		}
	})
}
