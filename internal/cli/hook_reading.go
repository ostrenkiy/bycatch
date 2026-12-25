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

// readingCommands only show something.
var readingCommands = []string{"check", "show", "prime", "ready", "digest", "health", "version", "help"}

// readingAround is what may stand beside such a command in one line: a folder to go to before it, and a
// shorter output after it.
var readingAround = regexp.MustCompile(`^(cd|head|tail|cat|echo)( [^<>$` + "`" + `(]*)?$`)

// readingLine splits a line of a shell into its commands.
var readingLine = regexp.MustCompile(`\s*(?:&&|\|\||[;|\n])\s*`)

// recordPart is a part of a message in the record.
type recordPart struct {
	Type  string `json:"type"`
	Name  string `json:"name"`
	Input struct {
		Command string `json:"command"`
	} `json:"input"`
}

// onlyReadHere reports whether the last turn in a session's record has a command that reads through
// Bycatch and no other work. The format is Claude Code's; a record in another one is none.
func onlyReadHere(file string) bool {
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
	// Only a turn that is there from its start counts.
	began, reads, other := false, false, false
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
				began, reads, other = true, false, false
			}
		case "assistant":
			for _, p := range parts {
				switch {
				case p.Type != "tool_use" || p.Name == "Skill":
				case readsHere(p.Input.Command):
					reads = true
				default:
					other = true
				}
			}
		}
	}
	return lines.Err() == nil && began && reads && !other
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
