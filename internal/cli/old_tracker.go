package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/oldtracker"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// Up to v0.6 there was a task tracker in the program. It is gone
// (docs/decisions/2026-12-25-the-old-task-tracker-is-removed.md), and its files are not touched:
// whoever left something in one is told what, and `export` writes it out.

// oldCommands says for each command that went with the tracker what does that now. Skills and notes
// that an older version wrote still tell agents to run them.
var oldCommands = map[string]string{
	"claim":  oldTake,
	"ready":  oldTake,
	"show":   brand.Cmd("show", "B-12") + " shows a note of the inbox. A task is read where the project keeps its tasks",
	"update": oldChange,
	"done":   oldChange,
	"reopen": oldChange,
	"cancel": oldChange,
	"note":   "something worth keeping is noted with " + brand.Cmd("add", "TITLE", "--why", "REASON"),
	"ask":    brand.Cmd("add", "QUESTION", "--why", "REASON", "--kind", "question") + " puts a question to a person",
	"answer": brand.Cmd("sort", "ID", "--answer", "TEXT", "--owner", "NAME") + " passes a person's answer on",
	"query":  brand.Cmd("sort", "--json") + " gives what is in the inbox as data",
}

var (
	oldTake   = "go on with what you were asked to do"
	oldNext   = brand.Cmd("prime", "--overview") + " says what waits and what is next"
	oldChange = "tasks are changed where the project keeps them, such as its tracker or a file. A note of the inbox: " + brand.Cmd("sort", "ID", "--done") + ", or --drop"
)

// oldCommand answers a command that went with the tracker. It says what to do instead first, for an
// agent that has to go on, and then what this project still has in the old file.
func (a *App) oldCommand(ctx context.Context, name string, args ...string) *api.Error {
	e := api.Errorf(api.CodeUsage, "%s belonged to the old task tracker, which is gone", brand.Cmd(append([]string{name}, args...)...)).Hint("%s", oldCommands[name])
	dir := a.Dir
	if dir == "" {
		dir, _ = os.Getwd()
	}
	if cfg, err := project.Load(a.Env, dir, a.host()); err == nil {
		if oldCommands[name] == oldTake && hasRules(cfg) {
			e.Hint("%s", oldNext)
		}
		if left, there := oldLeft(ctx, cfg); there {
			e.Hint("%s", oldHolds(left, hasRules(cfg)))
		} else if !hasRules(cfg) {
			e.Hint("%s", noInbox)
		}
	}
	return e
}

var noInbox = "this project has no inbox yet: a person gives it one with " + brand.Cmd("init")

// oldLeft is what a project still has in the old tracker on this computer. there is false where
// nothing is left, where it was written out already, and where it cannot be read: this is a
// remark, and what it goes with has to work without it.
func oldLeft(ctx context.Context, cfg *project.Config) (left oldtracker.Left, there bool) {
	path := oldtracker.Path(cfg.DataDir, cfg.Project)
	if path == "" || oldtracker.Exported(cfg.DataDir, cfg.Project) || cfg.WouldAllow() != nil {
		return left, false
	}
	left, err := oldtracker.Look(ctx, path)
	return left, err == nil && left.Any()
}

// oldHolds says what is left and how to get at it.
func oldHolds(left oldtracker.Left, hasInbox bool) string {
	var parts []string
	for _, p := range []struct {
		n         int
		one, many string
	}{{left.Tasks, "open task", "open tasks"}, {left.Questions, "open question", "open questions"}, {left.Lessons, "lesson", "lessons"}} {
		if p.n > 0 {
			parts = append(parts, plural(p.n, p.one, p.many))
		}
	}
	list, n := parts[0], left.Tasks+left.Questions+left.Lessons
	if last := len(parts) - 1; last > 0 {
		list = strings.Join(parts[:last], ", ") + " and " + parts[last]
	}
	text := fmt.Sprintf("this project used the old task tracker, which is gone. %s %s still in it, and nothing was deleted. %s writes everything out",
		list, one(n, "is", "are"), brand.Cmd("export"))
	if !hasInbox {
		text += ". " + brand.Cmd("init") + " gives the project an inbox"
	}
	return text
}

// oldStart is the line about it at the start of a session. The person does not see that block, so
// the line asks to be passed on.
func oldStart(ctx context.Context, cfg *project.Config) string {
	has := hasRules(cfg)
	if left, there := oldLeft(ctx, cfg); there {
		return "Tell the person once: " + oldHolds(left, has) + ".\n"
	}
	if !has && !cfg.Derived && cfg.WouldAllow() == nil {
		return brand.Title + ": " + noInbox + ".\n"
	}
	return ""
}

func init() {
	register(&Command{
		Name:     "export",
		Unlisted: true,
		Summary:  "write out what is in the old task tracker",
		Help:     exportHelp,
		Run:      runExport,
	})
}

const exportHelp = `usage: {cmd} export

Prints everything that this project has in the old task tracker, which was in
the program up to v0.6: open tasks first, then questions, lessons and closed
tasks, as Markdown. The file of the tracker is only read, and stays.

After it nobody is told any more that something is left there. Nothing goes
into the inbox by itself: read what it prints, and note what is still worth it
with {cmd} add.

On a server, whoever runs it does this on that machine, outside any
repository, with {env:PROJECT} set to the name of the project.

example:
  {cmd} export > old-tasks.md
`

