package scenario

// The loop, through the built binary: a repository with the rules file, sessions that
// note and sort, the hooks fed with the JSON a harness sends.
//
// docs/slice-one-plan.md says what the loop is. These tests are the first of it at this
// level: that `sort` keeps the conventions of the command line, that the pieces are
// wired together in the binary as they are in the unit tests (the real buffer file, the
// real Markdown home, the hooks), and that two worktrees share one buffer. The whole
// list of the handoff's scenarios, the one with GitHub Issues included, is the next
// step of the plan.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ostrenkiy/tq/internal/api"
	"github.com/ostrenkiy/tq/internal/brand"
	"github.com/ostrenkiy/tq/internal/buffer"
	"github.com/ostrenkiy/tq/internal/loop"
	"github.com/ostrenkiy/tq/internal/rules"
	"github.com/ostrenkiy/tq/internal/tqtest"
)

// loopOn puts an actor's directory on the loop: it writes the rules file there, as a
// checkout of a repository that has committed it holds it. more is appended to the
// preset.
func loopOn(t *testing.T, a *tqtest.Actor, more string) {
	t.Helper()
	if err := os.WriteFile(rules.Path(a.Dir), []byte(rules.Preset()+more), 0o644); err != nil {
		t.Fatal(err)
	}
}

// loopNote notes a leftover and returns its id.
func loopNote(t *testing.T, a *tqtest.Actor, title string, more ...string) string {
	t.Helper()
	var e loop.Entry
	a.JSON(&e, append([]string{"add", title, "--why", "it came up while fixing the login test"}, more...)...).OK()
	if e.Ref == "" {
		t.Fatalf("add %q noted nothing: %+v", title, e)
	}
	return e.Ref
}

// loopState reads the buffer as `sort --json` prints it.
func loopState(t *testing.T, a *tqtest.Actor) loop.State {
	t.Helper()
	var s loop.State
	a.JSON(&s, "sort").OK()
	return s
}

func loopHook(a *tqtest.Actor, session string, fields map[string]any) string {
	all := map[string]any{"session_id": session, "cwd": a.Dir, "transcript_path": "/tmp/session.jsonl"}
	for k, v := range fields {
		all[k] = v
	}
	b, _ := json.Marshal(all)
	return string(b)
}

// TestLoopSortFollowsTheConventions is the row of `sort` in the table of
// TestConvEveryCommandHasJSON: a run that succeeds prints exactly one JSON document, the
// typed result; a run that fails prints the error in both forms, with hints that name
// real commands and flags. The buffer is local, so the row is local; through a server
// the command says that there is no buffer, which is a failure like any other.
func TestLoopSortFollowsTheConventions(t *testing.T) {
	w := tqtest.NewWorld(t, tqtest.Local)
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
		{convBy(a, "sort", id, "--send", "--kind", "rule", "--owner", "ana"), api.CodeUsage, "a rule has no adapter yet"},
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

	// Where the repository is not on the loop, and where a server is used, `sort` says
	// that there is nothing to sort and how to get there.
	off := w.Actor("codex", "agent", "sess-b")
	e := convFails(t, convBy(off, "sort"), api.CodeNotFound)
	if !strings.Contains(e.Message, "not on the loop") {
		t.Errorf("sort without the rules file: %s", e.Message)
	}
	convCheckHints(t, convBy(off, "sort"), e)

	served := tqtest.NewWorld(t, tqtest.Served)
	sa := served.Actor("claude-code", "agent", "sess-a")
	loopOn(t, sa, "")
	e = convFails(t, convBy(sa, "sort"), api.CodeNotFound)
	if !strings.Contains(e.Message, "everything goes to the server") {
		t.Errorf("sort with a server: %s", e.Message)
	}
	convCheckHints(t, convBy(sa, "sort"), e)
	// And with a server `add` files a task there, as it does without the rules file.
	var filed api.AddResult
	sa.JSON(&filed, "add", "Fix the flaky login test", "--done-when", "50 runs pass").OK()
	if filed.Created == nil || !strings.HasPrefix(filed.Created.ID, "T-") {
		t.Errorf("add with a server and the rules file: %+v", filed)
	}
}

