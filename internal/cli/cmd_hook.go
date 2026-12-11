package cli

// Placeholder: the hook command is registered so that the root help, the help of the
// command and the parsing framework are complete; the engineer who builds it replaces
// this file.

func init() {
	register(&Command{
		Name:      "hook",
		Summary:   "harness hooks: session-start and session-end (JSON on stdin)",
		Help:      hookHelp,
		Run:       notBuilt,
		Unbuilt:   true,
		NoJSON:    true,
		NeverFail: true,
	})
}

const hookHelp = `usage: {cmd} hook session-start | session-end --harness NAME

The entry point for harness hooks. It reads the hook's JSON on stdin and
never fails the session.

This command is not built yet.
`
