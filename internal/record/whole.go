package record

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ostrenkiy/bycatch/internal/project"
)

// This file reads whole records, for the look back: every message of the two sides with its time
// and place. LastAsked and Around need only the end of one, and read it from there.

// The harnesses whose records are known, by the names their sessions act under.
const (
	ClaudeCode = project.ActorClaudeCode
	Codex      = project.ActorCodex
)

// File is the record of one session.
type File struct {
	Path    string
	Harness string
	// Session is the id by the file's name. A record that says another one inside wins.
	Session string
	Changed time.Time
}

// Message is what one side said at one time.
type Message struct {
	At      time.Time
	Person  bool // otherwise the agent
	Text    string
	Session string
	// Dir is the directory the session worked in at that moment, and Branch its branch, where
	// the record says so.
	Dir, Branch string
}

// Place is a directory with records of one harness.
type Place struct{ Harness, Dir string }

// Places are the directories where the harnesses keep their records, whether or not they exist.
func Places(env project.Env) []Place {
	home := project.HomeDir(env)
	under := func(variable, name string) string {
		if dir := env.Get(variable); filepath.IsAbs(dir) {
			return dir
		}
		if !filepath.IsAbs(home) {
			return ""
		}
		return filepath.Join(home, name)
	}
	var out []Place
	if dir := under("CLAUDE_CONFIG_DIR", ".claude"); dir != "" {
		out = append(out, Place{ClaudeCode, filepath.Join(dir, "projects")})
	}
	if dir := under("CODEX_HOME", ".codex"); dir != "" {
		out = append(out, Place{Codex, filepath.Join(dir, "sessions")}, Place{Codex, filepath.Join(dir, "archived_sessions")})
	}
	return out
}

// Changed lists the records that were written to at or after a time, by path. Records of subagents
// are left out: what they found is in the words of the session that sent them. unread counts what
// is there and could not be looked at.
func Changed(places []Place, since time.Time) (files []File, unread int) {
	for _, p := range places {
		// The directory itself may be a link to another disk. Inside, links are not followed.
		root, err := filepath.EvalSymlinks(p.Dir)
		if err != nil {
			if !errors.Is(err, fs.ErrNotExist) {
				unread++
			}
			continue
		}
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			switch {
			case err != nil:
				unread++
				if d != nil && d.IsDir() {
					return fs.SkipDir
				}
				return nil
			case d.IsDir():
				if p.Harness == ClaudeCode && d.Name() == "subagents" {
					return fs.SkipDir
				}
				return nil
			case !d.Type().IsRegular() || filepath.Ext(path) != ".jsonl" || strings.HasPrefix(d.Name(), "agent-"):
				return nil
			}
			info, err := d.Info()
			if err != nil {
				unread++
				return nil
			}
			if info.ModTime().Before(since) {
				return nil
			}
			files = append(files, File{Path: path, Harness: p.Harness, Session: sessionOf(d.Name()), Changed: info.ModTime()})
			return nil
		})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files, unread
}

// sessionOf is the id in the name of a record: SESSION.jsonl in Claude Code, and
// rollout-TIME-SESSION.jsonl in Codex, where the id has the 36 characters of a UUID.
func sessionOf(name string) string {
	name = strings.TrimSuffix(name, ".jsonl")
	if strings.HasPrefix(name, "rollout-") && len(name) > 36 {
		return name[len(name)-36:]
	}
	return name
}

// maxLine bounds one line of a record. Longer ones hold pictures or the output of a tool.
const maxLine = 16 << 20

// Stop ends Read early without an error.
var Stop = errors.New("record: enough")

