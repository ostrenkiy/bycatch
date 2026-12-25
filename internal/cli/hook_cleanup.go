package cli

import (
	"path/filepath"
	"regexp"

	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/loop"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// The message of a clean-up is the last thing a person reads in a turn: they answer it. Two things
// went wrong with that on a Mac. A question from the hook made the agent write once more, and it
// sent the changes again in its own words. And in one run of six the agent only said that the
// proposal is ready, so nobody saw it. So the commands that print such a message leave a mark. A
// turn that ends with the message ends without a question, and one that lost it is asked for it.

// cleanupOver is the mark of a turn that has ended, or of a clean-up that was answered.
const cleanupOver = 0

// loopShown is the list of the sessions on this machine that got the message of a clean-up. It has
// the form of asked.log. In place of a size stands how many list lines the message has, and one
// more: with a minus where the turn may as well end without it. No text is kept.
func loopShown(cfg *project.Config) loop.Asked {
	return loop.Asked{File: filepath.Join(project.StoreDir(cfg.DataDir, cfg.Project), "shown.log")}
}

// listLine is a line of a list as agents write one. A fixed word cannot be looked for, because the
// agent may put it into the person's language.
var listLine = regexp.MustCompile(`(?m)^[ \t>]*(\d+[.)]|[-*•])[ \t]+\S`)

func listLines(text string) int { return len(listLine.FindAllString(text, -1)) }

// cleanupPrinted notes that this session got a message for the person. needed says that they have
// to see it before the turn ends. Without the note the hook asks as after any other turn.
func cleanupPrinted(c *Context, text string, needed bool) {
	mark := int64(listLines(text)) + 1
	if !needed {
		mark = -mark
	}
	cleanupMark(c, mark)
}

// cleanupAnswered notes that the person has answered: nothing has to be shown any more.
func cleanupAnswered(c *Context) { cleanupMark(c, cleanupOver) }

func cleanupMark(c *Context, mark int64) {
	if cfg, err := c.Config(); err == nil && cfg.DataDir != "" && cfg.Meta.Session != "" {
		loopShown(cfg).Add(cfg.Meta.Session, mark, c.Now())
	}
}

// cleanupEnd is what the end of a turn has to know: whether the turn ends with the message of a
// clean-up, and whether it lacks one that the person has to see. It takes the mark away, so each
// message is asked for once.
func cleanupEnd(c *Context, cfg *project.Config, session string, in hookInput) (shown, lost bool) {
	if cfg.DataDir == "" {
		return false, false
	}
	marks := loopShown(cfg)
	_, mark, ok := marks.Last(session)
	if !ok || mark == cleanupOver || !marks.Add(session, cleanupOver, c.Now()) {
		return false, false
	}
	lines := int(max(mark, -mark)) - 1
	has := func(text string) bool { return listLines(text) >= lines }
	// An older harness does not say what the last message was. It is taken as shown then.
	if in.LastMessage == "" || lines == 0 || has(in.LastMessage) || toldThroughTool(in.Transcript, toldRecordSize(in)-cleanupTail, has) {
		return true, false
	}
	return false, mark > 0
}

// cleanupTail is how much of the end of a session's record is looked through for a message that
// went out through a tool.
const cleanupTail = 4 << 20

// cleanupLost is what the hook says then.
func cleanupLost(below string) string {
	where := ""
	if below != "" {
		where = " in " + below
	}
	return brand.Title + ": your reply does not have the clean-up in it, so nobody can answer it. Run `" +
		brand.Cmd("groom", "--ask", "FILE") + "`" + where + " again and send the message as it is, with nothing before or after it."
}

// notProposal leaves out the item of a prepared clean-up. The brief of the next session brings it
// up, and the run that prepared it has nobody to put it to.
func notProposal(entries []loop.Entry, ref string) []loop.Entry {
	out := []loop.Entry{}
	for _, e := range entries {
		if ref == "" || e.Ref != ref {
			out = append(out, e)
		}
	}
	return out
}
