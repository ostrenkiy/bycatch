package cli

import (
	"os"
	"unicode/utf8"

	"github.com/ostrenkiy/tq/internal/brand"
	"github.com/ostrenkiy/tq/internal/loop"
	"github.com/ostrenkiy/tq/internal/project"
	"github.com/ostrenkiy/tq/internal/rules"
)

// The question about what a session told the person and never noted. The rest of the stop hook asks
// about items in the buffer, so an idea that stands only in a reply or on a page is lost when the
// person does not answer (issue 109). Whether something of that kind is there only the agent can
// tell: looking for phrases such as "haven't filed" was tried and found nothing in new sessions.
// So the hook asks once in a session, and the wording keeps the answer honest and short.

const (
	// toldReply is how long a last message is, in characters, that may name something.
	toldReply = 200
	// toldRecord is how large the record of a session is, in bytes, that did some work, however
	// short its last message: some sessions talk to the person through a tool. Only the size is
	// looked at. A new session in an empty project has 0.3 MB in Claude Code, one with real work
	// more than 0.8 MB.
	toldRecord = 600_000
)

// hookToldDue reports whether a session is to be asked now, and notes that it is.
func hookToldDue(c *Context, cfg *project.Config, r *rules.Rules, session string, in hookInput) bool {
	if !r.AskTold || cfg.DataDir == "" {
		return false
	}
	if utf8.RuneCountInString(in.LastMessage) < toldReply {
		info, err := os.Stat(in.Transcript)
		if in.Transcript == "" || err != nil || !info.Mode().IsRegular() || info.Size() < toldRecord {
			return false
		}
	}
	asked := loopAsked(cfg)
	return !asked.Has(session) && asked.Add(session, c.Now())
}

// hookToldReason is the question.
func hookToldReason() string {
	return "One question, once in a session. Look back at what you told the person, in your messages and on pages you wrote for them. " +
		"An idea, a recommendation or a problem that nobody has carried out is lost if they do not answer, also when writing it down was the whole job.\n" +
		"Look only at what you said already and search for nothing new. How you worked, what you did not test and what is missing on this machine do not count. That there is nothing is a normal answer.\n" +
		"Note what is not noted yet, one item for what one change would settle: " + brand.Cmd("add", "TITLE", "--why", "REASON") + ", then " +
		brand.Cmd("sort", "ID", "--ask", "--kind", "KIND", "--owner", "NAME") + " (task: also --done-when TEXT). That files nothing and changes nothing in the project, so it needs nobody's yes, also where you were told to change nothing; the item waits until the person says yes or no.\n" +
		"Begin REASON with your honest advice. \"Keep: \" if you would spend the time on it in their place. \"Leave out: \" if you said it for completeness, if it is a matter of taste, if nobody has the problem yet, " +
		"or if another item makes it needless. If everything says keep, the advice is worth nothing.\n" +
		"End with a reply that stands on its own: in a sentence or two what you did, then what you prepared, by number, title and advice. If there was nothing to note, only the first."
}

// adviceFact is an agent's advice on a prepared item, as lists show it.
func adviceFact(e loop.Entry) string {
	if !e.Proposed() {
		return ""
	}
	if a := loop.Advice(e.Why); a != "" {
		return "advice: " + a
	}
	return ""
}