// Read hands over the messages of a record in the order they stand there. Only one line at a time
// is in memory.
func Read(f File, yield func(Message) error) error {
	file, err := os.Open(f.Path)
	if err != nil {
		return err
	}
	defer file.Close()
	next := (&codexReader{session: f.Session}).message
	if f.Harness == ClaudeCode {
		next = func(l *entry) Message { return claudeMessage(l, f.Session) }
	}
	r := bufio.NewReaderSize(file, 256<<10)
	for {
		line, err := readLine(r)
		var l entry
		if telling(line) && json.Unmarshal(line, &l) == nil {
			m := next(&l)
			if m.Text = strings.TrimSpace(m.Text); m.Text == "" {
				continue
			}
			if err := yield(m); err != nil {
				if errors.Is(err, Stop) {
					return nil
				}
				return err
			}
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// readLine returns the next line, or nothing in place of one that is too long.
func readLine(r *bufio.Reader) (line []byte, err error) {
	over := false
	for {
		part, err := r.ReadSlice('\n')
		if len(line)+len(part) > maxLine {
			line, over = nil, true
		}
		if !over {
			line = append(line, part...)
		}
		if err != bufio.ErrBufferFull {
			return bytes.TrimSpace(line), err
		}
	}
}

// telling reports whether a line can matter, without decoding it. Most of a record is output of
// tools, which Claude Code writes in the name of the user. A quote inside a text has a backslash
// before it, so a word between two bare quotes is one of the format.
func telling(line []byte) bool {
	if bytes.Contains(line, []byte(`"tool_result"`)) && !bytes.Contains(line, []byte(`"text"`)) {
		return false
	}
	for _, word := range []string{`"user"`, `"assistant"`, `"queued_command"`, `"session_meta"`, `"turn_context"`} {
		if bytes.Contains(line, []byte(word)) {
			return true
		}
	}
	return false
}

// claudeMessage is the message on a line of Claude Code, with no text where there is none.
func claudeMessage(l *entry, session string) Message {
	m := Message{At: l.At, Session: session, Dir: l.Dir, Branch: l.Branch}
	if l.Session != "" {
		m.Session = l.Session
	}
	if l.Meta || l.Sidechain || l.Compact || l.Message.Model == "<synthetic>" {
		return m
	}
	switch {
	case l.Type == "user":
		m.Person, m.Text = true, typedIn(texts(l.Message.Content))
	case l.Type == "assistant":
		m.Text = said(l.Message.Content)
	case l.Type == "attachment" && l.Attachment.Type == "queued_command" && (l.Attachment.Mode == "" || l.Attachment.Mode == "prompt"):
		m.Person, m.Text = true, typedIn(texts(l.Attachment.Prompt))
	}
	return m
}

// codexReader reads the lines of Codex. Where the session works stands in lines of its own. Of the
// two forms of a message it takes the one that the model sees, which older versions have as well.
type codexReader struct {
	session, dir, branch string
	begun, foreign       bool
}

func (r *codexReader) message(l *entry) Message {
	p := &l.Payload
	switch l.Type {
	case "session_meta":
		// A forked session repeats the lines of the one it came from. The first is its own.
		if r.begun {
			break
		}
		r.begun, r.dir, r.branch = true, p.Dir, p.Git.Branch
		if p.ID != "" {
			r.session = p.ID
		}
		// The source is a word for a session of a person, and an object that names the parent for
		// a subagent's.
		var source map[string]json.RawMessage
		if json.Unmarshal(p.Source, &source) == nil {
			_, sub := source["subagent"]
			_, internal := source["internal"]
			r.foreign = sub || internal
		}
	case "turn_context":
		if p.Dir != "" {
			r.dir = p.Dir
		}
	case "response_item":
		if r.foreign || p.Type != "message" {
			break
		}
		m := Message{At: l.At, Session: r.session, Dir: r.dir, Branch: r.branch}
		switch p.Role {
		case "user":
			m.Person, m.Text = true, typedIn(texts(p.Content))
		case "assistant":
			m.Text = texts(p.Content)
		}
		return m
	}
	return Message{}
}

// messageTool matches the tools of other programs that carry a message to a person, as in a thread
// of a Claude project (mcp__SERVER__post_message). There the reply is in the call.
var messageTool = regexp.MustCompile(`(?i)^mcp__.*(send|post|reply|message|comment)`)

// messageLength is from how many characters on a text in such a call counts as a reply. Shorter
// ones are names and ids.
const messageLength = 40

// said is what an agent told the person: its text, a plan it showed, and a reply through a tool.
func said(content json.RawMessage) string {
	out := []string{texts(content)}
	var blocks []struct {
		Type  string                     `json:"type"`
		Name  string                     `json:"name"`
		Input map[string]json.RawMessage `json:"input"`
	}
	if json.Unmarshal(content, &blocks) == nil {
		for _, b := range blocks {
			if b.Type != "tool_use" {
				continue
			}
			var fields []string
			switch {
			case b.Name == "ExitPlanMode":
				fields = []string{"plan"}
			case messageTool.MatchString(b.Name):
				fields = []string{"text", "message", "body", "content"}
			}
			for _, field := range fields {
				var text string
				if json.Unmarshal(b.Input[field], &text) == nil && utf8.RuneCountInString(text) >= messageLength {
					out = append(out, text)
					break
				}
			}
		}
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

// harnessTags are blocks that a harness puts into the messages of a person. What stands beside
// them was typed.
var harnessTags = func() (out []*regexp.Regexp) {
	for _, tag := range []string{
		"system-reminder", "system-note", "local-command-caveat", "local-command-stdout", "local-command-stderr",
		"command-message", "bash-input", "bash-stdout", "bash-stderr", "task-notification", "user-prompt-submit-hook",
		"ide_opened_file", "ide_selection", "ide_diagnostics", "artifact-view-context", "session-context",
		"environment_context", "user_instructions", "environments_instructions", "apps_instructions", "catalog_apps_instructions",
		"skills_instructions", "plugins_instructions", "permissions instructions", "collaboration_mode", "multi_agent_mode",
		"context_window", "context_window_guidance", "tools", "INSTRUCTIONS", "skill", "turn_aborted", "subagent_notification",
	} {
		out = append(out, regexp.MustCompile(`(?s)<`+tag+`(?:\s[^>]*)?>.*?</`+tag+`>`))
	}
	return out
}()

var (
	commandName = regexp.MustCompile(`(?s)<command-(?:name|args)>(.*?)</command-(?:name|args)>\s*`)
	interrupted = regexp.MustCompile(`\[Request interrupted[^\]]*\]`)
)

// typedIn is what a person typed of a message in their name, or nothing where the harness wrote it.
func typedIn(text string) string {
	for _, tag := range harnessTags {
		text = tag.ReplaceAllString(text, "")
	}
	text = commandName.ReplaceAllString(text, "$1 ")
	text = strings.TrimSpace(interrupted.ReplaceAllString(text, ""))
	if written(text) {
		return ""
	}
	return text
}
