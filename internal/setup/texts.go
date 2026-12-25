package setup

import (
	"embed"
	"regexp"
	"strings"
	"sync"
	"text/template"
	"unicode"
	"unicode/utf8"

	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/homes"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

// Every word init writes comes from these files. They spell the product name as a
// placeholder, so renaming the product stays a change to one constant in internal/brand.
//
//go:embed templates/*.tmpl
var templateFS embed.FS

var templates = sync.OnceValue(func() *template.Template {
	funcs := template.FuncMap{"capital": capital}
	return template.Must(template.New("").Funcs(funcs).Option("missingkey=error").ParseFS(templateFS, "templates/*.tmpl"))
})

// textData is everything a template may refer to. One struct for all of them keeps a
// misspelt field a failure at render time instead of an empty string in a written file.
type textData struct {
	Name      string // the command
	Title     string // the product in a sentence
	Tagline   string
	Skill     string // the skill's name and directory
	RulesFile string // the rules file of the loop
	Example   string // an answer that names a tool in words
	Details   string // what becomes of a small detail, by the rules file
	Changes   string // which changes name an item, by the rules file
	InstallAt string // where the install scripts of a release lie
	Codex     bool   // in the plugin of Codex, which brings no program
	Behind    bool   // a comment on a change names what it left behind
	Computer  bool   // for every repository on a computer, and not for one
	Ask       bool   // a person is asked before items of some kind go home
	Begin     string // markers of the AGENTS.md block
	End       string

	Project string // project file

	Commands []string // Codex rule file: the commands it allows
	SortWays []string // forms of sort that need no prompt; only in files of one\'s own

	Event   string // hook command: the hook subcommand and the harness it reports
	Harness string

	Hooks []hookData // hooks written as TOML
}

// InstallAt is where the install scripts of the last release lie: the public repository of the downloads.
const InstallAt = "https://raw.githubusercontent.com/ostrenkiy/homebrew-tap/main"

func baseData() textData {
	return textData{
		Name:      brand.Name,
		Example:   homes.Example,
		Title:     brand.Title,
		Tagline:   brand.Tagline,
		Skill:     brand.SkillName(),
		RulesFile: brand.RulesFile(),
		InstallAt: InstallAt,
		Details:   rules.DetailsQuiet,
		Changes:   rules.ChangesItem,
		Begin:     brand.MarkerBegin(),
		End:       brand.MarkerEnd(),
	}
}

// render executes one embedded template. A failure here is a mistake in a file that is
// compiled into the binary, and the tests render every template, so it cannot be reached
// by anything a user does.
func render(name string, data textData) string {
	var b strings.Builder
	if err := templates().ExecuteTemplate(&b, name, data); err != nil {
		panic("setup: embedded template " + name + ": " + err.Error())
	}
	return b.String()
}

func capital(s string) string {
	r, size := utf8.DecodeRuneInString(s)
	if size == 0 {
		return s
	}
	return string(unicode.ToUpper(r)) + s[size:]
}

// phrase renders one of the shared phrases defined in templates/common.tmpl.
func phrase(name string) string { return render(name, baseData()) }

// SkillText is the skill file of a repository that uses the tracker. Claude Code and
// Codex get the same bytes: the frontmatter holds only the two keys every reader of the
// format accepts.
func SkillText() string { return render("skill.md.tmpl", baseData()) }

// LoopSkillText is the skill file of a repository on the loop, and the plugin's: when
// to note a leftover, how to choose its kind and how to sort it, on one screen. It has
// the name of the other skill and takes its place; a repository has one of the two. This is
// the text for the settings of the preset. The plugin has one text for all repositories, and
// where another setting holds, the commands say so.
func LoopSkillText() string { return render("skill-loop.md.tmpl", baseData()) }

// SetupSkillText is the plugin's second skill, which a person runs once in a repository.
func SetupSkillText() string { return render("skill-setup.md.tmpl", baseData()) }

// loopSkillFor is the skill file of a repository with rules of its own. With nil, for rules
// that cannot be read, it is that of a file that leaves every setting out.
func loopSkillFor(r *rules.Rules) string { return render("skill-loop.md.tmpl", dataFor(r)) }

// loopAgentsBlockFor is the block for a repository with rules of its own, as loopSkillFor.
func loopAgentsBlockFor(r *rules.Rules) string {
	return strings.TrimRight(render("agents-loop.md.tmpl", dataFor(r)), "\n")
}

func dataFor(r *rules.Rules) textData {
	d := baseData()
	d.Details, d.Changes = rules.DefaultDetails, rules.DefaultChanges
	if r != nil {
		d.Details, d.Changes, d.Ask = r.Details, r.Changes, len(r.AsksFirst()) > 0
		d.Behind = r.TellsReaders()
	}
	return d
}

// RulesFileText is the rules file init writes for a repository that goes on the loop.
func RulesFileText() string { return rules.Preset() }

// AgentsBlock is the block init keeps in AGENTS.md of a repository that uses the tracker,
// markers included, without a final newline.
func AgentsBlock() string {
	return strings.TrimRight(render("agents.md.tmpl", baseData()), "\n")
}

// LoopAgentsBlock is the block of a repository on the loop: what the loop's skill says,
// in fewer words. It stands between the same markers, so that the one takes the place of
// the other when a repository goes on the loop or leaves it.
func LoopAgentsBlock() string {
	return strings.TrimRight(render("agents-loop.md.tmpl", baseData()), "\n")
}

// rulesText is the Codex rule file: one rule per everyday command, which lets that
// command run without a prompt and outside the sandbox, and nothing for any other. On the loop
// the forms of sort that send nothing are among them (sortWays).
func rulesText(loop bool) string {
	d := baseData()
	d.Commands = everydayCommands
	if loop {
		d.SortWays = append([]string{"--help"}, sortWays...)
	}
	return render("codex.rules.tmpl", d)
}

// projectFileText is a new project file.
func projectFileText(project string) string {
	d := baseData()
	d.Project = project
	return render("project.toml.tmpl", d)
}

// Hook subcommands, as `hook` takes them, and the events they are registered under.
// Two belong to the loop: the stop hook asks a session once, at the end of a turn, to sort
// what it noted, and the hook on a file hands it the one old note that fits its work.
const (
	hookStart = "session-start"
	hookFile  = "file"
	hookStop  = "stop"
	hookEnd   = "session-end"

	eventStart = "SessionStart"
	eventFile  = "PostToolUse"
	eventStop  = "Stop"
	eventEnd   = "SessionEnd"
)

// hookCommand is the command line a harness runs for one hook. The guard keeps sessions
// quiet for teammates and cloud sandboxes that do not have the binary. The text must not
// change between releases: Codex records its trust in a hook against the command, so a
// new spelling would switch every user's hooks off until they review them again.
func hookCommand(sub string, h Harness) string {
	d := baseData()
	d.Event, d.Harness = sub, h.hookName()
	return strings.TrimRight(render("hook-command.tmpl", d), "\n")
}

// hookData is one hook as the TOML template takes it.
type hookData struct {
	Event, Matcher, Command, Windows string
	Timeout                          int
}

// windowsHookCommand is hookCommand for PowerShell, in words that Windows PowerShell 5.1
// knows too. It holds no double quote, so it stands in JSON and TOML as it is.
func windowsHookCommand(sub string, h Harness) string {
	d := baseData()
	d.Event, d.Harness = sub, h.hookName()
	return strings.TrimRight(render("hook-command-windows.tmpl", d), "\n")
}

// inlineHooksSnippet is Codex hooks as TOML, for a project whose .codex/config.toml
// already defines hooks: Codex warns when one project has both forms.
func inlineHooksSnippet(hooks []hookEntry) string {
	d := baseData()
	for _, h := range hooks {
		d.Hooks = append(d.Hooks, hookData{Event: h.event, Matcher: h.matcher, Command: h.command, Windows: h.windows, Timeout: h.timeout})
	}
	return render("codex-inline-hooks.toml.tmpl", d)
}

// Mention is one command line that a generated text shows to an agent or hands to a
// harness. The command line owns the real command tree; a test there can walk this list
// and fail when a text names a command or a flag that does not exist.
type Mention struct {
	Source  string   // one of the Mention constants below
	Line    string   // the command line with the product name, e.g. "bycatch claim --next"
	Command string   // the subcommand; empty when the line is the bare command
	Flags   []string // the --flags on the line, in order
}

// Where a Mention comes from.
const (
	MentionSkill      = "skill"
	MentionLoopSkill  = "loop skill"
	MentionSetupSkill = "setup skill"
	MentionAgents     = "agents"
	MentionLoopAgents = "loop agents"
	MentionHooks      = "hooks"
)

// Mentions lists every command line in the two skills, in the two AGENTS.md blocks and
// in the hook entries, in order of appearance and without repeats.
func Mentions() []Mention {
	var out []Mention
	out = append(out, textMentions(MentionSkill, SkillText())...)
	out = append(out, textMentions(MentionLoopSkill, LoopSkillText())...)
	out = append(out, textMentions(MentionSetupSkill, SetupSkillText())...)
	out = append(out, textMentions(MentionAgents, AgentsBlock())...)
	out = append(out, textMentions(MentionLoopAgents, LoopAgentsBlock())...)
	for _, h := range allHarnesses {
		for _, sub := range []string{hookStart, hookFile, hookStop, hookEnd} {
			out = append(out, Mention{
				Source:  MentionHooks,
				Line:    brand.Cmd("hook", sub, "--harness", h.hookName()),
				Command: "hook",
				Flags:   []string{"--harness"},
			})
		}
	}
	return out
}

var codeSpan = regexp.MustCompile("`([^`\n]+)`")

// textMentions reads the code spans of a Markdown text. A span that starts with the
// product name is a command line. A span that is only a flag belongs to the command
// named before it in the same paragraph, which is how the texts introduce the flags of
// a command without repeating it.
func textMentions(source, text string) []Mention {
	var out []Mention
	seen := map[string]bool{}
	add := func(m Mention) {
		if !seen[m.Line] {
			seen[m.Line] = true
			out = append(out, m)
		}
	}
	for _, paragraph := range strings.Split(text, "\n") {
		current := ""
		for _, match := range codeSpan.FindAllStringSubmatch(paragraph, -1) {
			fields := strings.Fields(match[1])
			switch {
			case len(fields) == 0:
			case fields[0] == brand.Name:
				m := Mention{Source: source, Line: strings.Join(fields, " ")}
				if len(fields) > 1 && !strings.HasPrefix(fields[1], "-") {
					m.Command = fields[1]
				}
				m.Flags = flagsOf(fields[1:])
				current = m.Command
				add(m)
			case strings.HasPrefix(fields[0], "--"):
				flags := flagsOf(fields)
				args := append([]string{current}, flags...)
				if current == "" {
					args = flags
				}
				add(Mention{Source: source, Line: brand.Cmd(args...), Command: current, Flags: flags})
			}
		}
	}
	return out
}

func flagsOf(fields []string) []string {
	var flags []string
	for _, f := range fields {
		if strings.HasPrefix(f, "--") {
			name, _, _ := strings.Cut(f, "=")
			flags = append(flags, name)
		}
	}
	return flags
}
