package cli

import (
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
)

// askQuestion is the question an ask answers with.
var askQuestion = api.Question{
	ID: "Q-7", Task: "T-41", TaskTitle: "Fix flaky login test", Kind: api.QuestionKindQuestion, Text: "Keep the v1 API, or may it break?",
	Status: api.QuestionOpen, Open: true, Source: api.QuestionSourceAsked, Blocks: 1,
	AskedBy: testActor, AskedKind: api.KindAgent, AskedSession: testSession, AskedAt: testNow,
}

// `ask [T] TEXT [--problem | --approval] [--general]` (DESIGN section 7).
func TestAskArguments(t *testing.T) {
	bullets := "- keep v1?\n- or break it in March?"
	writeArgsTable(t, api.OpAsk, api.AskResult{Question: askQuestion}, []writeArgsCase[api.AskArgs]{
		{name: "about a task", args: []string{"ask", "T-41", "Keep the v1 API, or may it break?"},
			want: api.AskArgs{Task: "T-41", Text: "Keep the v1 API, or may it break?"}},
		{name: "no task: the core takes the one the session holds, if any", args: []string{"ask", "Keep the v1 API?"},
			want: api.AskArgs{Text: "Keep the v1 API?"}},
		{name: "a problem", args: []string{"ask", "--problem", "The staging token in CI has expired"},
			want: api.AskArgs{Text: "The staging token in CI has expired", Kind: api.QuestionKindProblem}},
		{name: "an approval", args: []string{"ask", "t5", "Cancel this? The new export covers it.", "--approval"},
			want: api.AskArgs{Task: "T-5", Text: "Cancel this? The new export covers it.", Kind: api.QuestionKindApproval}},
		{name: "about no task, even while holding one", args: []string{"ask", "Which Go version do we target?", "--general"},
			want: api.AskArgs{Text: "Which Go version do we target?", General: true}},
		{name: "a general problem", args: []string{"ask", "--general", "--problem", "The CI runner is out of disk"},
			want: api.AskArgs{Text: "The CI runner is out of disk", Kind: api.QuestionKindProblem, General: true}},
		{name: "a bare number followed by text is the task", args: []string{"ask", "41", "Keep it?"}, want: api.AskArgs{Task: "T-41", Text: "Keep it?"}},
		{name: "a bare number alone is the question", args: []string{"ask", "42"}, want: api.AskArgs{Text: "42"}},
		{name: "a question that is a bullet list", args: []string{"ask", "T-41", bullets}, want: api.AskArgs{Task: "T-41", Text: bullets}},
		{name: "a question that starts with two dashes", args: []string{"ask", "--force or a clean rebuild?"}, want: api.AskArgs{Text: "--force or a clean rebuild?"}},
		{name: "the question from stdin", args: []string{"ask", "T-41", "-", "--approval"}, stdin: bullets + "\n",
			want: api.AskArgs{Task: "T-41", Text: bullets, Kind: api.QuestionKindApproval}},
	})

	// The default kind is the operation's: none is sent.
	x := newTestCLI(t)
	x.Fake.reply(api.OpAsk, api.AskResult{Question: askQuestion})
	x.run("ask", "Keep the v1 API?")
	if got := x.Fake.only(t).Args; got != `{"text":"Keep the v1 API?"}` {
		t.Errorf("arguments = %s", got)
	}
}

func TestAskUsage(t *testing.T) {
	writeUsageTable(t, "ask", []writeUsageCase{
		{name: "nothing", args: []string{"ask"}, wantErr: "missing text"},
		// DESIGN section 7, "Parsing": a command left with an id and no text fails with "missing text".
		{name: "a task and no question", args: []string{"ask", "T-41"}, wantErr: "missing text", wantHint: "T-41 was read as the id"},
		{name: "a blank question", args: []string{"ask", "T-41", ""}, wantErr: "the text is empty"},
		{name: "a question that was not quoted", args: []string{"ask", "T-41", "keep", "v1?"}, wantErr: `unexpected argument "v1?"`, wantHint: "in quotes"},
		{name: "two kinds", args: []string{"ask", "x", "--problem", "--approval"}, wantErr: "a question has one kind: --problem and --approval do not go together"},
		{name: "about no task and about a task", args: []string{"ask", "T-41", "x", "--general"}, wantErr: "--general asks about no task, but T-41 is named", wantHint: "leave --general out"},
		{name: "the other way out is a hint of its own", args: []string{"ask", "T-41", "x", "--general"}, wantErr: "--general asks about no task", wantHint: "leave T-41 out"},
		{name: "a question id for the task", args: []string{"ask", "Q-7", "x"}, wantErr: `"Q-7" is not a task id`},
		{name: "the flag of answer", args: []string{"ask", "x", "--for", "ana"}, wantErr: "unknown flag --for"},
		{name: "nothing on stdin", args: []string{"ask", "-"}, wantErr: "stdin is empty"},
	})
}

func TestAskText(t *testing.T) {
	general := askQuestion
	general.Task, general.TaskTitle, general.Kind, general.Blocks = "", "", api.QuestionKindProblem, 0
	approval := askQuestion
	approval.Kind = api.QuestionKindApproval
	tests := []struct {
		name string
		res  api.AskResult
		want string
	}{
		// Scenario 4: the task is parked on the question and leaves the ready queue;
		// the claim the session held on it is given back.
		{"asked about a task the session held", api.AskResult{Question: askQuestion, Parked: "T-41", Released: true},
			`+ Q-7 asked about T-41 "Fix flaky login test"
  parked: T-41 is out of the ready queue until Q-7 is answered
  released: your claim on T-41 was given back
`},
		{"asked about a task nobody held", api.AskResult{Question: approval, Parked: "T-41"},
			"+ Q-7 asked (approval) about T-41 \"Fix flaky login test\"\n  parked: T-41 is out of the ready queue until Q-7 is answered\n"},
		{"asked about no task", api.AskResult{Question: general}, "+ Q-7 asked (problem), about no task\n"},
		{"the same question is open already", api.AskResult{Question: askQuestion, Already: true},
			"Q-7 already asks this about T-41 \"Fix flaky login test\"; nothing changed\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			writeSame(t, tt.name, writeText(t, api.OpAsk, tt.res, "ask", "Keep the v1 API, or may it break?"), tt.want)
		})
	}
}

func TestAskJSON(t *testing.T) {
	writeJSON(t, api.OpAsk, api.AskResult{Question: askQuestion, Parked: "T-41", Released: true}, "ask", "Keep the v1 API?")
}

// Holding several tasks and naming none is the core's usage error, which lists them.
func TestAskWhichTask(t *testing.T) {
	x := newTestCLI(t)
	x.Fake.fail(api.OpAsk, api.Errorf(api.CodeUsage, "this session holds 2 tasks: say which one the question is about").
		Hint(`T-41 "Fix flaky login test"`).Hint(`T-52 "Bump parser dependency"`).Hint("about none of them: add --general"))
	r := x.run("ask", "Keep the v1 API?")
	want := expand("error: this session holds 2 tasks: say which one the question is about\n" +
		"  try: T-41 \"Fix flaky login test\"\n  try: T-52 \"Bump parser dependency\"\n  try: about none of them: add --general\n  try: {cmd} ask --help\n")
	if r.Code != api.ExitUsage || r.Stdout != "" || r.Stderr != want {
		t.Errorf("exit %d, stdout %q, stderr:\n%s\nwant:\n%s", r.Code, r.Stdout, r.Stderr, want)
	}
}
