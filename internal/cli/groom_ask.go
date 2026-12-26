package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/loop"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// groomAskPerson is `groom --ask FILE`: the message for the person, once the list adds up, and
// with --show the items behind a change.
func groomAskPerson(c *Context) error {
	for _, other := range []string{"list", "count", "only", "applied", "yes"} {
		if c.Has(other) {
			return usagef("--%s does not go with --ask", other)
		}
	}
	if !c.Has("ask") {
		return usagef("--show goes with --ask FILE")
	}
	l, err := c.Loop()
	if err != nil {
		return err
	}
	if l == nil {
		return loopOff(c)
	}
	list, err := groomRead(c, c.Str("ask"))
	if err != nil {
		return err
	}
	if len(list.results) == 0 {
		return usagef("%s has no item in it", quote(c.Str("ask")))
	}
	plan := list.cleanup()
	if c.Has("show") {
		// It was counted when the person was asked, so the homes are not read again for this.
		no := 0
		if word := strings.TrimSpace(c.Str("show")); !strings.EqualFold(word, "all") {
			if no, err = strconv.Atoi(word); err != nil || no < 1 {
				return usagef("--show takes the number of a change, or all")
			}
		}
		text, err := plan.Show(no)
		if err != nil {
			return err
		}
		cleanupPrinted(c, text, false)
		if c.JSON {
			return c.PrintJSON(map[string]string{"message": text})
		}
		c.Printf("%s", text)
		return nil
	}

	counted, err := groomReady(c, l, list)
	if err != nil {
		return err
	}
	cleanupPrinted(c, plan.Message(), true)
	if c.JSON {
		return c.PrintJSON(map[string]any{"message": plan.Message(), "counted": counted})
	}
	c.Printf("%s", plan.Message())
	return nil
}

// groomReady holds a list against what the homes hold and against what a message has room for. It
// prints what is missing, and returns an error then, because nobody is asked about such a list.
func groomReady(c *Context, l *loop.Loop, list groomList) (counted loop.Counted, err error) {
	held, err := l.Held(c.Context(), list.only...)
	if err != nil {
		return counted, err
	}
	counted = loop.CountGroomed(held, list.results, false)
	unready := list.cleanup().Problems(false)
	if len(counted.Problems)+len(unready) > 0 {
		if c.JSON {
			if err := c.PrintJSON(map[string]any{"counted": counted, "problems": unready}); err != nil {
				return counted, err
			}
			return counted, Exit(api.ExitFindings)
		}
		if len(counted.Problems) > 0 {
			c.Printf("%s", groomCountText(counted, false))
		}
		if len(unready) > 0 {
			c.Printf("not ready for a person:\n%s", groomProblems(unready))
		}
		return counted, Exit(api.ExitFindings)
	}
	return counted, nil
}

func groomProblems(problems []string) string {
	var b strings.Builder
	for _, p := range problems[:min(len(problems), groomProblemsMost)] {
		b.WriteString("  " + readPlain(p) + "\n")
	}
	if more := len(problems) - groomProblemsMost; more > 0 {
		fmt.Fprintf(&b, "  and %d more\n", more)
	}
	return b.String()
}

// unready is the error for a list whose changes cannot be used.
func unready(problems []string) error {
	err := usagef("the changes in the list are not ready")
	for _, p := range problems[:min(len(problems), groomProblemsMost)] {
		err = err.Hint("%s", readPlain(p))
	}
	return err
}

