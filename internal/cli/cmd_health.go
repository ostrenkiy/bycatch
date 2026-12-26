package cli

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/spf13/pflag"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/health"
	"github.com/ostrenkiy/bycatch/internal/health/backlogmd"
	"github.com/ostrenkiy/bycatch/internal/health/beads"
)

func init() {
	register(&Command{
		Name:    "health",
		Summary: "lint a backlog that coding agents write to: score, top findings",
		Help:    healthHelp,
		Flags: func(f *pflag.FlagSet) {
			f.String("store", "", "")
			f.Bool("online", false, "") // up to v0.5.1; a schedule may still name it
			f.MarkHidden("online")
			f.String("from", "", "")
			f.String("as-of", "", "")
			f.Int("limit", 0, "")
			f.Bool("explain", false, "")
			f.String("closest", "", "")
		},
		Run: runHealth,
	})
}

const healthHelp = `usage: {cmd} health [DIR] [--from FILE] [--store NAME] [--as-of DATE]
                [--limit N] [--explain | --closest WHAT]

A linter for backlogs that coding agents write to. Changes nothing, and says
in a sentence what ails the list, then how old the tasks are and what matters
most: no criteria, vague, untouched for a year, stalled for 14 days, one title
twice, broken links, too many at the top priority.
Reads the tasks where {rules} says they are, else the Backlog.md
folder or Beads export in DIR (default: here) or above it.

  --from FILE    check a list that you bring from a tracker or any other tool,
                 or - for stdin: a line of JSON for each open item with place,
                 title, text, done_when, active, created, updated and type.
                 One of the type "idea" is not asked when it is done
  --store NAME   backlog.md or beads, when a repository has both
  --as-of DATE   count ages to this day (YYYY-MM-DD) instead of today
  --limit N      show the N most important findings (default 5)
  --explain      print the score formula and the rules, and read nothing
  --closest WHAT  the five open items worded most like one (its place), like a
                 new one (its title), or like each (all): to read, no findings

example: {cmd} health --from open-issues.jsonl --closest "Login fails"
`

// healthAdapters are the stores the check can read, in the order they are looked for.
func healthAdapters() []health.Adapter {
	return []health.Adapter{backlogmd.Adapter{}, beads.Adapter{}}
}

func runHealth(c *Context) error {
	dir := c.Path(c.Args().OptText("directory"))
	storeName := strings.ToLower(strings.TrimSpace(c.Str("store")))
	limit := c.Count("limit")
	now := c.Now()
	if c.Has("as-of") {
		day, err := time.Parse(time.DateOnly, strings.TrimSpace(c.Str("as-of")))
		if err != nil {
			c.Fail(usagef("--as-of takes a day written as YYYY-MM-DD, not %s", quote(c.Str("as-of"))))
		}
		now = day
	}
	if err := c.Err(); err != nil {
		return err
	}

	if c.Bool("online") {
		return usagef("--online is gone: %s no longer reads a tracker itself", brand.Title).
			Hint("%s checks a list that you bring with your own tools; %s shows its form", brand.Cmd("health", "--from", "FILE"), brand.Cmd("health", "--help"))
	}
	if c.Bool("explain") {
		if c.JSON {
			return c.PrintJSON(health.Formula())
		}
		c.Printf("%s", health.Explain())
		return nil
	}

	b, err := healthLoad(c, dir, storeName)
	if err != nil {
		return err
	}
	if c.Has("closest") {
		return healthClosest(c, &b.Backlog, c.Str("closest"))
	}
	rep := health.Check(&b.Backlog, health.Options{Now: now, Top: limit})
	rep.Notes = append(rep.Notes, b.notes...)
	if c.JSON {
		return c.PrintJSON(rep)
	}
	c.Printf("%s", healthText(rep))
	return nil
}

// healthError turns a failure of reading or checking into the error the command line
// prints. An adapter may return an *api.Error of its own.
func healthError(err error) error {
	var e *api.Error
	if errors.As(err, &e) {
		return e
	}
	return api.Errorf(api.CodeInternal, "cannot read the backlog: %v", err)
}

