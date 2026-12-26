package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/health"
	"github.com/ostrenkiy/bycatch/internal/home"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

// healthOnLoop is a repository on the loop, with its project file and the rules file as given.
func healthOnLoop(t *testing.T, choices ...rules.Choice) *testCLI {
	t.Helper()
	x := newTestCLI(t)
	x.onLoop()
	if choices != nil {
		filled, err := rules.Fill(rules.Preset(), "the preset", choices)
		if err != nil {
			t.Fatal(err)
		}
		healthWrite(t, x, brand.RulesFile(), filled.Text)
	}
	healthWrite(t, x, brand.ProjectFile(), "project = \""+testProject+"\"\n")
	return x
}

func healthWrite(t *testing.T, x *testCLI, name, text string) {
	t.Helper()
	p := filepath.Join(x.Dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

var billTold = home.Told{Entry: home.Entry{Title: "Pay the bill", Pointer: "https://example.com/issues/1"},
	Text: "The bill of the last quarter is due on Monday, says Bo.\n\n**Done when**\n\nthe bill is paid", Updated: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)}

// Issue 22: "On the loop `bycatch health` no longer reports on an empty tracker as if all were well". A
// tracker is the agent's to read (issue 208), and what an older version did there is said to be gone.
func TestHealthReadsNoTracker(t *testing.T) {
	x := healthOnLoop(t, rules.Choice{Kind: "task", Home: rules.HomeAgent, Value: "GitHub Issues of this repository"})
	e := sortFails(t, x, api.ExitConflict, "--from", "health")
	if !strings.Contains(e.Message, "no score") || !strings.Contains(e.Message, "GitHub Issues of this repository") {
		t.Errorf("the message: %s", e.Message)
	}
	if e := sortFails(t, x, api.ExitUsage, "--from", "health", "--online"); !strings.Contains(e.Message, "--online is gone") {
		t.Errorf("a schedule of an older version is told: %s", e.Message)
	}
	if len(x.Homes) != 0 {
		t.Errorf("a home was made: %v", x.Homes)
	}
}

func TestHealthReadsTheFileOfTheTasks(t *testing.T) {
	x := healthOnLoop(t, rules.Choice{Kind: "task", Home: "markdown", Value: "docs/tasks.md"})
	x.Real = true
	healthWrite(t, x, "docs/tasks.md", "# Tasks\n\n- **2026-09-02 · Pay the bill**\n  The bill of the last quarter is due on Monday, says Bo. Done when: the bill is paid.\n  Owner: bo\n- **2026-12-20 · Improve performance**\n  Owner: bo\n")
	out := sortOK(t, x, "health", "--as-of", "2026-12-24")
	for _, want := range []string{"docs/tasks.md", "2 items, 2 open", "ages count from the day in its title", "docs/tasks.md:3", "docs/tasks.md:6", "broken links        not checked: links", "stalled             not checked: no item"} {
		if !strings.Contains(out, want) {
			t.Errorf("the report does not say %q:\n%s", want, out)
		}
	}
	var rep health.Report
	oneJSON(t, sortOK(t, x, "health", "--as-of", "2027-10-24", "--json"), &rep)
	got := map[string]string{}
	for _, f := range rep.Findings {
		got[f.Kind] += f.IDs[0] + " "
	}
	if len(got) != 3 || got[health.KindNoCriteria] != "docs/tasks.md:6 " || got[health.KindVague] != "docs/tasks.md:6 " || got[health.KindUntouched] != "docs/tasks.md:3 " {
		t.Errorf("findings %v", got)
	}
}

// "Where the tasks are in a home Bycatch cannot read, it says so and gives no score."
func TestHealthGivesNoScoreForWhatItCannotRead(t *testing.T) {
	for says, home := range map[string]rules.Choice{
		"--from": {Kind: "task", Home: rules.HomeAgent, Value: "Linear, team Web"},
	} {
		x := healthOnLoop(t, home)
		if e := sortFails(t, x, api.ExitConflict, says, "health"); !strings.Contains(e.Message, "Linear, team Web") {
			t.Errorf("the message does not say where the tasks are: %s", e.Message)
		}
	}
	x := newTestCLI(t)
	healthWrite(t, x, brand.RulesFile(), rules.Preset())
	healthWrite(t, x, brand.ProjectFile(), "project = \""+testProject+"\"\n")
	sortFails(t, x, api.ExitConflict, brand.Cmd("init"), "health")
	for _, says := range []string{brand.Cmd("health", "--from", "FILE"), `{"place":"#12"`, "does not need it"} {
		sortFails(t, x, api.ExitConflict, says, "health")
	}
}

// Any other tool: the agent brings the list.
func TestHealthOfAListThatIsBrought(t *testing.T) {
	x := newTestCLI(t)
	healthWrite(t, x, "l.jsonl", "# from Linear\n"+
		`{"place":"WEB-1","title":"Pay the bill","text":"The bill of the last quarter is due on Monday, says Bo","done_when":"it is paid","active":true,"updated":"2026-11-01T00:00:00Z"}`+"\n"+
		`{"place":"WEB-9","title":"Change","merge":true}`+"\n"+
		`{"place":"WEB-3","title":"Offer a dark theme in the settings of the shop","text":"Two users asked for it this week, and the colours are in one file","type":"Idea","updated":"2026-12-20"}`+"\n"+
		`{"place":"WEB-2","title":"Improve performance","kind":"idea","result":"","to":"","why":""}`+"\n")
	var rep health.Report
	oneJSON(t, sortOK(t, x, "health", "--from", "l.jsonl", "--as-of", "2026-12-24", "--json"), &rep)
	var got []string
	for _, f := range rep.Findings {
		got = append(got, f.Kind+" "+f.IDs[0])
	}
	if strings.Join(got, ", ") != "vague WEB-2, stalled WEB-1" {
		t.Errorf("findings %q", got)
	}
	healthWrite(t, x, "twice.jsonl", strings.Repeat(`{"place":"WEB-1","title":"a"}`+"\n", 2))
	healthWrite(t, x, "bare.jsonl", `{"title":"a"}`)
	sortFails2 := func(says string, args ...string) {
		t.Helper()
		if r := x.run(args...); r.Code != api.ExitUsage || !strings.Contains(r.Stderr, says) {
			t.Errorf("%v: exit %d\n%s", args, r.Code, r.Stderr)
		}
	}
	sortFails2("line 2 has the place of an earlier line", "health", "--from", "twice.jsonl")
	sortFails2("no place or no title", "health", "--from", "bare.jsonl")
	sortFails2("does not go with", "health", "--from", "l.jsonl", "--store", "beads")
}

// Every entry in a file of its own, which is what a new project gets (issue 14).
func TestHealthAndGroomingOfAFolder(t *testing.T) {
	x := healthOnLoop(t, rules.Choice{Kind: "task", Home: "markdown", Value: "docs/tasks/"})
	x.Real = true
	if out := sortOK(t, x, "health"); !strings.Contains(out, "no open item was found there, so the score says nothing") {
		t.Errorf("an empty place reads as one that is well:\n%s", out)
	}
	bill, slow := "docs/tasks/2026-09-02-pay-the-bill.md", "docs/tasks/2026-12-20-improve-performance.md"
	healthWrite(t, x, bill, "# Pay the bill\n\n2026-09-02 · Owner: bo\n\nThe bill of the last quarter is due on Monday, says Bo.\n\nDone when: the bill is paid\n")
	healthWrite(t, x, slow, "# Improve performance\n\n2026-12-20 · Owner: bo\n")
	var rep health.Report
	oneJSON(t, sortOK(t, x, "health", "--as-of", "2027-10-24", "--json"), &rep)
	got := map[string]string{}
	for _, f := range rep.Findings {
		got[f.Kind] += f.IDs[0] + " "
	}
	if len(got) != 3 || got[health.KindNoCriteria] != slow+" " || got[health.KindVague] != slow+" " || got[health.KindUntouched] != bill+" " {
		t.Errorf("findings %v", got)
	}

	list := sortOK(t, x, "groom", "--list")
	list = strings.Replace(list, `"title":"Pay the bill","result":""`, `"title":"Pay the bill","result":"stays"`, 1)
	list = strings.Replace(list, `"title":"Improve performance","result":"","to":"","why":""`, `"title":"Improve performance","result":"over","why":"nobody knows what is slow"`, 1)
	healthWrite(t, x, "g.jsonl", list)
	sortOK(t, x, "groom", "--count", "g.jsonl")
	for _, step := range []struct {
		gone string
		code int
	}{{"", api.ExitFindings}, {slow, api.ExitOK}, {bill, api.ExitFindings}} {
		if step.gone != "" {
			if err := os.Remove(filepath.Join(x.Dir, step.gone)); err != nil {
				t.Fatal(err)
			}
		}
		if r := x.run("groom", "--count", "g.jsonl", "--applied"); r.Code != step.code {
			t.Errorf("without %q: exit %d, want %d\n%s", step.gone, r.Code, step.code, r.Stdout)
		}
	}
}

// Issue 267: the closest items are named as places to read, for one, for a new one and for all.
func TestHealthNamesTheClosest(t *testing.T) {
	x := newTestCLI(t)
	healthWrite(t, x, "l.jsonl", `{"place":"WEB-1","title":"Crash when an order is saved","text":"It ends in order_write."}
{"place":"WEB-2","title":"Footer is grey"}
{"place":"WEB-3","title":"The shop closes itself","text":"Seen in order_write."}
{"place":"https://example.com/i/4","title":"Grey logo"}
`)
	for args, want := range map[string]string{
		"WEB-1": "worded most like \"Crash when an order is saved\", the closest first:\n  WEB-3  \"The shop closes itself\"\nPlaces to read, and no findings",
		"Footer is too long\nThe grey one is fine.": "worded most like \"Footer is too long\", the closest first:\n  WEB-2                    \"Footer is grey\"\n  https://example.com/i/4  \"Grey logo\"\n",
		"all":   "  https://example.com/i/4: WEB-2\n  WEB-1: WEB-3\n  WEB-2: https://example.com/i/4\n  WEB-3: WEB-1\n",
		"Zebra": "no open item shares a word with \"Zebra\"",
	} {
		if out := sortOK(t, x, "health", "--from", "l.jsonl", "--closest", args); !strings.Contains(out, want) {
			t.Errorf("%q: got\n%s\nwant\n%s", args, out, want)
		}
	}
	var got struct{ Closest []health.Close }
	oneJSON(t, sortOK(t, x, "health", "--from", "l.jsonl", "--closest", "WEB-3", "--json"), &got)
	if len(got.Closest) != 1 || got.Closest[0].ID != "WEB-3" || len(got.Closest[0].To) != 1 || got.Closest[0].To[0].ID != "WEB-1" {
		t.Errorf("%+v", got)
	}
	// A place that is on no list is no title of a new item.
	for _, place := range []string{"WEB-9", "#12", "https://example.com/i/9", "docs/tasks.md:3"} {
		sortFails(t, x, api.ExitNotFound, "title of a new item", "health", "--from", "l.jsonl", "--closest", place)
	}
	sortFails(t, x, api.ExitUsage, "", "health", "--from", "l.jsonl", "--closest", " ")
}
