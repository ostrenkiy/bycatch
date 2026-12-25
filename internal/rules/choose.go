package rules

import (
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/home"
	"github.com/ostrenkiy/bycatch/internal/homes"
)

// Where things go is a person's to say, and the preset says it for nobody: the kinds that
// belong to a tool of the project start with the home HomeUndecided. A choice is made for
// each kind. People think in tools and not in kinds, so two topics are a shortcut: where
// work is tracked, and where what was settled is kept.

// Topic is one question about homes: the kinds that go to the same tool as a rule.
type Topic struct {
	Flag  string   // the flag of init that answers it; empty for a kind of the file's own
	Kinds []string // the kinds it is about
	Words string   // the kinds in a sentence: "tasks and ideas"
}

// Topics lists the two shortcuts, in the order they are asked.
var Topics = []Topic{
	{Flag: "tasks", Kinds: []string{"task", "idea"}, Words: "tasks and ideas"},
	{Flag: "decisions", Kinds: []string{"decision", "fact"}, Words: "decisions and facts"},
}

// TopicOf returns the topic of a kind. A kind that a repository added itself is a topic of
// its own.
func TopicOf(kind string) Topic {
	for _, t := range Topics {
		if contains(t.Kinds, kind) {
			return t
		}
	}
	return Topic{Kinds: []string{kind}, Words: "items of the kind " + kind}
}

// Question is what to ask a person.
func (t Topic) Question() string {
	return fmt.Sprintf("Where do %s go: a tool the project uses, such as an issue tracker or a wiki, or files in this repository?", t.Words)
}

// HomeWords says what an answer looks like.
func HomeWords() string {
	out := `HOME is a tool in words, such as "` + homes.Example + `", or `
	var examples []string
	for _, a := range homes.Adapters() {
		out += a.Answers[0] + ", "
		if a.Example != "" {
			examples = append(examples, a.Example)
		}
	}
	return out + "or " + strings.Join(examples, ", or ")
}

// Record is the command that records an answer to the topic.
func (t Topic) Record() string {
	if t.Flag == "" {
		return brand.Cmd("init", "--home", t.Kinds[0]+"=HOME")
	}
	return brand.Cmd("init", "--"+t.Flag, "HOME")
}

// Choice is the home that was chosen for one kind. An empty Home puts the choice off.
type Choice struct {
	Kind  string
	Home  string // one of Homes, or empty
	Value string // what the answer says beyond that: the tool in words for HomeAgent, else the adapter's first setting
}

// maxPlace is how long the words for a place may be when they are recorded, and how much
// of such words is shown (Shown).
const maxPlace = 200

// ParseChoice reads the answer for one kind as a person gives it: the name of a home that Bycatch
// sends to itself, an answer that such a home takes, such as a file, "later", or a tool in
// words. flag is how the caller names the answer.
func ParseChoice(flag, kind, answer string) (Choice, *api.Error) {
	c := Choice{Kind: kind}
	s := oneLine(answer)
	low := strings.ToLower(s)
	switch low {
	case "":
		return c, api.Errorf(api.CodeUsage, "%s is empty", flag).Hint("%s", HomeWords())
	case "later", HomeUndecided:
		return c, nil
	}
	for _, a := range homes.Adapters() {
		if low == a.Key || contains(a.Answers, low) {
			c.Home = a.Key
			if a.Default != nil {
				c.Value = a.Default(kind)
			}
			return c, nil
		}
	}
	for _, r := range s {
		if !unicode.IsPrint(r) {
			return c, api.Errorf(api.CodeUsage, "%s has a character in it that cannot be seen: %q", flag, r)
		}
	}
	for _, a := range homes.Adapters() {
		if a.Takes == nil {
			continue
		}
		value, mine, bad := a.Takes(s)
		if bad != nil {
			e := api.Errorf(api.CodeUsage, "%s %q%s", flag, s, bad.Message)
			for _, hint := range bad.Hints {
				e.Hint("%s", hint)
			}
			return c, e
		}
		if mine {
			c.Home, c.Value = a.Key, value
			return c, nil
		}
	}
	if n := utf8.RuneCountInString(s); n > maxPlace {
		return c, api.Errorf(api.CodeUsage, "%s is %d characters long; the most is %d: it names a tool and the place in it", flag, n, maxPlace)
	}
	c.Home, c.Value = HomeAgent, s
	return c, nil
}

// Choices reads one answer for all kinds of a topic.
func (t Topic) Choices(answer string) ([]Choice, *api.Error) {
	var out []Choice
	for i, kind := range t.Kinds {
		c, err := ParseChoice("--"+t.Flag, kind, answer)
		if err != nil {
			return nil, err
		}
		if h, ok := homes.ByKey(c.Home); ok && i > 0 && h.Adapter.Beside != nil {
			c.Value = h.Adapter.Beside(out[0].Value, kind)
		}
		out = append(out, c)
	}
	return out, nil
}

// Answer spells a choice the way ParseChoice reads it.
func (c Choice) Answer() string {
	if c.Home == "" {
		return "later"
	}
	if h, ok := homes.ByKey(c.Home); ok && c.Value == "" {
		return h.Adapter.Answers[0]
	}
	return c.Value
}

// choice is the home that a kind has.
func (k Kind) choice() Choice {
	return Choice{Kind: k.Name, Home: k.Home, Value: k.Spot()}
}

