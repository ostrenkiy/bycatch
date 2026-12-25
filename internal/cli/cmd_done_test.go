package cli

import (
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

// doneTask is the task a done answers with.
var doneTask = api.TaskSummary{ID: "T-41", Title: "Fix flaky login test", Status: api.StatusDone, State: api.StateDone, Priority: 1, EffectivePriority: 1,
	Outcome: "the login test no longer flakes", CreatedAt: testNow}

// `done T --outcome TEXT --evidence TEXT [--self-check]` (DESIGN section 7).
func TestDoneArguments(t *testing.T) {
	writeArgsTable(t, api.OpDone, api.DoneResult{Task: doneTask}, []writeArgsCase[api.DoneArgs]{
		{name: "an outcome and its evidence", args: []string{"done", "T-41", "--outcome", "the login test no longer flakes", "--evidence", "go test -count=200 ./auth passes; fixed in 4e1f"},
			want: api.DoneArgs{Task: "T-41", Outcome: "the login test no longer flakes", Evidence: "go test -count=200 ./auth passes; fixed in 4e1f"}},
		{name: "flags first, a bare number", args: []string{"done", "--evidence=e", "--outcome=o", "41"},
			want: api.DoneArgs{Task: "T-41", Outcome: "o", Evidence: "e"}},
		{name: "a goal checked by a session that did its children", args: []string{"done", "t12", "--outcome", "o", "--evidence", "e", "--self-check"},
			want: api.DoneArgs{Task: "T-12", Outcome: "o", Evidence: "e", SelfCheck: true}},
		{name: "evidence that starts with a dash", args: []string{"done", "T-41", "--outcome", "o", "--evidence", "- 200 runs pass\n- root cause in the note"},
			want: api.DoneArgs{Task: "T-41", Outcome: "o", Evidence: "- 200 runs pass\n- root cause in the note"}},
		{name: "evidence that looks like a flag", args: []string{"done", "T-41", "--outcome", "o", "--evidence=--json prints one document now"},
			want: api.DoneArgs{Task: "T-41", Outcome: "o", Evidence: "--json prints one document now"}},
		{name: "the evidence from stdin", args: []string{"done", "T-41", "--outcome", "o", "--evidence", "-"}, stdin: "ok  \tauth\t0.4s\nok  \tclock\t0.1s\n",
			want: api.DoneArgs{Task: "T-41", Outcome: "o", Evidence: "ok  \tauth\t0.4s\nok  \tclock\t0.1s"}},
	})
}

func TestDoneUsage(t *testing.T) {
	shape := brand.Cmd("done", "T-41", "--outcome", `"what is true now"`, "--evidence", `"what proves it"`)
	writeUsageTable(t, "done", []writeUsageCase{
		{name: "no task", args: []string{"done", "--outcome", "o", "--evidence", "e"}, wantErr: "missing task id"},
		{name: "neither flag", args: []string{"done", "T-41"}, wantErr: "missing --outcome and --evidence", wantHint: shape},
		{name: "no evidence", args: []string{"done", "T-41", "--outcome", "it works"}, wantErr: "missing --evidence: a task is closed with what is true now and what proves it", wantHint: shape},
		{name: "no outcome", args: []string{"done", "T-41", "--evidence", "tests pass"}, wantErr: "missing --outcome:", wantHint: shape},
		{name: "a blank outcome", args: []string{"done", "T-41", "--outcome", " ", "--evidence", "e"}, wantErr: "missing --outcome:"},
		{name: "the outcome as an argument", args: []string{"done", "T-41", "fixed the flake"}, wantErr: "done takes the outcome and the evidence as flags, not as arguments", wantHint: shape},
		{name: "a question id", args: []string{"done", "Q-7", "--outcome", "o", "--evidence", "e"}, wantErr: `"Q-7" is not a task id`},
		{name: "both texts from stdin", args: []string{"done", "T-41", "--outcome", "-", "--evidence", "-"}, stdin: "x\n", wantErr: "stdin can supply one text only"},
		{name: "the flag of reopen", args: []string{"done", "T-41", "--because", "x"}, wantErr: "unknown flag --because"},
	})
}

func TestDoneText(t *testing.T) {
	goal := api.TaskSummary{ID: "T-12", Title: "Stabilise CI", Status: api.StatusDone, State: api.StateDone, Priority: 1, EffectivePriority: 1}
	tests := []struct {
		name string
		res  api.DoneResult
		want string
	}{
		{"closed", api.DoneResult{Task: doneTask}, "done T-41 \"Fix flaky login test\"\n"},
		// Rule 4: closing a blocker or a last child frees what waited on it.
		{"what it made ready", api.DoneResult{Task: doneTask, NowReady: []api.TaskSummary{
			{ID: "T-60", Title: "Ship the release", Status: api.StatusOpen, State: api.StateReady, Priority: 0, EffectivePriority: 0},
			{ID: "T-12", Title: "Stabilise CI", Status: api.StatusOpen, State: api.StateReady, Priority: 3, EffectivePriority: 1},
		}}, `done T-41 "Fix flaky login test"
  now ready: T-60  p0  "Ship the release"
  now ready: T-12  p3→p1  "Stabilise CI"
`},
		// Rule 5: the log records which kind of check closed a goal, and so does the text.
		{"a goal closed by an independent check", api.DoneResult{Task: goal, Check: api.CheckIndependent}, "done T-12 \"Stabilise CI\", completion check: independent\n"},
		{"a goal closed by the session that did its children", api.DoneResult{Task: goal, Check: api.CheckSelf}, "done T-12 \"Stabilise CI\", completion check: self\n"},
		{"done again by the same session", api.DoneResult{Task: doneTask, Already: true}, "T-41 was already done by this session; nothing changed\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			writeSame(t, tt.name, writeText(t, api.OpDone, tt.res, "done", tt.res.Task.ID, "--outcome", "o", "--evidence", "e"), tt.want)
		})
	}
}

