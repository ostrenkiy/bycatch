package setup

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/BurntSushi/toml"

	"github.com/ostrenkiy/bycatch/internal/brand"
)

// skillParts splits the skill into its frontmatter lines and its body.
func skillParts(t *testing.T) (front []string, body string) {
	t.Helper()
	lines := strings.Split(strings.TrimSuffix(SkillText(), "\n"), "\n")
	if lines[0] != "---" {
		t.Fatalf("the skill does not open with ---; both harnesses read frontmatter only from the first line")
	}
	for i := 1; i < len(lines); i++ {
		if lines[i] == "---" {
			return lines[1:i], strings.Join(lines[i+1:], "\n")
		}
	}
	t.Fatal("the frontmatter is not closed")
	return nil, ""
}

func frontmatter(t *testing.T) (keys []string, values map[string]string) {
	t.Helper()
	front, _ := skillParts(t)
	values = map[string]string{}
	for _, line := range front {
		key, value, ok := strings.Cut(line, ": ")
		if !ok {
			t.Fatalf("frontmatter line is not `key: value`: %q", line)
		}
		keys = append(keys, key)
		values[key] = value
	}
	return keys, values
}

// SPEC "Done when" 9 and DESIGN section 9: one file, at most 60 lines, frontmatter name
// and description only.
func TestSkillShape(t *testing.T) {
	text := SkillText()
	if !strings.HasSuffix(text, "\n") || strings.HasSuffix(text, "\n\n") {
		t.Error("the skill should end with exactly one newline")
	}
	if n := strings.Count(text, "\n"); n > 60 {
		t.Errorf("the skill has %d lines, more than 60", n)
	}
	// Under 5,000 tokens is the published ceiling for a skill body; this is far below
	// it, and a text that doubles in size should be a decision, not drift.
	if n := utf8.RuneCountInString(text); n > 6000 {
		t.Errorf("the skill has %d characters; it is loaded whole and stays in context", n)
	}

	keys, values := frontmatter(t)
	if !reflect.DeepEqual(keys, []string{"name", "description"}) {
		t.Errorf("frontmatter keys %v, want name and description only: other keys are not portable, and some make Claude Code ask before loading the skill", keys)
	}
	name := values["name"]
	if name != brand.SkillName() {
		t.Errorf("name %q, want %q", name, brand.SkillName())
	}
	// The Agent Skills standard: lower case, digits and single hyphens, at most 64
	// characters, equal to the directory name.
	if !regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`).MatchString(name) || len(name) > 64 {
		t.Errorf("name %q is not a valid skill name", name)
	}
	for _, p := range []string{claudeSkillPath(), codexSkillPath()} {
		if filepath.Base(filepath.Dir(p)) != name {
			t.Errorf("%s: the directory is not named after the skill", p)
		}
	}
}

// The description is what both harnesses match a task against: third person, what the
// skill is and when it applies, with a boundary, under 1,024 characters.
func TestSkillDescription(t *testing.T) {
	_, values := frontmatter(t)
	d := values["description"]
	if n := utf8.RuneCountInString(d); n == 0 || n >= 1024 {
		t.Errorf("description has %d characters, want 1 to 1023", n)
	}
	for _, want := range []struct{ re, why string }{
		{`(?i)^.{0,120}\bbacklog\b`, "the key term comes early, since listings cut descriptions short"},
		{`\bUse when\b`, "it says when it applies"},
		{`\bNot for\b`, "it states its boundary"},
		{`to-do tool`, "the boundary is the session's own step list"},
		{`(?i)follow-up`, "it covers out-of-scope findings"},
		{`(?i)unfinished|before a task is finished`, "it covers stopping early"},
		{`(?i)\bperson\b`, "it covers questions for a person"},
	} {
		if !regexp.MustCompile(want.re).MatchString(d) {
			t.Errorf("description does not match %q (%s):\n%s", want.re, want.why, d)
		}
	}
	// It goes into the system prompt of every session, so it describes; it does not
	// address anyone.
	if m := regexp.MustCompile(`(?i)\b(I|we|you|your|yours|our|my)\b`).FindString(d); m != "" {
		t.Errorf("description is not in the third person: %q", m)
	}
	// A plain YAML scalar: strict parsers in other tools reject what a lenient one lets by.
	if strings.Contains(d, ": ") || strings.Contains(d, " #") || strings.ContainsAny(d, "<>\n\t") || strings.ContainsAny(d[:1], "\"'[]{}>|*&!%@`#-?:,") {
		t.Errorf("description is not safe as an unquoted YAML value:\n%s", d)
	}
	// One line each: Codex folds a value onto one line anyway, and a folded YAML scalar
	// is one more thing for parsers to disagree about.
	if front, _ := skillParts(t); len(front) != 2 {
		t.Errorf("the frontmatter has %d lines, want one for the name and one for the description", len(front))
	}
}

// What the spec says the skill must cover, each with a reason.
func TestSkillCovers(t *testing.T) {
	_, body := skillParts(t)
	for _, want := range []struct{ re, what string }{
		{`lost or stuck`, "the boundary test"},
		{`to-do tool`, "what stays out of the backlog"},
		{`(?i)a brief for a session with no memory`, "the brief shape of a task"},
		{"`--why`", "the reason and context of a task"},
		{"`--done-when`", "checkable criteria"},
		{`(?i)follow-up is worth filing when`, "when a follow-up is worth filing"},
		{"`bycatch ask`[^.]*only a person", "when to ask a person"},
		{"(?i)clean when `bycatch groom` reports nothing to fix", "what a clean backlog means"},
		{`needs different context, can run in parallel, or will not fit in this session`, "when splitting or delegating is worthwhile"},
		{"`bycatch prime`", "where the state block comes from"},
		{"`bycatch claim --next`", "taking work"},
		{"`bycatch note --handoff`", "handing off"},
		{"`bycatch done`", "closing"},
		{"`bycatch --help`", "where the syntax is"},
	} {
		if !regexp.MustCompile(want.re).MatchString(body) {
			t.Errorf("the skill does not cover %s (no match for %q)", want.what, want.re)
		}
	}
	// "State goals and reasons": a guideline without its reason is a rule to follow
	// blindly. Count the places where the text gives one.
	reasons := regexp.MustCompile(`(?i)\b(because|since|so that|otherwise|without it|which is)\b|, so\b`).FindAllString(body, -1)
	if len(reasons) < 10 {
		t.Errorf("the skill gives a reason in only %d places", len(reasons))
	}
}

// lintRule is a pattern the texts must not match. The patterns restate the published
// audit signals for prompts and skills; each id says which habit it catches.
type lintRule struct {
	id      string
	re      *regexp.Regexp
	scopes  string // S skill body, D description, A AGENTS.md block
	allowed []string
}

