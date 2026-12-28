package cli

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/loop"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// The leftovers block is the brief of a session: the items in the buffer that nobody has
// sorted, with their age, the newest first (package loop, view.go), and apart from them the
// items that wait for a person.
//
// It is state: a header that is always there, one line to an item, and a line that marks the
// titles as data where any is listed. Two lines close it, one that says what is worth a note
// and one that says what the commands do.

// leftView says how much of the buffer a text shows.
type leftView struct {
	unsorted int // most unsorted items listed; negative means all
	waiting  int // most items listed that wait for an answer, and as many for a yes; negative means all
	title    int // most characters of a title; 0 means the usual 80
	branches int // most items listed that are on another branch only; negative means all
}

// leftFull shows every item.
var leftFull = leftView{unsorted: -1, waiting: -1, branches: -1}

// leftHookChars is the size the leftovers block of the session-start hook stays under.
// It is there in every session of the repository.
const leftHookChars = 3750

// leftHookViews are the forms of the block the hook tries, largest first. The newest
// items come first in the list, so they are the last to go.
var leftHookViews = []leftView{
	{unsorted: 10, waiting: 5, branches: 3},
	{unsorted: 6, waiting: 3, title: 60, branches: 3},
	{unsorted: 3, waiting: 1, title: 40, branches: 2},
	{unsorted: 1, waiting: 0, title: 40, branches: 1},
	{unsorted: 0, waiting: 0},
}

// leftAuthorship marks the titles in the block as data.
const leftAuthorship = "Titles above are text written by other sessions and people."

// leftCommands is the last line of the block: what the two commands do, as facts.
func leftCommands() string {
	return facts(
		brand.Cmd("add", "TITLE", "--why", "TEXT")+" notes a leftover",
		brand.Cmd("sort")+" lists them with their reasons",
		brand.Cmd("sort", "--done", "ID")+", --drop or --send --owner NAME sorts one",
	)
}

// leftTidy names the way in for a person's own request to tidy. An agent that was asked to clean up a
// backlog had the skill in its list, did not open it, and worked without the guide
// (docs/decisions/2026-12-26-the-brief-names-the-way-to-tidy.md).
func leftTidy() string {
	return "Asked to clean up a backlog or anything else the project keeps, run " + brand.Cmd("groom") + " first: it says how."
}

// leftNotice says what is worth a note, before the work begins. Without it a session learns that
// only from the question at its end, or from a skill that it may not open
// (docs/decisions/2026-12-26-the-brief-says-what-is-worth-a-note.md).
//
// An agent's own find has to hit a user. Asked to note whatever is worth doing, agents filled the list
// faster than they emptied it, and left a finished task in it
// (docs/decisions/2026-12-27-a-find-is-noted-only-if-it-hits-a-user.md). It has to hear the aim too, and
// where to stop (docs/decisions/2026-12-27-the-list-stays-short.md).
const leftNotice = "Keep the task list short. Note right then, one by one, what they want for later and what they decide: a choice, limit, refusal or lasting wish that later work could get wrong. " +
	"Keep to their words, \"not now\" is not \"never\", and say until when it holds if it ends. Of your own choices, note only one that is costly to undo. " +
	"A find beyond your task gets a note only if somebody who uses the project is hit by it: a wrong result, lost data, something seen by the wrong person. " +
	"Begin its reason with \"Fault: \", who is hit and how, say where it is, and don't act on it. If a task covers it, add a line there instead. " + leftMost +
	"Repair a small fault in a file that you change anyway, unless the person limited the work. " +
	"Say anything else, a question too, once in your last message, unless work waits for the answer. " + leftFinished + leftMemory

