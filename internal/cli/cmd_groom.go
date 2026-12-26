package cli

import (
	"github.com/spf13/pflag"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

func init() {
	register(&Command{
		Name:     "groom",
		Summary:  "clean up where a project keeps tasks and notes, or take that back",
		Help:     groomHelp,
		HelpAlso: groomHelpAlso,
		Flags: func(f *pflag.FlagSet) {
			f.Bool("list", false, "")
			f.String("count", "", "")
			f.String("only", "", "")
			f.Bool("applied", false, "")
			f.String("ask", "", "")
			f.String("show", "", "")
			f.String("yes", "", "")
			f.Bool("later", false, "")
			f.Bool("last", false, "")
			f.Bool("scheduled", false, "")
			f.String("prepared", "", "")
			f.String("every", "", "")
		},
		Run: runGroom,
	})
}

const groomHelp = `usage: {cmd} groom [--list [--only KINDS] | --ask FILE [--show N] |
                      --count FILE [--yes N,N [--applied]] | --later | --last]
       {cmd} groom [--every PERIOD | --scheduled | --prepared FILE]
How to groom the places where a project keeps tasks and notes, for the agent
that does it. {name} changes none of them. Without an option: the guide
  --list         what they and the inbox hold, a line of JSON for each item.
                 Asks a tracker that {name} can read. --only task,idea: a part
  --count FILE   whether every item has one result; FILE is that list, filled in
  --ask FILE     the same, then the message for the person: numbered changes.
                 --show 3, or all, lists the items behind them
  --yes 1,2      with --count: what the person's yes lets change; also all, none
  --applied      after the change: what stays is there, and the rest is gone
  --later        a person said "not now": offer it again after as many items
  --last         the last clean-up, and how to "take back 1" of it
  --every 7d     have one prepared by a scheduled run, or off
  --scheduled    what such a run does now, if there is anything to do
  --prepared FILE  leaves its message in the inbox, for a person to answer
`

// groomHelpAlso gives an agent the guide with the help. Asked for a clean-up, agents opened the
// help page, took the list of options for all there is, and went on without the guide.
func groomHelpAlso(c *Context) string {
	l, err := c.Loop()
	if err != nil || l == nil || l.Who.Kind == api.KindPerson {
		return ""
	}
	return "\nThe guide, as " + brand.Cmd("groom") + " prints it:\n\n" + groomGuide(l.Rules)
}

func runGroom(c *Context) error {
	if c.Bool("last") {
		return groomLast(c)
	}
	if c.Bool("later") {
		return groomLater(c)
	}
	if c.Bool("scheduled") || c.Has("prepared") || c.Has("every") {
		return groomSchedule(c)
	}
	if c.Has("ask") || c.Has("show") {
		return groomAskPerson(c)
	}
	if c.Bool("list") || c.Has("only") || c.Has("yes") || c.Has("count") || c.Bool("applied") {
		return groomCount(c)
	}
	l, err := c.Loop()
	if err != nil {
		return err
	}
	if l == nil {
		return loopOff(c)
	}
	guide := groomGuide(l.Rules)
	if kept := groomKept(c); kept != "" {
		guide += "The last clean-up from this computer can still be taken back: " + brand.Cmd("groom", "--last") + "\n"
	}
	if c.JSON {
		return c.PrintJSON(struct {
			Guide string `json:"guide"`
		}{guide})
	}
	c.Printf("%s", guide)
	return nil
}