func TestDoneJSON(t *testing.T) {
	writeJSON(t, api.OpDone, api.DoneResult{Task: doneTask, Check: api.CheckIndependent, NowReady: []api.TaskSummary{{ID: "T-60", Title: "Ship the release", State: api.StateReady, CreatedAt: testNow}}},
		"done", "T-41", "--outcome", "o", "--evidence", "e")
}

func TestDoneErrors(t *testing.T) {
	t.Run("another session closed it: the conflict shows the outcome", func(t *testing.T) {
		x := newTestCLI(t)
		x.Fake.fail(api.OpDone, api.Errorf(api.CodeConflict, `T-41 was closed by session b7c1 2h ago: "pinned the clock in auth tests"`).
			Hint("%s", brand.Cmd("show", "T-41")).
			Hint("if it is not done after all: %s", brand.Cmd("reopen", "T-41", "--because", `"..."`)))
		r := x.run("done", "T-41", "--outcome", "o", "--evidence", "e")
		want := expand("error: T-41 was closed by session b7c1 2h ago: \"pinned the clock in auth tests\"\n" +
			"  try: {cmd} show T-41\n  try: if it is not done after all: {cmd} reopen T-41 --because \"...\"\n")
		if r.Code != api.ExitConflict || r.Stdout != "" || r.Stderr != want {
			t.Errorf("exit %d, stdout %q, stderr:\n%s\nwant:\n%s", r.Code, r.Stdout, r.Stderr, want)
		}
	})

	t.Run("a completion check by a session that did the children is refused", func(t *testing.T) {
		x := newTestCLI(t)
		x.Fake.fail(api.OpDone, api.Errorf(api.CodeRefused, "T-12 is a goal and this session did T-13, one of its children").
			Hint("release it for another session to check: %s", brand.Cmd("update", "T-12", "--release")).
			Hint("to close it on your own check anyway, add --self-check"))
		r := x.run("done", "T-12", "--outcome", "o", "--evidence", "e")
		want := expand("error: T-12 is a goal and this session did T-13, one of its children\n" +
			"  try: release it for another session to check: {cmd} update T-12 --release\n  try: to close it on your own check anyway, add --self-check\n")
		if r.Code != api.ExitRefused || r.Stdout != "" || r.Stderr != want {
			t.Errorf("exit %d, stdout %q, stderr:\n%s\nwant:\n%s", r.Code, r.Stdout, r.Stderr, want)
		}
	})
}