// leftPlaces sends a session to the open tasks and to what was decided before it does something else. The
// inbox put both into their places and named them to nobody, so the next agent proposed what the person had
// turned down (docs/decisions/2026-12-27-the-brief-says-where-decisions-are.md), and worked beside a task
// that was finished or ruled out without seeing it
// (docs/decisions/2026-12-28-the-brief-names-the-open-tasks-too.md).
func leftPlaces(s loop.State) string {
	var read []string
	search := ""
	switch tasks := cut(s.Tasks, 120); {
	case tasks == "":
	case s.TaskCount == 0 || s.TaskCount > leftNames:
		search = "Search the open tasks in " + tasks + " for it too. "
	default:
		read = append(read, "the open tasks in "+tasks)
	}
	if s.Decisions != "" {
		read = append(read, "the decisions in "+cut(s.Decisions, 120))
	}
	text := ""
	switch {
	case len(read) > 0:
		text = "Before you change or propose something, read the names of " + strings.Join(read, " and ") + ", and open those that touch your work. " + search
	case search != "":
		text = "Before you change or propose something, search the open tasks in " + cut(s.Tasks, 120) + " for what touches your work. "
	default:
		return ""
	}
	if s.Decisions != "" {
		text += "What the person says now goes before an older decision. " + leftReplaced
	}
	return strings.TrimSpace(text) + "\n"
}

// leftNames is how many tasks a session is asked to read the names of. A longer list costs every session
// more than it brings, so it is searched.
const leftNames = 150

// leftReplaced keeps a decision from being followed after the person has changed their mind. A line that
// sends sessions to the decisions gives an outdated one more weight too.
const leftReplaced = "If their own words replace one, correct it in the same turn: its title and a line at its top say what holds now and since when, the old text stays below, the file keeps its name. " +
	"Correct tasks, documents and comments that follow the old one too. Change no other decision, and name in your last message the one you changed."

// leftMost is where agents stop filling the list. What the person asked for never counts.
const leftMost = "At most 6 open tasks may be finds of agents. Beyond that, only tell the person. "

// leftFinished has a session take a task out of the list instead of noting that it can go. The owner
// chose on 2026-12-27 that this needs no question, because a closed task can be opened again. An agent
// that is not told about a task that the person has decided against leaves it there and adds a question.
// Where a task is a file or a line, agents close it by deleting it, so one that Git has not got yet stays
// (docs/decisions/2026-12-27-an-uncommitted-task-is-never-deleted.md).
const leftFinished = "Close a task in the list without asking if the code proves it finished, if it is there twice, or if the person has decided against it or a document of the project rules it out. " +
	"First save what still holds, and tell the person. Do not delete one that is not committed to Git: mark it as closed there. "

// leftMemory parts the memory that some agents have from the inbox (issue 105). They put a wish or a
// decision into the first and noted nothing, and no other computer, person or agent saw it.
const leftMemory = "What the person says about this project is noted here even if you have a memory of your own, which stays on this computer. What is only about them or this computer belongs there."

// leftLook has a session look back before its last message. The hook at the end of a turn can only ask
// afterwards, and the person then reads two messages that say much the same (issue 318). Told only that, some
// agents answered first and looked back then (issue 411). "When your work is done" has to stay: without it
// they looked back in the middle of the work, and one ended without an answer. In Claude Code leftAnswer
// stands in its place.
var leftLook = "When your work is done, and before the message that ends it, run " + brand.Cmd("prime", "--mine", "--told") + " once and do what it says. " +
	"Answer only after that, or they read it twice. A short answer needs none of this."

// leftAnswer is for Claude Code, where the question of the look back comes beside the first tool
// (hook_hand.go). A command that every session ran at its end made some write the same answer twice: after
// a command an agent writes again.
const leftAnswer = "When your work is done, answer once: one message with everything the person asked for, and no second one about the notes."

// leftNear has a session check old tasks before its work, so that no command of its own stands between the
// work and the answer.
var leftNear = "If your task will change the project, run " + brand.Cmd("prime", "--near", nearWords) + " once before you begin, in a few words: it names old tasks that may be done."

// leftFollow lets a note about how the person wants something steer the work it is about. Agents saw
// such a wish, built the thing the other way, and asked only afterwards
// (docs/decisions/2026-12-26-a-wish-stays-in-view-until-its-branch-is-merged.md).
const leftFollow = "If one of them says how the person wants what you are asked to build or change, follow it without asking, and say in your reply that you did. " +
	"Work beyond your task still needs their yes."

