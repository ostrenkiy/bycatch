package setup

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/rules"
	"github.com/ostrenkiy/bycatch/internal/rules/rulestest"
)

// The screen the skill  has to fit: its body, without the frontmatter.
const (
	loopSkillLines   = 47
	loopSkillColumns = 90
)

// loopSkillParts splits the skill into its frontmatter values and its body.
func loopSkillParts(t *testing.T) (keys []string, values map[string]string, body string) {
	t.Helper()
	text := SkillText()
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
	text := SkillText()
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
		"why the buffer has to drain":    "has to drain",
		"what an own memory is not for":  "What the person says about the project goes here, not only into your own memory",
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
		t.Errorf("the skill  speaks of %q, which belongs to the tracker", word)
	}
}

// Every command line of the skill comes out of Mentions, where the command line's own
// test holds it against the real commands and flags.
func TestLoopSkillMentions(t *testing.T) {
	n := brand.Name
	want := []Mention{
		{MentionSkill, n + ` add "TITLE" --why "REASON"`, "add", []string{"--why"}},
		{MentionSkill, n + " sort --done ID", "sort", []string{"--done"}},
		{MentionSkill, n + " sort --drop ID", "sort", []string{"--drop"}},
		{MentionSkill, n + " sort ID --send --kind KIND --owner NAME", "sort", []string{"--send", "--kind", "--owner"}},
		{MentionSkill, n + " sort ID --send --done-when TEXT", "sort", []string{"--send", "--done-when"}},
		{MentionSkill, n + " sort ID --send --to DOC", "sort", []string{"--send", "--to"}},
		{MentionSkill, n + " sort ID --answer TEXT --owner NAME", "sort", []string{"--answer", "--owner"}},
		{MentionSkill, n + " sort ID --kind KIND", "sort", []string{"--kind"}},
		{MentionSkill, n + " sort ID --placed PATH --owner NAME", "sort", []string{"--placed", "--owner"}},
		{MentionSkill, n + " prime --mine", "prime", []string{"--mine"}},
		{MentionSkill, n + " prime --overview", "prime", []string{"--overview"}},
		{MentionSkill, n + " groom", "groom", nil},
		{MentionAgents, n + " add", "add", nil},
		{MentionAgents, n + " add --why", "add", []string{"--why"}},
		{MentionAgents, n + " sort", "sort", nil},
		{MentionAgents, n + " prime", "prime", nil},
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
		if m.Source == MentionSkill && m.Command == "" && m.Line != n {
			t.Errorf("a flag of the skill stands without its command: %q", m.Line)
		}
	}
}

// The words of the tracker, which neither text  uses: a session that reads of
// a backlog, of claims or of a ready queue beside the skill  has two
// instructions that disagree. Grooming is a word of both: `groom` says how to
// tidy what the project keeps (issue 43).
var trackerWords = regexp.MustCompile(`(?i)backlog|\bclaim|\bready\b|\bqueue\b|\bhand(ing)?[ -]?off\b`)

// The AGENTS.md block of a repository has the shape of the tracker's and
// passes the same lint: three short paragraphs between the markers, loaded into every
// session. It says what a leftover is, how one is noted and sorted, and where the brief
// comes from when no hook printed it.
func TestAgentsBlockText(t *testing.T) {
	block := AgentsBlock()
	lines := strings.Split(block, "\n")
	if lines[0] != brand.MarkerBegin() || lines[len(lines)-1] != brand.MarkerEnd() {
		t.Errorf("the block is not delimited by the marker lines:\n%s", block)
	}
	if blocks, err := findBlocks(block + "\n"); err != nil || len(blocks) != 1 {
		t.Errorf("the block does not read back as one block (%v)", err)
	}
	if len(lines) < 7 || len(lines) > 14 {
		t.Errorf("the block has %d lines, want about a dozen: it is loaded into every session", len(lines))
	}
	if n := utf8.RuneCountInString(block); n > 1400 {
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
		"what a leftover is":                     `worth keeping[^.]*no home yet`,
		"how one is noted, and when":             "`bycatch add` when it turns up",
		"that a reason is needed, and why":       "`--why`[^.]*because",
		"when to sort":                           "(?i)before the session stops[^.]*`bycatch sort`",
		"where the brief comes from, and why":    "If no brief [^.]*`bycatch prime`[^.]*without it[^.]*\\.",
		"where the rest is said":                 "`" + brand.SkillName() + "` skill",
		"what somebody without the program does": "command is not found[^.]*do not mention it",
		"where such a person finds things":       "`" + regexp.QuoteMeta(brand.RulesFile()) + "` names where",
		"what does not belong among the others":  regexp.QuoteMeta(phrase("boundary")),
	} {
		if !regexp.MustCompile(re).MatchString(inner) {
			t.Errorf("the block does not say %s (no match for %q):\n%s", what, re, inner)
		}
	}
}

