package cli

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/health"
	"github.com/ostrenkiy/bycatch/internal/rules"
	"github.com/ostrenkiy/bycatch/internal/setup"
)

// Issue 43, step 1. On the loop the tracker is empty, and an empty answer read as "all is in
// order". So groom says how grooming goes, and where this project keeps things.
func TestGroomOnTheLoopSaysHow(t *testing.T) {
	x := sortCLI(t)
	out := sortOK(t, x, "groom")
	said := flat(out)
	for what, want := range map[string]string{
		"that it has not looked":          "has not read these places",
		"where ideas go":                  "docs/ideas.md",
		"where decisions go":              "docs/decisions.md",
		"the world before the items":      "what changed around the project",
		"no change before a yes":          "Change nothing before the person says yes",
		"to read before asking":           "Ask the person only what they do not say",
		"what a sandbox needs":            "command on its own, not joined with others",
		"the proof after the change":      "again with --applied, until it says \"Done\"",
		"one message and nothing else":    "nothing before or after it",
		"what a free answer means":        "is a yes to every other number",
		"that a doubt is no yes":          "is no yes to it",
		"how to take one back":            "--last shows how everything stood",
		"few decisions":                   "at most seven changes",
		"a new owner is no result":        "A new owner is not a result",
		"that a decision keeps its words": "keeps its words and its reason",
		"that every item is accounted":    "--ask FILE until it prints a message",
		"evidence":                        "you did not check",
		"what is of another kind":         "what was decided is a decision",
		"a topic in many places":          "one main place",
		"to look for doubles anyway":      "look for doubles, also when you read every item",
		"the closest of a brought list":   "health --from FILE --closest all",
	} {
		if !strings.Contains(said, want) {
			t.Errorf("the guide does not say %s (%q):\n%s", what, want, out)
		}
	}
	if regexp.MustCompile(`\{[a-z]+\}`).MatchString(out) {
		t.Errorf("a placeholder was not filled in:\n%s", out)
	}
	for i, line := range strings.Split(out, "\n") {
		if n := len([]rune(line)); n > 100 {
			t.Errorf("line %d is %d columns wide: %s", i+1, n, line)
		}
	}

	var got struct {
		Guide string `json:"guide"`
	}
	oneJSON(t, sortOK(t, x, "groom", "--json"), &got)
	if got.Guide != out {
		t.Errorf("--json has the guide %q", got.Guide)
	}
}

// What becomes of a detail is the project's setting, and the guide follows it.
func TestGroomGuideFollowsTheSetting(t *testing.T) {
	for _, tt := range []struct{ details, want, not string }{
		{rules.DetailsQuiet, "sort ID --under PLACE", "drops small details"},
		{rules.DetailsDrop, "drops small details", "--under"},
		{rules.DetailsEntry, "gives small details an entry", "--under"},
	} {
		x := sortCLI(t)
		b, err := os.ReadFile(rules.Path(x.Dir))
		if err != nil {
			t.Fatal(err)
		}
		text := strings.Replace(string(b), `details = "quiet"`, `details = "`+tt.details+`"`, 1)
		if err := os.WriteFile(rules.Path(x.Dir), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		if out := flat(sortOK(t, x, "groom")); !strings.Contains(out, tt.want) || strings.Contains(out, tt.not) {
			t.Errorf("%s: want %q and not %q:\n%s", tt.details, tt.want, tt.not, out)
		}
	}
}

// A session finds the guide through the skill, by the words a person uses.
func TestSkillLeadsToGrooming(t *testing.T) {
	text := setup.SkillText()
	head, body, _ := strings.Cut(strings.TrimPrefix(text, "---\n"), "\n---\n")
	if !strings.Contains(head, "groom") || !strings.Contains(body, "`"+brand.Cmd("groom")+"`") {
		t.Errorf("the skill does not lead to %s:\n%s", brand.Cmd("groom"), text)
	}
}

// Agents that were asked for a clean-up opened the help page and never the guide. So the page
// brings it, to an agent in a repository on the loop, and nobody else has to scroll past it.
func TestGroomHelpBringsTheGuideToAnAgent(t *testing.T) {
	x := sortCLI(t)
	guide := sortOK(t, x, "groom")
	help := sortOK(t, x, "groom", "--help")
	if !strings.HasPrefix(help, commandHelp(registry["groom"])) || !strings.HasSuffix(help, guide) {
		t.Errorf("the help page does not end with the guide:\n%s", help)
	}
	for _, want := range []string{"Look into the code for every task", "Neither is age"} {
		if !strings.Contains(guide, want) {
			t.Errorf("the guide does not say %q", want)
		}
	}
}

func TestGroomHelpAloneWithoutTheLoop(t *testing.T) {
	x := newTestCLI(t)
	if r := x.run("groom", "--help"); r.Code != 0 || r.Stdout != commandHelp(registry["groom"]) {
		t.Errorf("exit %d:\n%s", r.Code, r.Stdout)
	}
}

// The rules of the check see words and dates. What they cannot see is said where the agent reads.
func TestHealthSaysWhatItCannotSee(t *testing.T) {
	said := healthUnseen(&health.Report{Store: healthList})
	for _, want := range []string{"Open the code", brand.Cmd("health", "--from", "FILE", "--closest", "all"), "begin and leave", "comes with --from FILE"} {
		if !strings.Contains(said, want) {
			t.Errorf("the check does not say %q:\n%s", want, said)
		}
	}
	said = healthUnseen(&health.Report{Store: "markdown", Alike: make([][2]health.Named, 1)})
	for _, want := range []string{"each pair above", brand.Cmd("health", "--closest", "all")} {
		if !strings.Contains(said, want) {
			t.Errorf("with pairs the check does not say %q:\n%s", want, said)
		}
	}
}
