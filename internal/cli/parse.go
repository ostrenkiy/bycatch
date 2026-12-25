package cli

import (
	"errors"
	"sort"
	"strconv"
	"strings"

	"github.com/spf13/pflag"

	"github.com/ostrenkiy/bycatch/internal/api"
)

// parsed is what the pre-pass makes of a command's arguments.
type parsed struct {
	flags []string // "--name=value" or "--name", in the order given: unambiguous input for pflag
	pos   []string // everything else, in the order given
	help  bool     // --help or -h was asked for
	json  bool     // --json was given
	err   *api.Error
}

// prepass sorts arguments into flags and positionals before pflag sees them.
//
// A caller with no memory writes free text that starts with a dash: a note that is a
// bullet list, a "---" rule, a title such as "-race flag breaks the build". A general
// flag parser would read those as options. So the rule here is narrow:
//
//   - an argument is a flag only if it is --name or --name=value, where name looks like
//     a flag name, or if it is -h;
//   - such an argument with a name the command does not define is an error, which
//     names the flag that was meant when it is a slip or a common guess away;
//   - anything else is a positional, whatever it starts with;
//   - a flag that takes a value takes the next argument as it is, dash or not;
//   - a bare -- ends the flags: what follows is positional even if it looks like one.
//
// The scan goes on after the first error so that a request for help wins over a typo.
func prepass(args []string, f *pflag.FlagSet) parsed {
	var p parsed
	fail := func(e *api.Error) {
		if p.err == nil {
			p.err = e
		}
	}
	given := map[string]bool{}

	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			p.pos = append(p.pos, args[i+1:]...)
			break
		}
		if arg == "-h" {
			p.help = true
			continue
		}
		name, value, hasValue, ok := splitFlag(arg)
		if !ok {
			p.pos = append(p.pos, arg)
			continue
		}
		def := f.Lookup(name)
		if def == nil {
			fail(unknownFlag(name, f))
			continue
		}

		if isSwitch(def) {
			if !hasValue {
				value = "true"
			}
			on, err := strconv.ParseBool(value)
			if err != nil {
				fail(api.Errorf(api.CodeUsage, "--%s is a switch: it takes no value, or =true or =false, not %q", name, value))
				continue
			}
			switch name {
			case flagHelp:
				p.help = on
			case flagJSON:
				p.json = on
			}
			p.flags = append(p.flags, "--"+name+"="+strconv.FormatBool(on))
			continue
		}

		if !hasValue {
			if i+1 >= len(args) {
				fail(api.Errorf(api.CodeUsage, "--%s needs a value", name))
				continue
			}
			next := args[i+1]
			// "--why --new" is far more likely a forgotten value than a reason that
			// reads "--new". Taking it as text would drop the second flag without a word.
			if n, _, _, isFlag := splitFlag(next); next == "--" || next == "-h" || (isFlag && f.Lookup(n) != nil) {
				fail(api.Errorf(api.CodeUsage, "--%s needs a value, but %s follows it", name, next).
					Hint("if the value really is %s, write --%s=%s", next, name, next))
				continue
			}
			value = next
			i++
		}
		if given[name] && !isRepeatable(def) {
			fail(api.Errorf(api.CodeUsage, "--%s is given twice; it takes one value", name).
				Hint("give --%s once, with the whole text in one quoted argument", name))
			continue
		}
		given[name] = true
		p.flags = append(p.flags, "--"+name+"="+value)
	}
	return p
}

// splitFlag reports whether arg has the form of a flag, --name or --name=value, and
// splits it. The name has to look like one (a letter or digit, then letters, digits,
// dashes or underscores), which is what keeps "---", "-- " and "--a sentence" text.
func splitFlag(arg string) (name, value string, hasValue, ok bool) {
	rest, found := strings.CutPrefix(arg, "--")
	if !found {
		return "", "", false, false
	}
	name, value, hasValue = strings.Cut(rest, "=")
	if name == "" {
		return "", "", false, false
	}
	for i, r := range name {
		letter := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
		if !letter && (i == 0 || (r != '-' && r != '_')) {
			return "", "", false, false
		}
	}
	return name, value, hasValue, true
}

// isSwitch reports whether a flag is a boolean, which takes no value.
func isSwitch(def *pflag.Flag) bool { return def.Value.Type() == "bool" }

// isRepeatable reports whether a flag collects every value it is given.
func isRepeatable(def *pflag.Flag) bool {
	t := def.Value.Type()
	return strings.HasSuffix(t, "Array") || strings.HasSuffix(t, "Slice")
}

