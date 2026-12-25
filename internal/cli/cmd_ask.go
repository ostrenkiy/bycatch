package cli

import (
	"github.com/spf13/pflag"

	"github.com/ostrenkiy/bycatch/internal/api"
)

func init() {
	register(&Command{
		Name:    "ask",
		Summary: "park a task on a question for a person",
		Help:    askHelp,
		Flags: func(f *pflag.FlagSet) {
			f.Bool("problem", false, "")
			f.Bool("approval", false, "")
			f.Bool("general", false, "")
		},
		Run: runAsk,
	})
}

const askHelp = `usage: {cmd} ask [T] TEXT [--problem | --approval] [--general]

Raises a question that only a person can settle. The task leaves the ready
queue until it is answered, and a claim this session holds on it is given
back. Without T the question is about the one task this session holds, or
about no task when it holds none.

  --problem    something is wrong with the task or the environment, such as
               a missing credential or a task that contradicts itself
  --approval   permission for something that is guarded, such as canceling a
               task that a person filed
  --general    about no task, even while this session holds one

TEXT may be - to read it from stdin. The person finds the question in
{cmd} digest and settles it with {cmd} answer.

examples:
  {cmd} ask T-41 "Keep the v1 API, or may it break?"
  {cmd} ask --problem "The staging token in CI has expired"
  {cmd} ask T-5 --approval "Cancel this? The new export covers it."
`

func runAsk(c *Context) error {
	a := c.Args()
	args := api.AskArgs{
		Task:    a.OptID(api.PrefixTask),
		Text:    a.Text("text"),
		General: c.Bool("general"),
	}
	switch writeSwitch(c, "a question has one kind", "problem", "approval") {
	case "problem":
		args.Kind = api.QuestionKindProblem
	case "approval":
		args.Kind = api.QuestionKindApproval
	}
	if args.General && args.Task != "" {
		c.Fail(usagef("--general asks about no task, but %s is named", args.Task).
			Hint("to ask about %s, leave --general out", args.Task).
			Hint("to ask about no task, leave %s out", args.Task))
	}

	var res api.AskResult
	if err := c.Call(api.OpAsk, args, &res); err != nil {
		return err
	}
	if res.Question.ID == "" {
		return writeEmptyResult(api.OpAsk)
	}
	if c.JSON {
		return c.PrintJSON(res)
	}

	q := res.Question
	about := ", about no task"
	if q.Task != "" {
		about = " about " + q.Task
		if q.TaskTitle != "" {
			about += " " + title(q.TaskTitle)
		}
	}
	kind := ""
	if q.Kind != "" && q.Kind != api.QuestionKindQuestion {
		kind = " (" + q.Kind + ")"
	}
	if res.Already {
		c.Printf("%s already asks this%s; nothing changed\n", q.ID, about)
	} else {
		c.Printf("+ %s asked%s%s\n", q.ID, kind, about)
	}
	if res.Parked != "" {
		writeFact(c, "parked", "%s is out of the ready queue until %s is answered", res.Parked, q.ID)
	}
	if res.Released {
		task := res.Parked
		if task == "" {
			task = q.Task
		}
		writeFact(c, "released", "your claim on %s was given back", task)
	}
	return nil
}
