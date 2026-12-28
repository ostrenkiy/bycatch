package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The try on a Mac: "Is Bycatch working?" was answered twice, and its repair became an item.
func TestStopIsSilentAfterATurnThatOnlyReadBycatch(t *testing.T) {
	const (
		asks   = `{"type":"user","message":{"role":"user","content":"Is Bycatch working?"}}`
		result = `{"type":"user","message":{"role":"user","content":[{"type":"tool_result","content":"ok"}]}}`
		skill  = `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Skill","input":{"skill":"bycatch"}}]}}`
		loaded = `{"type":"user","isMeta":true,"message":{"role":"user","content":[{"type":"text","text":"the skill"}]}}`
		says   = `{"type":"assistant","message":{"content":[{"type":"text","text":"It works."}]}}`
		reads  = `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Read","input":{"file_path":"app.py"}}]}}`
	)
	runs := func(command string) string {
		return readFixHookJSON(t, map[string]any{"type": "assistant", "message": map[string]any{"content": []any{
			map[string]any{"type": "tool_use", "name": "Bash", "input": map[string]any{"command": command}}}}})
	}
	x := sortCLI(t)
	file := filepath.Join(t.TempDir(), "session.jsonl")
	turn := func(lines ...string) string {
		t.Helper()
		if err := os.WriteFile(file, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		return toldStop(t, x, map[string]any{"last_assistant_message": toldLong["last_assistant_message"], "transcript_path": file})
	}
	work := []string{asks, runs("go test ./..."), result, says}
	for name, lines := range map[string][]string{
		"no tool":               {asks, says},
		"check":                 {asks, skill, result, loaded, runs("bycatch check"), result, says},
		"check in a folder":     {asks, runs("cd /a/b && bycatch check 2>&1 | head -40"), result, says},
		"check after some work": append(work[:len(work):len(work)], asks, runs("bycatch check --report"), result, says),
	} {
		if q := turn(lines...); q != "" {
			t.Errorf("%s: asked %q", name, q)
		}
	}
	for _, lines := range [][]string{
		{asks, reads, result, says},
		{asks, runs("bycatch check"), result, reads, result, says},
		{asks, runs("bycatch check; rm -r build"), result, says},
		{asks, runs("bycatch check > $(cat x)"), result, says},
		{asks, runs("bycatch sort B-1 --drop"), result, says},
		{runs("bycatch check"), result, says}, // the start of the turn is not there
	} {
		x = sortCLI(t)
		if q := turn(lines...); !strings.HasPrefix(q, toldStart) {
			t.Errorf("not asked after %s", lines)
		}
	}
	// The question was put off and not spent.
	x = sortCLI(t)
	turn(asks, runs("bycatch check"), result, says)
	if q := turn(work...); !strings.HasPrefix(q, toldStart) {
		t.Errorf("the turn after it: %q", q)
	}
}

// The tries on a Mac: "What comes first?" was answered, and then once more in short (issue 318).
func TestStopIsSilentAfterAQuestionAboutTheNotes(t *testing.T) {
	const (
		asks   = `{"type":"user","message":{"role":"user","content":"What comes first?"}}`
		result = `{"type":"user","message":{"role":"user","content":[{"type":"tool_result","content":"ok"}]}}`
		skill  = `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Skill","input":{"skill":"bycatch"}}]}}`
		loaded = `{"type":"user","isMeta":true,"message":{"role":"user","content":[{"type":"text","text":"the skill"}]}}`
		says   = `{"type":"assistant","message":{"content":[{"type":"text","text":"Fix the discount first."}]}}`
		reads  = `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Read","input":{"file_path":"cart.py"}}]}}`
		edits  = `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Edit","input":{"file_path":"cart.py"}}]}}`
	)
	runs := func(command string) string {
		return readFixHookJSON(t, map[string]any{"type": "assistant", "message": map[string]any{"content": []any{
			map[string]any{"type": "tool_use", "name": "Bash", "input": map[string]any{"command": command}}}}})
	}
	x := sortCLI(t)
	file := filepath.Join(t.TempDir(), "session.jsonl")
	turn := func(lines ...string) string {
		t.Helper()
		if err := os.WriteFile(file, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		return toldStop(t, x, map[string]any{"last_assistant_message": toldLong["last_assistant_message"], "transcript_path": file})
	}
	for _, first := range []string{
		"bycatch sort",
		"bycatch sort --all",
		"bycatch sort; echo ---; git log --stat -8; git status --short",
		`cd "C:/work/shop" && bycatch sort; git log`,
		"bycatch prime --overview --limit 9",
	} {
		if q := turn(asks, skill, result, loaded, runs(first), result, reads, result, runs("python -m unittest"), result, says); q != "" {
			t.Errorf("%s: asked %q", first, q)
		}
	}
	for _, lines := range [][]string{
		{asks, runs("bycatch sort"), result, edits, result, says},
		{asks, reads, result, runs("bycatch sort"), result, says},
		{asks, runs("git log; bycatch sort"), result, says},
		{asks, runs("bycatch prime"), result, reads, result, says}, // some projects have every session do this
		{asks, runs("bycatch sort B-1 --drop"), result, reads, result, says},
		{asks, runs("bycatch sort"), result, says, asks, reads, result, says}, // it was the turn before
	} {
		x = sortCLI(t)
		if q := turn(lines...); !strings.HasPrefix(q, toldStart) {
			t.Errorf("not asked after %s", lines)
		}
	}
	// The question was put off and not spent.
	x = sortCLI(t)
	turn(asks, runs("bycatch sort"), result, reads, result, says)
	if q := turn(asks, reads, result, edits, result, says); !strings.HasPrefix(q, toldStart) {
		t.Errorf("the turn after it: %q", q)
	}
}

// The try in a cloud session: "note this for later" was done and said, and then the answer came once more.
func TestStopIsSilentAboutWhatThePersonAskedToNote(t *testing.T) {
	const (
		theirs = "The try of the cloud plugin on 26 December worked."
		noted  = "Noted: \"The try of the cloud plugin on 26 December worked.\" It stays in your notes. "
	)
	long := strings.Repeat("Two notes wait for you. ", 12)
	wish := "What waits for me here? Then note this for later: \"" + theirs + "\" Change nothing."
	claude := func(said string) string {
		return readFixHookJSON(t, map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": []any{map[string]any{"type": "text", "text": said}}}})
	}
	codex := func(said string) string {
		return readFixHookJSON(t, map[string]any{"type": "event_msg", "payload": map[string]any{"type": "user_message", "message": said}})
	}
	newerCodex := func(said string) string {
		return readFixHookJSON(t, map[string]any{"type": "event_msg", "payload": map[string]any{"type": "item_completed", "item": map[string]any{
			"type": "UserMessage", "content": []any{map[string]any{"type": "text", "text": said, "text_elements": []any{}}}}}})
	}
	runs := func(command string) string {
		return readFixHookJSON(t, map[string]any{"type": "assistant", "message": map[string]any{"content": []any{
			map[string]any{"type": "tool_use", "name": "Bash", "input": map[string]any{"command": command}}}}})
	}
	add := runs("bycatch add \"" + theirs + "\" --why \"They asked for it\"")
	for name, tt := range map[string]struct {
		title, reply string
		record       []string
		asks         bool
	}{
		"their words":              {theirs, noted + long, []string{claude(wish), runs("bycatch sort"), add}, false},
		"only noting":              {theirs, noted + long, []string{claude(wish), add}, false},
		"their words, shorter":     {"The try of the cloud plugin worked", noted + long, []string{claude(wish), add}, false},
		"in Codex":                 {theirs, noted + long, []string{codex(wish), add}, false},
		"in a newer Codex":         {theirs, noted + long, []string{newerCodex(wish), add}, false},
		"the reply says nothing":   {theirs, "All is well.", []string{claude(wish), add}, true},
		"found by the agent":       {"The upload has no limit", "I noted that the upload has no limit.", []string{claude(wish), add}, true},
		"close to what was asked":  {"The try of the cloud plugin needs another account", "The try of the cloud plugin needs another account.", []string{claude(wish), add}, true},
		"said in an earlier turn":  {theirs, noted, []string{claude(wish), add, claude("Go on.")}, true},
		"no record of the session": {theirs, noted, nil, true},
	} {
		x := sortCLI(t)
		sortOK(t, x, "add", tt.title, "--why", "They asked for it")
		file := filepath.Join(t.TempDir(), "session.jsonl")
		if tt.record != nil {
			if err := os.WriteFile(file, []byte(strings.Join(tt.record, "\n")+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		q := toldStop(t, x, map[string]any{"last_assistant_message": tt.reply, "transcript_path": file})
		if (q != "") != tt.asks {
			t.Errorf("%s: %q", name, q)
		}
		if left := sortOK(t, x, "sort"); !strings.Contains(left, tt.title) {
			t.Errorf("%s: the note is gone:\n%s", name, left)
		}
	}
}
