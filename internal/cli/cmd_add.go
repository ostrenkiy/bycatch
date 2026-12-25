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
		Name:     "add",
		Summary:  "note a leftover and why; with the task tracker, file a task",
		Help:     addHelp,
		LoopHelp: addLoopHelp,
		Flags: func(f *pflag.FlagSet) {
			f.String("why", "", "")
			f.StringArray("done-when", nil, "")
			f.Int("priority", 2, "")
			f.String("parent", "", "")
			f.StringArray("blocks", nil, "")
			f.StringArray("blocked-by", nil, "")
			f.StringArray("label", nil, "")
			f.StringArray("path", nil, "")
			f.StringArray("keyword", nil, "")
			f.String("for", "", "")
			f.String("while", "", "")
			f.Bool("new", false, "")
			f.String("dup-of", "", "")
			f.StringArray("related", nil, "")
			f.String("kind", "", "")
			f.String("noticed", "", "")
			f.String("session", "", "")
		},
		Run: runAdd,
	})
}

const addHelp = `usage: {cmd} add TITLE [--why TEXT] [--done-when TEXT]... [flags]

Files a task as a brief for a session with no memory: what, why, and how to
tell that it is done. A task with no --done-when is filed but not handed out.
  --why TEXT         the reason and the context
  --done-when TEXT   one checkable criterion; repeat the flag for more
  --priority N       0 (most urgent) to 3; default 2
  --parent T         the goal this is a part of
  --blocks T         T waits for this task      (repeatable)
  --blocked-by T     this task waits for T      (repeatable)
  --label L  --path P  --keyword K   routing tag, file or area touched, search
                     synonym (each repeatable)
  --for PERSON       the person on whose behalf it is filed
  --while T          the task it came up during (default: the one you hold)
A likely duplicate is listed instead of created (exit 4). Then rerun with:
  --dup-of T         fold this report into T as a note
  --related T        file it, linked to T (repeatable)
  --new              file it anyway

Where the repository has {rules}, add notes a leftover instead and
{cmd} sort sends it home. Flags: --why --path --kind --noticed --session
TITLE and every TEXT may be - to read it from stdin.
example: {cmd} add "Fix flaky login test" --done-when "50 runs pass"
`

const addLoopHelp = `usage: {cmd} add TITLE --why TEXT [--kind K] [--path FILE:LINE]...

Notes a leftover in the inbox: something worth keeping that has no home yet,
such as a follow-up, a decision, a correction, an idea or a question.
  --why TEXT         the reason. It is required: without it nobody can tell
                     later whether the item still matters
  --kind K           what it is, such as task, decision, idea, fact, question;
                     {rules} has the list. It can wait until sorting
  --done-when TEXT   for work: how to tell that it is done (repeatable)
  --path FILE:LINE   a file it is about, with or without a line (repeatable). A
                     file that TITLE or --why names is found without this
  --noticed DAY      for what an old conversation mentioned: its day, such as
                     2026-12-03. --session ID says which conversation

Nothing else is needed now. {cmd} sort sends the item home, and says then
what is still missing. TITLE and every TEXT may be - to read it from stdin.

examples:
  {cmd} add "Fix flaky login test" --why "It failed 3 of 20 runs today"
  {cmd} add "Keep times in UTC" --why "Two clocks disagreed" --kind decision

In a project that uses the task tracker, add files a task and takes more flags;
there this help describes them.
`

