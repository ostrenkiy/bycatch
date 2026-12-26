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
1. Take what was asked for: a document, a topic, or everything, and read all of it. If an earlier
   proposal still waits ({cmd} sort lists it), show its message as it is, pass the answer on with
   {cmd} sort ID --answer TEXT --owner NAME, go on with step 6 and the list it names, and end with
   {cmd} sort --done ID.
2. Look for what changed around the project: a plan put off, a part replaced. One such change can
   settle many items. Ask the person only what the documents do not say, with the proposal.
3. Give every item one of these results:
  stays    somebody should act on it, or it is still true and needed
  changes  it stays, but its title, text, type or status is wrong. "to" says what is put right,
           and "was" what stands there now
  sleeps   it waits for a date, a release or another item. "to" says which, and it is written down
           there. If it says so already, or it is over, it stays
{detail}
  moves    it is of another kind and goes to the place of that kind
  folded   another item serves the same purpose. What only this one says moves there first
  over     the code, a change or a later decision shows it. Name which
   Open the code for every task: is it done already? A comment that says "solved" is no proof, and
   neither is age. Then look for doubles, also when you read every item: the same work can stand
   there in other words.
   What the person kept in an earlier clean-up stays, unless the reason written there is gone.
   What nobody can understand, a request for help without an answer and a wish that you would not
   build stay too, and the message asks about them. A new owner is not a result.
4. Let {name} count. {cmd} groom --list > FILE writes what it can read, outside the repository.
   For a part add --only task, or other kinds of the table, or inbox. Fill in "result", "to" and
   "why" on every line, and add a line for each item of the "# not read" places, with its address
   as "place". Run each {cmd} command on its own, not joined with others: a sandbox may stop it.
   Join all that does not stay into at most seven changes, the most useful first: items that go for
   one reason. What a person decided or asked for gets a number of its own. Every such item says in
   "change" which number it belongs to. Then add a line for each change, in plain words and in the
   person's language, short because it is read on a phone:
  {"change":1,"title":"Close what is built","why":"Such as #12.","lost":"nothing","proof":"code"}
  {"undo":"closed tasks can be opened again.","note":"Urgent and staying: refunds run twice (#31)."}
   "title" has 50 characters at most, "why" 130, "lost" 60, "undo" 90, "note" 220. "lost" is what
   nobody can find afterwards. "note" is for what is urgent, what you did not check and what only
   the person can say; leave it out if there is nothing.
   "proof" says what shows that closed items are over: "code" only where you opened it for every
   one, "decision" for a document or the person's word, "comment" where only a comment says it,
   "none" where nothing does. Keep the last two apart from proven ones: "yes to all" skips them.
`

// groomAsk ends the guide where a person is there to answer.
const groomAsk = `5. Run {cmd} groom --ask FILE until it prints a message, and send the person that message as it
   is, with nothing before or after it. Only its fixed words may be put into another language.
   Then wait. To "show 3" or "show all" answer with {cmd} groom --ask FILE --show 3, or all.

Change nothing before the person says yes, and then only what got a yes. No answer is no.
6. "Yes to all but 3" is a yes to every other number that is proven: --yes "all but 3" below, or
   --yes all, leaves out the others, and you ask about those alone. "Later", a doubt or a question
   is no yes to it. "Yes, but keep the login one": set that item to stays in FILE. If you cannot
   tell what a number got, ask about it and go on with the others. "Clean up" while the message
   waits is no yes to anything: say that it waits for their numbers.
7. {cmd} groom --count FILE --yes 1,2,4 says what may change now. Change that and nothing else.
- Look at each item again first. If it changed since you read it, leave it and say so.
- Files stay changed for the person to look at: no branch and no commit, unless they ask for one or
  the project's rules do. Edit in small steps.
- In a tracker, close and do not delete, and write on the item where it went and why.
- Before you change a text that nothing keeps an old version of, put all of it into "was".
- A decision keeps its words and its reason. Only a newer decision replaces it.
- Correct the places that name what you closed or moved.
8. Run it again with --applied, until it says "Done". Send the person that line, where a change
   for review is, and what is still open. Without it nobody knows whether something got lost.
9. Write a clear no on the item, with the reason if they gave one: "Kept on 2026-12-26: a customer
   uses it." The next clean-up then does not ask again. "Later" and no answer are not written down.
To "take back 2", also in a later session: {cmd} groom --last shows how everything stood and what
to run once 2 is undone.
To have one prepared from time to time: {cmd} groom --every 7d, any other period, or off.
`

// groomLeave ends it for a scheduled run.
const groomLeave = `5. Nobody is there to answer, so change nothing, ask nothing, and leave the message in the inbox:
   run {cmd} groom --prepared FILE until it takes the list. If everything stays, there is nothing to
   ask: run {cmd} groom --count FILE --applied.
Then stop. The next session shows the person the message, and applies what gets a yes.
`
