package cli

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/ostrenkiy/bycatch/internal/brand"
)

// A person who asks "Is Bycatch working?" gets a short answer, and a question about what was only
// told made the agent say it twice, and once note "Repair the setup" as an item. So a turn in which
// the agent did nothing but read through Bycatch ends without that question. It comes at the end of
// a later turn instead.
//
// "What comes first?" is such a question too. The agent looks into the code and runs the tests before it
// answers, so there the first command of the turn tells: work never began with the list of the notes
// (docs/decisions/2026-12-26-a-question-about-the-notes-is-answered-once.md).

// readingCommands only show something.
// add is beside them: "Note this" is a wish that the turn has carried out.
var readingCommands = []string{"check", "show", "prime", "ready", "digest", "version", "help", "add"}

// listingOptions are what may follow a command that lists what Bycatch holds. nil
// allows anything, and a list needs one of its words unless it has the empty one. A plain prime is left out:
// some projects have every session run it first.
var listingOptions = map[string][]string{
	"sort":   {"", "--all", "--json"},
	"prime":  {"--overview", "--caught"},
	"digest": nil,
	"ready":  nil,
}

// editingTools change a file.
var editingTools = []string{"Edit", "MultiEdit", "Write", "NotebookEdit"}

// readingAround is what may stand beside such a command in one line: a folder to go to before it, and a
// shorter output after it.
var readingAround = regexp.MustCompile(`^(cd|head|tail|cat|echo)( [^<>$` + "`" + `(]*)?$`)

// readingLine splits a line of a shell into its commands.
var readingLine = regexp.MustCompile(`\s*(?:&&|\|\||[;|\n])\s*`)

// recordPart is a part of a message in the record.
type recordPart struct {
	Type  string `json:"type"`
	Text  string `json:"text"`
	Name  string `json:"name"`
	Input struct {
		Command string `json:"command"`
	} `json:"input"`
}

// onlyAskedHere reports whether the last turn in a session's record was a question to Bycatch: it has a
// command that reads through Bycatch and no other work, or it began with the list of what Bycatch holds and
// edited no file. What a shell did to a file is not seen.
func onlyAskedHere(file string) bool {
	var turn askedTurn
	read := eachStep(file, func(string) { turn = askedTurn{began: true} }, func(command string, edits bool) { turn.did(command, edits) })
	return read && turn.askedHere()
}

// eachStep goes through the end of a session's record. It calls began with what the person says, and
// did for each tool that the agent uses: with the command of a shell, or "" for any other tool. It reads the
// formats of Claude Code and of Codex (hook_reading_codex.go); a record in another one has none of both.
func eachStep(file string, began func(said string), did func(command string, edits bool)) bool {
	if file == "" {
		return false
	}
	f, err := os.Open(file)
	if err != nil {
		return false
	}
	defer f.Close()
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() {
		return false
	} else if from := info.Size() - cleanupTail; from > 0 {
		if _, err := f.Seek(from, io.SeekStart); err != nil {
			return false
		}
	}
	lines := bufio.NewScanner(f)
	lines.Buffer(nil, cleanupTail+1)
	for lines.Scan() {
		var line struct {
			Type    string `json:"type"`
			Side    bool   `json:"isSidechain"`
			Meta    bool   `json:"isMeta"`
			Message struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
			Payload json.RawMessage `json:"payload"`
		}
		if json.Unmarshal(lines.Bytes(), &line) != nil || line.Side || line.Meta {
			continue
		}
		var parts []recordPart
		plain := json.Unmarshal(line.Message.Content, &parts) != nil
		switch line.Type {
		case "user":
			// What a tool answered is in a message of the user as well.
			if plain || !slices.ContainsFunc(parts, func(p recordPart) bool { return p.Type == "tool_result" }) {
				began(recordText(line.Message.Content, parts))
			}
		case "assistant":
			for _, p := range parts {
				if p.Type == "tool_use" && p.Name != "Skill" {
					did(p.Input.Command, slices.Contains(editingTools, p.Name))
				}
			}
		case "event_msg", "response_item":
			asks, said, steps := codexLine(line.Payload)
			if asks {
				began(said)
			}
			for _, s := range steps {
				did(s.command, s.edits)
			}
		}
	}
	return lines.Err() == nil
}

// recordText is the text of a message, which is one text or parts.
func recordText(content json.RawMessage, parts []recordPart) string {
	var text string
	if json.Unmarshal(content, &text) == nil {
		return text
	}
	var all []string
	for _, p := range parts {
		if p.Type == "text" {
			all = append(all, p.Text)
		}
	}
	return strings.Join(all, "\n")
}

// saidLast is what the person said at the start of the last turn in a session's record.
func saidLast(file string) (said string) {
	if !eachStep(file, func(text string) { said = text }, func(string, bool) {}) {
		return ""
	}
	return said
}

// askedTurn is what a turn in a record did so far. Only one that is there from its start counts.
type askedTurn struct {
	began, going        bool // the start is there, and a tool was used
	reads, other        bool // a command that reads through Bycatch, and anything else
	listedFirst, edited bool
}

// did takes in the use of a tool: the command of a shell, or "" for any other tool.
func (t *askedTurn) did(command string, edits bool) {
	if !t.going {
		t.going, t.listedFirst = true, listsHere(command)
	}
	t.edited = t.edited || edits
	if readsHere(command) {
		t.reads = true
	} else {
		t.other = true
	}
}

func (t *askedTurn) askedHere() bool {
	return t.began && (t.reads && !t.other || t.listedFirst && !t.edited)
}

// readsHere reports whether a line of a shell runs a reading command of Bycatch and nothing else that matters.
func readsHere(line string) bool {
	line = strings.ReplaceAll(line, "2>&1", "")
	found := false
	for _, one := range readingLine.Split(strings.TrimSpace(line), -1) {
		one = strings.TrimSpace(one)
		words := strings.Fields(one)
		switch {
		case one == "" || readingAround.MatchString(one):
		case len(words) > 1 && words[0] == brand.Name && slices.Contains(readingCommands, words[1]) && !strings.ContainsAny(one, "<>$`&"):
			found = true
		default:
			return false
		}
	}
	return found
}

// listsHere reports whether a line of a shell begins with a command that lists what Bycatch holds, after
// going to a folder at most.
func listsHere(line string) bool {
	for _, one := range readingLine.Split(strings.TrimSpace(strings.ReplaceAll(line, "2>&1", "")), -1) {
		words := strings.Fields(one)
		if len(words) == 0 || words[0] == "cd" {
			continue
		}
		if len(words) < 2 || words[0] != brand.Name {
			return false
		}
		options, ok := listingOptions[words[1]]
		if !ok || options == nil {
			return ok
		}
		if len(words) == 2 {
			return slices.Contains(options, "")
		}
		return slices.Contains(options, words[2])
	}
	return false
}
