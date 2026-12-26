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

// Find returns the record that a session is writing now on this machine, or "" where there is none.
// Claude Code keeps records by folder, so a session that went into a worktree has one in each folder,
// and the older one goes on lying there. The one that is written to counts, if the others rest. Where
// several were written to just now, nothing says which is the one, and there is none.
func Find(env project.Env, session string, now time.Time) string {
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
		if err != nil || len(found) == 0 {
			continue
		}
		if len(found) == 1 {
			return filepath.Join(one.dir, filepath.FromSlash(found[0]))
		}
		inUse := ""
		for _, name := range found {
			file := filepath.Join(one.dir, filepath.FromSlash(name))
			info, err := os.Stat(file)
			if err != nil {
				return ""
			}
			if !isNear(info.ModTime(), now) {
				continue
			}
			if inUse != "" {
				return ""
			}
			inUse = file
		}
		return inUse
	}
	return ""
}

// LastAsked returns what the person asked last in a session, however long ago that was. After a short
// "yes, go on" it is the message before. It is for finding what a session is about; what is kept
// with a note as the words around it comes from Around.
func LastAsked(file string) string {
	lines := tail(file)
	short := ""
	for i := len(lines) - 1; i >= 0; i-- {
		person, text := message(lines[i])
		text = strings.TrimSpace(text)
		switch {
		case text == "" || !person || !typed(text):
		case utf8.RuneCountInString(text) >= enough:
			return text
		case short == "":
			short = text
		}
	}
	return short
}

// near is how long ago the agent can have said what counts as said around now, and how long ago the
// record can have been written to last. One turn can go on for hours and through several subjects.
const near = 10 * time.Minute

func isNear(at, now time.Time) bool {
	d := now.Sub(at)
	return !at.IsZero() && d <= near && d >= -near
}

// Around returns what stands around this moment in a session that is going on: what the person asked
// in the message that the agent is working on, and what the agent said last on the way. Each is
// left empty unless its place is certain. So nothing is taken from before a summary, which takes
// the place of what was said until then, nor from before a message that is not plainly the person's:
// the agent then works on that one, and what they asked earlier is about something else.
func Around(file string, now time.Time) (asked, said string) {
	lines := tail(file)
	going := false // the record is being written to
	for i := len(lines) - 1; i >= 0; i-- {
		var l entry
		if json.Unmarshal(lines[i], &l) != nil {
			continue
		}
		if l.summary() {
			return "", said
		}
		going = going || isNear(l.At, now)
		if from, text := l.fromPerson(); from {
			if text = typedIn(added.ReplaceAllString(text, "")); going && !strings.HasPrefix(text, "<") {
				asked = text
			}
			return asked, said
		}
		if person, text := wordsOf(&l); !person && said == "" && isNear(l.At, now) {
			said = strings.TrimSpace(text)
		}
	}
	return "", said
}

// besides is what a harness writes in the person's name while the agent goes on with the same work.
var besides = regexp.MustCompile(`(?s)<system-reminder>.*?</system-reminder>|<environment_context>.*?</environment_context>|^\s*Stop hook feedback.*`)

// fromPerson reports whether a line gives the agent something new to work on in the name of the person,
// and its text as it stands there: it can be empty, as with a picture, or be written by a program.
func (l *entry) fromPerson() (from bool, text string) {
	content := l.Message.Content
	switch {
	case l.Type == "user" && !l.Meta && !l.Sidechain:
		if bytes.Contains(content, []byte(`"tool_result"`)) && texts(content) == "" {
			return false, ""
		}
	case l.Type == "attachment" && l.Attachment.Type == "queued_command" && (l.Attachment.Mode == "" || l.Attachment.Mode == "prompt"):
		content = l.Attachment.Prompt
	case l.Type == "response_item" && l.Payload.Type == "message" && l.Payload.Role == "user":
		content = l.Payload.Content
	case l.Type == "event_msg" && l.Payload.Type == "user_message":
		return true, l.Payload.Message
	default:
		return false, ""
	}
	text = texts(content)
	if text != "" && strings.TrimSpace(besides.ReplaceAllString(text, "")) == "" {
		return false, ""
	}
	return true, text
}

// tail is the end of a record, by lines.
func tail(file string) [][]byte {
	if file == "" {
		return nil
	}
	info, err := os.Stat(file)
	if err != nil || !info.Mode().IsRegular() {
		return nil
	}
	f, err := os.Open(file)
	if err != nil {
		return nil
	}
	defer f.Close()
	from := max(0, info.Size()-maxRecord)
	data, err := io.ReadAll(io.NewSectionReader(f, from, maxRecord))
	if err != nil {
		return nil
	}
	lines := bytes.Split(data, []byte("\n"))
	if from > 0 {
		lines = lines[1:] // the rest of a line
	}
	return lines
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
	Type    string    `json:"type"`
	Subtype string    `json:"subtype"`
	At      time.Time `json:"timestamp"`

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
	return wordsOf(&l)
}

// summary reports whether a harness puts a summary here in the place of what was said before.
func (l *entry) summary() bool {
	return l.Compact || l.Type == "system" && l.Subtype == "compact_boundary" ||
		l.Type == "compacted" || l.Type == "event_msg" && l.Payload.Type == "context_compacted"
}

// wordsOf is what message says, of a line that is read already.
func wordsOf(l *entry) (person bool, text string) {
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
