package cli

import (
	"encoding/json"
	"regexp"
	"strings"
)

// codexStep is the use of a tool in a record of Codex.
type codexStep struct {
	command string // of a shell, else ""
	edits   bool
	helper  bool // another agent was sent off
}

// codexCommand finds the commands in the JavaScript with which newer versions of Codex use their tools:
// tools.exec_command({cmd: "bycatch sort"}). One that is put together from parts is not found.
var codexCommand = regexp.MustCompile("\\bcmd[\"']?\\s*:\\s*(\"(?:[^\"\\\\]|\\\\.)*\"|'(?:[^'\\\\]|\\\\.)*'|`(?:[^`\\\\]|\\\\.)*`)")

// codexSkill matches a command that does nothing but open a skill, which Codex does with its shell.
var codexSkill = regexp.MustCompile(`^(cat|sed|head|Get-Content)\b[^;&|\n]*\bSKILL\.md\S*$`)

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
			Type    string       `json:"type"`
			Content []recordPart `json:"content"`
		} `json:"item"`
	}
	if json.Unmarshal(payload, &p) != nil {
		return false, "", nil
	}
	step := func(command string, edits bool) {
		if !codexSkill.MatchString(strings.TrimSpace(command)) {
			steps = append(steps, codexStep{command: command, edits: edits || strings.Contains(command, "apply_patch")})
		}
	}
	switch p.Type {
	case "user_message":
		return true, p.Message, nil
	case "item_completed":
		// The Codex app and newer versions keep what the person said like this, and write no user_message. The tools stand
		// in lines of their own there too.
		if p.Item.Type == "UserMessage" {
			return true, recordText(nil, p.Item.Content), nil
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
