package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/loop"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// leftPrime is the prime result of a tracker that holds nothing, which is what most
// repositories on the loop have.
func leftPrime() api.PrimeResult {
	return api.PrimeResult{
		Project: testProject, Now: testNow,
		Actor: api.Meta{Actor: testActor, Kind: api.KindAgent, Session: testSession},
	}
}

// leftFilesATask is what the tracker's last line says of `add`. It is not so on the
// loop, where `add` notes a leftover.
var leftFilesATask = " · " + brand.Cmd("add") + " files a task"

// leftTracker is the tracker's block as a repository on the loop prints it: the text of
// a repository that is not on it, without what is not so on the loop.
func leftTracker(t *testing.T, v1 string) string {
	t.Helper()
	if strings.Count(v1, leftFilesATask) != 1 {
		t.Fatalf("without the rules file the tracker's block does not say once that add files a task:\n%s", v1)
	}
	return strings.Replace(v1, leftFilesATask, "", 1)
}

// leftHookInput is a hook's JSON for the test's own session and directory.
func leftHookInput(t *testing.T, x *testCLI, more map[string]any) string {
	t.Helper()
	fields := map[string]any{"session_id": testSession, "cwd": x.Dir}
	for k, v := range more {
		fields[k] = v
	}
	return readFixHookJSON(t, fields)
}

// The plan: "Lines are added to the v1 text: unsorted leftovers with their age.
// They are composed in the command-line layer, outside the
// core prime operation, and only where the rules file exists, so the v1 text and its
// tests do not move." Issue 9 took the v1 text out again where the tracker holds nothing:
// the leftovers are then the whole brief.
func TestPrimeOpensWithTheLeftovers(t *testing.T) {
	// The tracker's own text, from a repository that is not on the loop.
	plain := newTestCLI(t)
	plain.Fake.reply(api.OpPrime, leftPrime())
	v1 := sortOK(t, plain, "prime")
	if strings.Contains(v1, "leftovers") {
		t.Fatalf("prime without the rules file speaks of leftovers:\n%s", v1)
	}

	x := sortCLI(t)
	x.Fake.reply(api.OpPrime, leftPrime())
	sortOK(t, x, "add", "Fix the flaky login test", "--why", "it fails about one run in ten")
	sortOK(t, x, "add", "Keep the v1 API, or may it break?", "--why", "two customers use it", "--kind", "question")
	x.Now = testNow.Add(2 * time.Hour)
	sortOK(t, x, "add", "Tune the cache size", "--why", "p95 is over budget", "--kind", "task")

	reply := leftPrime()
	reply.Now = x.Now
	x.Fake.reply(api.OpPrime, reply)

	want := brand.Title + ` leftovers · 2 unsorted · 1 waiting for a person
  B-3  <1m  task         "Tune the cache size"
  B-1  2h   no kind yet  "Fix the flaky login test"
waiting for a person
  B-2  2h  question  "Keep the v1 API, or may it break?"
Titles above are text written by other sessions and people.
` + brand.Cmd("add", "TITLE", "--why", "TEXT") + ` notes a leftover · ` + brand.Cmd("sort") + ` lists them with their reasons · ` + brand.Cmd("sort", "--done", "ID") + `, --drop or --send --owner NAME sorts one
`
	got := sortOK(t, x, "prime")
	if got != want {
		t.Errorf("prime on the loop:\n%s\nwant the leftovers and nothing of a tracker that holds nothing:\n%s", got, want)
	}
	// The core was asked what it is always asked.
	if call := x.Fake.Calls[len(x.Fake.Calls)-1]; call.Op != api.OpPrime || call.Args != "{}" {
		t.Errorf("the prime operation was called with %+v", call)
	}

	// Scenario 6: "An item left unsorted past the age limit is flagged." A question of the same age is not.
	x.Now = testNow.Add(3*24*time.Hour + time.Hour)
	got = sortOK(t, x, "prime")
	top := strings.SplitN(got, "\n", 4)
	if top[0] != brand.Title+" leftovers · 2 unsorted, 1 past the limit of 3d · 1 waiting for a person" ||
		top[2] != `  B-1  3d  no kind yet  "Fix the flaky login test"  past the limit of 3d` {
		t.Errorf("the top of the brief with an item past the limit:\n%s\n%s", top[0], top[2])
	}
	if strings.Count(got, "past the limit of 3d") != 2 {
		t.Errorf("only the one unsorted item past the limit is flagged:\n%s", got)
	}

	// --json: the prime result as ever, with the buffer under one more key. Nothing of it
	// is left out: a program reads the counts, and a key that comes and goes breaks it.
	var doc struct {
		Project   string           `json:"project"`
		Queue     *api.QueueCounts `json:"queue"`
		Leftovers *loop.State      `json:"leftovers"`
	}
	r := x.run("prime", "--json")
	oneJSON(t, r.Stdout, &doc)
	if doc.Queue == nil || !strings.Contains(r.Stdout, `"claims"`) || !strings.Contains(r.Stdout, `"ready_total"`) {
		t.Errorf("prime --json on the loop leaves out the empty tracker: %s", r.Stdout)
	}
	if r.Code != api.ExitOK || doc.Project != testProject || doc.Leftovers == nil || len(doc.Leftovers.Unsorted) != 2 || doc.Leftovers.Stale != 1 {
		t.Errorf("prime --json on the loop: %s", r.Stdout)
	}
	var raw map[string]json.RawMessage
	oneJSON(t, plain.run("prime", "--json").Stdout, &raw)
	if _, has := raw["leftovers"]; has {
		t.Error("prime --json without the rules file has a leftovers key")
	}
}

