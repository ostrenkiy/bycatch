package cli

import (
	"fmt"
	"strings"
	"time"

	"github.com/spf13/pflag"

	"github.com/ostrenkiy/bycatch/internal/api"
)

func init() {
	register(&Command{
		Name:    "ready",
		Summary: "the ready queue in hand-out order",
		Help:    readyHelp,
		Flags: func(f *pflag.FlagSet) {
			f.Int("limit", 0, "")
			f.StringArray("label", nil, "")
		},
		Run: runReady,
	})
}

const readyHelp = `usage: {cmd} ready [--limit N] [--label L]...

Lists the tasks a session could claim now, in the order {cmd} claim --next
hands them out: most urgent first, then oldest. A task is ready when it is
open and unclaimed, has done-when criteria, and has no open blocker, open
question or open child.

  --limit N   list at most N tasks (default 10)
  --label L   only tasks that carry this label; repeat it for any of several

The first line counts the ready tasks. Each line after it is one task: id,
priority, title, then the tasks it unblocks, its labels and its age. A
priority shown as p3→p0 was raised by more urgent work that waits on the
task. The last line counts all live tasks by state, which says where the
work is when nothing is ready.

examples:
  {cmd} ready
  {cmd} ready --label backend --label ci --limit 5
`

func runReady(c *Context) error {
	args := api.ReadyArgs{Limit: c.Count("limit"), Labels: readLabels(c, "label")}

	var res api.ReadyResult
	if err := c.Call(api.OpReady, args, &res); err != nil {
		return err
	}
	if c.JSON {
		return c.PrintJSON(res)
	}
	c.Printf("%s", readyText(res, args.Labels, c.Now()))
	return nil
}

// readyText renders the queue:
//
//	ready 14, showing 3
//	T-52  p3→p0  "Bump parser dependency"    unblocks T-60 · 3d
//	T-41  p1     "Fix flaky login test"      2h
//	T-90  p2     "Document the export flag"  label docs · 5d
//	live tasks: 14 ready · 2 active · 1 blocked · 0 waiting · 0 stuck · 3 goals · 1 without done-when
//
// filter holds the labels the caller asked for; the first line repeats them, because
// the count is then a count of matches and not of the queue.
func readyText(res api.ReadyResult, filter []string, now time.Time) string {
	var b strings.Builder
	head := fmt.Sprintf("ready %d", res.Total)
	if len(filter) > 0 {
		head += " with label " + strings.Join(filter, " or ")
	}
	b.WriteString(head + readShowing(len(res.Tasks), res.Total) + "\n")

	var rows table
	for _, t := range res.Tasks {
		// Labels are text someone typed, like a title, and printed without quotes.
		labels := make([]string, len(t.Labels))
		for i, l := range t.Labels {
			labels[i] = readPlain(l)
		}
		carries := ""
		switch len(labels) {
		case 0:
		case 1:
			carries = "label " + labels[0]
		default:
			carries = "labels " + strings.Join(labels, ", ")
		}
		rows.add(taskCells(t, readUnblocks(t.Unblocks), carries, age(now, t.CreatedAt))...)
	}
	b.WriteString(rows.String())

	b.WriteString("live tasks: " + readQueue(res.Queue) + "\n")
	return b.String()
}
