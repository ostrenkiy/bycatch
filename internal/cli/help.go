package cli

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/ostrenkiy/tq/internal/brand"
	"github.com/ostrenkiy/tq/internal/rules"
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
//	{rules}      the rules file
//
// Help texts and other fixed prose are written with these placeholders.
func expand(s string) string {
	s = strings.ReplaceAll(s, "{cmd}", brand.Name)
	s = strings.ReplaceAll(s, "{file}", brand.ProjectFile())
	s = strings.ReplaceAll(s, "{rules}", brand.RulesFile())
	return envPlaceholder.ReplaceAllStringFunc(s, func(m string) string {
		return brand.Env(envPlaceholder.FindStringSubmatch(m)[1])
	})
}

// commandHelp is what `<command> --help` prints: the command's own text, then one line
// for the flags every command has.
func commandHelp(cmd *Command) string { return helpText(cmd.Help) }

func helpText(help string) string {
	text := strings.TrimRight(expand(help), "\n") + "\n"
	return text + "also: --json (prints one JSON document instead of text), --help\n"
}

// helpHere is the help of a command where it is asked for: the loop's, unless this is a
// project that uses the tracker. Where there is no project yet the loop is what a new one
// gets. Only the configuration is read and whether the rules file is there: help opens no
// store, and it never fails.
func helpHere(c *Context) string {
	if c.Cmd.LoopHelp == "" {
		return commandHelp(c.Cmd)
	}
	if cfg, err := c.Config(); err == nil && !rules.Exists(cfg.Root) {
		return commandHelp(c.Cmd)
	}
	return helpText(c.Cmd.LoopHelp)
}

// rootHelp lists every command with its one-line summary, on one screen. The screen is
// full: two lines of its own and one for each of the 22 commands. The usage line
// therefore says in its second half what a closing line said before `sort` came.
func rootHelp() string {
	var b strings.Builder
	b.WriteString(brand.Name + ": " + brand.Tagline + "\n")
	b.WriteString("usage: " + brand.Cmd("<command>", "[arguments]", "[flags]") + "   every command takes --help and --json\n")
	width := 0
	for _, cmd := range commands() {
		width = max(width, utf8.RuneCountInString(cmd.Name))
	}
	for _, cmd := range commands() {
		b.WriteString("  " + padRight(cmd.Name, width) + "  " + expand(cmd.Summary) + "\n")
	}
	return b.String()
}
