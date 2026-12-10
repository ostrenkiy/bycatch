package cli

// Placeholder: the cancel command is registered so that the root help, the help of the
// command and the parsing framework are complete; the engineer who builds it replaces
// this file.

func init() {
	register(&Command{
		Name:    "cancel",
		Summary: "cancel a task, or merge it into another with --dup-of",
		Help:    cancelHelp,
		Run:     notBuilt,
		Unbuilt: true,
	})
}

const cancelHelp = `usage: {cmd} cancel T [TEXT] [--reason TEXT] [--dup-of T]
       [--for PERSON | --confirmed Q]

Cancels a task, or folds it into another one. Both can be undone.

This command is not built yet.
`