// TestLoopThroughTheBinary walks one session and the next through the loop with the
// real parts: the buffer's file beside the store, the Markdown home writing into the
// working tree, and the three hooks fed with a harness's JSON.
func TestLoopThroughTheBinary(t *testing.T) {
	w := tqtest.NewWorld(t, tqtest.Local)
	a := w.Actor("claude-code", "agent", "sess-a")
	loopOn(t, a, "")

	// Without anything noted there is no buffer file, whatever reads.
	a.Run("sort").OK()
	a.Run("prime").OK()
	a.RunStdin(loopHook(a, "sess-a", nil), "hook", "stop", "--harness", "claude-code").OK()
	bufferFile := filepath.Join(w.StoreDir(), buffer.FileName)
	if _, err := os.Stat(bufferFile); !os.IsNotExist(err) {
		t.Errorf("reading made the buffer's file (%v)", err)
	}

	decision := loopNote(t, a, "Keep the v1 importer until March", "--kind", "decision")
	fact := loopNote(t, a, "The token is cached at start-up")
	rule := loopNote(t, a, "Run the linter before a commit")
	question := loopNote(t, a, "Keep the v1 API, or may it break?", "--kind", "question")
	if _, err := os.Stat(bufferFile); err != nil {
		t.Fatalf("the buffer is not beside the store: %v", err)
	}
	// The tracker's store got no task from any of it.
	var queue api.ReadyResult
	a.JSON(&queue, "ready").OK()
	if queue.Queue.Ready+queue.Queue.NoCriteria != 0 {
		t.Errorf("notes on the loop filed tasks: %+v", queue.Queue)
	}

	// The end of the turn: the stop hook asks once, in the form a harness reads.
	stop := loopHook(a, "sess-a", map[string]any{"hook_event_name": "Stop", "stop_hook_active": false})
	r := a.RunStdin(stop, "hook", "stop", "--harness", "claude-code").OK()
	var ask map[string]string
	if err := json.Unmarshal([]byte(r.Stdout), &ask); err != nil || ask["decision"] != "block" || len(ask) != 2 {
		t.Fatalf("the stop hook's answer: %v\n%s", err, convDump(r))
	}
	for _, id := range []string{decision, fact, rule, question} {
		if !strings.Contains(ask["reason"], id+" ") {
			t.Errorf("the question does not name %s:\n%s", id, ask["reason"])
		}
	}
	if again := a.RunStdin(stop, "hook", "stop", "--harness", "claude-code").OK(); again.Stdout != "" || again.Stderr != "" {
		t.Errorf("the stop hook asks a second time:\n%s", convDump(again))
	}

	// Scenario 5: a decision goes to the decisions file with its owner, reason and date.
	var res loop.Result
	a.JSON(&res, "sort", decision, "--send", "--owner", "ana").OK()
	// The day is the one where the session runs: the binary and this test are on the
	// same machine.
	day := w.Now().In(time.Local).Format(time.DateOnly)
	wantFile := "# Decisions\n\n- **" + day + " · Keep the v1 importer until March**\n  it came up while fixing the login test\n  Owner: ana\n"
	if got, err := os.ReadFile(filepath.Join(a.Dir, "docs", "decisions.md")); err != nil || string(got) != wantFile {
		t.Errorf("the decisions file (%v):\n%s\nwant:\n%s", err, got, wantFile)
	}
	if res.Item.Pointer != "docs/decisions.md:3" || res.Item.Outcome != buffer.Sent {
		t.Errorf("the buffer keeps %+v of the decision", res.Item)
	}

	// "A fact sent without a target doc is refused", and stays; with a doc it goes there.
	a.Run("sort", fact, "--send", "--kind", "fact", "--owner", "ana").Exit(api.ExitConflict)
	if err := os.WriteFile(filepath.Join(a.Dir, "AUTH.md"), []byte("# Auth\r\n\r\n## Tokens\r\n\r\nIssued by the gateway.\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.JSON(&res, "sort", fact, "--send", "--to", "AUTH.md#Tokens").OK()
	wantDoc := "# Auth\r\n\r\n## Tokens\r\n\r\nIssued by the gateway.\r\n\r\n- **" + day + " · The token is cached at start-up**\r\n  it came up while fixing the login test\r\n  Owner: ana\r\n"
	if got, _ := os.ReadFile(filepath.Join(a.Dir, "AUTH.md")); string(got) != wantDoc {
		t.Errorf("the doc after the fact was added:\n%q\nwant\n%q", got, wantDoc)
	}

	// Scenario 9: a rule has no adapter; the agent places it and records where.
	a.Run("sort", rule, "--send", "--kind", "rule", "--owner", "ana").Exit(api.ExitUsage)
	agents := filepath.Join(a.Dir, "AGENTS.md")
	if err := os.WriteFile(agents, []byte("# Agents\n\n- Run the linter before a commit.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.JSON(&res, "sort", rule, "--placed", "AGENTS.md", "--owner", "ana").OK()
	if got, _ := os.ReadFile(agents); string(got) != "# Agents\n\n- Run the linter before a commit.\n" || res.Item.Pointer != "AGENTS.md" {
		t.Errorf("--placed wrote the file, or kept the pointer %q", res.Item.Pointer)
	}

	// What is left: the question, which waits for a person and is not unsorted.
	if s := loopState(t, a); len(s.Unsorted) != 0 || len(s.Waiting) != 1 || s.Waiting[0].Ref != question {
		t.Errorf("after sorting three of four: %+v", s)
	}

	// The session ends; one record says what it left.
	a.RunStdin(loopHook(a, "sess-a", map[string]any{"reason": "prompt_input_exit"}), "hook", "session-end", "--harness", "claude-code").OK()

	// The next session, four days later, in another worktree of the same repository:
	// its brief opens with the question that still waits, and does not flag it as late.
	w.Advance(4 * 24 * time.Hour)
	b := w.Actor("claude-code", "agent", "sess-b")
	loopOn(t, b, "")
	start := b.RunStdin(loopHook(b, "sess-b", map[string]any{"source": "startup"}), "hook", "session-start", "--harness", "claude-code").OK()
	lines := strings.Split(start.Stdout, "\n")
	if lines[0] != brand.Name+" leftovers · 0 unsorted · 1 waiting for a person" || lines[1] != "waiting for a person" ||
		!strings.HasPrefix(lines[2], "  "+question+"  4d  question  ") || strings.Contains(start.Stdout, "past the limit") {
		t.Errorf("the next session's brief:\n%s", start.Stdout)
	}
	if !strings.Contains(start.Stdout, brand.Name+" backlog state") {
		t.Errorf("the brief lacks the tracker's block:\n%s", start.Stdout)
	}

	// A person answers; the item is a leftover again, and past the limit by its age.
	ana := w.Actor("ana", "person", "ana-terminal")
	loopOn(t, ana, "")
	ana.Run("sort", question, "--answer", "Keep v1 until March").OK()
	prime := b.Run("prime").OK().Stdout
	if !strings.HasPrefix(prime, brand.Name+" leftovers · 1 unsorted, 1 past the limit of 3d · 0 waiting for a person\n  "+question+"  4d  no kind yet  ") {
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

// Scenario 3 of the handoff: "Two sessions in two worktrees of one repository add items
// at the same moment. No item is lost, and each session can see both." Each `add` is a
// process of its own; the first of them find no buffer file.
func TestLoopParallelWorktrees(t *testing.T) {
	w := tqtest.NewWorld(t, tqtest.Local)
	sessions := []*tqtest.Actor{
		w.Actor("claude-code", "agent", "sess-a"),
		w.Actor("claude-code", "agent", "sess-b"),
	}
	for _, a := range sessions {
		loopOn(t, a, "")
	}
	const each = 20
	var wg sync.WaitGroup
	ids := make(chan string, len(sessions)*each)
	errs := make(chan string, len(sessions)*each)
	for n, a := range sessions {
		for i := range each {
			wg.Add(1)
			go func() {
				defer wg.Done()
				r := a.Run("add", fmt.Sprintf("session %d, item %d", n, i), "--why", "noted at the same moment", "--json")
				var e loop.Entry
				if r.Code != api.ExitOK || r.Decode(&e) != nil || e.Ref == "" {
					errs <- convDump(r)
					return
				}
				ids <- e.Ref
			}()
		}
	}
	wg.Wait()
	close(ids)
	close(errs)
	for e := range errs {
		t.Errorf("an add failed:\n%s", e)
	}
	seen := map[string]bool{}
	for id := range ids {
		if seen[id] {
			t.Errorf("the id %s was given out twice", id)
		}
		seen[id] = true
	}
	if len(seen) != len(sessions)*each {
		t.Fatalf("%d adds returned %d ids", len(sessions)*each, len(seen))
	}
	// Each session sees its own items and the other's.
	for n, a := range sessions {
		s := loopState(t, a)
		if len(s.Unsorted) != len(sessions)*each {
			t.Errorf("session %d sees %d items, want %d", n, len(s.Unsorted), len(sessions)*each)
		}
		per := map[string]int{}
		for _, e := range s.Unsorted {
			per[e.Session]++
			if !seen[e.Ref] {
				t.Errorf("session %d sees %s, which no add returned", n, e.Ref)
			}
		}
		if per["sess-a"] != each || per["sess-b"] != each {
			t.Errorf("session %d sees %v", n, per)
		}
	}
	// One buffer and one store, in the one directory of the project.
	stores := concStores(t, w)
	slices.Sort(stores)
	want := []string{filepath.Join(w.StoreDir(), buffer.FileName)}
	if len(stores) != 1 || stores[0] != want[0] {
		t.Errorf("database files under the data directory: %v, want the buffer alone: %v", stores, want)
	}
}
