package scenario

// The loop, through the built binary: a repository with the rules file, sessions that
// note and sort, the hooks fed with the JSON a harness sends.
//
// docs/slice-one-plan.md says what the loop is. The nine scenarios of the build handoff
// have a file each, loop_s1_normal_session_test.go to loop_s9_no_adapter_test.go. This
// file holds what they share, and what the loop does at this level beside them: `sort`
// keeps the conventions of the command line, and a question waits for a person.

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/bintest"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/loop"
	"github.com/ostrenkiy/bycatch/internal/oldtracker/oldtrackertest"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// loopOn puts an actor's directory on the loop: it writes the rules file there, as a
// checkout of a repository that has committed it holds it. more is appended to the
// preset.
func loopOn(t *testing.T, a *bintest.Actor, more string) {
	t.Helper()
	a.WriteRules(more)
}

// loopWhy is the reason of every leftover that loopNote notes.
const loopWhy = "it came up while fixing the login test"

// loopIssue is an issue that an agent made, as far as Bycatch is told.
const loopIssue = "https://github.com/example/repo/issues/12"

// loopNote notes a leftover and returns its id.
func loopNote(t *testing.T, a *bintest.Actor, title string, more ...string) string {
	t.Helper()
	var e loop.Entry
	a.JSON(&e, append([]string{"add", title, "--why", loopWhy}, more...)...).OK()
	if e.Ref == "" {
		t.Fatalf("add %q noted nothing: %+v", title, e)
	}
	return e.Ref
}

// loopState reads the buffer as `sort --json` prints it.
func loopState(t *testing.T, a *bintest.Actor) loop.State {
	t.Helper()
	var s loop.State
	a.JSON(&s, "sort", "--all").OK()
	return s
}

// loopDay is the date of an item that is sent home now: the day where the session runs.
// The binary and the test are on the same machine.
func loopDay(w *bintest.World) string { return w.Now().In(time.Local).Format(time.DateOnly) }

// loopHook runs `hook EVENT` as Claude Code does, in the actor's directory with the
// event's JSON on stdin, and returns what it printed. The JSON holds more than the
// binary reads, as the real one does; fields is what belongs to the event.
func loopHook(t *testing.T, a *bintest.Actor, event, session string, fields map[string]any) string {
	t.Helper()
	input := map[string]any{"session_id": session, "transcript_path": "/home/dev/.claude/projects/repo/" + session + ".jsonl", "cwd": a.Dir}
	for k, v := range fields {
		input[k] = v
	}
	data, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	r := a.RunStdin(string(data), "hook", event, "--harness", project.ActorClaudeCode).OK()
	if r.Stderr != "" {
		t.Errorf("hook %s: %s", event, convDump(r))
	}
	return r.Stdout
}

// loopStart is the session-start hook; source is startup, resume, clear or compact. It
// returns the brief, which the harness puts into the session's context.
func loopStart(t *testing.T, a *bintest.Actor, session, source string) string {
	t.Helper()
	return loopHook(t, a, "session-start", session, map[string]any{"hook_event_name": "SessionStart", "source": source})
}

// loopStopFields is what belongs to the end of a turn. active says that the session is
// already going on because a stop hook asked it to.
func loopStopFields(active bool) map[string]any {
	return map[string]any{"hook_event_name": "Stop", "permission_mode": "default", "stop_hook_active": active}
}

// loopStop is the stop hook at the end of a turn, and the command that its line names. It returns
// what that prints, or "" when the session may stop.
func loopStop(t *testing.T, a *bintest.Actor, session string, active bool) string {
	t.Helper()
	line := loopStopLine(t, a, session, active)
	if line == "" {
		return ""
	}
	if strings.Contains(line, "\n") || len(line) > 240 || !strings.Contains(line, "`"+brand.Cmd("prime", "--mine")+"`") {
		t.Fatalf("the end of the turn is not one short line that names the command: %s", line)
	}
	return a.Run("prime", "--mine").OK().Stdout
}