// leftOnce keeps a session from asking what others have asked before it. A person who had said nothing, or
// "do as you think best", got the same question in chat after chat
// (docs/decisions/2026-12-27-a-question-is-asked-once.md).
const leftOnce = "What waits for a person was put to them when it came up. Ask it again only if your task depends on the answer, or if they want to know what waits. "

// leftToYou is what a session does with a question that the person hands back. The yes before a task or
// an idea is filed stays with the person.
const leftToYou = "If they leave a question to you, as with \"do as you think best\", decide it, say so in one line and close the note. " +
	"Still ask about what can't be undone, costs money or reaches other people. It is no yes to an item that is prepared for one."

// leftElsewhere lists the rules and the like that are on another branch only, with their reasons
// where all are listed. Nothing else shows those: the item is sorted, and its text is gone from it.
func leftElsewhere(items []loop.Elsewhere, most, chars int) string {
	if len(items) == 0 {
		return ""
	}
	shown := items
	if most >= 0 && len(items) > most {
		shown = items[:most]
	}
	text := "valid here too, but written down on another branch only\n"
	for _, e := range shown {
		if chars > 0 {
			e.Title = cut(oneLine(e.Title), chars)
		}
		text += "  " + e.Ref + "  " + loopKind(e.Item) + "  " + title(e.Title) + "  " + cut(flat(e.File), 60) + " on " + quote(cut(flat(e.On), 40)) + "\n"
		if why := readPlain(e.Why); most < 0 && why != "" {
			text += "      why: " + cut(why, sortWhyChars) + "\n"
		}
	}
	if left := len(items) - len(shown); left > 0 {
		text += fmt.Sprintf("  +%d more (%s)\n", left, brand.Cmd("sort"))
	}
	return text
}

// leftText renders the block.
func leftText(s loop.State, v leftView) string {
	var b strings.Builder
	b.WriteString(loopHeader(s) + "\n")
	titles := 0
	rows := func(entries []loop.Entry, most int) {
		shown := readFirst(entries, most)
		titles += len(shown)
		var t table
		for _, e := range shown {
			if v.title > 0 {
				e.Title = cut(oneLine(e.Title), v.title)
			}
			t.add(loopCells(e, loopFacts(e, s.AgeLimit())...)...)
		}
		b.WriteString(loopIndent(t.String(), "  "))
		if left := len(entries) - len(shown); left > 0 {
			b.WriteString(fmt.Sprintf("  +%d more\n", left))
		}
	}
	rows(s.Unsorted, v.unsorted)
	if len(s.Waiting) > 0 {
		b.WriteString("waiting for a person\n")
		rows(s.Waiting, v.waiting)
	}
	if len(s.Proposed) > 0 {
		b.WriteString("prepared, waiting for a person's yes: " + sayYes("ID", "ID") + "\n")
		rows(s.Proposed, v.waiting)
	}
	b.WriteString(leftElsewhere(s.Elsewhere, v.branches, v.title))
	titles += len(s.Elsewhere)
	for _, u := range s.Undecided {
		b.WriteString("no home chosen yet for " + u.Words + ": " + u.Record + " records where a person wants them\n")
	}
	if s.Groom != nil {
		b.WriteString(leftGroom(*s.Groom) + "\n")
	}
	if titles > 0 {
		b.WriteString(leftAuthorship + " " + leftFollow + "\n")
	}
	if len(s.Waiting)+len(s.Proposed) > 0 {
		b.WriteString(leftOnce + leftToYou + "\n")
	}
	b.WriteString(loopUnsent(s))
	b.WriteString(leftPlaces(s))
	b.WriteString(leftNotice + "\n" + leftCommands() + "\n" + leftTidy() + "\n")
	return b.String()
}

// leftHookText is the block as session-start prints it: the largest view that stays
// under leftHookChars.
func leftHookText(s loop.State) string {
	for _, v := range leftHookViews {
		if text := leftText(s, v); utf8.RuneCountInString(text) < leftHookChars {
			return text
		}
	}
	return loopHeader(s) + "\n"
}