func runAdd(c *Context) error {
	// In a repository on the loop the title and its reason go to the buffer of
	// leftovers on this machine, and no client is asked: the branch is here, before
	// anything of the tracker is read.
	l, err := c.Loop()
	if err != nil {
		return err
	}
	if l != nil {
		return addLeftover(c, l)
	}
	if c.Has("kind") {
		c.Fail(usagef("--kind says what a leftover is, and this repository is not on the loop: it has no %s", brand.RulesFile()).
			Hint("leave --kind out to file a task; `%s` switches the repository to the loop", brand.Cmd("init", "--loop")))
	}

	for _, name := range []string{"noticed", "session"} {
		if c.Has(name) {
			c.Fail(usagef("--%s says where a leftover was noticed, and this repository is not on the loop: it has no %s", name, brand.RulesFile()).
				Hint("write it in --why"))
			break
		}
	}

	a := c.Args()
	args := api.AddArgs{
		Title:     a.Text("title"),
		Why:       c.Text("why"),
		DoneWhen:  writeTexts(c, "done-when"),
		Parent:    c.ID("parent", api.PrefixTask),
		Blocks:    writeIDs(c, "blocks", api.PrefixTask),
		BlockedBy: writeIDs(c, "blocked-by", api.PrefixTask),
		Related:   writeIDs(c, "related", api.PrefixTask),
		Labels:    writeWords(c, "label"),
		Paths:     writeWords(c, "path"),
		Keywords:  writeWords(c, "keyword"),
		For:       writePerson(c, "for"),
		While:     c.ID("while", api.PrefixTask),
		New:       c.Bool("new"),
		DupOf:     c.ID("dup-of", api.PrefixTask),
	}
	if c.Has("priority") {
		p := writePriority(c)
		args.Priority = &p
	}
	if a.More() {
		// Either a title that was not quoted or, as with a commit message, a body after
		// the title: the hint has to cover both.
		c.Fail(usagef("unexpected argument %s: add takes one argument, the title", quote(a.take())).
			Hint("a title with spaces goes in quotes; the reason goes in --why, each criterion in --done-when"))
	}
	if args.New && args.DupOf != "" {
		c.Fail(usagef("--new files the task and --dup-of %s folds it into another: they do not go together", args.DupOf).
			Hint("keep --dup-of %s if it is the same work, --new if it is not", args.DupOf))
	}

	var res api.AddResult
	// A candidates error (exit 4) goes back as it is: the framework prints the matches.
	if err := c.Call(api.OpAdd, args, &res); err != nil {
		return err
	}
	if res.Created == nil && res.Noted == nil {
		return writeEmptyResult(api.OpAdd)
	}
	if c.JSON {
		return c.PrintJSON(res)
	}

	if res.Noted != nil {
		c.Printf("+ note added to %s\n", writeName(res.Noted.Task))
	} else {
		c.Printf("+ %s created%s\n", res.Created.ID, addState(*res.Created))
	}
	for _, s := range res.Similar {
		// --new overrode these matches; grooming keeps the pair in view.
		writeFact(c, "similar", "%s %s %s; %s lists the pair until it is merged or linked", s.ID, s.Status, title(s.Title), brand.Cmd("groom"))
	}
	if res.Split != "" {
		// A task with live children can be neither closed nor handed out (rule 5), so
		// the claim on it went back; the work goes on in a child.
		writeFact(c, "split", "%s has a child now, so your claim on it was given back; claim a child to carry on", res.Split)
	}
	writeCheckFailed(c, res.CheckFailed)
	writeRaised(c, res.Raised)
	for _, part := range res.NotApplied {
		writeFact(c, "not applied", "%s", part)
	}
	c.Hints(res.Hints)
	return nil
}

// addState says in which state a new task starts: ", ready" when it can be handed out.
func addState(t api.TaskSummary) string {
	if t.State == "" {
		return ""
	}
	return ", " + t.State
}

// addTrackerFlags are the flags of add that describe a task of the tracker. A leftover
// has none of that yet: what it needs beyond its title and reason is said when it is
// sorted.
var addTrackerFlags = []string{"priority", "parent", "blocks", "blocked-by", "label", "keyword", "for", "while", "new", "dup-of", "related"}

// addLeftover is add in a repository on the loop: it notes a leftover in the buffer.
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
	for _, name := range addTrackerFlags {
		if c.Has(name) {
			c.Fail(usagef("--%s describes a task of the tracker, and this repository is on the loop (%s): add notes a leftover here", name, brand.RulesFile()).
				Hint("note it with its title and --why; what else it needs is said when it is sorted, with %s", brand.Cmd("sort")))
			break
		}
	}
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
	m := origin.Moment{Root: l.Rules.Root, Dir: c.Dir, Named: named, Text: args.Title + "\n" + args.Why}
	if l.Rules.Origin == rules.OriginLines {
		m.Lines = true
		if !earlier {
			m.Record = record.Find(c.Env, l.Who.Session)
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
