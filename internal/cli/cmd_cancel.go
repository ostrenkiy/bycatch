package cli

import (
	"strings"

	"github.com/spf13/pflag"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

func init() {
	register(&Command{
		Name:    "cancel",
		Summary: "cancel a task, or merge it into another with --dup-of",
		Help:    cancelHelp,
		Flags: func(f *pflag.FlagSet) {
			f.String("reason", "", "")
			f.String("because", "", "")
			f.String("dup-of", "", "")
			f.String("for", "", "")
			f.String("confirmed", "", "")
		},
		Run: runCancel,
	})
}

const cancelHelp = `usage: {cmd} cancel T [TEXT] [--reason TEXT] [--dup-of T]
       [--for PERSON | --confirmed Q]

Cancels a task with a reason, or merges it into another task. Both can be
undone, and the command that undoes it is printed.

  TEXT             why: an argument, or the value of --reason (--because
                   means the same). It may be - to read it from stdin.
  --dup-of T       merge into T, which keeps the work: this task's title
                   becomes an alias of T, and what waited on this task waits
                   on T

A task that a person filed is guarded. An agent needs one of:
  --confirmed Q    the question in which a person approved it
  --for PERSON     the person who said so
To ask first: {cmd} ask T --approval "..."

Children that are still live stay where they are and are reported.

examples:
  {cmd} cancel T-90 "superseded by the new export"
  {cmd} cancel T-87 --dup-of T-41
`

func runCancel(c *Context) error {
	a := c.Args()
	args := api.CancelArgs{Task: a.ID(api.PrefixTask)}
	text := a.OptText("text")
	args.Reason = writeReason(c, text, "reason", "because")
	args.DupOf = c.ID("dup-of", api.PrefixTask)
	args.For = writePerson(c, "for")
	args.Confirmed = c.ID("confirmed", api.PrefixQuestion)
	id := writeHintID(args.Task, api.PrefixTask)
	switch {
	case api.LooksLikeID(text) && args.DupOf == "":
		// `cancel T-87 T-41` is a merge that left out its flag. Taking T-41 for the
		// reason would cancel T-87 outright, with a reason that says nothing.
		c.Fail(usagef("%s is an id where the reason goes", text).
			Hint("to merge %s into it: %s", id, brand.Cmd("cancel", id, "--dup-of", text)).
			Hint("if that really is the reason, give it with --reason"))
	case args.For != "" && args.Confirmed != "":
		c.Fail(usagef("--for and --confirmed do not go together: one of them says who approved it").
			Hint("keep --confirmed %s if a person approved it in that question", args.Confirmed).
			Hint("keep --for %s if that person said so outside a question", args.For))
	case strings.TrimSpace(args.Reason) == "" && args.DupOf == "":
		c.Fail(usagef("missing the reason: a cancel says why, or names the task it duplicates").
			Hint("%s", brand.Cmd("cancel", id, `"why it is not needed"`)).
			Hint("if another task covers the same work, merge instead: add --dup-of and that task's id"))
	}

	var res api.CancelResult
	if err := c.Call(api.OpCancel, args, &res); err != nil {
		return err
	}
	if res.Task.ID == "" {
		return writeEmptyResult(api.OpCancel)
	}
	if c.JSON {
		return c.PrintJSON(res)
	}

	t := res.Task
	switch {
	case res.Already:
		c.Printf("%s was already canceled; nothing changed\n", t.ID)
	case res.MergedInto != "":
		c.Printf("merged %s into %s\n", writeName(t), res.MergedInto)
	default:
		c.Printf("canceled %s\n", writeName(t))
	}
	for _, what := range res.Moved {
		writeFact(c, "moved", "%s", what)
	}
	for _, what := range res.Left {
		writeFact(c, "left behind", "%s", what)
	}
	if len(res.Orphans) > 0 {
		writeFact(c, "orphans", "%s (live children, left under a canceled parent; %s lists them)", strings.Join(res.Orphans, ", "), brand.Cmd("groom"))
	}
	if len(res.Questions) > 0 {
		writeFact(c, "quiet", "%s (unanswered questions of this task; they ask nothing of a person while it is closed)", strings.Join(res.Questions, ", "))
	}
	undo := res.Undo
	if undo == "" {
		// Reopening a canceled task is what undoes it (rule 7), whatever the answer
		// left out.
		undo = brand.Cmd("reopen", t.ID)
	}
	writeFact(c, "undo", "%s", undo)
	return nil
}
