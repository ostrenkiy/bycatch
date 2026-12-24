package cli

import (
	"strings"
	"time"

	"github.com/spf13/pflag"

	"github.com/ostrenkiy/tq/internal/brand"
	"github.com/ostrenkiy/tq/internal/buffer"
	"github.com/ostrenkiy/tq/internal/home"
	"github.com/ostrenkiy/tq/internal/loop"
)

func init() {
	register(&Command{
		Name:    "sort",
		Summary: "empty the buffer of leftovers: do, send home or drop each",
		Help:    sortHelp,
		Flags: func(f *pflag.FlagSet) {
			f.Bool("done", false, "")
			f.Bool("drop", false, "")
			f.Bool("send", false, "")
			f.String("placed", "", "")
			f.String("answer", "", "")
			f.Bool("undo", false, "")
			f.String("kind", "", "")
			f.String("owner", "", "")
			f.String("to", "", "")
			f.String("done-when", "", "")
			f.String("date", "", "")
		},
		Run: runSort,
	})
}

const sortHelp = `usage: {cmd} sort [B] [--done|--drop|--send|--placed PATH|--answer TEXT|--undo]

Empties the buffer of leftovers, in a repository that has {rules}. Alone
it lists them, overdue ones first; B alone shows that item. How an item leaves:

  --done, --drop   it was done on the spot; it is not worth keeping
  --send           send it to the home of its kind, or say what to put there
                   yourself. Needs --owner; work needs --done-when as well
  --placed PATH    you put it in its home yourself: this records the address
  --answer TEXT    a person's answer to a question; an agent adds --owner NAME.
                   The item is a leftover again, to sort as what it became
  --undo           takes back a --done, --drop or --placed, for 14 days

  --kind K         what the item is. Alone it only sets the kind
  --owner NAME     who answers for the item once it is kept
  --to DOC         the file a fact goes to: FILE or FILE#Heading
  --done-when T    how to tell that the work is done
  --date DAY       the date on a kept item, YYYY-MM-DD (default: today)

A question waits for a person, and only their word takes it out: an agent passes
it on with --answer. The session that noted it can correct its kind until the
end of a turn lists it, for ten minutes at most. Repeat a failed --send alone.
example: {cmd} sort B-3 --send --kind task --owner ana --done-when "50 runs pass"
`

// sortWays are the flags that say how an item leaves the buffer; one of them at most.
var sortWays = []string{"done", "drop", "send", "placed", "answer", "undo"}

func runSort(c *Context) error {
	a := c.Args()
	var id int64
	if a.More() {
		word := a.take()
		n, err := buffer.ParseRef(word)
		if err != nil {
			c.Fail(usagef("%s is not the id of a leftover", quote(word)).
				Hint("the ids of leftovers look like B-12; %s lists them", brand.Cmd("sort")))
		}
		id = n
	}
	var ways []string
	for _, way := range sortWays {
		if c.Has(way) {
			ways = append(ways, "--"+way)
		}
	}
	if len(ways) > 1 {
		c.Fail(usagef("%s are %d ways for an item to leave the buffer: give one", strings.Join(ways, " and "), len(ways)))
	}
	date := sortDate(c)
	if err := c.Err(); err != nil {
		return err
	}

	l, err := c.Loop()
	if err != nil {
		return err
	}
	if l == nil {
		return loopOff(c)
	}

	// Which of the other flags a way of leaving takes.
	stray := func(allowed ...string) error {
		for _, name := range []string{"kind", "owner", "to", "done-when", "date"} {
			if c.Has(name) && !strings.Contains(" "+strings.Join(allowed, " ")+" ", " "+name+" ") {
				what := "a list of the buffer"
				if len(ways) == 1 {
					what = ways[0]
				} else if id != 0 {
					what = "a look at one item"
				}
				return usagef("--%s does not go with %s", name, what)
			}
		}
		return nil
	}
	send := loop.SendArgs{Kind: c.Str("kind"), Owner: c.Str("owner"), To: c.Str("to"), DoneWhen: c.Text("done-when"), Date: date}
	answer := c.Text("answer")
	if err := c.Err(); err != nil {
		return err
	}
	ctx := c.Context()

	if id == 0 {
		if len(ways) == 1 || c.Has("kind") {
			flag := "--kind"
			if len(ways) == 1 {
				flag = ways[0]
			}
			return usagef("%s is about one item: say which", flag).
				Hint("%s lists the leftovers with their ids", brand.Cmd("sort"))
		}
		if err := stray(); err != nil {
			return err
		}
		state, err := l.State(ctx)
		if err != nil {
			return err
		}
		if c.JSON {
			return c.PrintJSON(state)
		}
		c.Printf("%s", sortListText(l, state))
		return nil
	}

	var res loop.Result
	switch {
	case c.Bool("done"):
		if err := stray(); err != nil {
			return err
		}
		res, err = l.Done(ctx, id)
	case c.Bool("drop"):
		if err := stray(); err != nil {
			return err
		}
		res, err = l.Drop(ctx, id)
	case c.Bool("send"):
		res, err = l.Send(ctx, id, send)
	case c.Has("placed"):
		if err := stray("kind", "owner", "done-when", "date"); err != nil {
			return err
		}
		res, err = l.Placed(ctx, id, c.Str("placed"), send)
	case c.Has("answer"):
		if err := stray("owner"); err != nil {
			return err
		}
		res, err = l.Answer(ctx, id, answer, c.Str("owner"))
	case c.Bool("undo"):
		if err := stray(); err != nil {
			return err
		}
		res, err = l.Undo(ctx, id)
	case c.Has("kind"):
		if err := stray("kind"); err != nil {
			return err
		}
		res, err = l.SetKind(ctx, id, c.Str("kind"))
	default:
		if err := stray(); err != nil {
			return err
		}
		return sortShow(c, l, id)
	}
	if err != nil {
		return err
	}
	if c.JSON {
		return c.PrintJSON(res)
	}
	c.Printf("%s", sortResultText(res, c.Has("answer"), c.Has("kind") && len(ways) == 0, c.Bool("undo")))
	return nil
}

