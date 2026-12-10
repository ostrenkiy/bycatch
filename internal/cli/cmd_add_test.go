package cli

import (
	"reflect"
	"testing"
	"time"

	"github.com/ostrenkiy/tq/internal/api"
	"github.com/ostrenkiy/tq/internal/brand"
)

// addCreated is the answer to an add that filed a task which can be handed out.
var addCreated = api.AddResult{Created: &api.TaskSummary{
	ID: "T-92", Title: "Export CSV", Status: api.StatusOpen, State: api.StateReady, Priority: 2, EffectivePriority: 2, CreatedAt: testNow,
}}

// `add TITLE [--why TEXT] [--done-when TEXT]… [--priority 0-3] [--parent T] [--blocks T]…
// [--blocked-by T]… [--label L]… [--path P]… [--keyword K]… [--for PERSON] [--while T]
// [--new] [--dup-of T] [--related T]…` (DESIGN section 7).
func TestAddArguments(t *testing.T) {
	prio := func(n int) *int { return &n }
	bullets := "- reproduced with -count=50\n- suspect the shared clock"
	writeArgsTable(t, api.OpAdd, addCreated, []writeArgsCase[api.AddArgs]{
		{name: "a title alone", args: []string{"add", "Export CSV"}, want: api.AddArgs{Title: "Export CSV"}},
		{name: "a brief: what, why, how to tell it is done",
			args: []string{"add", "Fix flaky login test", "--why", "Fails about 1 run in 10 on CI; blocks merges.",
				"--done-when", "passes 50 consecutive local runs", "--done-when", "root cause noted"},
			want: api.AddArgs{Title: "Fix flaky login test", Why: "Fails about 1 run in 10 on CI; blocks merges.",
				DoneWhen: []string{"passes 50 consecutive local runs", "root cause noted"}}},
		{name: "every flag",
			args: []string{"add", "Bump parser dependency", "--why", "the old one leaks", "--done-when", "go.mod names v2, and tests pass",
				"--priority", "0", "--parent", "T-12", "--blocks", "T-60", "--blocks", "T-61", "--blocked-by", "T-7",
				"--label", "deps", "--label", "ci,slow", "--path", "go.mod", "--path", "internal/parser/", "--keyword", "upgrade", "--keyword", "dependency",
				"--for", "ana", "--while", "T-9", "--related", "T-41", "--related", "T-42", "--new"},
			want: api.AddArgs{Title: "Bump parser dependency", Why: "the old one leaks", DoneWhen: []string{"go.mod names v2, and tests pass"},
				Priority: prio(0), Parent: "T-12", Blocks: []string{"T-60", "T-61"}, BlockedBy: []string{"T-7"},
				Labels: []string{"deps", "ci,slow"}, Paths: []string{"go.mod", "internal/parser/"}, Keywords: []string{"upgrade", "dependency"},
				For: "ana", While: "T-9", Related: []string{"T-41", "T-42"}, New: true}},
		{name: "ids in every accepted shape",
			args: []string{"add", "x", "--parent", "t12", "--blocks", "60", "--blocked-by", "T61", "--related", "t-7", "--while", "9", "--dup-of", "41"},
			want: api.AddArgs{Title: "x", Parent: "T-12", Blocks: []string{"T-60"}, BlockedBy: []string{"T-61"}, Related: []string{"T-7"}, While: "T-9", DupOf: "T-41"}},
		{name: "flags before the title", args: []string{"add", "--new", "--label=ci", "Export CSV"},
			want: api.AddArgs{Title: "Export CSV", Labels: []string{"ci"}, New: true}},
		{name: "the default priority is sent when it is asked for", args: []string{"add", "x", "--priority=2"}, want: api.AddArgs{Title: "x", Priority: prio(2)}},
		{name: "priority 3", args: []string{"add", "x", "--priority", "3"}, want: api.AddArgs{Title: "x", Priority: prio(3)}},

		// Free text that starts with a dash is text (DESIGN section 7, "Parsing").
		{name: "a title that starts with a dash", args: []string{"add", "-race flag breaks the build"}, want: api.AddArgs{Title: "-race flag breaks the build"}},
		{name: "a title that starts with two dashes", args: []string{"add", "--force did not help with the lock"}, want: api.AddArgs{Title: "--force did not help with the lock"}},
		{name: "a title that is a flag, after a bare --", args: []string{"add", "--label", "cli", "--", "--new"}, want: api.AddArgs{Title: "--new", Labels: []string{"cli"}}},
		{name: "a why that is a bullet list", args: []string{"add", "Fix flaky login test", "--why", bullets}, want: api.AddArgs{Title: "Fix flaky login test", Why: bullets}},
		{name: "a criterion that looks like a flag", args: []string{"add", "x", "--done-when=--json prints one document"}, want: api.AddArgs{Title: "x", DoneWhen: []string{"--json prints one document"}}},

		// A lone - reads the text from stdin.
		{name: "the title from stdin", args: []string{"add", "-", "--done-when", "it works"}, stdin: "  Title from a pipe\n",
			want: api.AddArgs{Title: "Title from a pipe", DoneWhen: []string{"it works"}}},
		{name: "the why from stdin", args: []string{"add", "Export CSV", "--why", "-"}, stdin: bullets + "\n",
			want: api.AddArgs{Title: "Export CSV", Why: bullets}},
		{name: "a criterion from stdin", args: []string{"add", "Export CSV", "--done-when", "first", "--done-when", "-"}, stdin: "second,\nover two lines\n",
			want: api.AddArgs{Title: "Export CSV", DoneWhen: []string{"first", "second,\nover two lines"}}},
	})

	// Nothing is sent that was not given: the defaults are the operation's.
	x := newTestCLI(t)
	x.Fake.reply(api.OpAdd, addCreated)
	x.run("add", "Export CSV")
	if got := x.Fake.only(t).Args; got != `{"title":"Export CSV"}` {
		t.Errorf("arguments = %s", got)
	}
}

