package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

// `show ID [--max-tokens N] [--notes N|all]` (DESIGN section 7).
func TestShowArguments(t *testing.T) {
	writeArgsTable(t, api.OpShow, api.ShowResult{Brief: briefDesign()}, []writeArgsCase[api.ShowArgs]{
		{name: "a task", args: []string{"show", "T-41"}, want: api.ShowArgs{ID: "T-41"}},
		{name: "lower case without the dash", args: []string{"show", "t41"}, want: api.ShowArgs{ID: "T-41"}},
		{name: "a question", args: []string{"show", "q-7"}, want: api.ShowArgs{ID: "Q-7"}},
		{name: "a lesson", args: []string{"show", "L3"}, want: api.ShowArgs{ID: "L-3"}},
		{name: "a budget", args: []string{"show", "T-41", "--max-tokens", "800"}, want: api.ShowArgs{ID: "T-41", MaxTokens: 800}},
		{name: "a number of notes", args: []string{"show", "T-41", "--notes", "5"}, want: api.ShowArgs{ID: "T-41", Notes: 5}},
		{name: "all notes, flag first", args: []string{"show", "--notes", "all", "T-41"}, want: api.ShowArgs{ID: "T-41", Notes: -1}},
		{name: "all notes in capitals", args: []string{"show", "T-41", "--notes=ALL", "--max-tokens=0"}, want: api.ShowArgs{ID: "T-41", Notes: -1}},
	})

	// With no flags the defaults are the operation's: nothing but the id is sent.
	x := newTestCLI(t)
	x.Fake.reply(api.OpShow, api.ShowResult{Brief: briefDesign()})
	x.run("show", "T-41")
	if got := x.Fake.only(t).Args; got != `{"id":"T-41"}` {
		t.Errorf("arguments = %s", got)
	}
}

func TestShowUsage(t *testing.T) {
	writeUsageTable(t, "show", []writeUsageCase{
		{name: "no id", args: []string{"show"}, wantErr: "missing id", wantHint: "T-41 (task), Q-7 (question) or L-3 (lesson)"},
		{name: "a bare number: the kind is not known here", args: []string{"show", "41"}, wantErr: `"41" is not an id`, wantHint: "T-41 (task)"},
		{name: "two ids", args: []string{"show", "T-41", "T-42"}, wantErr: `unexpected argument "T-42"`},
		{name: "no notes at all cannot be asked for", args: []string{"show", "T-41", "--notes", "0"}, wantErr: `--notes takes a number of notes, 1 or more, or all; got "0"`, wantHint: "--notes all"},
		{name: "a word for a number of notes", args: []string{"show", "T-41", "--notes", "many"}, wantErr: `got "many"`},
		{name: "a negative number of notes", args: []string{"show", "T-41", "--notes", "-2"}, wantErr: `got "-2"`},
		{name: "a negative budget", args: []string{"show", "T-41", "--max-tokens", "-5"}, wantErr: "--max-tokens cannot be negative"},
		{name: "a budget that is no number", args: []string{"show", "T-41", "--max-tokens", "lots"}, wantErr: "--max-tokens takes a whole number"},
		{name: "a flag of another command", args: []string{"show", "T-41", "--limit", "3"}, wantErr: "unknown flag --limit"},
	})
}

// A task is shown as its brief: the shape of DESIGN section 7.
func TestShowTask(t *testing.T) {
	got := writeText(t, api.OpShow, api.ShowResult{Brief: briefDesign()}, "show", "T-41")
	writeSame(t, "show T-41", got, briefDesignText)

	// The budget that was asked for is the one a larger suggestion starts from.
	b := briefDesign()
	b.Omitted = &api.Omitted{Lessons: 1}
	got = writeText(t, api.OpShow, api.ShowResult{Brief: b}, "show", "T-41", "--max-tokens", "400")
	want := briefDesignText[:len(briefDesignText)-len("omitted  2 notes · see: {cmd} show T-41 --notes all\n")] +
		"omitted  1 lesson · see: {cmd} show T-41 --max-tokens 1600\n"
	writeSame(t, "show T-41 --max-tokens 400", got, want)
}

