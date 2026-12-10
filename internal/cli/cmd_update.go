package cli

// Placeholder: the update command is registered so that the root help, the help of the
// command and the parsing framework are complete; the engineer who builds it replaces
// this file.

func init() {
	register(&Command{
		Name:    "update",
		Summary: "edit fields and links; --release gives a claim back",
		Help:    updateHelp,
		Run:     notBuilt,
		Unbuilt: true,
	})
}

const updateHelp = `usage: {cmd} update T [--title TEXT] [--why TEXT] [--priority N] [flags]

Edits a task's fields, criteria, links and tags.

This command is not built yet.
`