var lintRules = []lintRule{
	{id: "emphasis in capitals", scopes: "SDA", re: regexp.MustCompile(`\b(MUST|NEVER|ALWAYS|CRITICAL|IMPORTANT|REQUIRED|MANDATORY|NOTE|WARNING)\b`)},
	{id: "all-caps word", scopes: "SDA", re: regexp.MustCompile(`\b[A-Z]{4,}\b`), allowed: []string{"AGENTS", "SKILL", "JSON", "PATH", "TOML", "HTTP"}},
	{id: "emphasis word", scopes: "SDA", re: regexp.MustCompile(`(?i)\b(must|always|never|important|importantly|critical|critically|crucial|mandatory|absolutely|strictly|extremely|essential|vital|at all costs|under no circumstances)\b`)},
	{id: "bold or exclamation", scopes: "SDA", re: regexp.MustCompile(`\*\*|__|!`)},
	{id: "generic call for effort", scopes: "SDA", re: regexp.MustCompile(`(?i)\b(be|stay) (extra|very|especially|really) (careful|cautious|thorough)\b|\bbe thorough\b|\b(do not|don't) be lazy\b|\b(do not|don't) (stop|give up) early\b|\btry (very |really )?hard\b|\bkeep going\b`)},
	{id: "hedged requirement", scopes: "SA", re: regexp.MustCompile(`(?i)\b(try to|if possible|ideally|where possible|when possible)\b`)},
	{id: "claim about the reader", scopes: "SA", re: regexp.MustCompile(`(?i)\byou (tend to|often|sometimes|usually)\b|\b(do not|don't) be too \w+`)},
	{id: "reasoning scaffold", scopes: "SDA", re: regexp.MustCompile(`(?i)step[- ]by[- ]step|take a deep breath|\bthink (hard|harder|less|carefully|deeply)\b|\b(do not|don't) overthink\b|\b(show|write out|write down|explain) (all of )?your (reasoning|thinking|work|working)\b|<(scratchpad|thinking|brainstorm)>`)},
	{id: "numbered required sequence", scopes: "SA", re: regexp.MustCompile(`(?im)^\s*(step|phase) \d+\b|^\s*\d+[.)]\s|\b(first|then|next|finally),? (run|do|call|execute)\b|\bfollow these steps\b|\bin (this|the following) order\b`)},
	{id: "repetition", scopes: "SA", re: regexp.MustCompile(`(?i)\b(remember,|again,|once again|as (stated|mentioned|noted) (above|earlier))`)},
	{id: "verification ritual", scopes: "SA", re: regexp.MustCompile(`(?i)double-?check|re-?verify|verify (twice|again|your work)|check your work`)},
	{id: "delegation mandate", scopes: "SA", re: regexp.MustCompile(`(?i)\b(by default|every time)\b[^.\n]{0,60}\b(sub-?agents?|delegat\w*|spawn\w*)\b|\b(sub-?agents?|delegat\w*|spawn\w*)\b[^.\n]{0,60}\b(by default|every time)\b|\bfan(s|ning)? out\b|\b(orchestrator|lead|coordinator) (does not|doesn't) (write|edit|code|implement)\b`)},
	{id: "role or persona", scopes: "SDA", re: regexp.MustCompile(`(?im)\byou are (a|an|the)\b|\bact as (a|an|the)\b|\byour role\b|\bpersonas?\b|\bas (a|an) (senior|expert|world-class|seasoned)\b|\b(the|a) (planner|reviewer|orchestrator|coordinator|manager|worker) (agent|role)\b`)},
	{id: "second person", scopes: "SDA", re: regexp.MustCompile(`(?i)\byou(r|rs|rself)?\b`)},
	{id: "invented limit", scopes: "SA", re: regexp.MustCompile(`(?i)\b(only )?have (only |about |around )?\d[\d,.]*k? (more )?(seconds?|minutes?|tokens)\b|\brun(ning)? (out of|low on) (time|context|tokens)\b`)},
	{id: "cadence or cap", scopes: "SA", re: regexp.MustCompile(`(?i)\bevery \d+ (tool calls|messages|turns)\b|\bat most \d+ (words|sentences|bullets)\b`)},
	{id: "pinned model, date or history", scopes: "SDA", re: regexp.MustCompile(`(?i)\b(claude|opus|sonnet|haiku|fable|gpt|codex)\b|\b20\d\d-\d\d-\d\d\b|\bPR #?\d+\b|\b(no longer|used to|previously)\b`)},
	{id: "volatile specifics", scopes: "SDA", re: regexp.MustCompile(`/Users/|/home/|~/|\bv?\d+\.\d+\.\d+\b`)},
	{id: "unconditional trigger", scopes: "SDA", re: regexp.MustCompile(`(?i)\b(every time|at the (start|end) of every|before (every|each|any)|after (every|each))\b|\bif in doubt\b|\bdefault to\b|\bmake sure\b|\bdon't forget\b|\bremember to\b`)},
	{id: "tool discouragement", scopes: "SA", re: regexp.MustCompile(`(?i)\bonly use \w+ when (strictly |absolutely )?necessary\b|\bminimi[sz]e (tool )?calls\b`)},
	{id: "other names for the same thing", scopes: "SDA", re: regexp.MustCompile(`(?i)\b(tickets?|issues?|todo items?|assignees?|locks?|locked|tracker)\b`)},
}

func lint(t *testing.T, scope byte, what, text string) {
	t.Helper()
	for _, rule := range lintRules {
		if strings.IndexByte(rule.scopes, scope) < 0 {
			continue
		}
	matches:
		for _, loc := range rule.re.FindAllStringIndex(text, -1) {
			m := text[loc[0]:loc[1]]
			for _, ok := range rule.allowed {
				if m == ok {
					continue matches
				}
			}
			line := 1 + strings.Count(text[:loc[0]], "\n")
			t.Errorf("%s, line %d: %s: %q", what, line, rule.id, m)
		}
	}
}

// SPEC "Plugin": state goals and reasons; leave out personas, required step sequences
// and emphasis words. DESIGN section 9: no emphasis words or all-caps rules, no role or
// persona lines, no numbered required sequences.
func TestSkillLint(t *testing.T) {
	_, values := frontmatter(t)
	_, body := skillParts(t)
	lint(t, 'D', "description", values["description"])
	lint(t, 'S', "skill", body)

	// Lines that open with a prohibition: a few are fine, a wall of them is a rulebook.
	if n := len(regexp.MustCompile(`(?im)^\s*[-*]?\s*(do not|don't|avoid)\b`).FindAllString(body, -1)); n > 2 {
		t.Errorf("%d lines of the skill open with a prohibition", n)
	}
	// Things the harnesses would expand or run when they load the file; Codex would
	// show them as they are, so the two copies would stop meaning the same.
	if m := regexp.MustCompile("\\$ARGUMENTS|\\$\\d|\\$\\{|!`").FindString(SkillText()); m != "" {
		t.Errorf("the skill uses %q, which only one harness expands", m)
	}
}

