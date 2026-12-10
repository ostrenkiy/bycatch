package cli

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/ostrenkiy/tq/internal/brand"
)

// The size every help text has to fit: one screen.
const (
	helpLines   = 24
	helpColumns = 80
)

var envPlaceholder = regexp.MustCompile(`\{env:([A-Z0-9_]+)\}`)

// expand fills in the names that derive from the product name, which no string literal
// outside internal/brand may spell:
//
//	{cmd}        the command name
//	{env:NAME}   the environment variable with that suffix
//	{file}       the project file
//
// Help texts and other fixed prose are written with these placeholders.
func expand(s string) string {
	s = strings.ReplaceAll(s, "{cmd}", brand.Name)
	s = strings.ReplaceAll(s, "{file}", brand.ProjectFile())
	return envPlaceholder.ReplaceAllStringFunc(s, func(m string) string {
		return brand.Env(envPlaceholder.FindStringSubmatch(m)[1])
	})
}

// commandHelp is what `<command> --help` prints: the command's own text, then one line
// for the flags every command has.
func commandHelp(cmd *Command) string {
	text := strings.TrimRight(expand(cmd.Help), "\n") + "\n"
	if cmd.NoJSON {
		return text + "also: --help\n"
	}
	return text + "also: --json (prints one JSON document instead of text), --help\n"
}

// rootHelp lists every command with its one-line summary, on one screen.
func rootHelp() string {
	var b strings.Builder
	b.WriteString(brand.Name + ": " + brand.Tagline + "\n")
	b.WriteString("usage: " + brand.Cmd("<command>", "[arguments]", "[flags]") + "   (flags go anywhere after the command)\n")
	width := 0
	for _, cmd := range commands() {
		width = max(width, utf8.RuneCountInString(cmd.Name))
	}
	for _, cmd := range commands() {
		b.WriteString("  " + padRight(cmd.Name, width) + "  " + expand(cmd.Summary) + "\n")
	}
	var textOnly []string
	for _, cmd := range commands() {
		if cmd.NoJSON {
			textOnly = append(textOnly, cmd.Name)
		}
	}
	if len(textOnly) == 0 {
		b.WriteString("every command takes --help and --json")
	} else {
		b.WriteString("every command takes --help; all but " + strings.Join(textOnly, ", ") + " take --json")
	}
	b.WriteString(". Start with: " + brand.Cmd("prime") + "\n")
	return b.String()
}
