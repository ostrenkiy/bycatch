package setup

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/rules"
	"github.com/ostrenkiy/bycatch/internal/rules/rulestest"
)

// The screen the skill of the loop has to fit: its body, without the frontmatter.
const (
	loopSkillLines   = 45
	loopSkillColumns = 90
)

// loopSkillParts splits the skill into its frontmatter values and its body.
func loopSkillParts(t *testing.T) (keys []string, values map[string]string, body string) {
	t.Helper()
	text := LoopSkillText()
	rest, ok := strings.CutPrefix(text, "---\n")
	head, body, found := strings.Cut(rest, "\n---\n")
	if !ok || !found {
		t.Fatalf("the skill does not open with a frontmatter block:\n%s", text)
	}
	values = map[string]string{}
	for _, line := range strings.Split(head, "\n") {
		k, v, ok := strings.Cut(line, ": ")
		if !ok {
			t.Fatalf("a frontmatter line that is no key and value: %q", line)
		}
		keys = append(keys, k)
		values[k] = v
	}
	return keys, values, strings.TrimPrefix(body, "\n")
}

// "Done when" 8 of the handoff: "The skill fits on one screen. It says when to note a
// leftover, how to choose a kind and how to sort, gives the reasons, and defines no
// roles."
func TestLoopSkillFitsOneScreen(t *testing.T) {
	text := LoopSkillText()
	if !strings.HasSuffix(text, "\n") || strings.HasSuffix(text, "\n\n") || strings.Contains(text, "\r") {
		t.Error("the skill ends with exactly one newline and has plain line endings")
	}
	keys, values, body := loopSkillParts(t)
	if !reflect.DeepEqual(keys, []string{"name", "description"}) {
		t.Errorf("frontmatter keys %v, want name and description only", keys)
	}
	if values["name"] != brand.SkillName() {
		t.Errorf("name %q: the skill takes the place of the tracker's, under the same name", values["name"])
	}
	// The description is what a harness matches a task against: when the skill applies,
	// and where it does not, under the 1,024 characters the format allows.
	d := values["description"]
	if n := utf8.RuneCountInString(d); n < 200 || n > 1024 {
		t.Errorf("the description has %d characters", n)
	}
	for _, want := range []string{"Use when", "leftover", "Not for", "to-do tool"} {
		if !strings.Contains(d, want) {
			t.Errorf("the description does not say %q:\n%s", want, d)
		}
	}

	lines := strings.Split(strings.TrimSuffix(body, "\n"), "\n")
	if len(lines) > loopSkillLines {
		t.Errorf("the body of the skill has %d lines; one screen has %d", len(lines), loopSkillLines)
	}
	for i, line := range lines {
		if n := utf8.RuneCountInString(line); n > loopSkillColumns {
			t.Errorf("line %d of the body is %d columns wide; the screen has %d:\n%s", i+1, n, loopSkillColumns, line)
		}
		if strings.TrimRight(line, " \t") != line {
			t.Errorf("line %d of the body ends in blank space", i+1)
		}
	}
	t.Logf("the body of the skill: %d lines, %d characters", len(lines), utf8.RuneCountInString(body))
}

func TestLoopSkillCovers(t *testing.T) {
	_, _, body := loopSkillParts(t)
	n := brand.Name
	for what, want := range map[string]string{
		"when to note a leftover":        "## Note it when it turns up",
		"how it is noted":                "`" + n + ` add "TITLE" --why "REASON"` + "`",
		"why a reason is needed":         "because without it nobody can tell later",
		"when to sort":                   "## Sort before stopping",
		"done":                           "`" + n + " sort --done ID`",
		"drop":                           "`" + n + " sort --drop ID`",
		"send":                           "`" + n + " sort ID --send --kind KIND --owner NAME`",
		"who the owner is":               "The owner is the person who answers for it",
		"how to choose a kind":           "## Choosing a kind",
		"the kind decides the home":      "The kind decides the home",
		"what has no adapter":            "`" + n + " sort ID --placed PATH --owner NAME`",
		"what to do with a question":     "It waits in the buffer; put it to them",
		"what takes a question out":      "Only their word takes it out",
		"how their word is passed on":    "`" + n + " sort ID --answer TEXT --owner NAME`",
		"how a wrong kind is corrected":  "`" + n + " sort ID --kind KIND`",
		"what is not a kind":             "is not a kind",
		"why the buffer has to drain":    "the buffer has to drain",
		"what the next session sees":     "The next session's brief lists what is still unsorted",
		"the boundary to the to-do tool": phrase("boundary"),
	} {
		// The body is wrapped; what it says is read without regard for the line breaks.
		if !strings.Contains(strings.Join(strings.Fields(body), " "), want) {
			t.Errorf("the skill does not say %s (%q)", what, want)
		}
	}
	// It names every kind of the preset, and by the preset's own names: the two are
	// read side by side, and a kind the skill forgot would never be chosen.
	r, err := rules.Parse(rules.Preset(), "preset")
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range r.Kinds {
		if !regexp.MustCompile(`(^|[ ,(-])` + k.Name + `[:,. ]`).MatchString(strings.ReplaceAll(body, "\n", " ")) {
			t.Errorf("the skill does not name the kind %q", k.Name)
		}
	}
	// No roles and no reviewer: the handoff's "defines no roles".
	for _, word := range []string{"role", "reviewer", "you are a", "persona", "MUST", "ALWAYS", "NEVER"} {
		if strings.Contains(strings.ToLower(body), strings.ToLower(word)) && !strings.Contains(word, "MUST") {
			t.Errorf("the skill speaks of %q", word)
		}
		if word == strings.ToUpper(word) && strings.Contains(body, word) {
			t.Errorf("the skill shouts %q; it gives reasons instead", word)
		}
	}
	// The tracker's vocabulary is the other skill's.
	if word := trackerWords.FindString(body); word != "" {
		t.Errorf("the skill of the loop speaks of %q, which belongs to the tracker", word)
	}
}

