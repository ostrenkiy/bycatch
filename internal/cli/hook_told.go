package cli

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"regexp"
	"time"
	"unicode/utf8"

	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/loop"
	"github.com/ostrenkiy/bycatch/internal/project"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

// The question about what a session told the person and never noted. The rest of the stop hook asks
// about items in the buffer, so an idea that stands only in a reply or on a page is lost when the
// person does not answer (issue 109). Whether something of that kind is there only the agent can
// tell: looking for phrases such as "haven't filed" was tried and found nothing in new sessions.
// So the hook asks once in a session, and again when one goes on for hours, and the wording keeps
// the answer honest and short.

const (
	// toldReply is how long a last message is, in characters, that may name something.
	toldReply = 200
	// toldRecord is how large the record of a session is, in bytes, that did some work, however
	// short its last message. The number is a guess. A new session in an empty project has 0.3 MB in Claude Code, one with
	// real work more than 0.8 MB. A smaller record is looked through for a reply that went out
	// through a tool.
	toldRecord = 600_000
	// toldAgain is after how long a session that goes on is asked again (ostrenkiy, 2026-12-25). Only
	// what came since the last question counts then.
	toldAgain = 4 * time.Hour
)

// toldTool matches the tools of other programs that carry a message to a person, as in a thread
// of a Claude project: mcp__SERVER__post_message.
var toldTool = regexp.MustCompile(`(?i)^mcp__.*(send|post|reply|message|comment)`)

// toldLongEnough reports whether a reply is long enough to name something.
func toldLongEnough(text string) bool { return utf8.RuneCountInString(text) >= toldReply }

