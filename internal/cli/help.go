package cli

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/homes"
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
//	{name}       the product's name in a sentence
//	{env:NAME}   the environment variable with that suffix
//	{file}       the project file
//	{rules}      the rules file
//	{homes}      what an answer for a home can be, by the list of homes
//
// Help texts and other fixed prose are written with these placeholders.
func expand(s string) string {
	s = strings.ReplaceAll(s, "{cmd}", brand.Name)
	s = strings.ReplaceAll(s, "{name}", brand.Title)
	s = strings.ReplaceAll(s, "{file}", brand.ProjectFile())
	s = strings.ReplaceAll(s, "{rules}", brand.RulesFile())
	if strings.Contains(s, "{homes}") {
		s = strings.ReplaceAll(s, "{homes}", helpHomes())
	}
	return envPlaceholder.ReplaceAllStringFunc(s, func(m string) string {
		return brand.Env(envPlaceholder.FindStringSubmatch(m)[1])
	})
}

// helpHomes says what HOME can be, wrapped to stand in the second column of init's help.
func helpHomes() string {
	const indent = 20
	text := `HOME is a tool in words ("` + homes.Example + `"), `
	var forms []string
	for _, h := range homes.Formers() {
		text += h.Former.Answers[0] + ", "
	}
	for _, a := range homes.Adapters() {
		text += a.Answers[0] + ", "
		if a.Form != "" {
			forms = append(forms, a.Form)
		}
	}
	text += strings.Join(forms, ", ") + " or later. Never replaces a chosen home"
	var b strings.Builder
	column := indent
	for i, word := range strings.Fields(text) {
		switch n := utf8.RuneCountInString(word); {
		case i == 0:
			column += n
		case column+1+n >= helpColumns:
			b.WriteString("\n" + strings.Repeat(" ", indent))
			column = indent + n
		default:
			b.WriteString(" ")
			column += 1 + n
		}
		b.WriteString(word)
	}
	return b.String()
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
	if cfg, err := c.Config(); err == nil && !hasRules(cfg) {
		return commandHelp(c.Cmd)
	}
	return helpText(c.Cmd.LoopHelp)
}

// rootHelp lists the commands with their one-line summaries, on one screen. The screen is
// full: two lines of its own and one for each of the 22 commands that are listed. The usage
// line therefore says in its second half what a closing line said before `sort` came. A
// further command is Unlisted, as version is, which everybody tries as --version, hook, which
// nobody types, and lookback, which the texts that ask for it name.
func rootHelp() string {
	var b strings.Builder
	b.WriteString(brand.Title + ": " + brand.Tagline + "\n")
	b.WriteString("usage: " + brand.Cmd("<command>", "[arguments]", "[flags]") + "  each takes --help and --json\n")
	width := 0
	for _, cmd := range commands() {
		width = max(width, utf8.RuneCountInString(cmd.Name))
	}
	for _, cmd := range commands() {
		if cmd.Unlisted {
			continue
		}
		b.WriteString("  " + padRight(cmd.Name, width) + "  " + expand(cmd.Summary) + "\n")
	}
	return b.String()
}
