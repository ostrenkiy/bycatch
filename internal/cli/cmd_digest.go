package cli

// Placeholder: the digest command is registered so that the root help, the help of the
// command and the parsing framework are complete; the engineer who builds it replaces
// this file.

func init() {
	register(&Command{
		Name:    "digest",
		Summary: "what needs a person, then what was done; --push posts it",
		Help:    digestHelp,
		Run:     notBuilt,
		Unbuilt: true,
	})
}

const digestHelp = `usage: {cmd} digest [--since DURATION] [--limit N] [--push]

The summary a person reads: what needs them first, then finished work, stuck
tasks, new tasks filed by agents and what was groomed.

This command is not built yet.
`
