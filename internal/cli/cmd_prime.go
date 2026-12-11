package cli

// Placeholder: the prime command is registered so that the root help, the help of the
// command and the parsing framework are complete; the engineer who builds it replaces
// this file.

func init() {
	register(&Command{
		Name:    "prime",
		Summary: "session briefing: your claims, the queue, open questions",
		Help:    primeHelp,
		Run:     notBuilt,
		Unbuilt: true,
	})
}

const primeHelp = `usage: {cmd} prime [--limit N] [--max-tokens N]

Prints the state a session starts from: its claims, the top of the ready
queue, open questions and the grooming count.

This command is not built yet.
`
