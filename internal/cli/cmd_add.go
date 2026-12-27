package cli

import (
	"errors"
	"strings"
	"time"

	"github.com/spf13/pflag"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/home"
	"github.com/ostrenkiy/bycatch/internal/inbox"
	"github.com/ostrenkiy/bycatch/internal/loop"
	"github.com/ostrenkiy/bycatch/internal/origin"
	"github.com/ostrenkiy/bycatch/internal/project"
	"github.com/ostrenkiy/bycatch/internal/record"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

func init() {
	register(&Command{
		Name:    "add",
		Summary: "note a leftover and why",
		Help:    addHelp,
		Flags: func(f *pflag.FlagSet) {
			f.String("why", "", "")
			f.StringArray("done-when", nil, "")
			f.StringArray("path", nil, "")
			f.String("kind", "", "")
			f.String("noticed", "", "")
			f.String("session", "", "")
		},
		Run: runAdd,
	})
}

const addHelp = `usage: {cmd} add TITLE --why TEXT [--kind K] [--path FILE:LINE]...

Notes a leftover in the inbox: what the person wants for later, a decision, a
question for them, or a find that hits somebody who uses the project.
  --why TEXT         the reason. It is required: without it nobody can tell
                     later whether the item still matters
  --kind K           what it is, such as task, decision, idea, fact, question;
                     {rules} has the list. It can wait until sorting
  --done-when TEXT   for work: how to tell that it is done (repeatable)
  --path FILE:LINE   a file it is about, with or without a line (repeatable). A
                     file that TITLE or --why names is found without this
  --noticed DAY      for what an old conversation mentioned: its day, such as
                     "2026-12-03". --session "ID" says which conversation

Nothing else is needed now. {cmd} sort sends the item home, and says then
what is still missing. TITLE and every TEXT may be - to read it from stdin.

examples:
  {cmd} add "Fix flaky login test" --why "It failed 3 of 20 runs today"
  {cmd} add "Keep times in UTC" --why "Two clocks disagreed" --kind decision
`

func runAdd(c *Context) error {
	l, err := c.Loop()
	if err != nil {
		return err
	}
	if l == nil {
		return loopOff(c)
	}
	return addLeftover(c, l)
}

// addLeftover notes a leftover in the inbox.
func addLeftover(c *Context, l *loop.Loop) error {
	a := c.Args()
	args := loop.NoteArgs{
		Title:    a.Text("title"),
		Why:      c.Text("why"),
		Kind:     c.Str("kind"),
		DoneWhen: strings.Join(writeTexts(c, "done-when"), "\n"),
	}
	if a.More() {
		c.Fail(usagef("unexpected argument %s: add takes one argument, the title", quote(a.take())).
			Hint("a title with spaces goes in quotes; the reason goes in --why"))
	}
	named := writeWords(c, "path")
	at, session := addNoticed(c)
	if err := c.Err(); err != nil {
		return err
	}
	var hints []string
	args.Origin, hints = addOrigin(c, l, args, named, !at.IsZero())
	switch {
	case at.IsZero():
	case l.Rules.Origin == rules.OriginOff:
		// The project keeps no such facts, and whoever names the day wants it kept.
		args.Why = strings.TrimSpace(args.Why)
		if args.Why != "" {
			args.Why += "\nNoticed " + at.Format(time.DateOnly)
			if session != "" {
				args.Why += " in session " + session
			}
		}
	default:
		args.Origin.At, args.Origin.Session = at, session
	}
	e, err := l.Note(c.Context(), args)
	var waits *inbox.WaitingError
	var held *inbox.HeldError
	if errors.As(err, &held) {
		return addHeld(c, args, held)
	}
	if err == nil || errors.As(err, &waits) {
		// The first note is what gives a repository without files of ours its inbox for good.
		// Where that cannot be recorded the note is in all the same, and the next one tries again.
		if cfg, e := c.Config(); e == nil && cfg.Derived {
			_ = cfg.KeepInbox()
		}
	}
	if waits != nil {
		return addWaits(c, args, waits)
	}
	if err != nil {
		return err
	}
	e.Hints = append(e.Hints, hints...)
	before := addBefore(c, l, e.Item)
	if c.JSON {
		return c.PrintJSON(struct {
			loop.Noted
			Before []addOlder `json:"before,omitempty"`
		}{e, before})
	}
	text := "+ " + e.Ref + " noted, unsorted\n"
	switch {
	case e.Waits:
		text = "+ " + e.Ref + " noted as " + flat(home.WithArticle(e.Kind)) + ": it waits for a person\n"
	case e.Kind != "":
		text = "+ " + e.Ref + " noted as " + flat(home.WithArticle(e.Kind)) + ", unsorted\n"
	}
	c.printResult(l, loop.Result{Item: e.Item, Waits: e.Waits}, text+addBeforeText(e.Item, before))
	c.Hints(e.Hints)
	return nil
}

// addOlder is a note from before that may be the same.
type addOlder struct {
	Ref   string `json:"id"`
	Title string `json:"title"`
}

// addBefore looks for older notes about the same file. One that waits for a person's answer is not
// looked at: only their word takes it out. The note is in by now, so nothing that goes wrong is said.
func addBefore(c *Context, l *loop.Loop, it buffer.Item) []addOlder {
	cfg, err := c.Config()
	if err != nil || it.Waits {
		return nil
	}
	if named := fileItem(cfg, it); named.Origin.Files != "" {
		it = named
	} else {
		return nil
	}
	var out []addOlder
	for _, old := range loop.Before(hookFileItems(c.Context(), c, cfg, l.Buffer), it) {
		out = append(out, addOlder{old.Ref, old.Title})
	}
	return out
}

// addBeforeText puts them before whoever noted it.
func addBeforeText(it buffer.Item, before []addOlder) string {
	if len(before) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("  noted before about the same file, in the words of other sessions:\n")
	for _, old := range before {
		b.WriteString("    " + old.Ref + "  " + title(old.Title) + "\n")
	}
	b.WriteString("  If one of them is the same matter, join them, and no detail is lost: " + brand.Cmd("sort", it.Ref, "--same", "OLDER") + "\n")
	return b.String()
}

// addNoticed is the day and the conversation of a leftover that was noticed earlier than now. The
// day is kept as its noon in UTC, so that it is the same day for every reader.
func addNoticed(c *Context) (at time.Time, session string) {
	day := strings.TrimSpace(c.Str("noticed"))
	session = strings.TrimSpace(c.Str("session"))
	if !c.Has("noticed") {
		if c.Has("session") {
			c.Fail(usagef("--session goes with --noticed: the conversation of a leftover that was noticed on an earlier day").
				Hint("leave it out for what comes up now"))
		}
		return at, ""
	}
	at, err := time.Parse(time.DateOnly, day)
	switch {
	case err != nil:
		c.Fail(usagef("--noticed is a day such as %s, got %s", c.Now().Format(time.DateOnly), quote(day)))
	case at.After(c.Now().Add(24 * time.Hour)):
		c.Fail(usagef("--noticed is a day in the past, got %s", day))
	case strings.ContainsAny(session, "\r\n"):
		c.Fail(usagef("--session is one id, on one line"))
	}
	return at.Add(12 * time.Hour), session
}

// addOrigin finds out where the leftover is being noticed, as far as the rules want that kept. Of
// one that was noticed earlier it finds only the files: the branch and the words of now are not
// where it comes from.
// Nothing that goes wrong with it keeps the note from being taken: at most a hint says so.
func addOrigin(c *Context, l *loop.Loop, args loop.NoteArgs, named []string, earlier bool) (buffer.Origin, []string) {
	if l.Rules.Origin == rules.OriginOff {
		if len(named) > 0 {
			return buffer.Origin{}, []string{`write origin = "facts" under [buffer] in ` + brand.RulesFile() + " to have files kept: until then --path is left out, and so it was here"}
		}
		return buffer.Origin{}, nil
	}
	m := origin.Moment{Now: c.Now(), Root: l.Rules.Root, Dir: c.Dir, Named: named, Text: args.Title + "\n" + args.Why}
	// Words of a chat stay off a server until somebody says otherwise. Where it is not known
	// which inbox this is, they stay out too.
	cfg, err := c.Config()
	if l.Rules.Origin == rules.OriginLines && err == nil && (cfg.Server == "" || l.Rules.LinesOut) {
		m.Lines = true
		if !earlier {
			m.Record = record.Find(c.Env, l.Who.Session, c.Now())
		}
	}
	o, unknown := origin.Read(m)
	if earlier {
		o.Branch, o.Commit = "", ""
	}
	var hints []string
	if len(unknown) > 0 {
		for i, name := range unknown {
			unknown[i] = quote(name)
		}
		hints = append(hints, "name a file by its path in the repository: there is no "+cut(strings.Join(unknown, ", "), 200)+" here, and the item is noted without it")
	}
	return o, hints
}

// addWaits reports a note that could not reach the server and is kept on this machine. The
// command has done what it can, so it does not fail: a session that notes something and
// goes on has lost nothing.
func addWaits(c *Context, args loop.NoteArgs, waits *inbox.WaitingError) error {
	why := readPlain(api.AsError(waits.Cause).Message)
	if c.JSON {
		return c.PrintJSON(struct {
			Waiting bool   `json:"waiting_here"`
			Title   string `json:"title"`
			Reason  string `json:"reason"`
		}{true, strings.TrimSpace(args.Title), why})
	}
	c.Printf("+ noted on this machine only: %s\n", why)
	c.Printf("  the next %s command here that reaches the server sends it, and it gets its id then\n", brand.Name)
	c.Printf("  if this machine is thrown away before that, as a cloud session's is, the note goes with it\n")
	return nil
}

// addHeld reports a note of a repository that nobody has let into its inbox yet. As with a
// server that is away, nothing is lost, so the command does not fail.
func addHeld(c *Context, args loop.NoteArgs, held *inbox.HeldError) error {
	e := api.AsError(held.Cause)
	why := readPlain(e.Message)
	if c.JSON {
		return c.PrintJSON(struct {
			Waiting bool   `json:"waiting_here"`
			Title   string `json:"title"`
			Reason  string `json:"reason"`
			LetIn   string `json:"let_in"`
			Held    int    `json:"held"`
		}{true, strings.TrimSpace(args.Title), why, project.LetInCommand(), held.Held})
	}
	c.Printf("+ noted on this machine only: %s\n", why)
	c.Hints(e.Hints)
	c.Printf("  %s for that yes and %s in with it, in order\n", plural(held.Held, "note waits", "notes wait"), one(held.Held, "goes", "go"))
	return nil
}

func one(n int, single, several string) string {
	if n == 1 {
		return single
	}
	return several
}
