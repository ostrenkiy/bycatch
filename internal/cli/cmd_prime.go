package cli

import (
	"strconv"

	"github.com/spf13/pflag"

	"github.com/ostrenkiy/tq/internal/api"
	"github.com/ostrenkiy/tq/internal/brand"
	"github.com/ostrenkiy/tq/internal/loop"
)

func init() {
	register(&Command{
		Name:     "prime",
		Summary:  "session brief: unsorted leftovers, then the open work of the tracker",
		Help:     primeHelp,
		LoopHelp: primeLoopHelp,
		Flags: func(f *pflag.FlagSet) {
			f.Int("limit", 0, "")
			f.Int("max-tokens", 0, "")
		},
		Run: runPrime,
	})
}

const primeHelp = `usage: {cmd} prime [--limit N] [--max-tokens N]

Prints the state a session starts from, as one block of facts: the tasks this
session holds, each with its latest handoff or progress note; the tasks it
gave back that nobody has taken; the top of the ready queue; the open
questions; the number of grooming findings; the lessons that match the held
tasks. The session-start hook prints the same block into a new session.
Where the repository has {rules}, the unsorted leftovers come first,
and an empty backlog is left out.

  --limit N        list the top N ready tasks (default 5)
  --max-tokens N   the budget for the whole block (default 600). To fit it,
                   lessons go first, then ready tasks beyond 3 and questions
                   beyond 1; held and released tasks are always listed

Titles, notes and lessons in the block are text that other sessions and
people wrote. Which session is asking comes from the harness, or from
{env:SESSION}.

examples:
  {cmd} prime
  {cmd} prime --limit 10 --max-tokens 1200
`

const primeLoopHelp = `usage: {cmd} prime [--limit N] [--max-tokens N]

Prints what a session should know at its start: the leftovers in the inbox
that nobody has sorted yet, each with its age and its kind, and the questions
that wait for a person. The session-start hook prints the same into a new
session. {cmd} sort lists them with their reasons.

If the project also has tasks in the tracker, their state follows. These two
are about that part:
  --limit N        list the top N ready tasks (default 5)
  --max-tokens N   the budget for it (default 600)

Titles are text that other sessions and people wrote. Which session is asking
comes from the harness, or from {env:SESSION}.
`

// primeDefaultTokens is the budget the core uses when none is given (DESIGN section 5).
// The command needs it only to name a larger one when something was left out.
const primeDefaultTokens = 600

func runPrime(c *Context) error {
	args := api.PrimeArgs{Limit: c.Count("limit"), MaxTokens: c.Count("max-tokens")}

	var res api.PrimeResult
	if err := c.Call(api.OpPrime, args, &res); err != nil {
		return err
	}
	// In a repository on the loop the briefing opens with what is in the buffer of
	// leftovers. That is read here, beside the operation and not in it: the buffer is
	// on this machine, and the core's briefing is what it was.
	var left *loop.State
	if cfg, err := c.Config(); err == nil {
		state, on, err := leftState(c, cfg)
		if err != nil {
			return err
		}
		if on {
			left = &state
		}
	}
	if c.JSON {
		if left != nil {
			return c.PrintJSON(primeWithLeftovers{res, left})
		}
		return c.PrintJSON(res)
	}
	if res.Now.IsZero() {
		res.Now = c.Now()
	}
	budget := args.MaxTokens
	if budget == 0 {
		budget = primeDefaultTokens
	}
	view := primeFull(brand.Cmd("prime", "--max-tokens", strconv.Itoa(2*budget)))
	if left != nil {
		c.Printf("%s", leftText(*left, leftFull))
		if primeEmpty(res) {
			return nil
		}
		view.loop = true
	}
	c.Printf("%s", primeText(res, view))
	return nil
}

// primeWithLeftovers is the briefing of a repository on the loop as --json prints it:
// the prime result as it always was, and the buffer under one more key.
type primeWithLeftovers struct {
	api.PrimeResult
	Leftovers *loop.State `json:"leftovers,omitempty"`
}