func TestLintCatchesWhatItShould(t *testing.T) {
	bad := map[string]string{
		"emphasis in capitals":          "You MUST claim a task.",
		"emphasis word":                 "It is important to claim a task.",
		"bold or exclamation":           "Claim a task **first**.",
		"role or persona":               "You are a senior project manager.",
		"numbered required sequence":    "1. Run prime\n2. Claim a task",
		"second person":                 "Claim a task before you start.",
		"reasoning scaffold":            "Think step by step about the task.",
		"all-caps word":                 "Claim a task BEFORE starting.",
		"unconditional trigger":         "Run prime before every task.",
		"pinned model, date or history": "Works with Claude and Codex.",
	}
	for id, text := range bad {
		found := false
		for _, rule := range lintRules {
			if rule.id == id && rule.re.MatchString(text) {
				found = true
			}
		}
		if !found {
			t.Errorf("rule %q does not catch %q", id, text)
		}
	}
}

// commandSpans returns the code spans of a text that show a command line of ours, and
// reports spans that hide one behind something else.
func commandSpans(t *testing.T, what, text string) []string {
	t.Helper()
	var spans []string
	word := regexp.MustCompile(`(^|[^\w.-])` + regexp.QuoteMeta(brand.Name) + `($|[^\w.-])`)
	for _, m := range codeSpan.FindAllStringSubmatch(text, -1) {
		span := m[1]
		switch {
		case span == brand.Name || strings.HasPrefix(span, brand.Name+" "):
			spans = append(spans, span)
		case word.MatchString(span):
			t.Errorf("%s: `%s` does not start with the command, so the allow rules of neither harness match it", what, span)
		}
	}
	return spans
}

// DESIGN section 9: the skill shows commands on their own: no pipes, redirects, &&
// chains or variable prefixes, because those defeat the allow rules of both harnesses.
func TestCommandsAreShownOnTheirOwn(t *testing.T) {
	for what, text := range map[string]string{"skill": SkillText(), "AGENTS.md block": AgentsBlock(), "the loop's AGENTS.md block": LoopAgentsBlock()} {
		spans := commandSpans(t, what, text)
		if len(spans) == 0 {
			t.Errorf("%s shows no command at all", what)
		}
		for _, span := range spans {
			if i := strings.IndexAny(span, "|&;<>$\\=(){}*?~\"'"); i >= 0 {
				t.Errorf("%s: `%s` uses %q; a command line is shown plain, without shell syntax", what, span, span[i])
			}
			for _, r := range span {
				if unicode.IsUpper(r) {
					t.Errorf("%s: `%s` holds a placeholder or an upper-case word; show the command as it is typed", what, span)
					break
				}
			}
		}
	}
}

// DESIGN section 9, "the AGENTS.md block": about ten lines between the markers: what the
// backlog is, a line asking for prime when no state block is in context, a pointer to
// the skill. Harness-neutral, because Claude Code reads AGENTS.md too when a repository
// has no CLAUDE.md.
func TestAgentsBlockText(t *testing.T) {
	block := AgentsBlock()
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
	lint(t, 'A', "AGENTS.md block", inner)

	// The one request, with its reason in the same sentence.
	ask := regexp.MustCompile("If no block of backlog state is in context[^.]*`bycatch prime`[^.]*without it[^.]*\\.")
	if !ask.MatchString(inner) {
		t.Errorf("the block does not ask for `bycatch prime` when no state block is in context, with the reason:\n%s", inner)
	}
	if !strings.Contains(inner, "`"+brand.SkillName()+"` skill") {
		t.Error("the block does not point to the skill")
	}
	if !strings.Contains(inner, "outlives a session") {
		t.Error("the block does not say what the backlog is")
	}
	for _, m := range regexp.MustCompile(`(?m)^\s*[-*] |^\s*\d+\. `).FindAllString(inner, -1) {
		t.Errorf("the block has a list item %q; it is three short paragraphs", m)
	}
}

// The skill and the block can load side by side, so they say the same things in the same
// words: both are built from the phrases in templates/common.tmpl.
func TestSkillAndAgentsBlockAgree(t *testing.T) {
	_, body := skillParts(t)
	block := AgentsBlock()
	for _, name := range []string{"holds", "boundary"} {
		p := phrase(name)
		if strings.TrimSpace(p) != p || p == "" || strings.Contains(p, "\n") {
			t.Errorf("phrase %q is not one clean line: %q", name, p)
		}
		if !strings.Contains(body, p) {
			t.Errorf("the skill does not use the shared phrase %q", name)
		}
		if !strings.Contains(block, p) {
			t.Errorf("the AGENTS.md block does not use the shared phrase %q", name)
		}
	}
	// Both give the same test for what belongs in the backlog.
	for what, text := range map[string]string{"skill": body, "block": block} {
		if !strings.Contains(text, "lost or stuck") {
			t.Errorf("the %s does not state the boundary test", what)
		}
	}
	// Every command the block names, the skill names too, so the block never sends a
	// reader to something the skill does not explain.
	inSkill := map[string]bool{}
	for _, m := range textMentions(MentionSkill, SkillText()) {
		inSkill[m.Line] = true
	}
	for _, m := range textMentions(MentionAgents, block) {
		if !inSkill[m.Line] {
			t.Errorf("the block names `%s`, the skill does not", m.Line)
		}
	}
}

// The same skill text goes to both harnesses. The plugin carries the skill of the loop,
// which a repository on the loop gets from init as well (loop_test.go).
func TestSkillCopiesAreIdentical(t *testing.T) {
	dir := repo(t, nil)
	install(t, Options{Root: dir})
	claude := readFile(t, dir, ".claude/skills/bycatch/SKILL.md")
	codex := readFile(t, dir, ".agents/skills/bycatch/SKILL.md")
	if claude != codex || claude != SkillText() {
		t.Error("the Claude Code copy and the Codex copy of the skill differ")
	}
	for _, f := range PluginFiles() {
		if strings.HasSuffix(f.Path, "/"+brand.SkillName()+"/SKILL.md") && f.Content != LoopSkillText() {
			t.Errorf("%s differs from the skill of the loop", f.Path)
		}
	}
}

// DESIGN section 9 gives the hook command text, and says it is kept byte-stable across
// releases because Codex keys hook trust on it. If this test fails, every Codex user has
// to review the hooks again: change the expectation only on purpose.
func TestHookCommands(t *testing.T) {
	want := map[string]string{
		"session-start claude": "command -v bycatch >/dev/null 2>&1 && bycatch hook session-start --harness claude-code || true",
		"session-end claude":   "command -v bycatch >/dev/null 2>&1 && bycatch hook session-end --harness claude-code || true",
		"session-start codex":  "command -v bycatch >/dev/null 2>&1 && bycatch hook session-start --harness codex || true",
		"session-end codex":    "command -v bycatch >/dev/null 2>&1 && bycatch hook session-end --harness codex || true",
	}
	for _, h := range allHarnesses {
		for _, sub := range []string{hookStart, hookEnd} {
			if got := hookCommand(sub, h); got != want[sub+" "+string(h)] {
				t.Errorf("hook command for %s, %s:\n%s\nwant\n%s", sub, h, got, want[sub+" "+string(h)])
			}
		}
	}
	// Timeouts: 10 s for session start; 5 s (Claude Code) and 3 s (Codex) for session end.
	timeouts := map[string]int{}
	for _, h := range allHarnesses {
		for _, e := range harnessHooks(h) {
			timeouts[string(h)+" "+e.event] = e.timeout
		}
	}
	wantTimeouts := map[string]int{"claude SessionStart": 10, "claude SessionEnd": 5, "codex SessionStart": 10, "codex SessionEnd": 3}
	if !reflect.DeepEqual(timeouts, wantTimeouts) {
		t.Errorf("timeouts %v, want %v", timeouts, wantTimeouts)
	}
}

