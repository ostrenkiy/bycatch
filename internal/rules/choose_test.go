package rules

import (
	"reflect"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/home/markdown"
)

// ownIssues is what the answer "github" is recorded as.
const ownIssues = "GitHub Issues of this repository"

func TestParseChoice(t *testing.T) {
	for answer, want := range map[string]Choice{
		"github":                         {Home: HomeAgent, Value: ownIssues},
		"github-issues":                  {Home: HomeAgent, Value: ownIssues},
		"GitHub Issues":                  {Home: HomeAgent, Value: ownIssues},
		"later":                          {},
		"files":                          {Home: markdown.Adapter.Key, Value: "docs/tasks/"},
		"docs/work/":                     {Home: markdown.Adapter.Key, Value: "docs/work/"},
		"docs/work.md":                   {Home: markdown.Adapter.Key, Value: "docs/work.md"},
		"docs/work.md#To do":             {Home: markdown.Adapter.Key, Value: "docs/work.md#To do"},
		"Linear, team Web":               {Home: HomeAgent, Value: "Linear, team Web"},
		" Jira \n project X":             {Home: HomeAgent, Value: "Jira project X"},
		"https://wiki.example.test/a.md": {Home: HomeAgent, Value: "https://wiki.example.test/a.md"},
		"docs/adr, one file for each":    {Home: HomeAgent, Value: "docs/adr, one file for each"},
	} {
		want.Kind = "task"
		got, err := ParseChoice("--tasks", "task", answer)
		if err != nil || got != want {
			t.Errorf("%q: %+v, %v; want %+v", answer, got, err, want)
		}
		// What is advised as an answer is read as the same choice.
		if again, err := ParseChoice("--tasks", "task", got.Answer()); err != nil || again != got {
			t.Errorf("%q, spelt as %q: %+v, %v", answer, got.Answer(), again, err)
		}
	}
	for answer, says := range map[string]string{
		"  ":                     "--tasks is empty",
		"../work.md":             "a file is named by its path in the repository",
		"docs/adr":               "names no Markdown file",
		"Linear\x1b[31m":         "cannot be seen",
		"Linear \u202eteam":      "cannot be seen",
		strings.Repeat("a", 201): "the most is 200",
	} {
		if c, err := ParseChoice("--tasks", "task", answer); err == nil || err.Code != api.CodeUsage || !strings.Contains(err.Message, says) || len(err.Hints) > 0 && strings.Contains(err.Hints[0], "\n") {
			t.Errorf("%q: %+v, %v; want an error that says %q", answer, c, err, says)
		}
	}
}

// One answer for a pair of kinds: the two do not share a file.
func TestTopicChoices(t *testing.T) {
	paths := func(topic Topic, answer string) []string {
		t.Helper()
		cs, err := topic.Choices(answer)
		if err != nil || len(cs) != 2 {
			t.Fatalf("%s: %+v, %v", answer, cs, err)
		}
		return []string{cs[0].Value, cs[1].Value}
	}
	for answer, want := range map[string][]string{
		"files": {"docs/tasks/", "docs/ideas/"}, "work/": {"work/", "ideas/"}, "notes/work/": {"notes/work/", "notes/ideas/"}, "WORK.md": {"WORK.md", "ideas.md"}, "notes/w.md#Open": {"notes/w.md#Open", "notes/ideas.md"},
	} {
		if got := paths(Topics[0], answer); !reflect.DeepEqual(got, want) {
			t.Errorf("tasks in %s: %q, want %q", answer, got, want)
		}
	}
	if got := paths(Topics[1], "DECISIONS.md"); !reflect.DeepEqual(got, []string{"DECISIONS.md", ""}) {
		t.Errorf("decisions in DECISIONS.md: %q", got)
	}
}