func TestAddUsage(t *testing.T) {
	writeUsageTable(t, "add", []writeUsageCase{
		{name: "no title", args: []string{"add"}, wantErr: "missing title"},
		{name: "a blank title", args: []string{"add", "  "}, wantErr: "the title is empty"},
		{name: "a title that was not quoted", args: []string{"add", "Export", "CSV"}, wantErr: `unexpected argument "CSV": add takes one argument, the title`, wantHint: "a title with spaces goes in quotes"},
		{name: "a body after the title, as in a commit message", args: []string{"add", "Export CSV", "Users ask for it weekly."}, wantErr: `unexpected argument "Users ask for it weekly."`, wantHint: "the reason goes in --why"},
		{name: "a priority out of range", args: []string{"add", "x", "--priority", "4"}, wantErr: "--priority runs from 0 (most urgent) to 3, got 4"},
		{name: "a priority in words", args: []string{"add", "x", "--priority", "high"}, wantErr: `--priority takes a whole number, not "high"`},
		{name: "file it and fold it", args: []string{"add", "x", "--new", "--dup-of", "T-41"}, wantErr: "--new files the task and --dup-of T-41 folds it into another", wantHint: "keep --dup-of T-41 if it is the same work"},
		{name: "a parent that is a question", args: []string{"add", "x", "--parent", "Q-1"}, wantErr: `--parent: "Q-1" is not a task id`},
		{name: "a blocker that is no id", args: []string{"add", "x", "--blocks", "T-1", "--blocks", "soon"}, wantErr: `--blocks: "soon" is not an id`},
		{name: "a duplicate target that is no id", args: []string{"add", "x", "--dup-of", "the login one"}, wantErr: `--dup-of: "the login one" is not an id`},
		{name: "an empty link", args: []string{"add", "x", "--related", ""}, wantErr: "--related: missing id"},
		{name: "an empty criterion", args: []string{"add", "x", "--done-when", ""}, wantErr: "--done-when is empty"},
		{name: "an empty label", args: []string{"add", "x", "--label", ""}, wantErr: "--label is empty"},
		{name: "an empty path", args: []string{"add", "x", "--path", " "}, wantErr: "--path is empty"},
		{name: "an empty keyword", args: []string{"add", "x", "--keyword="}, wantErr: "--keyword is empty"},
		{name: "nobody named with --for", args: []string{"add", "x", "--for", ""}, wantErr: "--for needs the name of a person"},
		{name: "a mistyped flag", args: []string{"add", "x", "--prio", "1"}, wantErr: "unknown flag --prio", wantHint: "the nearest flag is --priority"},
		{name: "the plural of a flag", args: []string{"add", "x", "--labels", "ci"}, wantErr: "unknown flag --labels", wantHint: "the nearest flag is --label"},
		{name: "a flag without its value", args: []string{"add", "x", "--why"}, wantErr: "--why needs a value"},
		{name: "the why twice", args: []string{"add", "x", "--why", "a", "--why", "b"}, wantErr: "--why is given twice"},
		{name: "nothing on stdin", args: []string{"add", "-"}, wantErr: "stdin is empty"},
		{name: "stdin asked for twice", args: []string{"add", "-", "--why", "-"}, stdin: "once\n", wantErr: "stdin can supply one text only"},
	})
}