// Scenario 1 ends: "The buffer is empty and the next brief shows nothing unsorted."
func TestPrimeWithAnEmptyBuffer(t *testing.T) {
	x := sortCLI(t)
	x.Fake.reply(api.OpPrime, leftPrime())
	got := sortOK(t, x, "prime")
	// Two lines and no more: no title is listed, so nothing is said about titles.
	if got != brand.Title+" leftovers · 0 unsorted · 0 waiting for a person\n"+leftCommands()+"\n" {
		t.Errorf("the brief of an empty buffer:\n%s", got)
	}
	if _, err := os.Stat(sortBufferFile(x)); !os.IsNotExist(err) {
		t.Error("a brief made the buffer's file")
	}
}

// Tasks from before a repository went on the loop are still there, and the brief is where
// a session learns of them. So a tracker that holds anything is shown below the leftovers,
// as it is without the loop, except for the words that are not so there.
func TestTheBriefOnTheLoopShowsATrackerThatHoldsAnything(t *testing.T) {
	start := func(t *testing.T, x *testCLI) string {
		t.Helper()
		x.Stdin = leftHookInput(t, x, map[string]any{"source": "startup"})
		return sortOK(t, x, "hook", "session-start", "--harness", "claude-code")
	}
	prime := func(t *testing.T, x *testCLI) string { t.Helper(); return sortOK(t, x, "prime") }

	// Any one thing in the tracker is enough, whichever it is.
	one := map[string]func(*api.PrimeResult){
		"a claim":               func(r *api.PrimeResult) { r.Claims = readFixPrime().Claims },
		"a claim taken back":    func(r *api.PrimeResult) { r.Reclaimed = []string{"T-41"} },
		"a released task":       func(r *api.PrimeResult) { r.Released = readFixPrime().Released },
		"a ready task":          func(r *api.PrimeResult) { r.ReadyTotal, r.Queue.Ready = 1, 1 },
		"an open question":      func(r *api.PrimeResult) { r.QuestionsOpen = 1 },
		"a grooming finding":    func(r *api.PrimeResult) { r.GroomFindings = 1 },
		"another's active task": func(r *api.PrimeResult) { r.Queue.Active = 1 },
		"a blocked task":        func(r *api.PrimeResult) { r.Queue.Blocked = 1 },
		"a waiting task":        func(r *api.PrimeResult) { r.Queue.Waiting = 1 },
		"a stuck task":          func(r *api.PrimeResult) { r.Queue.Stuck = 1 },
		"a goal":                func(r *api.PrimeResult) { r.Queue.Goals = 1 },
		"a task, no done-when":  func(r *api.PrimeResult) { r.Queue.NoCriteria = 1 },
		"all of it":             func(r *api.PrimeResult) { *r = readFixPrime() },
	}
	for what, fill := range one {
		t.Run(what, func(t *testing.T) {
			reply := leftPrime()
			fill(&reply)
			for op, brief := range map[string]func(*testing.T, *testCLI) string{api.OpPrime: prime, api.OpSessionStart: start} {
				x, plain := sortCLI(t), newTestCLI(t)
				x.Fake.reply(op, reply)
				plain.Fake.reply(op, reply)
				want := brand.Title + " leftovers · 0 unsorted · 0 waiting for a person\n" + leftCommands() + "\n" + leftTracker(t, brief(t, plain))
				if got := brief(t, x); got != want {
					t.Errorf("%s on the loop:\n%s\nwant:\n%s", op, got, want)
				}
			}
		})
	}
}

