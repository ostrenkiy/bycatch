package cli

import "strings"

// Argument shapes that the accessors of Context do not cover.

// writeTexts returns the values of a repeatable flag that holds free text, such as
// --done-when. A lone "-" reads that text from stdin, as it does for every other text,
// and a blank value is refused: an empty criterion would still count as one.
func writeTexts(c *Context, name string) []string {
	var out []string
	for _, v := range c.Strs(name) {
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
	values := c.Strs(name)
	for _, v := range values {
		if strings.TrimSpace(v) == "" {
			c.Fail(usagef("--%s is empty", name).Hint("give --%s a value, or leave the flag out", name))
			return nil
		}
	}
	return values
}
