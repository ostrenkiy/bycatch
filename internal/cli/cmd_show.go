package cli

// Placeholder: the show command is registered so that the root help, the help of the
// command and the parsing framework are complete; the engineer who builds it replaces
// this file.

func init() {
	register(&Command{
		Name:    "show",
		Summary: "the full brief for one task, within a token budget",
		Help:    showHelp,
		Run:     notBuilt,
		Unbuilt: true,
	})
}

const showHelp = `usage: {cmd} show ID [--max-tokens N] [--notes N|all]

Prints everything a session with no memory needs to pick a task up; also
shows a question (Q-n) or a lesson (L-n).

This command is not built yet.
`