// Spot is the place in its home where the items of a kind go, such as a file, as far as the
// rules say one. A setting that no answer gives a value to, such as a label, is no place.
func (k Kind) Spot() string {
	a := k.Adapter()
	switch {
	case a == nil:
		return k.Place
	case len(a.Settings) == 0 || a.Default == nil && a.Takes == nil:
		return ""
	}
	return k.Set[a.Settings[0].Key]
}

// with is a kind without a home with the one that was chosen for it.
func (k Kind) with(c Choice) Kind {
	k.Home = c.Home
	switch a := k.Adapter(); {
	case a == nil:
		k.Place = c.Value
	case c.Value != "":
		k.Set = home.Settings{a.Settings[0].Key: c.Value}
	}
	return k
}

// Filled is what came of recording choices in a rules file.
type Filled struct {
	Text   string   // the file with the choices in it
	Kinds  []string // the kinds that got their home
	Chosen []string // the kinds of a choice that had another home already, which stays
}

// Fill records choices in the text of a rules file. Only a kind whose home is undecided
// gets one: a home that somebody chose is theirs to change, by hand. The text is changed
// line by line, so that every comment stays; the result is read again, and unless it says
// just what was asked for, nothing is recorded.
func Fill(text, name string, choices []Choice) (Filled, error) {
	before, err := Parse(text, name)
	if err != nil {
		return Filled{}, err
	}
	out := Filled{Text: text}
	want := map[string]Kind{}
	for _, c := range choices {
		k, ok := before.Kind(c.Kind)
		switch {
		case c.Home == "" || !ok:
			continue
		case k.Home != HomeUndecided:
			if k.choice() != c {
				out.Chosen = append(out.Chosen, k.Name)
			}
			continue
		}
		k = k.with(c)
		want[k.Name] = k
		out.Kinds = append(out.Kinds, k.Name)
		out.Text = setHome(out.Text, k.Name, homeLines(k))
	}
	if len(want) == 0 {
		return out, nil
	}
	after, err := Parse(out.Text, name)
	good := err == nil && len(after.Kinds) == len(before.Kinds) && len(out.Text) <= MaxFileBytes
	for i := 0; good && i < len(after.Kinds); i++ {
		k := before.Kinds[i]
		if w, ok := want[k.Name]; ok {
			k = w
		}
		good = reflect.DeepEqual(after.Kinds[i], k)
	}
	if !good {
		e := api.Errorf(api.CodeConflict, "%s is written in a way that the choice could not be recorded in; nothing was changed", showPath(name))
		for _, kind := range out.Kinds {
			e.Hint("under [kinds.%s], put this in place of the line with %q: %s", kind, HomeUndecided, strings.Join(homeLines(want[kind]), "; "))
		}
		return Filled{}, e
	}
	return out, nil
}

func homeLines(k Kind) []string {
	lines := []string{"home = " + tomlString(k.Home)}
	if a := k.Adapter(); a != nil {
		for _, set := range a.Settings {
			if v := k.Set[set.Key]; v != "" {
				lines = append(lines, set.Key+" = "+tomlString(v))
			}
		}
	} else if k.Place != "" {
		lines = append(lines, keyPlace+" = "+tomlString(k.Place))
	}
	return lines
}

var (
	tableLine = regexp.MustCompile(`^\s*\[`)
	homeLine  = regexp.MustCompile(`^\s*home\s*=\s*["']` + HomeUndecided + `["']\s*(#.*)?$`)
)

// kindHeader matches the line that opens the table of a kind.
func kindHeader(kind string) *regexp.Regexp {
	return regexp.MustCompile(`^\s*\[\s*kinds\s*\.\s*["']?` + regexp.QuoteMeta(kind) + `["']?\s*\]\s*(#.*)?$`)
}

// setHome puts lines in the place of the undecided home of one kind.
func setHome(text, kind string, with []string) string {
	header := kindHeader(kind)
	lines := strings.Split(text, "\n")
	inside := false
	for i, line := range lines {
		bare := strings.TrimSuffix(line, "\r")
		switch {
		case tableLine.MatchString(bare):
			inside = header.MatchString(bare)
		case inside && homeLine.MatchString(bare):
			end := line[len(bare):]
			lines[i] = strings.Join(with, end+"\n") + end
			return strings.Join(lines, "\n")
		}
	}
	return text
}

// tomlString spells a value that has only characters that can be seen.
func tomlString(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

// Undecided returns the topics that have a kind without a home, each with those kinds
// alone, in the order of the file.
func (r *Rules) Undecided() []Topic {
	var out []Topic
	for _, k := range r.Kinds {
		if k.Home != HomeUndecided {
			continue
		}
		t := TopicOf(k.Name)
		known := false
		for i := range out {
			if t.Flag != "" && out[i].Flag == t.Flag {
				out[i], known = t, true // both of its kinds: the topic as a whole
			}
		}
		if !known {
			if t.Flag != "" {
				t.Kinds, t.Words = []string{k.Name}, k.Name+"s"
			}
			out = append(out, t)
		}
	}
	return out
}

// Shown is a text of the rules file as a message repeats it: the file is committed and can
// be a stranger's, so what an agent reads of it is one line and no longer than a line or two.
func Shown(s string) string {
	s = oneLine(s)
	if r := []rune(s); len(r) > maxPlace {
		return string(r[:maxPlace-1]) + "…"
	}
	return s
}