func runExport(c *Context) error {
	if err := c.Err(); err != nil {
		return err
	}
	if len(c.pos) > 0 {
		return usagef("export takes no argument, got %s", quote(c.pos[0]))
	}
	cfg, err := c.Config()
	if err != nil {
		return err
	}
	path := oldtracker.Path(cfg.DataDir, cfg.Project)
	if path == "" {
		return api.Errorf(api.CodeNotFound, "project %s has nothing in the old task tracker on this computer", cfg.Project).
			Hint("%s lists what is in the inbox", brand.Cmd("sort"))
	}
	if err := cfg.Allowed(); err != nil {
		return err
	}
	all, err := oldtracker.Read(c.Context(), path, cfg.Project)
	if err != nil {
		return err
	}
	if c.JSON {
		err = c.PrintJSON(all)
	} else {
		c.Printf("%s", exportText(all))
		err = c.out.sync()
	}
	if err != nil {
		return err
	}
	if toNowhere(c.out.clean.w) {
		return nil // nobody has seen it, so the next session still speaks of it
	}
	// Where this cannot be remembered the next session says it once more.
	_ = oldtracker.MarkExported(cfg.DataDir, cfg.Project, c.Now())
	return nil
}

// toNowhere reports whether what is written to w is thrown away. A program that is started with its
// output closed gets the null device there as well.
func toNowhere(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	out, err := f.Stat()
	null, nullErr := os.Stat(os.DevNull)
	return err == nil && nullErr == nil && os.SameFile(out, null)
}

// exportText is a tracker as Markdown.
func exportText(all *oldtracker.Everything) string {
	var b strings.Builder
	var open, closed []oldtracker.Task
	for _, t := range all.Tasks {
		if t.Open() {
			open = append(open, t)
		} else {
			closed = append(closed, t)
		}
	}
	fmt.Fprintf(&b, "# The old task tracker of %s\n", all.Project)
	section := func(name string, n int) bool {
		if n > 0 {
			fmt.Fprintf(&b, "\n## %s (%d)\n", name, n)
		}
		return n > 0
	}
	tasks := func(list []oldtracker.Task) {
		for _, t := range list {
			b.WriteString(exportTask(t))
		}
	}
	if section("Open tasks", len(open)) {
		tasks(open)
	}
	if section("Questions", len(all.Questions)) {
		b.WriteString("\n")
		for _, q := range all.Questions {
			about, state := "", "open"
			if q.Task != "" {
				about = ", about " + q.Task
			}
			if !q.Open {
				state = "closed"
			}
			fmt.Fprintf(&b, "- **%s** (%s%s, %s) %s\n", q.ID, state, about, exportDay(q.At), exportUnder(q.Text))
			if q.Answer != "" {
				fmt.Fprintf(&b, "  Answer: %s\n", exportUnder(q.Answer))
			}
		}
	}
	if section("Lessons", len(all.Lessons)) {
		b.WriteString("\n")
		for _, l := range all.Lessons {
			about := l.Kind
			for _, more := range []string{l.Task, l.Paths} {
				if more != "" {
					about += ", " + more
				}
			}
			if l.Replaced {
				about += ", replaced by a later one"
			}
			fmt.Fprintf(&b, "- **%s** (%s, %s) %s\n", l.ID, about, exportDay(l.At), exportUnder(l.Text))
		}
	}
	if section("Closed tasks", len(closed)) {
		tasks(closed)
	}
	if len(all.Tasks)+len(all.Questions)+len(all.Lessons) == 0 {
		b.WriteString("\nIt is empty.\n")
	}
	return b.String()
}

func exportTask(t oldtracker.Task) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\n### %s %s\n\n", t.ID, oneLine(t.Title))
	line := t.State + fmt.Sprintf(", priority %d (0 is the most urgent), filed %s", t.Priority, exportDay(t.CreatedAt))
	if t.ClosedAt != "" {
		line += ", closed " + exportDay(t.ClosedAt)
	}
	b.WriteString(line + "\n")
	if t.Why != "" {
		b.WriteString("\n" + t.Why + "\n")
	}
	b.WriteString("\n")
	for _, f := range []struct {
		name   string
		values []string
	}{
		{"Part of", some(t.Parent)}, {"Same as", some(t.DupOf)}, {"Waits for", t.WaitsFor}, {"Related", t.Related},
		{"Files", t.Paths}, {"Labels", t.Labels}, {"Outcome", some(t.Outcome)}, {"Evidence", some(t.Evidence)},
	} {
		if len(f.values) > 0 {
			fmt.Fprintf(&b, "- %s: %s\n", f.name, exportUnder(strings.Join(f.values, ", ")))
		}
	}
	for _, d := range t.DoneWhen {
		fmt.Fprintf(&b, "- Done when: %s\n", exportUnder(d))
	}
	for _, n := range t.Notes {
		fmt.Fprintf(&b, "- %s, %s, %s: %s\n", exportDay(n.At), n.By, n.Kind, exportUnder(n.Text))
	}
	return strings.TrimRight(b.String(), "\n") + "\n"
}

func some(s string) []string {
	if s == "" {
		return nil
	}
	return []string{s}
}

// exportDay is the day of a time as the old file gives it.
func exportDay(at string) string { day, _, _ := strings.Cut(at, "T"); return day }

// exportUnder keeps the further lines of a text under the point of the list it stands in.
func exportUnder(s string) string { return strings.ReplaceAll(strings.TrimSpace(s), "\n", "\n  ") }

// loopOff is the error of every command that works with the inbox, in a project that has none.
func loopOff(c *Context) error {
	cfg, err := c.Config()
	if err != nil {
		return err
	}
	e := api.Errorf(api.CodeNotFound, "this project has no inbox: there is no %s in %s", brand.RulesFile(), flat(cfg.Root)).
		Hint("a person gives it one with %s, which writes that file: the kinds of note and where each goes", brand.Cmd("init"))
	if left, there := oldLeft(c.Context(), cfg); there {
		e.Hint("%s", oldHolds(left, true))
	}
	return e
}