// loopStopLine is the line alone, which names the item it is about by its title.
func loopStopLine(t *testing.T, a *bintest.Actor, session string, active bool) string {
	t.Helper()
	return loopAsked(t, loopHook(t, a, "stop", session, loopStopFields(active)))
}

// loopAsked reads what a stop hook printed: nothing, or the one document with which a
// harness is told to go on: Claude Code's own for a word from a hook, and Codex's.
func loopAsked(t *testing.T, out string) string {
	t.Helper()
	if out == "" {
		return ""
	}
	var answer struct {
		Decision string
		Reason   string
		Output   struct {
			Event string `json:"hookEventName"`
			Text  string `json:"additionalContext"`
		} `json:"hookSpecificOutput"`
	}
	err := json.Unmarshal([]byte(out), &answer)
	switch {
	case err == nil && answer.Decision == "block" && answer.Reason != "" && answer.Output.Text == "":
		return answer.Reason
	case err == nil && answer.Decision == "" && answer.Output.Event == "Stop" && answer.Output.Text != "":
		return answer.Output.Text
	}
	t.Fatalf("a stop hook says to go on and why, or nothing (%v):\n%s", err, out)
	return ""
}

// loopEnd is the session-end hook, which prints nothing. It returns the buffer's record
// of the session.
func loopEnd(t *testing.T, w *bintest.World, a *bintest.Actor, session, reason string) buffer.End {
	t.Helper()
	if out := loopHook(t, a, "session-end", session, map[string]any{"hook_event_name": "SessionEnd", "reason": reason}); out != "" {
		t.Errorf("the session-end hook prints %q", out)
	}
	b := buffer.Open(filepath.Join(w.StoreDir(), buffer.FileName))
	defer b.Close()
	ends, err := b.Ends(t.Context())
	if err != nil || len(ends) == 0 || ends[len(ends)-1].Session != session {
		t.Fatalf("the buffer has no record of the end of %s: %+v, %v", session, ends, err)
	}
	return ends[len(ends)-1]
}

// TestLoopSortFollowsTheConventions is the row of `sort` in the table of
// TestConvEveryCommandHasJSON: a run that succeeds prints exactly one JSON document, the
// typed result; a run that fails prints the error in both forms, with hints that name
// real commands and flags.
func TestLoopSortFollowsTheConventions(t *testing.T) {
	w := bintest.NewWorld(t, bintest.Local)
	a := w.Actor("claude-code", "agent", "sess-a")
	loopOn(t, a, "")
	id := loopNote(t, a, "Fix the flaky login test")

	// The run that succeeds: the list, and nothing beside the typed result.
	r := a.Run("sort", "--json").OK()
	var state loop.State
	if err := convStrict(r.Stdout, &state); err != nil {
		t.Fatalf("sort --json: %v\n%s", err, convDump(r))
	}
	if len(state.Unsorted) != 1 || state.Unsorted[0].Ref != id || state.Unsorted[0].Session != "sess-a" {
		t.Errorf("sort --json lists %+v, want %s alone", state, id)
	}
	// And a sort of one item: the result of the sort.
	done := loopNote(t, a, "Rename the helper")
	r = a.Run("sort", done, "--done", "--json").OK()
	var res loop.Result
	if err := convStrict(r.Stdout, &res); err != nil || res.Item.Outcome != buffer.Done {
		t.Fatalf("sort --done --json: %v\n%s", err, convDump(r))
	}

	// The runs that fail, each in both forms and with its hints checked.
	for _, fail := range []struct {
		call  convCall
		class api.Code
		says  string
	}{
		{convBy(a, "sort", "B-9999", "--drop"), api.CodeNotFound, "there is no leftover B-9999"},
		{convBy(a, "sort", id, "--send"), api.CodeUsage, "has no kind yet"},
		{convBy(a, "sort", id, "--send", "--kind", "task"), api.CodeUsage, "has no owner and done-when"},
		{convBy(a, "sort", id, "--send", "--kind", "lesson", "--owner", "ana"), api.CodeUsage, "lesson is not a kind of item"},
		{convBy(a, "sort", id, "--placed", "https://tracker.example.test/1", "--kind", "task", "--owner", "ana"), api.CodeUsage, "has no done-when"},
		{convBy(a, "sort", id, "--send", "--kind", "fact", "--owner", "ana"), api.CodeConflict, "a fact goes to the doc it belongs in"},
		{convBy(a, "sort", id, "--done", "--drop"), api.CodeUsage, "--done and --drop"},
		{convBy(a, "sort", done, "--drop"), api.CodeConflict, "left the buffer before"},
		{convBy(a, "add", "A gotcha", "--why", "x", "--kind", "gotcha"), api.CodeUsage, "gotcha is not a kind of item"},
		{convBy(a, "add", "No reason given"), api.CodeUsage, "noted with its reason"},
	} {
		e := convFails(t, fail.call, fail.class)
		if !strings.Contains(e.Message, fail.says) {
			t.Errorf("%s: the message does not say %q: %s", fail.call.line(), fail.says, e.Message)
		}
		convCheckHints(t, fail.call, e)
	}
	// A failed sort left the item where it was. (The buffer holds one more by now: the
	// hint of the note without a reason is a command line, and the check above ran it.)
	if s := loopState(t, a); !slices.ContainsFunc(s.Unsorted, func(e loop.Entry) bool { return e.Ref == id && e.Title == "Fix the flaky login test" }) {
		t.Errorf("after the failed sorts the buffer holds %+v", s.Unsorted)
	}

	// Where the repository has no inbox, `sort` says so and how to get one.
	off := w.Actor("codex", "agent", "sess-b")
	e := convFails(t, convBy(off, "sort"), api.CodeNotFound)
	if !strings.Contains(e.Message, "has no inbox") {
		t.Errorf("sort without the rules file: %s", e.Message)
	}
	convCheckHints(t, convBy(off, "sort"), e)
}

