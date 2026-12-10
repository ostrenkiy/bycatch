package cli

// Placeholder: the answer command is registered so that the root help, the help of the
// command and the parsing framework are complete; the engineer who builds it replaces
// this file.

func init() {
	register(&Command{
		Name:    "answer",
		Summary: "answer a question; its task returns to the queue",
		Help:    answerHelp,
		Run:     notBuilt,
		Unbuilt: true,
	})
}

const answerHelp = `usage: {cmd} answer Q TEXT [--for PERSON] [--withdraw]

Settles a question.

This command is not built yet.
`
