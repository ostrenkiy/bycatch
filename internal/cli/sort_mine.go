package cli

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/loop"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

// At the end of a turn the hook says one line, because the person sees it too (issue 163). What the
// agent has to know for sorting is long, so the line names a command that prints it:
// `prime --mine`, and with --told also how to look back at what was only told.

// lineTitle is how much of a title the line shows.
const lineTitle = 60

// hookStopLine is what the hook says at the end of a turn. below names the repository that the
// command has to run in, where that is not the session's own.
func hookStopLine(ask loop.Ask, told bool, below string) string {
	var left []string
	part := func(entries []loop.Entry, one, several string) {
		switch n := len(entries); {
		case n == 1:
			left = append(left, title(cut(oneLine(entries[0].Title), lineTitle))+" "+one)
		case n > 1:
			left = append(left, fmt.Sprintf("%d notes %s", n, several))
		}
	}
	answered, unsorted := splitAnswered(ask.Sort)
	part(answered, "has an answer", "have an answer")
	part(unsorted, "has no home yet", "have no home yet")
	part(append(append([]loop.Entry{}, ask.Waiting...), ask.Proposed...), "waits for a person", "wait for a person")
	args, where := []string{"prime", "--mine"}, ""
	if told {
		args = append(args, "--told")
		if len(left) == 0 {
			left = append(left, "was something only mentioned here, and noted nowhere?")
		}
	}
	if below != "" {
		where = " in " + below
	}
	text := strings.Join(left, ", ")
	if !strings.HasSuffix(text, "?") {
		text += "."
	}
	return brand.Title + ": " + text + " Before you stop, run `" + brand.Cmd(args...) + "`" + where + " and do what it says."
}

// splitAnswered parts the items that a person answered from the others.
func splitAnswered(entries []loop.Entry) (answered, others []loop.Entry) {
	for _, e := range entries {
		if e.Answer != "" {
			answered = append(answered, e)
		} else {
			others = append(others, e)
		}
	}
	return answered, others
}

// splitHomeless parts the items whose kind has no home yet from the others. The session gave them a
// kind and can do no more: like a question, they wait for a person, who chooses where such items go.
func splitHomeless(r *rules.Rules, entries []loop.Entry) (homeless, others []loop.Entry) {
	others = []loop.Entry{}
	for _, e := range entries {
		if k, ok := r.Kind(e.Kind); ok && k.Home == rules.HomeUndecided && e.Answer == "" {
			homeless = append(homeless, e)
		} else {
			others = append(others, e)
		}
	}
	return homeless, others
}

// notSaid leaves out the items that a reply names already, by id, by title, or in other words that
// share at least half of the title's: the person has them.
func notSaid(entries []loop.Entry, reply string) []loop.Entry {
	plain := func(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }
	reply = plain(reply)
	out := []loop.Entry{}
	for _, e := range entries {
		if !strings.Contains(reply, plain(e.Title)) && !hasWord(reply, plain(e.Ref)) && !reworded(reply, plain(e.Title)) {
			out = append(out, e)
		}
	}
	return out
}

// notTheirs leaves out what the person asked to have noted in the turn that ends, where the reply says that it
// is: they would read a second message about their own words. It stays unsorted, and the next session
// sees it. Their words are those where every longer word of the title is in what they said.
func notTheirs(entries []loop.Entry, said, reply string) []loop.Entry {
	named := func(e loop.Entry) bool { return len(notSaid([]loop.Entry{e}, reply)) == 0 }
	out := []loop.Entry{}
	for _, e := range entries {
		if e.Answer != "" || !named(e) || !theirWords(e.Title, said) {
			out = append(out, e)
		}
	}
	return out
}

// theirWords reports whether a title is made of what a person said: all its longer words, and three at least.
func theirWords(title, said string) bool {
	words := func(s string) map[string]bool {
		out := map[string]bool{}
		for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
			if len([]rune(w)) >= 4 {
				out[w] = true
			}
		}
		return out
	}
	of, in := words(title), words(said)
	for w := range of {
		if !in[w] {
			return false
		}
	}
	return len(of) >= 3
}

