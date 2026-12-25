package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/loop"
	"github.com/ostrenkiy/bycatch/internal/project"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

// groomTask is what a scheduled run is told. It is short, so that a better procedure comes with
// an update of Bycatch and nobody has to touch the schedule.
func groomTask() string {
	return "Run `" + brand.Cmd("groom", "--scheduled") + "` and do what it prints."
}

// groomSchedule is grooming that is prepared while nobody watches: `--every` sets the period,
// `--scheduled` is what the run asks, and `--prepared` is how it leaves its proposal. The run is
// one of the person's own agent. Bycatch starts none, and it changes nothing but the inbox.
func groomSchedule(c *Context) error {
	var ways []string
	for _, way := range []string{"scheduled", "prepared", "every"} {
		if c.Has(way) {
			ways = append(ways, "--"+way)
		}
	}
	for _, other := range []string{"list", "count", "applied", "limit", "check"} {
		if c.Has(other) {
			return usagef("--%s does not go with a grooming on a schedule", other)
		}
	}
	if len(ways) != 1 {
		return usagef("%s are %d steps: give one", strings.Join(ways, " and "), len(ways))
	}
	l, err := c.Loop()
	if err != nil {
		return err
	}
	if l == nil {
		return loopOff(c)
	}
	cfg, err := c.Config()
	if err != nil {
		return err
	}
	switch {
	case c.Has("every"):
		return groomEvery(c, l)
	case c.Bool("scheduled"):
		return groomRun(c, l, cfg)
	default:
		return groomPrepared(c, l, cfg)
	}
}

func groomEvery(c *Context, l *loop.Loop) error {
	r, e := rules.SetEvery(filepath.Dir(l.Rules.File), c.Str("every"))
	if e != nil {
		return e
	}
	if c.JSON {
		return c.PrintJSON(map[string]any{"every_seconds": int64(r.Every / time.Second), "task": groomTask()})
	}
	if r.Every == 0 {
		c.Printf("+ every = %q in %s%s\n"+
			"Take the scheduled run out of the agent app too; %s cannot do that. If one still comes, it stops at once.\n"+
			"Grooming by hand works as before: %s\n", rules.Off, rulesFileName(l.Rules), groomCommit(l.Rules), brand.Title, brand.Cmd("groom"))
		return nil
	}
	days := int(r.Every / (24 * time.Hour))
	c.Printf("+ every = %q in %s%s\n"+
		"Now the schedule itself, in the agent app of one person; %s cannot set it. If there is one already, change it.\n"+
		"  how often  every %s, in this repository\n"+
		"  its task   %s\n"+
		"One person for a project is enough: the run uses that person's subscription. It changes nothing and\n"+
		"leaves a proposal in the inbox. Ask the person before you make or change a schedule.\n",
		strings.ToLower(strings.TrimSpace(c.Str("every"))), rulesFileName(l.Rules), groomCommit(l.Rules), brand.Title, plural(days, "day", "days"), groomTask())
	return nil
}

// groomCommit says that a change of the rules is to be committed, where they lie in the repository.
func groomCommit(r *rules.Rules) string {
	if r.Personal {
		return ""
	}
	return ": commit it with your next change"
}

func groomRun(c *Context, l *loop.Loop, cfg *project.Config) error {
	tally := loopTally(cfg)
	why, err := l.Skip(c.Context(), tally.Read())
	if err != nil {
		return err
	}
	if l.Rules.Every > 0 {
		tally.Ran(c.Now())
	}
	if why != "" {
		if c.JSON {
			return c.PrintJSON(map[string]any{"due": false, "reason": why})
		}
		c.Printf("nothing to do: %s. Stop here, and change nothing.\n", why)
		return nil
	}
	guide := groomScheduled(l.Rules)
	if c.JSON {
		return c.PrintJSON(map[string]any{"due": true, "guide": guide})
	}
	c.Printf("%s", guide)
	return nil
}

// groomPrepared takes a proposal only when it adds up, so that a person is not asked about a list
// that forgot something, and keeps the list beside the store until somebody applies it.
func groomPrepared(c *Context, l *loop.Loop, cfg *project.Config) error {
	name := c.Str("prepared")
	if name == "-" {
		return usagef("--prepared takes a file, which is kept until the proposal is settled")
	}
	// The proposal is a line of the list. It has many lines of its own, and in the sandbox of Codex
	// a command that is fed by another one is kept from the inbox. A file of free text would let a
	// session put any file into the inbox without asking.
	list, err := groomRead(c, name)
	if err != nil {
		return err
	}
	if len(list.results) == 0 {
		return usagef("%s has no item in it", quote(name))
	}
	proposal := strings.TrimSpace(list.proposal)
	if proposal == "" {
		return usagef("%s has no proposal: it is what the person reads", quote(name)).
			Hint(`add a line {"proposal": "..."} to the list, with \n for each new line of the text`)
	}
	tally := loopTally(cfg)
	if t := tally.Read(); t.Proposal != "" {
		state, err := l.State(c.Context())
		if err != nil {
			return err
		}
		for _, e := range append(state.Waiting, state.Unsorted...) {
			if e.Ref == t.Proposal {
				return api.Errorf(api.CodeConflict, "%s still holds the proposal of %s", e.Ref, t.Prepared.Format(time.DateOnly)).
					Hint("a person settles that one first: %s", brand.Cmd("sort", e.Ref))
			}
		}
	}
	held, err := l.Held(c.Context(), list.only...)
	if err != nil {
		return err
	}
	counted := loop.CountGroomed(held, list.results, false)
	if len(counted.Problems) > 0 {
		c.Printf("%s", groomCountText(counted, false))
		return Exit(api.ExitFindings)
	}
	kept := c.Path(name)
	if cfg.DataDir != "" {
		b, err := os.ReadFile(kept)
		if err != nil {
			return usagef("%s cannot be read: %v", quote(name), err)
		}
		dir := filepath.Join(project.StoreDir(cfg.DataDir, cfg.Project), "groom")
		to := filepath.Join(dir, c.Now().UTC().Format("2006-01-02-150405")+".jsonl")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return api.Errorf(api.CodeUnavailable, "the list cannot be kept: %v", err)
		}
		if err := os.WriteFile(to, b, 0o600); err != nil {
			return api.Errorf(api.CodeUnavailable, "the list cannot be kept: %v", err)
		}
		kept = to
	}
	host := ""
	if cfg.Server != "" {
		host = " on the computer that prepared it"
	}
	proposal += "\n\n" + strings.SplitN(groomCountText(counted, false), "\n", 2)[0] +
		"\nThe whole list" + host + ": " + filepath.ToSlash(kept) +
		"\nTo go on: pass the answer on, change what got a yes, and settle it as " + brand.Cmd("groom") + " says."
	noted, err := l.Prepare(c.Context(), "Which of these groomings do you want? "+plural(len(list.results), "item", "items")+" looked at", proposal)
	if err != nil {
		return err
	}
	tally.Prepared(c.Now(), noted.Ref)
	if c.JSON {
		return c.PrintJSON(noted)
	}
	c.Printf("+ %s waits for a person: the brief of the next session names it. Stop here, and change nothing.\n", fmt.Sprint(noted.Ref))
	return nil
}