// A question is shown with who asked what about which task, and its answer or how a
// person gives one: `groom` and `digest` send people here.
func TestShowQuestion(t *testing.T) {
	answered := writeAgo(24 * time.Hour)
	open := api.Question{
		ID: "Q-7", Task: "T-41", TaskTitle: "Fix flaky login test", Kind: api.QuestionKindQuestion,
		Text: "Keep the v1 API,\nor may it break?", Status: api.QuestionOpen, Open: true, Source: api.QuestionSourceAsked, Blocks: 4,
		AskedBy: "claude-code", AskedKind: api.KindAgent, AskedSession: "a3f2", AskedAt: writeAgo(48 * time.Hour),
	}
	with := func(change func(q *api.Question)) api.Question {
		q := open
		change(&q)
		return q
	}
	tests := []struct {
		name string
		q    api.Question
		want string
	}{
		{"open", open, `Q-7  question   open · blocks 4
task     T-41 "Fix flaky login test"
asked    2d ago by claude-code, session a3f2
text     Keep the v1 API,
         or may it break?
answer   none yet; a person gives it with: {cmd} answer Q-7 "..."
`},
		{"answered by an agent for a person", with(func(q *api.Question) {
			q.Status, q.Open, q.Blocks = api.QuestionAnswered, false, 0
			q.Answer, q.AnsweredBy, q.AnsweredFor, q.AnsweredAt = "Keep it until March.\nThen it may break.", "codex", "ana", &answered
		}), `Q-7  question   answered 1d ago by codex for ana
task     T-41 "Fix flaky login test"
asked    2d ago by claude-code, session a3f2
text     Keep the v1 API,
         or may it break?
answer   Keep it until March.
         Then it may break.
`},
		{"withdrawn", with(func(q *api.Question) {
			q.Kind, q.Status, q.Open, q.Blocks = api.QuestionKindApproval, api.QuestionWithdrawn, false, 0
			q.Answer, q.AnsweredBy, q.AnsweredAt = "T-41 was closed another way", "claude-code", &answered
		}), `Q-7  approval   withdrawn 1d ago by claude-code
task     T-41 "Fix flaky login test"
asked    2d ago by claude-code, session a3f2
text     Keep the v1 API,
         or may it break?
reason   T-41 was closed another way
`},
		{"a problem raised by the retry cap", writeRaisedQ, `Q-12  problem   open · raised by the retry cap · blocks 1
task     T-52 "Bump parser dependency"
asked    just now by {cmd}
text     T-52 bounced 3 times (released 2, reopened 1). Last: "still red". Rewrite it, split it, cancel it, or say how to proceed.
answer   none yet; a person gives it with: {cmd} answer Q-12 "..."
`},
		{"about no task, asked by a person", with(func(q *api.Question) {
			q.Task, q.TaskTitle, q.Blocks = "", "", 0
			q.AskedBy, q.AskedKind, q.AskedSession = "ana", api.KindPerson, "wt-1a2b3c4d"
		}), `Q-7  question   open
task     none
asked    2d ago by ana (person), session wt-1a2b3c4d
text     Keep the v1 API,
         or may it break?
answer   none yet; a person gives it with: {cmd} answer Q-7 "..."
`},
		{"unanswered while its task is closed", with(func(q *api.Question) { q.Open, q.Blocks = false, 0 }), `Q-7  question   unanswered, quiet while its task is closed
task     T-41 "Fix flaky login test"
asked    2d ago by claude-code, session a3f2
text     Keep the v1 API,
         or may it break?
answer   none yet; a person gives it with: {cmd} answer Q-7 "..."
`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q := tt.q
			writeSame(t, "show "+q.ID, writeText(t, api.OpShow, api.ShowResult{Question: &q}, "show", q.ID), tt.want)
		})
	}
}

func TestShowLesson(t *testing.T) {
	lesson := api.Lesson{
		ID: "L-3", Kind: api.LessonGotcha, Body: "tests share a package-level clock;\nreset it in TestMain", Task: "T-41",
		Keywords: []string{"clock", "flaky"}, Labels: []string{"ci"}, Paths: []string{"internal/auth", "internal/clock"},
		Actor: "claude-code", Session: "a3f2", CreatedAt: writeAgo(48 * time.Hour),
	}
	writeSame(t, "show L-3", writeText(t, api.OpShow, api.ShowResult{Lesson: &lesson}, "show", "L-3"), `L-3  gotcha   2d ago by claude-code, session a3f2
text     tests share a package-level clock;
         reset it in TestMain
task     T-41
keywords clock, flaky
labels   ci
paths    internal/auth, internal/clock
`)

	// Lessons are superseded, never edited: an old one says which lesson replaced it.
	bare := api.Lesson{ID: "L-1", Kind: api.LessonHowTo, Body: "run make check before a release", SupersededBy: "L-9", Actor: "ana", CreatedAt: writeAgo(40 * 24 * time.Hour)}
	writeSame(t, "show L-1", writeText(t, api.OpShow, api.ShowResult{Lesson: &bare}, "show", "L-1"), `L-1  howto   superseded by L-9 · 40d ago by ana
text     run make check before a release
`)
}

