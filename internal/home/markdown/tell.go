package markdown

import (
	"context"
	"fmt"
	"path"
	"regexp"
	"strings"
	"time"

	"github.com/ostrenkiy/bycatch/internal/home"
)

// Tell implements home.Teller: the entries of the file with the lines under each, or the files of
// the folder.
func (h *Home) Tell(ctx context.Context) ([]home.Told, []string, error) {
	if folder, ok := h.folder(); ok {
		return h.tellFolder(ctx, folder)
	}
	entries, err := h.Entries(ctx)
	if err != nil || len(entries) == 0 {
		return []home.Told{}, nil, err
	}
	lines, unread, err := h.lines(ctx)
	if err != nil {
		return nil, nil, err
	}
	notes := []string{"a file does not say when an entry last changed: ages count from the day in its title"}
	if unread > 0 {
		notes = append(notes, fmt.Sprintf("%d lines look like items in a form that is not known, and were not checked", unread))
	}
	out := make([]home.Told, len(entries))
	for i, e := range entries {
		at := lineOf(e.Pointer) - 1
		if at < 0 || at >= len(lines) {
			return nil, nil, home.Unreached("the file changed while it was read").Hint("try again")
		}
		out[i] = home.Told{Entry: e, Created: dayOf(lines[at])}
		var text []string
		// The title may go on for a line or more; what stands behind it on its last line counts.
		head, rest := lines[at], at+1
		for !bold.MatchString(head) && rest < len(lines) {
			head += " " + strings.TrimSpace(lines[rest])
			rest++
		}
		if m := bold.FindStringIndex(head); m != nil {
			text = append(text, strings.TrimSpace(head[m[1]:]))
		}
		for _, l := range lines[rest:] {
			if strings.TrimSpace(l) != "" && !strings.HasPrefix(l, " ") && !strings.HasPrefix(l, "\t") {
				break // the next entry, a heading or a paragraph
			}
			text = append(text, strings.TrimSpace(l))
		}
		out[i].Text, out[i].Kind = home.Tail(strings.Join(text, "\n"))
	}
	return out, notes, nil
}

// ownedLine is the line under the title of an entry in a file of its own (fileOf).
var ownedLine = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2}) · Owner: `)

func (h *Home) tellFolder(ctx context.Context, folder string) ([]home.Told, []string, error) {
	root, err := h.open(ctx)
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()
	entries, unread, err := filesIn(ctx, root, folder)
	if err != nil {
		return nil, nil, err
	}
	var notes []string
	if len(entries) > 0 {
		notes = append(notes, "a file does not say when an entry last changed: ages count from the day in it or in its name")
	}
	if unread > 0 {
		notes = append(notes, fmt.Sprintf("%d files or folders in %s/ were not read, and may hold items too", unread, folder))
	}
	out := make([]home.Told, len(entries))
	for i, e := range entries {
		if err := home.Reachable(ctx); err != nil {
			return nil, nil, err
		}
		content, _, _, err := read(root, string(e.Pointer))
		if err != nil {
			return nil, nil, err
		}
		lines := split(content).lines
		if found := headings(lines); len(found) > 0 && found[0].text == e.Title {
			lines = lines[found[0].line+1:]
		}
		day := path.Base(string(e.Pointer))
		var text []string
		for _, l := range lines {
			if m := ownedLine.FindStringSubmatch(strings.TrimSpace(l)); m != nil {
				day = m[1]
				continue
			}
			text = append(text, l)
		}
		out[i] = home.Told{Entry: e, Created: dayAt(day)}
		out[i].Text, out[i].Kind = home.Tail(strings.Join(text, "\n"))
	}
	return out, notes, nil
}

// lines are the lines of the file, and how many of them Unread counts.
func (h *Home) lines(ctx context.Context) ([]string, int, error) {
	content, file, err := h.content(ctx)
	if err != nil {
		return nil, 0, err
	}
	all := split(content).lines
	_, unread := entriesOf(file, all)
	return all, unread, nil
}

func lineOf(p home.Pointer) int {
	n := 0
	fmt.Sscanf(string(p[strings.LastIndexByte(string(p), ':')+1:]), "%d", &n)
	return n
}

// dayOf is the day that opens a bold title, the zero time when it has none.
func dayOf(line string) time.Time {
	_, title, _ := strings.Cut(line, "**")
	return dayAt(title)
}

// dayAt is the day that a text begins with, the zero time when it begins with none.
func dayAt(text string) time.Time {
	if len(text) < len(time.DateOnly) {
		return time.Time{}
	}
	day, err := time.Parse(time.DateOnly, text[:len(time.DateOnly)])
	if err != nil {
		return time.Time{}
	}
	return day
}