// DESIGN section 9: .codex/rules/bycatch.rules holds one prefix_rule per everyday command,
// decision="allow", then the one line that keeps those rules to the command called by
// its name, and nothing else. The comment at its top says what the file allows and why,
// in two or three lines; the comment above the last line says what that line is for.
func TestCodexRule(t *testing.T) {
	text := rulesText(false)
	if codexRulesPath() != ".codex/rules/bycatch.rules" {
		t.Errorf("rule file path %s", codexRulesPath())
	}
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	comment := 0
	for comment < len(lines) && strings.HasPrefix(lines[comment], "# ") {
		comment++
	}
	if comment < 2 || comment > 3 {
		t.Errorf("the file opens with %d comment lines, want two or three:\n%s", comment, text)
	}
	rules := comment
	for rules < len(lines) && !strings.HasPrefix(lines[rules], "#") {
		rules++
	}
	if got := strings.Join(lines[comment:rules], "\n") + "\n"; got != codexRulesWant {
		t.Errorf("below the comment the file holds\n%s\nwant exactly\n%s", got, codexRulesWant)
	}
	if !strings.HasSuffix(text, "\n") || strings.HasSuffix(text, "\n\n") || strings.Contains(text, "\r") {
		t.Error("the file should end with exactly one newline and use plain line endings")
	}
	// What it allows, why, and how to do without.
	head := strings.Join(lines[:comment], " ")
	for _, want := range []string{"everyday bycatch commands", "without a prompt", "outside its sandbox", "store", "Every other bycatch command still asks", "`bycatch init --no-allow`"} {
		if !strings.Contains(head, want) {
			t.Errorf("the comment does not say %q:\n%s", want, head)
		}
	}
	for _, line := range lines {
		if len(line) > 110 {
			t.Errorf("line of %d characters: %s", len(line), line)
		}
	}

	// Each rule is the command name and one everyday command, as two separate tokens: a
	// rule for the name alone would allow every command.
	rule := regexp.MustCompile(`^prefix_rule\(pattern=\["bycatch", "([a-z]+)"\], decision="allow"\)$`)
	var commands []string
	for _, line := range lines[comment:rules] {
		m := rule.FindStringSubmatch(line)
		if m == nil {
			t.Fatalf("not a rule for one command: %s", line)
		}
		commands = append(commands, m[1])
	}
	if !reflect.DeepEqual(commands, everydayCommands) {
		t.Errorf("the file allows %v, want the everyday commands %v", commands, everydayCommands)
	}

	// The rules name the command, and Codex can take the name for any path that ends in
	// it: ./bycatch, bin/bycatch or /tmp/x/bycatch with an everyday command behind it would then run
	// outside the sandbox unasked, and a session can write such a file. One line says
	// which paths stand for the name, and it lists none. Nothing about one machine goes
	// into a committed file; and Codex rejects a rule file that lists a path which is not
	// absolute on the system that reads it, so a list could not serve every system.
	tail := lines[rules:]
	if len(tail) < 2 || len(tail) > 4 || tail[len(tail)-1]+"\n" != codexGuardWant {
		t.Fatalf("after the rules the file holds\n%s\nwant a comment of one to three lines and then exactly\n%s", strings.Join(tail, "\n"), codexGuardWant)
	}
	why := strings.Join(tail[:len(tail)-1], " ")
	for _, line := range tail[:len(tail)-1] {
		if !strings.HasPrefix(line, "# ") {
			t.Errorf("not a comment line: %s", line)
		}
	}
	for _, want := range []string{"called by its name", "any file named bycatch", "called by a path", "wrote into the workspace"} {
		if !strings.Contains(why, want) {
			t.Errorf("the comment above the last line does not say %q:\n%s", want, why)
		}
	}
	if n := strings.Count(text, "host_executable("); n != 1 {
		t.Errorf("the file has %d host_executable lines; a later one would replace an earlier one", n)
	}
	if ruleCode(text) != codexRulesWant+codexGuardWant {
		t.Errorf("without its comments the file holds\n%s", ruleCode(text))
	}
}

