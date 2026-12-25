package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/home"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

func overviewTold(title, at string, change func(*home.Told)) home.Told {
	t := home.Told{Entry: home.Entry{Title: title, Pointer: home.Pointer(at)}}
	if change != nil {
		change(&t)
	}
	return t
}

func overviewSays(t *testing.T, out string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(out, w) {
			t.Errorf("the overview does not say %q:\n%s", w, out)
		}
	}
}

// Issue 35: what waits for a person comes first, whatever it is; then what they marked as next; and
// what is in progress is a number, except for what stands still.
func TestOverviewShowsWhatWaitsFirst(t *testing.T) {
	x := healthOnLoop(t)
	day := x.Now.UTC().Truncate(24 * time.Hour)
	tracker := x.home("tracker")
	tracker.Told = []home.Told{
		overviewTold("A change", "https://example.com/pull/9", func(t *home.Told) { t.Merge = true }),
		overviewTold("Undecided and next", "u1", func(t *home.Told) { t.Waits, t.Next = true, true }),
		overviewTold("Due today", "u2", func(t *home.Told) { t.LookOn = day }),
		overviewTold("Due next week", "u3", func(t *home.Told) { t.LookOn = day.AddDate(0, 0, 7) }),
		overviewTold("Marked", "u4", func(t *home.Told) { t.Next = true }),
		overviewTold("Moving", "u5", func(t *home.Told) { t.Active, t.Updated = true, x.Now }),
		overviewTold("Standing", "u6", func(t *home.Told) { t.Active, t.Updated = true, x.Now.AddDate(0, 0, -6) }),
		overviewTold("Untouched", "u7", nil),
	}
	sortOK(t, x, "add", "Which colour?", "--why", "x", "--kind", "question")
	sortOK(t, x, "add", "Prepared", "--why", "x", "--kind", "task", "--done-when", "done")
	sortOK(t, x, "sort", "B-2", "--ask", "--owner", "ana")
	sortOK(t, x, "add", "Not sorted", "--why", "x")

	out := sortOK(t, x, "prime", "--overview", "--limit", "9")
	overviewSays(t, out, "waits for a person: 5\n", "next: 1 marked, 1 others open\n", "in progress: 2\n", "\"Standing\" · u6 · no change for 6d\n", "put off: 1, the first until "+day.AddDate(0, 0, 7).Format(time.DateOnly)+"\n",
		"unsorted leftovers: 1", "from the inbox of this computer and ", "sort ID ID --yes --by NAME", "--answer TEXT --owner NAME")
	at := -1
	for _, title := range []string{"Prepared", "Which colour?", "A change", "Undecided and next", "Due today", "Marked", "Standing", "Moving"} {
		i := strings.Index(out, `"`+title+`"`)
		if i <= at {
			t.Errorf("%q is missing or out of order:\n%s", title, out)
		}
		at = i
	}
	for _, title := range []string{"Due next week", "Untouched", "Not sorted", "call it your suggestion"} {
		if strings.Contains(out, title) {
			t.Errorf("the overview names %q:\n%s", title, out)
		}
	}
	if out := sortOK(t, x, "prime", "--overview", "--limit", "2"); !strings.Contains(out, "+3 more") || strings.Contains(out, "A change") {
		t.Errorf("--limit 2:\n%s", out)
	}
	var o overview
	oneJSON(t, sortOK(t, x, "prime", "--overview", "--json"), &o)
	if len(o.Proposed) != 1 || len(o.Questions) != 1 || len(o.Ready) != 1 || len(o.Decide) != 1 || len(o.Due) != 1 || len(o.Next) != 1 || len(o.Active) != 2 || len(o.Open) != 1 || o.Later != 1 || o.Unsorted != 1 {
		t.Errorf("%+v", o)
	}
	if len(tracker.Sent()) != 0 {
		t.Error("the overview sent something")
	}
}

// The owner, 2026-12-25: no mark of Bycatch's own. If nothing is marked, the agent suggests one, and for
// that it gets the reasons.
func TestOverviewGivesReasonsWhereNothingIsMarked(t *testing.T) {
	x := healthOnLoop(t)
	x.home("tracker").Told = []home.Told{billTold}
	out := sortOK(t, x, "prime", "--overview")
	overviewSays(t, out, "waits for a person: nothing\n", "next: nothing is marked, 1 open\n", "why: The bill of the last quarter", "in progress: 0\n", "knows the inbox and the tasks only", "suggest one of the open tasks")
}

