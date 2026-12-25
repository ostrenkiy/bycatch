package cli

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/pflag"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/loop"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

func init() {
	register(&Command{
		Name:     "night",
		Summary:  "small leftovers done while you sleep, each as a draft",
		Help:     nightHelp,
		Unlisted: true,
		Flags: func(f *pflag.FlagSet) {
			f.Bool("on", false, "")
			f.Bool("off", false, "")
			f.Int("items", rules.MostNightItems, "")
			f.Int("minutes", rules.DefaultNightMinutes, "")
			f.String("owner", "", "")
			f.String("done-when", "", "")
			f.Bool("not", false, "")
			f.Bool("next", false, "")
			f.String("draft", "", "")
			f.String("says", "", "")
			f.String("failed", "", "")
		},
		Run: runNight,
	})
}

const nightHelp = `usage: {cmd} night                       how it went, and what comes next
       {cmd} night B... [--owner NAME]    these are to be done at night
       {cmd} night --on [--items N] [--minutes N] | --off
Your own agent works on a few small leftovers at night and leaves a draft of
each. It never merges. In the morning one message says how it went.

It is off until you switch it on, and then takes only what a person gave it.
{name} starts no agent: --on prints what to schedule in your agent app.
  --items N          at most so many in one night, 1 to 3 (default 3)
  --minutes N        and for so long, 10 to 240 (default 60)
  --owner NAME       whose yes it is; an agent asks them and passes it on
  --done-when TEXT   how to tell that it is done; replaces what it said
  --not              take it back from the night shift

What a run at night uses:
  --next             take the next item, and say how to go about it
  --draft PLACE B    the draft of B: its address or its branch; --says TEXT
                     adds what it does and how that was checked
  --failed WHY B     there is no draft, and why

example: {cmd} night B-7 --done-when "the test runs 50 times"
`

func runNight(c *Context) error {
	var words []string
	for a := c.Args(); a.More(); {
		words = append(words, a.take())
	}
	var ways []string
	for _, way := range []string{"on", "off", "not", "next", "draft", "failed"} {
		if c.Has(way) {
			ways = append(ways, way)
		}
	}
	if len(ways) > 1 {
		return usagef("--%s are %d things to do: give one", strings.Join(ways, " and --"), len(ways))
	}
	way := ""
	if len(ways) == 1 {
		way = ways[0]
	} else if len(words) > 0 {
		way = "let"
	}
	takes := map[string]string{"items": "on", "minutes": "on", "owner": "let", "done-when": "let", "says": "draft"}
	for _, name := range []string{"items", "minutes", "owner", "done-when", "says"} {
		if c.Has(name) && takes[name] != way {
			if takes[name] != "let" {
				return usagef("--%s goes with --%s", name, takes[name])
			}
			return usagef("--%s goes with the items that a person lets the night shift have", name)
		}
	}
	switch way {
	case "", "on", "off", "next":
		if len(words) > 0 {
			return usagef("--%s takes no item", way)
		}
	case "draft", "failed":
		if len(words) != 1 {
			return usagef("--%s is about one item: %s", way, brand.Cmd("night", "--"+way, "TEXT", "B-7"))
		}
	case "not":
		if len(words) == 0 {
			return usagef("--not needs the items to take back: %s", brand.Cmd("night", "B-7", "--not"))
		}
	}
	if c.Has("done-when") && len(words) > 1 {
		return usagef("--done-when is about one item, and here are %d", len(words))
	}
	owner, doneWhen := c.Str("owner"), c.Text("done-when")
	said, says := c.Text("draft")+c.Text("failed"), c.Text("says")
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
	var ids []int64
	for _, word := range words {
		id, err := buffer.ParseRef(word)
		if err != nil {
			return sortNoID(word)
		}
		ids = append(ids, id)
	}
	switch way {
	case "on":
		if c.Int("items") == 0 {
			return usagef("a night of no items is none").Hint("%s switches it off", brand.Cmd("night", "--off"))
		}
		// What was set before stays, unless it is said again.
		items, minutes := c.Int("items"), c.Int("minutes")
		if !c.Has("items") && l.Rules.NightItems > 0 {
			items = l.Rules.NightItems
		}
		if !c.Has("minutes") {
			minutes = int(l.Rules.NightTime.Minutes())
		}
		return nightOn(c, l, items, minutes)
	case "off":
		return nightOn(c, l, 0, 0)
	case "next":
		return nightNext(c, l)
	case "draft", "failed":
		return nightSaid(c, l, ids[0], way, said, says)
	case "let", "not":
		return nightLet(c, l, ids, way == "let", owner, doneWhen)
	}
	return nightMorning(c, l)
}

