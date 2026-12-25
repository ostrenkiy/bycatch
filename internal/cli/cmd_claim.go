package cli

import (
	"fmt"
	"strings"
	"time"

	"github.com/spf13/pflag"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/project"
)

func init() {
	register(&Command{
		Name:    "claim",
		Summary: "take a task atomically; --next takes the top ready one",
		Help:    claimHelp,
		Flags: func(f *pflag.FlagSet) {
			f.Bool("next", false, "")
			f.StringArray("label", nil, "")
			f.String("ttl", "", "")
			f.Bool("self-check", false, "")
			f.Int("max-tokens", 0, "")
		},
		Run: runClaim,
	})
}

const claimHelp = `usage: {cmd} claim T [flags]
       {cmd} claim --next [--label L]... [flags]

Takes a task for this session, atomically, and prints its brief (the text of
{cmd} show T). Claiming a task this session already holds changes nothing.

  --next           take the top of the ready queue: most urgent first, then
                   oldest. Each call takes another task.
  --label L        with --next: only tasks that carry this label (repeatable)
  --ttl DURATION   how long the claim lasts while no command names the task,
                   such as 30m, 8h or 3d. Default: {env:CLAIM_TTL}, else
                   claim_ttl in {file}, else 8h.
  --self-check     take a goal for its completion check although this session
                   did some of its children
  --max-tokens N   the budget of the brief (default 1500)

To end a claim: {cmd} done T, {cmd} note T --handoff "...", or
{cmd} update T --release. With nothing to hand out, --next exits 0 and says
where the live work is.

examples:
  {cmd} claim --next
  {cmd} claim T-41 --ttl 2h
`

func runClaim(c *Context) error {
	a := c.Args()
	args := api.ClaimArgs{
		Next:      c.Bool("next"),
		Labels:    writeWords(c, "label"),
		SelfCheck: c.Bool("self-check"),
		MaxTokens: c.Count("max-tokens"),
	}
	switch {
	case args.Next && a.More():
		id := a.ID(api.PrefixTask)
		c.Fail(usagef("--next takes the top of the ready queue; it does not go with the id %s", id).
			Hint("%s", brand.Cmd("claim", id)).
			Hint("%s", brand.Cmd("claim", "--next")))
	case args.Next:
	case a.More():
		sound := c.err == nil
		args.Task = a.ID(api.PrefixTask)
		if sound && c.err != nil {
			// Not an id: the likeliest slip is `claim next`, the switch without its dashes.
			c.err.Hint("for the top of the ready queue: %s", brand.Cmd("claim", "--next"))
		}
		if len(args.Labels) > 0 {
			c.Fail(usagef("--label chooses among ready tasks for --next; %s is named outright", args.Task).
				Hint("%s", brand.Cmd("claim", args.Task)))
		}
	default:
		c.Fail(usagef("missing task id, or --next for the top of the ready queue").
			Hint("%s", brand.Cmd("claim", "--next")).
			Hint("to see the queue first: %s", brand.Cmd("ready")))
	}
	if err := c.Err(); err != nil {
		return err
	}
	ttl, err := claimLifetime(c)
	if err != nil {
		return err
	}
	args.TTLSeconds = int64(ttl / time.Second)

	var res api.ClaimResult
	if err := c.Call(api.OpClaim, args, &res); err != nil {
		return err
	}
	if res.Claimed && res.Brief == nil {
		return writeEmptyResult(api.OpClaim)
	}
	if c.JSON {
		return c.PrintJSON(res)
	}

	if !res.Claimed {
		claimNothing(c, args, res)
		return nil
	}
	c.Println(claimLine(c.Now(), res))
	c.Printf("%s", briefText(c.Now(), res.Brief, args.MaxTokens))
	// Subagents share a session id, so a second --next takes a second task; this is
	// where the session sees how many it holds.
	c.Printf("%s", briefTasks("also held by this session", res.AlsoHeld, claimUntil(c)))
	claimSkipped(c, res.Skipped)
	return nil
}

