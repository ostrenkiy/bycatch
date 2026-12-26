package cli

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/home/run"
	"github.com/ostrenkiy/bycatch/internal/project"
	"github.com/ostrenkiy/bycatch/internal/rules"
	"github.com/ostrenkiy/bycatch/internal/secondlook"
)

// An agent that has just written a change overlooks what a fresh one sees. Claude Code and Codex both have
// a review, but it runs when somebody asks for it, and what it finds stays in the chat. So with second_look
// under [review] the end of a turn that finished a change asks for one: the agent repairs what the change
// broke and notes what was wrong before (docs/decisions/2026-12-26-a-finished-change-gets-one-second-look.md).

// lookLines is how many lines of code a change has at least that is worth a look.
const lookLines = 20

// lookOlder is how many faults from before the change are noted at most.
const lookOlder = 5

// lookPush and lookCommit match a line of a shell that sends commits away, or makes one. "git stash push" is
// neither.
var (
	lookPush   = regexp.MustCompile(`(?:^|[\s;&|(])git(?:\s+-\S+(?:\s+[^\s-]\S*)?)*\s+push\b`)
	lookCommit = regexp.MustCompile(`(?:^|[\s;&|(])git(?:\s+-\S+(?:\s+[^\s-]\S*)?)*\s+commit\b`)
)

// hookLookDue reports whether the turn that ends finished a change that had no second look yet, and notes
// that it gets one. Finished means pushed, or committed to the main branch where there is no remote.
func hookLookDue(ctx context.Context, c *Context, cfg *project.Config, r *rules.Rules, session string, in hookInput) bool {
	if r.SecondLook != rules.LookFinished || cfg.DataDir == "" {
		return false
	}
	pushed, committed := false, false
	read := eachStep(in.Transcript, func(string) { pushed, committed = false, false }, func(command string, _ bool) {
		pushed = pushed || lookPush.MatchString(command)
		committed = committed || lookCommit.MatchString(command)
	})
	if !read || !pushed && !committed {
		return false
	}
	change, ok := secondlook.Of(ctx, run.Git, r.Root)
	switch {
	case !ok || change.Lines < lookLines:
		return false
	case !(pushed && change.Pushed) && !(committed && change.Main && !change.Remote):
		return false
	}
	looked, key := loopLooked(cfg), lookKey(change, session)
	last, _, ok := looked.Last(key)
	return ok && last.IsZero() && looked.Add(key, int64(change.Lines), c.Now())
}

// lookKey names what gets one look: a branch, or on the main one, which never ends, a session.
func lookKey(change secondlook.Change, session string) string {
	if change.Main {
		return "session " + session
	}
	return "branch " + change.Branch + " " + change.Began
}

func lookLine() string {
	return brand.Title + ": this change is finished and nobody has read it with fresh eyes. Run `" + brand.Cmd("prime", "--look") + "` and do what it says."
}

// primeLook is `prime --look`: how an agent has the change of this branch read. It works where the rules do
// not ask for it too, because a person can ask at any time.
func primeLook(c *Context) error {
	l, err := c.Loop()
	if err != nil {
		return err
	}
	if l == nil {
		return loopOff(c)
	}
	change, ok := secondlook.Of(c.Context(), run.Git, l.Rules.Root)
	if !ok {
		return api.Errorf(api.CodeNotFound, "there is no finished change here: no commit of this branch that the main one lacks").
			Hint("commit the work first; what is not committed yet, the review of your own tool reads")
	}
	if c.JSON {
		return c.PrintJSON(change)
	}
	if l.Who.Actor == project.ActorCodex && !change.Main && !plainBranch(change.Onto) {
		return api.Errorf(api.CodeRefused, "the name of the branch that this change goes into has characters that do not fit into a command, so there is none for the review").
			Hint("start no review; tell the person in one line, and leave it at that")
	}
	c.Printf("%s", lookText(change, l.Who.Actor))
	if cfg, err := c.Config(); err == nil && l.Who.Kind != api.KindPerson && l.Who.Session != "" && cfg.DataDir != "" {
		loopLooked(cfg).Add(lookKey(change, l.Who.Session), int64(change.Lines), c.Now())
	}
	return nil
}

// branchName is a name of a branch that stands in a command as it is, in every shell. Git allows more.
var branchName = regexp.MustCompile(`^[A-Za-z0-9._/][A-Za-z0-9._/-]*$`)

func plainBranch(name string) bool { return branchName.MatchString(name) }

// lookText names only what is plain: the range is two names of commits, and a branch goes through plainBranch.
func lookText(change secondlook.Change, harness string) string {
	claude := fmt.Sprintf("the skill code-review with the arguments `medium --include-pre-existing %s`", change.Range)
	base := "--base " + change.Onto
	if change.Main {
		base = "--commit " + change.Range[strings.LastIndex(change.Range, ".")+1:]
	}
	codex := fmt.Sprintf("`codex review %s` in the shell", base)
	start := "Start the review of your own tool: in Claude Code " + claude + ", in Codex " + codex + "."
	if !change.Main && !plainBranch(change.Onto) {
		start = "Start the review of your own tool: in Claude Code " + claude + ". For Codex there is no command here."
	}
	switch harness {
	case project.ActorClaudeCode:
		start = "Start " + claude + "."
	case project.ActorCodex:
		start = "Run " + codex + "."
	}
	return fmt.Sprintf("A fresh agent reads this change once: %s, %d lines of code.\n", change.Range, change.Lines) +
		"1. " + start + " Do not review the change yourself. If the review can't be started here, say so in one line and leave it at that.\n" +
		"2. When it answers, check each finding in the code before you believe it.\n" +
		"3. What this change broke or got wrong is part of your task: repair it now, test it, and send it the way the change went. If a repair would change what the person asked for, ask them instead.\n" +
		fmt.Sprintf("4. What was wrong before this change, do not repair. Compare it with `%s` and note what is missing there, the worst first and at most %d: %s. REASON says what happens, and with which input. Leave out style and taste. Then sort them with `%s`, or the next turn asks about them.\n",
			brand.Cmd("sort", "--all"), lookOlder, "`"+brand.Cmd("add", "TITLE", "--why", "REASON")+"`", brand.Cmd("prime", "--mine")) +
		"5. Tell the person in a few lines what you repaired and what you noted, and do not repeat your last message: they have read it. If nothing is left, one line is enough. Then this change is done: it gets no second review, not even after a repair.\n"
}