// A tracker that cannot be read hides nothing of the inbox, and is not taken for an empty one.
func TestOverviewSaysWhatItCouldNotRead(t *testing.T) {
	x := healthOnLoop(t)
	x.home("tracker").Fail = home.Unreached("it did not answer")
	sortOK(t, x, "add", "Which colour?", "--why", "x", "--kind", "question")
	out := sortOK(t, x, "prime", "--overview")
	overviewSays(t, out, "not read: ", "it did not answer", "waits for a person: 1\n")
	if strings.Contains(out, "\nnext:") || strings.Contains(out, "\nin progress:") {
		t.Errorf("speaks of tasks it did not see:\n%s", out)
	}
}

// Any other tool: the agent brings the list, with the marks it has there.
func TestOverviewTakesAList(t *testing.T) {
	x := healthOnLoop(t, rules.Choice{Kind: "task", Home: "agent", Value: "Linear"})
	overviewSays(t, sortOK(t, x, "prime", "--overview"), "not read: Linear: ", "prime --overview --from -")
	day := x.Now.UTC().Format(time.DateOnly)
	x.Stdin = `{"place":"SHOP-9","title":"New basket","merge":true}` + "\n" + `{"place":"SHOP-3","title":"Old idea","look_on":"` + day + `","updated":"2026-01-02T03:04:05Z"}` + "\n" + `{"place":"SHOP-1","title":"Costs","next":true}` + "\n" + `{"place":"SHOP-2","title":"Basket","waits":true}` + "\n"
	out := sortOK(t, x, "prime", "--overview", "--from", "-")
	overviewSays(t, out, `"Costs" · SHOP-1`, "next: 1 marked", `"Basket" · SHOP-2`, "waits for a person: 3\n", "the list that was brought", "merge", `"New basket" · SHOP-9`, "look again", `"Old idea" · SHOP-3`)
	if strings.Contains(out, "not read") {
		t.Errorf("the list is there:\n%s", out)
	}
	x.Stdin = `{"place":"SHOP-1","title":"Costs","look_on":"next week"}`
	sortFails(t, x, api.ExitUsage, "2026-12-24", "prime", "--overview", "--from", "-")
	sortFails(t, x, api.ExitUsage, "", "prime", "--overview", "--limit", "-1")
	sortFails(t, x, api.ExitUsage, "from stdin", "prime", "--overview", "--from", "list.jsonl")
	sortFails(t, x, api.ExitUsage, "--overview", "prime", "--from", "-")
}

// A project that Bycatch read GitHub for up to v0.5.1 (issue 208): its rules file stays as it is, and
// the agent learns what to bring, with the marks that the file names.
func TestOverviewOfAProjectThatUsedGitHub(t *testing.T) {
	x := healthOnLoop(t)
	healthWrite(t, x, brand.RulesFile(), "[kinds.task]\nhome = \"github-issues\"\nneeds = [\"done-when\"]\ntype = \"Task\"\nwaits_label = \"needs-decision\"\n[kinds.idea]\nhome = \"github-issues\"\nlook_again = \"30d\"\n[kinds.question]\nhome = \"buffer\"\n")
	overviewSays(t, sortOK(t, x, "prime", "--overview"), "not read: GitHub Issues of this repository: yours to read",
		"changes that are ready for a merge", `There "waits": true for the label "needs-decision", "look_on" from the date field "Look again on"`)
	if len(x.Homes) != 0 {
		t.Errorf("a home was made: %v", x.Homes)
	}
}

// What the rules file asks of an issue comes with a way to set it, and with the wish to hear when it failed: in
// a trial every agent left the type out, and one gave a wrong reason.
func TestSortSaysHowToSetATypeOnGitHub(t *testing.T) {
	x := healthOnLoop(t)
	healthWrite(t, x, brand.RulesFile(), "[kinds.idea]\nhome = \"github-issues\"\ntype = \"Idea\"\n[kinds.question]\nhome = \"buffer\"\n")
	sortOK(t, x, "add", "A dark theme", "--why", "Two users asked.", "--kind", "idea")
	out := sortOK(t, x, "sort", "B-1", "--send", "--owner", "ana")
	overviewSays(t, out, "with       the type \"Idea\"\n",
		"With gh, make the issue first, then set\n  the type: gh api -X PATCH", "tell the person which and what the tool answered")
	if strings.Contains(out, "Mark it as") {
		t.Errorf("the type marks the idea already:\n%s", out)
	}
}
