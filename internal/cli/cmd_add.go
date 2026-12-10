package cli

// Placeholder: the add command is registered so that the root help, the help of the
// command and the parsing framework are complete; the engineer who builds it replaces
// this file.

func init() {
	register(&Command{
		Name:    "add",
		Summary: "file a task; stops and shows likely duplicates before creating",
		Help:    addHelp,
		Run:     notBuilt,
		Unbuilt: true,
	})
}

const addHelp = `usage: {cmd} add TITLE [--why TEXT] [--done-when TEXT]... [flags]

Files a task. When a likely duplicate exists nothing is created and the
matches are listed.

This command is not built yet.
`
