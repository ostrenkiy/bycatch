package rules

import (
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ostrenkiy/tq/internal/api"
	"github.com/ostrenkiy/tq/internal/brand"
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
const HomeWords = `HOME is a tool in words, such as "Linear, team Web", or github, files, or a file such as docs/notes.md`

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
	Path  string // HomeMarkdown
	Place string // HomeAgent: the tool, in words
}

// maxPlace is how long the words for a place may be when they are recorded, and how much
// of such words is shown (Shown).
const maxPlace = 200

// ParseChoice reads the answer for one kind as a person gives it: "github", "files", a
// Markdown file, "later", or a tool in words. flag is how the caller names the answer.
func ParseChoice(flag, kind, answer string) (Choice, *api.Error) {
	c := Choice{Kind: kind}
	s := oneLine(answer)
	switch strings.ToLower(s) {
	case "":
		return c, api.Errorf(api.CodeUsage, "%s is empty", flag).Hint("%s", HomeWords)
	case "later", HomeUndecided:
		return c, nil
	case "github", "github issues", HomeGitHub:
		c.Home = HomeGitHub
		return c, nil
	case "file", "files", HomeMarkdown:
		c.Home = HomeMarkdown
		if kind != "fact" { // a fact goes to the doc it belongs in, named when it is sorted
			c.Path = "docs/" + kind + "s.md"
		}
		return c, nil
	}
	for _, r := range s {
		if !unicode.IsPrint(r) {
			return c, api.Errorf(api.CodeUsage, "%s has a character in it that cannot be seen: %q", flag, r)
		}
	}
	file, _, _ := strings.Cut(strings.ToLower(s), "#")
	address := strings.Contains(s, "://")
	doc := !address && !strings.Contains(file, " ") && (strings.HasSuffix(file, ".md") || strings.HasSuffix(file, ".markdown"))
	switch {
	case doc:
		if why := CheckTarget(s); why != "" {
			return c, api.Errorf(api.CodeUsage, "%s %q: a file is named by its path in the repository, %s", flag, s, why).
				Hint("write it as docs/notes.md")
		}
		c.Home, c.Path = HomeMarkdown, s
		return c, nil
	case !address && !strings.Contains(s, " ") && strings.ContainsAny(s, `/\\`):
		return c, api.Errorf(api.CodeUsage, "%s %q looks like a path and names no Markdown file", flag, s).
			Hint("a file ends in .md. For a folder say what goes in it, such as \"%s, one file for each\": the agent then writes the file", s)
	case utf8.RuneCountInString(s) > maxPlace:
		return c, api.Errorf(api.CodeUsage, "%s is %d characters long; the most is %d: it names a tool and the place in it", flag, utf8.RuneCountInString(s), maxPlace)
	}
	c.Home, c.Place = HomeAgent, s
	return c, nil
}

// Choices reads one answer for all kinds of a topic. The kinds do not share a file that the
// answer names: ideas get one beside it, where no task is mistaken for one, and a fact goes
// to the doc it belongs in.
func (t Topic) Choices(answer string) ([]Choice, *api.Error) {
	var out []Choice
	for i, kind := range t.Kinds {
		c, err := ParseChoice("--"+t.Flag, kind, answer)
		if err != nil {
			return nil, err
		}
		if i > 0 && c.Home == HomeMarkdown {
			c.Path = ""
			if kind == "idea" {
				first, _, _ := strings.Cut(out[0].Path, "#")
				c.Path = first[:strings.LastIndex(first, "/")+1] + "ideas.md"
			}
		}
		out = append(out, c)
	}
	return out, nil
}

// Answer spells a choice the way ParseChoice reads it.
func (c Choice) Answer() string {
	switch c.Home {
	case "":
		return "later"
	case HomeGitHub:
		return "github"
	case HomeMarkdown:
		if c.Path == "" {
			return "files"
		}
		return c.Path
	}
	return c.Place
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
			if k.Home != c.Home || k.Path != c.Path || k.Place != c.Place {
				out.Chosen = append(out.Chosen, k.Name)
			}
			continue
		}
		k.Home, k.Path, k.Place = c.Home, c.Path, c.Place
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
	if k.Path != "" {
		lines = append(lines, "path = "+tomlString(k.Path))
	}
	if k.Place != "" {
		lines = append(lines, "place = "+tomlString(k.Place))
	}
	return lines
}

var (
	tableLine = regexp.MustCompile(`^\s*\[`)
	homeLine  = regexp.MustCompile(`^\s*home\s*=\s*["']` + HomeUndecided + `["']\s*(#.*)?$`)
)

// setHome puts lines in the place of the undecided home of one kind.
func setHome(text, kind string, with []string) string {
	header := regexp.MustCompile(`^\s*\[\s*kinds\s*\.\s*["']?` + regexp.QuoteMeta(kind) + `["']?\s*\]\s*(#.*)?$`)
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
