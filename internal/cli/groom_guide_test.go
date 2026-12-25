package cli

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/rules"
	"github.com/ostrenkiy/bycatch/internal/setup"
)

// Issue 43, step 1. On the loop the tracker is empty, and an empty answer read as "all is in
// order". So groom says how grooming goes, and where this project keeps things.
func TestGroomOnTheLoopSaysHow(t *testing.T) {
	x := sortCLI(t)
	x.Fake.reply(api.OpGroom, api.GroomResult{Findings: []api.Finding{}})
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
		"how to take one back":            "undo each item of 2",
		"few decisions":                   "at most seven changes",
		"a new owner is no result":        "A new owner is not a result",
		"that a decision keeps its words": "keeps its words and its reason",
		"that every item is accounted":    "--ask FILE until it prints a message",
		"evidence":                        "you did not check",
		"what is of another kind":         "what was decided is a decision",
		"a topic in many places":          "one main place",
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
		api.GroomResult
		Guide string `json:"guide"`
	}
	oneJSON(t, sortOK(t, x, "groom", "--json"), &got)
	if got.Guide != out || got.Findings == nil {
		t.Errorf("--json has the guide %q beside the result %+v", got.Guide, got.GroomResult)
	}
}

// The findings of a tracker that is still in use come first, as they were.
func TestGroomOnTheLoopKeepsTheTrackersFindings(t *testing.T) {
	x := sortCLI(t)
	x.Fake.reply(api.OpGroom, readFixGroom())
	if out := sortOK(t, x, "groom"); !strings.HasPrefix(out, expand(readFixGroomText)+"\n") || !strings.Contains(out, "at most seven") {
		t.Errorf("groom prints:\n%s", out)
	}
	if r := x.run("groom", "--check"); r.Code != api.ExitFindings {
		t.Errorf("--check with findings: exit %d", r.Code)
	}
}

// A script that asks whether all is clean gets no yes about places nobody has read.
func TestGroomCheckOnTheLoopGivesNoAllClear(t *testing.T) {
	x := sortCLI(t)
	x.Fake.reply(api.OpGroom, api.GroomResult{Findings: []api.Finding{}})
	sortFails(t, x, api.ExitConflict, brand.Cmd("groom"), "groom", "--check")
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
		x.Fake.reply(api.OpGroom, api.GroomResult{Findings: []api.Finding{}})
		if out := flat(sortOK(t, x, "groom")); !strings.Contains(out, tt.want) || strings.Contains(out, tt.not) {
			t.Errorf("%s: want %q and not %q:\n%s", tt.details, tt.want, tt.not, out)
		}
	}
}

// A session finds the guide through the skill, by the words a person uses.
func TestSkillLeadsToGrooming(t *testing.T) {
	text := setup.LoopSkillText()
	head, body, _ := strings.Cut(strings.TrimPrefix(text, "---\n"), "\n---\n")
	if !strings.Contains(head, "groom") || !strings.Contains(body, "`"+brand.Cmd("groom")+"`") {
		t.Errorf("the skill does not lead to %s:\n%s", brand.Cmd("groom"), text)
	}
}
