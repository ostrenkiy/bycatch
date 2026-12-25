package cli

import (
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

// answerResult is the answer to an `answer` given by an agent for a person.
func answerResult() api.AnswerResult {
	at := testNow
	q := askQuestion
	q.Status, q.Open, q.Blocks = api.QuestionAnswered, false, 0
	q.Answer, q.AnsweredBy, q.AnsweredFor, q.AnsweredAt = "Keep v1 until March", testActor, "ana", &at
	return api.AnswerResult{
		Question: q,
		Task:     &api.TaskSummary{ID: "T-41", Title: "Fix flaky login test", Status: api.StatusOpen, State: api.StateReady, Priority: 1, EffectivePriority: 1, CreatedAt: testNow},
	}
}

// `answer Q TEXT [--for PERSON] [--withdraw]` (DESIGN section 7).
func TestAnswerArguments(t *testing.T) {
	bullets := "- keep v1 until March\n- then it may break"
	writeArgsTable(t, api.OpAnswer, answerResult(), []writeArgsCase[api.AnswerArgs]{
		{name: "a person answers", args: []string{"answer", "Q-7", "Keep v1 until March"}, want: api.AnswerArgs{Question: "Q-7", Text: "Keep v1 until March"}},
		{name: "an agent passes a person's answer on", args: []string{"answer", "q7", "Keep v1 until March", "--for", "ana"},
			want: api.AnswerArgs{Question: "Q-7", Text: "Keep v1 until March", For: "ana"}},
		{name: "a question that is no longer needed", args: []string{"answer", "--withdraw", "Q-9", "T-5 was closed another way"},
			want: api.AnswerArgs{Question: "Q-9", Text: "T-5 was closed another way", Withdraw: true}},
		{name: "a bare number is a question here", args: []string{"answer", "7", "yes"}, want: api.AnswerArgs{Question: "Q-7", Text: "yes"}},
		{name: "an answer that is a bullet list", args: []string{"answer", "Q-7", bullets}, want: api.AnswerArgs{Question: "Q-7", Text: bullets}},
		{name: "an answer that starts with two dashes", args: []string{"answer", "Q-7", "--force is fine here"}, want: api.AnswerArgs{Question: "Q-7", Text: "--force is fine here"}},
		{name: "an answer that is a flag, after a bare --", args: []string{"answer", "Q-7", "--", "--withdraw"}, want: api.AnswerArgs{Question: "Q-7", Text: "--withdraw"}},
		{name: "the answer from stdin", args: []string{"answer", "Q-7", "-", "--for", "ana"}, stdin: bullets + "\n",
			want: api.AnswerArgs{Question: "Q-7", Text: bullets, For: "ana"}},
	})
}

func TestAnswerUsage(t *testing.T) {
	writeUsageTable(t, "answer", []writeUsageCase{
		{name: "nothing", args: []string{"answer"}, wantErr: "missing question id"},
		{name: "no answer", args: []string{"answer", "Q-7"}, wantErr: "missing answer", wantHint: brand.Cmd("answer", "Q-7", `"the answer"`)},
		{name: "a withdrawal without its reason", args: []string{"answer", "Q-7", "--withdraw"}, wantErr: "missing text: say why Q-7 is no longer needed", wantHint: brand.Cmd("answer", "Q-7", `"why it is no longer needed"`, "--withdraw")},
		{name: "a blank answer", args: []string{"answer", "Q-7", " "}, wantErr: "the answer is empty"},
		{name: "a task id", args: []string{"answer", "T-41", "yes"}, wantErr: `"T-41" is not a question id`},
		{name: "an answer that was not quoted", args: []string{"answer", "Q-7", "keep", "it"}, wantErr: `unexpected argument "it"`, wantHint: "in quotes"},
		{name: "nobody named with --for", args: []string{"answer", "Q-7", "yes", "--for", ""}, wantErr: "--for needs the name of a person"},
		{name: "a mistyped flag", args: []string{"answer", "Q-7", "moot", "--withdrawn"}, wantErr: "unknown flag --withdrawn", wantHint: "the nearest flag is --withdraw"},
	})
}

func TestAnswerText(t *testing.T) {
	relayed := answerResult()
	direct := answerResult()
	direct.Question.AnsweredBy, direct.Question.AnsweredFor = "ana", ""
	stillWaiting := answerResult()
	stillWaiting.Task.State = api.StateWaiting
	withdrawn := answerResult()
	withdrawn.Question.Status, withdrawn.Question.AnsweredFor = api.QuestionWithdrawn, ""
	general := answerResult()
	general.Question.Task, general.Question.TaskTitle, general.Task = "", "", nil
	again := answerResult()
	again.Already = true
	tests := []struct {
		name string
		res  api.AnswerResult
		want string
	}{
		// Scenario 4: answering returns the parked task to the queue.
		{"relayed for a person: the task is ready again", relayed, "answered Q-7 for ana\n  task: T-41  p1  \"Fix flaky login test\"   now ready\n"},
		{"answered by the person", direct, "answered Q-7\n  task: T-41  p1  \"Fix flaky login test\"   now ready\n"},
		{"another question still holds the task", stillWaiting, "answered Q-7 for ana\n  task: T-41  p1  \"Fix flaky login test\"   now waiting\n"},
		{"withdrawn", withdrawn, "withdrew Q-7\n  task: T-41  p1  \"Fix flaky login test\"   now ready\n"},
		{"a question about no task", general, "answered Q-7 for ana\n"},
		{"the same answer again", again, "Q-7 already has this answer; nothing changed\n  task: T-41  p1  \"Fix flaky login test\"   now ready\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			writeSame(t, tt.name, writeText(t, api.OpAnswer, tt.res, "answer", "Q-7", "Keep v1 until March"), tt.want)
		})
	}
}

