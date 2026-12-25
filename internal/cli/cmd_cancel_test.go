package cli

import (
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

// cancelTask is the task a cancel answers with.
var cancelTask = api.TaskSummary{ID: "T-90", Title: "Document the export flag", Status: api.StatusCanceled, State: api.StateCanceled, Priority: 2, EffectivePriority: 2, CreatedAt: testNow}

// `cancel T [TEXT] [--reason TEXT] [--dup-of T] [--for PERSON | --confirmed Q]`, with
// --because as an alias (DESIGN section 7).
func TestCancelArguments(t *testing.T) {
	bullets := "- superseded by the new export\n- nobody asked for it since"
	writeArgsTable(t, api.OpCancel, api.CancelResult{Task: cancelTask, Undo: brand.Cmd("reopen", "T-90")}, []writeArgsCase[api.CancelArgs]{
		{name: "the reason as an argument", args: []string{"cancel", "T-90", "superseded by the new export"},
			want: api.CancelArgs{Task: "T-90", Reason: "superseded by the new export"}},
		{name: "the reason with --reason", args: []string{"cancel", "T-90", "--reason", "superseded by the new export"},
			want: api.CancelArgs{Task: "T-90", Reason: "superseded by the new export"}},
		{name: "the reason with --because, the flag of reopen", args: []string{"cancel", "--because=superseded", "90"},
			want: api.CancelArgs{Task: "T-90", Reason: "superseded"}},
		{name: "a merge needs no reason", args: []string{"cancel", "T-87", "--dup-of", "T-41"}, want: api.CancelArgs{Task: "T-87", DupOf: "T-41"}},
		{name: "a merge with a reason, ids in other shapes", args: []string{"cancel", "t87", "same flake, filed twice", "--dup-of", "41"},
			want: api.CancelArgs{Task: "T-87", Reason: "same flake, filed twice", DupOf: "T-41"}},
		{name: "on a person's word", args: []string{"cancel", "T-90", "ana said it is not needed", "--for", "ana"},
			want: api.CancelArgs{Task: "T-90", Reason: "ana said it is not needed", For: "ana"}},
		{name: "confirmed by an answered question", args: []string{"cancel", "T-90", "approved", "--confirmed", "Q-9"},
			want: api.CancelArgs{Task: "T-90", Reason: "approved", Confirmed: "Q-9"}},
		{name: "the question as a bare number, with a merge", args: []string{"cancel", "T-87", "--dup-of", "T-41", "--confirmed", "9"},
			want: api.CancelArgs{Task: "T-87", DupOf: "T-41", Confirmed: "Q-9"}},
		{name: "a reason that is a bullet list", args: []string{"cancel", "T-90", bullets}, want: api.CancelArgs{Task: "T-90", Reason: bullets}},
		{name: "a reason that starts with two dashes", args: []string{"cancel", "T-90", "--json covers this already"},
			want: api.CancelArgs{Task: "T-90", Reason: "--json covers this already"}},
		{name: "an id as the reason, said with the flag", args: []string{"cancel", "T-90", "--reason", "T-41"}, want: api.CancelArgs{Task: "T-90", Reason: "T-41"}},
		{name: "an id as the argument next to the merge it explains", args: []string{"cancel", "T-90", "T-41", "--dup-of", "T-41"}, want: api.CancelArgs{Task: "T-90", Reason: "T-41", DupOf: "T-41"}},
		{name: "the reason from stdin", args: []string{"cancel", "T-90", "-"}, stdin: bullets + "\n", want: api.CancelArgs{Task: "T-90", Reason: bullets}},
		{name: "the reason from stdin through the flag", args: []string{"cancel", "T-90", "--reason", "-"}, stdin: "from a pipe\n",
			want: api.CancelArgs{Task: "T-90", Reason: "from a pipe"}},
	})
}

func TestCancelUsage(t *testing.T) {
	writeUsageTable(t, "cancel", []writeUsageCase{
		{name: "no task", args: []string{"cancel"}, wantErr: "missing task id"},
		{name: "neither a reason nor a task it duplicates", args: []string{"cancel", "T-90"}, wantErr: "missing the reason: a cancel says why, or names the task it duplicates", wantHint: brand.Cmd("cancel", "T-90", `"why it is not needed"`)},
		{name: "the merge is offered in words", args: []string{"cancel", "T-90"}, wantErr: "missing the reason", wantHint: "add --dup-of and that task's id"},
		{name: "a merge that left out its flag", args: []string{"cancel", "T-87", "T-41"}, wantErr: "T-41 is an id where the reason goes", wantHint: brand.Cmd("cancel", "T-87", "--dup-of", "T-41")},
		{name: "an id as the reason has a way through", args: []string{"cancel", "T-87", "t41"}, wantErr: "t41 is an id where the reason goes", wantHint: "give it with --reason"},
		{name: "the reason twice: argument and flag", args: []string{"cancel", "T-90", "old", "--reason", "older"}, wantErr: "the text is given twice: as an argument and as --reason"},
		{name: "the reason twice: both flags", args: []string{"cancel", "T-90", "--reason", "a", "--because", "b"}, wantErr: "the text is given twice: as --reason and as --because"},
		{name: "an empty --reason", args: []string{"cancel", "T-90", "--reason", ""}, wantErr: "--reason is empty"},
		{name: "a person and a question", args: []string{"cancel", "T-90", "x", "--for", "ana", "--confirmed", "Q-9"}, wantErr: "--for and --confirmed do not go together", wantHint: "keep --confirmed Q-9"},
		{name: "a task as the confirmation", args: []string{"cancel", "T-90", "x", "--confirmed", "T-9"}, wantErr: `--confirmed: "T-9" is not a question id`},
		{name: "a question as the duplicate", args: []string{"cancel", "T-90", "--dup-of", "Q-9"}, wantErr: `--dup-of: "Q-9" is not a task id`},
		{name: "nobody named with --for", args: []string{"cancel", "T-90", "x", "--for", " "}, wantErr: "--for needs the name of a person"},
		{name: "the flag of add for merging", args: []string{"cancel", "T-90", "--related", "T-41"}, wantErr: "unknown flag --related"},
	})
}

func TestCancelText(t *testing.T) {
	merged := api.TaskSummary{ID: "T-87", Title: "Login test fails randomly", Status: api.StatusCanceled, State: api.StateCanceled}
	tests := []struct {
		name string
		args []string
		res  api.CancelResult
		want string
	}{
		// Rule 7: a cancel can be undone, and the result says how.
		{name: "canceled",
			args: []string{"cancel", "T-90", "superseded"},
			res:  api.CancelResult{Task: cancelTask, Undo: brand.Cmd("reopen", "T-90")},
			want: "canceled T-90 \"Document the export flag\"\n  undo: {cmd} reopen T-90\n"},
		{name: "what it leaves behind",
			args: []string{"cancel", "T-90", "superseded"},
			res:  api.CancelResult{Task: cancelTask, Orphans: []string{"T-91", "T-93"}, Questions: []string{"Q-7"}, Undo: brand.Cmd("reopen", "T-90")},
			want: `canceled T-90 "Document the export flag"
  orphans: T-91, T-93 (live children, left under a canceled parent; {cmd} groom lists them)
  quiet: Q-7 (unanswered questions of this task; they ask nothing of a person while it is closed)
  undo: {cmd} reopen T-90
`},
		{name: "merged: what moved and what stayed",
			args: []string{"cancel", "T-87", "--dup-of", "T-41"},
			res: api.CancelResult{Task: merged, MergedInto: "T-41", Moved: []string{`alias "Login test fails randomly"`, "blocks T-60"},
				Left: []string{"blocks T-41 (it is the survivor)", "blocks T-12 (would loop)"}, Undo: brand.Cmd("reopen", "T-87")},
			want: `merged T-87 "Login test fails randomly" into T-41
  moved: alias "Login test fails randomly"
  moved: blocks T-60
  left behind: blocks T-41 (it is the survivor)
  left behind: blocks T-12 (would loop)
  undo: {cmd} reopen T-87
`},
		{name: "canceled before: nothing changed, and the undo is still named",
			args: []string{"cancel", "T-90", "superseded"},
			res:  api.CancelResult{Task: cancelTask, Already: true, Undo: brand.Cmd("reopen", "T-90")},
			want: "T-90 was already canceled; nothing changed\n  undo: {cmd} reopen T-90\n"},
		{name: "an answer without the undo command still says how to undo",
			args: []string{"cancel", "T-90", "superseded"},
			res:  api.CancelResult{Task: cancelTask},
			want: "canceled T-90 \"Document the export flag\"\n  undo: {cmd} reopen T-90\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			writeSame(t, tt.name, writeText(t, api.OpCancel, tt.res, tt.args...), tt.want)
		})
	}
}

