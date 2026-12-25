package cli

import (
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

// updateTask is the task an update answers with.
var updateTask = api.TaskSummary{ID: "T-90", Title: "fix the footer overlap", Status: api.StatusOpen, State: api.StateReady, Priority: 2, EffectivePriority: 2, CreatedAt: testNow}

// `update T [--title TEXT] [--why TEXT] [--priority N] [--parent T|none]
// [--done-when TEXT]… [--drop-done-when N]… [--blocks T]… [--blocked-by T]…
// [--related T]… [--label L]… [--path P]… [--keyword K]… [--no-blocks T]…
// [--no-blocked-by T]… [--no-related T]… [--no-label L]… [--no-path P]…
// [--no-keyword K]… [--release [--for PERSON]]` (DESIGN section 7).
func TestUpdateArguments(t *testing.T) {
	str := func(s string) *string { return &s }
	num := func(n int) *int { return &n }
	writeArgsTable(t, api.OpUpdate, api.UpdateResult{Task: updateTask, Changed: []string{"priority"}}, []writeArgsCase[api.UpdateArgs]{
		{name: "one field", args: []string{"update", "T-90", "--priority", "1"}, want: api.UpdateArgs{Task: "T-90", Priority: num(1)}},
		{name: "priority 0 is a change", args: []string{"update", "90", "--priority=0"}, want: api.UpdateArgs{Task: "T-90", Priority: num(0)}},
		{name: "the fields", args: []string{"update", "t90", "--title", "Fix the footer overlap at 320px", "--why", "- reported by ana\n- seen on phones", "--parent", "t12"},
			want: api.UpdateArgs{Task: "T-90", Title: str("Fix the footer overlap at 320px"), Why: str("- reported by ana\n- seen on phones"), Parent: str("T-12")}},
		{name: "an empty why clears it", args: []string{"update", "T-90", "--why", ""}, want: api.UpdateArgs{Task: "T-90", Why: str("")}},
		{name: "no parent", args: []string{"update", "T-66", "--parent", "none"}, want: api.UpdateArgs{Task: "T-66", Parent: str("none")}},
		{name: "no parent, in capitals", args: []string{"update", "T-66", "--parent=NONE"}, want: api.UpdateArgs{Task: "T-66", Parent: str("none")}},
		{name: "a parent as a bare number", args: []string{"update", "T-66", "--parent", "12"}, want: api.UpdateArgs{Task: "T-66", Parent: str("T-12")}},
		{name: "criteria added and dropped", args: []string{"update", "T-90", "--done-when", "the footer no longer overlaps at 320px", "--done-when", "- a screenshot is attached",
			"--drop-done-when", "2", "--drop-done-when", "4, 5"},
			want: api.UpdateArgs{Task: "T-90", AddDoneWhen: []string{"the footer no longer overlaps at 320px", "- a screenshot is attached"}, DropDoneWhen: []int{2, 4, 5}}},
		{name: "links added", args: []string{"update", "T-90", "--blocks", "T-60", "--blocks", "61", "--blocked-by", "t7", "--related", "T-41", "--related", "T42"},
			want: api.UpdateArgs{Task: "T-90", AddBlocks: []string{"T-60", "T-61"}, AddBlockedBy: []string{"T-7"}, AddRelated: []string{"T-41", "T-42"}}},
		{name: "links removed", args: []string{"update", "T-90", "--no-blocks", "T-60", "--no-blocked-by", "7", "--no-blocked-by", "T-8", "--no-related", "t41"},
			want: api.UpdateArgs{Task: "T-90", DropBlocks: []string{"T-60"}, DropBlockedBy: []string{"T-7", "T-8"}, DropRelated: []string{"T-41"}}},
		{name: "tags added", args: []string{"update", "T-90", "--label", "css", "--label", "a,b", "--path", "web/footer.css", "--keyword", "overlap", "--keyword", "mobile"},
			want: api.UpdateArgs{Task: "T-90", AddLabels: []string{"css", "a,b"}, AddPaths: []string{"web/footer.css"}, AddKeywords: []string{"overlap", "mobile"}}},
		{name: "tags removed", args: []string{"update", "T-90", "--no-label", "css", "--no-path", "web/footer.css", "--no-path", "web/", "--no-keyword", "overlap"},
			want: api.UpdateArgs{Task: "T-90", DropLabels: []string{"css"}, DropPaths: []string{"web/footer.css", "web/"}, DropKeywords: []string{"overlap"}}},
		{name: "a release", args: []string{"update", "T-41", "--release"}, want: api.UpdateArgs{Task: "T-41", Release: true}},
		{name: "a release of another session's claim on a person's word", args: []string{"update", "--release", "--for", "ana", "T-41"},
			want: api.UpdateArgs{Task: "T-41", Release: true, For: "ana"}},
		{name: "a change and a release at once", args: []string{"update", "T-41", "--priority", "3", "--release"},
			want: api.UpdateArgs{Task: "T-41", Priority: num(3), Release: true}},
		{name: "the title from stdin", args: []string{"update", "T-90", "--title", "-"}, stdin: "A title from a pipe\n",
			want: api.UpdateArgs{Task: "T-90", Title: str("A title from a pipe")}},
		{name: "a criterion from stdin", args: []string{"update", "T-90", "--done-when", "-"}, stdin: "- first line\n- second line\n",
			want: api.UpdateArgs{Task: "T-90", AddDoneWhen: []string{"- first line\n- second line"}}},
		{name: "a title that looks like a flag", args: []string{"update", "T-90", "--title=--release does not free the claim"},
			want: api.UpdateArgs{Task: "T-90", Title: str("--release does not free the claim")}},
	})
}

func TestUpdateUsage(t *testing.T) {
	writeUsageTable(t, "update", []writeUsageCase{
		{name: "no task", args: []string{"update", "--priority", "1"}, wantErr: "missing task id"},
		{name: "no change", args: []string{"update", "T-90"}, wantErr: "nothing to update: no change was given", wantHint: brand.Cmd("update", "T-90", "--priority", "1")},
		{name: "a switch set to false is no change", args: []string{"update", "T-90", "--release=false"}, wantErr: "nothing to update"},
		{name: "the change as an argument", args: []string{"update", "T-90", "a new title"}, wantErr: "update takes its changes as flags, not as arguments", wantHint: brand.Cmd("update", "T-90", "--title")},
		{name: "an empty title", args: []string{"update", "T-90", "--title", " "}, wantErr: "--title is empty: a task needs a title"},
		{name: "a priority out of range", args: []string{"update", "T-90", "--priority", "5"}, wantErr: "--priority runs from 0 (most urgent) to 3, got 5"},
		{name: "a parent that is no id", args: []string{"update", "T-90", "--parent", "nothing"}, wantErr: `--parent: "nothing" is not an id`},
		{name: "a criterion number of zero", args: []string{"update", "T-90", "--drop-done-when", "0"}, wantErr: `--drop-done-when takes the number of a criterion, 1 or more, not "0"`, wantHint: "the numbers are the ones " + brand.Cmd("show", "T-90") + " prints"},
		{name: "a criterion number in words", args: []string{"update", "T-90", "--drop-done-when", "two"}, wantErr: `--drop-done-when takes the number of a criterion, 1 or more, not "two"`, wantHint: brand.Cmd("show", "T-90")},
		{name: "criterion numbers separated by a blank", args: []string{"update", "T-90", "--drop-done-when", "2 3"}, wantErr: `not "2 3"`},
		{name: "one bad number in a list", args: []string{"update", "T-90", "--drop-done-when", "1,x"}, wantErr: `not "1,x"`},
		{name: "an empty criterion number", args: []string{"update", "T-90", "--drop-done-when", ""}, wantErr: "--drop-done-when is empty"},
		{name: "an empty criterion", args: []string{"update", "T-90", "--done-when", ""}, wantErr: "--done-when is empty"},
		{name: "a link to a question", args: []string{"update", "T-90", "--blocked-by", "Q-7"}, wantErr: `--blocked-by: "Q-7" is not a task id`},
		{name: "an empty link to remove", args: []string{"update", "T-90", "--no-blocks", ""}, wantErr: "--no-blocks is empty"},
		{name: "an empty label to remove", args: []string{"update", "T-90", "--no-label", ""}, wantErr: "--no-label is empty"},
		{name: "--for without --release", args: []string{"update", "T-41", "--priority", "1", "--for", "ana"}, wantErr: "--for goes with --release", wantHint: brand.Cmd("update", "T-41", "--release", "--for", "ana")},
		{name: "--for with no name", args: []string{"update", "T-41", "--release", "--for", ""}, wantErr: "--for needs the name of a person"},
		{name: "the plural of a flag", args: []string{"update", "T-90", "--labels", "css"}, wantErr: "unknown flag --labels", wantHint: "the nearest flag is --label"},
		{name: "a flag of add", args: []string{"update", "T-90", "--dup-of", "T-41"}, wantErr: "unknown flag --dup-of"},
	})
}

func TestUpdateText(t *testing.T) {
	waiting := updateTask
	waiting.State = api.StateWaiting
	tests := []struct {
		name string
		args []string
		res  api.UpdateResult
		want string
	}{
		{name: "what changed, and where that leaves the task",
			args: []string{"update", "T-90", "--done-when", "x", "--priority", "1"},
			res:  api.UpdateResult{Task: updateTask, Changed: []string{"done-when", "priority"}},
			want: "updated T-90 (done-when, priority), now ready\n"},
		{name: "a change that does not make it ready",
			args: []string{"update", "T-90", "--priority", "1"},
			res:  api.UpdateResult{Task: waiting, Changed: []string{"priority"}},
			want: "updated T-90 (priority), now waiting\n"},
		{name: "a release",
			args: []string{"update", "T-90", "--release"},
			res:  api.UpdateResult{Task: updateTask, Released: true},
			want: "released T-90, now ready\n"},
		{name: "a change and a release",
			args: []string{"update", "T-90", "--release", "--priority", "1"},
			res:  api.UpdateResult{Task: updateTask, Changed: []string{"priority"}, Released: true},
			want: "updated T-90 (priority) and released it, now ready\n"},
		{name: "a third release hits the retry cap",
			args: []string{"update", "T-52", "--release"},
			res:  api.UpdateResult{Task: api.TaskSummary{ID: "T-52", Title: "Bump parser dependency", Status: api.StatusOpen, State: api.StateStuck}, Released: true, Raised: []api.Question{writeRaisedQ}},
			want: "released T-52, now stuck\n" + writeRaisedLine},
		{name: "everything asked for was already so",
			args: []string{"update", "T-90", "--priority", "2"},
			res:  api.UpdateResult{Task: updateTask},
			want: "T-90 is unchanged, still ready\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			writeSame(t, tt.name, writeText(t, api.OpUpdate, tt.res, tt.args...), tt.want)
		})
	}
}

func TestUpdateJSON(t *testing.T) {
	writeJSON(t, api.OpUpdate, api.UpdateResult{Task: updateTask, Changed: []string{"priority"}, Released: true, Raised: []api.Question{writeRaisedQ}}, "update", "T-90", "--priority", "1", "--release")
}

// Releasing another session's claim is refused for an agent that names no person; the
// refusal and its hints are the core's, in its order.
func TestUpdateRefusal(t *testing.T) {
	x := newTestCLI(t)
	x.Fake.fail(api.OpUpdate, api.Errorf(api.CodeRefused, "T-41 is held by session b7c1 (codex), not by this one").
		Hint("%s", brand.Cmd("claim", "--next")).
		Hint("if a person told you to free it, add --for NAME"))
	r := x.run("update", "T-41", "--release")
	want := expand("error: T-41 is held by session b7c1 (codex), not by this one\n  try: {cmd} claim --next\n  try: if a person told you to free it, add --for NAME\n")
	if r.Code != api.ExitRefused || r.Stdout != "" || r.Stderr != want {
		t.Errorf("exit %d, stdout %q, stderr:\n%s\nwant:\n%s", r.Code, r.Stdout, r.Stderr, want)
	}
}
