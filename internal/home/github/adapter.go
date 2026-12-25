package github

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/ostrenkiy/bycatch/internal/home"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// The settings of the rules file. Types, fields and labels belong to the repository on GitHub
// or to the account that owns it, so nobody has any of them by default.
const (
	setLabel     = "label"
	setType      = "type"
	setLookAgain = "look_again"
	setWaits     = "waits_label"
)

// Adapter is this home for the list (package homes).
var Adapter = &home.Adapter{
	Key:     "github-issues",
	Answers: []string{"github", "github issues"},
	Doc:     "an issue in this repository, made with `gh`",
	Sample: `Any kind that goes to GitHub can have these too, once GitHub has what they name:
label = "triage"
type = "Bug"
look_again = "14d"  # 14 days after the sort, in the date field "Look again on"`,
	Settings: []home.Setting{
		{Key: setLabel, Check: isLabel},
		{Key: setWaits, Check: isLabel},
		{Key: setType, Check: func(v string) (why, hint string) {
			if strings.ContainsAny(v, "\r\n\t") || len(v) > 100 {
				return "a type that is none: it is one line of at most 100 bytes", ""
			}
			return "", ""
		}},
		{Key: setLookAgain, Check: func(v string) (why, hint string) {
			if days(v) == 0 {
				return fmt.Sprintf("look_again = %q, which is no number of days", v), "write it as look_again = \"30d\""
			}
			return "", ""
		}},
	},
	Goes: func(home.Settings) string { return "an issue in this repository" },
	New: func(at home.Place) home.Home {
		return &Home{Dir: at.Root, OwnOnly: at.OwnOnly, Run: at.Run, Label: at.Set[setLabel], Type: at.Set[setType], LookAgain: days(at.Set[setLookAgain]), WaitsLabel: at.Set[setWaits]}
	},
	Together: true,
	Program:  &home.Program{Name: Program, Called: "the GitHub command-line program (gh)"},
	Ready:    ready,
}

func isLabel(v string) (why, hint string) {
	if strings.ContainsAny(v, "\r\n\t") || len(v) > 50 {
		return "a label that is no label: one line of at most 50 bytes", ""
	}
	return "", ""
}

// days reads a number of days as the rules file has it, "30d". The field on GitHub holds a
// date, so only whole days make sense; 0 is none.
func days(s string) int {
	const day = 24 * time.Hour
	d, err := project.ParseDuration(s)
	if err != nil || d < day || d%day != 0 {
		return 0
	}
	return int(d / day)
}

// Host is where the repositories are, and Program what this home works through.
const (
	Host    = "github.com"
	Program = "gh"
)

// ready says what a person has to do before items can become issues, as far as that can be told
// without starting gh.
func ready(m home.Machine, what string) []string {
	var out []string
	switch {
	case slices.Contains(m.Hosts, Host):
	case len(m.Hosts) == 0:
		out = append(out, what+", and no remote of this repository on GitHub was found. Add one, or a send fails and the item stays in the buffer.")
	default:
		out = append(out, fmt.Sprintf(
			"%s, and the Git remote of this repository is on %s. Unless that is a GitHub server that gh is signed in to, a send fails and the item stays in the buffer: then add a remote on GitHub, or change `home` in %s.",
			what, m.Hosts[0], m.RulesFile))
	}
	if m.Has(Program) {
		return append(out, what+", which takes a sign-in in gh: `gh auth status` shows whether there is one, and `gh auth login` makes it.")
	}
	return append(out, what+", and gh is not on PATH. Install it from https://cli.github.com and sign in with `gh auth login`; until then a send fails and the item stays in the buffer.")
}
