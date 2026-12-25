package cli

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/spf13/pflag"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

func init() {
	register(&Command{
		Name:    "groom",
		Summary: "how to groom what a project keeps; what the tracker has to fix",
		Help:    groomHelp,
		Flags: func(f *pflag.FlagSet) {
			f.Int("limit", 0, "")
			f.Bool("check", false, "")
			f.Bool("list", false, "")
			f.String("count", "", "")
			f.String("only", "", "")
			f.Bool("applied", false, "")
			f.String("ask", "", "")
			f.String("show", "", "")
			f.String("yes", "", "")
			f.Bool("later", false, "")
			f.Bool("scheduled", false, "")
			f.String("prepared", "", "")
			f.String("every", "", "")
		},
		Run: runGroom,
	})
}

const groomHelp = `usage: {cmd} groom [--list [--only KINDS] | --ask FILE [--show N] |
                      --count FILE [--yes N,N [--applied]] | --later]
       {cmd} groom [--every PERIOD | --scheduled | --prepared FILE]
With {rules}: how to groom the places where a project keeps
tasks and notes, for the agent that does it. {name} changes none of them.
  --list         what they and the inbox hold, a line of JSON for each item.
                 Asks a tracker that {name} can read. --only task,idea: a part
  --count FILE   whether every item has one result; FILE is that list, filled in
  --ask FILE     the same, then the message for the person: numbered changes.
                 --show 3, or all, lists the items behind them
  --yes 1,2      with --count: what the person's yes lets change; also all, none
  --applied      after the change: what stays is there, and the rest is gone
  --later        a person said "not now": offer it again after as many items
  --every 7d     have one prepared by a scheduled run, or off
  --scheduled    what such a run does now, if there is anything to do
  --prepared FILE  leaves its message in the inbox, for a person to answer
usage: {cmd} groom [--limit N] [--check]
For the tracker of {name}: what an agent can fix, then what waits on a person.
  --limit N      list at most N findings (default 20)
  --check        exit 7 when there is something to fix, as --count does
`

func runGroom(c *Context) error {
	args := api.GroomArgs{Limit: c.Count("limit")}
	check := c.Bool("check")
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

	var res api.GroomResult
	if err := c.Call(api.OpGroom, args, &res); err != nil {
		return err
	}
	l, err := c.Loop()
	if err != nil {
		return err
	}
	if l != nil {
		return groomOnTheLoop(c, l.Rules, res, check)
	}
	if c.JSON {
		if err := c.PrintJSON(res); err != nil {
			return err
		}
	} else {
		c.Printf("%s", groomText(res))
	}
	// Findings are the result, not a failure: only a caller that asked for a verdict
	// gets one, and only for what an agent can fix.
	if check && res.Total > 0 {
		return Exit(api.ExitFindings)
	}
	return nil
}

// groomGuided is the result of a repository on the loop as --json prints it: the findings of
// the tracker, and how to groom everything else.
type groomGuided struct {
	api.GroomResult
	Guide string `json:"guide"`
}

// groomOnTheLoop prints what the tracker still holds, and then the guide. The tracker of a
// repository on the loop is usually empty, so its silence says nothing about the project.
func groomOnTheLoop(c *Context, r *rules.Rules, res api.GroomResult, check bool) error {
	if check {
		if res.Total > 0 {
			if c.JSON {
				if err := c.PrintJSON(res); err != nil {
					return err
				}
			} else {
				c.Printf("%s", groomText(res))
			}
			return Exit(api.ExitFindings)
		}
		return api.Errorf(api.CodeConflict, "--check knows the tracker of %s only, and this repository keeps its tasks and notes elsewhere", brand.Title).
			Hint("%s says where they are and how to groom them", brand.Cmd("groom"))
	}
	guide := groomGuide(r)
	if kept := groomKept(c); kept != "" {
		guide += "The last clean-up from this computer can still be taken back: " + kept + "\n"
	}
	if c.JSON {
		return c.PrintJSON(groomGuided{res, guide})
	}
	if found := groomText(res); found != "" {
		c.Printf("%s\n", found)
	}
	c.Printf("%s", guide)
	return nil
}

// groomLabelWidth is the width of the first column: the longest label and two spaces.
const groomLabelWidth = len("old question") + 2

