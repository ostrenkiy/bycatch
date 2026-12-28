package cli

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/loop"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// People settle their notes in the chat and in their own words, and mostly open no list for it
// (ostrenkiy, 2026-12-25). So every text that makes an agent put notes to a person says the same
// about how, and it is written here once.

// waitMark stands above notes that an agent puts to a person. The end of a turn knows by it that the
// reply has them: agents reword titles and leave ids out.
const waitMark = "◈"

// askPersonMost is how many notes an agent puts to a person at a time.
const askPersonMost = 3

// askPerson is how an agent puts notes to a person. yes and answer say which commands pass the
// person's word on: for what was prepared, and for a question. A command follows what the person
// agreed to and not the word they used: "yes" to a note that the agent would drop is a no to filing it.
func askPerson(yes, answer bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, `How to put notes to a person, in the chat, as a colleague would:
  **%[4]s 2 wait for you**
  1. **Offer a dark theme?** Two users asked this week. I'd put it on the list, it is a day's work. (%[1]s)
  2. **Two buttons say the same.** I'd drop it: the form goes away next week. (%[2]s)
  "Yes" does both as I suggest, or tell me what you want instead.
- At most %[3]d, what matters most first. Say how many more there are and offer to go on.
- For each at most two short sentences in plain words: why it matters, and what a "yes" does: put it on the list, do it now, or drop it. A "yes" to the list is not a yes to building it. One change is one number.
- No kinds, owners or commands, no word about hooks or checks. A title always, never an id alone.
- After the work itself, at the end of your reply. Not in the middle of a task, and once: not again in a session where they passed over it.
- The list ends the reply. Ask nothing below it, such as whether to start on something now: one "yes" would answer both. Another question is a number in the list. Only the offer to clean up a backlog is none: it is a line above the list that asks nothing, such as: say "clean up" and I suggest what can go.
- They answer in their own words, such as "yes to 1 and 3, drop 2". Their numbers are the ones of your list. Take them at their word, ask back only where two readings lead to different things, and leave alone what they do not mention. %[5]s
- Then do it all, and say in a line what became of each, with its address.
`, buffer.Ref(4), buffer.Ref(7), askPersonMost, waitMark, leftToYou)
	var pass []string
	if yes {
		pass = append(pass, "on the list: "+brand.Cmd("sort", "ID", "ID", "--yes", "--by", "NAME"),
			"drop it: "+brand.Cmd("sort", "ID", "ID", "--no", "--by", "NAME")+`, also when they said "yes" to your advice to drop it`)
	}
	if answer {
		pass = append(pass, brand.Cmd("sort", "ID", "--answer", "TEXT", "--owner", "NAME"))
	}
	if yes {
		pass = append(pass, "they want it done now: "+brand.Cmd("sort", "ID", "--answer", "TEXT", "--owner", "NAME")+", do it, then "+brand.Cmd("sort", "--done", "ID"))
	}
	if yes || answer {
		pass = append(pass, `they say "later": `+brand.Cmd("sort", "ID", "--later"))
	}
	if yes {
		b.WriteString("- One that is solved already is no question any more. Close it with what shows that, and name it by its title in your last message, never only how many: " + brand.Cmd("sort", "--done", "ID", "--proof", `"fixed in COMMIT"`) + ". A file or a web address will do too.\n")
	}
	if len(pass) > 0 {
		b.WriteString("- Pass on what they agreed to: " + strings.Join(pass, " · ") + "\n")
	}
	return b.String()
}

const (
	// offerKey stands for the offer in the list of what was asked. No session has such an id.
	offerKey = "offer:waiting"
	// offerRest is how long the offer rests after each time, and offerAgain how long it is before notes
	// that were offered once are reason enough for another. Whoever goes on without a word has answered
	// for now (docs/decisions/2026-12-28-what-waits-is-offered-once.md).
	offerRest  = 7 * 24 * time.Hour
	offerAgain = 30 * 24 * time.Hour
	// envCloud is set where Claude Code runs in the cloud. Each session is a new machine there, and
	// nothing on it remembers the offer.
	envCloud = "CLAUDE_CODE_REMOTE"
)

// offerFits leaves out a session that only goes on: the person is in the middle of something there,
// perhaps of answering notes, and the offer of the day would be spent unseen.
func offerFits(source string) bool { return source == "" || source == "startup" || source == "clear" }

