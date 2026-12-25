package setup

import (
	"strings"

	"github.com/ostrenkiy/bycatch/internal/brand"
)

// A repository that was set up under the product's former name goes on working as it is:
// its project file and its rules file are read under their former names (brand.Settled).
// `init` brings it over to the name of today, in files that a person sees in the diff and
// commits: what is ours is written under the new name and taken out under the former one.
//
// One thing stays: the sandbox paths of the former data directory. The stores may still
// lie there, on this computer or on a colleague's, and a sandboxed command could not
// reach them without. --remove takes them out with the rest.

func formerClaudeSkillPath() string { return ".claude/skills/" + brand.Former + "/SKILL.md" }
func formerCodexSkillPath() string  { return ".agents/skills/" + brand.Former + "/SKILL.md" }
func formerCodexRulesPath() string  { return ".codex/rules/" + brand.Former + ".rules" }

// formerly is a text of ours, a hook command or an allow rule, as the former name had it.
func formerly(s string) string { return strings.ReplaceAll(s, brand.Name, brand.Former) }

// formerEntries is what an install takes out of a settings file: the hooks of the former
// name, and its allow rules unless the run is to leave those alone.
func formerEntries(allow bool) known {
	var k known
	for _, h := range allHarnesses {
		for _, hook := range loopHooks(h) {
			k.commands = append(k.commands, formerly(hook.command))
		}
	}
	if allow {
		var spell []string
		for _, rule := range allowRules() {
			spell = append(spell, formerly(rule))
		}
		k.lists = []knownList{{path: allowPath, ours: isFormerAllowRule, spell: spell}}
	}
	return k
}

func isFormerAllowRule(s string) bool {
	for _, command := range everydayCommands {
		if s == formerly(allowRule(command)) {
			return true
		}
	}
	return false
}

// settledPath is where a file of ours is now: at its path, or at the one of the former name
// where only that is there.
func (r *run) settledPath(path, former string) string {
	if !r.there(path) && r.there(former) {
		return former
	}
	return path
}

// planRemoveFormer takes out a file that is ours as a whole and has its former name. Most
// repositories have none, and then there is nothing to report.
func (r *run) planRemoveFormer(p string) {
	if r.err == nil && r.there(p) {
		r.planRemoveOwned(p)
	}
}

// moveFormer plans a file of the former name under the name of today, with text for what it
// holds. The settings in it stay as they are.
func (r *run) moveFormer(f file, to, text, note string) {
	there := r.open(to, owned)
	if r.err != nil {
		return
	}
	r.write(there, []byte(renamedComments(text)), joinNotes("this was "+f.path+", from before the product was renamed", note))
	r.delete(f, "")
}

// renamedComments is a project file or a rules file with the product's name put right where
// init wrote it: in comments. The settings are the repository's own and stay as they are.
func renamedComments(text string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		at := strings.Index(line, "#")
		if at < 0 || strings.ContainsAny(line[:at], `"'`) {
			continue
		}
		comment := line[at:]
		if rest, ok := strings.CutPrefix(comment, "# "+brand.Former+": "); ok {
			comment = "# " + brand.Title + ": " + rest
		}
		comment = strings.ReplaceAll(comment, "`"+brand.Former+" ", "`"+brand.Name+" ")
		lines[i] = line[:at] + strings.ReplaceAll(comment, "tracker of "+brand.Former+" itself", "tracker of "+brand.Title+" itself")
	}
	return strings.Join(lines, "\n")
}

// coversFormer reports whether the store is still in a default data directory of the former
// name and the sandbox entries reach it there, because an install of that time wrote them.
func (r *run) coversFormer(base, project string) bool {
	if !defaultDataDir(base, brand.Former) {
		return false
	}
	settings := r.consult(claudeSettingsPath, shared)
	return strings.Contains(string(settings.data), "/"+brand.Former+"/"+project+`"`)
}