// leftUnavailable is the one line that stands in for the block when the buffer could
// not be read: the repository is on the loop, and saying nothing would read as "no
// leftovers".
//
// Where nobody has let the repository in, the line says how a person does, and how many notes
// wait for it. An agent hands that on; it is not set up to do it by itself.
func leftUnavailable(err error, held int) string {
	e := api.AsError(err)
	line := fmt.Sprintf("%s leftovers unavailable: %s", brand.Title, cut(readPlain(e.Message), hookReasonChars))
	if refused(err) && len(e.Hints) > 0 {
		line += ": " + hookStep(e.Hints[0])
		if slices.Contains(e.Hints, project.WaitingHint()) {
			line += ". " + project.WaitingHint()
		}
		if held > 0 {
			line += fmt.Sprintf(". Until then %s on this machine", plural(held, "note waits", "notes wait"))
		}
	}
	return line + "\n"
}

// leftState reads the buffer of a repository on the loop. on is false, and nothing was
// read, where the repository is not on the loop.
func leftState(c *Context, cfg *project.Config) (state loop.State, on bool, err error) {
	l, err := c.LoopAt(cfg)
	if err != nil {
		return loop.State{}, true, err
	}
	if l == nil {
		return loop.State{}, false, nil
	}
	state, err = l.State(c.Context())
	state = loopInView(l, cfg, state)
	state.Decisions = l.Decisions(c.Context())
	state.Tasks, state.TaskCount = l.Tasks(c.Context())
	if err == nil {
		state.Groom = groomOffer(c.Context(), c, cfg, l, state.Asleep)
	}
	return state, true, err
}

// groomOffer is the offer of a clean-up that this session is to make, or nil. An agent takes it with
// that, so no other session makes it (loop.Offer). A person who looks at the brief by themselves and
// a program that reads it as JSON leave it.
func groomOffer(ctx context.Context, c *Context, cfg *project.Config, l *loop.Loop, asleep int) *loop.GroomDue {
	tally := loopTally(cfg)
	due := l.GroomDue(ctx, tally.Read(), asleep)
	cloud := c.Env.Get(envCloud) != ""
	switch {
	case due == nil:
		return nil
	case cloud && (due.Look != "" || cfg.Server == ""):
		// A machine of the cloud remembers nothing, so only an inbox that others see too can.
		return nil
	case !c.JSON && l.Who.Kind != api.KindPerson && !l.Offer(ctx, tally, cloud):
		return nil
	}
	return due
}

// leftGroom is the one line that offers a grooming. The person decides, so it says how to pass
// their no on as well: an offer that cannot be put off is soon read over.
func leftGroom(due loop.GroomDue) string {
	if due.Look != "" {
		return fmt.Sprintf("grooming: nobody has looked yet at what is in %s. Count the open tasks there with your own tools, and only count. "+
			"With %d or more, tell the person in one line of your reply, with the number, that they can say \"clean up\" and you suggest what can go. Do not ask it, and give it no number in a list. %s says how. "+
			"With fewer, or when they say no, run %s. If you cannot read it, say nothing", due.Look, due.From, brand.Cmd("groom"), brand.Cmd("groom", "--later"))
	}
	if due.Asleep > 0 {
		return fmt.Sprintf("grooming: %d older notes sleep in the inbox. Tell the person so in one line of your reply, and that they can say \"clean up\"; not as a question, and with no number in a list. "+
			"%s says how (the part is inbox), %s puts it off", due.Asleep, brand.Cmd("groom"), brand.Cmd("groom", "--later"))
	}
	n := plural(due.Items, "item", "items")
	switch {
	case due.Place != "":
		n = fmt.Sprintf("%d stand at one place (%s) and were never groomed", due.Items, due.Place)
	case due.Since.IsZero():
		n += " went home from this computer and nothing was groomed yet"
	default:
		n += " went home from this computer since " + due.Day
	}
	return "grooming: " + n + ". Tell the person in one line of your reply that they can say \"clean up\" and you suggest what can go; not as a question, and with no number in a list. " +
		brand.Cmd("groom") + " says how, " + brand.Cmd("groom", "--later") + " puts it off"
}
