package setup

import (
	"github.com/ostrenkiy/bycatch/internal/brand"
)

// The Codex plugin: the two skills and the four hooks, for people who add Bycatch in the Codex app
// or with `codex plugin add`. It holds no program, for two reasons that were seen with Codex 0.180:
//
//   - Codex trusts the hooks of a plugin together with every file in it. After any change, also to a
//     file that no hook names, none of them runs until the person has reviewed them again. A plugin that carries the
//     program would ask for that with every release.
//   - It copies a plugin out of a Git repository, whole, and puts nothing of it on the PATH of a session.
//
// So the hooks look for the program on the computer. Where there is none, the start of a session says so, once a
// day, and the setup skill fetches it with the install line after the person said yes. The files change only when the
// texts do.

// CodexPluginDir is the directory of the plugin, here and in the repository of the downloads.
const CodexPluginDir = "codex/" + brand.Name

// CodexMarketplaceFile lists the plugin for Codex. Codex would read Claude Code's list too, but finds
// nothing there: it does not know a plugin that is an archive. Where both files are, it takes this one.
const CodexMarketplaceFile = ".agents/plugins/marketplace.json"

const codexManifestFile = ".codex-plugin/plugin.json"

// CodexPluginFiles returns the plugin tree and the marketplace file that lists it. They are committed here
// and, with each release that changes them, in the repository of the downloads.
func CodexPluginFiles() []File {
	parts := []File{
		{"hooks/hooks.json", formatJSON(jsonFields{
			{"description", phrase("codex-hooks-description")},
			{"hooks", entries{hooks: codexPluginHooks()}.events()},
		})},
		{"hooks/run.sh", render("codex-plugin-run.sh.tmpl", baseData())},
		{"hooks/run.ps1", render("codex-plugin-run.ps1.tmpl", baseData())},
		{"hooks/no-program.txt", render("codex-plugin-no-program.txt.tmpl", baseData())},
		{"skills/" + brand.SkillName() + "/SKILL.md", SkillText()},
		{"skills/setup/SKILL.md", render("skill-setup.md.tmpl", codexData())},
	}
	texts := []string{codexManifest("")}
	for _, f := range parts {
		texts = append(texts, f.Content)
	}
	files := []File{
		{CodexMarketplaceFile, formatJSON(jsonFields{
			{"name", brand.Name},
			{"interface", jsonFields{{"displayName", brand.Title}}},
			{"plugins", []any{jsonFields{
				{"name", brand.Name},
				{"source", jsonFields{{"source", "local"}, {"path", "./" + CodexPluginDir}}},
				// Without a policy an app may hide the plugin or ask for a sign-in that there is none of.
				{"policy", jsonFields{{"installation", "AVAILABLE"}, {"authentication", "ON_USE"}}},
				{"category", "Productivity"},
			}}},
		})},
		{CodexPluginDir + "/" + codexManifestFile, codexManifest("0.0.0-" + pluginVersion(texts...))},
	}
	for _, f := range parts {
		files = append(files, File{CodexPluginDir + "/" + f.Path, f.Content})
	}
	return files
}

func codexData() textData {
	d := baseData()
	d.Codex = true
	return d
}

func codexManifest(version string) string {
	description := phrase("codex-plugin-description")
	return formatJSON(jsonFields{
		{"name", brand.Name},
		{"version", version},
		{"description", description},
		{"author", jsonFields{{"name", phrase("authors")}}},
		{"license", pluginLicense},
		// The app offers this skill as the next step once the plugin is installed.
		{"onboardingSkill", "./skills/setup/SKILL.md"},
		{"interface", jsonFields{
			{"displayName", brand.Title},
			{"shortDescription", brand.Tagline},
			{"longDescription", description},
			{"category", "Productivity"},
		}},
	})
}

// codexPluginHooks are the hooks of the loop, started through the plugin's own file, which knows the
// places a program can be in. The Codex app of a Mac has no PATH of a shell.
func codexPluginHooks() []hookEntry {
	hooks := harnessHooks(Codex)
	for i := range hooks {
		sub := hookSub(hooks[i].event)
		hooks[i].command = `sh "$PLUGIN_ROOT/hooks/run.sh" ` + sub
		hooks[i].windows = `& ([scriptblock]::Create((Get-Content -Raw -LiteralPath (Join-Path $env:PLUGIN_ROOT 'hooks\run.ps1')))) ` + sub + `; exit 0`
		hooks[i].says = brand.Title + ": " + codexSays[hooks[i].event]
	}
	return hooks
}

// codexSays names each hook for the person who is asked to trust it.
var codexSays = map[string]string{
	eventStart: "show what is still open",
	eventFile:  "look for an older note about the changed file",
	eventStop:  "ask about notes that have no home yet",
	eventEnd:   "record the end of the session",
}

// hookSub is how the program calls the hook of an event.
func hookSub(event string) string {
	return map[string]string{eventStart: hookStart, eventFile: hookFile, eventStop: hookStop, eventEnd: hookEnd}[event]
}