// A question is what no session can sort. It waits in the buffer for a person, across
// sessions, and leaves as what the answer made of it. On the way: which files the loop
// makes.
func TestLoopAQuestionWaitsForAPerson(t *testing.T) {
	w := bintest.NewWorld(t, bintest.Local)
	a := w.ClaudeCode("sess-a")
	loopOn(t, a, "")

	// Without anything noted there is no buffer file, whatever reads.
	a.Run("sort").OK()
	a.Run("prime").OK()
	if asked := loopStop(t, a, "sess-a", false); asked != "" {
		t.Errorf("a session that noted nothing is asked:\n%s", asked)
	}
	bufferFile := filepath.Join(w.StoreDir(), buffer.FileName)
	if _, err := os.Stat(bufferFile); !os.IsNotExist(err) {
		t.Errorf("reading made the buffer's file (%v)", err)
	}

	question := loopNote(t, a, "Keep the v1 API, or may it break?", "--kind", "question")
	if _, err := os.Stat(bufferFile); err != nil {
		t.Fatalf("the buffer is not in the project's directory: %v", err)
	}
	// The stop hook does not ask the session to sort it, but to put it to the person.
	asked := loopStop(t, a, "sess-a", false)
	if !strings.HasPrefix(asked, "This session noted 1 question for a person.\n") || !strings.Contains(asked, "\nPut it to the person in your reply") || !strings.Contains(asked, question+" ") {
		t.Errorf("the end of the turn, with a question noted:\n%s", asked)
	}
	// It is not unsorted, and the session leaves it behind.
	if s := loopState(t, a); len(s.Unsorted) != 0 || len(s.Waiting) != 1 || s.Waiting[0].Ref != question {
		t.Errorf("the buffer with a question in it: %+v", s)
	}
	if end := loopEnd(t, w, a, "sess-a", "prompt_input_exit"); end.Left != 1 || end.Reason != "prompt_input_exit" || end.Actor != project.ActorClaudeCode {
		t.Errorf("the record of the session's end: %+v", end)
	}

	// The next session, four days later, in another worktree of the same repository:
	// its brief opens with the question that still waits, and does not flag it as late.
	w.Advance(4 * 24 * time.Hour)
	b := w.ClaudeCode("sess-b")
	loopOn(t, b, "")
	brief := loopStart(t, b, "sess-b", "startup")
	lines := strings.Split(brief, "\n")
	if lines[0] != brand.Title+" leftovers · 0 unsorted · 1 waiting for a person" || lines[1] != "waiting for a person" ||
		!strings.HasPrefix(lines[2], "  "+question+"  4d  question  ") || strings.Contains(brief, "past the limit") {
		t.Errorf("the next session's brief:\n%s", brief)
	}

	// A person answers; the item is a leftover again, and past the limit by its age.
	ana := w.Actor("ana", api.KindPerson, "ana-terminal")
	loopOn(t, ana, "")
	ana.Run("sort", question, "--answer", "Keep v1 until March").OK()
	prime := b.Run("prime").OK().Stdout
	if !strings.HasPrefix(prime, brand.Title+" leftovers · 1 unsorted, 1 past the limit of 3d · 0 waiting for a person\n  "+question+"  4d  no kind yet  ") {
		t.Errorf("the brief after the answer:\n%s", prime)
	}
	b.Run("sort", question, "--send", "--kind", "decision").OK()
	if got, _ := os.ReadFile(filepath.Join(b.Dir, "docs", "decisions.md")); !strings.Contains(string(got), "Answer: Keep v1 until March") || !strings.Contains(string(got), "Owner: ana") {
		t.Errorf("the answered question as a decision, in the second worktree:\n%s", got)
	}
	if s := loopState(t, b); len(s.Unsorted)+len(s.Waiting) != 0 {
		t.Errorf("the buffer is not empty at the end: %+v", s)
	}
}