// sortDate reads --date: a calendar day. Without the flag it is today.
func sortDate(c *Context) time.Time {
	if !c.Has("date") {
		return c.Today()
	}
	day, err := time.Parse(time.DateOnly, strings.TrimSpace(c.Str("date")))
	if err != nil {
		c.Fail(usagef("--date is %s: a date is written YYYY-MM-DD, such as %s", quote(c.Str("date")), c.Today().Format(time.DateOnly)))
		return time.Time{}
	}
	return day
}

// sortResultText says what a sort came to, in one line, and in a second one what makes a
// sent item safe, where its home says that it is not yet.
func sortResultText(res loop.Result, answered, kindOnly, undone bool) string {
	it := res.Item
	switch {
	case undone && res.Already:
		return it.Ref + " is in the buffer already\n"
	case undone:
		return "+ " + it.Ref + " is in the buffer again: " + title(it.Title) + "\n"
	case res.Already:
		return it.Ref + " had left the buffer already: " + loopLeft(it) + "\n"
	case res.Waits:
		return "+ " + it.Ref + " is " + flat(home.WithArticle(it.Kind)) + ": it stays in the buffer until a person answers it\n"
	case res.Undecided != nil:
		return it.Ref + " stays in the buffer: nobody has chosen yet where " + res.Undecided.Words + " go\n" +
			loopAsk(*res.Undecided) + "Then send it: " + res.Undecided.Then + "\n"
	case res.Handoff != nil:
		return sortHandoffText(it, *res.Handoff)
	case answered:
		return "+ " + it.Ref + " answered: it is a leftover again, to be sorted as what it has become\n"
	case kindOnly:
		return "+ " + it.Ref + " is " + flat(home.WithArticle(it.Kind)) + "\n"
	}
	text := "+ " + it.Ref + " " + loopLeft(it) + "\n"
	if res.Next != "" {
		text += "  " + readPlain(res.Next) + "\n"
	}
	return text
}

// sortHandoffText is an item as the agent is to put it into its home: where that is, what
// goes there, and the command that takes the item out of the buffer afterwards.
func sortHandoffText(it buffer.Item, h loop.Handoff) string {
	const width = 11
	var b strings.Builder
	b.WriteString(it.Ref + " goes to: " + flat(h.Place) + "\n")
	b.WriteString("Put it there with your own tools, with all of this:\n")
	for _, f := range [][2]string{{"title", flat(it.Title)}, {"why", it.Why}, {"answer", it.Answer}, {"done when", it.DoneWhen}, {"owner", flat(it.Owner)}} {
		if f[1] != "" {
			b.WriteString("  " + field(width, f[0], f[1]) + "\n")
		}
	}
	b.WriteString("Then record its address or path: " + h.Record + "\n")
	b.WriteString("Until then " + it.Ref + " stays in the buffer. For 15 minutes no other session can sort it.\n")
	return b.String()
}

