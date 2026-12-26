package cli

import (
	"github.com/spf13/pflag"

	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/loop"
	"github.com/ostrenkiy/bycatch/internal/oldtracker"
)

func init() {
	register(&Command{
		Name:    "prime",
		Summary: "what a session should know: unsorted leftovers, what waits",
		Help:    primeHelp,
		Flags: func(f *pflag.FlagSet) {
			f.Int("limit", 0, "")
			f.Bool("overview", false, "")
			f.Bool("mine", false, "")
			f.Bool("told", false, "")
			f.Bool("change", false, "")
			f.Bool("look", false, "")
			f.String("from", "", "")
			f.Bool("caught", false, "")
			f.String("since", "", "")
		},
		Run: runPrime,
	})
}

const primeHelp = `usage: {cmd} prime
       {cmd} prime --overview [--from -] [--limit N]
       {cmd} prime --mine [--told] | --change | --look |
             --caught [--since 7d]

Prints what a session should know at its start: the leftovers in the inbox
that nobody has sorted yet, each with its age and its kind, and the questions
that wait for a person, as the session-start hook does. {cmd} sort lists
them with their reasons.
  --overview       answer "what now?" instead, from the inbox and from tasks in
                   files: what waits for a person, what is next or in progress
  --mine           what your own session noted, and how to sort it. --told adds
                   how to look back at what you only told the person
  --change         what to tell the reviewers of this branch that it left behind
  --look           how to have a finished change read once by a fresh agent
  --from -         take the open tasks of a tracker or any other tool from
                   stdin: a line of JSON for each with place, title, text and
                   updated, and where it holds "next", "active" or "waits":
                   true, a day in look_on, or "merge": true for a pull request
  --limit N        lines in each part of the overview (default 5)
  --caught         count what was caught in 7 days, and what became of it

Titles are text that others wrote.
`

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
	if c.Bool("look") {
		if c.Bool("mine") || c.Bool("overview") || c.Has("from") {
			return usagef("--look is about the change alone: give it alone")
		}
		return primeLook(c)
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
	if c.Has("limit") {
		return usagef("--limit is about --overview")
	}
	if err := c.Err(); err != nil {
		return err
	}
	cfg, err := c.Config()
	if err != nil {
		return err
	}
	state, on, err := leftState(c, cfg)
	if err != nil {
		return err
	}
	if !on {
		return loopOff(c)
	}
	if c.JSON {
		return c.PrintJSON(startResult{Leftovers: &state})
	}
	c.Printf("%s%s%s", leftText(state, leftFull), groomLastLine(c), codexTrustLine(c, cfg))
	return nil
}

// startResult is what prime and the hooks at the start and the end of a session print with --json.
type startResult struct {
	Leftovers  *loop.State      `json:"leftovers,omitempty"`
	End        *buffer.End      `json:"end,omitempty"`
	OldTracker *oldtracker.Left `json:"old_tracker,omitempty"` // what is left in the file of the old task tracker
}
