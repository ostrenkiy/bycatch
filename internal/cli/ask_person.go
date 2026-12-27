package cli

import (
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

// offerDue reports whether the session that starts now is to offer the person to go through what
// waits for them, and notes that it does.
func offerDue(c *Context, cfg *project.Config, s loop.State) bool {
	s = withoutFaults(s)
	if len(s.Waiting)+len(s.Proposed) == 0 || cfg.DataDir == "" || c.Env.Get(envCloud) != "" {
		return false
	}
	asked := loopAsked(cfg)
	last, _, ok := asked.Last(offerKey)
	since := c.Now().Sub(last)
	fresh := func(e loop.Entry) bool { return e.AskedAt.After(last) || e.NotedAt.After(last) }
	if !ok || since < offerRest || since < offerAgain && !slices.ContainsFunc(s.Waiting, fresh) && !slices.ContainsFunc(s.Proposed, fresh) {
		return false
	}
	return asked.Add(offerKey, 0, c.Now())
}

// waitsLine makes the session offer it.
func waitsLine(s loop.State) string {
	s = withoutFaults(s)
	n := len(s.Waiting) + len(s.Proposed)
	return fmt.Sprintf("Offer the person once, in one line after what they asked for, to go through what waits for them (%[1]s) here in the chat. Say in a few words what they are about, without ids: nobody goes through \"%[1]s\". If they want to, %[2]s says how.\n",
		plural(n, "note", "notes"), brand.Cmd("prime", "--overview"))
}

// withoutFaults leaves out what the person is reminded of by its title (remindLines).
func withoutFaults(s loop.State) loop.State {
	fault := func(e loop.Entry) bool { return loop.IsFault(e.Item) }
	s.Waiting = slices.DeleteFunc(slices.Clone(s.Waiting), fault)
	s.Proposed = slices.DeleteFunc(slices.Clone(s.Proposed), fault)
	return s
}

const (
	// remindMost is how many faults one reminder names.
	remindMost = 3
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