// groomAnswered is `groom --count FILE --yes 1,2`: what the answer of a person lets happen, and
// with --applied whether that is what happened. The numbers that got no yes stay, so nobody has
// to change the list for a no.
func groomAnswered(c *Context, l *loop.Loop, list groomList) error {
	name := c.Str("count")
	if !c.Has("yes") {
		return usagef("the list has numbered changes: say which got a yes").
			Hint("%s, or all, \"all but 3\", or none", brand.Cmd("groom", "--count", "FILE", "--applied", "--yes", "1,2"))
	}
	plan := list.cleanup()
	if len(plan.Changes) == 0 {
		return usagef("--yes names changes by their number, and the list has none")
	}
	if problems := plan.Problems(true); len(problems) > 0 {
		return unready(problems)
	}
	yes, err := plan.Yes(c.Str("yes"))
	if err != nil {
		return err
	}
	var no []int
	for _, ch := range plan.Changes {
		if !slices.Contains(yes, ch.No) {
			no = append(no, ch.No)
		}
	}
	var open []int // "all" was no yes to these
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(c.Str("yes"))), "all") {
		open = plan.Unproven()
	}
	plan = plan.Answered(yes)
	cleanupAnswered(c)
	held, err := l.Held(c.Context(), list.only...)
	if err != nil {
		return err
	}
	if !c.Bool("applied") {
		return groomDues(c, plan, plan.Dues(held), yes, no, open)
	}

	counted := loop.CountGroomed(held, plan.Items, true)
	if len(counted.Problems) > 0 {
		if c.JSON {
			if err := c.PrintJSON(counted); err != nil {
				return err
			}
		} else {
			c.Printf("%s", groomCountText(counted, true))
		}
		return Exit(api.ExitFindings)
	}
	kept := ""
	if cfg, err := c.Config(); err == nil {
		loopTally(cfg).Groomed(c.Now())
		_ = l.CleanUp(c.Context(), loop.CleanUpDone) // only an offer hangs on it
		// Without a yes there is nothing to keep, except where that takes an earlier clean-up back.
		if name != "-" && (len(yes) > 0 || strings.HasSuffix(name, groomKeptEnd)) {
			if kept, err = groomKeep(c, cfg, list, append([]int{}, yes...)); err != nil {
				return err
			}
		}
	}
	if c.JSON {
		return c.PrintJSON(struct {
			loop.Counted
			Yes  []int  `json:"yes"`
			No   []int  `json:"no"`
			Kept string `json:"kept"`
		}{counted, yes, append([]int{}, no...), kept})
	}
	c.Printf("%s", groomDone(plan, yes, no))
	c.Printf("%s", groomCountText(counted, true))
	if kept != "" {
		c.Printf("kept, to take a change back later: %s\n", filepath.ToSlash(kept))
	}
	return nil
}

func numbers(ns []int) string {
	words := make([]string, len(ns))
	for i, n := range ns {
		words[i] = strconv.Itoa(n)
	}
	return strings.Join(words, ", ")
}

// groomDone is the line that the person reads at the end.
func groomDone(plan loop.Cleanup, yes, no []int) string {
	if len(yes) == 0 {
		return "Nothing was changed.\n"
	}
	text := "Done: " + plan.Size() + ". Changed: " + numbers(yes) + "."
	if len(no) > 0 {
		text += " Left as it was: " + numbers(no) + "."
	}
	return text + fmt.Sprintf(" To undo one, say \"take back %d\".\n", yes[0])
}

// groomDues tells the agent what it may change now.
func groomDues(c *Context, plan loop.Cleanup, dues []loop.Due, yes, no, open []int) error {
	if c.JSON {
		return c.PrintJSON(map[string]any{"yes": yes, "no": append([]int{}, no...), "unproven": append([]int{}, open...), "items": dues})
	}
	word := "none"
	if len(yes) > 0 {
		word = strings.ReplaceAll(numbers(yes), " ", "")
		c.Printf("yes to %s", numbers(yes))
		if len(no) > 0 {
			c.Printf("; no to %s", numbers(no))
		}
		c.Printf(". %s\nchange these %s and nothing else:\n", plan.Size(), plural(len(dues), "item", "items"))
	} else {
		c.Printf("no to all: change nothing\n")
	}
	if len(open) > 0 {
		c.Printf("\"all\" is no yes to %s: neither the code nor a decision shows that it is over. Unless the person answered it by its number, ask about it\n", numbers(open))
	}
	at := 0
	for _, d := range dues {
		if d.Change != at {
			at = d.Change
			c.Printf("%d. %s\n", at, readPlain(plan.Changes[at-1].Title))
		}
		c.Printf("  %s  %s %s", padRight(d.Result, len(loop.GroomChanges)), readPlain(d.Place), quote(oneLine(d.Title)))
		if d.To != "" {
			c.Printf("  to: %s", readPlain(d.To))
		}
		c.Printf("\n")
		if d.Gone {
			c.Printf("    ! it changed, or is gone: leave it, say so, and set its result to %s in the list\n", loop.GroomStays)
		}
	}
	c.Printf("then: %s\n", brand.Cmd("groom", "--count", "FILE", "--applied", "--yes", word))
	return nil
}

