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
   An earlier proposal can still wait for an answer: {cmd} sort lists it. Then bring that one
   up, pass the answer on with {cmd} sort ID --answer TEXT --owner NAME, go on after step 6 with
   the list it names, and end with {cmd} sort ID --done. For tasks,
   {cmd} health names old, vague and repeated ones: places to look first, and no verdicts.
2. Then look for what changed around the project: a plan put off, a user gone, a part replaced. One
   such change can settle many items. The project's own documents often say it. Ask the person only
   what they do not say, and together with the proposal.
3. Give every item one of these results. There is no other, such as "dropped":
  stays    somebody should act on it, or it is still true and needed. Name the urgent ones
  changes  it stays, but its title, text, type or status is wrong. "to" says what is put right
  sleeps   it waits for something that can be looked up: a date, a release, another item. Write down
           what it waits for. If that has happened already, it stays
{detail}
  moves    it is of another kind and goes to the place of that kind: a task that only records
           what was decided is a decision, one that nobody has asked for yet is an idea
  folded   another item serves the same purpose. What only this one says moves there first
  over     the code, a change or a later decision shows it. Name which
   A new owner is not a result: it leaves the item as open as before.
   For a topic that stands in several places, search under two or three names and propose one main
   place, usually the one that others point to. The rest moves there and leaves a line behind.
4. Check before you claim. Open the code or the decision for everything that is folded, over or
   urgent, and say what you did not check. Titles that look alike are no proof.
5. Let {name} count. {cmd} groom --list > FILE writes what it can read, outside the repository.
   For a part add --only task, or other kinds of the table above, or inbox: never call "stays"
   what you have not read. Fill in "result", "to" and "why" on every line, add a line for each
   item from a place it did not read, and run {cmd} groom --count FILE until it adds up. Run each
   {cmd} command on its own, not joined with others: a sandbox can let it through only then.
`

// groomAsk ends the guide where a person is there to answer.
const groomAsk = `6. Show the person a proposal: what is urgent first, then the decisions. At most seven, one for a
   group, each with its size, the reason and examples, and the full list behind it. What a person
   decided or asked for is no part of a group: it gets a question of its own.
   End it with the line that --count printed. Without that line the proposal is not ready.

Change nothing before the person says yes, and then only what got a yes. No answer is no.
- Before you change an item, look at it again. If it changed since you read it, leave it and say so.
- Edit in small steps and do not rewrite a document. In files, make it one change to review.
- In a tracker, close and do not delete, and write on the item where it went and why.
- A decision keeps its words and its reason. Only a newer decision replaces it.
- Look for places that name what you closed or moved, and correct them.
- Set what got a no to stays in the file, and run {cmd} groom --count FILE --applied.
Then say in a line or two what moved, and how to undo it. End with the line that --applied printed:
without it nobody knows whether something got lost.
To have one prepared from time to time: {cmd} groom --every 7d, any other period, or off.
`

// groomLeave ends it for a scheduled run.
const groomLeave = `6. Nobody is there to answer, so change nothing, ask nothing, and leave the proposal in the inbox.
   Add it to the list as a line of its own, {"proposal": "..."}, with \n for each new line of the text,
   and run {cmd} groom --prepared FILE. It has 3,500 characters at most, and says what is urgent, then
   at most seven numbered decisions, one for a group, each with its size, the reason and an example,
   and last what you did not check and what only the person can say. What a person decided or asked
   for is no part of a group: it gets a question of its own.
Then stop. The next session shows the person the question, and applies what gets a yes.
`
