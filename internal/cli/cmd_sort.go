package cli

import (
	"slices"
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
			f.String("proof", "", "")
			f.Bool("send", false, "")
			f.Bool("ask", false, "")
			f.Bool("yes", false, "")
			f.Bool("no", false, "")
			f.String("by", "", "")
			f.String("under", "", "")
			f.String("same", "", "")
			f.String("placed", "", "")
			f.Bool("detail", false, "")
			f.String("answer", "", "")
			f.Bool("later", false, "")
			f.Bool("undo", false, "")
			f.Bool("dropped", false, "")
			f.Bool("all", false, "")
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

const sortHelp = `usage: {cmd} sort [B...] [--done|--drop|--send|--under X|--placed PATH|...]
       {cmd} sort B B... --yes|--no|--done|--drop|--send|--ask|--undo|--kind K
Empties the buffer of leftovers where the repository has {rules}.
Alone it lists them; B B, or --show B B, shows those in full. How one leaves:
  --done, --drop   its work is finished, not only noted; it is not worth it
  --proof TEXT     with --done: what shows it, a commit, a file or an address
  --send           send it home or say how; needs --owner, for work --done-when
  --ask            prepare it as --send does, and let a person say yes first
  --yes, --no      their word on what was prepared; an agent adds --by NAME
  --under X        a detail: a line under X (an address, 12, FILE, FILE#Heading)
  --same B         an older item is the same: that one gets all this one says
  --placed PATH    you put it there yourself: records where (--detail: a line)
  --answer TEXT    a person's answer to a question; an agent adds --owner NAME
  --later          the person will answer later: no reminder for 30 days
  --undo           takes back a --done, --drop, --no or --placed, for 14 days
  --dropped, --all lists what was dropped, for --undo; the sleeping ones too
  --kind K         what the item is. Alone it only sets the kind
  --owner NAME     who answers for the item      --done-when T  how work is done
  --to DOC         the file a fact goes to       --date DAY     if not of today
  --part-of X      the larger item it belongs to; each then names the other

A question waits for a person. Only their word takes it out. Its session can
fix the kind until a turn lists it, 10 minutes at most.
`

// sortWays are the flags that say how an item leaves the buffer; one of them at most.
// The first, --show, only looks.
var sortWays = []string{"show", "done", "drop", "send", "ask", "yes", "no", "under", "same", "placed", "answer", "later", "undo"}

// sortTakes are the flags that go with a way of leaving. --send and --ask take what they need, and
// --yes and --no have a branch of their own.
var sortTakes = map[string][]string{
	"done": {"proof"}, "under": {"date"}, "placed": {"kind", "owner", "part-of", "done-when", "date"}, "answer": {"owner"},
}

func runSort(c *Context) error {
	a := c.Args()
	var id int64
	var words []string // the items of a yes or a no
	var ids []int64    // the items a look or a way of leaving is about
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
		ids = append(ids, n)
		for a.More() {
			word := a.take()
			n, err := buffer.ParseRef(word)
			if err != nil {
				c.Fail(sortNoID(word))
			} else if !slices.Contains(ids, n) {
				ids = append(ids, n)
			}
		}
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
	if len(ids) > 1 {
		// What says something about one item can't be true of several.
		for _, own := range []string{"under", "same", "placed", "answer", "done-when"} {
			if c.Has(own) {
				c.Fail(usagef("--%s is about one item: run it for each", own))
			}
		}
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
		for _, name := range []string{"kind", "owner", "to", "part-of", "done-when", "date", "by", "proof"} {
			if c.Has(name) && !strings.Contains(" "+strings.Join(allowed, " ")+" ", " "+name+" ") {
				what := "a list of the buffer"
				if len(ways) == 1 {
					what = ways[0]
				} else if id != 0 {
					what = "a look at an item"
				}
				return usagef("--%s does not go with %s", name, what)
			}
		}
		return nil
	}
	send := loop.SendArgs{Kind: c.Str("kind"), Owner: c.Str("owner"), To: c.Str("to"), DoneWhen: c.Text("done-when"), Date: date, Dated: c.Has("date"), PartOf: c.Str("part-of"), Ask: c.Bool("ask")}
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
		if !c.Bool("all") {
			state = loopInView(l, c.cfg, state)
		}
		if c.JSON {
			return c.PrintJSON(state)
		}
		if k := c.look(l.Who); k != nil {
			k.list(l, state)
			c.show(k)
			return nil
		}
		c.Printf("%s%s", sortListText(l, state, threadAsk(c)), groomLastLine(c))
		return nil
	}

	switch {
	case c.Bool("send"), c.Bool("ask"):
		if c.Has("by") {
			return usagef("--by names who said yes or no to an item that was prepared").
				Hint("prepare it first, then: %s", sayYes("ID"))
		}
	case len(ways) == 1:
		takes := sortTakes[strings.TrimPrefix(ways[0], "--")]
		if c.Bool("detail") {
			takes = nil
		}
		if err := stray(takes...); err != nil {
			return err
		}
	case c.Has("kind"):
		if err := stray("kind"); err != nil {
			return err
		}
	default:
		if err := stray(); err != nil {
			return err
		}
	}
	if c.Bool("show") || len(ways) == 0 && !c.Has("kind") {
		return sortShow(c, l, ids)
	}
	act := func(id int64) (loop.Result, error) {
		switch {
		case c.Bool("done"):
			return sortDone(c, l, id)
		case c.Bool("drop"):
			return l.Drop(ctx, id)
		case c.Bool("send"), c.Bool("ask"):
			return l.Send(ctx, id, send)
		case c.Has("under"):
			return l.Under(ctx, id, c.Str("under"), date)
		case c.Has("same"):
			return sortSame(c, l, id)
		case c.Bool("detail"):
			return l.PlacedDetail(ctx, id, c.Str("placed"))
		case c.Has("placed"):
			return l.Placed(ctx, id, c.Str("placed"), send)
		case c.Has("answer"):
			return l.Answer(ctx, id, answer, c.Str("owner"))
		case c.Bool("later"):
			return l.Later(ctx, id)
		case c.Bool("undo"):
			return l.Undo(ctx, id)
		}
		return l.SetKind(ctx, id, c.Str("kind"))
	}
	text := func(res loop.Result) string {
		return sortResultText(res, c.Has("answer"), c.Has("kind") && len(ways) == 0, c.Bool("undo")) + sortDoneText(l, res) + sortIdeaText(l, res) + sortChangeText(c, l, res) + threadLater(c, res)
	}
	one := func(id int64) (loop.Result, error) {
		res, err := act(id)
		if err == nil && !c.Bool("undo") {
			sortTally(c, l, res)
		}
		return res, err
	}
	if len(ids) > 1 {
		return sortEach(c, l, ids, one, text)
	}
	res, err := one(id)
	if err != nil {
		return err
	}
	if c.JSON {
		return c.PrintJSON(res)
	}
	if res.Unread {
		// The words first and the refusal last, so that whoever reads only the end or the exit
		// code does not take the item for recorded.
		c.Printf("%s", sortHandoffText(res.Item, *res.Handoff))
		return api.Errorf(api.CodeConflict, "%s is not recorded yet, because this session had not read what its entry has to say", res.Item.Ref).
			Hint("compare the entry with the text above and correct it, then record it again: %s", res.Handoff.Record)
	}
	c.printResult(l, res, text(res))
	return nil
}

