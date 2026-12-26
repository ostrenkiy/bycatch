package setup

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

// Setting up a whole computer. What init writes into a repository goes into the user's own
// files instead: the same hooks, allow rules and skills, in the directories where each harness
// keeps what counts in every session. No repository is touched.
//
// The files are changed the way init changes a repository's, all or none, with every byte that
// is not ours kept. One thing differs. A link on the way is the user's own here and no trap: many
// people keep these files in a folder of dotfiles. So each path is followed to where its file
// really is before the run begins, and the link stays a link.

// Computer says what to set up for a whole computer and where.
type Computer struct {
	Home    string // the home directory, to spell the paths in the report
	DataDir string

	// Claude and Codex are where each harness keeps the user's own files. Empty leaves that
	// harness out.
	Claude, Codex string

	Homes    []rules.Choice // where things go in every project; a home chosen before is replaced
	AskFirst []string       // the kinds a person says yes to first; nil leaves them as they are
	NoAllow  bool           // as in Options

	// Chosen says that only repositories the person chose have an inbox, so what each session reads
	// must not speak for every one.
	Chosen bool

	// Below lets the hooks use the repositories directly in the directory a session starts in,
	// for a machine in a cloud, where a session starts above them.
	Below bool

	// Profile is the file that the user's shell reads at its start, where the folder of the
	// program is to be added to PATH, and PathDir that folder. Empty where there is no need.
	Profile string
	PathDir string

	// Look only says what a run would do, and does nothing: whoever checks a setup sees what is
	// missing or older than this program.
	Look bool
}

// ComputerRules is the path of the rules file of a computer that is set up.
func (c Computer) ComputerRules() string { return filepath.Join(c.DataDir, brand.RulesFile()) }

// ComputerResult is what became of each file.
type ComputerResult struct {
	Actions []api.InitAction `json:"actions"`
	Plugin  bool             `json:"plugin,omitempty"` // Claude Code gets the hooks and the skill from the plugin
	// CodexPlugin says the same of Codex.
	CodexPlugin bool `json:"codex_plugin,omitempty"`
}

// Changed reports whether the run wrote or deleted anything.
func (r ComputerResult) Changed() bool {
	return slices.ContainsFunc(r.Actions, func(a api.InitAction) bool {
		return a.Action != ActionUnchanged && a.Action != ActionSkipped
	})
}

// Skipped lists what was left alone although there was something to do.
func (r ComputerResult) Skipped() []api.InitAction {
	var out []api.InitAction
	for _, a := range r.Actions {
		if a.Action == ActionSkipped {
			out = append(out, a)
		}
	}
	return out
}

// InstallComputer sets a computer up. It is safe to run again.
func InstallComputer(c Computer) (ComputerResult, error) {
	var res ComputerResult
	bare := c.bareSettings()
	err := c.each(false, func(r *run, at func(...string) string) {
		if r.owns(c.DataDir) {
			r.store = c.DataDir
			r.planComputerRules(at(c.DataDir, brand.RulesFile()), c)
		}
		if c.Claude != "" && r.owns(c.Claude) {
			f := r.open(at(c.Claude, "settings.json"), shared)
			res.Plugin = f.exists && enablesPlugin(f.data)
			r.planEntries(f, computerClaudeEntries(!c.NoAllow, res.Plugin, c.Below), "")
			skill := at(c.Claude, "skills", brand.SkillName(), "SKILL.md")
			if !res.Plugin {
				r.planOwned(skill, computerSkill(r.rules), "")
			} else if r.there(skill) {
				r.planRemoveOwned(skill)
			}
		}
		if c.Codex != "" && r.owns(c.Codex) {
			skill, hooks := at(c.Home, ".agents", "skills", brand.SkillName(), "SKILL.md"), at(c.Codex, "hooks.json")
			config := r.consult(at(c.Codex, "config.toml"), shared)
			if res.CodexPlugin = config.exists && readCodexConfig(config.data).plugin; !res.CodexPlugin {
				r.planOwned(skill, computerSkill(r.rules), "")
				r.planCodexHooks()
			} else {
				if r.there(skill) {
					r.planRemoveOwned(skill)
				}
				if r.there(hooks) {
					r.planRemoveSettings(hooks)
				}
			}
			if !c.NoAllow {
				r.planOwned(at(c.Codex, "rules", brand.Name+".rules"), computerCodexRules(), "")
			}
			r.planAgents(computerAgentsBlock(r.rules, c.Chosen))
		}
		if c.Profile != "" && r.owns(c.Profile) {
			r.planProfile(at(c.Profile), c.PathDir)
		}
	}, &res)
	if err == nil && len(bare) > 0 && !c.Look {
		// It matters only to RemoveComputer, and to nobody who did not have such a file.
		_ = os.WriteFile(c.barePath(), []byte(strings.Join(bare, "\n")+"\n"), 0o600)
	}
	return res, err
}

