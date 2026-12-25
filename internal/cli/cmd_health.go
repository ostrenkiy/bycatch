package cli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/spf13/pflag"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/health"
	"github.com/ostrenkiy/bycatch/internal/health/backlogmd"
	"github.com/ostrenkiy/bycatch/internal/health/beads"
	"github.com/ostrenkiy/bycatch/internal/health/ownstore"
	"github.com/ostrenkiy/bycatch/internal/project"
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
		},
		Run: runHealth,
	})
}

const healthHelp = `usage: {cmd} health [DIR] [--from FILE] [--store NAME] [--as-of DATE]
                [--limit N] [--explain]

A linter for backlogs that coding agents write to. Changes nothing, and says
in a sentence what ails the list, then the findings that matter most: likely
duplicates, no criteria, vague, untouched for 30 days, stalled for 14, broken
links, too many at the top priority. They are likely, not certain.
Reads the tasks where {rules} says they are, else the Backlog.md
folder, Beads export or {name} store in DIR (default: here) or above it.

  --from FILE    check a list that you bring from a tracker or any other tool,
                 or - for stdin: a line of JSON for each open item with place,
                 title, text, done_when, active, created, updated and type.
                 One of the type "idea" is not asked when it is done
  --store NAME   backlog.md, beads or {cmd}, when a repository has several
  --as-of DATE   count ages to this day (YYYY-MM-DD) instead of today
  --limit N      show the N most important findings (default 5)
  --explain      print the score formula and the rules, and read nothing

examples:
  {cmd} health --from open-issues.jsonl
`

// healthAdapters are the stores the check can read, in the order they are looked for.
// dir is where the search starts.
func healthAdapters(c *Context, dir string) []health.Adapter {
	return []health.Adapter{backlogmd.Adapter{}, beads.Adapter{}, healthOwn{c, dir}}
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
	rep, err := health.Check(c.Context(), &b.Backlog, health.Options{Now: now, Top: limit})
	if err != nil {
		return healthError(err)
	}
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
func healthFind(c *Context, dir, want string) (health.Adapter, string, error) {
	adapters := healthAdapters(c, dir)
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
	return nil, "", e.Hint("looked for a Backlog.md folder (backlog/ with tasks/ in it), for %s and for %s", beads.File, brand.ProjectFile()).
		Hint("run it inside the repository, or name the directory: %s", brand.Cmd("health", "DIR"))
}

// healthOwn reads this tool's own store, the one the project file in a directory names.
// The store is opened read-only and only from a repository attached to it, as for every
// other command; unlike every other command, nothing is created when there is none.
//
// from is the directory the search started in. It can be in another repository than the
// project file that was found above it, and it is the one that has to be attached.
type healthOwn struct {
	c    *Context
	from string
}

func (healthOwn) Name() string { return ownstore.Name() }

func (healthOwn) Find(dir string) bool {
	info, err := os.Lstat(project.FileIn(dir))
	return err == nil && info.Mode().IsRegular()
}

func (a healthOwn) Load(ctx context.Context, dir string) (*health.Backlog, error) {
	cfg, err := a.c.ConfigAt(dir)
	if err != nil {
		return nil, err
	}
	if cfg.Server != "" {
		return nil, usagef("%s reads a store on this machine, and %s sends commands to a server", brand.Cmd("health"), project.EnvServer).
			Hint("run it with %s unset to lint the local store", project.EnvServer)
	}
	path := project.StorePath(cfg.DataDir, cfg.Project)
	if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
		return nil, api.Errorf(api.CodeNotFound, "backlog %s has no store on this machine yet: there is nothing to lint", cfg.Project).
			Hint("the first command that files a task creates it: %s", brand.Cmd("add", "--help"))
	}
	// The store exists, so admitting creates nothing: it passes or refuses.
	cfg.Dir = a.from
	if err := cfg.Allowed(); err != nil {
		return nil, err
	}
	return ownstore.Load(ctx, path, "project "+cfg.Project, a.c.Now())
}

// healthLabel is how a kind of finding reads in text.
func healthLabel(kind string) string {
	switch kind {
	case health.KindDuplicates:
		return "likely duplicates"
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

// healthTouches says how many open items a kind of finding touches: "24 were not touched for 30 days".
func healthTouches(k health.KindResult) string {
	one, many := healthLabel(k.Kind), healthLabel(k.Kind)
	switch k.Kind {
	case health.KindDuplicates:
		one, many = "looks like the same work as another", "look like the same work as another"
	case health.KindNoCriteria:
		one, many = "does not say when it is done", "do not say when they are done"
	case health.KindVague:
		one, many = "says too little to act on", "say too little to act on"
	case health.KindUntouched:
		one, many = "was not touched for 30 days", "were not touched for 30 days"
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
//	Of 61 open items, 24 were not touched for 30 days and 9 do not say when they are done.
//	backlog.md · backlog · 184 items, 61 open · as of 2026-12-14 · health-1
//
//	                   findings   open items   points lost
//	likely duplicates         3    6    10%    12.3 of 25
//	…
//
//	top findings
//	likely duplicates   task-41 ~ task-87  "Fix the flaky login test"
//	                    look like the same work: shared words: login, flaky
//	                    fix: close one as a duplicate, or link them if they overlap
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

	if len(rep.Top) > 0 {
		b.WriteString("\ntop findings\n")
	}
	for _, f := range rep.Top {
		ids := strings.Join(f.IDs, ", ")
		switch f.Kind {
		case health.KindDuplicates:
			ids = strings.Join(f.IDs, " ~ ")
		case health.KindPileUp:
			ids = fmt.Sprintf("%d items", len(f.IDs))
		}
		line := padRight(healthLabel(f.Kind), label) + flat(ids)
		if f.Title != "" && f.Kind != health.KindPileUp {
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
	return b.String()
}