// The transcripts of DESIGN section 7 and the consequences an add can have.
func TestAddText(t *testing.T) {
	noCriteria := *addCreated.Created
	noCriteria.State = api.StateNoCriteria
	blocked := *addCreated.Created
	blocked.State = api.StateBlocked
	tests := []struct {
		name string
		args []string
		res  api.AddResult
		want string
	}{
		{name: "created and ready",
			args: []string{"add", "Export CSV", "--done-when", "export | head works"},
			res:  addCreated,
			want: "+ T-92 created, ready\n"},
		{name: "created without criteria: the hint is the one command that makes it ready",
			args: []string{"add", "Export CSV"},
			res:  api.AddResult{Created: &noCriteria, Hints: []string{brand.Cmd("update", "T-92", "--done-when", `"..."`)}},
			want: "+ T-92 created, no-criteria\n  try: {cmd} update T-92 --done-when \"...\"\n"},
		{name: "created behind a blocker",
			args: []string{"add", "Export CSV", "--done-when", "x", "--blocked-by", "T-7"},
			res:  api.AddResult{Created: &blocked},
			want: "+ T-92 created, blocked\n"},
		{name: "folded into the task it duplicates",
			args: []string{"add", "Login test fails randomly", "--dup-of", "T-41"},
			res:  api.AddResult{Noted: &api.Noted{Task: api.TaskSummary{ID: "T-41", Title: "Fix flaky login test", Status: api.StatusOpen, State: api.StateReady}, NoteID: 17}},
			want: "+ note added to T-41 \"Fix flaky login test\"\n"},
		{name: "folded into a done task: what was not copied, and how to send it back",
			args: []string{"add", "Login test fails randomly", "--dup-of", "T-38", "--done-when", "50 runs pass", "--priority", "1"},
			res: api.AddResult{
				Noted: &api.Noted{Task: api.TaskSummary{ID: "T-38", Title: "Stabilise auth tests", Status: api.StatusDone, State: api.StateDone}, NoteID: 18},
				NotApplied: []string{
					"done-when: " + brand.Cmd("update", "T-38", "--done-when", `"50 runs pass"`),
					"priority 1: " + brand.Cmd("update", "T-38", "--priority", "1"),
				},
				Hints: []string{"if it is back: " + brand.Cmd("reopen", "T-38", "--because", `"..."`)},
			},
			want: `+ note added to T-38 "Stabilise auth tests"
  not applied: done-when: {cmd} update T-38 --done-when "50 runs pass"
  not applied: priority 1: {cmd} update T-38 --priority 1
  try: if it is back: {cmd} reopen T-38 --because "..."
`},
		{name: "filed although it looks like other tasks",
			args: []string{"add", "Login test fails randomly", "--done-when", "x", "--new"},
			res: api.AddResult{Created: addCreated.Created, Similar: []api.Candidate{
				{ID: "T-41", Title: "Fix flaky login test", Status: api.StatusOpen, State: api.StateReady, Score: 0.8, Actor: "claude-code", FiledAt: writeAgo(2 * time.Hour)},
				{ID: "T-38", Title: "Stabilise auth tests", Status: api.StatusDone, State: api.StateDone, Score: 0.6, Actor: "codex", FiledAt: writeAgo(72 * time.Hour)},
			}},
			want: `+ T-92 created, ready
  similar: T-41 open "Fix flaky login test"; {cmd} groom lists the pair until it is merged or linked
  similar: T-38 done "Stabilise auth tests"; {cmd} groom lists the pair until it is merged or linked
`},
		{name: "a part filed under a task the session holds: the claim on the parent is given back",
			args: []string{"add", "Pin the clock", "--done-when", "x", "--parent", "T-41"},
			res:  api.AddResult{Created: addCreated.Created, Split: "T-41"},
			want: "+ T-92 created, ready\n  split: T-41 has a child now, so your claim on it was given back; claim a child to carry on\n"},
		{name: "new work under a goal held for its check: the check fails, and the cap may be hit",
			args: []string{"add", "Pin the clock", "--done-when", "x", "--parent", "T-52"},
			res:  api.AddResult{Created: addCreated.Created, CheckFailed: "T-52", Raised: []api.Question{writeRaisedQ}},
			want: "+ T-92 created, ready\n  check failed: T-52 does not pass its completion check; your claim on it was released\n" + writeRaisedLine},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			writeSame(t, tt.name, writeText(t, api.OpAdd, tt.res, tt.args...), tt.want)
		})
	}
}

