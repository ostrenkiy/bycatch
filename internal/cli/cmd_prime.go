package cli

import (
	"strconv"

	"github.com/spf13/pflag"

	"github.com/ostrenkiy/tq/internal/api"
	"github.com/ostrenkiy/tq/internal/brand"
)

func init() {
	register(&Command{
		Name:    "prime",
		Summary: "session briefing: your claims, the queue, open questions",
		Help:    primeHelp,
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

// primeDefaultTokens is the budget the core uses when none is given (DESIGN section 5).
// The command needs it only to name a larger one when something was left out.
const primeDefaultTokens = 600

func runPrime(c *Context) error {
	args := api.PrimeArgs{Limit: c.Count("limit"), MaxTokens: c.Count("max-tokens")}

	var res api.PrimeResult
	if err := c.Call(api.OpPrime, args, &res); err != nil {
		return err
	}
	if c.JSON {
		return c.PrintJSON(res)
	}
	if res.Now.IsZero() {
		res.Now = c.Now()
	}
	budget := args.MaxTokens
	if budget == 0 {
		budget = primeDefaultTokens
	}
	more := brand.Cmd("prime", "--max-tokens", strconv.Itoa(2*budget))
	c.Printf("%s", primeText(res, primeFull(more)))
	return nil
}