// reworded reports whether text holds at least half of the longer words of a title, and two at
// least. Only the start of a word counts, so that "order" is found in "orders" and "escape" in "unescaped".
func reworded(text, title string) bool {
	const long, start = 4, 5
	words := map[string]bool{}
	for _, w := range strings.FieldsFunc(title, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if r := []rune(w); len(r) >= long {
			words[string(r[:min(len(r), start)])] = true
		}
	}
	found := 0
	for w := range words {
		if strings.Contains(text, w) {
			found++
		}
	}
	return found >= 2 && 2*found >= len(words)
}

// hasWord reports whether text holds word with no letter or digit beside it: b-1 is not in b-12.
func hasWord(text, word string) bool {
	part := func(c byte) bool { return c >= '0' && c <= '9' || c >= 'a' && c <= 'z' }
	for from := 0; ; {
		i := strings.Index(text[from:], word)
		if i < 0 {
			return false
		}
		start, end := from+i, from+i+len(word)
		if (start == 0 || !part(text[start-1])) && (end == len(text) || !part(text[end])) {
			return true
		}
		from = start + 1
	}
}

// primeMine is `prime --mine`: what the session of the caller noted, and what to do with it.
func primeMine(c *Context, told bool) error {
	l, err := c.Loop()
	if err != nil {
		return err
	}
	if l == nil {
		return loopOff(c)
	}
	ask, err := l.Mine(c.Context())
	if err != nil {
		return err
	}
	if c.JSON {
		return c.PrintJSON(ask)
	}
	var parts []string
	if cfg, err := c.Config(); err == nil && cfg.DataDir != "" && oldTasksOpened(l, cfg) != nil {
		parts = append(parts, oldTasksLeft)
	}
	if !ask.Empty() {
		parts = append(parts, mineText(l.Rules, ask))
	}
	if told {
		parts = append(parts, toldText(l.Rules))
	}
	if len(parts) == 0 {
		c.Printf("this session left nothing in the buffer; %s lists what others left\n", brand.Cmd("sort"))
		return nil
	}
	if told || len(ask.Waiting)+len(ask.Proposed)+len(ask.Undecided) > 0 || mineAsksFirst(l.Rules, ask) != "" {
		parts = append(parts, askPerson(told || len(ask.Proposed) > 0 || mineAsksFirst(l.Rules, ask) != "", len(ask.Waiting) > 0))
	}
	cfg, err := c.Config()
	agent := err == nil && l.Who.Kind != api.KindPerson && l.Who.Session != "" && cfg.DataDir != ""
	offer := groomSayAgain(c, l.Who.Session)
	if offer == "" && agent {
		offer = othersLine(c, cfg) // one offer at a time
	}
	c.Printf("%s", strings.Join(append(parts, lastMessage()+offer), "\n"))
	if agent && !ask.Empty() {
		// The hook would name the same notes again, and the person would read a second message about them
		// (issue 318). If this fails, for want of the server, the hook asks as before.
		_ = l.Shown(c.Context())
	}
	if told && agent {
		// It looks back now, so the end of the turn does not ask for it again, and the person gets one
		// last message instead of two. How large the record of the session is, only a hook knows.
		loopAsked(cfg).Add(l.Who.Session, 0, c.Now())
	}
	return nil
}

// groomSayAgain is for a session that was told to offer a clean-up when it started. A session that
// looks back writes a last message after the one with the offer, and people read the last one:
// three of four sessions left the offer out of it (issue 228). It is no question, because a "yes" to the
// notes would then answer both.
func groomSayAgain(c *Context, session string) string {
	cfg, err := c.Config()
	if err != nil {
		return ""
	}
	t := loopTally(cfg).Read()
	if t.Offered.IsZero() || c.Now().Sub(t.Offered) > toldAgain || t.By != "" && session != "" && t.By != session {
		return ""
	}
	return "- If you offered them a clean-up in this session and they have not answered, say it again in one line before the notes, with the number and not as a question, such as: Your tracker has 40 open tasks; say \"clean up\" and I suggest what can go. A \"yes\" to the notes is none to this.\n"
}

