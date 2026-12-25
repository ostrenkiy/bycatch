package cli

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

const nothingToDo = "nothing to do: "

// scheduledShop is a project with two tasks in a file, an offer after two items, and a grooming
// every week.
const scheduledChange = `{"change":1,"title":"Close A","why":"It is built.","lost":"nothing","proof":"code"}` + "\n" + `{"undo":"Git has the old lines."}` + "\n"

func scheduledShop(t *testing.T) *testCLI {
	t.Helper()
	x := healthOnLoop(t, rules.Choice{Kind: "task", Home: "markdown", Value: "docs/tasks.md"})
	x.Real = true
	offerSetting(t, x, 2)
	healthWrite(t, x, "docs/tasks.md", "- **2026-09-02 · A**\n- **2026-09-03 · B**\n")
	healthWrite(t, x, "g.jsonl", `{"place":"docs/tasks.md:1","title":"A","result":"over","why":"built","change":1}`+"\n"+`{"place":"docs/tasks.md:2","title":"B","result":"stays"}`+"\n"+scheduledChange)
	return x
}

// Issue 43, step 3: "a scheduled run leaves a result to approve and changes nothing before that",
// and "a scheduled run does nothing when no place is full, or when an earlier clean-up still
// waits for an answer".
func TestScheduledGroomingFromEndToEnd(t *testing.T) {
	x := scheduledShop(t)
	skips := func(when, why string) {
		t.Helper()
		if out := sortOK(t, x, "groom", "--scheduled"); !strings.HasPrefix(out, nothingToDo) || !strings.Contains(out, why) {
			t.Errorf("%s: want %q:\n%s", when, why, out)
		}
	}
	skips("before anybody switched it on", "switched off")

	out := sortOK(t, x, "groom", "--every", "7d")
	for _, want := range []string{"every 7 days", "Run `", "groom --scheduled`", "Ask the person before"} {
		if !strings.Contains(out, want) {
			t.Errorf("--every does not say %q:\n%s", want, out)
		}
	}
	before, err := os.ReadFile(x.Dir + "/docs/tasks.md")
	if err != nil {
		t.Fatal(err)
	}
	guide := sortOK(t, x, "groom", "--scheduled")
	for _, want := range []string{"Nobody is there to answer", "groom --prepared FILE", "docs/tasks.md"} {
		if !strings.Contains(guide, want) {
			t.Errorf("the run is not told %q:\n%s", want, guide)
		}
	}
	if strings.Contains(guide, "{cmd}") || strings.Contains(guide, "{kinds}") || strings.Contains(guide, "{detail}") || strings.Contains(guide, "Change nothing before the person says yes") {
		t.Errorf("the run is told how to change things, or a placeholder is left:\n%s", guide)
	}

	// A list that forgot something is not put to a person.
	healthWrite(t, x, "half.jsonl", `{"place":"docs/tasks.md:2","title":"B","result":"stays"}`+"\n"+scheduledChange)
	if r := x.run("groom", "--prepared", "half.jsonl"); r.Code != api.ExitFindings || !strings.Contains(r.Stdout, "missing from the results") {
		t.Errorf("a list that forgot an item: exit %d\n%s", r.Code, r.Stdout)
	}
	if out := sortOK(t, x, "groom", "--prepared", "g.jsonl"); !strings.Contains(out, "B-1 waits for a person") {
		t.Errorf("--prepared prints %q", out)
	}
	if out := sortOK(t, x, "sort", "B-1"); !strings.Contains(out, "1. **Close A**") || !strings.Contains(out, "it adds up: 2 results") || !strings.Contains(out, ".jsonl") {
		t.Errorf("the question:\n%s", out)
	}
	_, kept, _ := strings.Cut(sortOK(t, x, "sort", "B-1"), "The whole list: ")
	kept, _, _ = strings.Cut(kept, "\n")
	if after, _ := os.ReadFile(x.Dir + "/docs/tasks.md"); string(after) != string(before) {
		t.Errorf("the run changed the tasks:\n%s", after)
	}

	x.Now = x.Now.Add(30 * 24 * time.Hour)
	skips("while the question waits", "not settled yet")
	sortFails(t, x, api.ExitConflict, "B-1", "groom", "--prepared", "g.jsonl")
	sortOK(t, x, "sort", "B-1", "--answer", "yes to 1", "--owner", "ana")
	skips("answered, and not applied", "not settled yet")

	healthWrite(t, x, "docs/tasks.md", "- **2026-09-03 · B**\n")
	sortOK(t, x, "groom", "--count", kept, "--applied", "--yes", "1")
	sortOK(t, x, "sort", "B-1", "--done")
	skips("right after a grooming", "the next is due on")

	// The app comes at the same hour each week, a little less than a week after the last grooming.
	x.Now = x.Now.Add(7*24*time.Hour - 10*time.Minute)
	skips("a week later, with nothing new", "fewer than 2 items")
	for _, title := range []string{"C", "D"} {
		sortOK(t, x, "add", title, "--why", "x", "--kind", "task", "--done-when", "y")
	}
	sortOK(t, x, "sort", "B-2", "--send", "--owner", "ana")
	sortOK(t, x, "sort", "B-3", "--send", "--owner", "ana")
	if out := sortOK(t, x, "groom", "--scheduled"); strings.HasPrefix(out, nothingToDo) {
		t.Errorf("a week later, with two new items:\n%s", out)
	}
	sortOK(t, x, "groom", "--every", "off")
	skips("switched off again", "switched off")
}