// CodexHasPlugin reports whether the settings in the folder of Codex have our plugin switched on.
func CodexHasPlugin(dir string) bool {
	data, err := os.ReadFile(filepath.Join(dir, "config.toml"))
	return err == nil && readCodexConfig(data).plugin
}

// settings are the files that both setups share with their owner.
func (c Computer) settings() (out []string) {
	if c.Claude != "" {
		out = append(out, filepath.Join(c.Claude, "settings.json"))
	}
	if c.Codex != "" {
		out = append(out, filepath.Join(c.Codex, "hooks.json"))
	}
	return out
}

// barePath is the list of settings files that were there before the setup and held nothing but
// the empty object: without it they would look like files that the setup made, and be deleted.
func (c Computer) barePath() string { return filepath.Join(c.DataDir, ".bare-settings") }

func (c Computer) bareSettings() (out []string) {
	for _, p := range c.settings() {
		if data, err := os.ReadFile(p); err == nil && strings.Join(strings.Fields(string(data)), "") == "{}" {
			out = append(out, p)
		}
	}
	return out
}

// RemoveComputer takes out what InstallComputer puts in, for both harnesses. The notes stay.
func RemoveComputer(c Computer) (ComputerResult, error) {
	var res ComputerResult
	text, _ := os.ReadFile(c.barePath())
	bare := strings.Split(string(text), "\n")
	err := c.each(true, func(r *run, at func(...string) string) {
		for _, p := range c.settings() {
			if slices.Contains(bare, p) && r.owns(p) {
				r.bare = append(r.bare, at(p))
			}
		}
		if r.owns(c.Claude) {
			r.planRemoveOwned(at(c.Claude, "skills", brand.SkillName(), "SKILL.md"))
			r.planRemoveSettings(at(c.Claude, "settings.json"))
		}
		if r.owns(c.Codex) {
			r.planRemoveOwned(at(c.Home, ".agents", "skills", brand.SkillName(), "SKILL.md"))
			r.planRemoveSettings(at(c.Codex, "hooks.json"))
			r.planRemoveInlineHooks()
			r.planRemoveOwned(at(c.Codex, "rules", brand.Name+".rules"))
			r.planRemoveAgents()
		}
		if c.Profile != "" && r.owns(c.Profile) {
			r.planRemoveProfile(at(c.Profile))
		}
		if r.owns(c.DataDir) {
			r.planRemoveOwned(at(c.DataDir, brand.RulesFile()))
		}
	}, &res)
	if err == nil {
		os.Remove(c.barePath())
	}
	return res, err
}