// groomLabel is how a finding kind reads at the start of its line.
func groomLabel(kind string) string {
	switch kind {
	case api.FindingDuplicates:
		return "duplicates?" // a likeness, not a verdict: the reader decides
	case api.FindingNoCriteria:
		return "no criteria"
	case api.FindingOldQuestion:
		return "old question"
	default:
		return kind // orphaned, stuck, and whatever a newer server knows
	}
}

// groomWaits reports whether a finding waits on a person. Those are listed last and
// apart, so that a session grooming until clean is not pushed into answering a
// person's questions for them.
func groomWaits(f api.Finding) bool {
	return f.WaitingOn != "" || f.Kind == api.FindingStuck || f.Kind == api.FindingOldQuestion
}

// groomIDs joins the ids of a finding: the two tasks of a likely duplicate are a pair.
func groomIDs(f api.Finding) string {
	if f.Kind == api.FindingDuplicates {
		return strings.Join(f.IDs, " ~ ")
	}
	return strings.Join(f.IDs, ", ")
}

// groomNames reports whether a line names an id: Q-1 is not named by Q-12.
func groomNames(line, id string) bool {
	for rest := line; ; {
		i := strings.Index(rest, id)
		if i < 0 {
			return false
		}
		rest = rest[i+len(id):]
		if rest == "" || rest[0] < '0' || rest[0] > '9' {
			return true
		}
	}
}

// groomText renders the findings:
//
//	duplicates?   T-41 ~ T-87
//	              bycatch cancel T-87 --dup-of T-41
//	              bycatch update T-87 --related T-41
//	orphaned      T-66   parent T-60 canceled
//	              bycatch update T-66 --parent none
//	waiting on a person
//	stuck         T-52   released 3 times · bycatch show Q-12
//	old question  Q-7    3 days, blocks 4 · bycatch show Q-7
//
// A fixable finding has its commands under it, one per line, ready to copy. A finding
// that waits on a person has nothing to run but the command that shows the question,
// so that stays on its line. A clean backlog is no text at all: the spec's "reports
// nothing", which is also what a script or a session that loops until clean looks for.
func groomText(res api.GroomResult) string {
	var fix, wait []api.Finding
	for _, f := range res.Findings {
		if groomWaits(f) {
			wait = append(wait, f)
		} else {
			fix = append(fix, f)
		}
	}

	// Reasons line up after the ids. Only findings about one thing set the width: a
	// pair of duplicates would push every other reason to the right.
	idWidth := 0
	for _, f := range res.Findings {
		if len(f.IDs) == 1 {
			idWidth = max(idWidth, utf8.RuneCountInString(f.IDs[0]))
		}
	}

	var b strings.Builder
	row := func(f api.Finding, tail string) {
		label := groomLabel(f.Kind)
		if utf8.RuneCountInString(label) > groomLabelWidth-2 {
			label += "  "
		}
		line := padRight(label, groomLabelWidth) + groomIDs(f)
		if tail != "" {
			line = padRight(label, groomLabelWidth) + padRight(groomIDs(f), idWidth) + "   " + tail
		}
		b.WriteString(strings.TrimRight(line, " ") + "\n")
	}

	for _, f := range fix {
		row(f, readPlain(f.Reason))
		for _, cmd := range f.Suggest {
			b.WriteString(strings.Repeat(" ", groomLabelWidth) + cmd + "\n")
		}
	}
	if len(wait) > 0 {
		b.WriteString("waiting on a person\n")
	}
	for _, f := range wait {
		parts := append([]string{readPlain(f.Reason)}, f.Suggest...)
		// The question a finding waits on is named somewhere on its line.
		if f.WaitingOn != "" && !groomNames(groomIDs(f)+" "+strings.Join(parts, " "), f.WaitingOn) {
			parts = append(parts, "waits on "+f.WaitingOn)
		}
		row(f, facts(parts...))
	}

	// The limit cut the list: say how much is behind it and how to see it.
	var hidden []string
	if n := res.Total - len(fix); n > 0 {
		hidden = append(hidden, fmt.Sprintf("%d to fix", n))
	}
	if n := res.Waiting - len(wait); n > 0 {
		hidden = append(hidden, fmt.Sprintf("%d waiting on a person", n))
	}
	if len(hidden) > 0 {
		b.WriteString("not shown: " + strings.Join(hidden, ", ") + " · " +
			brand.Cmd("groom", "--limit", fmt.Sprint(res.Total+res.Waiting)) + "\n")
	}
	return b.String()
}