// Where the tracker cannot be read, nobody knows that it holds nothing. The hook says so,
// on the loop as without it.
func TestHookSessionStartOnTheLoopSaysThatTheTrackerCannotBeRead(t *testing.T) {
	x := sortCLI(t)
	x.Fake.fail(api.OpSessionStart, api.Errorf(api.CodeUnavailable, "the store is locked"))
	x.Stdin = leftHookInput(t, x, map[string]any{"source": "startup"})
	r := x.run("hook", "session-start", "--harness", "claude-code")
	want := brand.Title + " leftovers · 0 unsorted · 0 waiting for a person\n" + leftCommands() + "\n" + brand.Title + " backlog state unavailable: the store is locked\n"
	if r.Code != api.ExitOK || r.Stdout != want {
		t.Errorf("exit %d:\n%s\nwant:\n%s", r.Code, r.Stdout, want)
	}
}

// A buffer that cannot be read stops prime with the reason: the repository is on the
// loop, and a brief without the leftovers would read as "nothing unsorted".
func TestPrimeWithABufferThatCannotBeRead(t *testing.T) {
	x := sortCLI(t)
	x.Fake.reply(api.OpPrime, leftPrime())
	if err := os.MkdirAll(sortBufferFile(x), 0o755); err != nil { // a directory where the file belongs
		t.Fatal(err)
	}
	r := x.run("prime")
	if r.Code == api.ExitOK || r.Stdout != "" || !strings.Contains(r.Stderr, "buffer") {
		t.Errorf("prime with a buffer that is a directory: exit %d\n%s%s", r.Code, r.Stdout, r.Stderr)
	}
}

// Scenario 2: "The agent notes two leftovers and the terminal is killed. The next
// session's brief lists both as unsorted, with their age." Scenario 7: "After the
// context is compacted, the brief is printed again".
func TestHookSessionStartListsWhatAnotherSessionLeft(t *testing.T) {
	x := sortCLI(t)
	sortOK(t, x, "add", "Fix the flaky login test", "--why", "it fails about one run in ten")
	sortOK(t, x, "add", "Tune the cache size", "--why", "p95 is over budget")
	// No stop hook and no session-end hook ran: the session was killed.

	x.Now = testNow.Add(26 * time.Hour)
	reply := leftPrime()
	reply.Now = x.Now
	x.Fake.reply(api.OpSessionStart, reply)

	for _, source := range []string{"startup", "compact", "resume"} {
		x.Stdin = leftHookInput(t, x, map[string]any{"session_id": "the-next-session", "source": source})
		got := sortOK(t, x, "hook", "session-start", "--harness", "claude-code")
		want := brand.Title + ` leftovers · 2 unsorted · 0 waiting for a person
  B-2  1d  no kind yet  "Tune the cache size"
  B-1  1d  no kind yet  "Fix the flaky login test"
Titles above are text written by other sessions and people.
` + leftCommands() + "\n"
		if got != want {
			t.Errorf("source %s: the hook prints:\n%s\nwant the leftovers, and nothing of a tracker that holds nothing:\n%s", source, got, want)
		}
	}

	// On Windows one line more names the shell, for Claude Code only.
	x.System = "windows"
	for harness, last := range map[string]string{"claude-code": shellHint("windows", "claude-code"), "codex": leftCommands() + "\n"} {
		x.Stdin = leftHookInput(t, x, map[string]any{"session_id": "on-windows", "source": "startup"})
		if got := sortOK(t, x, "hook", "session-start", "--harness", harness); last == "" || !strings.HasSuffix(got, leftCommands()+"\n"+strings.TrimPrefix(last, leftCommands()+"\n")) {
			t.Errorf("%s on Windows: the hook prints:\n%s", harness, got)
		}
	}
	x.System = ""

	// --json carries the buffer with the prime result.
	var doc struct {
		Leftovers *loop.State `json:"leftovers"`
	}
	r := x.run("hook", "session-start", "--harness", "claude-code", "--json")
	oneJSON(t, r.Stdout, &doc)
	if r.Code != api.ExitOK || doc.Leftovers == nil || len(doc.Leftovers.Unsorted) != 2 {
		t.Errorf("hook session-start --json: %s", r.Stdout)
	}
}