// Every command line of the skill comes out of Mentions, where the command line's own
// test holds it against the real commands and flags.
func TestLoopSkillMentions(t *testing.T) {
	n := brand.Name
	want := []Mention{
		{MentionLoopSkill, n + ` add "TITLE" --why "REASON"`, "add", []string{"--why"}},
		{MentionLoopSkill, n + " sort --done ID", "sort", []string{"--done"}},
		{MentionLoopSkill, n + " sort --drop ID", "sort", []string{"--drop"}},
		{MentionLoopSkill, n + " sort ID --send --kind KIND --owner NAME", "sort", []string{"--send", "--kind", "--owner"}},
		{MentionLoopSkill, n + " sort ID --send --done-when TEXT", "sort", []string{"--send", "--done-when"}},
		{MentionLoopSkill, n + " sort ID --send --to DOC", "sort", []string{"--send", "--to"}},
		{MentionLoopSkill, n + " sort ID --answer TEXT --owner NAME", "sort", []string{"--answer", "--owner"}},
		{MentionLoopSkill, n + " sort ID --kind KIND", "sort", []string{"--kind"}},
		{MentionLoopSkill, n + " sort ID --placed PATH --owner NAME", "sort", []string{"--placed", "--owner"}},
		{MentionLoopSkill, n + " prime --mine", "prime", []string{"--mine"}},
		{MentionLoopSkill, n + " prime --overview", "prime", []string{"--overview"}},
		{MentionLoopSkill, n + " groom", "groom", nil},
		{MentionLoopAgents, n + " add", "add", nil},
		{MentionLoopAgents, n + " add --why", "add", []string{"--why"}},
		{MentionLoopAgents, n + " sort", "sort", nil},
		{MentionLoopAgents, n + " prime", "prime", nil},
		{MentionHooks, n + " hook stop --harness claude-code", "hook", []string{"--harness"}},
		{MentionHooks, n + " hook stop --harness codex", "hook", []string{"--harness"}},
	}
	got := Mentions()
	for _, w := range want {
		found := false
		for _, m := range got {
			if m.Source == w.Source && m.Line == w.Line && m.Command == w.Command && reflect.DeepEqual(append([]string{}, m.Flags...), append([]string{}, w.Flags...)) {
				found = true
			}
		}
		if !found {
			t.Errorf("Mentions lacks %+v", w)
		}
	}
	for _, m := range got {
		if m.Source == MentionLoopSkill && m.Command == "" && m.Line != n {
			t.Errorf("a flag of the skill stands without its command: %q", m.Line)
		}
	}
}

// The words of the tracker, which neither text of the loop uses: a session that reads of
// a backlog, of claims or of a ready queue beside the skill of the loop has two
// instructions that disagree. Grooming is a word of both: on the loop `groom` says how to
// tidy what the project keeps (issue 43).
var trackerWords = regexp.MustCompile(`(?i)backlog|\bclaim|\bready\b|\bqueue\b|\bhand(ing)?[ -]?off\b`)

// The AGENTS.md block of a repository on the loop has the shape of the tracker's and
// passes the same lint: three short paragraphs between the markers, loaded into every
// session. It says what a leftover is, how one is noted and sorted, and where the brief
// comes from when no hook printed it.
func TestLoopAgentsBlockText(t *testing.T) {
	block := LoopAgentsBlock()
	lines := strings.Split(block, "\n")
	if lines[0] != brand.MarkerBegin() || lines[len(lines)-1] != brand.MarkerEnd() {
		t.Errorf("the block is not delimited by the marker lines:\n%s", block)
	}
	if blocks, err := findBlocks(block + "\n"); err != nil || len(blocks) != 1 {
		t.Errorf("the block does not read back as one block (%v)", err)
	}
	if len(lines) < 7 || len(lines) > 12 {
		t.Errorf("the block has %d lines, want about ten: it is loaded into every session", len(lines))
	}
	if n := utf8.RuneCountInString(block); n > 1200 {
		t.Errorf("the block has %d characters; it is loaded into every session", n)
	}
	inner := strings.Join(lines[1:len(lines)-1], "\n")
	lint(t, 'A', "the loop's AGENTS.md block", inner)
	if m := trackerWords.FindString(inner); m != "" {
		t.Errorf("the block speaks of %q, which belongs to the tracker:\n%s", m, inner)
	}
	for _, m := range regexp.MustCompile(`(?m)^\s*[-*] |^\s*\d+\. `).FindAllString(inner, -1) {
		t.Errorf("the block has a list item %q; it is three short paragraphs", m)
	}
	for what, re := range map[string]string{
		"what a leftover is":                    `worth keeping[^.]*no home yet`,
		"how one is noted, and when":            "`bycatch add` when it turns up",
		"that a reason is needed, and why":      "`--why`[^.]*because",
		"when to sort":                          "(?i)before the session stops[^.]*`bycatch sort`",
		"where the brief comes from, and why":   "If no brief [^.]*`bycatch prime`[^.]*without it[^.]*\\.",
		"where the rest is said":                "`" + brand.SkillName() + "` skill",
		"what does not belong among the others": regexp.QuoteMeta(phrase("boundary")),
	} {
		if !regexp.MustCompile(re).MatchString(inner) {
			t.Errorf("the block does not say %s (no match for %q):\n%s", what, re, inner)
		}
	}
}

