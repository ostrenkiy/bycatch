package cli

import (
	"path/filepath"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// Every session is asked once what it tells the person and has not noted (hook_told.go). Asked at the end of
// a turn, or told to run a command there, an agent has to write once more, and people read the same answer
// twice (issue 411). So the question comes earlier, beside what the first tool of the session answers. The
// agent reads it and the person does not, and only one that has something to note runs a command
// (docs/decisions/2026-12-28-the-question-comes-before-the-answer.md).
//
// It comes with the first tool because nothing tells which one is the last. Most sessions use a handful, and
// change files with a shell, which can't be told from reading them. A session that grows long is reminded
// (hook_remind.go) and is asked at the end of a turn as before.

// handText is the question.
var handText = brand.Title + " asks once, for the moment before you write the person your answer: what would be lost if they never reply to it? " +
	"That is what nobody has carried out and is noted nowhere: what they asked for or decided, ideas and recommendations too where those were the job, and a problem that hits somebody who uses the project. " +
	"To mention it in the answer does not keep it. If there is something, or if a note of yours has no home yet, finish your work, run " + brand.Cmd("prime", "--mine", "--told") + " and do what it says, all before you write any answer. " +
	"If not, run nothing and say nothing about it. Then write the answer, once and whole.\n"

// handsOver reports whether the hook after a tool asks the question in a harness. In Codex it runs only after a
// change to a file, and there it has not been tried, so sessions there look back at the end.
func handsOver(harness string) bool { return harness == project.ActorClaudeCode }

// hookHand is the question where a session has not had it yet, or not for hours, or "".
func hookHand(c *Context, harness string, in hookInput) string {
	session, err := hookSession(in.SessionID)
	if err != nil || in.AgentID != "" || !handsOver(harness) {
		return ""
	}
	dir := in.Cwd
	if dir == "" {
		dir = c.Dir
	}
	cfg, err := c.ConfigAt(c.Path(dir))
	if err != nil || cfg.DataDir == "" || cfg.Off() {
		return ""
	}
	handed := loopHanded(cfg)
	last, _, ok := handed.Last(session)
	if !ok || !last.IsZero() && c.Now().Sub(last) < toldAgain {
		return ""
	}
	if last, _, ok = loopAsked(cfg).Last(session); !ok || !last.IsZero() && c.Now().Sub(last) < toldAgain {
		return "" // it was asked at the end of a turn, or looked back by itself
	}
	own := *cfg
	own.Meta = api.Meta{Actor: harness, Kind: api.KindAgent, Session: session}
	l, err := c.LoopAt(&own)
	if err != nil || l == nil || !l.Rules.AskTold {
		return ""
	}
	// Tools that ran side by side end side by side, and so do hooks that are installed twice.
	if !hookClaim(filepath.Join(cfg.DataDir, hookOnceDir, hookEventName("hand", harness, hookInput{SessionID: session}))) ||
		!handed.Add(session, toldRecordSize(in), c.Now()) {
		return ""
	}
	return handText
}

// handedLately reports whether a session had the question a short while ago, in hours and in work.
func handedLately(c *Context, cfg *project.Config, session string, record int64) bool {
	last, before, ok := loopHanded(cfg).Last(session)
	return ok && !last.IsZero() && c.Now().Sub(last) < toldAgain && record-before < toldRecord
}