// Issue 15: a question leaves only with a person's word, whatever a session tries, be it the
// one that noted the question or a later one. The harness's own session ids and its stop hook
// decide here who may still correct a slip.
func TestLoopAQuestionLeavesOnlyWithAPersonsWord(t *testing.T) {
	w := bintest.NewWorld(t, bintest.Local)
	a := w.ClaudeCode("sess-a")
	loopOn(t, a, "")
	refused := func(who *bintest.Actor, args ...string) {
		t.Helper()
		call := convBy(who, append([]string{"sort"}, args...)...)
		e := convFails(t, call, api.CodeRefused)
		if !strings.Contains(e.Message, args[0]+" waits for a person") || !strings.Contains(strings.Join(e.Hints, "\n"), brand.Cmd("sort", args[0], "--answer", `"..."`, "--owner", "NAME")) {
			t.Errorf("%s: %s\n%s", call.line(), e.Message, strings.Join(e.Hints, "\n"))
		}
		convCheckHints(t, call, e)
	}

	bucket := loopNote(t, a, "May I delete the old bucket?", "--kind", "question")
	windows := loopNote(t, a, "May we drop Windows 10?", "--kind", "question")
	// A slip is corrected in the turn that made it, and is then a leftover like any other.
	slip := loopNote(t, a, "Fix the flaky login test", "--kind", "question")
	a.Run("sort", slip, "--kind", "task").OK()
	a.Run("sort", slip, "--drop").OK()

	// The end of the turn lists the two that are left. From here on they are the person's.
	if asked := loopStop(t, a, "sess-a", false); !strings.HasPrefix(asked, "This session noted 2 questions for a person.") {
		t.Errorf("the end of the turn:\n%s", asked)
	}
	refused(a, bucket, "--drop")
	refused(a, bucket, "--done")
	refused(a, windows, "--send", "--kind", "decision", "--owner", "ana")
	refused(a, windows, "--placed", "https://wiki.example.test/rules", "--kind", "rule", "--owner", "ana")
	refused(a, windows, "--kind", "idea")

	// A session that is killed is never asked about what it noted. The next one reads its
	// question in the brief, and can settle it as little.
	killed := w.ClaudeCode("sess-b")
	loopOn(t, killed, "")
	addresses := loopNote(t, killed, "May we store e-mail addresses?", "--kind", "question")
	next := w.ClaudeCode("sess-c")
	loopOn(t, next, "")
	if brief := loopStart(t, next, "sess-c", "startup"); !strings.Contains(brief, addresses+" ") {
		t.Errorf("the next session's brief:\n%s", brief)
	}
	refused(next, addresses, "--kind", "idea")
	refused(next, addresses, "--drop")

	if s := loopState(t, next); len(s.Unsorted) != 0 || len(s.Waiting) != 3 {
		t.Errorf("after every refusal the buffer holds %+v", s)
	}
	if _, err := os.Stat(filepath.Join(a.Dir, "docs", "decisions.md")); !os.IsNotExist(err) {
		t.Errorf("an open question made a file of decisions (%v)", err)
	}

	// A person's word: their own command, or an answer that an agent passes on.
	ana := w.Actor("ana", api.KindPerson, "ana-terminal")
	loopOn(t, ana, "")
	ana.Run("sort", bucket, "--drop").OK()
	next.Run("sort", windows, "--answer", "Yes, after March", "--owner", "ana").OK()
	next.Run("sort", windows, "--send", "--kind", "decision").OK()
	if got, _ := os.ReadFile(filepath.Join(next.Dir, "docs", "decisions.md")); !strings.Contains(string(got), "Answer: Yes, after March") || !strings.Contains(string(got), "Owner: ana") {
		t.Errorf("the answered question as a decision:\n%s", got)
	}
	if s := loopState(t, next); len(s.Unsorted) != 0 || len(s.Waiting) != 1 || s.Waiting[0].Ref != addresses {
		t.Errorf("at the end the buffer holds %+v", s)
	}
}