// DESIGN section 9, "What is pre-allowed, and what is not": the commands a session uses
// routinely, and no others. Both harnesses get exactly that list, and it is the list the
// design gives.
func TestEverydayCommands(t *testing.T) {
	want := []string{"prime", "add", "claim", "show", "note", "update", "done", "reopen", "cancel", "ask", "answer", "ready", "groom", "query", "check"}
	if !reflect.DeepEqual(everydayCommands, want) {
		t.Fatalf("everyday commands %v, want %v", everydayCommands, want)
	}

	// The design's own sentence.
	b, err := os.ReadFile(filepath.Join(moduleRoot(t), "docs", "DESIGN.md"))
	if err != nil {
		t.Fatal(err)
	}
	design := strings.Join(strings.Fields(string(b)), " ")
	m := regexp.MustCompile("- Commands: ((?:`[a-z]+`,? ?)+)\\. Not ([^.]*)\\.").FindStringSubmatch(design)
	if m == nil {
		t.Fatal("docs/DESIGN.md section 9 no longer lists the pre-allowed commands as `- Commands: ... . Not ... .`")
	}
	word := regexp.MustCompile("`([a-z]+)`")
	var allowed, refused []string
	for _, w := range word.FindAllStringSubmatch(m[1], -1) {
		allowed = append(allowed, w[1])
	}
	for _, w := range word.FindAllStringSubmatch(m[2], -1) {
		refused = append(refused, w[1])
	}
	if !reflect.DeepEqual(allowed, everydayCommands) {
		t.Errorf("DESIGN section 9 pre-allows %v, the code %v", allowed, everydayCommands)
	}
	sameList(t, "what DESIGN section 9 says is not pre-allowed", refused, []string{"init", "serve", "digest", "export", "sort"})

	// Every one of them is a command of DESIGN section 7, and the commands that get no
	// rule are exactly these.
	commands := designCommands(t)
	everyday := map[string]bool{}
	for _, c := range everydayCommands {
		if everyday[c] {
			t.Errorf("%q is listed twice", c)
		}
		everyday[c] = true
		if _, ok := commands[c]; !ok {
			t.Errorf("%q is pre-allowed but is not a command in DESIGN section 7", c)
		}
	}
	var others []string
	for c := range commands {
		if !everyday[c] {
			others = append(others, c)
		}
	}
	// health is not pre-allowed either: it takes a directory, and what a session may
	// read outside its repository is the person's call, not the installer's. Nor is
	// sort, the loop's own command: `sort --send` can put an item on GitHub, and what
	// leaves the machine unasked is the person's call too (the owner, 2026-12-22).
	// And where the notes of a computer go is for a person to say: login, logout and move.
	sameList(t, "commands without an allow rule", others, []string{"setup", "init", "night", "lookback", "login", "logout", "move", "serve", "digest", "export", "hook", "version", "health", "sort"})

	// Claude Code: Bash(<name> <command> *), one per command, in that order.
	var rules []string
	for _, l := range claudeEntries(true, "repo-3fa9").lists {
		if reflect.DeepEqual(l.path, []string{"permissions", "allow"}) {
			rules = append(rules, l.value)
		}
	}
	if !reflect.DeepEqual(rules, allowRulesWant) {
		t.Errorf("allow rules %q, want %q", rules, allowRulesWant)
	}
	for i, c := range everydayCommands {
		if rules[i] != "Bash(bycatch "+c+" *)" {
			t.Errorf("rule %d is %q, want it to allow %q", i, rules[i], c)
		}
	}
	// Removal takes exactly these strings for its own.
	for _, r := range allowRulesWant {
		if !isAllowRule(r) {
			t.Errorf("%q is not recognised as a rule of ours", r)
		}
	}
	for _, r := range []string{"Bash(bycatch *)", "Bash(bycatch)", "Bash(bycatch:*)", "Bash(bycatch sort *)", "Bash(bycatch init *)", "Bash(bycatch serve *)", "Bash(bycatch digest *)", "Bash(bycatch export *)", "Bash(bycatch hook *)", "Bash(bycatch version *)", "Bash(bycatch prime)", "Bash(bycatch prime*)", "Bash(bycatch prime:*)", "Bash(bycatch prime *) ", "Read(bycatch prime *)", ""} {
		if isAllowRule(r) {
			t.Errorf("%q is recognised as a rule of ours", r)
		}
	}
	// The skill names no command that would still ask: a session that follows it is not
	// stopped by a prompt. The skill of the loop and its AGENTS.md block name one that
	// does, `sort`, and have to: sorting is what they are about. Whether that runs unasked
	// is for the person to say, and init tells them how (TestInstallLoop).
	asks := 0
	for _, mention := range Mentions() {
		if (mention.Source == MentionLoopSkill || mention.Source == MentionLoopAgents) && mention.Command == "sort" {
			asks++
			continue
		}
		// Two more only on a person's word, and then a prompt is right: old conversations are
		// private, and what is let to the night shift is done with nobody there.
		if mention.Source == MentionLoopSkill && (mention.Command == "lookback" || mention.Command == "night") {
			continue
		}
		// The plugin's setup skill is there to run setup, and allows it for that turn itself. What it
		// only tells of is init and the other uses of setup.
		if mention.Source == MentionSetupSkill && (mention.Command == "init" || mention.Command == "setup") {
			continue
		}
		if mention.Source != MentionHooks && mention.Command != "" && !everyday[mention.Command] {
			t.Errorf("%s names `%s`, which is not pre-allowed", mention.Source, mention.Line)
		}
	}
	if want := "\nallowed-tools: Bash(bycatch setup), Bash(bycatch setup --tasks *), Bash(bycatch setup --decisions *), PowerShell(bycatch setup), PowerShell(bycatch setup --tasks *), PowerShell(bycatch setup --decisions *)\n"; !strings.Contains(SetupSkillText(), want) {
		t.Errorf("the plugin's setup skill does not allow what it runs: %s", want)
	}
	if asks == 0 {
		t.Error("the skill of the loop does not name sort; the exception above has nothing to except")
	}
}

// DESIGN section 7: `init` takes --project, --only, --no-allow, --join, --loop, --tracker and --remove, and --only
// takes claude, codex or project. Options has a field for each and for nothing else that
// a flag would set: there is no server to name.
func TestInitRowOfTheDesign(t *testing.T) {
	flags := designCommands(t)["init"]
	var got []string
	for f := range flags {
		got = append(got, f)
	}
	sameList(t, "flags of init in DESIGN section 7", got, []string{"--project", "--only", "--no-allow", "--join", "--loop", "--tracker", "--home", "--tasks", "--decisions", "--ask-first", "--remove", "--json", "--help"})

	b, err := os.ReadFile(filepath.Join(moduleRoot(t), "docs", "DESIGN.md"))
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile("(?m)^\\| `init` \\|.*\\[--only ([a-z|\\\\]+)\\]").FindStringSubmatch(string(b))
	if m == nil {
		t.Fatal("the init row of DESIGN section 7 no longer gives the values of --only")
	}
	values := strings.Split(strings.ReplaceAll(m[1], "\\", ""), "|")
	sameList(t, "values of --only in DESIGN section 7", values, []string{"claude", "codex", "project"})
	for _, v := range values {
		if h, err := ParseHarness(v); err != nil || string(h) != v {
			t.Errorf("--only %s is in the design, but ParseHarness gives %q, %v", v, h, err)
		}
	}

	var fields []string
	typ := reflect.TypeOf(Options{})
	for i := range typ.NumField() {
		fields = append(fields, typ.Field(i).Name)
	}
	// Root and DataDir come from where the command runs, Rand from the tests; the others
	// are flags (--join, --tracker and --remove are the command line's own).
	sameList(t, "fields of Options", fields, []string{"Root", "Project", "Harnesses", "Loop", "Look", "Homes", "AskFirst", "NoAllow", "DataDir", "Rand"})
}

// The snippet shown for a project with inline hooks is valid TOML, means the same two
// hooks, and a config file that has it pasted in counts as set up.
func TestInlineHooksSnippet(t *testing.T) {
	var doc struct {
		Hooks map[string][]struct {
			Hooks []struct {
				Type    string
				Command string
				Timeout int
			}
		}
	}
	if _, err := toml.Decode(inlineHooksSnippet(harnessHooks(Codex)), &doc); err != nil {
		t.Fatalf("the snippet is not valid TOML: %v\n%s", err, inlineHooksSnippet(harnessHooks(Codex)))
	}
	for _, h := range harnessHooks(Codex) {
		groups := doc.Hooks[h.event]
		if len(groups) != 1 || len(groups[0].Hooks) != 1 {
			t.Fatalf("%s: %+v", h.event, groups)
		}
		got := groups[0].Hooks[0]
		if got.Type != "command" || got.Command != h.command || got.Timeout != h.timeout {
			t.Errorf("%s: %+v, want command %q with timeout %d", h.event, got, h.command, h.timeout)
		}
	}

	config := codexInlineHooksConfig + "\n" + inlineHooksSnippet(harnessHooks(Codex))
	dir := repo(t, map[string]string{".codex/config.toml": config})
	before := tree(t, dir)
	res := install(t, Options{Root: dir, Harnesses: []Harness{Codex}})
	a := action(t, res, ".codex/hooks.json")
	if a.Action != ActionUnchanged || !strings.Contains(a.Note, ".codex/config.toml") {
		t.Errorf("hooks.json reported as %+v, want unchanged with a note that the hooks are in the config file", a)
	}

	// The config file is never edited, so removal reports the hooks it cannot take out.
	res = remove(t, Options{Root: dir, Harnesses: []Harness{Codex}})
	a = action(t, res, ".codex/config.toml")
	if a.Action != ActionSkipped || !strings.Contains(a.Note, "`bycatch hook`") {
		t.Errorf("config.toml reported as %+v, want skipped with what to take out", a)
	}
	sameTree(t, "after remove", tree(t, dir), before)
}

