package setup

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/ostrenkiy/tq/internal/brand"
	"github.com/ostrenkiy/tq/internal/rules"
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
		"done":                           "`" + n + " sort ID --done`",
		"drop":                           "`" + n + " sort ID --drop`",
		"send":                           "`" + n + " sort ID --send --kind KIND --owner NAME`",
		"who the owner is":               "The owner is the person who answers for it",
		"how to choose a kind":           "## Choosing a kind",
		"the kind decides the home":      "The kind decides the home",
		"what has no adapter":            "`" + n + " sort ID --placed PATH --owner NAME`",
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
	for _, word := range []string{"claim", "groom", "handoff", "backlog"} {
		if strings.Contains(strings.ToLower(body), word) {
			t.Errorf("the skill of the loop speaks of %q, which belongs to the tracker", word)
		}
	}
}

// Every command line of the skill comes out of Mentions, where the command line's own
// test holds it against the real commands and flags.
func TestLoopSkillMentions(t *testing.T) {
	n := brand.Name
	want := []Mention{
		{MentionLoopSkill, n + ` add "TITLE" --why "REASON"`, "add", []string{"--why"}},
		{MentionLoopSkill, n + " sort ID --done", "sort", []string{"--done"}},
		{MentionLoopSkill, n + " sort ID --drop", "sort", []string{"--drop"}},
		{MentionLoopSkill, n + " sort ID --send --kind KIND --owner NAME", "sort", []string{"--send", "--kind", "--owner"}},
		{MentionLoopSkill, n + " sort ID --send --done-when TEXT", "sort", []string{"--send", "--done-when"}},
		{MentionLoopSkill, n + " sort ID --send --to DOC", "sort", []string{"--send", "--to"}},
		{MentionLoopSkill, n + " sort ID --placed PATH --owner NAME", "sort", []string{"--placed", "--owner"}},
		{MentionLoopSkill, n + " sort", "sort", nil},
		{MentionLoopSkill, n + " prime", "prime", nil},
		{MentionHooks, n + " hook stop --harness claude-code", "hook", []string{"--harness"}},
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
		if m.Source == MentionHooks && strings.Contains(m.Line, " stop ") && strings.Contains(m.Line, "codex") {
			t.Errorf("Codex has no stop hook in this slice: %q", m.Line)
		}
	}
}