// Where the scheduled run comes by, the brief does not offer the same thing. When it stays away,
// the offer is back.
func TestNoOfferBesideASchedule(t *testing.T) {
	x := scheduledShop(t)
	sortOK(t, x, "groom", "--every", "7d")
	if l := offers(t, x, "s-10"); l == "" {
		t.Error("the schedule was never set up in the app, and nothing is offered")
	}
	sortOK(t, x, "groom", "--scheduled")
	x.Now = x.Now.Add(13 * 24 * time.Hour)
	if l := offers(t, x, "s-11"); l != "" {
		t.Errorf("beside a schedule that runs: %s", l)
	}
	x.Now = x.Now.Add(2 * 24 * time.Hour)
	if l := offers(t, x, "s-12"); l == "" {
		t.Error("the run stays away, and nothing is offered")
	}
}

// The period goes into the file that is there, and nothing else of it changes.
func TestEveryChangesOneLine(t *testing.T) {
	x := scheduledShop(t)
	read := func() string {
		b, err := os.ReadFile(rules.Path(x.Dir))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	was := read()
	sortOK(t, x, "groom", "--every", "14d")
	if got := read(); got != strings.Replace(was, `every = "off"`, `every = "14d"`, 1) || got == was {
		t.Errorf("the file:\n%s", got)
	}
	for name, text := range map[string]string{
		"no line":              strings.Replace(was, "every = \"off\"\n", "", 1),
		"Windows line endings": strings.ReplaceAll(strings.Replace(was, "every = \"off\"\n", "", 1), "\n", "\r\n"),
		"no table":             was[:strings.Index(was, "[groom]")] + was[strings.Index(was, "every = \"off\"\n")+len("every = \"off\"\n"):],
	} {
		healthWrite(t, x, ".bycatch.rules.toml", text)
		sortOK(t, x, "groom", "--every", "7d")
		got := read()
		if !strings.Contains(got, `every = "7d"`) || strings.Count(got, "\n") < strings.Count(text, "\n") || strings.Count(got, "\r\n") != 0 && strings.Count(got, "\r\n") != strings.Count(got, "\n") {
			t.Errorf("%s:\n%q", name, got)
		}
	}
	for _, bad := range []string{"soon", "5m", "-7d", ""} {
		if r := x.run("groom", "--every", bad); r.Code != api.ExitUsage {
			t.Errorf("--every %q: exit %d\n%s", bad, r.Code, r.Stderr)
		}
	}
	sortFails(t, x, api.ExitUsage, "2 steps", "groom", "--every", "7d", "--scheduled")
}

// Sessions can run `groom` without asking, and an inbox can be on a server. So what is not a list
// of results never gets into it, and the refusal does not repeat what the file says.
func TestPreparedTakesNoOtherFile(t *testing.T) {
	x := scheduledShop(t)
	sortOK(t, x, "groom", "--every", "7d")
	list := `{"place":"docs/tasks.md:1","title":"A","result":"over","why":"built"}` + "\n" + `{"place":"docs/tasks.md:2","title":"B","result":"stays"}` + "\n"
	for name, text := range map[string]string{
		"a key":                    "-----BEGIN PRIVATE KEY-----\nsecret-words\n-----END PRIVATE KEY-----\n",
		"a JSON file of an app":    `{"token":"secret-words"}`,
		"a list with a key in it":  list + "secret-words\n",
		"two proposals":            list + `{"proposal":"secret-words"}` + "\n" + `{"proposal":"secret-words"}`,
		"a proposal with an item":  list + `{"proposal":"secret-words","place":"x","title":"y"}`,
		"only a proposal":          `{"proposal":"secret-words"}`,
		"a list without a text":    list,
		"a list with a blank text": list + `{"proposal":" "}`,
	} {
		healthWrite(t, x, "f", text)
		r := x.run("groom", "--prepared", "f")
		if r.Code != api.ExitUsage && r.Code != api.ExitFindings || strings.Contains(r.Stdout+r.Stderr, "secret-words") {
			t.Errorf("%s: exit %d\n%s%s", name, r.Code, r.Stdout, r.Stderr)
		}
	}
	// A list that a scheduled run of v0.5 left can still be carried out.
	healthWrite(t, x, "f", list+`{"proposal":"1. Close A."}`)
	healthWrite(t, x, "docs/tasks.md", "- **2026-09-03 · B**\n")
	sortOK(t, x, "groom", "--count", "f", "--applied")
	if out := sortOK(t, x, "sort"); !strings.Contains(out, "0 waiting for a person") {
		t.Errorf("something got into the inbox:\n%s", out)
	}
}
