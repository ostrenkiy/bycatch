package cli

// Placeholder: the reopen command is registered so that the root help, the help of the
// command and the parsing framework are complete; the engineer who builds it replaces
// this file.

func init() {
	register(&Command{
		Name:    "reopen",
		Summary: "send a task back with the specific failure; undo a cancel or merge",
		Help:    reopenHelp,
		Run:     notBuilt,
		Unbuilt: true,
	})
}

const reopenHelp = `usage: {cmd} reopen T [TEXT] [--because TEXT]

Makes a task live again: a done one with the failure, a canceled or merged
one by undoing that.

This command is not built yet.
`