// unknownFlag is the error for --name when the command defines no such flag. It names
// the flag that was meant when that can be told, and says how to pass the argument as
// text if that is what it was.
func unknownFlag(name string, f *pflag.FlagSet) *api.Error {
	var names []string
	f.VisitAll(func(def *pflag.Flag) { names = append(names, def.Name) })
	e := api.Errorf(api.CodeUsage, "unknown flag --%s", name)
	if guess := flagGuesses[strings.ToLower(name)]; guess != "" && f.Lookup(guess) != nil {
		e.Hint("here that is --%s", guess)
	} else if near := nearest(name, names); near != "" {
		e.Hint("the nearest flag is --%s", near)
	}
	return e.Hint("if --%s is text and not a flag, put it after a bare --, or pass - and send the text on stdin", name)
}

// commandGuesses and flagGuesses are the names a caller with no memory tries for what
// has another name here. Spelling does not lead from "list" to "ready" or from
// "description" to "why", so the common ones are listed: for a command the line to run
// instead, for a flag the flag that is meant, offered when the command defines it.
var commandGuesses = guesses(map[string]string{
	"ready":                              "list ls task tasks queue",
	"prime":                              "status",
	"check":                              "doctor diagnose verify checkup test",
	"claim --next":                       "next start take",
	"add --help":                         "create new",
	"done --help":                        "close finish complete resolve",
	"update --help":                      "edit modify",
	"note --help":                        "comment",
	"cancel --help":                      "delete remove rm",
	"query --help":                       "search find",
	"cancel DUPLICATE --dup-of SURVIVOR": "merge dedupe",
})

var flagGuesses = guesses(map[string]string{
	"why":        "description desc body context details reason",
	"done-when":  "criteria criterion acceptance acceptance-criteria",
	"outcome":    "message summary result",
	"evidence":   "proof",
	"label":      "tag tags",
	"blocked-by": "depends-on after",
	"dup-of":     "duplicate-of duplicate",
})

// guesses turns "the real name: the words guessed for it" into a lookup by guess.
func guesses(byName map[string]string) map[string]string {
	out := map[string]string{}
	for name, words := range byName {
		for _, word := range strings.Fields(words) {
			out[word] = name
		}
	}
	return out
}

// nearest returns the candidate a mistyped word most likely meant: one that the word
// abbreviates ("prio" for "priority") if there is any, otherwise the one with the
// smallest edit distance, if that is a slip of the hand: one edit, or two in a word of
// six letters or more. A word further than that from every candidate is a guess at a
// name there is not, and the closest spelling is then unrelated work ("search" is
// nearest "serve", "list" nearest "ask"): it gets no answer. Ties go to the shorter,
// then the alphabetically first, so the answer never depends on declaration order.
func nearest(word string, candidates []string) string {
	word = strings.ToLower(word)
	sorted := append([]string(nil), candidates...)
	sort.Slice(sorted, func(i, j int) bool {
		if len(sorted[i]) != len(sorted[j]) {
			return len(sorted[i]) < len(sorted[j])
		}
		return sorted[i] < sorted[j]
	})
	if len(word) >= 2 {
		for _, c := range sorted {
			if strings.HasPrefix(c, word) {
				return c
			}
		}
	}
	slip := 1
	if len(word) >= 6 {
		slip = 2
	}
	best, bestDist := "", slip+1
	for _, c := range sorted {
		if d := editDistance(word, c); d < bestDist {
			best, bestDist = c, d
		}
	}
	return best
}

// editDistance is the Levenshtein distance between two short ASCII words.
func editDistance(a, b string) int {
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur := make([]int, len(b)+1)
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(b)]
}

// flagError turns a pflag failure (a value of the wrong type) into a usage error in
// plain words.
func flagError(err error) *api.Error {
	var bad *pflag.InvalidValueError
	if errors.As(err, &bad) {
		def, value := bad.GetFlag(), bad.GetValue()
		want := "another value"
		switch def.Value.Type() {
		case "int", "int64", "uint", "uint64":
			want = "a whole number"
		case "float64":
			want = "a number"
		case "bool":
			want = "true or false"
		case "duration":
			want = "a duration such as 30m or 8h"
		}
		return api.Errorf(api.CodeUsage, "--%s takes %s, not %q", def.Name, want, value)
	}
	return api.Errorf(api.CodeUsage, "%v", err)
}