// lastMessage is how the agent ends the turn. Many people read only the last message: it is what a
// notification shows (issue 239). An agent that had sent the answer already was told to shorten it, and
// left out what the person had asked for, such as a list to pass on (issue 411). So it comes whole, even
// where that makes it twice (docs/decisions/2026-12-28-the-last-message-holds-the-whole-answer.md).
func lastMessage() string {
	return "Then write the message that ends this turn. Many people read only that one, on a phone or in a notification, so it has to stand without the ones before it:\n" +
		"- It begins with what they asked for, not with the notes, and holds all of it: each number, name, date and link, what they have to know or decide, and a text, a list or a table that they are to use in full, ready to copy. " +
		"If you sent the answer already, send it again whole and leave nothing out. Never point to a message above. \"It is ready\" and \"as I said above\" are no answers. Whole does not mean long: no word more than the answer needs.\n" +
		"- A question that you asked them before and that is still open stands in it again, also one about an older note, with what they need in order to answer. An offer to update " + brand.Title + " does not.\n" +
		"- Then what became of the notes, in a sentence, and what waits for them. With nothing to say there, say nothing.\n" +
		"- No word about this command, about sorting or about looking back.\n" +
		"- Is there still something to do? Do it first. Then the next thing you write is the answer itself, and not a line that says it is coming: a turn can end with that line, and the person has nothing.\n"
}

// mineItems is how many items of each kind `prime --mine` lists.
const mineItems = 8

// mineText is what a session is told about what it left behind: which items, where their kinds go
// by the rules file, and the ways each can leave. It ends with what happens to what stays.
func mineText(r *rules.Rules, ask loop.Ask) string {
	var b strings.Builder
	items := func(entries []loop.Entry) {
		for _, e := range readFirst(entries, mineItems) {
			kind := ""
			if e.Kind != "" {
				kind = loopKindName(e.Kind) + " "
			}
			b.WriteString("  " + e.Ref + "  " + kind + title(e.Title) + "\n")
			if e.Answer != "" {
				b.WriteString("      " + mineAnswer(e) + "\n")
			}
		}
		if more := len(entries) - mineItems; more > 0 {
			b.WriteString(fmt.Sprintf("  +%d more\n", more))
		}
	}
	// one picks the word for one item or the word for several.
	one := func(n int, single, several string) string {
		if n == 1 {
			return single
		}
		return several
	}
	if n := len(ask.Sort); n > 0 {
		ref := ask.Sort[0].Ref
		say := func(when string, args ...string) {
			b.WriteString(when + ": " + brand.Cmd(append([]string{"sort", ref}, args...)...))
		}
		// What sends nothing is allowed by how the command begins (setup.sortRules).
		free := func(when, way string) { b.WriteString(when + ": " + brand.Cmd("sort", way, ref)) }
		b.WriteString(fmt.Sprintf("This session noted %s that %s not sorted yet. ", plural(n, "leftover", "leftovers"), one(n, "is", "are")))
		if answered, _ := splitAnswered(ask.Sort); len(answered) > 0 {
			b.WriteString("A person answered: tell them that you have it and what follows, and sort the item by it. " +
				"Work that this turn was not about waits: ask before you change a file for it. " +
				"A written decision does not wait. " + leftReplaced + " " + leftToYou + " ")
		}
		if r.Details == rules.DetailsEntry {
			b.WriteString("Sort each before you stop: do it, send it home, or drop it.\n")
			items(ask.Sort)
			free("Its work is finished, and not only noted", "--done")
			b.WriteString("\n")
			say("Worth keeping", "--send", "--kind", "KIND", "--owner", "NAME")
			b.WriteString(mineNeeds(r) + "\n")
			free("Not worth keeping", "--drop")
			b.WriteString("\nWhat a person asked you to note is not done by noting it.\n")
		} else {
			b.WriteString("Sort each before you stop, by its weight.\n")
			items(ask.Sort)
			free("Its work is finished, and not only noted", "--done")
			b.WriteString("\n")
			say("The person asked for it or decided it, or somebody who uses the project is hit, so it gets an entry of its own", "--send", "--kind", "KIND", "--owner", "NAME")
			b.WriteString(mineNeeds(r) + ".\n")
			b.WriteString("  Before that, search the project's tools for what it is for, under two or three names; " + brand.Cmd("sort", "--show", ref) + " shows only entries worded like it. " +
				"If one is for that already, add to it. If it is part of a larger one, say so with --part-of PLACE.\n")
			b.WriteString("  A find of an agent goes there only while fewer than 6 of them are open. Otherwise drop it, and say it first in your reply.\n")
			if r.Details == rules.DetailsQuiet {
				say("A detail that changes how a larger item is done", "--under", "PLACE")
				b.WriteString(" puts one line under that item (an address, or a document)\n")
				free("Anything else, and whatever you are in doubt about", "--drop")
			} else {
				free("A smaller detail, and whatever you are in doubt about", "--drop")
			}
			b.WriteString(". Name in your reply what you dropped, and each find of yours that went onto the list.\n")
			b.WriteString("What a person asked you to note is not done by noting it. What they decided or asked for is not yours alone to lower or drop: ask them. A task in the list that they have decided against you close, and ask nothing about it.\n")
		}
		b.WriteString(mineHomes(r, ask))
		b.WriteString(mineAsksFirst(r, ask))
		b.WriteString(brand.Cmd("sort") + " lists them with their reasons and the kinds there are.\n")
	}
	if n := len(ask.Waiting); n > 0 {
		b.WriteString(fmt.Sprintf("This session noted %s for a person.\n", plural(n, "question", "questions")))
		items(ask.Waiting)
	}
	if n := len(ask.Proposed); n > 0 {
		b.WriteString(fmt.Sprintf("This session prepared %s for a person's yes.\n", plural(n, "item", "items")))
		items(ask.Proposed)
	}
	if n := len(ask.Waiting) + len(ask.Proposed); n > 0 {
		b.WriteString("Put " + one(n, "it", "them") + " to the person in your reply, unless you did already.\n")
	}
	if len(ask.Sort) > 0 {
		b.WriteString("What is still unsorted when you stop shows in the next session's brief.\n")
	}
	return b.String()
}