// toldThroughTool reports whether the record of a session holds, after its first bytes, a reply that
// went out through such a tool and is what is looked for. The format is Claude Code's, one JSON document to a line. A record in
// another format has none, and nothing of what is read is kept.
func toldThroughTool(file string, after int64, is func(string) bool) bool {
	f, err := os.Open(file)
	if err != nil {
		return false
	}
	defer f.Close()
	if _, err := f.Seek(max(after, 0), io.SeekStart); err != nil {
		return false
	}
	lines := bufio.NewScanner(f)
	lines.Buffer(nil, cleanupTail+1)
	for lines.Scan() {
		var line struct {
			Type    string `json:"type"`
			Message struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(lines.Bytes(), &line) != nil || line.Type != "assistant" {
			continue
		}
		var parts []struct {
			Type  string         `json:"type"`
			Name  string         `json:"name"`
			Input map[string]any `json:"input"`
		}
		if json.Unmarshal(line.Message.Content, &parts) != nil {
			continue
		}
		for _, p := range parts {
			if p.Type != "tool_use" || !toldTool.MatchString(p.Name) {
				continue
			}
			for _, v := range p.Input {
				if text, ok := v.(string); ok && is(text) {
					return true
				}
			}
		}
	}
	return false
}

// hookToldDue reports whether a session is to be asked now, for the
// first time or again, and notes that it is asked.
func hookToldDue(c *Context, cfg *project.Config, r *rules.Rules, session string, in hookInput) bool {
	if !r.AskTold || cfg.DataDir == "" {
		return false
	}
	asked := loopAsked(cfg)
	last, before, ok := asked.Last(session)
	again := !last.IsZero()
	if !ok || again && c.Now().Sub(last) < toldAgain {
		return false
	}
	record := toldRecordSize(in)
	if handedLately(c, cfg, session, record) {
		return false
	}
	if record < before {
		before = 0 // another file than the last time
	}
	if utf8.RuneCountInString(in.LastMessage) < toldReply && record-before < toldRecord &&
		(record == before || !toldThroughTool(in.Transcript, before, toldLongEnough)) {
		return false
	}
	return !onlyAskedHere(in.Transcript) && asked.Add(session, record, c.Now())
}

// hookToldSettled notes that a session looked back by itself, as if it had been asked now.
func hookToldSettled(c *Context, cfg *project.Config, r *rules.Rules, session string, in hookInput) {
	if r.AskTold && cfg.DataDir != "" {
		loopAsked(cfg).Add(session, toldRecordSize(in), c.Now())
	}
}

// toldRecordSize is how large the record of the session is, or 0 where there is none.
func toldRecordSize(in hookInput) int64 {
	if in.Transcript == "" {
		return 0
	}
	info, err := os.Stat(in.Transcript)
	if err != nil || !info.Mode().IsRegular() {
		return 0
	}
	return info.Size()
}

// toldText is how an agent looks back. `prime --mine --told` prints it, and the end of a turn names
// that command.
func toldText(r *rules.Rules) string {
	return "Look back at what you told the person here since you were last asked this, in your messages and on pages you wrote for them, and at what you are about to tell them. " +
		"What counts is what nobody has carried out: what they asked for, ideas and recommendations too where those were the job, and a problem that hits somebody who uses the project. It is lost if they do not answer.\n" +
		"An idea, a small flaw or a question that you only mentioned on the way does not count, unless work waits for the answer: saying it once was enough. A task in the list that they have decided against you close, and ask nothing about it. " +
		"Look only at what you know already and search for nothing new. How you worked, what you did not test and what is missing on this machine do not count, nor that files which " + brand.Title + " wrote are not committed yet. A question whose answer the task in hand needs is no leftover: their next message answers it. An offer to do more is one if it meets that measure, but not the offer to update " + brand.Title + ". What they said no to, or something close to it, is settled. That there is nothing is a normal answer.\n" +
		"What the person said about the project and stands only in a memory of your own is not noted yet. What is only about them or this computer stays there.\n" +
		"Note what is not noted yet, one item for what one change would settle: " + brand.Cmd("add", "TITLE", "--why", "REASON") + ", then " +
		brand.Cmd("sort", "--ask", "ID", "--kind", "KIND", "--owner", "NAME") + " (task: also --done-when TEXT). That files nothing: the item waits until the person says yes or no.\n" +
		toldFault(r) +
		"A limit on the work, such as \"only this\", \"nothing else\" or \"mention it, but don't fix it\", is about the project and not about notes: what you noticed beyond it is what to note. " +
		"Only if they told you to change nothing at all, or to write nothing down, note nothing. Say in one line of your reply what you would note, so that they can ask for it.\n" +
		"Begin REASON with your honest advice. \"Fault: \" for a problem that hits somebody who uses the project, and then in one sentence who is hit and how: it is the only thing the person is reminded of until they answer. \"Keep: \" for anything else if you would spend the time on it in their place. \"Leave out: \" if you said it for completeness, if it is a matter of taste, if nobody has the problem yet, " +
		"or if another item makes it needless. If everything says fault or keep, the advice is worth nothing.\n"
}

// toldFault sends what needs no yes to the list where nobody asked to say yes first, as an agent does that
// notes it in the middle of its work: what the person asked for themselves, and a clear fault
// (docs/decisions/2026-12-28-the-setting-decides-about-a-fault.md). A doubtful one is said and not kept,
// because one that waits comes up in chat after chat
// (docs/decisions/2026-12-28-nothing-in-doubt-waits.md). It is empty where the person says yes first, and
// where nobody has chosen a list yet: there it waits, and they are reminded.
func toldFault(r *rules.Rules) string {
	for _, k := range r.Kinds {
		if !k.NeedsDoneWhen() || k.AskFirst || k.Home == rules.HomeUndecided || k.Home == rules.HomeBuffer {
			continue
		}
		return "Two things go onto the task list without a yes, unless they are there: work that the person asked for themselves, and a fault that clearly hits somebody who uses the project, as long as fewer than 6 finds of agents are open. " +
			"For these run " + brand.Cmd("sort", "ID", "--send", "--kind", k.Name, "--owner", "NAME", "--done-when", "TEXT") + " instead, and say in your reply that it is on the list, and of a fault who is hit. " +
			"A fault that you doubt you say once in your reply and note nowhere.\n"
	}
	return ""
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
