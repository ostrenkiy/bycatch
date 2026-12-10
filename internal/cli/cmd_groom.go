package cli

// Placeholder: the groom command is registered so that the root help, the help of the
// command and the parsing framework are complete; the engineer who builds it replaces
// this file.

func init() {
	register(&Command{
		Name:    "groom",
		Summary: "what is wrong with the backlog, with the command that fixes each",
		Help:    groomHelp,
		Run:     notBuilt,
		Unbuilt: true,
	})
}

const groomHelp = `usage: {cmd} groom [--limit N] [--check]

Lists findings with ids, a reason and a suggested command. Nothing listed
means the backlog is clean.

This command is not built yet.
`