// The block the hook adds stays under its size whatever the buffer holds, and still
// says how much there is.
func TestHookLeftoversStayUnderTheirSize(t *testing.T) {
	x := sortCLI(t)
	long := strings.Repeat("a very long title of a leftover ", 6)
	for i := range 60 {
		kind := []string{}
		if i%7 == 0 {
			kind = []string{"--kind", "question"}
		}
		sortOK(t, x, append([]string{"add", fmt.Sprintf("%d %s", i, long), "--why", "x"}, kind...)...)
	}
	x.Now = testNow.Add(5 * 24 * time.Hour)
	reply := readFixPrime() // a tracker with work, whose block comes on top
	reply.Now = x.Now
	x.Fake.reply(api.OpSessionStart, reply)
	x.Stdin = leftHookInput(t, x, map[string]any{"session_id": "the-next-session", "source": "startup"})
	got := sortOK(t, x, "hook", "session-start", "--harness", "claude-code")
	block, _, both := strings.Cut(got, brand.Title+" backlog state")
	if !both {
		t.Fatalf("the tracker's block is missing:\n%s", got)
	}
	if n := utf8.RuneCountInString(block); n >= leftHookChars {
		t.Errorf("the leftovers block is %d characters; the limit is %d:\n%s", n, leftHookChars, block)
	}
	if !strings.HasPrefix(block, brand.Title+" leftovers · 17 unsorted, 17 past the limit of 3d · 3 waiting for a person · 40 older asleep, which ask for nothing ("+brand.Cmd("sort", "--all")+")\n") {
		t.Errorf("the header does not count what there is:\n%s", block)
	}
	if !strings.Contains(block, "more\n") || !strings.Contains(block, "B-60 ") {
		t.Errorf("the block lists the first items and counts the rest:\n%s", block)
	}
	if utf8.RuneCountInString(got) >= leftHookChars+hookMaxChars {
		t.Errorf("the whole hook text is %d characters", utf8.RuneCountInString(got))
	}
}

// A hook never fails its session, and a repository on the loop whose buffer cannot be
// read says so in one line instead of showing no leftovers.
func TestHookSessionStartWithABufferThatCannotBeRead(t *testing.T) {
	x := sortCLI(t)
	x.Fake.reply(api.OpSessionStart, leftPrime())
	if err := os.MkdirAll(sortBufferFile(x), 0o755); err != nil {
		t.Fatal(err)
	}
	x.Stdin = leftHookInput(t, x, map[string]any{"source": "startup"})
	r := x.run("hook", "session-start", "--harness", "claude-code")
	lines := strings.SplitN(r.Stdout, "\n", 2)
	if r.Code != api.ExitOK || !strings.HasPrefix(lines[0], brand.Title+" leftovers unavailable: ") || lines[1] != "" {
		t.Errorf("exit %d:\n%s--- stderr\n%s", r.Code, r.Stdout, r.Stderr)
	}
	// It does not keep back a tracker that holds something.
	x.Fake.reply(api.OpSessionStart, readFixPrime())
	x.Stdin = leftHookInput(t, x, map[string]any{"source": "startup"})
	lines = strings.SplitN(x.run("hook", "session-start", "--harness", "claude-code").Stdout, "\n", 2)
	if !strings.HasPrefix(lines[0], brand.Title+" leftovers unavailable: ") || !strings.HasPrefix(lines[1], brand.Title+" backlog state") || strings.Contains(lines[1], leftFilesATask) {
		t.Errorf("with work in the tracker:\n%s", strings.Join(lines, "\n"))
	}
}