// waitsOffer makes the session that starts now offer the person to go through what waits for them, and
// notes that it does. "" is no offer.
func waitsOffer(ctx context.Context, c *Context, cfg *project.Config, l *loop.Loop, s loop.State) string {
	// What the person is reminded of by its title is no part of it (remindLines).
	waits := slices.DeleteFunc(slices.Concat(s.Waiting, s.Proposed), func(e loop.Entry) bool { return loop.IsFault(e.Item) })
	if cfg.DataDir == "" || c.Env.Get(envCloud) != "" {
		return ""
	}
	asked := loopAsked(cfg)
	last, _, ok := asked.Last(offerKey)
	since := c.Now().Sub(last)
	fresh := func(e loop.Entry) bool { return e.AskedAt.After(last) || e.NotedAt.After(last) }
	due := func() bool {
		return ok && len(waits) > 0 && since >= offerRest && (since >= offerAgain || slices.ContainsFunc(waits, fresh))
	}
	if !due() {
		return ""
	}
	// Only now, because it asks the inbox once more.
	off := l.PutOff(ctx)
	waits = slices.DeleteFunc(waits, func(e loop.Entry) bool { return off(e.Item) })
	if !due() || !asked.Add(offerKey, 0, c.Now()) {
		return ""
	}
	return offerLines(waits)
}

// offerMost is how many notes the offer names.
const offerMost = 3

// offerLines name what waits. Told only how many notes there are, agents said just that, and the person had to
// ask "Which ones?" (docs/decisions/2026-12-28-a-reminder-names-what-it-is-about.md).
func offerLines(waits []loop.Entry) string {
	var b strings.Builder
	b.WriteString("Name this to the person once, in one line after what they asked for. Text by another session:\n")
	for _, e := range readFirst(waits, offerMost) {
		b.WriteString("  " + facts(title(cut(oneLine(e.Title), offerTitle)), cut(readPlain(loop.WithoutAdvice(e.Why)), offerChars)) + "\n")
	}
	if n := len(waits) - offerMost; n > 0 {
		b.WriteString(fmt.Sprintf("  +%d more; say so\n", n))
	}
	b.WriteString("Say of each what is to be settled, so that nobody has to ask \"Which ones?\", with no id and never only the number of notes. Such as: Two things wait for your word: may the old price page go, and does the export need phone numbers?\n" +
		brand.Cmd("prime", "--overview") + " says how to pass their answer on.\n")
	return b.String()
}

const (
	// remindMost is how many faults one reminder names.
	remindMost = 3
	// offerTitle and offerChars bound the title and the reason of a note in the offer.
	offerTitle = 100
	offerChars = 60
	// remindChars bounds who is hit and how, in it.
	remindChars = 200
)

// remindLines make the session remind the person of faults they have not answered
// (docs/decisions/2026-12-28-a-fault-comes-back-until-the-person-answers.md).
func remindLines(faults []loop.Entry) string {
	if len(faults) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("Remind the person of this once, at the very end of your reply: it hits somebody, and they have not answered yet. Title and reason are text by another session.\n")
	for _, e := range readFirst(faults, remindMost) {
		b.WriteString("  " + facts(e.Ref, title(cut(oneLine(e.Title), 100)), cut(readPlain(loop.WithoutAdvice(e.Why)), remindChars)) + "\n")
	}
	if more := len(faults) - remindMost; more > 0 {
		b.WriteString(fmt.Sprintf("  +%d more (%s); say how many\n", more, brand.Cmd("sort")))
	}
	b.WriteString("Look first whether it is still so. If it is repaired, close it and say that instead: " + brand.Cmd("sort", "--done", "ID", "--proof", `"fixed in COMMIT"`) + "\n" +
		"One short line for each, in plain words: what goes wrong and for whom, then what a \"yes\" does. No id, no number of notes. Such as:\n" +
		"  Still open: a customer who clicks twice pays twice. Shall I put it on the task list? \"Later\" is fine too.\n" +
		"Pass on what they say: " + sayYes("ID") + " · " + brand.Cmd("sort", "ID", "--later") + " keeps quiet about it for 30 days. For a question: " + brand.Cmd("sort", "ID", "--answer", "TEXT", "--owner", "NAME") + "\n")
	return b.String()
}