// A config file Codex cannot parse is reported, not edited, and does not stop the rest.
func TestBrokenCodexConfig(t *testing.T) {
	dir := repo(t, map[string]string{".codex/config.toml": "model = \n"})
	res := install(t, Options{Root: dir, Harnesses: []Harness{Codex}})
	a := action(t, res, ".codex/hooks.json")
	if a.Action != ActionCreated || !strings.Contains(a.Note, ".codex/config.toml could not be read as TOML (line 1: a value was expected), so it could not be checked for hooks of its own") {
		t.Errorf("hooks.json reported as %+v, want created with a note about the config file", a)
	}
	if got := readFile(t, dir, ".codex/config.toml"); got != "model = \n" {
		t.Errorf("the config file was changed: %q", got)
	}
}

// Codex can import a Claude Code setup, which copies the Claude Code hooks into the
// Codex file. Install adds the Codex hooks next to them; Remove takes all of them out.
func TestImportedHooksAreOursToo(t *testing.T) {
	imported := formatJSON(entries{hooks: harnessHooks(Claude)}.value())
	dir := repo(t, map[string]string{".codex/hooks.json": imported})
	res := install(t, Options{Root: dir, Harnesses: []Harness{Codex}})
	if got := actions(res)[".codex/hooks.json"]; got != ActionUpdated {
		t.Errorf("hooks.json reported as %q, want updated", got)
	}
	doc := decode(t, readFile(t, dir, ".codex/hooks.json"))
	if cmd := dig(t, doc, "hooks", "SessionStart", 1, "hooks", 0, "command"); cmd != hookCommand(hookStart, Codex) {
		t.Errorf("the Codex hook was not added after the imported one: %v", cmd)
	}
	res = remove(t, Options{Root: dir, Harnesses: []Harness{Codex}})
	if got := actions(res)[".codex/hooks.json"]; got != ActionRemoved {
		t.Errorf("hooks.json reported as %q, want removed", got)
	}
	sameTree(t, "after remove", tree(t, dir), map[string]string{})
}

// A settings file that cannot be parsed and still names our hooks is reported by
// --remove, since something of ours is left in it.
func TestRemoveReportsWhatItCannotEdit(t *testing.T) {
	broken := "{\n  // hand-edited\n" + strings.TrimPrefix(claudeSettingsNew, "{\n")
	dir := repo(t, map[string]string{".claude/settings.json": broken})
	res := remove(t, Options{Root: dir})
	a := action(t, res, ".claude/settings.json")
	if a.Action != ActionSkipped || !strings.Contains(a.Note, "comments are not part of JSON") || !strings.Contains(a.Note, "by hand") {
		t.Errorf("settings.json reported as %+v", a)
	}
	if got := readFile(t, dir, ".claude/settings.json"); got != broken {
		t.Error("the file was changed")
	}
}

// A key that stands twice in its object is read by one harness as its first member and
// by another as its last, so install does not add behind such a key. Removal does not
// take anything out there either: emptying one of the two members could change which one
// a harness reads. But it does look behind both, and what it finds of init's it reports,
// with what to do, instead of calling the file unchanged.
func TestRemoveUnderADoubledKey(t *testing.T) {
	start, end := hookCommand(hookStart, Claude), hookCommand(hookEnd, Claude)
	hooks := strings.TrimSuffix(formatJSON(entries{hooks: harnessHooks(Claude)}.events()), "\n")
	group := func(command string) string {
		return `{"hooks": [{"type": "command", "command": ` + quoteJSON(command) + `}]}`
	}
	tests := []struct{ name, settings, key string }{
		{"hooks, ours last", `{"hooks": {}, "hooks": ` + hooks + `}`, "hooks"},
		{"hooks, ours first", `{"hooks": ` + hooks + `, "hooks": {"Stop": []}}`, "hooks"},
		{"permissions", `{"permissions": {"allow": ["Bash(bycatch prime *)"]}, "permissions": {"deny": []}}`, "permissions"},
		{"allow", `{"permissions": {"allow": ["Bash(bycatch prime *)"], "allow": ["Bash(ls *)"]}}`, "allow"},
		{"sandbox", `{"sandbox": {"enabled": true}, "sandbox": {"filesystem": {"allowWrite": ["~/.local/share/bycatch/repo-3fa9"]}}}`, "sandbox"},
		{"allowWrite", `{"sandbox": {"filesystem": {"allowWrite": [], "allowWrite": ["~/Library/Application Support/bycatch/p"]}}}`, "allowWrite"},
		{"an event", `{"hooks": {"SessionStart": [` + group(start) + `], "SessionStart": []}}`, "SessionStart"},
		{"hooks in a matcher group", `{"hooks": {"SessionEnd": [{"hooks": [], "hooks": [{"type": "command", "command": ` + quoteJSON(end) + `}]}]}}`, "hooks"},
		{"command in a handler", `{"hooks": {"SessionStart": [{"hooks": [{"type": "command", "command": "echo", "command": ` + quoteJSON(start) + `}]}]}}`, "command"},
		{"command in a handler, spelt with escapes", `{"hooks": {"SessionStart": [{"hooks": [{"command": "echo", "command": ` + strings.ReplaceAll(quoteJSON(start), "hook", `h\u006fok`) + `}]}]}}`, "command"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			twice := `the key "` + tt.key + `" appears twice in one object`
			settings := tt.settings + "\n"

			// The search finds the entry and says why it stays.
			_, removed, _, err := removeEntries([]byte(settings), everything())
			var left *leftError
			if !errors.As(err, &left) || removed || !strings.Contains(err.Error(), twice) {
				t.Fatalf("removeEntries: removed=%v err=%v, want the entry found and left because %s", removed, err, twice)
			}
			if !holdsEntries([]byte(settings), everything()) {
				t.Error("holdsEntries does not see the entry")
			}

			dir := repo(t, map[string]string{".bycatch.toml": projectFileText("p"), ".claude/settings.json": settings, ".codex/hooks.json": settings})
			for _, p := range []string{".claude/settings.json", ".codex/hooks.json"} {
				res := remove(t, Options{Root: dir})
				a := action(t, res, p)
				if a.Action != ActionSkipped || !strings.HasPrefix(a.Note, twice+", so it was left as it is") || !strings.Contains(a.Note, "take them out by hand") {
					t.Errorf("remove reports %s as %+v, want skipped: something of init's is left in it", p, a)
				}
				if got := readFile(t, dir, p); got != settings {
					t.Errorf("%s was changed:\n%s", p, got)
				}
			}

			// With the other harness's files still naming the entries, the project file
			// they resolve the backlog through stays.
			write(t, dir, ".bycatch.toml", projectFileText("p"), 0o644)
			res := remove(t, Options{Root: dir, Harnesses: []Harness{Claude}})
			if a := action(t, res, ".bycatch.toml"); a.Action != ActionUnchanged || !strings.Contains(a.Note, "Codex") {
				t.Errorf("the project file reported as %+v, want kept: the Codex hooks file still holds the entries", a)
			}

			// Install does not add to such a file, as before, and shows what to add.
			res = install(t, Options{Root: dir, Harnesses: []Harness{Claude}})
			if a := action(t, res, ".claude/settings.json"); a.Action != ActionSkipped || !strings.Contains(a.Note, twice) || !strings.Contains(a.Note, "To finish by hand") {
				t.Errorf("install reports %+v, want skipped because of the doubled key", a)
			}
			if got := readFile(t, dir, ".claude/settings.json"); got != settings {
				t.Errorf("install changed the file:\n%s", got)
			}
		})
	}

	// A doubled key that has nothing of init's behind it is none of init's business:
	// what is init's elsewhere in the file goes as usual.
	for _, tt := range []struct{ settings, want string }{
		{`{"model": "a", "model": "b", "hooks": ` + hooks + `}`, `{"model": "a", "model": "b"}`},
		{`{"hooks": {"Stop": [{"hooks": [], "hooks": [{"type": "command", "command": "echo"}]}], "SessionStart": [` + group(start) + `]}}`,
			`{"hooks": {"Stop": [{"hooks": [], "hooks": [{"type": "command", "command": "echo"}]}]}}`},
		{`{"hooks": {"Stop": [], "Stop": [], "SessionEnd": [` + group("echo") + `, ` + group(end) + `]}}`, `{"hooks": {"Stop": [], "Stop": [], "SessionEnd": [` + group("echo") + `]}}`},
		{`{"permissions": {"deny": [], "deny": ["Bash(bycatch query *)"], "allow": ["Bash(bycatch query *)", "Bash(ls)"]}}`, `{"permissions": {"deny": [], "deny": ["Bash(bycatch query *)"], "allow": ["Bash(ls)"]}}`},
	} {
		dir := repo(t, map[string]string{".claude/settings.json": tt.settings + "\n"})
		if a := action(t, remove(t, Options{Root: dir}), ".claude/settings.json"); a.Action != ActionUpdated || a.Note != "" {
			t.Errorf("%s: remove reports %+v, want updated", tt.settings, a)
		}
		if got := readFile(t, dir, ".claude/settings.json"); got != tt.want+"\n" {
			t.Errorf("after remove:\n%s\nwant:\n%s", got, tt.want)
		}
	}
}