// healthFind looks for a backlog in dir and then in each directory above it, and stops
// at the first directory that has one. Two stores in one directory are a question for
// the caller, not a guess.
func healthFind(dir, want string) (health.Adapter, string, error) {
	adapters := healthAdapters()
	var names []string
	for _, a := range adapters {
		names = append(names, a.Name())
	}
	if want != "" {
		known := false
		for _, a := range adapters {
			known = known || a.Name() == want
		}
		if !known {
			return nil, "", usagef("--store takes one of %s, not %s", strings.Join(names, ", "), quote(want))
		}
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return nil, "", api.Errorf(api.CodeNotFound, "%s is not a directory", quote(dir))
	}
	for at := dir; ; {
		var found []health.Adapter
		for _, a := range adapters {
			if (want == "" || a.Name() == want) && a.Find(at) {
				found = append(found, a)
			}
		}
		switch {
		case len(found) == 1:
			return found[0], at, nil
		case len(found) > 1:
			var here []string
			for _, a := range found {
				here = append(here, a.Name())
			}
			return nil, "", usagef("%s holds more than one backlog: %s", quote(at), strings.Join(here, ", ")).
				Hint("name the one to lint: %s", brand.Cmd("health", "--store", here[0]))
		}
		up := filepath.Dir(at)
		if up == at {
			break
		}
		at = up
	}
	e := api.Errorf(api.CodeNotFound, "no backlog in %s or in a directory above it", quote(dir))
	if want != "" {
		e = api.Errorf(api.CodeNotFound, "no %s backlog in %s or in a directory above it", want, quote(dir))
	}
	return nil, "", e.Hint("looked for a Backlog.md folder (backlog/ with tasks/ in it), for %s and for %s", beads.File, brand.RulesFile()).
		Hint("run it inside the repository, or name the directory: %s", brand.Cmd("health", "DIR"))
}

// healthLabel is how a kind of finding reads in text.
func healthLabel(kind string) string {
	switch kind {
	case health.KindSameTitle:
		return "same title"
	case health.KindNoCriteria:
		return "no criteria"
	case health.KindBrokenLink:
		return "broken links"
	}
	return kind // vague, untouched, stalled, priority-pile-up
}

// healthSays is the report in one sentence, for a person: the two kinds of finding that cost most,
// with how many open items they touch. A score alone says neither what is wrong nor what to do, and
// it does not rise when half of a list goes, because it is made of shares (issue 228).
func healthSays(rep *health.Report) string {
	if rep.Open == 0 {
		return "No open items, so there is nothing to check."
	}
	kinds := slices.DeleteFunc(slices.Clone(rep.Kinds), func(k health.KindResult) bool { return !k.Checked || k.Affected == 0 })
	slices.SortStableFunc(kinds, func(a, b health.KindResult) int { return cmp.Compare(b.Lost, a.Lost) })
	of := plural(rep.Open, "open item", "open items")
	if len(kinds) == 0 {
		return of + ", and the checks found nothing wrong."
	}
	var parts []string
	for _, k := range kinds[:min(len(kinds), 2)] {
		parts = append(parts, healthTouches(k))
	}
	return "Of " + of + ", " + strings.Join(parts, " and ") + "."
}

// healthTouches says how many open items a kind of finding touches: "24 were not touched for over a year".
func healthTouches(k health.KindResult) string {
	one, many := healthLabel(k.Kind), healthLabel(k.Kind)
	switch k.Kind {
	case health.KindSameTitle:
		one, many = "has the title of another", "have the title of another"
	case health.KindNoCriteria:
		one, many = "does not say when it is done", "do not say when they are done"
	case health.KindVague:
		one, many = "says too little to act on", "say too little to act on"
	case health.KindUntouched:
		one, many = "was not touched for over a year", "were not touched for over a year"
	case health.KindStalled:
		one, many = "was started and then left for 14 days", "were started and then left for 14 days"
	case health.KindBrokenLink:
		one, many = "points to something closed or missing", "point to something closed or missing"
	case health.KindPileUp:
		one, many = "has the top priority", "have the top priority"
	}
	return plural(k.Affected, one, many)
}

