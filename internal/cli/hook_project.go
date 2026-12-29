package cli

import (
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/loop"
)

// In a project of Claude Code a coordinator hands work to threads, and nobody may be looking at a thread.
// A question that stands only there waits for days. So a thread names in its report what is to be decided, and
// the coordinator, who reads the report, puts it to the person. Every other chat has its person in it and
// gets not one word of this (docs/decisions/2026-12-29-threads-of-a-project-ask-through-the-coordinator.md).

// envThread is "1" in the sessions of a project. Claude Code does not document it. Without it, or with another
// value, a session is an ordinary chat and asks its person: asked in the wrong place is better than never.
const envThread = "CLAUDE_CODE_PROJECTS_SESSION"

// inThread reports whether the command runs in a thread of such a project.
func inThread(c *Context) bool { return c.Env.Get(envThread) == "1" }

// threadShape is how a report names what waits.
const threadShape = "\"For the person to decide: may the old price page go? I'd drop it, nobody links to it.\""

// threadStart is what the start of a session says there, and "" everywhere else. The sign is the same whether or not the person
// writes in the thread themselves, so the agent looks who it was.
func threadStart(c *Context) string {
	if !inThread(c) {
		return ""
	}
	return "This is a thread of a project. If its coordinator gave you the work, put no notes to the person here and wait for no yes: they may never open this thread. " +
		"Notes that need their word stay prepared. End your report with one line for each that you noted, at most " + plural(askPersonMost, "line", "lines") + ", with what is to be decided and what you advise, such as " + threadShape + " " +
		"The coordinator puts it to them. Send it no extra message for this. If the person writes to you in this thread themselves, ask and answer them here as in any chat.\n"
}

// threadAsk goes before the text on how to put notes to a person, and is "" outside a thread.
func threadAsk(c *Context) string {
	if !inThread(c) {
		return ""
	}
	return "This is a thread of a project. Did its coordinator give you the work, and has the person not written here themselves? Then leave out the list below, and end your report with one line for each note, at most " +
		plural(askPersonMost, "line", "lines") + ", such as " + threadShape + " The coordinator puts it to them, and the note waits until then. " + brand.Cmd("sort", "ID", "--yes") + " only passes on a yes that they gave.\n" +
		"Otherwise:\n"
}

// threadLater follows the answer to a note that was prepared, and is "" outside a thread.
func threadLater(c *Context, res loop.Result) string {
	if !res.Proposed || res.Already || !inThread(c) {
		return ""
	}
	return "  this is a thread of a project: if its coordinator gave you the work and the person has not written here themselves, no list here. Name it in one line at the end of your report instead, with what is to be decided and what you advise\n"
}

// unseenReply reports whether the reply of a turn can't be known: in a thread it goes out through a tool, and the hook gets
// neither the message nor the record of the session. What it lacks can't be told then, and a
// session that is sent back for it sends the person the same message twice.
func unseenReply(c *Context, in hookInput) bool {
	return inThread(c) && in.LastMessage == "" && in.Transcript == ""
}