// The block and the skill of the loop can load side by side, so what both say they say in
// the same words, and the block sends nobody to a command the skill does not explain.
func TestLoopSkillAndAgentsBlockAgree(t *testing.T) {
	_, _, skill := loopSkillParts(t)
	block := LoopAgentsBlock()
	// The skill is wrapped and the block is not: both are read without the line breaks.
	flat := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	for _, same := range []string{
		phrase("boundary"),
		"A session ends and its context goes with it",
		"because without it nobody can tell later whether the item still matters",
		"done, sent to its home, or dropped",
	} {
		for what, text := range map[string]string{"skill": skill, "block": block} {
			if !strings.Contains(flat(text), same) {
				t.Errorf("the %s of the loop does not say %q", what, same)
			}
		}
	}
	explained := map[string]bool{}
	for _, m := range textMentions(MentionLoopSkill, LoopSkillText()) {
		explained[m.Command] = true
		for _, f := range m.Flags {
			explained[m.Command+" "+f] = true
		}
	}
	for _, m := range textMentions(MentionLoopAgents, block) {
		if !explained[m.Command] {
			t.Errorf("the block names `%s`, the skill does not", m.Line)
		}
		for _, f := range m.Flags {
			if !explained[m.Command+" "+f] {
				t.Errorf("the block names `%s`, and the skill does not use %s", m.Line, f)
			}
		}
	}
}

// loopStopCommand is the stop hook as init writes it into the Claude Code settings.
const loopStopCommand = "command -v bycatch >/dev/null 2>&1 && bycatch hook stop --harness claude-code || true"

// loopHookCommands reads the hook commands of a settings file, by event.
func loopHookCommands(t *testing.T, src string) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	events, _ := decode(t, src)["hooks"].(map[string]any)
	for event, groups := range events {
		for _, g := range groups.([]any) {
			for _, h := range g.(map[string]any)["hooks"].([]any) {
				out[event] = append(out[event], h.(map[string]any)["command"].(string))
			}
		}
	}
	return out
}

// A repository that was set up before Codex had the stop hook gets it with the next run,
// once, beside the two that were there; --remove takes out all three.
func TestCodexStopHookIsAddedToAnOlderSetup(t *testing.T) {
	dir := repo(t, nil)
	install(t, Options{Root: dir})
	old := loopHookCommands(t, readFile(t, dir, codexHooksPath))
	install(t, Options{Root: dir, Loop: true})
	got := loopHookCommands(t, readFile(t, dir, codexHooksPath))
	if len(got["Stop"]) != 1 || !reflect.DeepEqual(got["SessionStart"], old["SessionStart"]) || !reflect.DeepEqual(got["SessionEnd"], old["SessionEnd"]) {
		t.Errorf("the Codex hooks after the second run: %v; before it: %v", got, old)
	}
	if a := action(t, install(t, Options{Root: dir}), codexHooksPath); a.Action != ActionUnchanged {
		t.Errorf("a third run reports %+v", a)
	}
	remove(t, Options{Root: dir})
	if _, err := os.Stat(filepath.Join(dir, codexHooksPath)); !os.IsNotExist(err) {
		t.Errorf("--remove left the Codex hooks (stat: %v)", err)
	}
}

// Where a project keeps its Codex hooks in config.toml, init writes no second file and
// hands over what is missing there, and only that.
func TestCodexStopHookInTheConfigFile(t *testing.T) {
	const stop = "bycatch hook stop --harness codex"
	run := func(config string) api.InitAction {
		dir := repo(t, map[string]string{codexConfigPath: config})
		return action(t, install(t, Options{Root: dir, Harnesses: []Harness{Codex}, Loop: true}), codexHooksPath)
	}
	if a := run(codexInlineHooksConfig); a.Action != ActionSkipped || strings.Count(a.Note, "bycatch hook ") != 8 || !strings.Contains(a.Note, stop) {
		t.Errorf("none of ours is there: %+v", a)
	}
	if a := run(inlineHooksSnippet(harnessHooks(Codex))); a.Action != ActionSkipped || strings.Count(a.Note, "bycatch hook ") != 4 || !strings.Contains(a.Note, stop) {
		t.Errorf("the two older ones are there: %+v", a)
	}
	if a := run(inlineHooksSnippet(loopHooks(Codex))); a.Action != ActionUnchanged {
		t.Errorf("all four are there: %+v", a)
	}
}