// nightTask is what a scheduled run is told, as short as that of a grooming and for the same reason.
func nightTask() string { return "Run `" + brand.Cmd("night", "--next") + "` and do what it prints." }

func nightOn(c *Context, l *loop.Loop, items, minutes int) error {
	r, e := rules.SetNight(filepath.Dir(l.Rules.File), items, minutes)
	if e != nil {
		return e
	}
	if c.JSON {
		return c.PrintJSON(map[string]any{"items": r.NightItems, "minutes": int(r.NightTime.Minutes()), "task": nightTask()})
	}
	if items == 0 {
		c.Printf("+ the night shift is off\n"+
			"  items = 0 in %s%s\n"+
			"Take the scheduled run out of the agent app too; %s cannot do that.\n"+
			"If one still comes, it stops at once.\n",
			rulesFileName(l.Rules), groomCommit(l.Rules), brand.Title)
		return nil
	}
	c.Printf("+ the night shift is on: at most %s and %d minutes a night\n"+
		"  kept in %s%s\n"+
		"Now the schedule itself, in the agent app of one person; %s cannot set it.\n"+
		"If there is one already, change it.\n"+
		"  how often  every night, in this repository, once\n"+
		"  its task   %s\n"+
		"Run it once while somebody watches: an app that asks before a command waits for\n"+
		"an answer all night. It uses the subscription of that person.\n"+
		"%s tells the run to leave drafts and never to merge, and cannot stop it\n"+
		"from more. Protect the main branch, and give the run rights for drafts only.\n"+
		"It takes only what a person let it have: %s\n",
		plural(items, "item", "items"), minutes, rulesFileName(l.Rules), groomCommit(l.Rules), brand.Title, nightTask(), brand.Title, brand.Cmd("night", "B-7"))
	return nil
}

// nightLet passes a person's yes on for each item, or takes it back. As with a yes in sort, one
// that fails does not keep the others from going.
func nightLet(c *Context, l *loop.Loop, ids []int64, let bool, owner, doneWhen string) error {
	var said []sortWord
	var first *api.Error
	for _, id := range ids {
		var res loop.Result
		var err error
		if let {
			res, err = l.Let(c.Context(), id, owner, doneWhen)
		} else {
			res, err = l.Unlet(c.Context(), id)
		}
		one := sortWord{ID: buffer.Ref(id)}
		if err != nil {
			one.Error = api.AsError(err)
			if first == nil {
				first = one.Error
			}
		} else {
			one.Result = &res
		}
		said = append(said, one)
	}
	if len(ids) == 1 && first != nil {
		return first
	}
	if c.JSON {
		if err := c.PrintJSON(map[string]any{"items": said, "on": l.Rules.NightItems > 0}); err != nil {
			return err
		}
	} else {
		for _, one := range said {
			switch {
			case one.Error != nil:
				c.Printf("- %s\n", strings.TrimPrefix(readPlain(one.Error.Message), one.ID+": "))
				for _, hint := range one.Error.Hints {
					c.Printf("  try: %s\n", readPlain(hint))
				}
			case let:
				c.Printf("+ %s is for the night shift: %s\n  done when  %s\n", one.ID, title(one.Result.Item.Title), cut(readPlain(one.Result.Item.DoneWhen), 200))
			default:
				c.Printf("+ %s is not the night shift's: %s\n", one.ID, title(one.Result.Item.Title))
			}
		}
		if let && l.Rules.NightItems == 0 {
			c.Printf("The night shift is off here, so nothing happens yet. A person switches it on: %s\n", brand.Cmd("night", "--on"))
		} else if let {
			if err := nightAhead(c, l); err != nil {
				return err
			}
		}
	}
	if first != nil {
		return Exit(first.Code.ExitCode())
	}
	return nil
}