// healthText renders a report:
//
//	Of 61 open items, 24 were not touched for over a year and 9 do not say when they are done.
//	backlog.md · backlog · 184 items, 61 open · as of 2026-12-14 · health-6
//
//	                   findings   open items   points lost
//	untouched                 1   24    39%    11.8 of 15
//	…
//
//	last touched
//	under a month              12
//	…
//	the oldest, to begin with
//	2023-04-02          task-7  "Move the billing pages"
//
//	top findings
//	stalled             task-41  "Fix the flaky login test"
//	                    in progress, unchanged for 60 days (since 2026-10-15)
//	                    fix: finish it, put it back to open with a note, or close it
func healthText(rep *health.Report) string {
	var b strings.Builder
	b.WriteString(healthSays(rep) + "\n")
	fmt.Fprintf(&b, "%s\n\n", facts(rep.Store, flat(rep.Path),
		fmt.Sprintf("%s, %d open", plural(rep.Items, "item", "items"), rep.Open),
		"as of "+rep.AsOf, rep.Version))

	const label = 20
	b.WriteString(padRight("", label) + "findings   open items   points lost\n")
	for _, k := range rep.Kinds {
		if !k.Checked {
			why := k.Why
			if why == "" {
				why = "the store records no dates"
			}
			b.WriteString(padRight(healthLabel(k.Kind), label) + "not checked: " + why + "\n")
			continue
		}
		fmt.Fprintf(&b, "%s%8d   %4d  %3.0f%%   %5.1f of %d\n", padRight(healthLabel(k.Kind), label),
			k.Findings, k.Affected, k.Rate*100, k.Lost, k.Weight)
	}

	if a := rep.Ages; a != nil {
		b.WriteString("\nlast touched\n")
		for _, s := range a.Steps {
			fmt.Fprintf(&b, "%s%8d\n", padRight(s.Step, label), s.Items)
		}
		if len(a.Oldest) > 0 {
			b.WriteString("the oldest, to begin with\n")
		}
		for _, o := range a.Oldest {
			b.WriteString(padRight(o.Since, label) + flat(o.ID) + "  " + quote(cutToFit(oneLine(o.Title), 48, titleLen)) + "\n")
		}
	}

	if len(rep.Top) > 0 {
		b.WriteString("\ntop findings\n")
	}
	for _, f := range rep.Top {
		ids := strings.Join(f.IDs, ", ")
		switch f.Kind {
		case health.KindSameTitle:
			ids = strings.Join(f.IDs, " ~ ")
		case health.KindPileUp:
			ids = fmt.Sprintf("%d items", len(f.IDs))
		case health.KindNoCriteria:
			if len(f.IDs) > 1 {
				ids, f.Title = fmt.Sprintf("%d items", len(f.IDs)), ""
			}
		case health.KindUntouched:
			ids = "the oldest, above"
		}
		line := padRight(healthLabel(f.Kind), label) + flat(ids)
		if f.Title != "" && f.Kind != health.KindPileUp && f.Kind != health.KindUntouched {
			line += "  " + quote(cutToFit(oneLine(f.Title), 48, titleLen))
		}
		b.WriteString(line + "\n")
		b.WriteString(padRight("", label) + cutPrinted(readPlain(f.Reason), 80-label) + "\n")
		b.WriteString(padRight("", label) + "fix: " + readPlain(f.Fix) + "\n")
	}

	for _, n := range rep.Notes {
		b.WriteString("\nnote: " + n + "\n")
	}
	if n := len(rep.Skipped); n > 0 {
		fmt.Fprintf(&b, "\n%s could not be read as items; --json lists them\n", plural(n, "entry", "entries"))
	}
	b.WriteString("\n")
	if rest := len(rep.Findings) - len(rep.Top); rest > 0 {
		fmt.Fprintf(&b, "%d more: %s\n", rest, brand.Cmd("health", "--json"))
	}
	if rep.Open > 0 {
		fmt.Fprintf(&b, "score %d of 100, from shares and not from counts: a list that got shorter can score lower\n", rep.Score)
	}
	b.WriteString("how the score is made: " + brand.Cmd("health", "--explain") + "\n")
	if len(rep.Alike) > 0 {
		b.WriteString("\nworded most alike: read each pair in full, some may be the same work and most are not\n")
		for _, p := range rep.Alike {
			fmt.Fprintf(&b, "  %s %s ~ %s %s\n", flat(p[0].ID), quote(cutToFit(oneLine(p[0].Title), 40, titleLen)),
				flat(p[1].ID), quote(cutToFit(oneLine(p[1].Title), 40, titleLen)))
		}
	}
	if rep.Open > 0 {
		b.WriteString("\n" + healthUnseen(rep))
	}
	return b.String()
}

