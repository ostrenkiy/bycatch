package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/rules"
	"github.com/ostrenkiy/bycatch/internal/rules/rulestest"
)

// Issue 109: two ideas stood only in a reply. The person did not answer, and the stop hook said
// nothing, because it knew only what was in the buffer.

// toldStop is the end of a turn, and returns the question the session gets, or "".
func toldStop(t *testing.T, x *testCLI, more map[string]any) string {
	t.Helper()
	fields := map[string]any{"hook_event_name": "Stop", "stop_hook_active": false}
	for k, v := range more {
		fields[k] = v
	}
	x.Stdin = leftHookInput(t, x, fields)
	r := x.run("hook", "stop", "--harness", "codex")
	if r.Code != api.ExitOK || r.Stderr != "" {
		t.Fatalf("hook stop: exit %d, stderr %q", r.Code, r.Stderr)
	}
	if r.Stdout == "" {
		return ""
	}
	var doc map[string]string
	oneJSON(t, r.Stdout, &doc)
	if doc["decision"] != "block" {
		t.Fatalf("the hook's answer: %s", r.Stdout)
	}
	return doc["reason"]
}

var toldLong = map[string]any{"last_assistant_message": strings.Repeat("Two ideas exist only on the page. ", 10)}

const toldStart = brand.Title + ": was something only mentioned here, and noted nowhere?"

func TestStopAsksOnceWhatWasOnlyTold(t *testing.T) {
	x := sortCLI(t)
	if q := toldStop(t, x, map[string]any{"last_assistant_message": "Done.", "transcript_path": nil}); q != "" {
		t.Errorf("asked after a short reply:\n%s", q)
	}
	active := map[string]any{"stop_hook_active": true, "last_assistant_message": toldLong["last_assistant_message"]}
	if q := toldStop(t, x, active); q != "" {
		t.Errorf("asked while the session goes on at a stop hook's word:\n%s", q)
	}

	// The buffer does not exist yet: nobody noted anything, which is the case that matters.
	q := toldStop(t, x, toldLong)
	if !strings.HasPrefix(q, toldStart) || !strings.Contains(q, "`"+brand.Cmd("prime", "--mine", "--told")+"`") {
		t.Fatalf("the question:\n%s", q)
	}
	// What it names works without a buffer too, and lets a session leave the notes out that was
	// told to write nothing (issue 166).
	contains(t, "prime --mine --told", sortOK(t, x, "prime", "--mine", "--told"), "Look back at what you told the person",
		brand.Cmd("sort", "--ask", "ID"), "told you to change nothing at all", "is about the project and not about notes", "How to put notes to a person")
	if _, err := os.Stat(sortBufferFile(x)); !os.IsNotExist(err) {
		t.Error("the question made the buffer's file")
	}
	if q := toldStop(t, x, toldLong); q != "" {
		t.Errorf("asked a second time:\n%s", q)
	}
	other := map[string]any{"session_id": "another-session", "last_assistant_message": toldLong["last_assistant_message"]}
	if q := toldStop(t, x, other); !strings.HasPrefix(q, toldStart) {
		t.Errorf("another session is not asked: %q", q)
	}
}

// A session that noted one thing can have told of four more.
func TestStopAsksBothQuestionsAtOnce(t *testing.T) {
	x := sortCLI(t)
	sortOK(t, x, "add", "Fix the flaky login test", "--why", "it fails about one run in ten")
	q := toldStop(t, x, toldLong)
	if q != brand.Title+": \"Fix the flaky login test\" has no home yet. Before you stop, run `"+brand.Cmd("prime", "--mine", "--told")+"` and do what it says." {
		t.Errorf("the questions:\n%s", q)
	}
	contains(t, "what it names", sortOK(t, x, "prime", "--mine", "--told"), "This session noted 1 leftover", "\n\nLook back at what you told")
	if q := toldStop(t, x, toldLong); q != "" {
		t.Errorf("asked again:\n%s", q)
	}
}

// In a project's thread the reply goes out through a tool and the last message is short. The size
// of the record then says that the session did some work.
func TestStopAsksAfterMuchWorkWithAShortLastMessage(t *testing.T) {
	x := sortCLI(t)
	record := filepath.Join(t.TempDir(), "session.jsonl")
	in := map[string]any{"last_assistant_message": "I posted it.", "transcript_path": record}
	if q := toldStop(t, x, in); q != "" {
		t.Errorf("asked without a record:\n%s", q)
	}
	if err := os.WriteFile(record, make([]byte, toldRecord-1), 0o600); err != nil {
		t.Fatal(err)
	}
	if q := toldStop(t, x, in); q != "" {
		t.Errorf("asked after little work:\n%s", q)
	}
	if err := os.WriteFile(record, make([]byte, toldRecord), 0o600); err != nil {
		t.Fatal(err)
	}
	if q := toldStop(t, x, in); !strings.HasPrefix(q, toldStart) {
		t.Errorf("not asked after much work: %q", q)
	}
}

