package cli

// Placeholder: the init command is registered so that the root help, the help of the
// command and the parsing framework are complete; the engineer who builds it replaces
// this file.

func init() {
	register(&Command{
		Name:    "init",
		Summary: "set up the project in a repo and install the plugin files",
		Help:    initHelp,
		Run:     notBuilt,
		Unbuilt: true,
	})
}

const initHelp = `usage: {cmd} init [--project NAME] [--server URL] [--only claude|codex]
       [--no-allow] [--remove]

Sets a repository up for Claude Code and Codex: the project file, the skill,
the session hooks and the AGENTS.md block. --remove takes them out again.

This command is not built yet.
`