// claimLifetime resolves how long the claim lasts: --ttl, else what the environment or
// the project file configure, else the default. The client resolves it and sends it
// with the claim (DESIGN section 2), so a server needs no notion of this caller's setup.
func claimLifetime(c *Context) (time.Duration, error) {
	if c.Has("ttl") {
		return project.ParseTTL(c.Str("ttl"), "--ttl")
	}
	cfg, err := c.Config()
	if err != nil {
		return 0, err
	}
	return cfg.ClaimTTL, nil
}

// claimLine is the first line of a claim: `claimed T-41, yours until 22:10 UTC (8h)`.
// A goal taken for its completion check says which kind of check was recorded, and a
// task the session already held says that nothing changed but the expiry.
func claimLine(now time.Time, res api.ClaimResult) string {
	t := res.Brief.Task
	check := ""
	if res.Check != "" {
		check = " for its completion check (" + res.Check + ")"
	}
	cl := t.Claim
	switch {
	case res.Already && cl != nil:
		return fmt.Sprintf("%s is already yours%s; renewed until %s", t.ID, check, clockTime(now, cl.ExpiresAt))
	case res.Already:
		return fmt.Sprintf("%s is already yours%s", t.ID, check)
	case cl != nil && !cl.ClaimedAt.IsZero():
		// The lifetime is the one the claim was written with, which a fresh claim's own
		// two times give exactly; measuring from this process's clock would be off by
		// the time the call took.
		return fmt.Sprintf("claimed %s%s, yours until %s (%s)", t.ID, check, clockTime(now, cl.ExpiresAt), span(cl.ExpiresAt.Sub(cl.ClaimedAt)))
	case cl != nil:
		return fmt.Sprintf("claimed %s%s, yours until %s", t.ID, check, clockTime(now, cl.ExpiresAt))
	}
	return fmt.Sprintf("claimed %s%s", t.ID, check)
}

// claimSkipped lists the ready tasks --next passed over for this session, with the
// reason. They stay claimable by id, so the caller has to know they exist.
func claimSkipped(c *Context, skipped []api.Skipped) {
	var rows []string
	for _, s := range skipped {
		rows = append(rows, s.ID+"  "+oneLine(s.Reason))
	}
	if len(rows) > 0 {
		c.Println(field(briefLabel, "skipped", strings.Join(rows, "\n")))
	}
}

// claimNothing is the answer of --next when there was nothing to hand out: not an
// error, and it says where the live work is.
func claimNothing(c *Context, args api.ClaimArgs, res api.ClaimResult) {
	line := "nothing to claim"
	if len(args.Labels) > 0 {
		line += " with label " + strings.Join(args.Labels, " or ")
	}
	c.Println(line)
	if q := res.Queue; q != nil {
		c.Println(field(briefLabel, "queue", claimQueue(*q)))
	}
	c.Printf("%s", briefTasks("held by this session", res.AlsoHeld, claimUntil(c)))
	c.Printf("%s", briefTasks("held by other sessions", res.Held, func(t api.TaskSummary) string {
		if t.Claim == nil {
			return ""
		}
		return briefHolder(*t.Claim) + " until " + c.ClockTime(t.Claim.ExpiresAt)
	}))
	claimSkipped(c, res.Skipped)
}

// claimUntil is what a list of the session's own tasks says about each: until when its
// claim lasts.
func claimUntil(c *Context) func(api.TaskSummary) string {
	return func(t api.TaskSummary) string {
		if t.Claim == nil {
			return ""
		}
		return "until " + c.ClockTime(t.Claim.ExpiresAt)
	}
}

// claimQueue renders the counts of live work by state, zeros included, so that the
// line has the same shape every time.
func claimQueue(q api.QueueCounts) string {
	return facts(
		fmt.Sprintf("ready %d", q.Ready),
		fmt.Sprintf("active %d", q.Active),
		fmt.Sprintf("blocked %d", q.Blocked),
		fmt.Sprintf("waiting %d", q.Waiting),
		fmt.Sprintf("stuck %d", q.Stuck),
		fmt.Sprintf("goals %d", q.Goals),
		fmt.Sprintf("no-criteria %d", q.NoCriteria),
	)
}