// loopStopCommand is the stop hook as init writes it into the Claude Code settings.
const loopStopCommand = "command -v tq >/dev/null 2>&1 && tq hook stop --harness claude-code || true"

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
	if len(hooks) != 3 || !reflect.DeepEqual(hooks["Stop"], []string{loopStopCommand}) || len(hooks["SessionStart"]) != 1 || len(hooks["SessionEnd"]) != 1 {
		t.Errorf("the Claude Code hooks: %v", hooks)
	}
	if stop := dig(t, decode(t, readFile(t, dir, claudeSettingsPath)), "hooks", "Stop", 0, "hooks", 0, "timeout"); stop != float64(10) {
		t.Errorf("the stop hook's timeout is %v", stop)
	}
	// Codex keeps its two hooks: it has no stop hook in this slice.
	if codex := loopHookCommands(t, readFile(t, dir, codexHooksPath)); len(codex) != 2 || codex["Stop"] != nil {
		t.Errorf("the Codex hooks: %v", codex)
	}
	// `sort` is not pre-allowed, in the settings file or in the Codex rules: sending an
	// item can put text on GitHub, and init allows nothing that leaves the machine. The
	// person is told so, and how to allow it for themselves.
	if allow := strs(t, decode(t, readFile(t, dir, claudeSettingsPath)), "permissions", "allow"); containsString(allow, "Bash(tq sort *)") || !containsString(allow, "Bash(tq add *)") {
		t.Errorf("the allow rules: %v", allow)
	}
	if strings.Contains(readFile(t, dir, codexRulesPath()), `"sort"`) {
		t.Error("the Codex rule file allows sort")
	}
	told := false
	for _, step := range res.Next {
		if strings.HasPrefix(step, "`tq sort` asks before it runs") {
			told = strings.Contains(step, `"Bash(tq sort *)"`) && strings.Contains(step, "settings of your own") && !strings.Contains(step, "\n")
		}
	}
	if !told {
		t.Errorf("the person is not told that sort asks and how to allow it:\n%s", strings.Join(res.Next, "\n"))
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
	if readFile(t, dir, claudeSkillPath()) != LoopSkillText() {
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
		codexHooksPath:     ActionUnchanged,
		agentsPath:         ActionUnchanged,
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
	if readFile(t, dir2, claudeSkillPath()) != SkillText() {
		t.Error("without the rules file the skill is not the tracker's again")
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
	const named = "this file also lets `tq sort` run without a prompt for everyone who opens the repository"
	settings := `{"permissions": {"allow": ["Bash(tq sort *)", "Bash(tq sort:*)", "Bash(tq s*)", "Bash(tq sort B-3 --done)", "Bash(tq sort)", "Bash(tqx sort *)", "Bash(tq serve *)", "Bash(npm run test:*)"]}}` + "\n"
	dir := repo(t, map[string]string{".claude/settings.json": settings, brand.RulesFile(): rules.Preset()})
	res := install(t, Options{Root: dir})
	a := action(t, res, claudeSettingsPath)
	if a.Action != ActionUpdated || !strings.Contains(a.Note, named) || !strings.Contains(a.Note, "move it to settings of your own") {
		t.Fatalf("settings.json reported as %+v, want a note that names the rules for sort", a)
	}
	for _, want := range []string{`"Bash(tq sort *)"`, `"Bash(tq sort:*)"`, `"Bash(tq s*)"`} {
		if !strings.Contains(a.Note, want) {
			t.Errorf("the note does not name %s: %s", want, a.Note)
		}
	}
	// One command line that a person read, another program's rule and the rule of another
	// command are not meant.
	for _, not := range []string{"B-3", `"Bash(tq sort)"`, "tqx", "tq serve", "npm"} {
		if strings.Contains(a.Note, not) {
			t.Errorf("the note names %s: %s", not, a.Note)
		}
	}
	// Nothing was taken out: the rules are a person's.
	allow := strs(t, decode(t, readFile(t, dir, claudeSettingsPath)), "permissions", "allow")
	for _, rule := range []string{"Bash(tq sort *)", "Bash(tq sort:*)", "Bash(tq s*)", "Bash(tq sort B-3 --done)"} {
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
		if strings.HasPrefix(step, "`tq sort` runs without a prompt for everyone who opens this repository") && strings.Contains(step, claudeSettingsPath) {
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
	if gone.Action != ActionUpdated || !strings.Contains(gone.Note, named) || !strings.Contains(gone.Note, `"Bash(tq sort *)"`) {
		t.Errorf("remove reports %+v, want the same kind of note", gone)
	}
	if got := readFile(t, dir, claudeSettingsPath); got != settings {
		t.Errorf("after remove the file is not what it was:\n%s", got)
	}

	// A repository that is not on the loop is told about the rule in the file's note all
	// the same, and gets no line about sort among its last ones.
	off := repo(t, map[string]string{".claude/settings.json": `{"permissions": {"allow": ["Bash(tq sort *)"]}}` + "\n"})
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
	whole := repo(t, map[string]string{".claude/settings.json": `{"permissions": {"allow": ["Bash(tq *)"]}}` + "\n"})
	if a := action(t, install(t, Options{Root: whole}), claudeSettingsPath); strings.Contains(a.Note, named) || !strings.Contains(a.Note, "grants more than") {
		t.Errorf("a rule for the whole command: %+v", a)
	}
	if a := action(t, install(t, Options{Root: repo(t, nil), Loop: true}), claudeSettingsPath); strings.Contains(a.Note, named) {
		t.Errorf("a new settings file gets the note: %+v", a)
	}
}

func TestAllowsSort(t *testing.T) {
	for rule, want := range map[string]bool{
		"Bash(tq sort *)":          true,
		"Bash(tq sort:*)":          true,
		"Bash(tq sort*)":           true,
		"Bash(tq s*)":              true,
		"Bash(tq so*)":             true,
		"Bash(tq sort B-3 *)":      true,
		"Bash(tq sort * --send *)": true,
		"Bash( tq sort * )":        true,
		"Bash(tq sort)":            false, // the bare list: one command line, read before it was allowed
		"Bash(tq sort B-3 --done)": false,
		"Bash(tq *)":               false, // the command as a whole: a wider grant, named as one
		"Bash(tq:*)":               false,
		"Bash":                     false,
		"Bash(tq show *)":          false,
		"Bash(tq serve *)":         false,
		"Bash(tq sorted *)":        false,
		"Bash(tqx sort *)":         false,
		"Bash(sort *)":             false,
		"Read(tq sort *)":          false,
		"Bash(tq sort *":           false,
		"":                         false,
	} {
		if got := allowsSort(rule); got != want {
			t.Errorf("allowsSort(%q) = %v, want %v", rule, got, want)
		}
	}
}