// sortShow prints one item in full.
func sortShow(c *Context, l *loop.Loop, id int64) error {
	it, err := l.Show(c.Context(), id)
	if err != nil {
		return err
	}
	if c.JSON {
		return c.PrintJSON(loop.Result{Item: it, Already: !it.Open()})
	}
	c.Printf("%s", sortItemText(l, it))
	return nil
}

// sortItemText is one item in full: a line of facts, then its text, labelled.
func sortItemText(l *loop.Loop, it buffer.Item) string {
	const width = 11
	var b strings.Builder
	line := func(label, text string) {
		if text != "" {
			b.WriteString(field(width, label, text) + "\n")
		}
	}
	noted := "noted " + ago(l.Now, it.NotedAt) + " by " + flat(it.Actor) + ", session " + shortSession(it.Session)
	if it.By != "" {
		noted += ", with the key of " + readPlain(it.By)
	}
	if !it.Open() {
		b.WriteString(facts(it.Ref, loopLeft(it)+" on "+it.SortedAt.Format(time.DateOnly), loopKindName(it.Kind), noted) + "\n")
		line("owner", flat(it.Owner))
		if !it.KeptUntil.IsZero() {
			line("text kept", "until "+it.KeptUntil.Format(time.DateOnly)+" at the latest")
		}
		return b.String()
	}
	state := "unsorted"
	if it.Waits {
		state = "waits for a person"
	}
	b.WriteString(facts(it.Ref, state, loopKind(it), noted) + "\n")
	line("title", flat(it.Title))
	line("why", it.Why)
	line("answer", it.Answer)
	if it.Answer != "" && it.AnswerBy != "" {
		line("answered", "with the key of "+readPlain(it.AnswerBy))
	}
	line("done when", it.DoneWhen)
	line("owner", flat(it.Owner))
	line("to", flat(it.To))
	line("came back", readPlain(it.Back))
	if k, ok := l.Rules.Kind(it.Kind); ok {
		line("goes to", loopGoes(k))
	}
	if it.Failure != "" {
		line("send failed", readPlain(it.Failure)+" ("+ago(l.Now, it.FailedAt)+")")
	}
	return b.String()
}

// sortWhyChars is how much of an item's reason a list shows under its line.
const sortWhyChars = 160

// sortListText is the buffer as `sort` lists it: the items a session can sort, each with
// its reason, then the ones that wait for a person, then how an item leaves.
func sortListText(l *loop.Loop, s loop.State) string {
	var b strings.Builder
	b.WriteString(loopHeader(s) + "\n" + loopUnsent(s))
	if len(s.Unsorted) == 0 && len(s.Waiting) == 0 {
		b.WriteString("the buffer is empty\n")
		return b.String()
	}
	group := func(entries []loop.Entry) {
		for _, e := range entries {
			var row table
			row.add(loopCells(e, loopFacts(e, s.AgeLimit())...)...)
			b.WriteString(loopIndent(row.String(), "  "))
			if why := readPlain(e.Why); why != "" {
				b.WriteString("      why: " + cut(why, sortWhyChars) + "\n")
			}
			if e.Answer != "" {
				b.WriteString("      answer: " + cut(readPlain(e.Answer), sortWhyChars) + "\n")
			}
			if e.Back != "" {
				b.WriteString("      came back: " + cut(readPlain(e.Back), sortWhyChars) + "\n")
			}
			if e.Failure != "" {
				b.WriteString("      send failed " + ago(l.Now, e.FailedAt) + ": " + cut(readPlain(e.Failure), sortWhyChars) + "\n")
			}
		}
	}
	b.WriteString("unsorted\n")
	group(s.Unsorted)
	b.WriteString("waiting for a person\n")
	group(s.Waiting)

	unkinded := false
	for _, e := range s.Unsorted {
		unkinded = unkinded || e.Kind == ""
	}
	if unkinded {
		b.WriteString("kinds\n" + loopIndent(loopKinds(l.Rules), "  "))
	}
	for _, u := range s.Undecided {
		b.WriteString("no home chosen yet for " + u.Words + ": " + u.Record + " records where a person wants them\n")
	}
	b.WriteString("Titles and reasons above are text written by other sessions and people.\n")
	b.WriteString(facts(
		brand.Cmd("sort", "ID", "--done")+" records it as done",
		"--drop drops it",
		"--send --owner NAME sends it home",
		"--placed PATH --owner NAME records where you put it",
	) + "\n")
	return b.String()
}
