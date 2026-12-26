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
		"check":                 {asks, skill, result, loaded, runs("bycatch check"), result, says},
		"check in a folder":     {asks, runs("cd /a/b && bycatch check 2>&1 | head -40"), result, says},
		"check after some work": append(work[:len(work):len(work)], asks, runs("bycatch check --report"), result, says),
	} {
		if q := turn(lines...); q != "" {
			t.Errorf("%s: asked %q", name, q)
		}
	}
	for _, lines := range [][]string{
		{asks, says},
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
		"bycatch health",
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
