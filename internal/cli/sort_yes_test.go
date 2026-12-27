package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/loop"
	"github.com/ostrenkiy/bycatch/internal/project"
	"github.com/ostrenkiy/bycatch/internal/rules"
	"github.com/ostrenkiy/bycatch/internal/rules/rulestest"
)

// askCLI is a repository on the loop that asks a person first about tasks.
func askCLI(t *testing.T) *testCLI {
	t.Helper()
	x := sortCLI(t)
	data, err := os.ReadFile(rules.Path(x.Dir))
	if err != nil {
		t.Fatal(err)
	}
	text, err := rules.SetAskFirst(string(data), "f", []string{"task"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rules.Path(x.Dir), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return x
}

func contains(t *testing.T, what, text string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(text, want) {
			t.Errorf("%s does not say %q:\n%s", what, want, text)
		}
	}
}

func TestSortYesAndNo(t *testing.T) {
	x := askCLI(t)
	for _, title := range []string{"One", "Two", "Three", "Four"} {
		sortOK(t, x, "add", title, "--why", "because")
	}
	contains(t, "the end of the turn", sortEndTurn(t, x), "A person is asked first here (task): for these, write "+brand.Cmd("sort", "--ask", "ID")+" in place", brand.Cmd("sort", "ID", "ID", "--yes", "--by", "NAME"))
	for _, id := range []string{"B-1", "B-2", "B-3"} {
		contains(t, "the send", sortOK(t, x, "sort", id, "--send", "--kind", "task", "--owner", "ana", "--done-when", "it runs"),
			id+" is prepared and waits for a person's yes; nothing was sent", "asked you to note it, that is no yes yet", "--yes --by NAME")
	}
	list := sortOK(t, x, "sort")
	contains(t, "the list", list, "1 unsorted · 3 waiting for a person", "prepared, waiting for a person's yes\n", "to: an issue in this repository · owner: ana · done when: it runs")
	contains(t, "the brief", sortOK(t, x, "prime"), "prepared, waiting for a person's yes: ", "One", "Three")
	contains(t, "one item", sortOK(t, x, "sort", "B-1"), "prepared, waits for a person's yes")

	sortFails(t, x, api.ExitRefused, "waits for a person's yes", "sort", "B-1", "--yes")
	sortFails(t, x, api.ExitUsage, "name the items", "sort", "all", "--yes", "--by", "ana")
	sortFails(t, x, api.ExitUsage, "say which", "sort", "--yes", "--by", "ana")
	sortFails(t, x, api.ExitUsage, "2 ways", "sort", "B-1", "--yes", "--no")
	sortFails(t, x, api.ExitUsage, "--by does not go with", "sort", "B-1", "--drop", "--by", "ana")
	sortFails(t, x, api.ExitUsage, "--by names who said yes", "sort", "B-4", "--send", "--by", "ana")

	// One that does not go keeps no other from going, and the command says so.
	r := x.run("sort", "B-1", "B-4", "B-2", "B-1", "--yes", "--by", "ana")
	contains(t, "a yes to several", r.Stdout, "+ B-1 sent to", "! B-4: B-4 does not wait for a yes", "+ B-2 sent to")
	if r.Code != api.ExitUsage || len(x.home(rulestest.Tracker.Key).Sent()) != 2 {
		t.Errorf("exit %d, %d sent", r.Code, len(x.home(rulestest.Tracker.Key).Sent()))
	}
	if out := sortOK(t, x, "sort", "B-3", "--no", "--by", "ana"); out != "+ B-3 dropped, ana said no\n" {
		t.Errorf("a no prints %q", out)
	}
	sortOK(t, x, "sort", "B-3", "--undo")
	var doc struct{ Results []sortWord }
	r = x.run("sort", "B-3", "B-99", "--yes", "--by", "ana", "--json")
	oneJSON(t, r.Stdout, &doc)
	if r.Code != api.ExitNotFound || len(doc.Results) != 2 || doc.Results[0].Result == nil || doc.Results[1].Error == nil {
		t.Errorf("exit %d\n%s", r.Code, r.Stdout)
	}

	// A person says one word to all of them.
	sortOK(t, x, "sort", "B-4", "--ask", "--kind", "idea", "--owner", "ana")
	sortAs(x, "ana")
	contains(t, "a yes to all", sortOK(t, x, "sort", "all", "--yes"), "+ B-4 sent to")
	sortFails(t, x, api.ExitNotFound, "nothing waits for a yes", "sort", "all", "--yes")
}

func TestStopNamesWhatWasPrepared(t *testing.T) {
	x := askCLI(t)
	sortOK(t, x, "add", "One", "--why", "because", "--kind", "task", "--done-when", "it runs")
	sortOK(t, x, "sort", "B-1", "--send", "--owner", "ana")
	contains(t, "the end of the turn", sortEndTurn(t, x), "This session prepared 1 item for a person's yes", "B-1  task", "sort ID ID --yes --by NAME", "How to put notes to a person")
}

// The block of a session's start stays small, however many items wait.
func TestTheBriefWithManyProposals(t *testing.T) {
	var s loop.State
	for i := range 60 {
		e := loop.Entry{}
		e.Ref, e.Title, e.Kind, e.Waits, e.Prepared = "B-"+strings.Repeat("9", 1+i%4), strings.Repeat("a long title ", 9), "task", true, true
		s.Proposed = append(s.Proposed, e)
	}
	text := leftHookText(s)
	contains(t, "the brief", text, "60 waiting for a person", "prepared, waiting for a person's yes")
	if len([]rune(text)) >= leftHookChars {
		t.Errorf("%d characters", len([]rune(text)))
	}
}

func TestInitAskFirst(t *testing.T) {
	x := newTestCLI(t)
	r := x.run("init", "--tasks", "github", "--decisions", "files")
	contains(t, "init", r.Stdout, "Decide whether an agent asks before it files something", "--ask-first task,idea")
	r = x.run("init", "--ask-first", "task,idea")
	if r.Code != api.ExitOK {
		t.Fatalf("%s%s", r.Stdout, r.Stderr)
	}
	got, err := rules.Load(x.Dir)
	if err != nil || strings.Join(got.AsksFirst(), ",") != "task,idea" {
		t.Errorf("asks first about %v, %v", got.AsksFirst(), err)
	}
	r = x.run("init")
	if strings.Contains(r.Stdout, "Decide whether") {
		t.Errorf("asked again:\n%s", r.Stdout)
	}
	sortFails(t, x, api.ExitUsage, "waits for a person anyway", "init", "--ask-first", "question")
	x.run("init", "--ask-first", "none")
	if got, _ := rules.Load(x.Dir); len(got.AsksFirst()) != 0 {
		t.Errorf("still asks about %v", got.AsksFirst())
	}
}

// At a terminal init asks once somebody has chosen homes. Enter leaves it as it is.
func TestInitAsksWhetherToAskFirst(t *testing.T) {
	for typed, want := range map[string]string{
		"files\n\nt\n":    "task,idea",
		"files\n\ne\n":    "task,idea,decision,rule,procedure,fact,plan",
		"files\n\n\n":     "",
		"files\n\nx\nt\n": "task,idea",
		"files\n":         "",
		"\n\nt\n":         "",
	} {
		x := homesRepo(t, "https://github.com/ana/shop.git")
		x.Env[project.EnvActorKind] = api.KindPerson
		x.Interactive, x.OnPath, x.Stdin = true, true, typed
		r := x.run("init")
		got, err := rules.Load(x.Dir)
		if r.Code != api.ExitOK || err != nil || strings.Join(got.AsksFirst(), ",") != want {
			t.Errorf("%q: exit %d, asks first about %v, want %q\n%s", typed, r.Code, got.AsksFirst(), want, r.Stderr)
		}
	}
}

// A harness is told to allow `sort --show`, --ask, --done and --drop by how the command begins, so
// nothing that begins like that may send an item.
func TestSortThatNeedsNoPromptSendsNothing(t *testing.T) {
	x := askCLI(t)
	sortOK(t, x, "add", "One", "--why", "because")
	contains(t, "the item", sortOK(t, x, "sort", "--show", "B-1"), "One", "because")
	for _, way := range []string{"--show", "--ask", "--done", "--drop"} {
		for _, send := range [][]string{{"--send"}, {"--under", "docs/a.md"}, {"--placed", "docs/a.md"}, {"--yes"}, {"--answer", "yes"}} {
			sortFails(t, x, api.ExitUsage, "2 ways for an item to leave", append([]string{"sort", way, "B-1"}, send...)...)
			sortFails(t, x, api.ExitUsage, "2 ways for an item to leave", append([]string{"sort", way, "B-1", way + "=false"}, send...)...)
		}
	}
	sortFails(t, x, api.ExitUsage, "--kind does not go with --show", "sort", "--show", "B-1", "--kind", "task")
	contains(t, "the item", sortOK(t, x, "sort", "B-1"), "unsorted")
}

func TestWhatIsSolvedIsClosedAndTold(t *testing.T) {
	x := askCLI(t)
	sortOK(t, x, "add", "Fix the export", "--why", "it loses a row", "--kind", "task", "--done-when", "it runs")
	sortOK(t, x, "sort", "B-1", "--send", "--owner", "ana")
	contains(t, "the way there", sortOK(t, x, "sort"), "One that is solved already is no question any more", "sort --done ID --proof")
	contains(t, "closed", sortOK(t, x, "sort", "--done", "B-1", "--proof", "fixed in 3e9716e"),
		"+ B-1 done, solved: fixed in 3e9716e\n", `Closed as solved: "Fix the export" (fixed in 3e9716e)`, "sort B-1 --undo")
	contains(t, "the overview", sortOK(t, x, "prime", "--overview"), "closed by agents as solved, without a person's yes: 1 in the last 7d", `B-1  "Fix the export" · fixed in 3e9716e`)
	contains(t, "in full", sortOK(t, x, "sort", "B-1"), "done, solved: fixed in 3e9716e")
	sortFails(t, x, api.ExitUsage, "--proof does not go with --drop", "sort", "B-1", "--drop", "--proof", "3e9716e")
	sortOK(t, x, "sort", "B-1", "--undo")
	contains(t, "taken back", sortOK(t, x, "sort"), "prepared, waiting for a person's yes")
}

// Six real sessions closed the right notes, and four of them ended with only how many.
func TestTheEndOfATurnNamesWhatWasClosed(t *testing.T) {
	x := askCLI(t)
	x.Env[project.EnvSession] = "earlier"
	for _, title := range []string{"Fix the export", "Mail is retried forever", "Stock can go below zero"} {
		sortOK(t, x, "add", title, "--why", "it is wrong", "--kind", "task", "--done-when", "it runs")
	}
	for _, id := range []string{"B-1", "B-2", "B-3"} {
		sortOK(t, x, "sort", id, "--send", "--owner", "ana")
	}
	var in map[string]any
	if err := json.Unmarshal([]byte(leftHookInput(t, x, nil)), &in); err != nil {
		t.Fatal(err)
	}
	x.Env[project.EnvSession] = in["session_id"].(string)
	says := func(text string, active bool) string {
		return toldStop(t, x, map[string]any{"last_assistant_message": text, "stop_hook_active": active})
	}
	sortOK(t, x, "sort", "--done", "B-1", "--proof", "fixed in 3e9716e")
	sortOK(t, x, "sort", "--done", "B-2", "--proof", "fixed in 4f9716e")

	q := says("I closed two notes, one of them: Mail is retried forever.", false)
	contains(t, "the line", q, "closed as solved without the person's yes", `"Fix the export" (fixed in 3e9716e)`)
	if strings.Contains(q, "Mail") {
		t.Errorf("one that the reply names is brought up:\n%s", q)
	}
	contains(t, "still not named", says("I closed two notes.", true), "Fix the export", "Mail is retried")
	if q := says("I closed two notes.", true); q != "" {
		t.Errorf("a third time:\n%s", q)
	}

	// Closed while the session goes on at the hook's word, it is looked at as well.
	sortOK(t, x, "sort", "--done", "B-3", "--proof", "fixed in 5f9716e")
	contains(t, "closed on the way", says("One more is closed.", true), "Stock can go below zero")
	if q := says("Closed as solved: \"Stock can go below zero\" (5f9716e).", true); q != "" {
		t.Errorf("it is named now:\n%s", q)
	}
}

// The tries on the MacBook: "note this for later" was noted, prepared and filed in one go, with a yes in the person's name.
func TestAYesThatNobodyCanHaveGivenIsRefused(t *testing.T) {
	const session = "0a1b2c3d-1111-2222-3333-444455556666"
	line := func(at time.Time, fields map[string]any) string {
		fields["timestamp"] = at.UTC().Format("2006-01-02T15:04:05.000Z")
		return readFixHookJSON(t, fields)
	}
	said := func(at time.Time, text string) string {
		return line(at, map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": text}})
	}
	uses := func(at time.Time, tool string) string {
		return line(at, map[string]any{"type": "assistant", "message": map[string]any{"content": []any{map[string]any{"type": "tool_use", "name": tool, "input": map[string]any{}}}}})
	}
	answered := func(at time.Time) string {
		return line(at, map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": []any{map[string]any{"type": "tool_result", "content": "ok"}}}})
	}
	codex := func(at time.Time, kind string, payload map[string]any) string {
		return line(at, map[string]any{"type": kind, "payload": payload})
	}
	now := newTestCLI(t).Now
	before, after := now.Add(-30*time.Second), now.Add(20*time.Second)
	wish := said(before, "note this for later: let people pay by invoice")
	codexWish := codex(before, "event_msg", map[string]any{"type": "user_message", "message": "note this for later"})
	codexRuns := codex(after, "response_item", map[string]any{"type": "function_call", "name": "exec_command", "arguments": "{}"})

	for name, tt := range map[string]struct {
		record  []string
		codex   bool
		refused bool
		change  func(x *testCLI)
	}{
		"in the same turn":            {record: []string{wish, uses(before, "Bash"), answered(after)}, refused: true},
		"after a hook spoke":          {record: []string{wish, answered(after), said(after, "Stop hook feedback:\nBycatch: a note waits")}, refused: true},
		"a helper was told something": {record: []string{wish, line(after, map[string]any{"type": "user", "isSidechain": true, "message": map[string]any{"content": "look"}})}, refused: true},
		"in Codex":                    {codex: true, record: []string{codexWish, codexRuns}, refused: true},

		"the next message":         {record: []string{wish, answered(after), said(after, "yes to 1")}},
		"with a picture":           {record: []string{wish, line(after, map[string]any{"type": "user", "message": map[string]any{"content": []any{map[string]any{"type": "image"}}}})}},
		"typed in between":         {record: []string{wish, line(after, map[string]any{"type": "attachment", "attachment": map[string]any{"type": "queued_command", "prompt": "yes"}})}},
		"typed and still waiting":  {record: []string{wish, line(after, map[string]any{"type": "queue-operation", "operation": "enqueue"})}},
		"written by a program":     {record: []string{wish, line(after, map[string]any{"type": "user", "isMeta": true, "message": map[string]any{"content": "<message>yes</message>"}})}},
		"chosen on a card":         {record: []string{wish, uses(after, "AskUserQuestion"), answered(after)}},
		"after a summary":          {record: []string{wish, line(after, map[string]any{"type": "system", "subtype": "compact_boundary"})}},
		"the note is older":        {record: []string{said(after, "put 1 on the list")}},
		"no message in the record": {record: []string{answered(after)}},
		"an unreadable record":     {record: []string{wish, "{"}},
		"no record":                {},
		"in Codex, the next message": {codex: true, record: []string{codexWish, codexRuns,
			codex(after, "response_item", map[string]any{"type": "message", "role": "user", "content": []any{map[string]any{"type": "input_text", "text": "yes to 1"}}})}},
		"in a newer Codex": {codex: true, record: []string{codexWish, codexRuns,
			codex(after, "event_msg", map[string]any{"type": "item_completed", "item": map[string]any{"type": "UserMessage", "content": []any{}}})}},
		"chosen on a card in Codex": {codex: true, record: []string{codexWish, codex(after, "response_item", map[string]any{"type": "function_call", "name": "request_user_input"})}},
		"from another session":      {record: []string{wish, answered(after)}, change: func(x *testCLI) { x.Env[project.EnvSession] = "ffffffff-1111-2222-3333-444455556666" }},
		"a person at a terminal":    {record: []string{wish, answered(after)}, change: func(x *testCLI) { x.Env[project.EnvActorKind] = "person" }},
	} {
		x := askCLI(t)
		home := t.TempDir()
		x.Env["HOME"], x.Env["USERPROFILE"], x.Env[project.EnvSession], x.Env[project.EnvActorKind] = home, home, session, "agent"
		sortOK(t, x, "add", "Pay by invoice", "--why", "they asked")
		sortOK(t, x, "sort", "--ask", "B-1", "--kind", "task", "--owner", "ana", "--done-when", "it runs")
		if tt.record != nil {
			file := filepath.Join(home, ".claude", "projects", "-shop", session+".jsonl")
			if tt.codex {
				file = filepath.Join(home, ".codex", "sessions", "2026", "01", "05", "rollout-2026-01-05T10-00-00-"+session+".jsonl")
			}
			if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte(strings.Join(tt.record, "\n")+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		x.Now = after.Add(time.Second)
		if tt.change != nil {
			tt.change(x)
		}
		r := x.run("sort", "B-1", "--yes", "--by", "Ana")
		if sent := len(x.home(rulestest.Tracker.Key).Sent()); (r.Code == api.ExitRefused) != tt.refused || (sent == 0) != tt.refused {
			t.Errorf("%s: exit %d, %d sent\n%s%s", name, r.Code, sent, r.Stdout, r.Stderr)
		}
		if tt.refused {
			contains(t, name, r.Stderr, "cannot have said yes", "at the end of your reply")
			contains(t, name+", the list", sortOK(t, x, "sort"), "waiting for a person's yes")
		}
	}
}