func TestFill(t *testing.T) {
	odd := `Jira "core" \ web`
	all := []Choice{{Kind: "task", Home: HomeAgent, Value: odd}, {Kind: "idea"}, {Kind: "decision", Home: markdown.Adapter.Key, Value: "docs/decisions.md"}, {Kind: "unknown", Home: HomeAgent, Value: ownIssues}}
	for name, text := range map[string]string{"as it is": Preset(), "with CRLF": strings.ReplaceAll(Preset(), "\n", "\r\n")} {
		got, err := Fill(text, "the file", all)
		if err != nil || !reflect.DeepEqual(got.Kinds, []string{"task", "decision"}) || got.Chosen != nil {
			t.Fatalf("%s: %+v, %v", name, got, err)
		}
		r, err := Parse(got.Text, "the file")
		if err != nil {
			t.Fatal(err)
		}
		if k, _ := r.Kind("task"); k.Home != HomeAgent || k.Place != odd || !k.NeedsDoneWhen() {
			t.Errorf("%s: task %+v", name, k)
		}
		if k, _ := r.Kind("idea"); k.Home != HomeUndecided {
			t.Errorf("%s: an idea that was put off: %+v", name, k)
		}
		// Every other line stays, comments and line endings included.
		if strings.Contains(text, "\r\n") && strings.Count(got.Text, "\n") != strings.Count(got.Text, "\r\n") {
			t.Errorf("%s: line endings are mixed", name)
		}
		if n := strings.Count(got.Text, "#"); n != strings.Count(text, "#") {
			t.Errorf("%s: comments were lost", name)
		}

		// What was chosen stays, whatever is said later.
		again, err := Fill(got.Text, "the file", []Choice{{Kind: "task", Home: HomeAgent, Value: ownIssues}, {Kind: "decision", Home: markdown.Adapter.Key, Value: "docs/decisions.md"}, {Kind: "fact", Home: markdown.Adapter.Key}})
		if err != nil || !reflect.DeepEqual(again.Chosen, []string{"task"}) || !reflect.DeepEqual(again.Kinds, []string{"fact"}) || !strings.Contains(again.Text, `Jira \"core\"`) {
			t.Errorf("%s: a second choice: %+v, %v", name, again.Chosen, err)
		}
	}

	// A file that says it in another way is left alone, and the lines to write are given.
	inline := "kinds.task = { home = \"undecided\" }\n"
	_, err := Fill(inline, "the file", []Choice{{Kind: "task", Home: HomeAgent, Value: "Jira"}})
	if e := api.AsError(err); err == nil || e.Code != api.CodeConflict || len(e.Hints) != 1 || !strings.Contains(e.Hints[0], `home = "agent"; place = "Jira"`) {
		t.Errorf("a file with an inline table: %v", err)
	}
	// A line in a text of several lines that looks like the one to change is not taken for it.
	decoy := "[kinds.task]\nis = \"\"\"\nhome = \"undecided\"\n\"\"\"\nhome = \"undecided\"\n"
	if got, err := Fill(decoy, "the file", []Choice{{Kind: "task", Home: HomeAgent, Value: ownIssues}}); err == nil {
		t.Errorf("a decoy was changed:\n%s", got.Text)
	}
}

func TestUndecided(t *testing.T) {
	words := func(text string) []string {
		r, err := Parse(text, "the file")
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, topic := range r.Undecided() {
			out = append(out, topic.Words+": "+r.Record(topic))
		}
		return out
	}
	got := words(Preset() + "\n[kinds.experiment]\nhome = \"undecided\"\n")
	if len(got) != 3 || !strings.Contains(got[0], "tasks and ideas: ") || !strings.Contains(got[0], "init --tasks HOME") ||
		!strings.Contains(got[1], "decisions and facts: ") || !strings.Contains(got[1], "init --decisions HOME") ||
		!strings.Contains(got[2], "experiment: ") || !strings.Contains(got[2], "init --home experiment=HOME") {
		t.Errorf("undecided: %q", got)
	}
	half, _ := Fill(Preset(), "the file", []Choice{{Kind: "task", Home: HomeAgent, Value: ownIssues}, {Kind: "decision", Home: HomeAgent, Value: ownIssues}, {Kind: "fact", Home: HomeAgent, Value: ownIssues}})
	if got := words(half.Text); len(got) != 1 || !strings.HasPrefix(got[0], "ideas: ") {
		t.Errorf("with ideas alone undecided: %q", got)
	}
	if s := Shown("a\n" + strings.Repeat("b", 500)); strings.Contains(s, "\n") || len([]rune(s)) != 200 {
		t.Errorf("Shown: %d characters", len([]rune(s)))
	}
}

// Only what says where items go is a part of the choice. A label is none: a repository that
// labels its issues has the home it is asked for already.
func TestASettingThatIsNoPlace(t *testing.T) {
	text := "[kinds.task]\nhome = \"github-issues\"\nlabel = \"triage\"\n[kinds.idea]\nhome = \"" + markdown.Adapter.Key + "\"\npath = \"docs/ideas.md\"\n[kinds.plan]\nhome = \"agent\"\nplace = \"Jira\"\n"
	got, err := Fill(text, "the file", []Choice{{Kind: "task", Home: HomeAgent, Value: ownIssues}, {Kind: "idea", Home: markdown.Adapter.Key, Value: "docs/other.md"}})
	if err != nil || got.Text != text || !reflect.DeepEqual(got.Chosen, []string{"idea"}) {
		t.Errorf("%+v, %v; want only the other file to be another home", got.Chosen, err)
	}
	r, err := Parse(text, "the file")
	if err != nil {
		t.Fatal(err)
	}
	for kind, want := range map[string]string{"task": ownIssues, "idea": "docs/ideas.md", "plan": "Jira"} {
		if k, _ := r.Kind(kind); k.Spot() != want {
			t.Errorf("the spot of %s is %q, want %q", kind, k.Spot(), want)
		}
	}
	if always := Always(); len(always) != 1 || always[0].Home != markdown.Adapter.Key {
		t.Errorf("the homes every project has: %+v", always)
	}
}