// `init --loop` puts a repository on the loop: the rules file, the skill of the loop in
// place of the tracker's, and the stop hook beside the two there were.
func TestInstallLoop(t *testing.T) {
	dir := repo(t, nil)
	res := install(t, Options{Root: dir, Loop: true})

	if got := readFile(t, dir, brand.RulesFile()); got != rules.Preset() {
		t.Errorf("the rules file is not the preset:\n%s", got)
	}
	a := action(t, res, brand.RulesFile())
	if a.Action != ActionCreated || !strings.Contains(a.Note, "puts this repository on the loop") {
		t.Errorf("the rules file is reported as %+v", a)
	}
	for _, p := range []string{claudeSkillPath(), codexSkillPath()} {
		if readFile(t, dir, p) != LoopSkillText() {
			t.Errorf("%s is not the skill of the loop", p)
		}
	}

	hooks := loopHookCommands(t, readFile(t, dir, claudeSettingsPath))
	if len(hooks) != 4 || !reflect.DeepEqual(hooks["Stop"], []string{loopStopCommand}) || len(hooks["SessionStart"]) != 1 || len(hooks["SessionEnd"]) != 1 {
		t.Errorf("the Claude Code hooks: %v", hooks)
	}
	if stop := dig(t, decode(t, readFile(t, dir, claudeSettingsPath)), "hooks", "Stop", 0, "hooks", 0, "timeout"); stop != float64(10) {
		t.Errorf("the stop hook's timeout is %v", stop)
	}
	if tools := dig(t, decode(t, readFile(t, dir, claudeSettingsPath)), "hooks", "PostToolUse", 0, "matcher"); tools != "Read|Edit|Write|NotebookEdit|Bash" {
		t.Errorf("the hook on a file runs after %v", tools)
	}
	// Codex gets the same four. Its trust is given to each hook by its text, so the two
	// that a repository without the loop has are the same here, to the letter.
	stopCodex := "command -v bycatch >/dev/null 2>&1 && bycatch hook stop --harness codex || true"
	codex := loopHookCommands(t, readFile(t, dir, codexHooksPath))
	plain := repo(t, nil)
	install(t, Options{Root: plain})
	two := loopHookCommands(t, readFile(t, plain, codexHooksPath))
	if len(two) != 2 || two["Stop"] != nil {
		t.Errorf("the Codex hooks without the loop: %v", two)
	}
	two["Stop"] = []string{stopCodex}
	two["PostToolUse"] = []string{strings.Replace(stopCodex, " stop ", " file ", 1)}
	if !reflect.DeepEqual(codex, two) {
		t.Errorf("the Codex hooks: %v, want %v", codex, two)
	}
	// Codex runs hooks in PowerShell on Windows, so each has a line of its own for that.
	hooksDoc := decode(t, readFile(t, dir, codexHooksPath))
	for event, sub := range map[string]string{"SessionStart": "session-start", "PostToolUse": "file", "Stop": "stop", "SessionEnd": "session-end"} {
		want := "if (Get-Command bycatch -ErrorAction SilentlyContinue) { bycatch hook " + sub + " --harness codex }; exit 0"
		if got := dig(t, hooksDoc, "hooks", event, 0, "hooks", 0, "commandWindows"); got != want {
			t.Errorf("%s on Windows: %v, want %q", event, got, want)
		}
	}
	if tools := dig(t, hooksDoc, "hooks", "PostToolUse", 0, "matcher"); tools != "apply_patch" {
		t.Errorf("the hook on a file runs in Codex after %v", tools)
	}
	if s := readFile(t, dir, claudeSettingsPath) + readFile(t, plain, codexHooksPath); strings.Contains(s, "commandWindows") {
		t.Error("a line for Windows stands where it does not belong")
	}
	if next := strings.Join(res.Next, "\n"); !strings.Contains(next, "review the four hooks with /hooks") {
		t.Errorf("the person is not told of the four hooks:\n%s", next)
	}
	// Of `sort` only the forms that send nothing are pre-allowed, in the settings file and in the
	// Codex rules: sending an item can put text on GitHub, and init allows nothing that leaves the
	// machine. The person is told so, and how to allow it for themselves.
	if allow := strs(t, decode(t, readFile(t, dir, claudeSettingsPath)), "permissions", "allow"); containsString(allow, "Bash(bycatch sort *)") || !containsString(allow, "Bash(bycatch add *)") ||
		!containsString(allow, "Bash(bycatch sort)") || !containsString(allow, "Bash(bycatch sort --ask *)") {
		t.Errorf("the allow rules: %v", allow)
	}
	if s := readFile(t, dir, codexRulesPath()); strings.Contains(s, `"sort"]`) || strings.Contains(s, "--send") || !strings.Contains(s, `"sort", "--ask"]`) {
		t.Errorf("the Codex rule file:\n%s", s)
	}
	told := false
	for _, step := range res.Next {
		if strings.HasPrefix(step, "`bycatch sort ID --send` asks before it runs") {
			told = strings.Contains(step, `"Bash(bycatch sort *)"`) && strings.Contains(step, "settings of your own") && !strings.Contains(step, "\n")
		}
	}
	if !told {
		t.Errorf("the person is not told that sort asks and how to allow it:\n%s", strings.Join(res.Next, "\n"))
	}
	// How to tell that the hooks run: by the leftovers, which every brief on the loop opens
	// with, and not by the backlog state, which is not there while the tracker is empty.
	if next := strings.Join(res.Next, "\n"); !strings.Contains(next, "If a new session shows no brief of leftovers, check that `bycatch` is on that PATH") || strings.Contains(next, "backlog state") {
		t.Errorf("how to tell that the hooks run on the loop:\n%s", next)
	}
	if next := strings.Join(install(t, Options{Root: repo(t, nil)}).Next, "\n"); !strings.Contains(next, "If a new session shows no backlog state, check that `bycatch` is on that PATH") {
		t.Errorf("how to tell that the hooks run without the loop:\n%s", next)
	}
	// A repository that is not on the loop hears nothing of it.
	for _, step := range install(t, Options{Root: repo(t, nil)}).Next {
		if strings.Contains(step, "sort") {
			t.Errorf("a repository that is not on the loop is told about sort: %s", step)
		}
	}

	// Safe to run again, with or without the option: nothing changes.
	before := tree(t, dir)
	for _, opts := range []Options{{Root: dir, Loop: true}, {Root: dir}} {
		res := install(t, opts)
		for _, a := range res.Actions {
			if a.Action != ActionUnchanged {
				t.Errorf("a second run (%+v) reports %s as %s", opts, a.Path, a.Action)
			}
		}
		sameTree(t, "after a second run", tree(t, dir), before)
	}
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// The rules file is the repository's own: one that is there is never rewritten, and its
// presence alone puts init into the loop's mode.
func TestRulesFileIsTheSwitchForInit(t *testing.T) {
	own := "[kinds.task]\nhome = \"agent\"\n"
	dir := repo(t, map[string]string{brand.RulesFile(): own})
	res := install(t, Options{Root: dir}) // no --loop: the file says it
	if got := readFile(t, dir, brand.RulesFile()); got != own {
		t.Errorf("the rules file was rewritten:\n%s", got)
	}
	for _, a := range res.Actions {
		if a.Path == brand.RulesFile() {
			t.Errorf("a run without --loop reports the rules file: %+v", a)
		}
	}
	if readFile(t, dir, claudeSkillPath()) != loopSkillFor(nil) {
		t.Error("a repository with the rules file did not get the skill of the loop")
	}
	if hooks := loopHookCommands(t, readFile(t, dir, claudeSettingsPath)); len(hooks["Stop"]) != 1 {
		t.Errorf("a repository with the rules file did not get the stop hook: %v", hooks)
	}
	// With --loop the file that is there is reported and left.
	res = install(t, Options{Root: dir, Loop: true})
	if a := action(t, res, brand.RulesFile()); a.Action != ActionUnchanged || readFile(t, dir, brand.RulesFile()) != own {
		t.Errorf("--loop over a rules file of the repository's own: %+v", a)
	}
}

// The block in AGENTS.md follows the rules file like the skill and the hooks do: with the
// file it is the loop's, without it the tracker's. The one is replaced by the other in
// place, and the repository's own text around it stays.
func TestAgentsBlockFollowsTheRulesFile(t *testing.T) {
	if LoopAgentsBlock() == AgentsBlock() {
		t.Error("the two blocks are the same text")
	}
	around := func(block string) string { return "# Agents\n\nUse tabs.\n\n" + block + "\n\n## More\n" }
	for _, tt := range []struct {
		name        string
		rules, loop bool
		want, other string
	}{
		{"no rules file", false, false, AgentsBlock(), LoopAgentsBlock()},
		{"a rules file", true, false, LoopAgentsBlock(), AgentsBlock()},
		{"--loop", false, true, LoopAgentsBlock(), AgentsBlock()},
		{"--loop over a rules file", true, true, LoopAgentsBlock(), AgentsBlock()},
	} {
		t.Run(tt.name, func(t *testing.T) {
			for before, after := range map[string]string{
				"":               tt.want + "\n",
				around(tt.other): around(tt.want),
			} {
				files := map[string]string{}
				if before != "" {
					files[agentsPath] = before
				}
				if tt.rules {
					files[brand.RulesFile()] = rulestest.Chosen()
				}
				dir := repo(t, files)
				install(t, Options{Root: dir, Loop: tt.loop})
				if got := readFile(t, dir, agentsPath); got != after {
					t.Errorf("AGENTS.md:\n%s\nwant:\n%s", got, after)
				}
			}
		})
	}

	// Where init does not write the file, the text it hands over is the same choice.
	t.Run("handed over to finish by hand", func(t *testing.T) {
		dir := repo(t, map[string]string{brand.RulesFile(): rulestest.Chosen()})
		link(t, dir, "../outside.md", agentsPath)
		a := action(t, install(t, Options{Root: dir}), agentsPath)
		if a.Action != ActionSkipped || !strings.HasSuffix(a.Note, "\n"+LoopAgentsBlock()) {
			t.Errorf("AGENTS.md reported as %+v, want the loop's block to add by hand", a)
		}
	})
}

// This repository uses its own setup, and what init wrote into it is committed. A session
// here reads these files, so they follow the templates: after a change to one, build the
// command and run `init` at the top of the repository.
func TestThisRepositoryHasTheTextsOfInit(t *testing.T) {
	root := moduleRoot(t)
	if _, err := os.Stat(filepath.Join(root, brand.FormerProjectFile())); err == nil {
		// Its sessions need the files of the former name until the first release under the new
		// one is installed. Then `init` runs here, and this check counts again.
		t.Skip("this repository is still set up under the former name")
	}
	skill, block := SkillText(), AgentsBlock()
	if _, err := os.Stat(filepath.Join(root, brand.RulesFile())); err == nil {
		r, err := rules.Load(root)
		if err != nil {
			t.Fatal(err)
		}
		skill, block = loopSkillFor(r), loopAgentsBlockFor(r)
	}
	for _, p := range []string{claudeSkillPath(), codexSkillPath()} {
		if readFile(t, root, p) != skill {
			t.Errorf("%s is not what init writes here; build the command and run `init`", p)
		}
	}
	agents := readFile(t, root, agentsPath)
	if out, _, err := addBlock(agents, block); err != nil || out != agents {
		t.Errorf("the block in %s is not what init writes here (%v); build the command and run `init`:\n%s", agentsPath, err, agents)
	}
}

// A repository that used the tracker goes on the loop by one more run, and back by
// deleting the rules file and running again; --remove takes out everything init wrote,
// the stop hook included, and leaves the rules file, which is the repository's.
func TestSwitchingToTheLoopAndBack(t *testing.T) {
	dir := repo(t, nil)
	install(t, Options{Root: dir})
	v1 := tree(t, dir)
	if readFile(t, dir, claudeSkillPath()) != SkillText() || len(loopHookCommands(t, readFile(t, dir, claudeSettingsPath))) != 2 {
		t.Fatal("a plain install is not the tracker's setup")
	}

	res := install(t, Options{Root: dir, Loop: true})
	got := actions(res)
	for path, want := range map[string]string{
		brand.RulesFile():  ActionCreated,
		claudeSkillPath():  ActionUpdated,
		codexSkillPath():   ActionUpdated,
		claudeSettingsPath: ActionUpdated,
		codexHooksPath:     ActionUpdated,
		agentsPath:         ActionUpdated,
	} {
		if got[path] != want {
			t.Errorf("going on the loop: %s is %s, want %s", path, got[path], want)
		}
	}
	// The two hooks that were there are there once, not twice.
	hooks := loopHookCommands(t, readFile(t, dir, claudeSettingsPath))
	if len(hooks["SessionStart"]) != 1 || len(hooks["SessionEnd"]) != 1 || len(hooks["Stop"]) != 1 {
		t.Errorf("the hooks after the switch: %v", hooks)
	}

	// --remove: everything init wrote goes, the rules file stays.
	rm := remove(t, Options{Root: dir})
	left := tree(t, dir)
	if len(left) != 1 || left[brand.RulesFile()] != rules.Preset() {
		t.Errorf("after --remove the repository holds %v; want the rules file alone", keysOf(left))
	}
	for _, a := range rm.Actions {
		if a.Path == brand.RulesFile() {
			t.Errorf("--remove reports the rules file: %+v", a)
		}
	}

	// Back to the tracker: without the rules file a run writes the tracker's setup.
	dir2 := repo(t, nil)
	install(t, Options{Root: dir2, Loop: true})
	if err := os.Remove(filepath.Join(dir2, brand.RulesFile())); err != nil {
		t.Fatal(err)
	}
	install(t, Options{Root: dir2})
	if readFile(t, dir2, claudeSkillPath()) != SkillText() || readFile(t, dir2, agentsPath) != AgentsBlock()+"\n" {
		t.Error("without the rules file the skill and the block are not the tracker's again")
	}
	// The stop hook stays in the settings: init adds entries and takes none out on an
	// install. Without the rules file it does nothing, and --remove takes it out.
	if hooks := loopHookCommands(t, readFile(t, dir2, claudeSettingsPath)); len(hooks["Stop"]) != 1 {
		t.Errorf("the hooks after going back: %v", hooks)
	}
	remove(t, Options{Root: dir2})
	if left := tree(t, dir2); len(left) != 0 {
		t.Errorf("after --remove the repository holds %v", keysOf(left))
	}
	_ = v1
}

func keysOf(m map[string]string) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

// The rules file is not written through a link, like every file init owns.
func TestRulesFileThroughALinkIsSkipped(t *testing.T) {
	dir := repo(t, map[string]string{"elsewhere.toml": "x = 1\n"})
	link(t, dir, "elsewhere.toml", brand.RulesFile())
	res := install(t, Options{Root: dir, Loop: true})
	a := action(t, res, brand.RulesFile())
	if a.Action != ActionSkipped || !strings.Contains(a.Note, "not on the loop") {
		t.Errorf("a rules file that is a link: %+v", a)
	}
	if readFile(t, dir, "elsewhere.toml") != "x = 1\n" {
		t.Error("the file behind the link was written")
	}
	if readFile(t, dir, claudeSkillPath()) != SkillText() {
		t.Error("the repository got the skill of the loop without being on it")
	}
}

// A rule for `sort` in the repository's shared settings allows it for everyone who opens
// the repository, which is what init itself does not do: `sort --send` can put an item
// on GitHub. Such a rule is a person's entry, so init leaves it where it is, names it in
// its report, on install and on remove, and does not say that `sort` asks.
func TestSortRuleInSharedSettingsIsNamed(t *testing.T) {
	const named = "this file also lets `bycatch sort` run without a prompt for everyone who opens the repository"
	settings := `{"permissions": {"allow": ["Bash(bycatch sort *)", "Bash(bycatch sort:*)", "Bash(bycatch s*)", "Bash(bycatch sort B-3 --done)", "Bash(bycatchx sort *)", "Bash(bycatch serve *)", "Bash(npm run test:*)"]}}` + "\n"
	dir := repo(t, map[string]string{".claude/settings.json": settings, brand.RulesFile(): rulestest.Chosen()})
	res := install(t, Options{Root: dir})
	a := action(t, res, claudeSettingsPath)
	if a.Action != ActionUpdated || !strings.Contains(a.Note, named) || !strings.Contains(a.Note, "move it to settings of your own") {
		t.Fatalf("settings.json reported as %+v, want a note that names the rules for sort", a)
	}
	for _, want := range []string{`"Bash(bycatch sort *)"`, `"Bash(bycatch sort:*)"`, `"Bash(bycatch s*)"`} {
		if !strings.Contains(a.Note, want) {
			t.Errorf("the note does not name %s: %s", want, a.Note)
		}
	}
	// One command line that a person read, another program's rule and the rule of another
	// command are not meant.
	for _, not := range []string{"B-3", `"Bash(bycatch sort)"`, "--ask", "bycatchx", "bycatch serve", "npm"} {
		if strings.Contains(a.Note, not) {
			t.Errorf("the note names %s: %s", not, a.Note)
		}
	}
	// Nothing was taken out: the rules are a person's.
	allow := strs(t, decode(t, readFile(t, dir, claudeSettingsPath)), "permissions", "allow")
	for _, rule := range []string{"Bash(bycatch sort *)", "Bash(bycatch sort:*)", "Bash(bycatch s*)", "Bash(bycatch sort B-3 --done)"} {
		if !containsString(allow, rule) {
			t.Errorf("init took out %q", rule)
		}
	}
	// The last lines do not say that sort asks; they say that it does not, and what to do.
	said := false
	for _, step := range res.Next {
		if strings.Contains(step, "asks before it runs") {
			t.Errorf("init says that sort asks, in a repository whose settings allow it: %s", step)
		}
		if strings.HasPrefix(step, "`bycatch sort` runs without a prompt for everyone who opens this repository") && strings.Contains(step, claudeSettingsPath) {
			said = true
		}
	}
	if !said {
		t.Errorf("init does not say that sort runs unasked here:\n%s", strings.Join(res.Next, "\n"))
	}
	// The note is about the file: a run that changes nothing repeats it, and removal,
	// which leaves the rules, says that they are still there.
	if again := action(t, install(t, Options{Root: dir}), claudeSettingsPath); again.Action != ActionUnchanged || again.Note != a.Note {
		t.Errorf("a second install reports %+v", again)
	}
	gone := action(t, remove(t, Options{Root: dir}), claudeSettingsPath)
	if gone.Action != ActionUpdated || !strings.Contains(gone.Note, named) || !strings.Contains(gone.Note, `"Bash(bycatch sort *)"`) {
		t.Errorf("remove reports %+v, want the same kind of note", gone)
	}
	if got := readFile(t, dir, claudeSettingsPath); got != settings {
		t.Errorf("after remove the file is not what it was:\n%s", got)
	}

	// A repository that is not on the loop is told about the rule in the file's note all
	// the same, and gets no line about sort among its last ones.
	off := repo(t, map[string]string{".claude/settings.json": `{"permissions": {"allow": ["Bash(bycatch sort *)"]}}` + "\n"})
	res = install(t, Options{Root: off})
	if a := action(t, res, claudeSettingsPath); !strings.Contains(a.Note, named) {
		t.Errorf("without the rules file the note is missing: %+v", a)
	}
	for _, step := range res.Next {
		if strings.Contains(step, "sort") {
			t.Errorf("a repository that is not on the loop gets a step about sort: %s", step)
		}
	}
	// A rule for the command as a whole covers sort too. It is named once, as the wider
	// grant it is, and not a second time for sort; a file with no such rule gets no note.
	whole := repo(t, map[string]string{".claude/settings.json": `{"permissions": {"allow": ["Bash(bycatch *)"]}}` + "\n"})
	if a := action(t, install(t, Options{Root: whole}), claudeSettingsPath); strings.Contains(a.Note, named) || !strings.Contains(a.Note, "grants more than") {
		t.Errorf("a rule for the whole command: %+v", a)
	}
	if a := action(t, install(t, Options{Root: repo(t, nil), Loop: true}), claudeSettingsPath); strings.Contains(a.Note, named) {
		t.Errorf("a new settings file gets the note: %+v", a)
	}
}

func TestAllowsSort(t *testing.T) {
	for rule, want := range map[string]bool{
		"Bash(bycatch sort *)":          true,
		"Bash(bycatch sort:*)":          true,
		"Bash(bycatch sort*)":           true,
		"Bash(bycatch s*)":              true,
		"Bash(bycatch so*)":             true,
		"Bash(bycatch sort B-3 *)":      true,
		"Bash(bycatch sort * --send *)": true,
		"Bash( bycatch sort * )":        true,
		"Bash(bycatch sort)":            false, // the bare list: one command line, read before it was allowed
		"Bash(bycatch sort B-3 --done)": false,
		"PowerShell(bycatch sort *)":    true,
		"PowerShell(Bycatch Sort:*)":    true,
		"PowerShell(bycatch sort)":      false,
		"PowerShell(bycatch *)":         false,
		"Bash(bycatch *)":               false, // the command as a whole: a wider grant, named as one
		"Bash(bycatch:*)":               false,
		"Bash":                          false,
		"Bash(bycatch show *)":          false,
		"Bash(bycatch serve *)":         false,
		"Bash(bycatch sorted *)":        false,
		"Bash(bycatchx sort *)":         false,
		"Bash(sort *)":                  false,
		"Read(bycatch sort *)":          false,
		"Bash(bycatch sort *":           false,
		"":                              false,
	} {
		if got := allowsSort(rule); got != want {
			t.Errorf("allowsSort(%q) = %v, want %v", rule, got, want)
		}
	}
}

// The skill says what holds in its repository (issue 40): with details kept quietly it names the
// way to make one, and otherwise it does not. Every wording fits the screen.
func TestLoopSkillFollowsTheSettings(t *testing.T) {
	preset := &rules.Rules{Details: rules.DetailsQuiet, Changes: rules.ChangesItem}
	if loopSkillFor(preset) != LoopSkillText() || loopAgentsBlockFor(preset) != LoopAgentsBlock() {
		t.Error("the preset's texts are not those of its settings")
	}
	before := &rules.Rules{Details: rules.DetailsEntry, Changes: rules.ChangesOff}
	if loopSkillFor(nil) != loopSkillFor(before) || loopAgentsBlockFor(nil) != loopAgentsBlockFor(before) {
		t.Error("a file that leaves the settings out does not go on as it was")
	}
	for i := range len(rules.Details) * len(rules.Changes) * 2 {
		details, changes, ask := rules.Details[i/2%len(rules.Details)], rules.Changes[i/2/len(rules.Details)], i%2 == 1
		{
			r := &rules.Rules{Details: details, Changes: changes, Kinds: []rules.Kind{{Name: "task", AskFirst: ask}}}
			text := loopSkillFor(r)
			if got := strings.Contains(text, "sort ID ID --yes --by NAME"); got != ask {
				t.Errorf("%s, %s: the skill says how to pass a yes on: %v, want %v", details, changes, got, ask)
			}
			if got := strings.Contains(text, "--under"); got != (details == rules.DetailsQuiet) {
				t.Errorf("%s: the skill names --under: %v", details, got)
			}
			if got := strings.Contains(text, "and its change name"); got != (changes != rules.ChangesOff) {
				t.Errorf("%s, %s: the skill speaks of the change: %v", details, changes, got)
			}
			if got := strings.Contains(text, "name it by number and title: nobody knows"); got != (changes != rules.ChangesOff) {
				t.Errorf("%s, %s: the skill says how to name an item to a person: %v", details, changes, got)
			}
			for _, behind := range []string{rules.LeftBehindRepository, rules.LeftBehindOff} {
				r.LeftBehind = behind
				if got := strings.Contains(loopAgentsBlockFor(r), "prime --change"); got != r.TellsReaders() {
					t.Errorf("left_behind = %s: the block speaks of the comment: %v", behind, got)
				}
			}
			if n := utf8.RuneCountInString(loopAgentsBlockFor(r)); n > 1200 {
				t.Errorf("%s: the block has %d characters", changes, n)
			}
			_, body, _ := strings.Cut(strings.TrimPrefix(text, "---\n"), "\n---\n\n")
			lines := strings.Split(strings.TrimSuffix(body, "\n"), "\n")
			if len(lines) > loopSkillLines {
				t.Errorf("%s, %s: %d lines", details, changes, len(lines))
			}
			for _, l := range lines {
				if utf8.RuneCountInString(l) > loopSkillColumns {
					t.Errorf("%s, %s: a line is too wide: %s", details, changes, l)
				}
			}
		}
	}
	// Changing the setting and running init again changes the skill.
	dir := repo(t, map[string]string{brand.RulesFile(): rulestest.Chosen()})
	install(t, Options{Root: dir})
	if readFile(t, dir, claudeSkillPath()) != LoopSkillText() {
		t.Error("init did not write the skill for details kept quietly")
	}
	text := strings.Replace(rulestest.Chosen(), `details = "quiet"`, `details = "drop"`, 1)
	if err := os.WriteFile(filepath.Join(dir, brand.RulesFile()), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	install(t, Options{Root: dir})
	if readFile(t, dir, claudeSkillPath()) != loopSkillFor(&rules.Rules{Details: rules.DetailsDrop, Changes: rules.ChangesItem}) {
		t.Error("init did not follow a changed setting")
	}
}

// Claude Code prefers PowerShell on Windows, where a rule for Bash says nothing. What runs without a
// prompt is the same in both, and so is what asks.
func TestLoopRulesHoldInBothShells(t *testing.T) {
	shells := map[string][]string{}
	for _, rule := range loopRules() {
		shell, command, _ := strings.Cut(rule, "(")
		shells[shell] = append(shells[shell], command)
	}
	if len(shells) != 2 || len(shells["Bash"]) != len(everydayCommands)+len(sortWays)+2 || !slices.Equal(shells["Bash"], shells["PowerShell"]) {
		t.Fatalf("the rules differ: %v", shells)
	}
	for _, command := range shells["PowerShell"] {
		if strings.Contains(command, "--send") || command == brand.Cmd("sort")+" *)" {
			t.Errorf("a send runs without a prompt: %s", command)
		}
	}

	before := "{\n  \"permissions\": {\"allow\": [\"PowerShell(git status)\"]}\n}\n"
	dir := repo(t, map[string]string{brand.RulesFile(): rulestest.Chosen(), claudeSettingsPath: before})
	install(t, Options{Root: dir, Harnesses: []Harness{Claude}})
	allow := strs(t, decode(t, readFile(t, dir, claudeSettingsPath)), "permissions", "allow")
	if !slices.Equal(allow, append([]string{"PowerShell(git status)"}, loopRules()...)) {
		t.Errorf("init wrote %v", allow)
	}
	remove(t, Options{Root: dir})
	if got := readFile(t, dir, claudeSettingsPath); got != before {
		t.Errorf("--remove left %s", got)
	}
}

// A person who forbids something in Bash has the PowerShell tool switched off by Claude Code on
// Windows. A deny rule for PowerShell in a settings file switches it on again, an allow rule does not
// (tried with 2.1.358). So nothing that Bycatch writes may be a rule of another kind.
func TestOnlyAllowRulesAreWritten(t *testing.T) {
	for name, e := range map[string]entries{
		"init":            claudeEntries(true, "mine-0001"),
		"init, loop":      claudeEntries(true, "mine-0001").onLoop(Claude),
		"setup":           computerClaudeEntries(true, false, false),
		"setup, a plugin": computerClaudeEntries(true, true, true),
	} {
		for _, l := range e.lists {
			rule := strings.HasPrefix(l.value, "Bash") || strings.HasPrefix(l.value, "PowerShell")
			if rule && !slices.Equal(l.path, allowPath) || l.path[0] == "permissions" && l.path[1] != "allow" {
				t.Errorf("%s writes %s into %v", name, l.value, l.path)
			}
		}
	}
}
