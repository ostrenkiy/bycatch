package loop

import (
	"regexp"
	"slices"
	"strings"

	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/rank"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

// A rule that a session writes into a file of the repository has left the buffer, and is read by
// every session after it. That holds on its own branch. Until that branch is merged, a session on
// another one finds it neither in its brief nor in its files. So such an item stays in view there,
// by the copy that is kept of it (keep.go), and is gone from view once the file here has it.

// Elsewhere is an item that went into a file, which on the caller's branch does not have it yet.
type Elsewhere struct {
	buffer.Item
	File string `json:"file"` // in the repository
	On   string `json:"on"`   // the branch that has it
}

// elsewhere goes through the copies, newest first. in is what the buffer holds: a copy can have
// brought its item back a moment ago.
func (l *Loop) elsewhere(copies []buffer.Kept, in []buffer.Item) []Elsewhere {
	if l.Files == nil {
		return nil
	}
	var out []Elsewhere
	for _, k := range copies {
		it := k.Item
		if k.Back != "" || it.Sealed != "" || !l.Now.Before(k.Until) || it.Outcome != buffer.Placed && it.Outcome != buffer.Sent {
			continue
		}
		if kind, ok := l.Rules.Kind(it.Kind); !ok || toDo(kind) {
			continue
		}
		if slices.ContainsFunc(in, func(open buffer.Item) bool { return open.ID == it.ID }) {
			continue
		}
		file, ok := l.repositoryFile(it.Pointer)
		if !ok {
			continue
		}
		if branch, away := l.Files.Away(k.Trace, file, it.Origin.Branch, func(text string) bool { return says(text, it.Title) }); away {
			out = append(out, Elsewhere{Item: it, File: file, On: branch})
		}
	}
	slices.SortStableFunc(out, func(a, b Elsewhere) int { return b.SortedAt.Compare(a.SortedAt) })
	return out
}

// toDo reports whether items of a kind are something to do. Those bind nobody on another branch.
func toDo(k rules.Kind) bool { return k.NeedsDoneWhen() || k.Name == "idea" }

// says reports whether one passage of a text is about what a title says: it has at least half of
// the title's words, and two of them where there are as many. An agent seldom writes a rule into a
// file in the words of the note.
func says(text, title string) bool {
	words := rank.Words(title)
	if len(words) == 0 {
		return true // nothing to look for
	}
	least := max(min(2, len(words)), (len(words)+1)/2)
	for _, passage := range passages(text) {
		have, found := rank.Words(passage), 0
		for _, w := range words {
			if slices.Contains(have, w) {
				found++
			}
		}
		if found >= least {
			return true
		}
	}
	return false
}

var listItem = regexp.MustCompile(`^(?:[-*+]|\d+[.)])\s`)

// passages are the parts of a Markdown text that each say one thing: paragraphs, headings and
// items of a list. In a long list taken as one, the words of any title would be found.
func passages(text string) []string {
	var out []string
	var now []string
	end := func() {
		if len(now) > 0 {
			out = append(out, strings.Join(now, " "))
			now = nil
		}
	}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		heading := strings.HasPrefix(line, "#")
		if line == "" || heading || listItem.MatchString(line) {
			end()
		}
		if line != "" {
			now = append(now, line)
		}
		if heading {
			end()
		}
	}
	end()
	return out
}
