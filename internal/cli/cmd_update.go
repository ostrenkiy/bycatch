package cli

import (
	"strconv"
	"strings"

	"github.com/spf13/pflag"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

func init() {
	register(&Command{
		Name:    "update",
		Summary: "edit fields and links; --release gives a claim back",
		Help:    updateHelp,
		Flags: func(f *pflag.FlagSet) {
			f.String("title", "", "")
			f.String("why", "", "")
			f.Int("priority", 2, "")
			f.String("parent", "", "")
			f.StringArray("done-when", nil, "")
			// Numbers, but read as text: a value that is no number then gets an error
			// that says what the numbers are, where a list of integers would only say
			// that the value is wrong.
			f.StringArray("drop-done-when", nil, "")
			for _, name := range updateLists {
				f.StringArray(name, nil, "")
				f.StringArray("no-"+name, nil, "")
			}
			f.Bool("release", false, "")
			f.String("for", "", "")
		},
		Run: runUpdate,
	})
}

// updateLists are the links and tags a task has several of. Each has a flag that adds
// one and a --no- flag that removes one.
var updateLists = []string{"blocks", "blocked-by", "related", "label", "path", "keyword"}

const updateHelp = `usage: {cmd} update T [flags]

Edits a task. Each flag changes one thing; those marked ... can be repeated.
Every TEXT may be - to read it from stdin.

  --title TEXT    --why TEXT    --priority 0-3    --parent T|none
  --done-when TEXT...        add a criterion
  --drop-done-when N...      drop criterion N, numbered as {cmd} show prints

  add a link or a tag        remove it
  --blocks T...              --no-blocks T...        T waits for this task
  --blocked-by T...          --no-blocked-by T...    this task waits for T
  --related T...             --no-related T...
  --label L...               --no-label L...
  --path P...                --no-path P...
  --keyword K...             --no-keyword K...

  --release                  give the claim back without a note
  --for PERSON               with --release: who said to free a claim not yours

examples:
  {cmd} update T-90 --done-when "the footer no longer overlaps at 320px"
  {cmd} update T-66 --parent none --priority 1
`

func runUpdate(c *Context) error {
	a := c.Args()
	args := api.UpdateArgs{Task: a.ID(api.PrefixTask)}
	if a.More() {
		c.Fail(usagef("update takes its changes as flags, not as arguments").
			Hint("%s", brand.Cmd("update", writeHintID(args.Task, api.PrefixTask), "--title", `"..."`)))
	}

	changes := false
	if c.Has("title") {
		v := c.Text("title")
		if strings.TrimSpace(v) == "" {
			c.Fail(usagef("--title is empty: a task needs a title"))
		}
		args.Title, changes = &v, true
	}
	if c.Has("why") {
		// An empty --why is a change too: it clears the text.
		v := c.Text("why")
		args.Why, changes = &v, true
	}
	if c.Has("priority") {
		p := writePriority(c)
		args.Priority, changes = &p, true
	}
	if c.Has("parent") {
		v := updateParent(c)
		args.Parent, changes = &v, true
	}
	args.AddDoneWhen = writeTexts(c, "done-when")
	args.DropDoneWhen = updateDrops(c, args.Task)
	args.AddBlocks, args.DropBlocks = writeIDs(c, "blocks", api.PrefixTask), writeIDs(c, "no-blocks", api.PrefixTask)
	args.AddBlockedBy, args.DropBlockedBy = writeIDs(c, "blocked-by", api.PrefixTask), writeIDs(c, "no-blocked-by", api.PrefixTask)
	args.AddRelated, args.DropRelated = writeIDs(c, "related", api.PrefixTask), writeIDs(c, "no-related", api.PrefixTask)
	args.AddLabels, args.DropLabels = writeWords(c, "label"), writeWords(c, "no-label")
	args.AddPaths, args.DropPaths = writeWords(c, "path"), writeWords(c, "no-path")
	args.AddKeywords, args.DropKeywords = writeWords(c, "keyword"), writeWords(c, "no-keyword")
	args.Release = c.Bool("release")
	args.For = writePerson(c, "for")

	changes = changes || args.Release || c.Has("done-when") || c.Has("drop-done-when")
	for _, name := range updateLists {
		changes = changes || c.Has(name) || c.Has("no-"+name)
	}
	switch {
	case args.For != "" && !args.Release:
		c.Fail(usagef("--for goes with --release: it names the person who said to free another session's claim").
			Hint("%s", brand.Cmd("update", writeHintID(args.Task, api.PrefixTask), "--release", "--for", args.For)))
	case !changes:
		c.Fail(usagef("nothing to update: no change was given").
			Hint("for example: %s", brand.Cmd("update", writeHintID(args.Task, api.PrefixTask), "--priority", "1")))
	}

	var res api.UpdateResult
	if err := c.Call(api.OpUpdate, args, &res); err != nil {
		return err
	}
	if res.Task.ID == "" {
		return writeEmptyResult(api.OpUpdate)
	}
	if c.JSON {
		return c.PrintJSON(res)
	}

	t := res.Task
	switch {
	case len(res.Changed) > 0 && res.Released:
		c.Printf("updated %s (%s) and released it%s\n", t.ID, strings.Join(res.Changed, ", "), writeNow(t))
	case len(res.Changed) > 0:
		c.Printf("updated %s (%s)%s\n", t.ID, strings.Join(res.Changed, ", "), writeNow(t))
	case res.Released:
		c.Printf("released %s%s\n", t.ID, writeNow(t))
	default:
		// Every change asked for was already in place.
		c.Printf("%s is unchanged%s\n", t.ID, updateState(t))
	}
	writeRaised(c, res.Raised)
	return nil
}

// updateDrops reads --drop-done-when: the numbers of the criteria to drop, one per flag
// or several in one, separated by commas.
func updateDrops(c *Context, task string) []int {
	var out []int
	for _, v := range writeValues(c, "drop-done-when") {
		for _, part := range strings.Split(v, ",") {
			n, err := strconv.Atoi(strings.TrimSpace(part))
			if err != nil || n < 1 {
				c.Fail(usagef("--drop-done-when takes the number of a criterion, 1 or more, not %q", v).
					Hint("the numbers are the ones %s prints", brand.Cmd("show", writeHintID(task, api.PrefixTask))))
				return nil
			}
			out = append(out, n)
		}
	}
	return out
}

// updateParent reads --parent: a task id, or "none" to take the task out of its goal.
func updateParent(c *Context) string {
	if strings.EqualFold(strings.TrimSpace(c.Str("parent")), "none") {
		return "none"
	}
	return c.ID("parent", api.PrefixTask)
}

// updateState says the state of a task nothing was changed on: ", still ready".
func updateState(t api.TaskSummary) string {
	if t.State == "" {
		return ""
	}
	return ", still " + t.State
}
