package home

import (
	"context"
	"fmt"
)

// Adapter is what Bycatch has to know about a home that it sends to by itself: how the rules file
// and a person name it, what can be set, and how it is made. The package of the home builds
// one, and its entry in the list (package homes) holds it.
type Adapter struct {
	// Key is the value of `home` in the rules file. Answers are the words by which a person
	// chooses the home; the first is the one that is shown.
	Key     string
	Answers []string

	// Doc explains the home in the rules file, in one line or more. Sample is what else a kind
	// with it can have, as lines to switch on there; empty for none.
	Doc    string
	Sample string

	// Settings are the keys that a kind with this home can have beside `home`. The first is
	// the one that the answer of a person gives a value to, where Default or Takes does.
	Settings []Setting

	// Default is the value for a kind when a person has said no more than the name of the
	// home. Nil, like an empty value, leaves the setting out.
	Default func(kind string) string

	// Takes reads an answer that is no name of a home, such as the path of a file. mine says
	// that the answer is meant for this home; an error then says what is wrong with it, in
	// words that follow the answer. Form and Example show such an answer: "FILE.md", and
	// "a file such as docs/notes.md". All three are left out together.
	Takes   func(answer string) (value string, mine bool, err *Error)
	Form    string
	Example string

	// Beside is the value for another kind that is chosen in the same answer, given the value
	// of the first one. Nil gives it the same.
	Beside func(first, kind string) string

	// Goes says where an item goes: "an issue in this repository".
	Goes func(set Settings) string

	// Open says that an item has to name its place in the home when it is sorted, and how
	// that reads: "in the doc on its subject, named when it is sorted". Empty, or nil, when
	// the settings say it all.
	Open func(set Settings) string

	// New makes the home for one kind of one repository.
	New func(at Place) Home

	// Together says that two branches or people can add at the same moment. It is a claim, and
	// the tests of every adapter try it (package hometest).
	Together bool

	// Program is the one program that the home may start, through Place.Run; nil for none.
	// Network says that its package itself opens connections.
	Program *Program
	Network bool

	// Ready says what a person has to do on this machine before the home can take items. what
	// opens each line and says what was chosen for which kinds. Nil when nothing can be missing.
	Ready func(m Machine, what string) []string
}

// Settings are the values of an adapter's settings for one kind, by key. An empty one is not in it.
type Settings map[string]string

// Setting is one key of the rules file.
type Setting struct {
	Key string

	// Check says what is wrong with a value, in words that follow "gives the kind task", and
	// how to write it. Both are empty for a good one.
	Check func(value string) (why, hint string)
}

// Place is where a home is made for.
type Place struct {
	Root string // the root of the repository
	Set  Settings

	// OwnOnly says that the rules are a person's own for whatever repository they work in, and
	// nobody chose this home for this one. A home that others read then takes an item only
	// where the person may change the repository: a clone of somebody else's project is not to
	// get their notes as issues.
	OwnOnly bool

	// Run starts the program that the adapter declares, and no other. Nil where the adapter
	// declares none, and wherever nothing may be started: only the command line hands one out.
	Run Runner
}

// Program is a command-line program that a home works through.
type Program struct {
	Name   string // as it is looked up on PATH
	Called string // in a sentence: "the GitHub command-line program (gh)"
}

// Machine is what is known about the machine and the repository without starting anything.
type Machine struct {
	Hosts     []string // the hosts of the Git remotes, in the order of the configuration
	Has       func(program string) bool
	RulesFile string // the name of the rules file
}

// Runner starts programs. The one implementation is package run, which only the command line
// imports: an adapter without a Runner can start nothing, whoever holds it.
type Runner interface {
	// Has reports whether a program is on PATH. It is not started.
	Has(program string) bool

	// Run runs a program to its end. The error says that it could not be run; a program that
	// ended badly is no error here.
	Run(ctx context.Context, c Call) (Ran, error)
}

// Call is one run of a program. Nothing goes through a shell.
type Call struct {
	Program string
	Args    []string
	Dir     string
	Env     []string // in addition to the environment of this process
	Stdin   string
}

// Ran is what came of a run.
type Ran struct {
	Stdout, Stderr string
	Exit           int
}

// ShowWord renders a word from a file for a message: a plain word as it is, anything else in
// quotes with its odd characters escaped, and never more than a line of it.
func ShowWord(word string) string {
	if len(word) > 60 {
		word = word[:60] + "…"
	}
	for _, r := range word {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-' || r == '.' || r == '/') {
			return fmt.Sprintf("%q", word)
		}
	}
	if word == "" {
		return `""`
	}
	return word
}