// The block and the skill  can load side by side, so what both say they say in
// the same words, and the block sends nobody to a command the skill does not explain.
func TestLoopSkillAndAgentsBlockAgree(t *testing.T) {
	_, _, skill := loopSkillParts(t)
	block := AgentsBlock()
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
				t.Errorf("the %s  does not say %q", what, same)
			}
		}
	}
	explained := map[string]bool{}
	for _, m := range textMentions(MentionSkill, SkillText()) {
		explained[m.Command] = true
		for _, f := range m.Flags {
			explained[m.Command+" "+f] = true
		}
	}
	for _, m := range textMentions(MentionAgents, block) {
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
	hooks := harnessHooks(Codex)
	write(t, dir, codexHooksPath, formatJSON(entries{hooks: []hookEntry{hooks[0], hooks[3]}}.value()), 0o644)
	old := loopHookCommands(t, readFile(t, dir, codexHooksPath))
	install(t, Options{Root: dir})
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
		return action(t, install(t, Options{Root: dir, Harnesses: []Harness{Codex}}), codexHooksPath)
	}
	if a := run(codexInlineHooksConfig); a.Action != ActionSkipped || strings.Count(a.Note, "bycatch hook ") != 8 || !strings.Contains(a.Note, stop) {
		t.Errorf("none of ours is there: %+v", a)
	}
	hooks := harnessHooks(Codex)
	if a := run(inlineHooksSnippet([]hookEntry{hooks[0], hooks[3]})); a.Action != ActionSkipped || strings.Count(a.Note, "bycatch hook ") != 4 || !strings.Contains(a.Note, stop) {
		t.Errorf("the two older ones are there: %+v", a)
	}
	if a := run(inlineHooksSnippet(harnessHooks(Codex))); a.Action != ActionUnchanged {
		t.Errorf("all four are there: %+v", a)
	}
}

