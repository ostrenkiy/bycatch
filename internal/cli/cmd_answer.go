package cli

import (
	"strings"

	"github.com/spf13/pflag"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

func init() {
	register(&Command{
		Name:    "answer",
		Summary: "answer a question; its task returns to the queue",
		Help:    answerHelp,
		Flags: func(f *pflag.FlagSet) {
			f.String("for", "", "")
			f.Bool("withdraw", false, "")
		},
		Run: runAnswer,
	})
}

const answerHelp = `usage: {cmd} answer Q TEXT [--for PERSON] [--withdraw]

Settles a question. The task that was parked on it returns to the queue.

  --for PERSON   the person whose answer this is, when an agent passes it on
  --withdraw     the question is no longer needed; TEXT says why

A person answers directly. An agent needs --for or --withdraw: questions are
there so that a person looks. A problem that the retry cap raised cannot be
withdrawn; a person has to answer it.
TEXT may be - to read it from stdin.

examples:
  {cmd} answer Q-7 "Keep v1 until March"
  {cmd} answer Q-7 "Keep v1 until March" --for ana
  {cmd} answer Q-9 "T-5 was closed another way" --withdraw
`

func runAnswer(c *Context) error {
	a := c.Args()
	args := api.AnswerArgs{
		Question: a.ID(api.PrefixQuestion),
		For:      writePerson(c, "for"),
		Withdraw: c.Bool("withdraw"),
	}
	id := writeHintID(args.Question, api.PrefixQuestion)
	switch {
	case a.More():
		args.Text = a.Text("answer")
	case args.Withdraw:
		c.Fail(usagef("missing text: say why %s is no longer needed", id).
			Hint("%s", brand.Cmd("answer", id, `"why it is no longer needed"`, "--withdraw")))
	default:
		c.Fail(usagef("missing answer").
			Hint("%s", brand.Cmd("answer", id, `"the answer"`)))
	}

	var res api.AnswerResult
	if err := c.Call(api.OpAnswer, args, &res); err != nil {
		return err
	}
	if res.Question.ID == "" {
		return writeEmptyResult(api.OpAnswer)
	}
	if c.JSON {
		return c.PrintJSON(res)
	}

	q := res.Question
	how := "answered"
	if q.Status == api.QuestionWithdrawn {
		how = "withdrew"
	}
	relayed := ""
	if q.AnsweredFor != "" {
		relayed = " for " + q.AnsweredFor
	}
	if res.Already {
		c.Printf("%s already has this answer; nothing changed\n", q.ID)
	} else {
		c.Printf("%s %s%s\n", how, q.ID, relayed)
	}
	if t := res.Task; t != nil {
		// Other questions or blockers may still hold the task: its state says so.
		writeFact(c, "task", "%s", taskLine(*t, strings.TrimPrefix(writeNow(*t), ", ")))
	}
	return nil
}