// Every template renders, and none of them spells the product name: it comes from
// internal/brand, so that renaming the product is a change to one constant.
func TestTemplates(t *testing.T) {
	data := baseData()
	data.Project, data.Commands = "p", []string{"prime"}
	data.Event, data.Harness = hookStart, "codex"
	data.Hooks = []hookData{{Event: "E", Command: "a", Timeout: 1}}
	for _, tmpl := range templates().Templates() {
		if tmpl.Name() == "" {
			continue
		}
		var b strings.Builder
		if err := tmpl.Execute(&b, data); err != nil {
			t.Errorf("template %s: %v", tmpl.Name(), err)
		}
	}
	name := regexp.MustCompile(`(?i)(^|[^\pL\pN])` + regexp.QuoteMeta(brand.Name) + `($|[^\pL\pN])`)
	err := fs.WalkDir(templateFS, "templates", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(templateFS, p)
		if err != nil {
			return err
		}
		for i, line := range strings.Split(string(b), "\n") {
			if name.MatchString(line) {
				t.Errorf("%s:%d spells the product name; use the placeholder: %s", p, i+1, line)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// designCommands reads the command table of DESIGN section 7: every command with the
// flags its row lists.
func designCommands(t *testing.T) map[string]map[string]bool {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(moduleRoot(t), "docs", "DESIGN.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, section, ok := strings.Cut(string(b), "\n## 7. Command line\n")
	if !ok {
		t.Fatal("docs/DESIGN.md has no section 7")
	}
	section, _, _ = strings.Cut(section, "\n### ")
	row := regexp.MustCompile("(?m)^\\| `([a-z]+)` \\|(.*)\\|$")
	flag := regexp.MustCompile(`--[a-z][a-z-]*`)
	commands := map[string]map[string]bool{}
	for _, m := range row.FindAllStringSubmatch(section, -1) {
		flags := map[string]bool{"--help": true}
		for _, f := range flag.FindAllString(m[2], -1) {
			flags[f] = true
		}
		// "Every command takes --json and --help", except hook, whose row says so.
		if !strings.Contains(m[2], "no `--json`") {
			flags["--json"] = true
		}
		commands[m[1]] = flags
	}
	if len(commands) < 20 {
		t.Fatalf("read only %d commands from DESIGN section 7", len(commands))
	}
	return commands
}

func moduleRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found above the test directory")
		}
		dir = parent
	}
}

// DESIGN section 9: every command and flag the texts name exists in the binary. The
// binary's command tree is built elsewhere; until a test there walks Mentions, the
// command table of DESIGN section 7 stands in for it.
func TestMentionsExist(t *testing.T) {
	commands := designCommands(t)
	mentions := Mentions()
	seen := map[string]bool{}
	for _, m := range mentions {
		seen[m.Source] = true
		if !strings.HasPrefix(m.Line, brand.Name) {
			t.Errorf("%s: line %q does not start with the command", m.Source, m.Line)
		}
		if m.Command == "" {
			for _, f := range m.Flags {
				if f != "--help" {
					t.Errorf("%s: `%s`: the bare command takes no %s", m.Source, m.Line, f)
				}
			}
			continue
		}
		flags, ok := commands[m.Command]
		if !ok {
			t.Errorf("%s: `%s`: there is no command %q in DESIGN section 7", m.Source, m.Line, m.Command)
			continue
		}
		for _, f := range m.Flags {
			if !flags[f] {
				t.Errorf("%s: `%s`: command %q has no flag %s in DESIGN section 7", m.Source, m.Line, m.Command, f)
			}
		}
	}
	for _, source := range []string{MentionSkill, MentionAgents, MentionLoopAgents, MentionHooks} {
		if !seen[source] {
			t.Errorf("no mentions from %s", source)
		}
	}

	// The extraction itself: these are in the texts and must come out as written.
	want := []Mention{
		{MentionSkill, "bycatch prime", "prime", nil},
		{MentionSkill, "bycatch --help", "", []string{"--help"}},
		{MentionSkill, "bycatch add --why", "add", []string{"--why"}},
		{MentionSkill, "bycatch add --done-when", "add", []string{"--done-when"}},
		{MentionSkill, "bycatch claim --next", "claim", []string{"--next"}},
		{MentionSkill, "bycatch done --outcome", "done", []string{"--outcome"}},
		{MentionSkill, "bycatch done --evidence", "done", []string{"--evidence"}},
		{MentionSkill, "bycatch note --handoff", "note", []string{"--handoff"}},
		{MentionSkill, "bycatch note --lesson gotcha", "note", []string{"--lesson"}},
		{MentionSkill, "bycatch add --dup-of", "add", []string{"--dup-of"}},
		{MentionSkill, "bycatch ask", "ask", nil},
		{MentionSkill, "bycatch groom", "groom", nil},
		{MentionSkill, "bycatch reopen", "reopen", nil},
		{MentionSkill, "bycatch add --parent", "add", []string{"--parent"}},
		{MentionAgents, "bycatch prime", "prime", nil},
		{MentionHooks, "bycatch hook session-start --harness claude-code", "hook", []string{"--harness"}},
		{MentionHooks, "bycatch hook session-end --harness codex", "hook", []string{"--harness"}},
	}
	for _, w := range want {
		found := false
		for _, m := range mentions {
			if m.Source == w.Source && m.Line == w.Line && m.Command == w.Command && reflect.DeepEqual(append([]string{}, m.Flags...), append([]string{}, w.Flags...)) {
				found = true
			}
		}
		if !found {
			t.Errorf("Mentions lacks %+v", w)
		}
	}

	// The hook subcommands and harness names are what DESIGN section 7 and 9 give.
	design, _ := os.ReadFile(filepath.Join(moduleRoot(t), "docs", "DESIGN.md"))
	for _, want := range []string{"`session-start \\| stop \\| session-end --harness NAME`", "### `bycatch hook session-start --harness claude-code|codex`", "### `bycatch hook session-end --harness claude-code|codex`"} {
		if !strings.Contains(string(design), want) {
			t.Errorf("docs/DESIGN.md no longer says %q; the hook commands follow it", want)
		}
	}
}

func TestTextMentions(t *testing.T) {
	text := "Run `bycatch add` with `--why` and `--done-when`; `bycatch claim --next --label=x` too.\n" +
		"A flag alone, `--json`, with no command before it; `go test` is not ours; `bycatch` is.\n"
	got := textMentions("x", text)
	want := []Mention{
		{"x", "bycatch add", "add", nil},
		{"x", "bycatch add --why", "add", []string{"--why"}},
		{"x", "bycatch add --done-when", "add", []string{"--done-when"}},
		{"x", "bycatch claim --next --label=x", "claim", []string{"--next", "--label"}},
		{"x", "bycatch --json", "", []string{"--json"}},
		{"x", "bycatch", "", nil},
	}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		if got[i].Line != want[i].Line || got[i].Command != want[i].Command || strings.Join(got[i].Flags, " ") != strings.Join(want[i].Flags, " ") {
			t.Errorf("mention %d: %+v, want %+v", i, got[i], want[i])
		}
	}
}

// Codex accepts hooks in its config file in several spellings of the same table; all of
// them count as "the project keeps its hooks inline".
func TestReadCodexConfig(t *testing.T) {
	start, end := hookCommand(hookStart, Codex), hookCommand(hookEnd, Codex)
	tests := []struct {
		name                     string
		toml                     string
		inline, hasOurs, anyOurs bool
		invalid                  bool
	}{
		{name: "no hooks", toml: "model = \"gpt-5\"\n[features]\nhooks = true\n"},
		{name: "an empty hooks table", toml: "[hooks]\n"},
		{name: "only the trust state Codex keeps", toml: "[hooks.state.\"/repo/.codex/hooks.json:session_start:0:0\"]\ntrusted_hash = \"sha256:abc\"\n"},
		{name: "arrays of tables", toml: codexInlineHooksConfig, inline: true},
		{name: "an inline table", toml: "hooks = { Stop = [ { hooks = [ { type = \"command\", command = \"echo\" } ] } ] }\n", inline: true},
		{name: "dotted keys", toml: "[hooks]\nStop = [ { hooks = [ { type = \"command\", command = \"echo\" } ] } ]\n", inline: true},
		{name: "ours, pasted from the snippet", toml: inlineHooksSnippet(harnessHooks(Codex)), inline: true, hasOurs: true, anyOurs: true},
		{name: "one of ours", toml: "[[hooks.SessionStart]]\n[[hooks.SessionStart.hooks]]\ntype = \"command\"\ncommand = \"" + start + "\"\n", inline: true, anyOurs: true},
		{name: "ours in an inline table", toml: "[hooks]\nSessionStart = [ { hooks = [ { type = \"command\", command = \"" + start + "\" } ] } ]\nSessionEnd = [ { hooks = [ { type = \"command\", command = \"" + end + "\" } ] } ]\n", inline: true, hasOurs: true, anyOurs: true},
		{name: "the Claude Code hook, imported", toml: "[[hooks.SessionStart]]\n[[hooks.SessionStart.hooks]]\ntype = \"command\"\ncommand = \"" + hookCommand(hookStart, Claude) + "\"\n", inline: true, anyOurs: true},
		{name: "not TOML", toml: "[[hooks.Stop\n", invalid: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := readCodexConfig([]byte(tt.toml))
			if (cfg.err != nil) != tt.invalid {
				t.Fatalf("err %v, want invalid=%v", cfg.err, tt.invalid)
			}
			if cfg.inline != tt.inline || cfg.hasOurs != tt.hasOurs || cfg.anyOurs != tt.anyOurs {
				t.Errorf("inline=%v hasOurs=%v anyOurs=%v, want %v %v %v", cfg.inline, cfg.hasOurs, cfg.anyOurs, tt.inline, tt.hasOurs, tt.anyOurs)
			}
		})
	}
}

