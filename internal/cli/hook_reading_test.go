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

// The try on Windows: "yes to 1, drop 2" was carried out and said, and then the answer came once more.
func TestStopIsSilentAfterAnAnswerToTheList(t *testing.T) {
	const (
		asks   = `{"type":"user","message":{"role":"user","content":"yes to 1, drop 2"}}`
		result = `{"type":"user","message":{"role":"user","content":[{"type":"tool_result","content":"ok"}]}}`
		says   = `{"type":"assistant","message":{"content":[{"type":"text","text":"Both are settled."}]}}`
	)
	uses := func(name string, input map[string]any) string {
		return readFixHookJSON(t, map[string]any{"type": "assistant", "message": map[string]any{"content": []any{
			map[string]any{"type": "tool_use", "name": name, "input": input}}}})
	}
	runs := func(command string) string { return uses("Bash", map[string]any{"command": command}) }
	codexAsks := readFixHookJSON(t, map[string]any{"type": "event_msg", "payload": map[string]any{"type": "user_message", "message": "yes to 1, drop 2"}})
	// Newer versions write down what ran, and the JavaScript before it can hold the command in a variable.
	inVariable := `{"type":"response_item","payload":{"type":"custom_tool_call","name":"exec","input":"for (const cmd of list) { await tools.exec_command({cmd}); }"}}`
	ran := func(command string) string {
		return readFixHookJSON(t, map[string]any{"type": "event_msg", "payload": map[string]any{"type": "item_completed",
			"item": map[string]any{"type": "CommandExecution", "command": []string{"/bin/bash", "-lc", command}}}})
	}
	codex := func(command string) string {
		return readFixHookJSON(t, map[string]any{"type": "response_item", "payload": map[string]any{"type": "function_call", "name": "exec_command",
			"arguments": readFixHookJSON(t, map[string]any{"cmd": command})}})
	}
	yes, no := runs("bycatch sort B-1 --yes --by Ana"), runs(`bycatch sort B-2 --no --by "Ana B"`)
	reads := uses("Read", map[string]any{"file_path": "cart.py"})
	edits := uses("Edit", map[string]any{"file_path": "cart.py"})
	file := filepath.Join(t.TempDir(), "session.jsonl")
	turn := func(x *testCLI, lines ...string) string {
		t.Helper()
		if err := os.WriteFile(file, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		return toldStop(t, x, map[string]any{"last_assistant_message": toldLong["last_assistant_message"], "transcript_path": file})
	}
	for name, lines := range map[string][]string{
		"one after the other": {asks, yes, result, no, result, says},
		"in one line":         {asks, runs(`cd "C:/work/shop" && bycatch sort B-1 --yes --by Ana 2>&1; bycatch sort B-2 --no --by Ana; bycatch prime --mine`), result, says},
		"an answer":           {asks, runs(`bycatch sort B-3 --answer "blue" --owner Ana`), result, says},
		"filed by the agent": {asks, yes, result, uses("ToolSearch", map[string]any{"query": "linear"}), result, uses("mcp__linear__create_issue", map[string]any{"title": "x"}), result,
			runs("bycatch sort B-1 --placed https://example.com/1 --owner Ana"), result, no, result, says},
		"filed on GitHub":        {asks, yes, result, runs(`gh issue create --title "Pay by invoice" --body "They asked"`), result, says},
		"looked into the code":   {asks, yes, result, reads, result, says},
		"answered in the middle": {asks, reads, result, yes, result, says},
		"and committed":          {asks, yes, result, runs(`git add docs/tasks && git commit -m "Add a task"`), result, says},
		"in Codex":               {codexAsks, codex("bycatch sort B-1 --yes --by Ana"), codex("bycatch sort B-2 --no --by Ana"), says},
		"in a variable in Codex": {codexAsks, inVariable, ran("bycatch sort B-1 --yes --by Ana"), ran("bycatch sort B-2 --no --by Ana"), says},
		"looked round in Codex":  {codexAsks, codex("git status --short; ls docs/tasks; cat docs/tasks/*"), codex("bycatch sort B-1 --yes --by Ana"), codex("rg -n invoice docs"), says},
		"filed in Codex with a connector": {codexAsks, codex("bycatch sort B-1 --yes --by Ana"),
			`{"type":"response_item","payload":{"type":"function_call","name":"create_issue","arguments":"{\"title\":\"x\"}"}}`, codex("bycatch sort B-1 --placed https://example.com/1 --owner Ana"), says},
		"after work in the past": {asks, reads, result, edits, result, says, asks, yes, result, says},
	} {
		x := sortCLI(t)
		if q := turn(x, lines...); q != "" {
			t.Errorf("%s: asked %q", name, q)
		}
		// The question was put off and not spent.
		if q := turn(x, asks, reads, result, edits, result, says); !strings.HasPrefix(q, toldStart) {
			t.Errorf("%s, the turn after it: %q", name, q)
		}
	}
	// Where the agent did anything else it can have come upon something new.
	for name, lines := range map[string][]string{
		"did the work":           {asks, runs("bycatch sort B-1 --answer now --owner Ana"), result, edits, result, runs("bycatch sort --done B-1"), result, says},
		"ran the tests":          {asks, yes, result, runs("go test ./..."), result, says},
		"a helper worked":        {asks, yes, result, uses("Task", map[string]any{"prompt": "repair the cart"}), result, says},
		"without their word":     {asks, runs("bycatch sort B-1 --drop"), result, says},
		"it was the turn before": {asks, yes, result, says, asks, reads, result, says},
		"changed a file in Codex": {codexAsks, codex("bycatch sort B-1 --yes --by Ana"),
			`{"type":"response_item","payload":{"type":"custom_tool_call","name":"apply_patch","input":"*** Begin Patch"}}`, says},
		"wrote a file in Codex": {codexAsks, codex("bycatch sort B-1 --yes --by Ana"), codex("echo x > cart.py"), says},
		"a helper in Codex": {codexAsks, codex("bycatch sort B-1 --yes --by Ana"),
			`{"type":"response_item","payload":{"type":"function_call","name":"spawn_agent","arguments":"{}"}}`, says},
		"ran tests in a variable in Codex": {codexAsks, inVariable, ran("bycatch sort B-1 --yes --by Ana"), ran("go test ./..."), says},
		"a helper beside a command in Codex": {codexAsks, `{"type":"response_item","payload":{"type":"custom_tool_call","name":"exec","input":"await tools.spawn_agent({}); await tools.exec_command({cmd: \"bycatch sort B-1 --yes --by Ana\"});"}}`,
			ran("bycatch sort B-1 --yes --by Ana"), says},
		"ran tests in Codex": {codexAsks, codex("bycatch sort B-1 --yes --by Ana"), codex("cat cart.py; go test ./..."), says},
	} {
		if q := turn(sortCLI(t), lines...); !strings.HasPrefix(q, toldStart) {
			t.Errorf("not asked: %s: %q", name, q)
		}
	}
	// What the agent noted in the turn is asked about all the same.
	x := sortCLI(t)
	sortOK(t, x, "add", "The refund pays twice", "--why", "a customer gets the money two times")
	if q := turn(x, asks, yes, result, runs(`bycatch add "The refund pays twice" --why "a customer gets the money two times"`), result, says); !strings.Contains(q, "The refund pays twice") {
		t.Errorf("a new note is not asked about: %q", q)
	}
}

// The try on the MacBook: "put 1 on the list, drop 2" was carried out, Claude Code wrote the decision into its own memory
// too, and the answer came once more.
func TestStopIsSilentWhereTheAnswerWentIntoTheAgentsMemoryToo(t *testing.T) {
	const (
		asks   = `{"type":"user","message":{"role":"user","content":"put 1 on the list, drop 2"}}`
		result = `{"type":"user","message":{"role":"user","content":[{"type":"tool_result","content":"ok"}]}}`
		says   = `{"type":"assistant","message":{"content":[{"type":"text","text":"Both are settled."}]}}`
	)
	uses := func(name string, input map[string]any) string {
		return readFixHookJSON(t, map[string]any{"type": "assistant", "message": map[string]any{"content": []any{
			map[string]any{"type": "tool_use", "name": name, "input": input}}}})
	}
	at := func(name, file string) string { return uses(name, map[string]any{"file_path": file}) }
	runs := func(command string) string { return uses("Bash", map[string]any{"command": command}) }
	settled := runs("bycatch sort B-1 --yes --by Ana && bycatch sort B-2 --no --by Ana")
	backslashes := func(file string) string { return strings.ReplaceAll(file, "/", `\`) }

	type place struct{ projects, home, repository string }
	for name, tt := range map[string]struct {
		user, project, local string // autoMemoryDirectory in these settings
		does                 func(p place) []string
		asks                 bool
	}{
		"its memory": {does: func(p place) []string {
			return []string{settled, at("Read", p.projects+"/-work-shop/memory/MEMORY.md"), at("Write", p.projects+"/-work-shop/memory/no-dark-theme.md"), at("Edit", p.projects+"/-work-shop/memory/MEMORY.md")}
		}},
		"looked at Git and wrote two memories": {does: func(p place) []string {
			return []string{runs("git status --short"), settled, at("Write", p.projects+"/-work-shop/memory/a.md"), at("Write", p.projects+"/-work-shop/memory/MEMORY.md")}
		}},
		"looked at the new task": {does: func(p place) []string {
			return []string{settled, runs("git status --short; ls docs/tasks; cat docs/tasks/*")}
		}},
		"wrote its memory with a shell": {does: func(p place) []string {
			index := p.projects + "/-work-shop/memory/MEMORY.md"
			return []string{settled, runs("git status --short; ls docs/tasks 2>/dev/null"), at("Write", p.projects+"/-work-shop/memory/a.md"),
				runs(`cat "` + index + `" 2>/dev/null; echo "- [No dark theme](a.md)" >> "` + index + `"`)}
		}},
		"wrote a file of the project with a shell": {asks: true, does: func(p place) []string {
			return []string{settled, runs("echo 'price = 3' > cart.py")}
		}},
		"the memory of a session in a worktree": {does: func(p place) []string { return []string{settled, at("Write", p.projects+"/-work-main/memory/a.md")} }},
		"before the answer":                     {does: func(p place) []string { return []string{at("Write", p.projects+"/-work-shop/memory/a.md"), settled} }},
		"with backslashes": {does: func(p place) []string {
			return []string{settled, at("Write", backslashes(p.projects+"/-work-shop/memory/a.md"))}
		}},
		"in other letters": {does: func(p place) []string {
			return []string{settled, at("Write", strings.ToUpper(p.projects)+"/-work-shop/memory/a.md")}
		}},
		"at another place": {user: "~/notes/claude", does: func(p place) []string { return []string{settled, at("Write", p.home+"/notes/claude/a.md")} }},
		"at another place, backslashes": {user: `~\notes\claude`, does: func(p place) []string {
			return []string{settled, at("Write", backslashes(p.home+"/notes/claude/a.md"))}
		}},
		"at a place the project names":    {project: "~/shop-memory/", does: func(p place) []string { return []string{settled, at("Write", p.home+"/shop-memory/a.md")} }},
		"at a place named for one person": {user: "~/a", local: "~/b", does: func(p place) []string { return []string{settled, at("Write", p.home+"/b/a.md")} }},

		"a folder of the project with that name": {asks: true, does: func(p place) []string { return []string{settled, at("Write", p.repository+"/memory/a.md")} }},
		"out of the memory again": {asks: true, does: func(p place) []string {
			return []string{settled, at("Write", p.projects+"/-work-shop/memory/../../../settings.json")}
		}},
		"a folder with nearly that name": {asks: true, user: "~/notes", does: func(p place) []string { return []string{settled, at("Write", p.home+"/notes-of-shop/a.md")} }},
		"a place that holds the project": {asks: true, does: func(p place) []string { return []string{settled, at("Write", p.repository+"/cart.py")} }},
		"and a file of the project": {asks: true, does: func(p place) []string {
			return []string{settled, at("Write", p.projects+"/-work-shop/memory/a.md"), at("Edit", p.repository+"/cart.py")}
		}},
		"no answer to a note": {asks: true, does: func(p place) []string { return []string{at("Write", p.projects+"/-work-shop/memory/a.md")} }},
		"after a question to Bycatch, not one": {asks: true, does: func(p place) []string {
			return []string{uses("Bash", map[string]any{"command": "bycatch check"}), at("Write", p.projects+"/-work-shop/memory/a.md")}
		}},
	} {
		x := sortCLI(t)
		home := t.TempDir()
		x.Env["HOME"], x.Env["USERPROFILE"] = home, home
		x.Env["CLAUDE_CONFIG_DIR"] = ""
		write := func(file, text string) {
			t.Helper()
			if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		claude := filepath.Join(home, "claude")
		for file, dir := range map[string]string{
			filepath.Join(claude, "settings.json"):                 tt.user,
			filepath.Join(x.Dir, ".claude", "settings.json"):       tt.project,
			filepath.Join(x.Dir, ".claude", "settings.local.json"): tt.local,
		} {
			if dir != "" {
				write(file, readFixHookJSON(t, map[string]any{"autoMemoryDirectory": dir}))
			}
		}
		p := place{filepath.ToSlash(filepath.Join(claude, "projects")), filepath.ToSlash(home), filepath.ToSlash(x.Dir)}
		if name == "a place that holds the project" {
			write(filepath.Join(x.Dir, ".claude", "settings.json"), readFixHookJSON(t, map[string]any{"autoMemoryDirectory": filepath.Dir(x.Dir)}))
		}
		lines := []string{asks}
		for _, step := range tt.does(p) {
			lines = append(lines, step, result)
		}
		file := filepath.Join(claude, "projects", "-work-shop", "session.jsonl")
		write(file, strings.Join(append(lines, says), "\n")+"\n")
		q := toldStop(t, x, map[string]any{"last_assistant_message": toldLong["last_assistant_message"], "transcript_path": file})
		if strings.HasPrefix(q, toldStart) != tt.asks {
			t.Errorf("%s: %q", name, q)
		}
	}
}
