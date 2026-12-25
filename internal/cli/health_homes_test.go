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

// Issue 22: "On the loop `bycatch health` no longer reports on an empty tracker as if all were well",
// and "Without being asked it makes no network call, and a test holds that."
func TestHealthAsksATrackerOnlyWhenAsked(t *testing.T) {
	x := healthOnLoop(t)
	x.home("github-issues").Told = []home.Told{billTold}
	e := sortFails(t, x, api.ExitConflict, "--online", "health")
	if !strings.Contains(e.Message, "no score") {
		t.Errorf("without --online: %s", e.Message)
	}

	var rep health.Report
	oneJSON(t, sortOK(t, x, "health", "--online", "--as-of", "2026-12-24", "--json"), &rep)
	if rep.Open != 1 || len(rep.Findings) != 1 || rep.Findings[0].Kind != health.KindUntouched {
		t.Errorf("the tracker is read as %+v", rep)
	}
}

// The network is reached through the program of a home, and a home is made only once it was asked for.
func TestHealthMakesNoHomeUnasked(t *testing.T) {
	x := healthOnLoop(t)
	sortFails(t, x, api.ExitConflict, "--online", "health")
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
	oneJSON(t, sortOK(t, x, "health", "--as-of", "2026-12-24", "--json"), &rep)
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
		if e := sortFails(t, x, api.ExitConflict, says, "health", "--online"); !strings.Contains(e.Message, "Linear, team Web") {
			t.Errorf("the message does not say where the tasks are: %s", e.Message)
		}
	}
	x := newTestCLI(t)
	healthWrite(t, x, brand.RulesFile(), rules.Preset())
	healthWrite(t, x, brand.ProjectFile(), "project = \""+testProject+"\"\n")
	sortFails(t, x, api.ExitConflict, brand.Cmd("init"), "health")
}

// Any other tool: the agent brings the list.
func TestHealthOfAListThatIsBrought(t *testing.T) {
	x := newTestCLI(t)
	healthWrite(t, x, "l.jsonl", "# from Linear\n"+
		`{"place":"WEB-1","title":"Pay the bill","text":"The bill of the last quarter is due on Monday, says Bo","done_when":"it is paid","active":true,"updated":"2026-11-01T00:00:00Z"}`+"\n"+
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
	sortFails2("does not go with", "health", "--from", "l.jsonl", "--online")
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
	oneJSON(t, sortOK(t, x, "health", "--as-of", "2026-12-24", "--json"), &rep)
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