func TestCancelJSON(t *testing.T) {
	writeJSON(t, api.OpCancel, api.CancelResult{Task: cancelTask, MergedInto: "T-41", Moved: []string{"blocks T-60"}, Left: []string{"blocks T-41"},
		Orphans: []string{"T-91"}, Questions: []string{"Q-7"}, Undo: brand.Cmd("reopen", "T-90")}, "cancel", "T-90", "--dup-of", "T-41")
}

// Rule 7: on a task that a person filed, an agent's cancel is refused (exit 5). The
// hints come from the core in an order that matters: the step that respects the guard
// first, the way around it last and in words.
func TestCancelRefusal(t *testing.T) {
	refusal := api.Errorf(api.CodeRefused, "T-5 was filed by a person (ana): canceling it needs a person's word").
		Hint("already asked: Q-9, 2 days ago").
		Hint("%s", brand.Cmd("ask", "T-5", "--approval", `"..."`)).
		Hint("if a person told you to, add --for NAME")
	x := newTestCLI(t)
	x.Fake.fail(api.OpCancel, refusal)

	r := x.run("cancel", "T-5", "superseded by the new export")
	want := expand(`error: T-5 was filed by a person (ana): canceling it needs a person's word
  try: already asked: Q-9, 2 days ago
  try: {cmd} ask T-5 --approval "..."
  try: if a person told you to, add --for NAME
`)
	if r.Code != api.ExitRefused || r.Stdout != "" || r.Stderr != want {
		t.Errorf("exit %d, stdout %q, stderr:\n%s\nwant:\n%s", r.Code, r.Stdout, r.Stderr, want)
	}

	r = x.run("cancel", "T-5", "superseded by the new export", "--json")
	e := errorDoc(t, r.Stdout)
	if r.Code != api.ExitRefused || r.Stderr != "" || e.Code != api.CodeRefused || len(e.Hints) != 3 || e.Hints[0] != "already asked: Q-9, 2 days ago" || e.Hints[2] != "if a person told you to, add --for NAME" {
		t.Errorf("--json: exit %d, stderr %q, error %+v", r.Code, r.Stderr, e)
	}
}

// Another session holds the task: a conflict (exit 6) that names the holder.
func TestCancelConflict(t *testing.T) {
	x := newTestCLI(t)
	x.Fake.fail(api.OpCancel, api.Errorf(api.CodeConflict, "T-41 is held by session b7c1 (codex) until 22:10 UTC; last write 40m ago").
		Hint("%s", brand.Cmd("show", "T-41")))
	r := x.run("cancel", "T-41", "not needed")
	want := expand("error: T-41 is held by session b7c1 (codex) until 22:10 UTC; last write 40m ago\n  try: {cmd} show T-41\n")
	if r.Code != api.ExitConflict || r.Stdout != "" || r.Stderr != want {
		t.Errorf("exit %d, stdout %q, stderr:\n%s\nwant:\n%s", r.Code, r.Stdout, r.Stderr, want)
	}
}