// The commands that hints, notes and next steps show are built with brand.Cmd. Every such
// call in this package that names its command in the source is checked against DESIGN
// section 7, like the commands in the texts: a hint must not send a person to a command
// or a flag that does not exist.
func TestHintCommandsExist(t *testing.T) {
	commands := designCommands(t)
	sources, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	calls := 0
	for _, name := range sources {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, name, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Cmd" {
				return true
			}
			if x, ok := sel.X.(*ast.Ident); !ok || x.Name != "brand" {
				return true
			}
			// The words up to the first argument that is not written out in the source.
			var words []string
			for _, arg := range call.Args {
				lit, ok := arg.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					break
				}
				word, _ := strconv.Unquote(lit.Value)
				words = append(words, word)
			}
			if len(words) == 0 {
				return true
			}
			calls++
			pos := fset.Position(call.Pos())
			flags, ok := commands[words[0]]
			if !ok {
				t.Errorf("%s: brand.Cmd(%q, ...): there is no such command in DESIGN section 7", pos, words[0])
				return true
			}
			for _, w := range words[1:] {
				if strings.HasPrefix(w, "--") && !flags[w] {
					t.Errorf("%s: command %q has no flag %s in DESIGN section 7", pos, words[0], w)
				}
			}
			return true
		})
	}
	if calls < 5 {
		t.Errorf("found only %d brand.Cmd calls with a literal command; the scan is not seeing the source", calls)
	}
}
