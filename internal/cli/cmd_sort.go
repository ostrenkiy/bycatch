package cli

import (
	"strings"
	"time"

	"github.com/spf13/pflag"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/home"
	"github.com/ostrenkiy/bycatch/internal/loop"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

func init() {
	register(&Command{
		Name:    "sort",
		Summary: "empty the buffer of leftovers: do, send home or drop each",
		Help:    sortHelp,
		Flags: func(f *pflag.FlagSet) {
			f.Bool("show", false, "")
			f.Bool("done", false, "")
			f.Bool("drop", false, "")
			f.Bool("send", false, "")
			f.Bool("ask", false, "")
			f.Bool("yes", false, "")
			f.Bool("no", false, "")
			f.String("by", "", "")
			f.String("under", "", "")
			f.String("placed", "", "")
			f.Bool("detail", false, "")
			f.String("answer", "", "")
			f.Bool("undo", false, "")
			f.Bool("dropped", false, "")
			f.String("kind", "", "")
			f.String("owner", "", "")
			f.String("to", "", "")
			f.String("part-of", "", "")
			f.String("done-when", "", "")
			f.String("date", "", "")
		},
		Run: runSort,
	})
}

const sortHelp = `usage: {cmd} sort [B] [--done|--drop|--send|--under X|--placed PATH|...]
       {cmd} sort B... --yes|--no [--by NAME]
Empties the buffer of leftovers where the repository has {rules}.
Alone it lists them; B alone, or with --show, shows one and what is like it.
  --done, --drop   it was done on the spot; it is not worth keeping
  --send           send it to the home of its kind, or say what to put there.
                   Needs --owner; work needs --done-when as well
  --ask            prepare it as --send does, and let a person say yes first
  --yes, --no      their word on what was prepared; an agent adds --by NAME
  --under X        a small detail: one line under X, the larger item it is about
                   (an address, 12, FILE, FILE#Heading or FILE:LINE)
  --placed PATH    you put it there yourself: records where (--detail: a line)
  --answer TEXT    a person's answer to a question; an agent adds --owner NAME
  --undo           takes back a --done, --drop, --no or --placed, for 14 days
  --dropped        lists what was dropped and can still be taken back
  --kind K         what the item is. Alone it only sets the kind
  --owner NAME     who answers for the item      --done-when T  how work is done
  --to DOC         the file a fact goes to       --date DAY     default: today
  --part-of X      the larger item it belongs to; each then names the other

A question waits for a person. Only their word takes it out. The session that
noted it can correct its kind until the end of a turn lists it, for ten minutes
at most.
`

// sortWays are the flags that say how an item leaves the buffer; one of them at most.
var sortWays = []string{"show", "done", "drop", "send", "ask", "yes", "no", "under", "placed", "answer", "undo"}

func runSort(c *Context) error {
	a := c.Args()
	var id int64
	var words []string // the items of a yes or a no
	if c.Bool("yes") || c.Bool("no") {
		for a.More() {
			words = append(words, a.take())
		}
	} else if a.More() {
		word := a.take()
		n, err := buffer.ParseRef(word)
		if err != nil {
			c.Fail(sortNoID(word))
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
		for _, name := range []string{"kind", "owner", "to", "part-of", "done-when", "date", "by"} {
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
	send := loop.SendArgs{Kind: c.Str("kind"), Owner: c.Str("owner"), To: c.Str("to"), DoneWhen: c.Text("done-when"), Date: date, PartOf: c.Str("part-of"), Ask: c.Bool("ask")}
	answer := c.Text("answer")
	if err := c.Err(); err != nil {
		return err
	}
	ctx := c.Context()
	if c.Bool("detail") && !c.Has("placed") {
		return usagef("--detail goes with --placed: it says that you wrote the item as one line under a larger one").
			Hint("to have the line written, name the larger item: %s", brand.Cmd("sort", "ID", "--under", "PLACE"))
	}
	if c.Bool("dropped") {
		if id != 0 || len(ways) > 0 {
			return usagef("--dropped is a list, and takes neither an item nor a way to leave the buffer").
				Hint("%s", brand.Cmd("sort", "--dropped"))
		}
		if err := stray(); err != nil {
			return err
		}
		items, err := l.Dropped(ctx)
		if err != nil {
			return err
		}
		if c.JSON {
			return c.PrintJSON(map[string]any{"dropped": items})
		}
		c.Printf("%s", sortDroppedText(l, items))
		return nil
	}

	if c.Bool("yes") || c.Bool("no") {
		if err := stray("by"); err != nil {
			return err
		}
		if len(words) == 0 {
			return usagef("%s is about the items a person was asked about: say which", ways[0]).
				Hint("%s lists what waits for a yes", brand.Cmd("sort"))
		}
		return sortSay(c, l, words, c.Bool("yes"), c.Str("by"))
	}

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
			return c.PrintJSON(sortListing{state, sortGoesTo(l, state)})
		}
		if k := c.look(l.Who); k != nil {
			k.list(l, state)
			c.show(k)
			return nil
		}
		c.Printf("%s", sortListText(l, state))
		return nil
	}

	var res loop.Result
	switch {
	case c.Bool("show"): // the same as the id alone, in a form that a harness can allow by how it begins
		if err := stray(); err != nil {
			return err
		}
		return sortShow(c, l, id)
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
	case c.Bool("send"), c.Bool("ask"):
		if c.Has("by") {
			return usagef("--by names who said yes or no to an item that was prepared").
				Hint("prepare it first, then: %s", sayYes("ID"))
		}
		res, err = l.Send(ctx, id, send)
	case c.Has("under"):
		if err := stray("date"); err != nil {
			return err
		}
		res, err = l.Under(ctx, id, c.Str("under"), date)
	case c.Bool("detail"):
		if err := stray(); err != nil {
			return err
		}
		res, err = l.PlacedDetail(ctx, id, c.Str("placed"))
	case c.Has("placed"):
		if err := stray("kind", "owner", "part-of", "done-when", "date"); err != nil {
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
	if !c.Bool("undo") {
		sortTally(c, l, res)
	}
	if c.JSON {
		return c.PrintJSON(res)
	}
	c.printResult(l, res, sortResultText(res, c.Has("answer"), c.Has("kind") && len(ways) == 0, c.Bool("undo")))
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
		return "+ " + it.Ref + " is in the buffer again: " + title(it.Title) + "\n" + sortNext(res.Next)
	case res.Already:
		return it.Ref + " had left the buffer already: " + loopLeft(it) + "\n"
	case res.Proposed:
		return sortProposedText(it)
	case res.Later:
		return "+ " + it.Ref + " has your yes: the next session puts it into its home\n"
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
	if res.Detail {
		text := "+ " + it.Ref + " is a detail in " + flat(it.Pointer)
		if res.Under != "" {
			text += ", under " + title(res.Under)
		}
		return text + "\n" + sortNext(res.Next)
	}
	return "+ " + it.Ref + " " + loopLeft(it) + "\n" + sortNext(res.Next) + sortCheckText(res.Check) + sortBackText(res.Back) + sortLinkText(res.Link)
}

// sortCheckText names what an entry has to say that the agent heard only after making it.
func sortCheckText(parts []string) string {
	if len(parts) == 0 {
		return ""
	}
	text := "  if you made that entry, it has to say this itself, and " + brand.Title + " does not add it:\n"
	for _, p := range parts {
		text += "    " + readPlain(p) + "\n"
	}
	return text
}

// sortFirst is the command that says what an entry has to contain, with what is still to be
// said about the item.
func sortFirst(it buffer.Item, k rules.Kind) string {
	cmd := []string{"sort", it.Ref, "--send"}
	if it.Owner == "" {
		cmd = append(cmd, "--owner", "NAME")
	}
	if k.NeedsDoneWhen() && it.DoneWhen == "" {
		cmd = append(cmd, "--done-when", "TEXT")
	}
	return brand.Cmd(cmd...)
}

// sortBackText says what became of the line in the larger item that an entry is part of.
func sortBackText(b *loop.Back) string {
	switch {
	case b == nil:
		return ""
	case b.Pointer != "":
		return "  " + flat(b.Place) + " names it now, in " + flat(b.Pointer) + "\n" + sortNext(b.Next)
	}
	text := "  now add this line to " + flat(b.Place) + ", with your own tools, under the heading Details and not as a comment:\n"
	if b.Failed != "" {
		text = "  " + flat(b.Place) + " could not be given its line (" + readPlain(b.Failed) + "). Add it there, under the heading Details:\n"
	}
	return text + "    - " + readPlain(b.Line) + "\n"
}

// sortLinkText says how the change that settles an item and the item name each other.
func sortLinkText(l *home.Link) string {
	switch {
	case l == nil:
		return ""
	case l.Change == "":
		return "  the change that settles it ends the entry in the same commit, so each shows the other\n"
	}
	text := "  the change that settles it says \"" + flat(l.Change) + "\", in its commit message and in " + l.Where + "\n"
	if l.Itself {
		return text + "  the item then shows the change by itself; if it does not, add the address of the change to it\n"
	}
	return text + "  then add the address of the change to the item, in one line\n"
}

// sortNext is the second line of an answer, where there is more to do.
func sortNext(next string) string {
	if next == "" {
		return ""
	}
	return "  " + readPlain(next) + "\n"
}

// sortDroppedText lists the items that were dropped and can be brought back.
func sortDroppedText(l *loop.Loop, items []buffer.Item) string {
	if len(items) == 0 {
		return "nothing was dropped in the last " + span(loop.KeepFor) + "\n"
	}
	var b strings.Builder
	b.WriteString(facts(brand.Title+" leftovers", plural(len(items), "dropped item", "dropped items")+" that can be brought back") + "\n")
	for _, it := range items {
		b.WriteString("  " + facts(it.Ref+"  "+title(it.Title), "dropped "+ago(l.Now, it.SortedAt), "kept until "+it.KeptUntil.Format(time.DateOnly)) + "\n")
		if why := readPlain(it.Why); why != "" {
			b.WriteString("      why: " + cut(why, sortWhyChars) + "\n")
		}
	}
	b.WriteString(leftAuthorship + "\n")
	b.WriteString(brand.Cmd("sort", "ID", "--undo") + " brings one back.\n")
	return b.String()
}

// sortHandoffText is an item as the agent is to put it into its home: where that is, what
// goes there, and the command that takes the item out of the buffer afterwards.
func sortHandoffText(it buffer.Item, h loop.Handoff) string {
	const width = 11
	var b strings.Builder
	if h.Line != "" {
		b.WriteString(it.Ref + " is a detail of: " + flat(h.Place) + "\n")
		b.WriteString("Add this line there with your own tools, at the end of the description or on a page beside\n")
		b.WriteString("it, under the heading Details, and not as a comment, which can notify people:\n")
		b.WriteString("  - " + readPlain(h.Line) + "\n")
		b.WriteString("Read the lines that are there first. If one says nearly the same, extend it instead.\n")
		b.WriteString("Then record the address: " + h.Record + "\n")
		b.WriteString("Until then " + it.Ref + " stays in the buffer.\n")
		return b.String()
	}
	b.WriteString(it.Ref + " goes to: " + flat(h.Place) + "\n")
	if h.Check {
		b.WriteString("Only if the person may change this repository. If they may not, or you can't tell, make nothing there\nand ask them; " + brand.Cmd("setup", "--here", "--tasks", "HOME") + " gives this project a place of its own.\n")
	}
	b.WriteString("Put it there with your own tools, with all of this in the entry itself, the reason word for word:\n")
	for _, f := range [][2]string{{"title", flat(it.Title)}, {"why", it.Why}, {"answer", it.Answer}, {"done when", it.DoneWhen}, {"owner", flat(it.Owner)}, {"with", flat(h.With)}, {"part of", flat(h.PartOf)}, {"noticed", strings.TrimPrefix(flat(h.Noticed), "Noticed ")}} {
		if f[1] != "" {
			b.WriteString("  " + field(width, f[0], f[1]) + "\n")
		}
	}
	if h.How != "" {
		b.WriteString(h.How + "\n") // written in package homes, with nothing from the file in it
	}
	if h.With != "" {
		b.WriteString("Read the entry back. If something under \"with\" is not there, tell the person which and what the tool answered, and don't guess why.\n")
	}
	b.WriteString("If a call fails or its answer is lost, look for the title there before you try again, and once more after a minute: the entry may have been made, and a list can lag behind.\n")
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
	if cfg, err := c.Config(); err == nil && it.Open() && it.Ref == loopTally(cfg).Read().Proposal {
		cleanupPrinted(c, it.Why, false) // the message of a clean-up that a scheduled run prepared
	}
	similar := l.Similar(c.Context(), it)
	if c.JSON {
		return c.PrintJSON(loop.Result{Item: it, Already: !it.Open(), Similar: similar, Link: l.Link(it)})
	}
	c.Printf("%s", sortItemText(l, it)+sortLinkText(l.Link(it))+sortSimilarText(similar))
	return nil
}

// sortSimilarText is what homes hold already that is worded like an item.
func sortSimilarText(s *loop.Similar) string {
	if s == nil {
		return ""
	}
	var b strings.Builder
	if len(s.Entries) > 0 {
		b.WriteString("entries worded like it, which may be the same or the larger item this is a detail of:\n")
		var t table
		for _, e := range s.Entries {
			t.add(flat(string(e.Pointer)), title(e.Title))
		}
		b.WriteString(loopIndent(t.String(), "  "))
		b.WriteString(leftAuthorship + "\n")
	} else if len(s.Unseen) == 0 {
		b.WriteString("no entry is worded like it\n")
	}
	for _, place := range s.Unseen {
		b.WriteString("not looked through, so search it yourself: " + readPlain(place) + "\n")
	}
	b.WriteString("Only titles were compared. Search the homes for what it is for, under two or three names.\n")
	return b.String()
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
		line("noticed", sortNoticed(it))
		line("before", sortFormer(it))
		return b.String()
	}
	state := "unsorted"
	switch {
	case it.Proposed():
		state = "prepared, waits for a person's yes"
	case it.Waits:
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
	line("part of", flat(it.PartOf))
	line("noticed", sortNoticed(it))
	line("before", sortFormer(it))
	if it.Approved != "" {
		yes := "by " + readPlain(it.Approved)
		if it.AnswerBy != "" && it.Answer == "" {
			yes += ", with the key of " + readPlain(it.AnswerBy)
		}
		line("approved", yes)
	}
	line("came back", readPlain(it.Back))
	if k, ok := l.Rules.Kind(it.Kind); ok {
		line("goes to", loopGoes(k))
		if k.Home == rules.HomeAgent {
			b.WriteString("before you make the entry: " + sortFirst(it, k) + " prints all that it has to contain\n")
		}
	}
	if it.Failure != "" {
		line("send failed", readPlain(it.Failure)+" ("+ago(l.Now, it.FailedAt)+")")
	}
	line("around it", it.Origin.Lines)
	return b.String()
}

// sortFormer is the number that commits and issues may still call an item by.
func sortFormer(it buffer.Item) string {
	if it.Former == "" {
		return ""
	}
	return "it was " + readPlain(it.Former) + " in the inbox it was moved from"
}

// sortNoticed is where an item was noticed: the work and the files, and the day and the session
// where those are not the ones of the note.
func sortNoticed(it buffer.Item) string {
	o := it.Origin
	where := loop.Where(o, flat)
	if o.Session != "" {
		where = facts(where, "session "+shortSession(o.Session))
	}
	if !o.At.IsZero() {
		where = strings.TrimSpace(o.At.UTC().Format(time.DateOnly) + " " + where)
	}
	return where
}

// sortWhyChars is how much of an item's reason a list shows under its line.
const sortWhyChars = 160

// sortProposal is what a person has to see of an item to say yes: where it goes, and what the
// session said about it.
func sortProposal(r *rules.Rules, it buffer.Item) string {
	var parts []string
	if k, ok := r.Kind(it.Kind); ok {
		parts = append(parts, "to: "+loopGoes(k))
	}
	for _, f := range [][2]string{{"doc", it.To}, {"part of", it.PartOf}, {"owner", it.Owner}, {"done when", it.DoneWhen}} {
		if f[1] != "" {
			parts = append(parts, f[0]+": "+cut(readPlain(f[1]), sortWhyChars))
		}
	}
	return "      " + facts(parts...) + "\n"
}

// sortListText is the buffer as `sort` lists it: the items a session can sort, each with
// its reason, then the ones that wait for a person, then how an item leaves.
func sortListText(l *loop.Loop, s loop.State) string {
	var b strings.Builder
	b.WriteString(loopHeader(s) + "\n" + loopUnsent(s))
	if len(s.Unsorted)+len(s.Waiting)+len(s.Proposed) == 0 {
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
			if e.Proposed() {
				b.WriteString(sortProposal(l.Rules, e.Item))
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
	if len(s.Proposed) > 0 {
		b.WriteString("prepared, waiting for a person's yes\n")
		group(s.Proposed)
	}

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
	for _, r := range s.ByAgent {
		b.WriteString("you make the entry yourself for " + strings.Join(r.Kinds, ", "))
		if r.Place != "" {
			b.WriteString(", in: " + flat(r.Place))
		}
		b.WriteString("\n")
	}
	if len(s.ByAgent) > 0 {
		b.WriteString("  before you make it: " + brand.Cmd("sort", "ID", "--send", "--owner", "NAME") + ", for work with --done-when TEXT, prints all that it has to contain. An item that you skip this for needs the same two with --placed\n")
	}
	ways := []string{brand.Cmd("sort", "--done", "ID") + " records it as done", "--drop drops it", "--send --owner NAME sends it home"}
	if l.Rules.Details == rules.DetailsQuiet {
		ways = append(ways, "--under PLACE makes it a line under a larger item")
	}
	b.WriteString(facts(append(ways, "--placed PATH --owner NAME records where you put it")...) + "\n")
	if len(s.Waiting)+len(s.Proposed) > 0 && l.Who.Kind != api.KindPerson {
		b.WriteString(askPerson(len(s.Proposed) > 0, len(s.Waiting) > 0))
	}
	return b.String()
}

// sortListing is the buffer with the home of each kind it has items of, in the words of the
// text output. Whoever shows an item with a button to send it, as the panel of the Claude Code
// plugin does, can say where it would go before anybody presses.
type sortListing struct {
	loop.State
	GoesTo map[string]string `json:"goes_to,omitempty"`
}

func sortGoesTo(l *loop.Loop, s loop.State) map[string]string {
	out := map[string]string{}
	for _, list := range [][]loop.Entry{s.Unsorted, s.Waiting, s.Proposed} {
		for _, it := range list {
			if k, ok := l.Rules.Kind(it.Kind); ok {
				out[it.Kind] = loopGoes(k)
			}
		}
	}
	return out
}