// each runs the plan once for every drive that has a file of the setup: os.Root, through which
// everything is written, cannot reach from one to another. Nearly always that is one.
func (c Computer) each(removing bool, steps func(r *run, at func(...string) string), res *ComputerResult) error {
	var drives []string
	for _, p := range []string{c.DataDir, c.Home, c.Claude, c.Codex, c.Profile} {
		if p == "" {
			continue
		}
		if top := topOf(actual(p)); !slices.Contains(drives, top) {
			drives = append(drives, top)
		}
	}
	for _, top := range drives {
		root, err := os.OpenRoot(top)
		if err != nil {
			return api.Errorf(api.CodeConflict, "cannot open %s: %s", shown(top), plain(reason(err)))
		}
		r := &run{
			opts: Options{NoAllow: c.NoAllow}, dir: top, root: root, removing: removing, computer: true,
			set: map[Harness]bool{Claude: c.Claude != "", Codex: c.Codex != ""}, held: map[string]string{},
		}
		at := func(parts ...string) string {
			rel, err := filepath.Rel(top, actual(filepath.Join(parts...)))
			if err != nil {
				r.fail(api.Errorf(api.CodeInternal, "cannot place %s: %v", shown(filepath.Join(parts...)), err))
				return "."
			}
			return filepath.ToSlash(rel)
		}
		for _, dir := range []string{c.Claude, c.Codex} { // a harness was found by it
			if r.owns(dir) {
				r.stays = append(r.stays, at(dir))
			}
		}
		if c.Codex != "" && r.owns(c.Codex) {
			r.moved = map[string]string{
				codexHooksPath: at(c.Codex, "hooks.json"), codexConfigPath: at(c.Codex, "config.toml"),
				agentsPath: at(c.Codex, "AGENTS.md"), agentsOverridePath: at(c.Codex, "AGENTS.override.md"),
			}
		}
		if text, err := os.ReadFile(c.ComputerRules()); err == nil {
			r.rules, _ = rules.Parse(string(text), brand.RulesFile())
		}
		r.plan(func() { steps(r, at) })
		if err = r.err; !c.Look {
			err = r.apply()
		}
		root.Close()
		if err != nil {
			e := *api.AsError(err)
			e.Message = c.spell(top, e.Message)
			e.Hints = slices.Clone(e.Hints)
			for i := range e.Hints {
				e.Hints[i] = c.spell(top, e.Hints[i])
			}
			return &e
		}
		for _, a := range r.actions {
			a.Path = c.pathOf(top, a.Path)
			a.Note = c.spell(top, a.Note)
			res.Actions = append(res.Actions, a)
		}
	}
	return nil
}

// owns reports whether a path is on the drive of this run.
func (r *run) owns(p string) bool { return p != "" && topOf(actual(p)) == r.dir }

func topOf(p string) string {
	return filepath.VolumeName(p) + string(filepath.Separator)
}

// actual is the place that a path leads to, through every link as far as there is something.
func actual(p string) string { return physical(p) }

// pathOf spells a path of the run the way a person does: from the home directory.
func (c Computer) pathOf(top, p string) string {
	full := filepath.Join(top, native(p))
	if rel, err := filepath.Rel(actual(c.Home), full); err == nil && filepath.IsLocal(rel) {
		return "~/" + filepath.ToSlash(rel)
	}
	return full
}

// spell puts the paths in a message right in the same way.
func (c Computer) spell(top, text string) string {
	rel, err := filepath.Rel(top, actual(c.Home))
	if err != nil || rel == "." {
		return text
	}
	return strings.ReplaceAll(text, filepath.ToSlash(rel)+"/", "~/")
}

// planComputerRules plans the rules file of the computer: the preset with the homes that were
// chosen, or the file that is there with what was chosen now.
func (r *run) planComputerRules(p string, c Computer) {
	f := r.open(p, owned)
	if r.err != nil {
		return
	}
	if f.bar != nil {
		r.fail(api.Errorf(api.CodeConflict, "%s: %s", p, f.bar))
		return
	}
	text := computerPreset()
	if f.exists {
		text = string(f.data)
	}
	out, err := ChooseRules(text, p, c.Homes, c.AskFirst)
	if err != nil {
		r.fail(err)
		return
	}
	r.rules, _ = rules.Parse(out, p)
	if f.exists && out == string(f.data) {
		r.report(p, ActionUnchanged, "")
		return
	}
	r.write(f, []byte(out), "")
}

// ChooseRules is the text of a person's own rules file after they chose homes, and the kinds
// they want to be asked about; nil leaves those.
func ChooseRules(text, name string, homes []rules.Choice, askFirst []string) (string, error) {
	out, err := rules.Choose(text, name, homes)
	if err == nil && askFirst != nil {
		out, err = rules.SetAskFirst(out, name, askFirst)
	}
	return out, err
}