// sortDone takes an item out as done, on the word of the session or with what proves it.
func sortDone(c *Context, l *loop.Loop, id int64) (loop.Result, error) {
	if !c.Has("proof") {
		return l.Done(c.Context(), id)
	}
	if ref := buffer.Ref(id); ref == loopTally(c.cfg).Read().Proposal && l.Who.Kind != api.KindPerson {
		return loop.Result{}, api.Errorf(api.CodeRefused, "%s is a clean-up that was prepared, and no work that something can solve", ref).
			Hint("ask the person; %s", brand.Cmd("sort", ref))
	}
	res, err := l.Solved(c.Context(), id, c.Str("proof"))
	if err == nil && !res.Already && res.Item.Prepared && l.Who.Kind != api.KindPerson {
		closedNoted(c, id)
	}
	return res, err
}

// sortSame joins an item with an older one that is the same.
func sortSame(c *Context, l *loop.Loop, id int64) (loop.Result, error) {
	older, bad := buffer.ParseRef(c.Str("same"))
	if bad != nil {
		return loop.Result{}, sortNoID(c.Str("same"))
	}
	for _, ref := range []string{buffer.Ref(id), buffer.Ref(older)} {
		if ref == loopTally(c.cfg).Read().Proposal {
			return loop.Result{}, api.Errorf(api.CodeRefused, "%s is a clean-up that was prepared, and the same as nothing", ref).
				Hint("ask the person; %s", brand.Cmd("sort", ref))
		}
	}
	return l.Same(c.Context(), id, older)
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
	case res.Quiet != "":
		return "+ " + it.Ref + " goes on waiting, and nobody is reminded of it before " + res.Quiet + "\n"
	case res.Joined != nil:
		return "+ " + it.Ref + " is joined with " + res.Joined.Ref + ": " + title(res.Joined.Title) + "\n  " + res.Joined.Ref + " has all that " + it.Ref + " said, and counts as noted today. If you tell the person of it, say that it was noted before\n"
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

// sortDoneText is for an agent that took "done" for "written down". Without the skill two of five notes
// that a person had asked for were marked so at once, and nobody saw them again (issue 277).
func sortDoneText(l *loop.Loop, res loop.Result) string {
	if res.Item.Outcome != buffer.Done || res.Already || loop.Proof(res.Item) != "" || l.Who.Kind == api.KindPerson {
		return ""
	}
	return "  if its work is not finished, only noted, take that back: " + brand.Cmd("sort", res.Item.Ref, "--undo") + "\n"
}

// sortIdeaText is for a project that keeps ideas in a place of their own. An agent that takes a person's wish for
// an idea puts it there, where nobody looks for work
// (docs/decisions/2026-12-28-a-wish-goes-onto-the-one-list.md).
func sortIdeaText(l *loop.Loop, res loop.Result) string {
	if res.Item.Kind != "idea" || res.Already || l.Who.Kind == api.KindPerson || res.Handoff == nil && res.Item.Outcome != buffer.Sent {
		return ""
	}
	idea, _ := l.Rules.Kind("idea")
	task, ok := taskKind(l.Rules)
	if !ok || idea.Home == task.Home && idea.Spot() == task.Spot() {
		return ""
	}
	return "  did the person ask for it? Then it is a task and belongs in " + overviewPlace(task) + ", beside the others: put it there and leave nothing of it here\n"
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
	text := "  now add this line to " + flat(b.Place) + ", with your own tools, under the heading Details and not as a comment. All that it says already stays:\n"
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
		b.WriteString("  " + facts(it.Ref+"  "+title(it.Title), "dropped "+ago(l.Now, it.SortedAt), "kept until "+l.Day(it.KeptUntil)) + "\n")
		if why := readPlain(it.Why); why != "" {
			b.WriteString("      why: " + cut(why, sortWhyChars) + "\n")
		}
	}
	b.WriteString(leftAuthorship + "\n")
	b.WriteString(brand.Cmd("sort", "ID", "--undo") + " brings one back.\n")
	return b.String()
}

