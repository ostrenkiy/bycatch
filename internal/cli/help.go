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

// rootHelp lists the commands with their one-line summaries, on one screen. Unlisted are version,
// which everybody tries as --version, hook, which nobody types, lookback, which the texts that ask
// for it name, and export, which the few who need it are told of.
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