// A short session that sends its reply through a tool is asked too: the two ideas of issue 109 went
// out that way.
func TestStopAsksAfterAReplyThroughATool(t *testing.T) {
	x := sortCLI(t)
	record := filepath.Join(t.TempDir(), "session.jsonl")
	in := map[string]any{"last_assistant_message": "I posted it.", "transcript_path": record}
	long := strings.Repeat("Two ideas exist only on the page. ", 10)
	use := func(kind, tool, text string) string {
		return readFixHookJSON(t, map[string]any{"type": kind, "message": map[string]any{"content": []any{
			map[string]any{"type": "tool_use", "name": tool, "input": map[string]any{"text": text, "n": 1}},
		}}}) + "\n"
	}
	write := func(lines ...string) {
		t.Helper()
		if err := os.WriteFile(record, []byte(strings.Join(lines, "")), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	other := []string{
		"not JSON\n", `{"type":"assistant","message":{"content":"text"}}` + "\n", `{"type":"assistant","message":7}` + "\n",
		use("assistant", "Write", long), use("assistant", "mcp__docs__read", long),
		use("assistant", "mcp__chat__post_message", "Done."), use("user", "mcp__chat__post_message", long),
	}
	write(other...)
	if q := toldStop(t, x, in); q != "" {
		t.Errorf("asked although no longer reply went out:\n%s", q)
	}
	write(append(other, use("assistant", "mcp__chat__post_message", long))...)
	if q := toldStop(t, x, in); !strings.HasPrefix(q, toldStart) {
		t.Errorf("not asked after a reply through a tool: %q", q)
	}
}

func TestStopAsksWhatWasToldOnlyWhereTheRulesSaySo(t *testing.T) {
	x := sortCLI(t)
	file := rules.Path(x.Dir)
	text, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(text), "\n") {
		if strings.HasPrefix(line, "ask_told") {
			text = []byte(strings.Replace(string(text), line+"\n", "", 1))
		}
	}
	if err := os.WriteFile(file, text, 0o644); err != nil {
		t.Fatal(err)
	}
	if q := toldStop(t, x, toldLong); q != "" {
		t.Errorf("a rules file from before the setting asks:\n%s", q)
	}
}

// A session that goes on for hours is asked again, about what came since.
func TestStopAsksAgainAfterSomeHours(t *testing.T) {
	x := sortCLI(t)
	record := filepath.Join(t.TempDir(), "session.jsonl")
	size := func(n int) {
		t.Helper()
		if err := os.WriteFile(record, make([]byte, n), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	short := map[string]any{"last_assistant_message": "Done.", "transcript_path": record}

	size(toldRecord)
	if q := toldStop(t, x, short); !strings.HasPrefix(q, toldStart) {
		t.Fatalf("the first question: %q", q)
	}
	x.Now = testNow.Add(toldAgain - time.Minute)
	if q := toldStop(t, x, toldLong); q != "" {
		t.Errorf("asked again too early:\n%s", q)
	}
	// Late enough, but a short line and little work since the question: the old work does not count.
	x.Now = testNow.Add(toldAgain)
	size(toldRecord + 1000)
	if q := toldStop(t, x, short); q != "" {
		t.Errorf("asked again although nothing came since:\n%s", q)
	}
	size(2 * toldRecord)
	if q := toldStop(t, x, short); !strings.HasPrefix(q, toldStart) {
		t.Errorf("not asked again after more work: %q", q)
	}
	// The hours count from the last question.
	x.Now = x.Now.Add(time.Hour)
	if q := toldStop(t, x, toldLong); q != "" {
		t.Errorf("asked a third time too early:\n%s", q)
	}
	x.Now = x.Now.Add(toldAgain)
	if q := toldStop(t, x, toldLong); !strings.HasPrefix(q, toldStart) {
		t.Errorf("not asked again after a longer reply: %q", q)
	}
}

// Again, only a reply through a tool that came after the question counts.
func TestStopAsksAgainAfterANewReplyThroughATool(t *testing.T) {
	x := sortCLI(t)
	record := filepath.Join(t.TempDir(), "session.jsonl")
	in := map[string]any{"last_assistant_message": "I posted it.", "transcript_path": record}
	line := readFixHookJSON(t, map[string]any{"type": "assistant", "message": map[string]any{"content": []any{
		map[string]any{"type": "tool_use", "name": "mcp__chat__post_message", "input": map[string]any{"text": strings.Repeat("An idea. ", 40)}},
	}}}) + "\n"
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(record, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(line)
	if q := toldStop(t, x, in); q == "" {
		t.Fatal("the first question did not come")
	}
	x.Now = testNow.Add(toldAgain)
	write(line + `{"type":"user"}` + "\n")
	if q := toldStop(t, x, in); q != "" {
		t.Errorf("asked again about the old reply:\n%s", q)
	}
	write(line + line)
	if q := toldStop(t, x, in); q == "" {
		t.Error("not asked again after a new reply")
	}
}

// The advice stands where a person or a new session meets the item.
func TestAdviceStandsBesideWhatWaits(t *testing.T) {
	x := sortCLI(t)
	sortOK(t, x, "add", "Check stock in the database", "--why", "Keep: two buyers can get the last one", "--kind", "task")
	sortOK(t, x, "sort", "B-1", "--ask", "--owner", "Dana", "--done-when", "the last one is sold once")
	sortOK(t, x, "add", "Rename the cache", "--why", "Leave out: a matter of taste", "--kind", "task")
	sortOK(t, x, "sort", "B-2", "--ask", "--owner", "Dana", "--done-when", "it has a new name")
	sortOK(t, x, "add", "Not prepared", "--why", "Keep: no advice yet for a person")

	x.Stdin = leftHookInput(t, x, map[string]any{"source": "startup", "session_id": "a-new-session"})
	brief := x.run("hook", "session-start", "--harness", "claude-code").Stdout
	for name, text := range map[string]string{"the brief": brief, "sort": sortOK(t, x, "sort")} {
		if strings.Count(text, "advice: keep") != 1 || strings.Count(text, "advice: leave out") != 1 {
			t.Errorf("%s:\n%s", name, text)
		}
	}
	// It is for the person who decides, so the entry begins with the reason itself.
	sortOK(t, x, "sort", "B-1", "--yes", "--by", "Dana")
	if sent := x.home(rulestest.Tracker.Key).Sent(); len(sent) != 1 || !strings.HasPrefix(sent[0].Why, "two buyers can get the last one") {
		t.Errorf("sent home: %+v", sent)
	}
	// So does the text that an agent copies into a home it reaches with its own tools.
	sortOK(t, x, "add", "Run the tests before a push", "--why", "Keep: a broken main stops everybody", "--kind", "rule")
	out := sortOK(t, x, "sort", "B-4", "--send", "--owner", "Dana")
	if !strings.Contains(out, "a broken main stops everybody") || strings.Contains(out, "Keep:") {
		t.Errorf("for the agent to put there:\n%s", out)
	}
}

// Where the agent makes the entry it gets a line to add to one that is there already. The advice is
// for the person here too.
func TestLineForAnExistingEntryHasNoAdvice(t *testing.T) {
	x := healthOnLoop(t, rules.Choice{Kind: "task", Home: "agent", Value: "Linear, team Web"})
	sortOK(t, x, "add", "Fix the refund", "--why", "Keep: it pays twice", "--kind", "task")
	out := sortOK(t, x, "sort", "B-1", "--send", "--owner", "Dana", "--done-when", "it pays once")
	if !strings.Contains(out, "it pays twice Done when: it pays once.") || strings.Contains(out, "Keep:") {
		t.Errorf("for the agent to put there:\n%s", out)
	}
}

// The hook on a file has the agent end its reply with a question about an older note. A second message
// would hide it, so what was only told is asked about at the end of the next turn.
func TestStopLeavesTheQuestionAboutAnOlderNoteInSight(t *testing.T) {
	x := fileCLI(t)
	if got := fileHook(t, x, "s-1", "Edit", map[string]any{"file_path": "a/form.go"}, nil); !strings.Contains(got, "B-1") {
		t.Fatalf("the hook on a file: %q", got)
	}
	stop := func(session, reply string) string {
		x.Stdin = leftHookInput(t, x, map[string]any{"session_id": session, "hook_event_name": "Stop", "stop_hook_active": false, "last_assistant_message": reply})
		return sortOK(t, x, "hook", "stop", "--harness", "claude-code")
	}
	long := toldLong["last_assistant_message"].(string)
	if q := stop("s-1", long+"An older note, B-1, says the form tries three times. Shall I fix that too?"); q != "" {
		t.Errorf("asked over the question about the older note:\n%s", q)
	}
	if q := stop("s-2", long+"See B-1."); !strings.Contains(q, "only mentioned here") {
		t.Errorf("a session that was shown no note is not asked: %q", q)
	}
	// The answer to that question is often short and names the note again. What was told stands in
	// the reply before it.
	if q := stop("s-1", "Left it as it is, and dropped B-1."); !strings.Contains(q, "only mentioned here") {
		t.Errorf("not asked at the end of the next turn: %q", q)
	}
	if q := stop("s-1", long+"B-1 is dropped."); q != "" {
		t.Errorf("asked a second time: %q", q)
	}
}

// A session that looks back by itself before its last message is not asked afterwards, and the person
// reads one message (issue 318).
func TestASessionThatLookedBackIsNotAsked(t *testing.T) {
	x := sortCLI(t)
	x.Stdin = leftHookInput(t, x, map[string]any{"source": "startup"})
	contains(t, "the brief", sortOK(t, x, "hook", "session-start", "--harness", "claude-code"), leftLook)
	sortOK(t, x, "prime", "--mine")
	sortOK(t, x, "prime", "--mine", "--told")
	if q := toldStop(t, x, toldLong); q != "" {
		t.Errorf("asked all the same: %s", q)
	}
	if q := toldStop(t, x, map[string]any{"session_id": "another", "last_assistant_message": toldLong["last_assistant_message"]}); q == "" {
		t.Error("another session is not asked")
	}
}
