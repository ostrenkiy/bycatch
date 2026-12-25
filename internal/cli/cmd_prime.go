package cli

import (
	"strconv"

	"github.com/spf13/pflag"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/loop"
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
			f.Bool("overview", false, "")
			f.Bool("mine", false, "")
			f.Bool("told", false, "")
			f.Bool("change", false, "")
			f.String("from", "", "")
			f.Bool("caught", false, "")
			f.String("since", "", "")
		},
		Run: runPrime,
	})
}

const primeHelp = `usage: {cmd} prime [--limit N] [--max-tokens N]
       {cmd} prime --overview [--from -] [--limit N]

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

Titles, notes and lessons are text that others wrote. --overview and
--mine [--told], --change and --caught [--since 7d] are for a repository
with {rules}.
`

const primeLoopHelp = `usage: {cmd} prime [--limit N] [--max-tokens N]
       {cmd} prime --overview [--from -] [--limit N]
       {cmd} prime --mine [--told] | --change | --caught [--since 7d]

Prints what a session should know at its start: the leftovers in the inbox
that nobody has sorted yet, each with its age and its kind, and the questions
that wait for a person, as the session-start hook does. {cmd} sort lists
them with their reasons.
  --overview       answer "what now?" instead, from the inbox and from tasks in
                   files: what waits for a person, what is next or in progress
  --mine           what your own session noted, and how to sort it. --told adds
                   how to look back at what you only told the person
  --change         what to tell the reviewers of this branch that it left behind
  --from -         take the open tasks of a tracker or any other tool from
                   stdin: a line of JSON for each with place, title, text and
                   updated, and where it holds "next", "active" or "waits":
                   true, a day in look_on, or "merge": true for a pull request
  --limit N        lines in each part of it, or ready tasks of {name}'s own
                   tracker, whose state follows the brief (default 5)
  --max-tokens N   the budget for that state (default 600)
  --caught         count what was caught in 7 days, and what became of it

Titles are text that others wrote.
`

// primeDefaultTokens is the budget the core uses when none is given (DESIGN section 5).
// The command needs it only to name a larger one when something was left out.
const primeDefaultTokens = 600

func runPrime(c *Context) error {
	if c.Bool("caught") {
		return runCaught(c)
	}
	if c.Has("since") {
		return usagef("--since says how far back --caught counts")
	}
	if c.Bool("told") && !c.Bool("mine") {
		return usagef("--told goes with --mine").Hint("%s", brand.Cmd("prime", "--mine", "--told"))
	}
	if c.Bool("change") {
		if c.Bool("mine") || c.Bool("overview") || c.Has("from") {
			return usagef("--change is a list of its own: give it alone")
		}
		return primeChange(c)
	}
	if c.Bool("mine") {
		if c.Bool("overview") {
			return usagef("--mine and --overview are two lists: give one")
		}
		return primeMine(c, c.Bool("told"))
	}
	if c.Bool("overview") {
		return runOverview(c)
	}
	if c.Has("from") {
		return usagef("--from brings the tasks for --overview")
	}
	args := api.PrimeArgs{Limit: c.Count("limit"), MaxTokens: c.Count("max-tokens")}

	var res api.PrimeResult
	if err := c.Err(); err != nil {
		return err
	}
	// A repository without files of ours has an inbox and no tracker.
	if cfg, err := c.Config(); err == nil && cfg.Derived {
		res = primeNothing(c)
	} else if err := c.Call(api.OpPrime, args, &res); err != nil {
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

// primeNothing is what a tracker without any task says.
func primeNothing(c *Context) api.PrimeResult { return api.PrimeResult{Now: c.Now()} }

// primeWithLeftovers is the briefing of a repository on the loop as --json prints it:
// the prime result as it always was, and the buffer under one more key.
type primeWithLeftovers struct {
	api.PrimeResult
	Leftovers *loop.State `json:"leftovers,omitempty"`
}
