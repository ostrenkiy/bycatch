package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/pflag"

	"github.com/ostrenkiy/tq/internal/api"
	"github.com/ostrenkiy/tq/internal/brand"
)

// The commands that change the backlog (add, claim, note, update, done, reopen, cancel,
// ask, answer) share two things, and this file holds both: the argument shapes that the
// accessors of Context do not cover, and the lines that say what a change brought about.
//
// A result is printed as one line for the change itself and, under it, one indented
// "label: fact" line for each consequence the core reports: a claim given back, a task
// parked, a problem raised for a person. Those lines have the shape of the "try:" lines
// that hints get, so a result reads as one block. Every consequence in a result has a
// line: one that is not printed is one the caller cannot act on.

// ---------------------------------------------------------------------------------------
// Arguments
// ---------------------------------------------------------------------------------------

// writeValues returns every value of a repeatable flag exactly as it was given, or nil.
//
// It does not go through Strs, which reads the list with pflag's GetStringArray: that
// encodes the values as one CSV line and decodes them again, and on the way a single
// empty value becomes no value at all. `--label ""` would then pass for a flag that was
// not given, and the mistake would go unreported.
func writeValues(c *Context, name string) []string {
	list, ok := c.flag(name).Value.(pflag.SliceValue)
	if !ok {
		panic(fmt.Sprintf("cli: command %q reads flag --%s as a list, but it is not repeatable", c.Cmd.Name, name))
	}
	values := list.GetSlice()
	if len(values) == 0 {
		return nil
	}
	return values
}

// writeIDs is IDs on the values as given: every value of a repeatable flag that holds
// ids, in canonical form. An empty value is an id that is missing, not a flag that was
// left out.
func writeIDs(c *Context, name string, prefix byte) []string {
	var out []string
	for _, v := range writeValues(c, name) {
		out = append(out, c.canonicalID(v, prefix, "--"+name))
	}
	return out
}

// writeTexts returns the values of a repeatable flag that holds free text, such as
// --done-when. A lone "-" reads that text from stdin, as it does for every other text,
// and a blank value is refused: an empty criterion would still count as one.
func writeTexts(c *Context, name string) []string {
	var out []string
	for _, v := range writeValues(c, name) {
		switch {
		case v == "-":
			if v = c.stdinText("--" + name); v == "" {
				continue // stdinText has recorded why
			}
		case strings.TrimSpace(v) == "":
			c.Fail(usagef("--%s is empty", name).Hint("give --%s a text, or leave the flag out", name))
			continue
		}
		out = append(out, v)
	}
	return out
}

// writeWords returns the values of a repeatable flag that holds short values (labels,
// paths, keywords). A blank one is refused rather than stored as a tag nobody can name.
func writeWords(c *Context, name string) []string {
	values := writeValues(c, name)
	for _, v := range values {
		if strings.TrimSpace(v) == "" {
			c.Fail(usagef("--%s is empty", name).Hint("give --%s a value, or leave the flag out", name))
			return nil
		}
	}
	return values
}

// writePerson returns the name given with --for. The log records that name as the
// person who asked for the change, so a blank one is a mistake to stop for.
func writePerson(c *Context, name string) string {
	v := strings.TrimSpace(c.Str(name))
	if c.Has(name) && v == "" {
		c.Fail(usagef("--%s needs the name of a person", name))
	}
	return v
}

// writePriority returns --priority, which runs from 0 (most urgent) to 3.
func writePriority(c *Context) int {
	p := c.Int("priority")
	if p < 0 || p > 3 {
		c.Fail(usagef("--priority runs from 0 (most urgent) to 3, got %d", p))
		return 0
	}
	return p
}

// writeSwitch returns which one of several switches that exclude each other was given,
// or "" for none. what names the thing they choose between: "a note has one kind".
func writeSwitch(c *Context, what string, names ...string) string {
	var given []string
	for _, name := range names {
		if c.Has(name) && (c.flag(name).Value.Type() != "bool" || c.Bool(name)) {
			given = append(given, name)
		}
	}
	switch len(given) {
	case 0:
		return ""
	case 1:
		return given[0]
	}
	c.Fail(usagef("%s: --%s and --%s do not go together", what, given[0], given[1]).
		Hint("keep one of them"))
	return ""
}

// writeReason returns the one text that reopen and cancel take three ways: as an
// argument, with their own flag, or with each other's flag. A caller with no memory
// guesses each of these (DECISIONS, "Command surface"), so all three mean the same; the
// text given twice is refused, because one of the two would be dropped without a word.
func writeReason(c *Context, positional string, flags ...string) string {
	text, from := positional, ""
	if positional != "" {
		from = "an argument"
	}
	for _, name := range flags {
		if !c.Has(name) {
			continue
		}
		if from != "" {
			c.Fail(usagef("the text is given twice: as %s and as --%s", from, name).
				Hint("give it once"))
			return ""
		}
		text, from = c.Text(name), "--"+name
		if strings.TrimSpace(text) == "" {
			c.Fail(usagef("--%s is empty", name))
			return ""
		}
	}
	return text
}

// writeHintID is an id for a command shown in a hint: the one that was given or, when
// that did not parse, the letter the help uses for it.
func writeHintID(id string, prefix byte) string {
	if id == "" {
		return string(prefix)
	}
	return id
}

// ---------------------------------------------------------------------------------------
// Consequences
// ---------------------------------------------------------------------------------------

// writeFact prints one consequence under the line that reports the change itself:
// "  released: your claim on T-41 was given back".
func writeFact(c *Context, label, format string, args ...any) {
	c.Printf("  %s: %s\n", label, fmt.Sprintf(format, args...))
}

// writeRaised prints the problems the retry cap raised for a person (rule 6). The
// caller has to learn of it here: from now on the task is held and no session gets it.
func writeRaised(c *Context, raised []api.Question) {
	for _, q := range raised {
		held := ""
		if q.Task != "" {
			held = q.Task + " is held until a person answers"
		}
		writeFact(c, "raised", "%s", questionLine(q, held))
	}
}

// writeCheckFailed says that a change failed the completion check of a goal the session
// held, which gave that claim back (rule 5).
func writeCheckFailed(c *Context, goal string) {
	if goal != "" {
		writeFact(c, "check failed", "%s does not pass its completion check; your claim on it was released", goal)
	}
}

// writeName names a task in the line that reports a change: `T-41 "Fix flaky login
// test"`, the title cut as in a list.
func writeName(t api.TaskSummary) string {
	if t.Title == "" {
		return t.ID
	}
	return t.ID + " " + title(t.Title)
}

// writeNow says in which state a change left a task: ", now ready".
func writeNow(t api.TaskSummary) string {
	if t.State == "" {
		return ""
	}
	return ", now " + t.State
}

// writeEmptyResult is the error for an answer that does not say what was done. The
// contract rules it out, so it is a bug or a server of another version; printing a
// success for it would be a guess. It holds with --json too: the exit code is what
// scripts branch on, and it has to mean the same in both forms.
func writeEmptyResult(op string) *api.Error {
	return api.Errorf(api.CodeInternal, "%s answered without saying what it did", op).
		Hint("with a server, compare %s on both machines; otherwise this is a bug in %s to report", brand.Cmd("version"), brand.Name)
}