// sortStays says how to add to an entry in a tool that takes only a whole text: an agent that sent
// just its addition has replaced what was there.
const sortStays = "All that the entry says already stays, word for word. Most tools replace the whole text: read it first, send it back whole with the line added, and read it once more to check.\n"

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
		b.WriteString(sortStays + "If a line there says nearly the same, extend it instead.\n")
		b.WriteString("Then record the address: " + h.Record + "\n")
		b.WriteString("Until then " + it.Ref + " stays in the buffer.\n")
		return b.String()
	}
	b.WriteString(it.Ref + " goes to: " + flat(h.Place) + "\n")
	if h.Check {
		b.WriteString("Only if the person may change this repository. If they may not, or you can't tell, make nothing there\nand ask them; " + brand.Cmd("setup", "--here", "--tasks", "HOME") + " gives this project a place of its own.\n")
	}
	b.WriteString("Put it there with your own tools, with all of this in the entry itself, the reason word for word and in full:\n")
	for _, f := range [][2]string{{"title", flat(it.Title)}, {"why", it.Why}, {"answer", it.Answer}, {"done when", it.DoneWhen}, {"owner", flat(it.Owner)}, {"with", flat(h.With)}, {"part of", flat(h.PartOf)}, {"noticed", strings.TrimPrefix(flat(h.Noticed), "Noticed ")}} {
		if f[1] != "" {
			b.WriteString("  " + field(width, f[0], f[1]) + "\n")
		}
	}
	if h.How != "" {
		b.WriteString(h.How + "\n") // written in package homes, with nothing from the file in it
	}
	if h.Add != "" {
		// Every agent and model does it the same way only if it is told how (issue 150).
		b.WriteString("Unless the place says otherwise:\n")
		if h.Mark != "" {
			b.WriteString("  - Mark it as " + home.WithArticle(h.Mark) + ": with the type or the label for that if the place has one already. If it has none, begin the title with \"" + strings.ToUpper(h.Mark[:1]) + h.Mark[1:] + ": \".\n")
		}
		if h.Decided != "" {
			day := "  - The day it was decided stands in the text, on a line of its own: \"Decided: " + h.Decided + "\"."
			if len(h.Names) > 0 {
				day += " That is today, and the reason names " + strings.Join(h.Names, ", ") + ": write the day it was really decided."
			}
			b.WriteString(day + "\n")
		}
		b.WriteString("  - The owner stands in the text, on a line of its own: \"Owner: " + flat(it.Owner) + "\". Assign nobody, because that can notify people.\n")
		b.WriteString("If an entry for the same work is there already, make no second one. Add this line to it, at the end of its text, under the heading Details, and not as a comment:\n")
		b.WriteString("  - " + readPlain(h.Add) + "\n")
		b.WriteString(sortStays)
	}
	if h.With != "" {
		b.WriteString("Read the entry back. If something under \"with\" is not there, tell the person which and what the tool answered, and don't guess why.\n")
	}
	b.WriteString("If a call fails or its answer is lost, look for the title there before you try again, and once more after a minute: the entry may have been made, and a list can lag behind.\n")
	b.WriteString("Then record its address or path: " + h.Record + "\n")
	b.WriteString("Until then " + it.Ref + " stays in the buffer. For 15 minutes no other session can sort it.\n")
	return b.String()
}

