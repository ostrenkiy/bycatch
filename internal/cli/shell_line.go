package cli

import (
	"regexp"
	"strings"
)

// shellCommand is one command of a line for a shell.
type shellCommand struct {
	words []string // without their quotes
	into  []string // the files that its output goes to
}

// hereText is where a text for a command begins that stands in the lines after it.
var hereText = regexp.MustCompile(`<<-?[ \t]*['"]?(\w+)['"]?`)

// shellCommands takes a line for a shell apart, as far as it takes to see which programs it runs and which files their
// output goes to. What stands in quotes is text: a program that is started from inside double quotes is not seen.
// PowerShell is read in the same way, with an escape character of its own.
func shellCommands(line string, powershell bool) []shellCommand {
	escape := byte('\\')
	if powershell {
		escape = '`'
	}
	line = withoutHereTexts(line)

	const word, into, from = 0, 1, 2 // what the next word is
	var (
		all   []shellCommand
		now   shellCommand
		text  strings.Builder
		open  bool // a word has begun
		plain bool // and nothing of it stood in quotes
		next  = word
	)
	endWord := func() {
		if open {
			switch next {
			case into:
				now.into = append(now.into, text.String())
			case word:
				now.words = append(now.words, text.String())
			}
			next = word
		}
		text.Reset()
		open, plain = false, true
	}
	end := func() {
		endWord()
		if len(now.words)+len(now.into) > 0 {
			all = append(all, now)
		}
		now, next = shellCommand{}, word
	}
	plain = true
	for i := 0; i < len(line); i++ {
		c := line[i]
		switch {
		case c == escape && i+1 < len(line):
			i++
			if line[i] == '\r' && i+1 < len(line) && line[i+1] == '\n' {
				i++
			}
			if line[i] != '\n' {
				text.WriteByte(line[i])
				open = true
			}
		case c == '\'' || c == '"':
			open, plain = true, false
			for i++; i < len(line) && line[i] != c; i++ {
				// A Windows path keeps its backslashes in quotes.
				if c == '"' && line[i] == escape && i+1 < len(line) && strings.IndexByte("\"$`\\", line[i+1]) >= 0 {
					i++
				}
				text.WriteByte(line[i])
			}
		case c == ' ' || c == '\t' || c == '\r':
			endWord()
		case c == '#' && !open:
			for i+1 < len(line) && line[i+1] != '\n' {
				i++
			}
		case c == '&' && i+1 < len(line) && line[i+1] == '>':
			endWord() // the file of &>FILE follows
		case c == '>':
			if plain && strings.Trim(text.String(), "0123456789*") == "" {
				text.Reset() // the 2 of 2>
				open = false
			}
			endWord()
			for i+1 < len(line) && (line[i+1] == '>' || line[i+1] == '|') {
				i++
			}
			if i+1 < len(line) && line[i+1] == '&' {
				for i++; i+1 < len(line) && (line[i+1] >= '0' && line[i+1] <= '9' || line[i+1] == '-'); {
					i++
				}
				continue
			}
			next = into
		case c == '<':
			endWord()
			next = from
		case strings.IndexByte("\n;|&()`", c) >= 0:
			end()
		default:
			text.WriteByte(c)
			open = true
		}
	}
	end()
	return all
}

// withoutHereTexts takes out the texts that stand in the lines after a command, as in cat <<EOF.
func withoutHereTexts(line string) string {
	from := 0
	for {
		at := hereText.FindStringSubmatchIndex(line[from:])
		if at == nil {
			return line
		}
		word := line[from+at[2] : from+at[3]]
		from += at[1]
		begin := strings.IndexByte(line[from:], '\n')
		if begin < 0 {
			return line
		}
		begin += from
		ends := regexp.MustCompile(`(?m)^[ \t]*` + word + `\b`).FindStringIndex(line[begin+1:])
		if ends != nil {
			line = line[:begin+1] + line[begin+1+ends[1]:]
		}
	}
}
