package cli

import (
	"strings"

	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

// groomGuide says how to groom what a repository on the loop keeps. The person's own agent
// does it, because it takes judgment and Bycatch makes no model call. The text comes from here and
// not from the skill: the skill loads whenever a leftover is noted and has to fit a screen,
// this is read once, by the session that was asked, and an update of Bycatch brings a better one.
//
// Its order is what a trial by hand on a long list taught (issue 43): most of what could go was
// settled by one change around the project, repeats were few, and an earlier clean-up that gave
// items new owners had left them open.
func groomGuide(r *rules.Rules) string { return groomFill(r, groomSteps+groomAsk) }

// groomScheduled is the guide for a run that nobody watches: the same steps, and a proposal that
// waits in the inbox in place of an answer.
func groomScheduled(r *rules.Rules) string { return groomFill(r, groomSteps+groomLeave) }

func groomFill(r *rules.Rules, guide string) string {
	// One after the other, because the line on details names the command too.
	text := strings.Replace(guide, "{detail}", groomDetail(r.Details), 1)
	text = strings.ReplaceAll(text, "{cmd}", brand.Name)
	text = strings.ReplaceAll(text, "{name}", brand.Title)
	return strings.Replace(text, "{kinds}", loopIndent(groomPlaces(r), "  "), 1)
}

// groomPlaces is the table of kinds with the place of each: what there is to read.
func groomPlaces(r *rules.Rules) string {
	var t table
	for _, k := range r.Kinds {
		goes := loopGoes(k)
		if k.Home == rules.HomeBuffer || k.Home == rules.HomeUndecided {
			goes = "the inbox, listed by " + brand.Cmd("sort")
		}
		t.add(k.Name, goes)
	}
	return t.String()
}

// groomDetail is what becomes of an item that helps only at one spot, by the project's setting.
func groomDetail(details string) string {
	switch details {
	case rules.DetailsQuiet:
		return `  detail   it helps only somebody who works on that spot. One quiet line under the larger item:
           {cmd} add "TITLE" --why "REASON", then {cmd} sort ID --under PLACE`
	case rules.DetailsDrop:
		return `  over     also when it helps only somebody who works on that spot: this project drops small details`
	default:
		return `  stays    also when it helps only at one spot: this project gives small details an entry`
	}
}

const groomSteps = `Grooming turns what a project keeps into a few decisions for a person. You read and propose,
the person decides. {name} has not read these places, so this is no sign that they are in order.

where things are kept
{kinds}
1. Take what was asked for: a document, a topic, or everything. Read all of it, with your own tools.
   An earlier proposal can still wait for an answer: {cmd} sort lists it. Then show its message
   as it is, pass the answer on with {cmd} sort ID --answer TEXT --owner NAME, go on with step 7
   and the list it names, and end with {cmd} sort --done ID. Where
   {name} can read the tasks, {cmd} health says how old they are and names vague ones: places to
   look first, and no verdicts. Otherwise bring it the list with
   {cmd} health --from FILE: {cmd} health --help shows its form.
2. Then look for what changed around the project: a plan put off, a user gone, a part replaced. One
   such change can settle many items. The project's own documents often say it. Ask the person only
   what they do not say, and together with the proposal.
3. Give every item one of these results. There is no other, such as "dropped":
  stays    somebody should act on it, or it is still true and needed. Name the urgent ones
  changes  it stays, but its title, text, type or status is wrong. "to" says what is put right,
           and "was" what stands there now
  sleeps   it waits for something that can be looked up: a date, a release, another item. "to" says
           which, and it is written down there. If it says so already, or it is over, it stays
{detail}
  moves    it is of another kind and goes to the place of that kind: a task that only records
           what was decided is a decision, one that nobody has asked for yet is an idea
  folded   another item serves the same purpose. What only this one says moves there first
  over     the code, a change or a later decision shows it. Name which
   An item that nobody can understand stays, and the message asks what it means. Never ask about
   one that goes: "yes to all" would lose it. A request for help that nobody answered, and a wish
   that you would not build, are not over: they stay, or the person is asked about them in step 6.
   A new owner is not a result: it leaves the item as open as before.
   For a topic that stands in several places, search under two or three names and propose one main
   place, usually the one that others point to. The rest moves there and leaves a line behind.
4. Look into the code for every task: is it done already? Then check before you claim. Open the
   code or the decision for everything that is folded, over or urgent, and say what you did not
   check. A comment that says "solved" is no proof: look for the change. Neither is age: an old
   task that nothing shows to be over stays, and the note may ask about it.
   Then look for doubles, also when you read every item: {cmd} health --closest all
   names for each task the five worded most like it, and {cmd} health --from FILE --closest all
   does it for a list you brought. Read those five and fold what serves one purpose: words that
   look alike are no proof either.
5. Let {name} count. {cmd} groom --list > FILE writes what it can read, outside the repository.
   For a part add --only task, or other kinds of the table above, or inbox: never call "stays"
   what you have not read. Fill in "result", "to" and "why" on every line, and add such a line for
   each item from a place it did not read, with its address as "place"; the "# not read"
   lines name those. Run each {cmd} command on its own, not joined with others: a sandbox can let
   it through only then.
6. Join all that does not stay into at most seven changes, the most useful first: items that go for
   one reason. What a person decided or asked for is no part of a group: it gets a number of its
   own. Every item says in "change" which number it belongs to.
   At the end of FILE stands a line for each change, in plain words, in the person's language, and
   short, because it is read on a phone:
  {"change":1,"title":"Close what is built","why":"Such as #12.","lost":"nothing","proof":"code"}
  {"undo":"closed tasks can be opened again.","note":"Urgent and staying: refunds run twice (#31)."}
   "title" has 50 characters at most, "why" 130, "lost" 60, "undo" 90, "note" 220. "lost" is what
   nobody can find afterwards. "undo" says how it goes at the places above. "note" is for what is
   urgent, what you did not check and what only the person can say. With none of it, leave it out.
   A change that closes items says in "proof" what shows that they are over: "code" only where you
   opened the code or a merged change for every one, "decision" for a document or the person's own
   word, "comment" where only a comment says it, "none" where nothing shows it and you find that
   nobody needs them. Never put the last two into a change with proven ones: the message marks them,
   and "yes to all" leaves them out, so that the person answers each by its number.
`

// groomAsk ends the guide where a person is there to answer.
const groomAsk = `7. Run {cmd} groom --ask FILE until it prints a message, and send the person that message as it
   is, with nothing before or after it. Only its fixed words may be put into another language.
   Then wait. To "show 3" or "show all" answer with {cmd} groom --ask FILE --show 3, or all.

Change nothing before the person says yes, and then only what got a yes. No answer is no.
8. The person answers in their own words. "Yes to all but 3" is a yes to every other number that is
   proven: --yes "all but 3" in step 9, or --yes all, leaves out the others. Ask about those alone.
   "Later", a doubt or a question about a number is no yes to it. "Yes, but keep the login one": set
   that item to stays in FILE. Another wish for an item goes into FILE too. If you cannot tell what
   a number got, ask about that number alone, and go on with the others. "Clean up" while the
   message waits is no yes to anything: say in a line that it waits for their numbers.
9. {cmd} groom --count FILE --yes 1,2,4 says what may change now. Change that and nothing else.
- Before you change an item, look at it again. If it changed since you read it, leave it and say so.
- Edit in small steps and do not rewrite a document. Files you leave changed for the
  person to look at: no branch and no commit, unless they ask for one or the project's rules do.
- In a tracker, close and do not delete, and write on the item where it went and why.
- Before you change a text that nothing keeps an old version of, put all of it into "was".
- A decision keeps its words and its reason. Only a newer decision replaces it.
- Look for places that name what you closed or moved, and correct them.
10. Run it again with --applied, until it says "Done". Send the person that line, where a change
   for review is, and what is still open. Without it nobody knows whether something got lost.
To "take back 2", also in a later session: {cmd} groom --last shows how everything stood and what
to run once 2 is undone.
To have one prepared from time to time: {cmd} groom --every 7d, any other period, or off.
`

// groomLeave ends it for a scheduled run.
const groomLeave = `7. Nobody is there to answer, so change nothing, ask nothing, and leave the message in the inbox:
   run {cmd} groom --prepared FILE until it takes the list. If everything stays, there is nothing to
   ask: run {cmd} groom --count FILE --applied.
Then stop. The next session shows the person the message, and applies what gets a yes.
`
