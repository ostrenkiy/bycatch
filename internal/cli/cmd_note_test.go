package cli

import (
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
)

// `note [T] TEXT [--progress | --handoff | --decision | --problem | --lesson
// decision|gotcha|howto] [--keyword K]… [--label L]… [--path P]… [--supersedes L]`
// (DESIGN section 7).
func TestNoteArguments(t *testing.T) {
	bullets := "- reproduced with -count=50\n- suspect the shared clock"
	writeArgsTable(t, api.OpNote, api.NoteResult{NoteID: 7, Task: "T-41", Kind: api.NoteProgress}, []writeArgsCase[api.NoteArgs]{
		{name: "progress is the default kind", args: []string{"note", "T-41", "bisected to commit 4e1f"},
			want: api.NoteArgs{Task: "T-41", Kind: api.NoteProgress, Body: "bisected to commit 4e1f"}},
		{name: "no task: the core takes the one the session holds", args: []string{"note", "bisected to commit 4e1f"},
			want: api.NoteArgs{Kind: api.NoteProgress, Body: "bisected to commit 4e1f"}},
		{name: "--progress says the default out loud", args: []string{"note", "--progress", "T-41", "half way"},
			want: api.NoteArgs{Task: "T-41", Kind: api.NoteProgress, Body: "half way"}},
		{name: "a handoff", args: []string{"note", "T-41", "Reproduced with -count=50; suspect the shared clock", "--handoff"},
			want: api.NoteArgs{Task: "T-41", Kind: api.NoteHandoff, Body: "Reproduced with -count=50; suspect the shared clock"}},
		{name: "a decision", args: []string{"note", "--decision", "keep the retry wrapper: the flake is upstream"},
			want: api.NoteArgs{Kind: api.NoteDecision, Body: "keep the retry wrapper: the flake is upstream"}},
		{name: "a problem", args: []string{"note", "t41", "the staging token is missing", "--problem"},
			want: api.NoteArgs{Task: "T-41", Kind: api.NoteProblem, Body: "the staging token is missing"}},
		{name: "a switch set to false is not a kind", args: []string{"note", "T-41", "x", "--handoff=false", "--decision"},
			want: api.NoteArgs{Task: "T-41", Kind: api.NoteDecision, Body: "x"}},

		// Id shapes: where the kind is known a bare number will do, if text follows it.
		{name: "a bare number followed by text is the task", args: []string{"note", "41", "half way"},
			want: api.NoteArgs{Task: "T-41", Kind: api.NoteProgress, Body: "half way"}},
		{name: "a bare number alone is the text", args: []string{"note", "41"},
			want: api.NoteArgs{Kind: api.NoteProgress, Body: "41"}},
		{name: "an id without its dash", args: []string{"note", "T41", "half way"},
			want: api.NoteArgs{Task: "T-41", Kind: api.NoteProgress, Body: "half way"}},

		// Text that starts with a dash is text.
		{name: "a note that is a bullet list", args: []string{"note", "T-41", bullets, "--handoff"},
			want: api.NoteArgs{Task: "T-41", Kind: api.NoteHandoff, Body: bullets}},
		{name: "a bullet list without a task", args: []string{"note", bullets},
			want: api.NoteArgs{Kind: api.NoteProgress, Body: bullets}},
		{name: "a rule", args: []string{"note", "T-41", "---"}, want: api.NoteArgs{Task: "T-41", Kind: api.NoteProgress, Body: "---"}},
		{name: "a text that is a flag, after a bare --", args: []string{"note", "T-41", "--problem", "--", "--handoff"},
			want: api.NoteArgs{Task: "T-41", Kind: api.NoteProblem, Body: "--handoff"}},
		{name: "the text from stdin", args: []string{"note", "T-41", "-", "--handoff"}, stdin: bullets + "\n\n",
			want: api.NoteArgs{Task: "T-41", Kind: api.NoteHandoff, Body: bullets}},
		{name: "the text from stdin without a task", args: []string{"note", "-"}, stdin: "from a pipe\n",
			want: api.NoteArgs{Kind: api.NoteProgress, Body: "from a pipe"}},

		// Lessons: a kind, tags, and the lesson they replace. They need no task.
		{name: "a lesson without a task", args: []string{"note", "--lesson", "gotcha", "tests share a clock; reset it in TestMain"},
			want: api.NoteArgs{Kind: api.NoteLesson, LessonKind: api.LessonGotcha, Body: "tests share a clock; reset it in TestMain"}},
		{name: "a lesson with everything", args: []string{"note", "T-41", "reset the clock in TestMain", "--lesson=howto",
			"--keyword", "clock", "--keyword", "flaky", "--label", "ci", "--path", "internal/auth", "--path", "internal/clock", "--supersedes", "L-3"},
			want: api.NoteArgs{Task: "T-41", Kind: api.NoteLesson, LessonKind: api.LessonHowTo, Body: "reset the clock in TestMain",
				Keywords: []string{"clock", "flaky"}, Labels: []string{"ci"}, Paths: []string{"internal/auth", "internal/clock"}, Supersedes: "L-3"}},
		{name: "a decision lesson is not a decision note", args: []string{"note", "we pin clocks in tests", "--lesson", "decision"},
			want: api.NoteArgs{Kind: api.NoteLesson, LessonKind: api.LessonDecision, Body: "we pin clocks in tests"}},
		{name: "how-to as the spec writes it", args: []string{"note", "run make check first", "--lesson", "How-To"},
			want: api.NoteArgs{Kind: api.NoteLesson, LessonKind: api.LessonHowTo, Body: "run make check first"}},
		{name: "the superseded lesson as a bare number", args: []string{"note", "x", "--lesson", "gotcha", "--supersedes", "3"},
			want: api.NoteArgs{Kind: api.NoteLesson, LessonKind: api.LessonGotcha, Body: "x", Supersedes: "L-3"}},
	})
}

