package cli

// Placeholder: the note command is registered so that the root help, the help of the
// command and the parsing framework are complete; the engineer who builds it replaces
// this file.

func init() {
	register(&Command{
		Name:    "note",
		Summary: "append progress, a handoff, a decision or a lesson",
		Help:    noteHelp,
		Run:     notBuilt,
		Unbuilt: true,
	})
}

const noteHelp = `usage: {cmd} note [T] TEXT [--handoff | --decision | --problem | --lesson KIND]

Appends a note to a task. A handoff also gives the claim back.

This command is not built yet.
`