// healthUnseen says what no rule here can find. Agents that were asked how healthy a backlog is
// answered from its wording alone, or read the first lines of each item and looked into the code
// for the few that seemed finished. So the report names the steps that are left.
func healthUnseen(rep *health.Report) string {
	closest := []string{"health", "--closest", "all"}
	if rep.Store == healthList {
		closest = []string{"health", "--from", "FILE", "--closest", "all"}
	}
	same := "work, or one that settles the other? " + brand.Cmd(closest...) + "\n     names the five to read for each\n"
	if len(rep.Alike) > 0 {
		same = "work? Read both texts of each pair above. For more: " + brand.Cmd(closest...) + "\n"
	}
	return "These rules read words and dates only. How healthy the list is takes four more steps:\n" +
		"  1. Read every item to its end, with its comments, and not only the first lines.\n" +
		"  2. Ask of each item, not only of those that look finished: does the code do it already?\n" +
		"     Open the code, and search the changelog and the messages of the commits for what it\n" +
		"     wants and for its number. A comment or an age is no proof.\n" +
		"  3. Which items are the same " + same +
		"  4. Which did somebody begin and leave, also where no status says so? Which could nobody act\n" +
		"     on, such as a form that was never filled in, or a text that only points to a talk?\n" +
		"In your answer name the items by their place under each fault. What is likely and not sure belongs\n" +
		"in it too, marked so. Say what you did not read.\n" +
		"A list from another tool comes with --from FILE: " + brand.Cmd("health", "--help") + "\n"
}

// healthPlace is what looks like the place of an item and not like a title.
var healthPlace = regexp.MustCompile(`^(?:#?[0-9]+|[A-Za-z][A-Za-z0-9_]*-[0-9]+|https?://\S+|\S+:[0-9]+)$`)

// healthClosest names the open items worded most like one, like a new one, or like each of them.
// They are places to read: nothing here says that two are the same.
func healthClosest(c *Context, b *health.Backlog, what string) error {
	what = strings.TrimSpace(what)
	if what == "" {
		return usagef("--closest takes the place of an item, the title of a new one, or all")
	}
	look := health.NewLookup(b)
	var out []health.Close
	if strings.EqualFold(what, "all") {
		out = look.All()
	} else if one, ok := look.Of(what); ok {
		out = []health.Close{one}
	} else if healthPlace.MatchString(what) {
		return api.Errorf(api.CodeNotFound, "no open item has the place %s", quote(what)).
			Hint("name it as the list does, or give the title of a new item")
	} else {
		head, text, _ := strings.Cut(what, "\n")
		out = []health.Close{look.New(strings.TrimSpace(head), text)}
	}
	if c.JSON {
		return c.PrintJSON(struct {
			Closest []health.Close `json:"closest"`
		}{out})
	}
	var t strings.Builder
	if len(out) == 1 && !strings.EqualFold(what, "all") {
		if len(out[0].To) == 0 {
			c.Printf("no open item shares a word with %s\n", quote(cutToFit(oneLine(out[0].Title), 48, titleLen)))
			return nil
		}
		fmt.Fprintf(&t, "worded most like %s, the closest first:\n", quote(cutToFit(oneLine(out[0].Title), 48, titleLen)))
		var rows table
		for _, n := range out[0].To {
			rows.add(flat(n.ID), title(n.Title))
		}
		t.WriteString(loopIndent(rows.String(), "  "))
	} else {
		t.WriteString("each open item, and those worded most like it, the closest first:\n")
		for _, o := range out {
			var ids []string
			for _, n := range o.To {
				ids = append(ids, flat(n.ID))
			}
			fmt.Fprintf(&t, "  %s: %s\n", flat(o.ID), cmp.Or(strings.Join(ids, " "), "none"))
		}
	}
	t.WriteString("Places to read, and no findings: most are other work. Open one before you call it the same.\n")
	c.Printf("%s", t.String())
	return nil
}
