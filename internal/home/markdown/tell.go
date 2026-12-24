package markdown

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/ostrenkiy/tq/internal/home"
)

// Tell implements home.Teller: the entries of the file with the lines under each.
func (h *Home) Tell(ctx context.Context) ([]home.Told, []string, error) {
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

// dayOf is the day that opens a title, the zero time when it has none.
func dayOf(line string) time.Time {
	_, title, _ := strings.Cut(line, "**")
	if len(title) < len(time.DateOnly) {
		return time.Time{}
	}
	day, err := time.Parse(time.DateOnly, title[:len(time.DateOnly)])
	if err != nil {
		return time.Time{}
	}
	return day
}