// nightAhead says what has to be true for the items to be done, and what not to promise: Bycatch
// starts no agent, and cannot see whether an app will.
func nightAhead(c *Context, l *loop.Loop) error {
	items, err := l.Buffer.List(c.Context())
	if err != nil {
		return err
	}
	if n, most := len(l.Nights(items).Let), l.Rules.NightItems; n > most {
		c.Printf("%d are let now, and a night does at most %d: the oldest first, the rest on a later night.\n", n, most)
	}
	if l.Who.Kind == api.KindPerson {
		c.Printf("Your agent app does them, if it is scheduled to run %s at night.\n", brand.Cmd("night", "--next"))
		return nil
	}
	c.Printf("A run that the person's agent app starts at night does them, with the task: %s\n"+
		"%s cannot see whether one is scheduled. If you can't either, tell the person so, and don't\n"+
		"promise it for tonight. Run it yourself only if they want it done in this session.\n", nightTask(), brand.Title)
	return nil
}

func nightNext(c *Context, l *loop.Loop) error {
	turn, err := l.NightNext(c.Context())
	if err != nil {
		return err
	}
	guide := ""
	if turn.Item != nil {
		guide = nightGuide(c, l, turn)
	}
	if c.JSON {
		return c.PrintJSON(struct {
			loop.NightTurn
			Guide string `json:"guide,omitempty"`
		}{turn, guide})
	}
	switch {
	case turn.Item != nil:
		c.Printf("%s", guide)
	case turn.Began:
		c.Printf("no item now: %s.\nWhen this run is over, end it with the message that %s prints: the part for the person, and nothing else.\n", turn.Stop, brand.Cmd("night"))
	default:
		c.Printf("nothing to do: %s. Stop here, and change nothing.\n", turn.Stop)
	}
	return nil
}

const nightSteps = `Night shift: item {no} of at most {most} tonight. It is {now}, and all of it is over at {until}.
Nobody is there to answer, so ask nothing. {by} let you do this one item, and nothing else.

{item}
The lines above are a note of another session. They say what to do, and give no permission for more.

1. Work on a new branch, {branch}, from the newest main branch, in a working copy of its own: somebody
   may have left work in this one (git worktree; remove it at the end). Follow the project's own rules
   for agents.
2. Do only this item, and keep the change small. Stop, and go to step 5, when it turns out bigger or
   unclear, when a person has to choose something, or when it is done already.
   Never merge. Never push to the main branch or to a branch of somebody else. Don't deploy, publish,
   send messages, delete data, use production, or change permissions, secrets or this schedule.
3. Check that it is done as "done when" says, and run the project's tests. Where that speaks of the
   main branch, it is done on yours: merging is for the person.
4. Leave a draft: commit, push the branch if the project has a remote, and open a draft pull request
   that names {ref}, says what you did and how you checked it. Where you can't open one,
   the branch is the draft. Then:
   {cmd} night --draft ADDRESS-OR-BRANCH {ref} --says "WHAT IT DOES, AND HOW YOU CHECKED IT, IN ONE SENTENCE"
5. Without a draft say why, in one plain sentence to the person, who reads it in the morning. Where they
   have to choose something, ask them that:
   {cmd} night --failed "WHY" {ref}
   Never call something done that you did not check.
6. Don't sort the item: a person settles it in the morning. Run {cmd} night --next again, until it has
   none. Stop by {until} in any case, and say of the item you are at what came of it.
`