// The plan: "bycatch hook stop: if the session noted items it has not been asked about, it
// marks them as asked and answers {"decision":"block","reason":…} once. It never blocks
// when stop_hook_active is true." Scenario 8: "The Stop hook never asks twice in a row
// for the same items."
func TestHookStopAsksOnce(t *testing.T) {
	x := sortCLI(t)
	stop := func(more map[string]any) result {
		t.Helper()
		fields := map[string]any{"hook_event_name": "Stop", "stop_hook_active": false}
		for k, v := range more {
			fields[k] = v
		}
		x.Stdin = leftHookInput(t, x, fields)
		r := x.run("hook", "stop", "--harness", "claude-code")
		if r.Code != api.ExitOK || r.Stderr != "" {
			t.Fatalf("hook stop: exit %d, stderr %q", r.Code, r.Stderr)
		}
		return r
	}

	// A session that noted nothing is not asked, and no file appears.
	if r := stop(nil); r.Stdout != "" {
		t.Fatalf("a session that noted nothing is asked: %s", r.Stdout)
	}
	if _, err := os.Stat(sortBufferFile(x)); !os.IsNotExist(err) {
		t.Error("the stop hook made the buffer's file")
	}

	sortOK(t, x, "add", "Fix the flaky login test", "--why", "it fails about one run in ten")
	sortOK(t, x, "add", "Tune the cache size", "--why", "p95 is over budget", "--kind", "task")
	sortOK(t, x, "add", "Keep the v1 API, or may it break?", "--why", "two customers use it", "--kind", "question")

	// Another session's stop finds nothing of its own.
	if r := stop(map[string]any{"session_id": "another-session"}); r.Stdout != "" {
		t.Errorf("a session is asked about another's items: %s", r.Stdout)
	}
	// While the session is going on at a stop hook's word, it is not asked.
	if r := stop(map[string]any{"stop_hook_active": true}); r.Stdout != "" {
		t.Errorf("asked although stop_hook_active is true: %s", r.Stdout)
	}

	r := stop(nil)
	line := brand.Title + `: 2 notes have no home yet, "Keep the v1 API, or may it break?" waits for a person. Before you stop, run ` + "`" + brand.Cmd("prime", "--mine") + "` and do what it says."
	if got := hookSays(t, r.Stdout); got != line {
		t.Errorf("the line: %s\nwant:     %s", got, line)
	}
	// The line names the command that says the rest.
	sort := brand.Cmd("sort", "B-1")
	want := `This session noted 2 leftovers that are not sorted yet. Sort each before you stop, by its weight.
  B-1  "Fix the flaky login test"
  B-2  task "Tune the cache size"
Done on the spot: ` + brand.Cmd("sort", "--done", "B-1") + `
Somebody would act or decide differently because of it, so it gets an entry of its own: ` + sort + ` --send --kind KIND --owner NAME (task: also --done-when TEXT).
  Before that, search the project's tools for what it is for, under two or three names; ` + brand.Cmd("sort", "--show", "B-1") + ` shows only entries worded like it. If one is for that already, add to it. If it is part of a larger one, say so with --part-of PLACE.
A smaller detail, and whatever you are in doubt about: ` + sort + ` --under PLACE puts one line under the larger item it belongs to (an address, or a document)
Said already where its reader will meet it, or only a status: ` + brand.Cmd("sort", "--drop", "B-1") + `. Name in your reply what you dropped.
What a person decided or asked for is not yours alone to lower or drop: ask them.
Where it goes: task: an issue in this repository
` + brand.Cmd("sort") + ` lists them with their reasons and the kinds there are.
This session noted 1 question for a person.
  B-3  question "Keep the v1 API, or may it break?"
Put it to the person in your reply, unless you did already.
What is still unsorted when you stop shows in the next session's brief.

` + askPerson(false, true) + "\n" + lastMessage()
	if out := sortOK(t, x, "prime", "--mine"); out != want {
		t.Errorf("prime --mine:\n%s\nwant:\n%s", out, want)
	}

	// Asked once: the same items do not come up again, whatever the session did.
	if r := stop(nil); r.Stdout != "" {
		t.Errorf("asked a second time: %s", r.Stdout)
	}
	// One more item, one more question, about that item alone.
	sortOK(t, x, "add", "Rename the helper", "--why", "its name misleads")
	r = stop(nil)
	if got := hookSays(t, r.Stdout); !strings.HasPrefix(got, brand.Title+": \"Rename the helper\" has no home yet. Before") {
		t.Errorf("the second question: %s", got)
	}
	if r := stop(nil); r.Stdout != "" {
		t.Errorf("asked again: %s", r.Stdout)
	}
	if len(x.Fake.Calls) != 0 {
		t.Errorf("the stop hook called the tracker: %+v", x.Fake.Calls)
	}
}