func TestNoteUsage(t *testing.T) {
	writeUsageTable(t, "note", []writeUsageCase{
		{name: "nothing", args: []string{"note"}, wantErr: "missing text"},
		{name: "an id and no text", args: []string{"note", "T-41"}, wantErr: "missing text", wantHint: "T-41 was read as the id"},
		{name: "a kind and no text", args: []string{"note", "T-41", "--handoff"}, wantErr: "missing text"},
		{name: "blank text", args: []string{"note", "T-41", " "}, wantErr: "the text is empty"},
		{name: "text that was not quoted", args: []string{"note", "T-41", "fixed", "the", "bug"}, wantErr: `unexpected argument "the"`, wantHint: "in quotes"},
		{name: "a question id", args: []string{"note", "Q-7", "x"}, wantErr: `"Q-7" is not a task id`},
		{name: "two kinds", args: []string{"note", "T-41", "x", "--handoff", "--problem"}, wantErr: "a note has one kind: --handoff and --problem do not go together", wantHint: "keep one of them"},
		{name: "a kind and a lesson", args: []string{"note", "T-41", "x", "--decision", "--lesson", "decision"}, wantErr: "--decision and --lesson do not go together"},
		{name: "an unknown lesson kind", args: []string{"note", "x", "--lesson", "tip"}, wantErr: `--lesson takes decision, gotcha or howto, not "tip"`},
		{name: "the text right after --lesson", args: []string{"note", "--lesson", "tests share a clock"}, wantErr: `--lesson takes decision, gotcha or howto, not "tests share a clock"`, wantHint: `--lesson gotcha "..."`},
		{name: "--lesson without a kind", args: []string{"note", "x", "--lesson"}, wantErr: "--lesson needs a value"},
		{name: "a keyword on a note that is no lesson", args: []string{"note", "T-41", "x", "--keyword", "clock"}, wantErr: "--keyword describes a lesson, and this is a progress note", wantHint: "add --lesson"},
		{name: "a path on a handoff", args: []string{"note", "T-41", "x", "--handoff", "--path", "auth/"}, wantErr: "--path describes a lesson, and this is a handoff note"},
		{name: "--supersedes on a note that is no lesson", args: []string{"note", "T-41", "x", "--supersedes", "L-3"}, wantErr: "--supersedes describes a lesson"},
		{name: "a task as the superseded lesson", args: []string{"note", "x", "--lesson", "gotcha", "--supersedes", "T-3"}, wantErr: `--supersedes: "T-3" is not a lesson id`},
		{name: "an empty keyword", args: []string{"note", "x", "--lesson", "gotcha", "--keyword", ""}, wantErr: "--keyword is empty"},
		{name: "a flag with one dash", args: []string{"note", "T-41", "x", "-handoff"}, wantErr: `unexpected argument "-handoff"`, wantHint: "--handoff"},
		{name: "a mistyped flag", args: []string{"note", "T-41", "x", "--hand-off"}, wantErr: "unknown flag --hand-off", wantHint: "the nearest flag is --handoff"},
		{name: "nothing on stdin", args: []string{"note", "T-41", "-"}, wantErr: "stdin is empty"},
	})
}

