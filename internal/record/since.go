package record

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"
	"time"
)

// asking matches a tool with which an agent puts a question to the person while it works. Their answer is the answer of
// a tool then: AskUserQuestion of Claude Code, request_user_input of Codex.
var asking = regexp.MustCompile(`(?i)ask|question|input|elicit|plan_?mode`)

// SilentSince reports whether a record shows that the person has said nothing in this session since a moment. It says so
// only when it is certain: the record is being written to, holds a message of theirs from before that moment, and nothing
// after it that could be a word of theirs. Whatever is not known counts as one.
func SilentSince(file string, since, now time.Time) bool {
	lines := tail(file)
	going := false
	for i := len(lines) - 1; i >= 0; i-- {
		if len(bytes.TrimSpace(lines[i])) == 0 {
			continue
		}
		var l entry
		if json.Unmarshal(lines[i], &l) != nil {
			return false
		}
		if l.summary() {
			return false // what was said before is not here
		}
		going = going || isNear(l.At, now)
		if !l.maybePerson(lines[i]) {
			continue
		}
		return going && !l.At.IsZero() && l.At.Before(since)
	}
	return false
}

// maybePerson reports whether a line can hold something that the person said, or a question to them.
func (l *entry) maybePerson(line []byte) bool {
	content := l.Message.Content
	switch l.Type {
	case "user":
		if l.Sidechain {
			return false
		}
		text := texts(content)
		if bytes.Contains(content, []byte(`"tool_result"`)) && text == "" {
			return false
		}
		return text == "" || strings.TrimSpace(besides.ReplaceAllString(text, "")) != ""
	case "attachment":
		return l.Attachment.Type == "queued_command"
	case "queue-operation":
		return true
	case "assistant":
		var parts []struct {
			Type string `json:"type"`
			Name string `json:"name"`
		}
		json.Unmarshal(content, &parts)
		for _, p := range parts {
			if p.Type == "tool_use" && !strings.HasPrefix(p.Name, "mcp__") && asking.MatchString(p.Name) {
				return true
			}
		}
	case "response_item", "event_msg":
		if l.Payload.Type == "message" && l.Payload.Role == "user" {
			text := texts(l.Payload.Content)
			return text == "" || strings.TrimSpace(besides.ReplaceAllString(text, "")) != ""
		}
		if l.Payload.Type == "user_message" || bytes.Contains(line, []byte(`"UserMessage"`)) {
			return true
		}
		var call struct {
			Payload struct {
				Name  string `json:"name"`
				Input string `json:"input"`
			} `json:"payload"`
		}
		json.Unmarshal(line, &call)
		return call.Payload.Name != "write_stdin" && asking.MatchString(call.Payload.Name) || strings.Contains(call.Payload.Input, "request_user_input")
	}
	return false
}