// sortShow prints items in full: one, or several at once, so that nobody has to write a loop,
// which a harness cannot check and refuses (issue 148).
func sortShow(c *Context, l *loop.Loop, ids []int64) error {
	var items []buffer.Item
	for _, id := range ids {
		it, err := l.Show(c.Context(), id)
		if err != nil {
			return err
		}
		items = append(items, it)
	}
	if cfg, err := c.Config(); err == nil {
		for _, it := range items {
			if it.Open() && it.Ref == loopTally(cfg).Read().Proposal {
				cleanupPrinted(c, it.Why, false) // the message of a clean-up that a scheduled run prepared
			}
		}
	}
	similar := l.SimilarToEach(c.Context(), items)
	if c.JSON {
		out := []loop.Result{}
		for i, it := range items {
			out = append(out, loop.Result{Item: it, Already: !it.Open(), Similar: similar[i], Link: l.Link(it)})
		}
		if len(out) == 1 {
			return c.PrintJSON(out[0])
		}
		return c.PrintJSON(map[string]any{"items": out})
	}
	var b strings.Builder
	var tail []string // what holds for several items is said once
	for i, it := range items {
		if i > 0 {
			b.WriteString("\n")
		}
		b.WriteString(sortItemText(l, it) + sortLinkText(l.Link(it)) + sortSimilarText(similar[i]))
		for _, line := range sortUnseen(similar[i]) {
			if !slices.Contains(tail, line) {
				tail = append(tail, line)
			}
		}
	}
	if len(items) > 1 && len(tail) > 0 {
		b.WriteString("\n")
	}
	c.Printf("%s", b.String()+strings.Join(tail, ""))
	return nil
}