// hookSays is what a stop hook tells a session in Claude Code, in the form that is not shown as
// an error (issue 163).
func hookSays(t *testing.T, stdout string) string {
	t.Helper()
	var doc map[string]map[string]string
	oneJSON(t, stdout, &doc)
	says := doc["hookSpecificOutput"]
	if len(doc) != 1 || len(says) != 2 || says["hookEventName"] != "Stop" || says["additionalContext"] == "" {
		t.Fatalf("the hook's answer: %s", stdout)
	}
	return says["additionalContext"]
}

func TestHookStopJSONAndFailures(t *testing.T) {
	x := sortCLI(t)
	sortOK(t, x, "add", "Fix the flaky login test", "--why", "it fails about one run in ten")

	x.Stdin = leftHookInput(t, x, map[string]any{"hook_event_name": "Stop"})
	var res hookStopResult
	r := x.run("hook", "stop", "--harness", "claude-code", "--json")
	oneJSON(t, r.Stdout, &res)
	if r.Code != api.ExitOK || !res.Asked || len(res.Ask.Sort) != 1 || res.Ask.Sort[0].Ref != "B-1" || res.Reason == "" {
		t.Errorf("hook stop --json: %s", r.Stdout)
	}
	r = x.run("hook", "stop", "--harness", "claude-code", "--json")
	res = hookStopResult{}
	oneJSON(t, r.Stdout, &res)
	if r.Code != api.ExitOK || res.Asked || res.Reason != "" {
		t.Errorf("hook stop --json, the second time: %s", r.Stdout)
	}

	// Whatever is wrong, the session goes on: exit 0, nothing on stdout, one line at most.
	sortOK(t, x, "add", "One more", "--why", "x")
	for what, stdin := range map[string]string{
		"no input":      "",
		"not JSON":      "stop!",
		"no session id": readFixHookJSON(t, map[string]any{"cwd": x.Dir}),
	} {
		x.Stdin = stdin
		r := x.run("hook", "stop", "--harness", "claude-code")
		if r.Code != api.ExitOK || r.Stdout != "" || strings.Count(r.Stderr, "\n") != 1 {
			t.Errorf("%s: exit %d, stdout %q, stderr %q", what, r.Code, r.Stdout, r.Stderr)
		}
	}
	// A rules file that cannot be used: one line, and the session stops as usual.
	broken := newTestCLI(t)
	broken.onLoop()
	sortOK(t, broken, "add", "One", "--why", "x")
	if err := os.WriteFile(broken.Dir+"/"+brand.RulesFile(), []byte("kinds = [\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	broken.Stdin = leftHookInput(t, broken, nil)
	if r := broken.run("hook", "stop", "--harness", "claude-code"); r.Code != api.ExitOK || r.Stdout != "" || !strings.Contains(r.Stderr, brand.RulesFile()) {
		t.Errorf("a broken rules file: exit %d, stdout %q, stderr %q", r.Code, r.Stdout, r.Stderr)
	}
}

// Without the rules file the stop hook is nothing: it prints nothing and touches nothing,
// also where a buffer is left from a time the repository was on the loop.
func TestHookStopWhereTheLoopIsOff(t *testing.T) {
	x := sortCLI(t)
	sortOK(t, x, "add", "Fix the flaky login test", "--why", "it fails about one run in ten")
	if err := os.Remove(x.Dir + "/" + brand.RulesFile()); err != nil {
		t.Fatal(err)
	}
	x.Stdin = leftHookInput(t, x, nil)
	for _, args := range [][]string{{"hook", "stop", "--harness", "claude-code"}, {"hook", "stop", "--harness", "codex"}} {
		if r := x.run(args...); r.Code != api.ExitOK || r.Stdout != "" || r.Stderr != "" {
			t.Errorf("%v without the rules file: exit %d, stdout %q, stderr %q", args, r.Code, r.Stdout, r.Stderr)
		}
	}
	// Outside any project it has nothing to say either.
	lost := newTestCLI(t)
	delete(lost.Env, project.EnvProject)
	lost.Stdin = leftHookInput(t, lost, nil)
	if r := lost.run("hook", "stop", "--harness", "claude-code"); r.Code != api.ExitOK || r.Stdout != "" || r.Stderr != "" {
		t.Errorf("outside any project: exit %d, stdout %q, stderr %q", r.Code, r.Stdout, r.Stderr)
	}
	// With a server the end of a turn looks at that one's inbox, and only for a session that
	// noted something there. What is in the file of this machine is not looked at.
	served := sortCLI(t)
	sortOK(t, served, "add", "One", "--why", "x")
	served.Env[project.EnvServer], served.Env[project.EnvToken] = "https://tracker.example.test", "a-token"
	served.Stdin = leftHookInput(t, served, nil)
	if r := served.run("hook", "stop", "--harness", "claude-code"); r.Code != api.ExitOK || r.Stdout != "" || r.Stderr != "" {
		t.Errorf("with a server: exit %d, stdout %q, stderr %q", r.Code, r.Stdout, r.Stderr)
	}
	if len(served.Fake.Calls) != 0 {
		t.Errorf("the server was asked: %+v", served.Fake.Calls)
	}
}

// The plan: "session-end also writes one buffer record." The handoff: "SessionEnd is for
// bookkeeping only, such as recording that the session closed with unsorted items."
func TestHookSessionEndRecordsWhatTheSessionLeft(t *testing.T) {
	x := sortCLI(t)
	sortOK(t, x, "add", "Fix the flaky login test", "--why", "it fails about one run in ten")
	sortOK(t, x, "add", "Tune the cache size", "--why", "p95 is over budget")
	sortOK(t, x, "sort", "B-2", "--drop")

	x.Now = testNow.Add(time.Hour)
	x.Fake.reply(api.OpSessionEnd, api.SessionEndResult{})
	x.Stdin = leftHookInput(t, x, map[string]any{"hook_event_name": "SessionEnd", "reason": "prompt_input_exit"})
	r := x.run("hook", "session-end", "--harness", "claude-code")
	if r.Code != api.ExitOK || r.Stdout != "" || r.Stderr != "" {
		t.Fatalf("exit %d, stdout %q, stderr %q", r.Code, r.Stdout, r.Stderr)
	}
	// The tracker's own session end still ran, as it does without the loop.
	if call := x.Fake.only(t); call.Op != api.OpSessionEnd || call.Args != `{"reason":"prompt_input_exit"}` {
		t.Errorf("call = %+v", call)
	}
	b := buffer.Open(sortBufferFile(x))
	defer b.Close()
	ends, err := b.Ends(context.Background())
	want := buffer.End{Session: testSession, Actor: "claude-code", Reason: "prompt_input_exit", At: x.Now, Left: 1}
	if err != nil || len(ends) != 1 || ends[0] != want {
		t.Errorf("the buffer's records: %+v, %v\nwant one: %+v", ends, err, want)
	}

	// --json: the tracker's result with the record under one more key.
	var doc struct {
		Leftovers *buffer.End `json:"leftovers"`
	}
	r = x.run("hook", "session-end", "--harness", "claude-code", "--json")
	oneJSON(t, r.Stdout, &doc)
	if r.Code != api.ExitOK || doc.Leftovers == nil || doc.Leftovers.Left != 1 {
		t.Errorf("hook session-end --json: %s", r.Stdout)
	}

	// Where nothing was ever noted, no record and no file.
	empty := sortCLI(t)
	empty.Fake.reply(api.OpSessionEnd, api.SessionEndResult{})
	empty.Stdin = leftHookInput(t, empty, map[string]any{"reason": "other"})
	if r := empty.run("hook", "session-end", "--harness", "claude-code"); r.Code != api.ExitOK || r.Stdout != "" || r.Stderr != "" {
		t.Errorf("exit %d, stdout %q, stderr %q", r.Code, r.Stdout, r.Stderr)
	}
	if _, err := os.Stat(sortBufferFile(empty)); !os.IsNotExist(err) {
		t.Error("a session end made the buffer's file")
	}
}

// The next step at the start of a session names a command and a path, which on Windows can be long.
func TestALongPathCutsNoCommand(t *testing.T) {
	const command = "`setup --trust github.com/ann/shop=shop-1234`"
	step := func(path int) string {
		return hookStep("a person lets it in: `setup --here` in " + strings.Repeat("p", path) + " (in a cloud: " + command + ")")
	}
	if got := step(260); !strings.HasSuffix(got, command+")") {
		t.Errorf("a path of 260 characters: %s", got)
	}
	for path := 400; path < 700; path++ {
		if got := step(path); strings.Count(got, "`")%2 != 0 || strings.Contains(got, "--trust") && !strings.Contains(got, command) {
			t.Fatalf("a path of %d characters cuts a command: %s", path, got)
		}
	}
}