// computerPreset is the rules file that a computer starts from: the preset, with a head that
// says what it is for.
func computerPreset() string {
	text := rules.Preset()
	if _, rest, ok := strings.Cut(text, "\n[buffer]"); ok {
		return strings.TrimRight(render("computer-rules-head.tmpl", baseData()), "\n") + "\n\n[buffer]" + rest
	}
	return text
}

// ComputerPreset is computerPreset, for a project that gets rules of its user's own.
func ComputerPreset() string { return computerPreset() }

// excludedPath is where Claude Code keeps the commands that its sandbox leaves alone.
var excludedPath = []string{"sandbox", "excludedCommands"}

func excludedCommand() string { return brand.Name + " *" }

// sortWays are the forms of `sort` that send nothing anywhere, by the flag they begin with. They
// need no prompt. A send does: it can put a text where others read it.
// The flag comes first because a rule for how a command ends could be met by the text of a send,
// or by a comment behind it; and one that begins with such a flag is refused when it also sends.
var sortWays = []string{"--show", "--ask", "--done", "--drop"}

func sortRules() []string {
	out := []string{"Bash(" + brand.Cmd("sort") + ")", "Bash(" + brand.Cmd("sort", "--help") + ")"}
	for _, way := range sortWays {
		out = append(out, "Bash("+brand.Cmd("sort", way)+" *)")
	}
	return out
}

// lookbackRules let the agent list the projects with their size, and read the one that is open. What
// opens one, `lookback PROJECT`, is not among them: that is where the person is asked. Only a person's
// own settings get them, because the names of all their projects are nothing for a repository to allow.
func lookbackRules() []string {
	return []string{"Bash(" + brand.Cmd("lookback") + ")", "Bash(" + brand.Cmd("lookback", "--help") + ")", "Bash(" + brand.Cmd("lookback", "--all") + ")", "Bash(" + brand.Cmd("lookback", "--part") + " *)"}
}

// computerClaudeEntries is what the user's own settings of Claude Code get. The sandbox would
// keep the command from the inbox. It is told to leave it alone, rather than to open the data
// directory to every command: what says which repository is let in lies there as well.
func computerClaudeEntries(allow, plugin, below bool) entries {
	var e entries
	if !plugin {
		e.hooks = harnessHooks(Claude)
		if below {
			for i := range e.hooks {
				e.hooks[i].command = belowCommand(e.hooks[i].command)
			}
		}
	}
	if !allow {
		return e
	}
	for _, rule := range slices.Concat(allowRules(), sortRules(), lookbackRules()) {
		e.lists = append(e.lists, listEntry{allowPath, rule})
	}
	e.lists = append(e.lists, listEntry{excludedPath, excludedCommand()})
	return e
}

// everythingOnComputer is everything, and what only the user's own files get.
func everythingOnComputer() known {
	k := everything()
	for i, list := range k.lists {
		if slices.Equal(list.path, allowPath) {
			rules := append(list.spell, lookbackRules()...)
			k.lists[i].ours, k.lists[i].spell = func(s string) bool { return slices.Contains(rules, s) }, rules
		}
	}
	for _, hook := range harnessHooks(Claude) {
		k.commands = append(k.commands, belowCommand(hook.command))
	}
	k.lists = append(k.lists, knownList{path: excludedPath, ours: func(s string) bool { return s == excludedCommand() }, spell: []string{excludedCommand()}})
	return k
}

// otherCommands are the hook commands of ours that e does not have: those from before the plugin
// brought its own, and those with the other choice of --below.
func otherCommands(e entries) []string {
	var out []string
	for _, command := range everythingOnComputer().commands {
		if !slices.ContainsFunc(e.hooks, func(h hookEntry) bool { return h.command == command }) {
			out = append(out, command)
		}
	}
	return out
}

// belowCommand is a hook command that also looks into the repositories below.
func belowCommand(command string) string {
	name := "--harness " + Claude.hookName()
	return strings.Replace(command, name, name+" --below", 1)
}

func computerData(r *rules.Rules) textData {
	d := dataFor(r)
	d.Computer, d.Behind = true, false // only a project says it for its changes
	return d
}

func computerSkill(r *rules.Rules) string { return render("skill.md.tmpl", computerData(r)) }

