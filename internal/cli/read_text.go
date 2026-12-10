package cli

import (
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/ostrenkiy/tq/internal/api"
)

// The helpers in this file are shared by the commands that only read (prime, ready,
// groom, digest and the session-start hook). What those print is mostly text that other
// sessions and people wrote, shown next to facts the tool computed.

// readPlain puts free text that someone else wrote on one line and takes out control
// characters. A note, a lesson or an outcome is printed without quotes, so a line break
// in it could pass for the next line of the output and an escape sequence would reach
// the reader's terminal; titles and question texts are quoted instead, which escapes
// both.
func readPlain(s string) string {
	s = oneLine(s)
	if !strings.ContainsFunc(s, unicode.IsControl) {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\t':
			b.WriteByte(' ')
		case unicode.IsControl(r):
			// Dropped. What follows an escape character stays visible, which is enough
			// to tell that something was there.
		default:
			b.WriteRune(r)
		}
	}
	return strings.TrimSpace(b.String())
}

// readShowing is the tail of a section's count when fewer rows are listed than exist:
// "ready 14, showing 3".
func readShowing(shown, total int) string {
	if shown >= total {
		return ""
	}
	return fmt.Sprintf(", showing %d", shown)
}

// readFirst returns at most n of the rows; a negative n means all of them.
func readFirst[T any](rows []T, n int) []T {
	if n < 0 || n >= len(rows) {
		return rows
	}
	return rows[:n]
}

// readUnblocksShown is how many waiting tasks a queue line names before it counts.
const readUnblocksShown = 3

// readUnblocks says which live tasks wait on a task: "unblocks T-60", or with many,
// "unblocks T-60, T-61, T-62 +2".
func readUnblocks(ids []string) string {
	if len(ids) == 0 {
		return ""
	}
	if len(ids) <= readUnblocksShown {
		return "unblocks " + strings.Join(ids, ", ")
	}
	return fmt.Sprintf("unblocks %s +%d", strings.Join(ids[:readUnblocksShown], ", "), len(ids)-readUnblocksShown)
}

// readQueue counts live work by state on one line, zeros included, so that the line
// has the same shape whatever the backlog holds.
func readQueue(q api.QueueCounts) string {
	return facts(
		fmt.Sprintf("%d ready", q.Ready),
		fmt.Sprintf("%d active", q.Active),
		fmt.Sprintf("%d blocked", q.Blocked),
		fmt.Sprintf("%d waiting", q.Waiting),
		fmt.Sprintf("%d stuck", q.Stuck),
		plural(q.Goals, "goal", "goals"),
		fmt.Sprintf("%d without done-when", q.NoCriteria),
	)
}

// readQuestionFacts is what a list says after a question's text: the task it is about,
// how many live tasks wait on it, and, when now is given, its age.
func readQuestionFacts(q api.Question, now time.Time) []string {
	var out []string
	if q.Task != "" {
		out = append(out, "on "+q.Task)
	}
	if q.Blocks > 0 {
		out = append(out, fmt.Sprintf("blocks %d", q.Blocks))
	}
	if !now.IsZero() {
		out = append(out, age(now, q.AskedAt))
	}
	return out
}

// readOmitted names what a result left out to stay inside its budget, one phrase per
// kind of thing.
func readOmitted(o api.Omitted) []string {
	var out []string
	if o.Notes > 0 {
		out = append(out, plural(o.Notes, "note", "notes"))
	}
	if o.Lessons > 0 {
		out = append(out, plural(o.Lessons, "lesson", "lessons"))
	}
	if o.History > 0 {
		out = append(out, plural(o.History, "history line", "history lines"))
	}
	if o.Links > 0 {
		out = append(out, plural(o.Links, "linked task", "linked tasks"))
	}
	if o.WhyCut {
		out = append(out, "the end of a why text")
	}
	return out
}

// readAgeWords is an age for a reader who is a person: "3 days", "5 hours".
func readAgeWords(now, t time.Time) string {
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "under a minute"
	case d < time.Hour:
		return plural(int(d/time.Minute), "minute", "minutes")
	case d < 24*time.Hour:
		return plural(int(d/time.Hour), "hour", "hours")
	default:
		return plural(int(d/(24*time.Hour)), "day", "days")
	}
}

// readIndent puts prefix in front of every line of a block of text.
func readIndent(text, prefix string) string {
	if text == "" {
		return ""
	}
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight(prefix+line, " ")
	}
	return strings.Join(lines, "\n") + "\n"
}

// readLabels reads a repeatable label flag. A label is a routing tag: blank space
// around it is never meant, and an empty one cannot match anything.
func readLabels(c *Context, name string) []string {
	var out []string
	for _, v := range c.Strs(name) {
		label := strings.TrimSpace(v)
		if label == "" {
			c.Fail(api.Errorf(api.CodeUsage, "--%s is empty", name).
				Hint("name a label, as in --%s backend", name))
			return nil
		}
		out = append(out, label)
	}
	return out
}
