package cli

// Placeholder: the ask command is registered so that the root help, the help of the
// command and the parsing framework are complete; the engineer who builds it replaces
// this file.

func init() {
	register(&Command{
		Name:    "ask",
		Summary: "park a task on a question for a person",
		Help:    askHelp,
		Run:     notBuilt,
		Unbuilt: true,
	})
}

const askHelp = `usage: {cmd} ask [T] TEXT [--problem | --approval] [--general]

Raises a question only a person can settle; the task leaves the ready queue
until it is answered.

This command is not built yet.
`