func TestAnswerJSON(t *testing.T) {
	writeJSON(t, api.OpAnswer, answerResult(), "answer", "Q-7", "Keep v1 until March", "--for", "ana")
}

func TestAnswerErrors(t *testing.T) {
	t.Run("an agent answering in its own name is refused", func(t *testing.T) {
		x := newTestCLI(t)
		x.Fake.fail(api.OpAnswer, api.Errorf(api.CodeRefused, "Q-7 is for a person to answer").
			Hint("if a person gave you the answer, add --for NAME").
			Hint("if the question is no longer needed: %s", brand.Cmd("answer", "Q-7", `"why"`, "--withdraw")))
		r := x.run("answer", "Q-7", "Keep v1 until March")
		want := expand("error: Q-7 is for a person to answer\n  try: if a person gave you the answer, add --for NAME\n" +
			"  try: if the question is no longer needed: {cmd} answer Q-7 \"why\" --withdraw\n")
		if r.Code != api.ExitRefused || r.Stdout != "" || r.Stderr != want {
			t.Errorf("exit %d, stdout %q, stderr:\n%s\nwant:\n%s", r.Code, r.Stdout, r.Stderr, want)
		}
	})

	t.Run("already answered otherwise: the conflict shows the answer", func(t *testing.T) {
		x := newTestCLI(t)
		x.Fake.fail(api.OpAnswer, api.Errorf(api.CodeConflict, `Q-7 was answered by ana 2h ago: "Break it in March"`).
			Hint("%s", brand.Cmd("show", "Q-7")))
		r := x.run("answer", "Q-7", "Keep v1 until March")
		want := expand("error: Q-7 was answered by ana 2h ago: \"Break it in March\"\n  try: {cmd} show Q-7\n")
		if r.Code != api.ExitConflict || r.Stdout != "" || r.Stderr != want {
			t.Errorf("exit %d, stdout %q, stderr:\n%s\nwant:\n%s", r.Code, r.Stdout, r.Stderr, want)
		}
	})

	t.Run("no such question", func(t *testing.T) {
		x := newTestCLI(t)
		x.Fake.fail(api.OpAnswer, api.Errorf(api.CodeNotFound, "there is no question Q-99").Hint("%s", brand.Cmd("digest")))
		r := x.run("answer", "Q-99", "yes")
		if want := expand("error: there is no question Q-99\n  try: {cmd} digest\n"); r.Code != api.ExitNotFound || r.Stderr != want {
			t.Errorf("exit %d, stderr %q", r.Code, r.Stderr)
		}
	})
}