// What a repository gets: the rules file, the skill and the four hooks.
func TestInstall(t *testing.T) {
	dir := repo(t, nil)
	res := install(t, Options{Root: dir})

	if got := readFile(t, dir, brand.RulesFile()); got != rules.Preset() {
		t.Errorf("the rules file is not the preset:\n%s", got)
	}
	a := action(t, res, brand.RulesFile())
	if a.Action != ActionCreated || !strings.Contains(a.Note, "gives this repository its inbox") {
		t.Errorf("the rules file is reported as %+v", a)
	}
	for _, p := range []string{claudeSkillPath(), codexSkillPath()} {
		if readFile(t, dir, p) != SkillText() {
			t.Errorf("%s is not the skill ", p)
		}
	}

	hooks := loopHookCommands(t, readFile(t, dir, claudeSettingsPath))
	if len(hooks) != 4 || !reflect.DeepEqual(hooks["Stop"], []string{loopStopCommand}) || len(hooks["SessionStart"]) != 1 || len(hooks["SessionEnd"]) != 1 {
		t.Errorf("the Claude Code hooks: %v", hooks)
	}
	if stop := dig(t, decode(t, readFile(t, dir, claudeSettingsPath)), "hooks", "Stop", 0, "hooks", 0, "timeout"); stop != float64(10) {
		t.Errorf("the stop hook's timeout is %v", stop)
	}
	if tools := dig(t, decode(t, readFile(t, dir, claudeSettingsPath)), "hooks", "PostToolUse", 0, "matcher"); tools != "Read|Edit|Write|NotebookEdit|Bash|PowerShell" {
		t.Errorf("the hook on a file runs after %v", tools)
	}
	// Codex gets the same four.
	codex, want := loopHookCommands(t, readFile(t, dir, codexHooksPath)), map[string][]string{}
	for event, sub := range map[string]string{"SessionStart": "session-start", "PostToolUse": "file", "Stop": "stop", "SessionEnd": "session-end"} {
		want[event] = []string{"command -v bycatch >/dev/null 2>&1 && bycatch hook " + sub + " --harness codex || true"}
	}
	if !reflect.DeepEqual(codex, want) {
		t.Errorf("the Codex hooks: %v, want %v", codex, want)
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
	if s := readFile(t, dir, claudeSettingsPath); strings.Contains(s, "commandWindows") {
		t.Error("a line for Windows stands where it does not belong")
	}
	if next := strings.Join(res.Next, "\n"); !strings.Contains(next, "its four hooks. "+CodexTrust) {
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
	// How to tell that the hooks run: by the leftovers, which every brief opens with.
	if next := strings.Join(res.Next, "\n"); !strings.Contains(next, "If a new session shows no brief of leftovers, check that `bycatch` is on that PATH") {
		t.Errorf("how to tell that the hooks run:\n%s", next)
	}

	// Safe to run again: nothing changes.
	before := tree(t, dir)
	for _, a := range install(t, Options{Root: dir}).Actions {
		if a.Action != ActionUnchanged {
			t.Errorf("a second run reports %s as %s", a.Path, a.Action)
		}
	}
	sameTree(t, "after a second run", tree(t, dir), before)

	// Taking it out leaves the rules file, which is the repository's.
	if _, err := Remove(Options{Root: dir}); err != nil {
		t.Fatal(err)
	}
	sameTree(t, "after remove", tree(t, dir), map[string]string{brand.RulesFile(): rules.Preset()})
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// The rules file is the repository's own: one that is there is never rewritten, and what it says
// decides how the skill is worded.
func TestRulesFileOfTheRepositoryIsKept(t *testing.T) {
	own := "[kinds.task]\nhome = \"agent\"\n"
	dir := repo(t, map[string]string{brand.RulesFile(): own})
	res := install(t, Options{Root: dir})
	if a := action(t, res, brand.RulesFile()); a.Action != ActionUnchanged || readFile(t, dir, brand.RulesFile()) != own {
		t.Errorf("a rules file of the repository's own: %+v", a)
	}
	if readFile(t, dir, claudeSkillPath()) != skillFor(nil) {
		t.Error("the skill does not follow the rules file")
	}
	if hooks := loopHookCommands(t, readFile(t, dir, claudeSettingsPath)); len(hooks["Stop"]) != 1 {
		t.Errorf("the hooks: %v", hooks)
	}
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
		skill, block = skillFor(r), agentsBlockFor(r)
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
	res := install(t, Options{Root: dir})
	a := action(t, res, brand.RulesFile())
	if a.Action != ActionSkipped || !strings.Contains(a.Note, "has no inbox") {
		t.Errorf("a rules file that is a link: %+v", a)
	}
	if readFile(t, dir, "elsewhere.toml") != "x = 1\n" {
		t.Error("the file behind the link was written")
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

	// A rule for the command as a whole covers sort too. It is named once, as the wider
	// grant it is, and not a second time for sort; a file with no such rule gets no note.
	whole := repo(t, map[string]string{".claude/settings.json": `{"permissions": {"allow": ["Bash(bycatch *)"]}}` + "\n"})
	if a := action(t, install(t, Options{Root: whole}), claudeSettingsPath); strings.Contains(a.Note, named) || !strings.Contains(a.Note, "grants more than") {
		t.Errorf("a rule for the whole command: %+v", a)
	}
	if a := action(t, install(t, Options{Root: repo(t, nil)}), claudeSettingsPath); strings.Contains(a.Note, named) {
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
	if skillFor(preset) != SkillText() || agentsBlockFor(preset) != AgentsBlock() {
		t.Error("the preset's texts are not those of its settings")
	}
	before := &rules.Rules{Details: rules.DetailsEntry, Changes: rules.ChangesOff}
	if skillFor(nil) != skillFor(before) || agentsBlockFor(nil) != agentsBlockFor(before) {
		t.Error("a file that leaves the settings out does not go on as it was")
	}
	for i := range len(rules.Details) * len(rules.Changes) * 2 {
		details, changes, ask := rules.Details[i/2%len(rules.Details)], rules.Changes[i/2/len(rules.Details)], i%2 == 1
		{
			r := &rules.Rules{Details: details, Changes: changes, Kinds: []rules.Kind{{Name: "task", AskFirst: ask}}}
			text := skillFor(r)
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
				if got := strings.Contains(agentsBlockFor(r), "prime --change"); got != r.TellsReaders() {
					t.Errorf("left_behind = %s: the block speaks of the comment: %v", behind, got)
				}
			}
			if n := utf8.RuneCountInString(agentsBlockFor(r)); n > 1400 {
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
	if readFile(t, dir, claudeSkillPath()) != SkillText() {
		t.Error("init did not write the skill for details kept quietly")
	}
	text := strings.Replace(rulestest.Chosen(), `details = "quiet"`, `details = "drop"`, 1)
	if err := os.WriteFile(filepath.Join(dir, brand.RulesFile()), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	install(t, Options{Root: dir})
	if readFile(t, dir, claudeSkillPath()) != skillFor(&rules.Rules{Details: rules.DetailsDrop, Changes: rules.ChangesItem}) {
		t.Error("init did not follow a changed setting")
	}
}

// A person who forbids something in Bash has the PowerShell tool switched off by Claude Code on
// Windows. Any rule for PowerShell switches it on again, an allow rule too, and what was forbidden
// runs there (docs/decisions/2026-12-25-no-rules-for-powershell.md).
func TestNoRuleForPowerShell(t *testing.T) {
	for name, e := range map[string]entries{
		"init":            claudeEntries(true, "mine-0001"),
		"setup":           computerClaudeEntries(true, false, false),
		"setup, a plugin": computerClaudeEntries(true, true, true),
	} {
		for _, l := range e.lists {
			if strings.Contains(l.value, "PowerShell") || l.path[0] == "permissions" && l.path[1] != "allow" {
				t.Errorf("%s writes %s into %v", name, l.value, l.path)
			}
		}
	}
	if strings.Contains(SetupSkillText(), "PowerShell(") {
		t.Error("the plugin's setup skill has a rule for PowerShell")
	}
}