// groomKeptEnd is how the list of a clean-up that was carried out is named. One that only waits
// for an answer lies beside it without that end.
const groomKeptEnd = "-done.jsonl"

// groomKeptTime is the time in front of it, in UTC.
const groomKeptTime = "2006-01-02-150405"

func groomDir(cfg *project.Config) string {
	return filepath.Join(project.StoreDir(cfg.DataDir, cfg.Project), "groom")
}

// groomKeep keeps a list beside the store: one that waits for an answer, with yes nil, so that a
// later session can carry it out, and one that was carried out, so that it can take a change back.
func groomKeep(c *Context, cfg *project.Config, list groomList, yes []int) (string, error) {
	if cfg.DataDir == "" {
		return "", nil
	}
	var b strings.Builder
	add := func(v any) error {
		line, err := json.Marshal(v)
		b.Write(append(line, '\n'))
		return err
	}
	var err error
	if len(list.only) > 0 {
		err = add(map[string][]string{"only": list.only})
	}
	for _, g := range list.results {
		if err == nil {
			err = add(g)
		}
	}
	for _, ch := range list.changes {
		if err == nil {
			err = add(ch)
		}
	}
	if err == nil && list.undo+list.note != "" {
		err = add(map[string]string{"undo": list.undo, "note": list.note})
	}
	end := ".jsonl"
	if yes != nil {
		end = groomKeptEnd
		word := "none"
		if len(yes) > 0 {
			word = strings.ReplaceAll(numbers(yes), " ", "")
		}
		if err == nil {
			err = add(map[string]string{"yes": word})
		}
	}
	to := filepath.Join(groomDir(cfg), c.Now().UTC().Format(groomKeptTime)+end)
	if err == nil {
		err = os.MkdirAll(filepath.Dir(to), 0o700)
	}
	if err == nil {
		err = os.WriteFile(to, []byte(b.String()), 0o600)
	}
	if err != nil {
		return "", api.Errorf(api.CodeUnavailable, "the clean-up is fine, but its list cannot be kept: %v", err)
	}
	return to, nil
}

// groomCleaned are the clean-ups carried out from this computer since then, read from the lists that
// were kept. Taking a change back keeps the same list anew, and then the later one counts.
func groomCleaned(c *Context, since time.Time) []loop.Cleaned {
	cfg, err := c.Config()
	if err != nil || cfg.DataDir == "" {
		return nil
	}
	found, _ := filepath.Glob(filepath.Join(groomDir(cfg), "*"+groomKeptEnd))
	slices.Sort(found)
	var out []loop.Cleaned
	var keys []string
	for _, file := range found {
		at, err := time.Parse(groomKeptTime, strings.TrimSuffix(filepath.Base(file), groomKeptEnd))
		if err != nil || at.Before(since) {
			continue
		}
		list, err := groomRead(c, file)
		if err != nil {
			continue
		}
		plan := list.cleanup()
		yes, err := plan.Yes(list.yes)
		if err != nil {
			continue
		}
		one := loop.Cleaned{At: at, Only: list.only}
		one.Before, one.After, one.Moved = plan.Answered(yes).Sizes()
		var key strings.Builder
		for _, g := range list.results {
			fmt.Fprintf(&key, "%q %q\n", g.Place, g.Title)
		}
		if i := slices.Index(keys, key.String()); i >= 0 {
			out, keys = slices.Delete(out, i, i+1), slices.Delete(keys, i, i+1)
		}
		if len(yes) > 0 {
			out, keys = append(out, one), append(keys, key.String())
		}
	}
	return out
}

// groomKept is the list of the last clean-up that was carried out from this computer, or "".
func groomKept(c *Context) string {
	cfg, err := c.Config()
	if err != nil || cfg.DataDir == "" {
		return ""
	}
	found, _ := filepath.Glob(filepath.Join(groomDir(cfg), "*"+groomKeptEnd))
	if len(found) == 0 {
		return ""
	}
	slices.Sort(found)
	return filepath.ToSlash(found[len(found)-1])
}
