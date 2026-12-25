package cli

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/loop"
)

// A person says "take back 1" when they like, often in a new session. That session knows nothing of
// the clean-up: two of two looked into the inbox and said there was nothing (issue 276). So `groom
// --last` says all it needs, and the inbox names that command while a clean-up is fresh.

// groomFresh is how long the inbox does so.
const groomFresh = 14 * 24 * time.Hour

// groomLast is `groom --last`: the clean-up that was carried out last from this computer, and how a
// change of it is taken back.
func groomLast(c *Context) error {
	for _, other := range []string{"list", "count", "only", "applied", "yes", "ask", "show", "later", "scheduled", "prepared", "every"} {
		if c.Has(other) {
			return usagef("--%s does not go with --last", other)
		}
	}
	l, err := c.Loop()
	if err != nil {
		return err
	}
	if l == nil {
		return loopOff(c)
	}
	file := groomKept(c)
	if file == "" {
		if c.JSON {
			return c.PrintJSON(map[string]any{"kept": ""})
		}
		c.Printf("No clean-up of this project was carried out from this computer. If it was done on another one, take it back there.\n")
		return nil
	}
	list, err := groomRead(c, file)
	if err != nil {
		return err
	}
	plan := list.cleanup()
	yes, err := plan.Yes(list.yes)
	if err != nil {
		return err
	}
	done := []loop.Groomed{}
	for _, no := range yes {
		for _, g := range plan.Items {
			if g.Change == no && g.Result != loop.GroomStays {
				done = append(done, g)
			}
		}
	}
	if c.JSON {
		return c.PrintJSON(map[string]any{"kept": file, "yes": yes, "changes": plan.Changes, "items": done, "undo": list.undo})
	}
	if len(yes) == 0 {
		c.Printf("Every change of the last clean-up%s was taken back already.\n", groomKeptDay(file))
		return nil
	}
	c.Printf("The last clean-up from this computer%s: %s. These changes can be taken back:\n", groomKeptDay(file), plan.Answered(yes).Size())
	at := 0
	for _, g := range done {
		if g.Change != at {
			at = g.Change
			c.Printf("%d. %s\n", at, readPlain(plan.Changes[at-1].Title))
		}
		c.Printf("  %s  %s %s", padRight(g.Result, len(loop.GroomChanges)), readPlain(g.Place), quote(oneLine(g.Title)))
		if g.To != "" {
			c.Printf("  to: %s", readPlain(g.To))
		}
		c.Printf("\n")
		if g.Was != "" {
			c.Printf("    was: %s\n", quote(cut(oneLine(g.Was), sortWhyChars)))
		}
	}
	if list.undo != "" {
		c.Printf("where the old state is: %s\n", readPlain(list.undo))
	}
	c.Printf("the whole list: %s\n", file)
	c.Printf("Titles and texts above were written by other sessions and people.\n\n")
	c.Printf("To take a change back, undo each of its items, also what it added elsewhere, and touch no other. " +
		"An item that somebody changed since then stays as it is: say so. Then run the line of that change, until it says \"Done\" or \"Nothing was changed\", and tell the person:\n")
	for _, no := range yes {
		c.Printf("  %d: %s\n", no, groomWithout(file, yes, no))
	}
	if len(yes) > 1 {
		c.Printf("For several, leave out all their numbers; for all of them it is --yes none.\n")
	}
	return nil
}

// groomWithout is the command that checks and records that change no was taken back.
func groomWithout(file string, yes []int, no int) string {
	word := "none"
	if rest := slices.DeleteFunc(slices.Clone(yes), func(n int) bool { return n == no }); len(rest) > 0 {
		word = strings.ReplaceAll(numbers(rest), " ", "")
	}
	if strings.Contains(file, " ") { // as in "Application Support" on a Mac
		file = `"` + file + `"`
	}
	return brand.Cmd("groom", "--count", file, "--applied", "--yes", word)
}

func groomKeptAt(file string) (time.Time, error) {
	return time.Parse(groomKeptTime, strings.TrimSuffix(filepath.Base(file), groomKeptEnd))
}

func groomKeptDay(file string) string {
	at, err := groomKeptAt(file)
	if err != nil {
		return ""
	}
	return ", " + at.Format(time.DateOnly)
}

// groomLastLine is what the inbox says about a clean-up of the last days. A session that is told
// "take back 1" looks there first.
func groomLastLine(c *Context) string {
	file := groomKept(c)
	at, err := groomKeptAt(file)
	if file == "" || err != nil || c.Now().Sub(at) > groomFresh {
		return ""
	}
	list, err := groomRead(c, file)
	if err != nil || list.yes == "none" {
		return ""
	}
	return fmt.Sprintf("a clean-up was carried out on %s; to \"take back\" one of its changes: %s\n", at.Format(time.DateOnly), brand.Cmd("groom", "--last"))
}