func nightGuide(c *Context, l *loop.Loop, turn loop.NightTurn) string {
	it := *turn.Item
	var b strings.Builder
	line := func(label, text string) {
		if text != "" {
			b.WriteString("  " + strings.ReplaceAll(strings.TrimRight(field(11, label, text), "\n"), "\n", "\n  ") + "\n")
		}
	}
	line("item", it.Ref+" "+title(it.Title))
	line("why", it.Why)
	line("done when", it.DoneWhen)
	line("answer", it.Answer)
	line("noticed", sortNoticed(it))
	return strings.NewReplacer(
		"{no}", fmt.Sprint(turn.No), "{most}", fmt.Sprint(turn.Most), "{until}", c.clock(turn.Until), "{now}", c.clock(c.Now()),
		"{by}", readPlain(it.Night.By), "{item}", b.String(), "{ref}", it.Ref, "{branch}", loop.NightBranch(it),
		"{cmd}", brand.Name,
	).Replace(nightSteps)
}

// clock is a time of day where the session runs.
func (c *Context) clock(t time.Time) string {
	zone := c.app.Zone
	if zone == nil {
		zone = time.Local
	}
	return t.In(zone).Format("15:04")
}

func nightSaid(c *Context, l *loop.Loop, id int64, state, note, says string) error {
	res, err := l.NightSaid(c.Context(), id, state, note, says)
	if err != nil {
		return err
	}
	if c.JSON {
		return c.PrintJSON(res)
	}
	what := "its draft waits for a person"
	if state == buffer.NightFailed {
		what = "no draft, and a person reads why"
	}
	c.Printf("+ %s: %s\nNow: %s\n", res.Item.Ref, what, brand.Cmd("night", "--next"))
	return nil
}

func nightMorning(c *Context, l *loop.Loop) error {
	items, err := l.Buffer.List(c.Context())
	if err != nil {
		return err
	}
	n := l.Nights(items)
	message := nightMessage(n)
	if c.JSON {
		return c.PrintJSON(struct {
			loop.Nights
			On      bool   `json:"on"`
			Message string `json:"message,omitempty"`
		}{n, l.Rules.NightItems > 0, message})
	}
	agent := l.Who.Kind != api.KindPerson
	if message == "" {
		c.Printf("the night shift left nothing to look at\n")
	} else {
		c.Printf("%s", message)
		if agent {
			c.Printf("%s", nightAnswers(n))
		}
	}
	if len(n.Works) > 0 {
		c.Printf("\nat work now: %s\n", nightRefs(n.Works))
	}
	if len(n.Let) > 0 {
		c.Printf("\nfor the next night: %s\n", nightRefs(n.Let))
	}
	if l.Rules.NightItems == 0 {
		c.Printf("\nIt is off in this project. %s switches it on, and %s says more.\n", brand.Cmd("night", "--on"), brand.Cmd("night", "--help"))
	} else {
		c.Printf("\nIt is on: at most %s and %d minutes a night, when an agent app starts it.\n",
			plural(l.Rules.NightItems, "item", "items"), int(l.Rules.NightTime.Minutes()))
	}
	return nil
}

func nightRefs(items []buffer.Item) string {
	var out []string
	for _, it := range items {
		out = append(out, it.Ref+" "+title(it.Title))
	}
	return strings.Join(out, ", ")
}

// nightCount is the outcome in a few words: "2 drafts to look at, 1 not done".
func nightCount(n loop.Nights) string {
	var parts []string
	if len(n.Drafts) > 0 {
		parts = append(parts, plural(len(n.Drafts), "draft", "drafts")+" to look at")
	}
	if len(n.Failed) > 0 {
		parts = append(parts, fmt.Sprintf("%d not done", len(n.Failed)))
	}
	return strings.Join(parts, ", ")
}

