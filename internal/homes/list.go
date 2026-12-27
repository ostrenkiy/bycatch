// Package homes is the one list of the homes that Bycatch does something about. Every other package
// learns of a home from here: the rules file which keys it can have, sort how to send to it, and the
// import test what it may start. Every other tool works without an entry: a person names it in words, and
// the agent reaches it. How to add one is in DESIGN section 11, "How to add a home".
//
// The list holds the adapters themselves, and nothing that reads it can start a process or reach
// the network: an adapter writes on this machine, and every tool beyond it is the agent's to reach.
package homes

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/ostrenkiy/bycatch/internal/home"
	"github.com/ostrenkiy/bycatch/internal/home/markdown"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// Home is one entry: a tool or a place where items go.
type Home struct {
	Name  string // as people call it
	Place string // where an item goes in a home that the agent reaches, in words

	// Always says that every project has it.
	Always bool

	// Adapter is set when Bycatch sends there by itself. Every other home is reached by the agent,
	// with its own tools.
	Adapter *home.Adapter

	// Former is set where Bycatch once sent there by itself and the agent does now.
	Former *Former
}

// Former is what a home that Bycatch once sent to by itself was called in rules files and in answers.
// Both go on working: such a kind goes to the agent, with Home.Place as its place. The files stay
// as they are, because an older version on another computer may read them too.
type Former struct {
	Key     string   // the value of `home`
	Answers []string // the words by which a person chose it, and still can; the first is the one that is shown

	// Settings are the keys that a kind with this home could have. What the values asked for is
	// told to the agent: With says what an entry is to have there, and Marks what the marks of the
	// entries mean to whoever reads them back. How is a way to set what the usual command of the tool
	// has no option for; it names no value from the file, which can be a stranger's, inside a
	// command. Each is empty where nothing was set.
	Settings []string
	With     func(set home.Settings) string
	How      func(set home.Settings) string
	Marks    func(set home.Settings) string
}

// Example is an answer that names a tool in words, for help texts and messages.
const Example = "Linear, team Web"

// list is the list.
var list = []Home{
	{Name: "GitHub Issues", Place: "GitHub Issues of this repository", Former: githubBefore},
	{Name: "files in the repository", Always: true, Adapter: markdown.Adapter},
}

// githubBefore is how rules files up to v0.5.1 name GitHub.
var githubBefore = &Former{
	Key:      "github-issues",
	Answers:  []string{"github", "github issues"},
	Settings: []string{"label", "type", "look_again", "waits_label"},
	With: func(set home.Settings) string {
		var out []string
		if v := set["type"]; v != "" {
			out = append(out, `the type "`+v+`"`)
		}
		if v := set["label"]; v != "" {
			out = append(out, `the label "`+v+`"`)
		}
		if days := lookAgain(set); days > 0 {
			out = append(out, fmt.Sprintf(`the day %d days from now in the date field "Look again on"`, days))
		}
		return strings.Join(out, ", ")
	},
	// `gh issue create` knows no types and no fields in the versions that people have. These calls
	// were tried with gh 2.89 on 2026-12-25; the braces are filled in by gh.
	How: func(set home.Settings) string {
		const at = `gh api -X PATCH "repos/{owner}/{repo}/issues/NUMBER" `
		var out []string
		if set["type"] != "" {
			out = append(out, `the type: `+at+`-f "type=TYPE"`)
		}
		if lookAgain(set) > 0 {
			out = append(out, `the day: `+at+`-F "issue_field_values[][field_id]=ID" -f "issue_field_values[][value]=YYYY-MM-DD", where ID is the issue_field_id of that field in: gh api "repos/{owner}/{repo}/issues?state=all&per_page=100" --jq ".[].issue_field_values[]?"`)
		}
		if len(out) == 0 {
			return ""
		}
		return "With gh, make the issue first, then set\n  " + strings.Join(out, "\n  ")
	},
	Marks: func(set home.Settings) string {
		var out []string
		if v := set["waits_label"]; v != "" {
			out = append(out, `"waits": true for the label "`+v+`"`)
		}
		if set["look_again"] != "" {
			out = append(out, `"look_on" from the date field "Look again on"`)
		}
		return strings.Join(out, ", ")
	},
}

// lookAgain is the number of days after which somebody looks at an entry again, or 0.
func lookAgain(set home.Settings) int {
	d, err := project.ParseDuration(set["look_again"])
	if err != nil {
		return 0
	}
	return int(d / (24 * time.Hour))
}

// All returns the list.
func All() []Home { return slices.Clone(list) }

// Extend adds a home at the end and returns what takes it out again. It is for tests, which
// show with it that an entry is all it takes; what ships is in the list above.
func Extend(h Home) (undo func()) {
	before := list
	list = append(slices.Clone(list), h)
	return func() { list = before }
}

// Adapters returns the adapters, in the order of the list.
func Adapters() []*home.Adapter {
	var out []*home.Adapter
	for _, h := range list {
		if h.Adapter != nil {
			out = append(out, h.Adapter)
		}
	}
	return out
}

// ByKey returns the home that the rules file calls key, when Bycatch sends there by itself.
func ByKey(key string) (Home, bool) {
	for _, h := range list {
		if h.Adapter != nil && h.Adapter.Key == key {
			return h, true
		}
	}
	return Home{}, false
}

// Formers returns the homes that Bycatch once sent to by itself.
func Formers() []Home {
	var out []Home
	for _, h := range list {
		if h.Former != nil {
			out = append(out, h)
		}
	}
	return out
}

// Each reports whether a place in words is one that every repository has of its own, and not one
// that is the same wherever the words are read.
func Each(place string) bool {
	return slices.ContainsFunc(list, func(h Home) bool { return h.Former != nil && strings.EqualFold(place, h.Place) })
}
