// Package record reads what a harness writes down of a session: a file with one JSON document to a
// line, in which what the person asked and what the agent said stand among much else. The harness
// deletes it after a while. The formats are the harnesses' own and nobody promises them, so whatever
// does not look as expected is passed over.
package record

import (
	"bytes"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ostrenkiy/bycatch/internal/project"
)

// maxRecord is how much of the end of a record is read. One answer of a tool can fill megabytes.
const maxRecord = 4 << 20

// enough is how long a message is, in characters, that says something by itself. After a "yes, go
// on" the one before it is taken.
const enough = 20

var sessionID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{7,127}$`)

// Find returns the record of a session on this machine, or "" where there is none.
func Find(env project.Env, session string) string {
	if !sessionID.MatchString(session) {
		return "" // it becomes part of a pattern
	}
	under := func(variable, usual string) string {
		if dir := env.Get(variable); dir != "" {
			return dir
		}
		if home := project.HomeDir(env); home != "" {
			return filepath.Join(home, usual)
		}
		return ""
	}
	for _, one := range []struct{ dir, pattern string }{
		{under("CLAUDE_CONFIG_DIR", ".claude"), "projects/*/" + session + ".jsonl"},
		{under("CODEX_HOME", ".codex"), "sessions/*/*/*/rollout-*-" + session + ".jsonl"},
	} {
		if one.dir == "" {
			continue
		}
		found, err := fs.Glob(os.DirFS(one.dir), one.pattern)
		if err == nil && len(found) > 0 {
			return filepath.Join(one.dir, filepath.FromSlash(found[len(found)-1]))
		}
	}
	return ""
}

// LastWords returns what the person asked last in a session and what the agent said last.
func LastWords(file string) (asked, said string) {
	if file == "" {
		return "", ""
	}
	info, err := os.Stat(file)
	if err != nil || !info.Mode().IsRegular() {
		return "", ""
	}
	f, err := os.Open(file)
	if err != nil {
		return "", ""
	}
	defer f.Close()
	from := max(0, info.Size()-maxRecord)
	data, err := io.ReadAll(io.NewSectionReader(f, from, maxRecord))
	if err != nil {
		return "", ""
	}
	lines := bytes.Split(data, []byte("\n"))
	if from > 0 {
		lines = lines[1:] // the rest of a line
	}
	short := ""
	for i := len(lines) - 1; i >= 0 && (asked == "" || said == ""); i-- {
		person, text := message(lines[i])
		text = strings.TrimSpace(text)
		switch {
		case text == "":
		case !person:
			if said == "" {
				said = text
			}
		case asked != "" || !typed(text):
		case utf8.RuneCountInString(text) >= enough:
			asked = text
		case short == "":
			short = text
		}
	}
	if asked == "" {
		asked = short
	}
	return asked, said
}

// added is what a harness puts into a message of the person, and what the person pasted into it: that
// is somebody else's text as a rule, and often a long one.
var added = regexp.MustCompile(`(?s)<system-reminder>.*?</system-reminder>|<artifact-view-context.*?</artifact-view-context>|<pasted_content.*?</pasted_content>`)

// typed reports whether a message can be a person's: what a harness writes in their name opens with
// a tag or in one of these ways.
func typed(text string) bool {
	return !strings.HasPrefix(text, "<") && !written(text)
}

// written reports whether a message opens as only a harness does.
func written(text string) bool {
	for _, start := range []string{"[Request interrupted", "Caveat: ", "This session is being continued from", "# AGENTS.md instructions", "Stop hook feedback"} {
		if strings.HasPrefix(text, start) {
			return true
		}
	}
	return false
}

// entry is a line of a record, of either harness.
type entry struct {
	Type string    `json:"type"`
	At   time.Time `json:"timestamp"`

	// Claude Code
	Meta      bool   `json:"isMeta"`
	Sidechain bool   `json:"isSidechain"`
	Compact   bool   `json:"isCompactSummary"`
	Session   string `json:"sessionId"`
	Dir       string `json:"cwd"`
	Branch    string `json:"gitBranch"`
	Message   struct {
		Model   string          `json:"model"`
		Content json.RawMessage `json:"content"`
	} `json:"message"`
	// What the person typed while the agent was working.
	Attachment struct {
		Type   string          `json:"type"`
		Mode   string          `json:"commandMode"`
		Prompt json.RawMessage `json:"prompt"`
	} `json:"attachment"`

	// Codex, which writes a message once for its screen and once as the model sees it
	Payload struct {
		Type    string          `json:"type"`
		Message string          `json:"message"`
		Role    string          `json:"role"`
		Content json.RawMessage `json:"content"`
		// Of the lines that say which session this is and where it works.
		ID  string `json:"id"`
		Dir string `json:"cwd"`
		Git struct {
			Branch string `json:"branch"`
		} `json:"git"`
		Source json.RawMessage `json:"source"`
	} `json:"payload"`
}

// message reads one line of a record: whether it is the person's or the agent's, and its text, which
// is empty for every other line.
func message(line []byte) (person bool, text string) {
	if !bytes.Contains(line, []byte(`"user"`)) && !bytes.Contains(line, []byte(`"assistant"`)) && !bytes.Contains(line, []byte(`_message"`)) {
		return false, "" // most of a record, and the largest lines
	}
	var l entry
	if json.Unmarshal(line, &l) != nil {
		return false, ""
	}
	switch l.Type {
	case "event_msg":
		switch l.Payload.Type {
		case "user_message":
			return true, added.ReplaceAllString(l.Payload.Message, "")
		case "agent_message":
			return false, l.Payload.Message
		}
	case "response_item":
		if l.Payload.Type == "message" && (l.Payload.Role == "user" || l.Payload.Role == "assistant") {
			return l.Payload.Role == "user", added.ReplaceAllString(texts(l.Payload.Content), "")
		}
	case "user", "assistant":
		if l.Meta || l.Sidechain || l.Compact || l.Message.Model == "<synthetic>" {
			return false, ""
		}
		return l.Type == "user", added.ReplaceAllString(texts(l.Message.Content), "")
	}
	return false, ""
}

// texts is the text of a message, which is a string or a list of parts.
func texts(content json.RawMessage) string {
	var text string
	if json.Unmarshal(content, &text) == nil {
		return text
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	json.Unmarshal(content, &parts)
	var all []string
	for _, p := range parts {
		switch p.Type {
		case "text", "input_text", "output_text":
			all = append(all, p.Text)
		}
	}
	return strings.Join(all, "\n")
}
