package cli

import (
	"strings"

	"github.com/spf13/pflag"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

func init() {
	register(&Command{
		Name:    "done",
		Summary: "close a task with a one-line outcome and evidence",
		Help:    doneHelp,
		Flags: func(f *pflag.FlagSet) {
			f.String("outcome", "", "")
			f.String("evidence", "", "")
			f.Bool("self-check", false, "")
		},
		Run: runDone,
	})
}

const doneHelp = `usage: {cmd} done T --outcome TEXT --evidence TEXT [--self-check]

Closes a task this session holds, or an open one that nobody holds. Tasks
that waited on it become ready by themselves.

  --outcome TEXT    one line for a person: what is true now
  --evidence TEXT   what proves it: the command that was run, the test, the
                    commit
  --self-check      close a goal although this session did some of its
                    children; the log records that the check was not
                    independent

A goal is closed by its completion check: compare the result with the goal's
own done-when, then close it with the evidence, or send work back with
{cmd} reopen. Repeating done on a task this session closed changes nothing.
Each TEXT may be - to read it from stdin.

example:
  {cmd} done T-41 --outcome "the login test no longer flakes" \
      --evidence "go test -count=200 ./auth passes; fixed in 4e1f"
`

func runDone(c *Context) error {
	a := c.Args()
	args := api.DoneArgs{
		Task:      a.ID(api.PrefixTask),
		Outcome:   c.Text("outcome"),
		Evidence:  c.Text("evidence"),
		SelfCheck: c.Bool("self-check"),
	}
	shape := brand.Cmd("done", writeHintID(args.Task, api.PrefixTask), "--outcome", `"what is true now"`, "--evidence", `"what proves it"`)
	var missing []string
	if strings.TrimSpace(args.Outcome) == "" {
		missing = append(missing, "--outcome")
	}
	if strings.TrimSpace(args.Evidence) == "" {
		missing = append(missing, "--evidence")
	}
	switch {
	case a.More():
		// The usual guess of a caller with no memory: the outcome as an argument.
		c.Fail(usagef("done takes the outcome and the evidence as flags, not as arguments").Hint("%s", shape))
	case len(missing) > 0:
		c.Fail(usagef("missing %s: a task is closed with what is true now and what proves it", strings.Join(missing, " and ")).
			Hint("%s", shape))
	}

	var res api.DoneResult
	if err := c.Call(api.OpDone, args, &res); err != nil {
		return err
	}
	if res.Task.ID == "" {
		return writeEmptyResult(api.OpDone)
	}
	if c.JSON {
		return c.PrintJSON(res)
	}

	t := res.Task
	check := ""
	if res.Check != "" {
		check = ", completion check: " + res.Check
	}
	if res.Already {
		c.Printf("%s was already done by this session%s; nothing changed\n", t.ID, check)
	} else {
		c.Printf("done %s%s\n", writeName(t), check)
	}
	for _, r := range res.NowReady {
		writeFact(c, "now ready", "%s", taskLine(r))
	}
	return nil
}