// mineAnswerChars bounds an answer in the list; the item has it whole.
const mineAnswerChars = 300

// mineAnswer is what a person answered to an item. The session may not know it yet: they can have
// said it in another session, or on another computer.
func mineAnswer(e loop.Entry) string {
	who := cut(readPlain(e.Owner), 40)
	if who == "" {
		who = "a person"
	}
	return who + " answered: " + strconv.Quote(cut(readPlain(e.Answer), mineAnswerChars))
}

// mineNeeds names the kinds that a send has to say more about.
func mineNeeds(r *rules.Rules) string {
	var kinds []string
	for _, k := range r.Kinds {
		if k.NeedsDoneWhen() {
			kinds = append(kinds, k.Name)
		}
	}
	if len(kinds) == 0 {
		return ""
	}
	return " (" + strings.Join(kinds, ", ") + ": also --done-when TEXT)"
}

// mineAsksFirst says for which kinds a send only prepares the item, where one of the listed items
// is of such a kind or can still become one.
func mineAsksFirst(r *rules.Rules, ask loop.Ask) string {
	kinds := r.AsksFirst()
	concerned := false
	for _, e := range ask.Sort {
		k, ok := r.Kind(e.Kind)
		concerned = concerned || e.Approved == "" && (!ok || k.AskFirst)
	}
	if len(kinds) == 0 || !concerned {
		return ""
	}
	return "A person is asked first here (" + cut(strings.Join(kinds, ", "), 200) + "): for these, write " + brand.Cmd("sort", "--ask", "ID") + " in place of ID --send, which only prepares the item. " +
		"Put what you prepared to them in your reply.\n"
}

// mineKinds is how many kinds the text names the home of.
const mineKinds = 4

// mineHomes says where the kinds of the listed items go, and what to put to the person where
// that is not chosen yet.
func mineHomes(r *rules.Rules, ask loop.Ask) string {
	var b strings.Builder
	var goes []string
	seen := map[string]bool{}
	for _, e := range ask.Sort {
		k, ok := r.Kind(e.Kind)
		if !ok || seen[k.Name] || k.Home == rules.HomeUndecided {
			continue
		}
		seen[k.Name] = true
		if len(goes) < mineKinds {
			goes = append(goes, k.Name+": "+loopGoes(k))
		}
	}
	if len(goes) > 0 {
		b.WriteString("Where it goes: " + strings.Join(goes, "; ") + "\n")
	}
	for _, u := range ask.Undecided {
		b.WriteString("Nobody has chosen yet where " + u.Words + " go; until then they stay in the buffer.\n" + loopAsk(u))
	}
	return b.String()
}