func computerAgentsBlock(r *rules.Rules, chosen bool) string {
	d := computerData(r)
	d.Chosen = chosen
	return strings.TrimRight(render("agents.md.tmpl", d), "\n")
}

func computerCodexRules() string {
	d := computerData(nil)
	d.LookBack = true
	d.Commands, d.SortWays = everydayCommands, append([]string{"--help"}, sortWays...)
	return render("codex.rules.tmpl", d)
}

// The line in the file of the shell. Two lines are ours, the first of them says so.
func profileMark() string { return "# added by " + brand.Cmd("setup") }

func profileLines(profile, dir string) string {
	if strings.HasSuffix(profile, ".fish") {
		return profileMark() + "\nfish_add_path --path " + shellWord(dir) + "\n"
	}
	return profileMark() + "\nexport PATH=" + shellWord(dir) + ":\"$PATH\"\n"
}

func shellWord(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func (r *run) planProfile(p, dir string) {
	f := r.open(p, shared)
	if r.err != nil {
		return
	}
	lines := profileLines(p, dir)
	switch {
	case f.bar != nil:
		r.report(p, ActionSkipped, f.bar.String()+". Add these lines to it by hand:\n"+lines)
	case strings.Contains(string(f.data), lines):
		r.report(p, ActionUnchanged, "")
	default:
		text := string(withoutProfile(f.data))
		if text != "" && !strings.HasSuffix(text, "\n") {
			text += "\n"
		}
		r.write(f, []byte(text+lines), "")
	}
}

func (r *run) planRemoveProfile(p string) {
	f := r.consult(p, shared)
	if r.err != nil || !f.exists {
		return
	}
	switch out := withoutProfile(f.data); {
	case len(out) == len(f.data):
	case len(out) == 0:
		r.delete(f, "")
	default:
		r.write(f, out, "")
	}
}

// withoutProfile is the file of the shell without our two lines.
func withoutProfile(text []byte) []byte {
	lines := strings.SplitAfter(string(text), "\n")
	var out strings.Builder
	for i := 0; i < len(lines); i++ {
		if strings.TrimRight(lines[i], "\r\n") == profileMark() {
			if i+1 < len(lines) && (strings.HasPrefix(lines[i+1], "export PATH=") || strings.HasPrefix(lines[i+1], "fish_add_path ")) {
				i++
			}
			continue
		}
		out.WriteString(lines[i])
	}
	return []byte(out.String())
}

// ShellProfile is the file that a shell reads at its start, by the value of SHELL.
func ShellProfile(home, shell, zdotdir string) string {
	switch filepath.Base(shell) {
	case "zsh":
		if zdotdir != "" {
			return filepath.Join(zdotdir, ".zshrc")
		}
		return filepath.Join(home, ".zshrc")
	case "bash":
		if runtime.GOOS == "darwin" {
			return filepath.Join(home, ".bash_profile")
		}
		return filepath.Join(home, ".bashrc")
	case "fish":
		return filepath.Join(home, ".config", "fish", "conf.d", brand.Name+".fish")
	}
	return filepath.Join(home, ".profile")
}

// HasProfile reports whether a file of the shell has our lines.
func HasProfile(path string) bool {
	data, err := os.ReadFile(path)
	return err == nil && strings.Contains(string(data), profileMark())
}

// ComputerFiles reports whether a harness has anything of a setup of the whole computer.
func ComputerFiles(c Computer) (claude, codex bool) {
	holds := func(p string) bool {
		data, err := os.ReadFile(p)
		return err == nil && len(data) <= maxFileSize && holdsEntries(data, everythingOnComputer())
	}
	there := func(p string) bool { _, err := os.Lstat(p); return !errors.Is(err, fs.ErrNotExist) }
	skill := filepath.Join("skills", brand.SkillName(), "SKILL.md")
	claude = c.Claude != "" && (there(filepath.Join(c.Claude, skill)) || holds(filepath.Join(c.Claude, "settings.json")))
	codex = c.Codex != "" && (there(filepath.Join(c.Home, ".agents", skill)) || there(filepath.Join(c.Codex, "rules", brand.Name+".rules")) || holds(filepath.Join(c.Codex, "hooks.json")))
	return claude, codex
}