// The duplicate stop (rule 8): nothing is created, the exit code is 4, and the matches
// are listed on stderr in the shape of the spec's transcript.
func TestAddCandidates(t *testing.T) {
	closed := writeAgo(3 * 24 * time.Hour)
	stop := &api.Error{
		Code:    api.CodeCandidates,
		Message: "likely match, nothing created yet",
		Hints:   []string{"rerun with --dup-of T-41", "rerun with --related T-41", "rerun with --new"},
		Candidates: []api.Candidate{
			{ID: "T-41", Title: "Fix flaky login test", Status: api.StatusOpen, State: api.StateReady, Score: 0.82, Reasons: []string{"shared words: login, test"},
				Actor: "claude-code", Session: "a3f2", FiledAt: writeAgo(2 * time.Hour)},
			{ID: "T-38", Title: "Stabilise auth tests", Status: api.StatusDone, State: api.StateDone, Score: 0.61,
				Actor: "codex", Session: "b7c1", FiledAt: writeAgo(10 * 24 * time.Hour), Outcome: "pinned the clock in auth tests", ClosedAt: &closed},
		},
	}
	x := newTestCLI(t)
	x.Fake.fail(api.OpAdd, stop)

	r := x.run("add", "Login test fails randomly")
	want := expand(`? likely match, nothing created yet
  T-41 open "Fix flaky login test"
       filed 2h ago by claude-code, session a3f2
  T-38 done 3d ago "Stabilise auth tests" — outcome: pinned the clock in auth tests
       if it is back: {cmd} reopen T-38 --because "..."
  choose: rerun with --dup-of T-41 | --related T-41 | --new
`)
	if r.Code != api.ExitCandidates || r.Stdout != "" || r.Stderr != want {
		t.Errorf("exit %d, stdout %q, stderr:\n%s\nwant:\n%s", r.Code, r.Stdout, r.Stderr, want)
	}

	// With --json the same error is the one document, candidates included.
	r = x.run("add", "Login test fails randomly", "--json")
	if got := errorDoc(t, r.Stdout); r.Code != api.ExitCandidates || r.Stderr != "" || !reflect.DeepEqual(got, stop) {
		t.Errorf("--json: exit %d, stderr %q, error %+v", r.Code, r.Stderr, got)
	}
}

func TestAddJSON(t *testing.T) {
	writeJSON(t, api.OpAdd, api.AddResult{
		Created: addCreated.Created, Split: "T-41", Raised: []api.Question{writeRaisedQ}, Hints: []string{"a hint"},
	}, "add", "Export CSV")
	writeJSON(t, api.OpAdd, api.AddResult{
		Noted: &api.Noted{Task: api.TaskSummary{ID: "T-41", Title: "Fix flaky login test", CreatedAt: testNow}, NoteID: 17}, NotApplied: []string{"priority 1"},
	}, "add", "Login test fails randomly", "--dup-of", "T-41")
}

func TestAddErrors(t *testing.T) {
	// A link to a task that does not exist: exit 3, the core's words.
	x := newTestCLI(t)
	x.Fake.fail(api.OpAdd, api.Errorf(api.CodeNotFound, "--parent: there is no task T-999").Hint("%s", brand.Cmd("ready")))
	r := x.run("add", "Export CSV", "--parent", "T-999")
	if want := "error: --parent: there is no task T-999\n  try: " + brand.Cmd("ready") + "\n"; r.Code != api.ExitNotFound || r.Stdout != "" || r.Stderr != want {
		t.Errorf("exit %d, stdout %q, stderr %q", r.Code, r.Stdout, r.Stderr)
	}

	writeEmptyAnswer(t, api.OpAdd, nil, "add", "Export CSV")
}
