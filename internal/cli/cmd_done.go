package cli

// Placeholder: the done command is registered so that the root help, the help of the
// command and the parsing framework are complete; the engineer who builds it replaces
// this file.

func init() {
	register(&Command{
		Name:    "done",
		Summary: "close a task with a one-line outcome and evidence",
		Help:    doneHelp,
		Run:     notBuilt,
		Unbuilt: true,
	})
}

const doneHelp = `usage: {cmd} done T --outcome TEXT --evidence TEXT [--self-check]

Closes a task with a one-line result for a person and what proves it.

This command is not built yet.
`