func TestNoteText(t *testing.T) {
	tests := []struct {
		name string
		args []string
		res  api.NoteResult
		want string
	}{
		{name: "progress",
			args: []string{"note", "bisected to commit 4e1f"},
			res:  api.NoteResult{NoteID: 7, Task: "T-41", Kind: api.NoteProgress},
			want: "+ progress note added to T-41\n"},
		{name: "a decision",
			args: []string{"note", "T-41", "keep the wrapper", "--decision"},
			res:  api.NoteResult{NoteID: 8, Task: "T-41", Kind: api.NoteDecision},
			want: "+ decision note added to T-41\n"},
		{name: "a handoff gives the claim back",
			args: []string{"note", "stopping here", "--handoff"},
			res:  api.NoteResult{NoteID: 9, Task: "T-41", Kind: api.NoteHandoff, Released: true},
			want: "+ handoff note added to T-41\n  released: your claim on T-41 was given back\n"},
		{name: "a handoff on a task the session did not hold",
			args: []string{"note", "T-41", "for whoever takes it", "--handoff"},
			res:  api.NoteResult{NoteID: 9, Task: "T-41", Kind: api.NoteHandoff},
			want: "+ handoff note added to T-41\n"},
		{name: "a third release hits the retry cap",
			args: []string{"note", "T-52", "still red", "--handoff"},
			res:  api.NoteResult{NoteID: 10, Task: "T-52", Kind: api.NoteHandoff, Released: true, Raised: []api.Question{writeRaisedQ}},
			want: "+ handoff note added to T-52\n  released: your claim on T-52 was given back\n" + writeRaisedLine},
		// A problem note reaches nobody by itself: the line says so and how to ask.
		{name: "a problem notifies nobody",
			args: []string{"note", "the staging token is missing", "--problem"},
			res:  api.NoteResult{NoteID: 11, Task: "T-41", Kind: api.NoteProblem},
			want: "+ problem note added to T-41\n  nobody is notified: a note waits to be read. If a person has to act: {cmd} ask T-41 --problem \"...\"\n"},
		{name: "a lesson from a task",
			args: []string{"note", "T-41", "reset the clock in TestMain", "--lesson", "gotcha"},
			res:  api.NoteResult{NoteID: 12, Task: "T-41", Kind: api.NoteLesson, Lesson: "L-3"},
			want: "+ L-3 recorded, a gotcha lesson from T-41\n"},
		{name: "a lesson that stands alone and replaces another",
			args: []string{"note", "run make check before a release", "--lesson", "how-to", "--supersedes", "L-1"},
			res:  api.NoteResult{NoteID: 13, Kind: api.NoteLesson, Lesson: "L-9", Superseded: "L-1"},
			want: "+ L-9 recorded, a howto lesson\n  superseded: L-1 is replaced by L-9\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			writeSame(t, tt.name, writeText(t, api.OpNote, tt.res, tt.args...), tt.want)
		})
	}
}

func TestNoteJSON(t *testing.T) {
	writeJSON(t, api.OpNote, api.NoteResult{NoteID: 9, Task: "T-52", Kind: api.NoteHandoff, Released: true, Raised: []api.Question{writeRaisedQ}}, "note", "stopping here", "--handoff")
	writeJSON(t, api.OpNote, api.NoteResult{NoteID: 13, Kind: api.NoteLesson, Lesson: "L-9", Superseded: "L-1"}, "note", "x", "--lesson", "gotcha", "--supersedes", "L-1")
}

// With no task named and several held, the core's usage error lists them; it is
// printed as it is, with the help of note after it.
func TestNoteWhichTask(t *testing.T) {
	x := newTestCLI(t)
	x.Fake.fail(api.OpNote, api.Errorf(api.CodeUsage, "this session holds 2 tasks: say which one the note is for").
		Hint(`T-41 "Fix flaky login test"`).Hint(`T-52 "Bump parser dependency"`))
	r := x.run("note", "half way")
	want := expand("error: this session holds 2 tasks: say which one the note is for\n" +
		"  try: T-41 \"Fix flaky login test\"\n  try: T-52 \"Bump parser dependency\"\n  try: {cmd} note --help\n")
	if r.Code != api.ExitUsage || r.Stdout != "" || r.Stderr != want {
		t.Errorf("exit %d, stdout %q, stderr:\n%s\nwant:\n%s", r.Code, r.Stdout, r.Stderr, want)
	}
}