func TestShowJSON(t *testing.T) {
	writeJSON(t, api.OpShow, api.ShowResult{Brief: briefDesign()}, "show", "T-41")
	q := writeRaisedQ
	writeJSON(t, api.OpShow, api.ShowResult{Question: &q}, "show", "Q-12")
	writeJSON(t, api.OpShow, api.ShowResult{Lesson: &api.Lesson{ID: "L-3", Kind: api.LessonGotcha, Body: "reset the clock", Actor: "ana", CreatedAt: testNow}}, "show", "L-3")
}

func TestShowErrors(t *testing.T) {
	// An id that names nothing: exit 3, the core's message and hints as they are.
	x := newTestCLI(t)
	x.Fake.fail(api.OpShow, api.Errorf(api.CodeNotFound, "there is no task T-999").Hint("%s", brand.Cmd("ready")))
	r := x.run("show", "T-999")
	if want := "error: there is no task T-999\n  try: " + brand.Cmd("ready") + "\n"; r.Code != api.ExitNotFound || r.Stdout != "" || r.Stderr != want {
		t.Errorf("exit %d, stdout %q, stderr %q", r.Code, r.Stdout, r.Stderr)
	}
}

// `show B-1` is `sort B-1`: an agent tries it first, and it runs without a prompt (issue 198).
func TestShowLeftover(t *testing.T) {
	x := sortCLI(t)
	sortOK(t, x, "add", "Refunds can pay twice", "--why", "refund() never looks at the order", "--kind", "task")
	want := sortOK(t, x, "sort", "B-1")
	for _, word := range []string{"B-1", "b1", "1"} {
		if got := sortOK(t, x, "show", word); got != want || !strings.Contains(got, "never looks at the order") {
			t.Errorf("show %s:\n%s\nsort B-1:\n%s", word, got, want)
		}
	}
	if got := sortOK(t, x, "show", "B-1", "--json"); got != sortOK(t, x, "sort", "B-1", "--json") {
		t.Errorf("--json differs:\n%s", got)
	}
	sortOK(t, x, "add", "Mails end up in spam", "--why", "seen in a test", "--kind", "task")
	want = sortOK(t, x, "sort", "B-1")
	if got := sortOK(t, x, "show", "B-1", "B-2"); got != sortOK(t, x, "sort", "B-1", "B-2") || !strings.Contains(got, "seen in a test") {
		t.Errorf("two of them:\n%s", got)
	}
	if again := sortOK(t, x, "sort", "B-1"); again != want {
		t.Errorf("showing it changed it:\n%s", again)
	}
	sortFails(t, x, api.ExitUsage, "missing id", "show")
	sortFails(t, x, api.ExitUsage, "is not the id of a leftover", "show", "refunds")
	sortFails(t, x, api.ExitUsage, "always shown whole", "show", "B-1", "--notes", "all")
	sortFails(t, x, api.ExitNotFound, "B-9", "show", "B-9")

	// Where the tracker is used, nothing changes.
	if r := newTestCLI(t).run("show", "B-1"); r.Code != api.ExitUsage || !strings.Contains(r.Stderr, `"B-1" is not an id`) {
		t.Errorf("exit %d, %s", r.Code, r.Stderr)
	}
}

// After `setup` a repository has no file of ours, and its notes are shown all the same.
func TestShowLeftoverWithoutAFileInTheRepository(t *testing.T) {
	x, _ := newSetupCLI(t)
	x.Interactive, x.Host.Terminal = false, false
	sortOK(t, x, "setup", "--tasks", "Linear, team Web")
	readFixInitRepo(t, x)
	sortOK(t, x, "add", "Refunds can pay twice", "--why", "refund() never looks", "--kind", "task")
	if got := sortOK(t, x, "show", "B-1"); got != sortOK(t, x, "sort", "B-1") {
		t.Errorf("show B-1:\n%s", got)
	}
}
