package cli

import (
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/loop"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// An agent that wrote nothing to the person while it worked now and then begins its last message with "I'm
// writing up the result now", and the turn ends there. The person has nothing then (issue 419). It happens
// with and without Bycatch, and telling the agent beforehand did not stop it. The end of a turn is the one
// place where it can be seen, so the hook asks for the answer there, once.
//
// It must be sure: asked after a proper answer, the agent sends that a second time. A short message is no
// sign, because most short ones are right. Many good answers begin with such a line too, so what counts is
// that nothing follows it. The words are English; in another language nothing is asked
// (docs/decisions/2026-12-28-an-announced-answer-is-asked-for.md).

const (
	// endingWhole is how long a message is, in characters, that holds an answer whatever it says.
	endingWhole = 450
	// endingAfter is how much may follow the announcement.
	endingAfter = 200
	// endingAgain is how soon a turn that goes on at the hook's word is not asked again.
	endingAgain = 10 * time.Minute
)

// endingWords are the ways in which agents said that the answer is still to come.
var endingWords = regexp.MustCompile(`(?i)` + strings.Join([]string{
	`\b(now|just|only|am|i['’]m)\b[^.!?\n]{0,30}\bwriting (it |this |that |everything )?(all )?up\b`,
	`^writing (it |this |that |everything )?(all )?up\b[^.!?:\n]{0,30}\bnow\b`,
	`\b(answer|result|results|report|summary|reply)\b[^.!?\n]{0,25}\b((is|are) coming|coming (now|next|up)|(comes?|follows?) (now|next|shortly))\b`,
	`\bi['’]m\b[^.!?\n]{0,15}\b(writing|finishing|preparing|putting together|wrapping up)\b[^.!?\n]{0,20}\b(answer|results?|report|summary)\b`,
	`\bi['’]m\b[^.!?\n]{0,15}\b(doing|finishing|running) (a|one|the|my) (last|final|short|quick) (check|look)\b`,
	`\bnow (a|one|the) (last|final) (check|look)\b`,
	`\bi['’]m\b[^.!?\n]{0,90}\bbefore (i (report|answer|write)|reporting)\b`,
}, "|"))

// endingEarly reports whether a last message only says that the answer is coming.
func endingEarly(text string) bool {
	text = strings.TrimSpace(text)
	if utf8.RuneCountInString(text) > endingWhole {
		return false
	}
	all := endingWords.FindAllStringIndex(text, -1)
	if len(all) == 0 {
		return false
	}
	after := strings.TrimSpace(text[all[len(all)-1][1]:])
	return !strings.Contains(after, "\n") && utf8.RuneCountInString(after) <= endingAfter
}

// loopEnded remembers when a session was asked for an answer that it had only announced.
func loopEnded(cfg *project.Config) loop.Asked {
	return loop.Asked{File: filepath.Join(project.StoreDir(cfg.DataDir, cfg.Project), "ended.log")}
}

// hookEnding is what the hook says after such a message, or "". It has been seen in Claude Code only.
func hookEnding(c *Context, cfg *project.Config, harness string, in hookInput) string {
	if !handsOver(harness) || cfg.DataDir == "" || cfg.Off() || !endingEarly(in.LastMessage) {
		return ""
	}
	if r, err := rulesFor(cfg); err != nil || r == nil {
		return "" // Bycatch isn't used in this repository
	}
	session, err := hookSession(in.SessionID)
	if err != nil {
		return ""
	}
	ended := loopEnded(cfg)
	last, _, ok := ended.Last(session)
	if !ok || in.StopHookActive && !last.IsZero() && c.Now().Sub(last) < endingAgain {
		return ""
	}
	// In a thread of a Claude project the answer goes out through a tool, and this line reaches nobody.
	record := toldRecordSize(in)
	if toldThroughTool(in.Transcript, record-cleanupTail, toldLongEnough) || !ended.Add(session, record, c.Now()) {
		return ""
	}
	return brand.Title + ": the answer that you announced is missing. Write it now, whole, and don't announce it again. If you are waiting for something that still runs, say what it is."
}
