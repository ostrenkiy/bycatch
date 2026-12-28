package cli

import (
	"cmp"

	"github.com/ostrenkiy/bycatch/internal/brand"
)

// What the brief says stands at the start of a session. After hours of work it is far away, and what
// the agent notices then goes unnoted. So the hook after a tool says it again in a few lines, each
// time that the record of the session has grown by a good piece. The agent reads it and the person
// does not.

// remindEvery is how much the record of a session grows, in bytes, from one reminder to the next. A
// session of a few minutes gets none: with some real work a record has 0.8 MB (hook_told.go).
const remindEvery = 600_000

// hookFileRun prints the reminder, or the question of hook_hand.go, where one is due. It runs after every tool that read or changed a
// file, so it is quick, and says nothing about anything that goes wrong.
func hookFileRun(c *Context, harness string, in hookInput) {
	text := cmp.Or(hookRemind(c, in), hookHand(c, harness, in))
	if text == "" {
		return
	}
	doc, err := encodeJSON(map[string]any{"hookSpecificOutput": map[string]string{"hookEventName": "PostToolUse", "additionalContext": text}}, "")
	if err == nil {
		hookPrint(c, string(doc))
	}
}

// hookRemind is the reminder where one is due, or "". Who does not want to be asked what was only
// told (ask_told) is not reminded either.
func hookRemind(c *Context, in hookInput) string {
	session, err := hookSession(in.SessionID)
	if err != nil || in.AgentID != "" {
		return ""
	}
	size := toldRecordSize(in)
	if size < remindEvery {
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
	r, err := rulesFor(cfg)
	if err != nil || r == nil || !r.AskTold {
		return ""
	}
	reminded := loopReminded(cfg)
	_, before, ok := reminded.Last(session)
	if size < before {
		before = 0 // another file than the last time
	}
	if !ok || size-before < remindEvery || !reminded.Add(session, size, c.Now()) {
		return ""
	}
	return remindText
}

var remindText = brand.Title + ": this session has grown long. If the person wished or decided something, or you found a fault that hits somebody who uses the project, " +
	"and it is not part of your task and noted nowhere, note it now: " + brand.Cmd("add", "TITLE", "--why", "TEXT") + ". What the person asked for and the project's rules, from the start of the session on, still hold.\n"
