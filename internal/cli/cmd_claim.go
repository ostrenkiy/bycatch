package cli

// Placeholder: the claim command is registered so that the root help, the help of the
// command and the parsing framework are complete; the engineer who builds it replaces
// this file.

func init() {
	register(&Command{
		Name:    "claim",
		Summary: "take a task atomically; --next takes the top ready one",
		Help:    claimHelp,
		Run:     notBuilt,
		Unbuilt: true,
	})
}

const claimHelp = `usage: {cmd} claim T | --next [--label L]... [--ttl DURATION] [--self-check]

Takes a task for this session and prints its brief.

This command is not built yet.
`