// sortUnseen says where nobody has looked for entries like an item, and how to look.
func sortUnseen(s *loop.Similar) []string {
	if s == nil {
		return nil
	}
	var out []string
	for _, place := range s.Unseen {
		out = append(out, "not looked through, so search it yourself, and only there, because the same work in another project is no match: "+readPlain(place)+"\n")
	}
	return append(out, "Only words were compared. Search the homes for what it is for, under two or three names.\n")
}

// sortSimilarText is what homes hold already that is worded like an item.
func sortSimilarText(s *loop.Similar) string {
	if s == nil {
		return ""
	}
	var b strings.Builder
	if len(s.Entries) > 0 {
		b.WriteString("the entries worded most like it, the closest first. Read them: one may be the same or the larger item this is a detail of, and most are other work:\n")
		var t table
		for _, e := range s.Entries {
			t.add(flat(string(e.Pointer)), title(e.Title))
		}
		b.WriteString(loopIndent(t.String(), "  "))
		b.WriteString(leftAuthorship + "\n")
	} else if len(s.Unseen) == 0 {
		b.WriteString("no entry shares a word with it\n")
	}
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
		b.WriteString(facts(it.Ref, loopLeft(it)+" on "+l.Day(it.SortedAt), loopKindName(it.Kind), noted) + "\n")
		line("owner", flat(it.Owner))
		if !it.KeptUntil.IsZero() {
			line("text kept", "until "+l.Day(it.KeptUntil)+" at the latest")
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
	line("night", nightLeft(it))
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
			b.WriteString("before you make the entry or add to one: " + sortFirst(it, k) + " prints all that it has to contain\n")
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
func sortListText(l *loop.Loop, s loop.State, thread string) string {
	var b strings.Builder
	b.WriteString(loopHeader(s) + "\n" + loopAmongAll(s.Asleep) + loopUnsent(s))
	if len(s.Unsorted)+len(s.Waiting)+len(s.Proposed) == 0 {
		b.WriteString("the buffer is empty\n" + leftElsewhere(s.Elsewhere, -1, 0))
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

	b.WriteString(leftElsewhere(s.Elsewhere, -1, 0))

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
		b.WriteString("  before you make it or add to one that is there: " + brand.Cmd("sort", "ID", "--send", "--owner", "NAME") + ", for work with --done-when TEXT, prints all that it has to contain. --placed records nothing for an item that skipped this\n")
	}
	b.WriteString(brand.Cmd("sort", "--show", "ID", "ID") + " shows as many as you name in full\n")
	ways := []string{brand.Cmd("sort", "--done", "ID") + " records it as done: its work is finished, not only noted. Look into the code whether an older one is", "--drop drops it", "--send --owner NAME sends it home"}
	if l.Rules.Details == rules.DetailsQuiet {
		ways = append(ways, "--under PLACE makes it a line under a larger item")
	}
	b.WriteString(facts(append(ways, "--placed ADDRESS --owner NAME, for work with --done-when TEXT, records where you put it: a path or a web address, and no number such as ABC-12")...) + "\n")
	if len(s.Waiting)+len(s.Proposed) > 0 && l.Who.Kind != api.KindPerson {
		b.WriteString(thread + askPerson(len(s.Proposed) > 0, len(s.Waiting) > 0))
	}
	return b.String()
}