// What the old task tracker still holds is said once at the start of a session, until a
// person has it written out. The file is only read, byte for byte what it was, and a
// repository that has no inbox yet hears of it as well.
func TestLoopSaysWhatTheOldTrackerHolds(t *testing.T) {
	w := bintest.NewWorld(t, bintest.Local)
	a := w.ClaudeCode("sess-a")
	file := oldtrackertest.Put(t, w.DataDir, w.Project)
	before, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	const holds = "3 open tasks, 1 open question and 1 lesson are still in it, and nothing was deleted. "
	starts := func() string { return loopStart(t, a, "sess-a", "startup") }
	if out := starts(); !strings.Contains(out, "Tell the person once: ") || !strings.Contains(out, holds) || !strings.Contains(out, brand.Cmd("init")+" gives the project an inbox") {
		t.Errorf("a repository without an inbox hears:\n%s", out)
	}
	loopOn(t, a, "")
	if out := starts(); strings.Count(out, holds) != 1 || strings.Contains(out, "gives the project an inbox") {
		t.Errorf("a repository with an inbox hears:\n%s", out)
	}
	e := convFails(t, convBy(a, "claim", "--next"), api.CodeUsage)
	if !strings.Contains(e.Message, "is gone") || !strings.Contains(strings.Join(e.Hints, "\n"), holds) {
		t.Errorf("a command of the old tracker: %+v", e)
	}

	text := a.Run("export").OK().Stdout
	for _, part := range []string{"## Open tasks (3)", "## Questions (2)", "## Lessons (1)", "## Closed tasks (1)"} {
		if !strings.Contains(text, part) {
			t.Errorf("export does not write out %q:\n%s", part, text)
		}
	}
	if out := starts(); strings.Contains(out, "old task tracker") {
		t.Errorf("after the export a session still hears of it:\n%s", out)
	}
	if after, err := os.ReadFile(file); err != nil || !bytes.Equal(before, after) {
		t.Errorf("the old file changed (%v)", err)
	}
	if again := a.Run("export").OK().Stdout; again != text {
		t.Errorf("a second export differs:\n%s", again)
	}
}
