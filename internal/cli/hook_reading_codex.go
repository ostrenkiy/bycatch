package cli

import (
	"encoding/json"
	"regexp"
	"runtime"
	"slices"
	"strings"
)

// codexStep is the use of a tool in a record of Codex.
type codexStep struct {
	command string // of a shell, else ""
	edits   bool
	helper  bool // another agent was sent off
	ran     bool // it is there because it ran, and not because the agent asked for it
	skill   bool // it only opened a skill, which counts as no work
}

// tool is the step as the other parts read it.
func (s codexStep) tool() toolStep {
	return toolStep{command: s.command, edits: s.edits, shell: s.command != "", powershell: runtime.GOOS == "windows", helper: s.helper}
}

// codexSteps gives the steps of a record to did. Newer versions of Codex write down twice what an agent does: the
// JavaScript that asks for it, in which a command can stand in a variable, and then each command that ran and each file
// that changed. So the first is held back until the turn is over, and what ran replaces it.
type codexSteps struct {
	held []codexStep
	did  func(toolStep)
}

func (c *codexSteps) take(steps []codexStep) {
	for _, s := range steps {
		switch {
		case s.helper:
			c.did(s.tool()) // what ran beside it does not replace it
		case s.ran && s.skill:
			c.held = nil
		case s.ran:
			c.held = nil
			c.did(s.tool())
		case !s.skill:
			c.held = append(c.held, s)
		}
	}
}

// over is the end of a turn. What is still held back stands in a version that does not write down what ran.
func (c *codexSteps) over() {
	for _, s := range c.held {
		c.did(s.tool())
	}
	c.held = nil
}

// codexQuiet are the items of a turn that are no use of a tool.
var codexQuiet = []string{"HookPrompt", "AgentMessage", "Plan", "Reasoning", "ContextCompaction", "Sleep"}

// codexCommand finds the commands in the JavaScript with which newer versions of Codex use their tools:
// tools.exec_command({cmd: "bycatch sort"}). One that is put together from parts is not found.
var codexCommand = regexp.MustCompile("\\bcmd[\"']?\\s*:\\s*(\"(?:[^\"\\\\]|\\\\.)*\"|'(?:[^'\\\\]|\\\\.)*'|`(?:[^`\\\\]|\\\\.)*`)")

// codexSkill matches a command that does nothing but open a skill, which Codex does with its shell.
var codexSkill = regexp.MustCompile(`^(cat|sed|head|Get-Content)\b[^;&|\n]*\bSKILL\.md[^;&|<>\n]*$`)

// codexLine reads what a line of Codex's record holds: whether the person says something there and what, and which tools
// the agent uses. Codex promises no format; what is not known counts as a tool that is no command.
func codexLine(payload json.RawMessage) (asks bool, said string, steps []codexStep) {
	var p struct {
		Type      string `json:"type"`
		Name      string `json:"name"`
		Message   string `json:"message"`
		Arguments string `json:"arguments"`
		Input     string `json:"input"`
		Action    struct {
			Command json.RawMessage `json:"command"`
		} `json:"action"`
		Item struct {
			Type    string          `json:"type"`
			Content json.RawMessage `json:"content"` // its parts are written in another way in other items
			Command json.RawMessage `json:"command"`
		} `json:"item"`
	}
	if json.Unmarshal(payload, &p) != nil {
		return false, "", nil
	}
	ran := false
	step := func(command string, edits bool) {
		steps = append(steps, codexStep{command: command, edits: edits || strings.Contains(command, "apply_patch"), ran: ran, skill: codexSkill.MatchString(strings.TrimSpace(command))})
	}
	switch p.Type {
	case "user_message":
		return true, p.Message, nil
	case "item_completed":
		// The Codex app and newer versions keep what the person said like this, and write no user_message.
		ran = true
		switch {
		case p.Item.Type == "UserMessage":
			var parts []recordPart
			json.Unmarshal(p.Item.Content, &parts)
			return true, recordText(nil, parts), nil
		case p.Item.Type == "CommandExecution":
			step(codexShell(p.Item.Command), false)
		case !slices.Contains(codexQuiet, p.Item.Type):
			step("", p.Item.Type == "FileChange")
		}
	case "function_call":
		if p.Name == "update_plan" || p.Name == "write_stdin" || p.Name == "wait" {
			return false, "", nil // nothing new is done with these
		}
		if p.Name == "spawn_agent" {
			return false, "", []codexStep{{helper: true}}
		}
		var in struct {
			Cmd     json.RawMessage `json:"cmd"`
			Command json.RawMessage `json:"command"`
		}
		json.Unmarshal([]byte(p.Arguments), &in)
		if len(in.Cmd) == 0 {
			in.Cmd = in.Command
		}
		step(codexShell(in.Cmd), p.Name == "apply_patch")
	case "local_shell_call":
		step(codexShell(p.Action.Command), false)
	case "custom_tool_call":
		found := codexCommand.FindAllStringSubmatch(p.Input, -1)
		edits := p.Name == "apply_patch" || strings.Contains(p.Input, "apply_patch")
		if strings.Contains(p.Input, "spawn_agent") {
			steps = append(steps, codexStep{helper: true})
		}
		if len(found) == 0 || edits {
			step("", edits)
		}
		for _, m := range found {
			step(codexUnquote(m[1]), false)
		}
	case "web_search_call", "tool_search_call", "image_generation_call":
		step("", false)
	}
	return false, "", steps
}

// codexShell is a command as Codex keeps it: a text, or a list such as ["bash", "-lc", "bycatch sort"].
func codexShell(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var words []string
	if json.Unmarshal(raw, &words) != nil || len(words) == 0 {
		return ""
	}
	if len(words) >= 3 && strings.HasPrefix(words[len(words)-2], "-") {
		return words[len(words)-1]
	}
	return strings.Join(words, " ")
}

// codexUnquote reads a text in JavaScript.
func codexUnquote(quoted string) string {
	inner := quoted[1 : len(quoted)-1]
	return strings.NewReplacer(`\\`, `\`, `\n`, "\n", `\t`, "\t", `\"`, `"`, `\'`, `'`, "\\`", "`").Replace(inner)
}