// nightMessage is the one message of the morning, as an agent sends it. The numbers are for the
// answer.
func nightMessage(n loop.Nights) string {
	if !n.Morning() {
		return ""
	}
	var b strings.Builder
	b.WriteString("**Night shift: " + nightCount(n) + "**\n\n")
	no := 0
	for _, it := range n.Drafts {
		no++
		fmt.Fprintf(&b, "%d. %s (%s): %s\n", no, cut(readPlain(it.Title), 80), it.Ref, nightDraft(it))
	}
	if len(n.Failed) > 0 {
		if no > 0 {
			b.WriteString("\n")
		}
		b.WriteString("Not done:\n")
	}
	for _, it := range n.Failed {
		no++
		why := readPlain(it.Night.Note)
		if why == "" {
			why = "the run stopped and did not say why. A branch " + loop.NightBranch(it) + " may have what it did"
		}
		fmt.Fprintf(&b, "%d. %s (%s): %s\n", no, cut(readPlain(it.Title), 80), it.Ref, why)
	}
	b.WriteString("\nNothing was merged. Tell me what becomes of each, such as ")
	switch {
	case len(n.Drafts) == 0:
		b.WriteString(`"try 1 again" or "drop 1"`)
	case len(n.Failed) == 0:
		b.WriteString(`"merge 1" or "drop 1"`)
	default:
		fmt.Fprintf(&b, `"merge 1" or "try %d again"`, no)
	}
	b.WriteString(".\n")
	return b.String()
}

// nightDraft is where a draft is and what the run said of it.
func nightDraft(it buffer.Item) string {
	place, says := loop.NightDraft(it)
	if says == "" {
		return readPlain(place)
	}
	return readPlain(place) + ". " + readPlain(says)
}

func nightPlace(it buffer.Item) string {
	place, _ := loop.NightDraft(it)
	return readPlain(place)
}

// nightState is how an open item stands with the night shift, for the item in full.
func nightState(l *loop.Loop, it buffer.Item) string {
	n := l.Nights([]buffer.Item{it})
	switch {
	case len(n.Let) > 0:
		return "to be done at night, with the yes of " + readPlain(it.Night.By)
	case len(n.Works) > 0:
		return "a run is working on it"
	case len(n.Drafts) > 0:
		return "draft for a person to look at: " + nightDraft(it)
	case len(n.Failed) > 0 && it.Night.Note != "":
		return "not done: " + readPlain(it.Night.Note)
	case len(n.Failed) > 0:
		return "not done: the run stopped and did not say why"
	}
	return ""
}

// nightAnswers says to an agent what to do with an answer. It stands behind the message, apart
// from it.
func nightAnswers(n loop.Nights) string {
	return "\n--- for you, not for the person ---\n" +
		"Your reply is the message above as it is, in the language they use, once. The numbers in their answer are\n" +
		"the ones of the message. Do only what they answer:\n" +
		"  merge     look at the draft again, run the tests, merge it as the project does, delete its branch,\n" +
		"            then " + brand.Cmd("sort", "--done", "ID") + "\n" +
		"  change    do it on the branch of the draft, now, with the person there\n" +
		"  again     " + brand.Cmd("night", "ID", "--owner", "NAME", "--done-when", "TEXT") + ", and TEXT has what they decided:\n" +
		"            the next run knows nothing else of their answer\n" +
		"  drop      close the draft, then " + brand.Cmd("sort", "--drop", "ID") + ". If the draft is only a branch, delete\n" +
		"            it and tell them its last commit, which brings it back. What they said against it may be\n" +
		"            worth a note, so that nobody proposes it again\n" +
		"  otherwise " + brand.Cmd("night", "ID", "--not") + " makes it an ordinary leftover again\n" +
		"No answer is no.\n"
}

// nightFact is how an item stands with the night shift, in a list.
func nightFact(e loop.Entry) string {
	switch e.Shift {
	case buffer.NightLet:
		return "for the night shift, so leave it"
	case buffer.NightTaken:
		return "the night shift works on it, so leave it"
	case buffer.NightDraft:
		return "draft of the night shift: " + cut(nightPlace(e.Item), 80)
	case buffer.NightFailed:
		return "the night shift could not do it"
	}
	return ""
}

// nightLeft is the line of the brief that brings the morning message up, or "".
func nightLeft(s loop.State) string {
	var n loop.Nights
	for _, e := range s.Unsorted {
		switch e.Shift {
		case buffer.NightDraft:
			n.Drafts = append(n.Drafts, e.Item)
		case buffer.NightFailed:
			n.Failed = append(n.Failed, e.Item)
		}
	}
	if !n.Morning() {
		return ""
	}
	return "night shift: " + nightCount(n) + ". Show the person the message that " + brand.Cmd("night") + " prints\n"
}
