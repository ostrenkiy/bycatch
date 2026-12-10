package cli

// Placeholder: the ready command is registered so that the root help, the help of the
// command and the parsing framework are complete; the engineer who builds it replaces
// this file.

func init() {
	register(&Command{
		Name:    "ready",
		Summary: "the ready queue in hand-out order",
		Help:    readyHelp,
		Run:     notBuilt,
		Unbuilt: true,
	})
}

const readyHelp = `usage: {cmd} ready [--limit N] [--label L]...

Lists the tasks a session could claim now, in the order claim --next hands
them out.

This command is not built yet.
`
