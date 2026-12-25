package cli

import (
	"strings"

	"github.com/spf13/pflag"

	"github.com/ostrenkiy/bycatch/internal/api"
)

func init() {
	register(&Command{
		Name:    "reopen",
		Summary: "send a task back with the specific failure; undo a cancel or merge",
		Help:    reopenHelp,
		Flags: func(f *pflag.FlagSet) {
			f.String("because", "", "")
			f.String("reason", "", "")
		},
		Run: runReopen,
	})
}

const reopenHelp = `usage: {cmd} reopen T [TEXT] [--because TEXT]

Makes a task live again.

  a done task       goes back to the queue. TEXT is required: the specific
                    failure, which is kept on the task as a problem note.
  a canceled task   the cancel is undone
  a merged task     the merge is undone: what moved to the other task goes back

TEXT is an argument or the value of --because; --reason means the same.
It may be - to read it from stdin.

Done goals above the task become live again with it, so that they are checked
again. Sending a done task back counts toward the retry cap: after three
bounces a task is held until a person has looked at it.

examples:
  {cmd} reopen T-38 "fails again on CI since the clock change"
  {cmd} reopen T-87
`

func runReopen(c *Context) error {
	a := c.Args()
	args := api.ReopenArgs{Task: a.ID(api.PrefixTask)}
	args.Because = writeReason(c, a.OptText("text"), "because", "reason")

	var res api.ReopenResult
	if err := c.Call(api.OpReopen, args, &res); err != nil {
		return err
	}
	if res.Task.ID == "" {
		return writeEmptyResult(api.OpReopen)
	}
	if c.JSON {
		return c.PrintJSON(res)
	}

	t := res.Task
	switch {
	case res.Already:
		c.Printf("%s was already reopened by this session; nothing changed\n", t.ID)
	case res.Undid != "":
		c.Printf("reopened %s (%s undone)%s\n", writeName(t), res.Undid, writeNow(t))
	default:
		c.Printf("reopened %s%s\n", writeName(t), writeNow(t))
	}
	for _, what := range res.Restored {
		writeFact(c, "restored", "%s", what)
	}
	if len(res.Reopened) > 0 {
		// A done task has no live children, so its done ancestors came back with it.
		writeFact(c, "also reopened", "%s (done above it; to be checked again)", strings.Join(res.Reopened, ", "))
	}
	writeCheckFailed(c, res.CheckFailed)
	writeRaised(c, res.Raised)
	return nil
}
