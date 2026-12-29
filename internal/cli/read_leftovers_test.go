package cli

import (
	"context"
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
	"github.com/ostrenkiy/bycatch/internal/rules"
)

// leftHookInput is a hook's JSON for the test's own session and directory.
func leftHookInput(t *testing.T, x *testCLI, more map[string]any) string {
	t.Helper()
	fields := map[string]any{"session_id": testSession, "cwd": x.Dir}
	for k, v := range more {
		fields[k] = v
	}
	return readFixHookJSON(t, fields)
}

// The brief lists the unsorted leftovers with their age, the newest first.
func TestPrimeOpensWithTheLeftovers(t *testing.T) {
	x := sortCLI(t)
	sortOK(t, x, "add", "Fix the flaky login test", "--why", "it fails about one run in ten")
	sortOK(t, x, "add", "Keep the v1 API, or may it break?", "--why", "two customers use it", "--kind", "question")
	x.Now = testNow.Add(2 * time.Hour)
	sortOK(t, x, "add", "Tune the cache size", "--why", "p95 is over budget", "--kind", "task")

	want := brand.Title + ` leftovers · 2 unsorted · 1 waiting for a person
  B-3  <1m  task         "Tune the cache size"
  B-1  2h   no kind yet  "Fix the flaky login test"
waiting for a person
  B-2  2h  question  "Keep the v1 API, or may it break?"
` + leftAuthorship + " " + leftFollow + "\n" + leftOnce + leftToYou + "\n" + leftNotice + "\n" + brand.Cmd("add", "TITLE", "--why", "TEXT") + ` notes a leftover · ` + brand.Cmd("sort") + ` lists them with their reasons · ` + brand.Cmd("sort", "--done", "ID") + `, --drop or --send --owner NAME sorts one
` + leftTidy() + "\n"
	got := sortOK(t, x, "prime")
	if got != want {
		t.Errorf("prime:\n%s\nwant:\n%s", got, want)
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

	// --json: what the inbox holds, under one key.
	var doc startResult
	r := x.run("prime", "--json")
	oneJSON(t, r.Stdout, &doc)
	if r.Code != api.ExitOK || doc.Leftovers == nil || len(doc.Leftovers.Unsorted) != 2 || doc.Leftovers.Stale != 1 {
		t.Errorf("prime --json: %s", r.Stdout)
	}
}

// Scenario 1 ends: "The buffer is empty and the next brief shows nothing unsorted."
func TestPrimeWithAnEmptyBuffer(t *testing.T) {
	x := sortCLI(t)
	got := sortOK(t, x, "prime")
	// Two lines and no more: no title is listed, so nothing is said about titles.
	if got != brand.Title+" leftovers · 0 unsorted · 0 waiting for a person\n"+leftNotice+"\n"+leftCommands()+"\n"+leftTidy()+"\n" {
		t.Errorf("the brief of an empty buffer:\n%s", got)
	}
	if _, err := os.Stat(sortBufferFile(x)); !os.IsNotExist(err) {
		t.Error("a brief made the buffer's file")
	}
}

// A buffer that cannot be read stops prime with the reason: the repository is on the
// loop, and a brief without the leftovers would read as "nothing unsorted".
func TestPrimeWithABufferThatCannotBeRead(t *testing.T) {
	x := sortCLI(t)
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

	for _, source := range []string{"startup", "compact", "resume"} {
		x.Stdin = leftHookInput(t, x, map[string]any{"session_id": "the-next-session", "source": source})
		got := sortOK(t, x, "hook", "session-start", "--harness", "claude-code")
		want := brand.Title + ` leftovers · 2 unsorted · 0 waiting for a person
  B-2  1d  no kind yet  "Tune the cache size"
  B-1  1d  no kind yet  "Fix the flaky login test"
` + leftAuthorship + " " + leftFollow + "\n" + leftNotice + "\n" + leftCommands() + "\n" + leftTidy() + "\n" + leftNear + "\n" + leftAnswer + "\n"
		if got != want {
			t.Errorf("source %s: the hook prints:\n%s\nwant:\n%s", source, got, want)
		}
	}

	// On Windows one line more names the shell, for Claude Code only.
	x.System = "windows"
	for harness, last := range map[string]string{"claude-code": leftAnswer + "\n" + shellHint("windows", "claude-code"), "codex": leftLook + "\n"} {
		x.Stdin = leftHookInput(t, x, map[string]any{"session_id": "on-windows", "source": "startup"})
		if got := sortOK(t, x, "hook", "session-start", "--harness", harness); !strings.HasSuffix(got, last) {
			t.Errorf("%s on Windows: the hook prints:\n%s", harness, got)
		}
	}
	x.System = ""

	// --json carries what the buffer holds.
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
	x.Stdin = leftHookInput(t, x, map[string]any{"session_id": "the-next-session", "source": "startup"})
	got := sortOK(t, x, "hook", "session-start", "--harness", "claude-code")
	if n := utf8.RuneCountInString(strings.TrimSuffix(got, leftNear+"\n"+leftAnswer+"\n")); n >= leftHookChars {
		t.Errorf("the leftovers block is %d characters; the limit is %d:\n%s", n, leftHookChars, got)
	}
	if !strings.HasPrefix(got, brand.Title+" leftovers · 17 unsorted, 17 past the limit of 3d · 3 waiting for a person · 40 older asleep, not listed here ("+brand.Cmd("sort", "--all")+")\n") {
		t.Errorf("the header does not count what there is:\n%s", got)
	}
	if !strings.Contains(got, "more\n") || !strings.Contains(got, "B-60 ") {
		t.Errorf("the block lists the first items and counts the rest:\n%s", got)
	}
}

// A hook never fails its session, and a repository on the loop whose buffer cannot be
// read says so in one line instead of showing no leftovers.
func TestHookSessionStartWithABufferThatCannotBeRead(t *testing.T) {
	x := sortCLI(t)
	if err := os.MkdirAll(sortBufferFile(x), 0o755); err != nil {
		t.Fatal(err)
	}
	x.Stdin = leftHookInput(t, x, map[string]any{"source": "startup"})
	r := x.run("hook", "session-start", "--harness", "claude-code")
	lines := strings.SplitN(r.Stdout, "\n", 2)
	if r.Code != api.ExitOK || !strings.HasPrefix(lines[0], brand.Title+" leftovers unavailable: ") || lines[1] != "" {
		t.Errorf("exit %d:\n%s--- stderr\n%s", r.Code, r.Stdout, r.Stderr)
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
Its work is finished, and not only noted: ` + brand.Cmd("sort", "--done", "B-1") + `
The person asked for it or decided it, or somebody who uses the project is hit, so it gets an entry of its own: ` + sort + ` --send --kind KIND --owner NAME (task: also --done-when TEXT).
  Before that, search the project's tools for what it is for, under two or three names; ` + brand.Cmd("sort", "--show", "B-1") + ` shows only entries worded like it. If one is for that already, add to it. If it is part of a larger one, say so with --part-of PLACE.
  A find of an agent goes there only while fewer than 6 of them are open. Otherwise it waits for their yes: ` + brand.Cmd("sort", "--ask", "B-1", "--kind", "KIND", "--owner", "NAME") + `
A detail that changes how a larger item is done: ` + sort + ` --under PLACE puts one line under that item (an address, or a document)
Anything else, and whatever you are in doubt about: ` + brand.Cmd("sort", "--drop", "B-1") + `. The line below your answer names what you dropped, and each find of yours that went onto the list.
What a person asked you to note is not done by noting it. What they decided or asked for is not yours alone to lower or drop: ask them. A task in the list that they have decided against you close, and ask nothing about it.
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
		t.Errorf("the stop hook asked a server: %+v", x.Fake.Calls)
	}
}

// hookSays is what a stop hook tells a session in Claude Code, in either of its two forms.
// TestHookStopFormOfTheAnswer says when it takes which.
func hookSays(t *testing.T, stdout string) string {
	t.Helper()
	var doc struct {
		Decision, Reason string
		Output           struct {
			Event   string `json:"hookEventName"`
			Context string `json:"additionalContext"`
		} `json:"hookSpecificOutput"`
	}
	oneJSON(t, stdout, &doc)
	switch {
	case doc.Decision == "block" && doc.Reason != "" && doc.Output.Event+doc.Output.Context == "":
		return doc.Reason
	case doc.Decision+doc.Reason == "" && doc.Output.Event == "Stop" && doc.Output.Context != "":
		return doc.Output.Context
	}
	t.Fatalf("the hook's answer: %s", stdout)
	return ""
}

// After a reply the question goes out as a word from the hook, which is not shown as an error (issue
// 163). After a turn that ended without one, Claude Code would lose that, and it goes out as a "block",
// which the session reads at the start of its next turn (issue 292).
func TestHookStopFormOfTheAnswer(t *testing.T) {
	for _, tc := range []struct {
		name, harness string
		reply         any
		block         bool
	}{
		{"Claude Code, after a reply", "claude-code", "The test is fixed.", false},
		{"Claude Code, no reply", "claude-code", nil, true},
		{"Claude Code, an empty reply", "claude-code", "", true},
		{"Codex, after a reply", "codex", "The test is fixed.", true},
		{"Codex, no reply", "codex", nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			x := sortCLI(t)
			sortOK(t, x, "add", "Fix the flaky login test", "--why", "it fails about one run in ten")
			in := map[string]any{"hook_event_name": "Stop"}
			if tc.reply != nil {
				in["last_assistant_message"] = tc.reply
			}
			x.Stdin = leftHookInput(t, x, in)
			r := x.run("hook", "stop", "--harness", tc.harness)
			if got := hookSays(t, r.Stdout); !strings.Contains(got, "Fix the flaky login test") {
				t.Errorf("the question: %s", got)
			}
			if block := strings.Contains(r.Stdout, `"decision"`); block != tc.block {
				t.Errorf("as a block: %v, want %v: %s", block, tc.block, r.Stdout)
			}
		})
	}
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
	x.Stdin = leftHookInput(t, x, map[string]any{"hook_event_name": "SessionEnd", "reason": "prompt_input_exit"})
	r := x.run("hook", "session-end", "--harness", "claude-code")
	if r.Code != api.ExitOK || r.Stdout != "" || r.Stderr != "" {
		t.Fatalf("exit %d, stdout %q, stderr %q", r.Code, r.Stdout, r.Stderr)
	}
	b := buffer.Open(sortBufferFile(x))
	defer b.Close()
	ends, err := b.Ends(context.Background())
	want := buffer.End{Session: testSession, Actor: "claude-code", Reason: "prompt_input_exit", At: x.Now, Left: 1}
	if err != nil || len(ends) != 1 || ends[0] != want {
		t.Errorf("the buffer's records: %+v, %v\nwant one: %+v", ends, err, want)
	}

	// --json: the record that was written.
	var doc startResult
	r = x.run("hook", "session-end", "--harness", "claude-code", "--json")
	oneJSON(t, r.Stdout, &doc)
	if r.Code != api.ExitOK || doc.End == nil || doc.End.Left != 1 {
		t.Errorf("hook session-end --json: %s", r.Stdout)
	}

	// Where nothing was ever noted, no record and no file.
	empty := sortCLI(t)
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

// Whoever changes one of the texts that say what is worth a note changes the others too: asked for
// more in one place and for less in another, an agent notes more.
func TestTextsAskForTheSameNotes(t *testing.T) {
	for name, text := range map[string]string{"the brief": leftNotice, "the reminder": remindText, "the look back": toldText(&rules.Rules{})} {
		if !strings.Contains(text, "hits somebody who uses the project") && !strings.Contains(text, "somebody who uses the project is hit") {
			t.Errorf("%s does not say that a find has to hit a user:\n%s", name, text)
		}
		if strings.Contains(text, "worth doing") {
			t.Errorf("%s asks for whatever is worth doing", name)
		}
	}
	// Told to close only what is finished, an agent asks about what the person has decided already.
	for _, part := range []string{"list short", "Close a task", "decided against it", "At most 6", "not committed to Git"} {
		if !strings.Contains(leftNotice, part) {
			t.Errorf("the brief does not say %q", part)
		}
	}
	if !strings.Contains(toldText(&rules.Rules{}), "decided against you close") {
		t.Error("the look back asks about a task that the person has decided against")
	}
}
