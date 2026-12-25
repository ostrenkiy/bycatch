package cli

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/home"
	"github.com/ostrenkiy/bycatch/internal/homes"
	"github.com/ostrenkiy/bycatch/internal/project"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

// newHomesCLI is a repository in which tasks go to a tool that only the agent reaches, and what was
// decided into files.
func newHomesCLI(t *testing.T) *testCLI {
	t.Helper()
	x := newTestCLI(t)
	x.choose(homes.Example)
	return x
}

// choose writes rules by which tasks and ideas go to a tool, and what was decided into docs/notes/;
// with no tool nothing is chosen.
func (x *testCLI) choose(tool string) {
	x.t.Helper()
	text := rules.Preset()
	if tool != "" {
		var given []rules.Choice
		for _, kind := range []string{"task", "idea"} {
			given = append(given, rules.Choice{Kind: kind, Home: rules.HomeAgent, Value: tool})
		}
		for _, kind := range []string{"decision", "fact"} {
			given = append(given, rules.Choice{Kind: kind, Home: "markdown", Value: "docs/notes/"})
		}
		out, err := rules.Fill(text, "the preset", given)
		if err != nil {
			x.t.Fatal(err)
		}
		text = out.Text
	}
	if err := os.WriteFile(rules.Path(x.Dir), []byte(text), 0o644); err != nil {
		x.t.Fatal(err)
	}
}

func asAgent(x *testCLI, name string) *testCLI {
	x.Env[project.EnvActor], x.Env[project.EnvActorKind] = name, "agent"
	return x
}

var testTitle = regexp.MustCompile(`Test note ([A-Z0-9]{6}), please ignore`)

func TestHomesAreTestedByTheAgentThatReachesThem(t *testing.T) {
	x := asAgent(newHomesCLI(t), "one")
	contains(t, "homes", sortOK(t, x, "homes"), "task, idea", homes.Example, "not tested yet", "homes --test")

	out := sortOK(t, x, "homes", "--test")
	contains(t, "the test", out, "+ decision, fact", "works: the test note was written, read back and deleted again", "yours to test", "Read it back by its address", "homes --seen ADDRESS")
	title := testTitle.FindString(out)
	if title == "" {
		t.Fatalf("no title for the agent:\n%s", out)
	}
	const at = "https://tracker.example.test/WEB-12"
	// Until the note was read back, the home does not count as working.
	contains(t, "homes", sortOK(t, x, "homes"), "not tested yet", "works: a home for tests, tested")

	sortFails(t, x, api.ExitUsage, "--seen needs --read", "homes", "--seen", at)
	sortFails(t, x, api.ExitUsage, "not an address", "homes", "--seen", "WEB-12", "--read", title, "--site", "Acme")
	sortFails(t, x, api.ExitNotFound, "no test of the last day has the code", "homes", "--seen", at, "--read", "Some other task", "--site", "Acme")
	contains(t, "the proof", sortOK(t, x, "homes", "--seen", at, "--read", title, "--site", "Acme, at tracker.example.test", "--left", "archived"),
		"works: the test note was read back from Acme, at tracker.example.test", "archived")
	contains(t, "homes", sortOK(t, x, "homes"), "works: Acme, at tracker.example.test, tested")
	sortFails(t, x, api.ExitNotFound, "no test of the last day", "homes", "--seen", at, "--read", title, "--site", "Acme")

	// Another agent has connectors of its own, and another name is another home.
	contains(t, "homes, for another agent", sortOK(t, asAgent(x, "two"), "homes"), "not tested yet by you; works with one: Acme")
	asAgent(x, "somebody").Env[project.EnvActorKind] = "person"
	if out := sortOK(t, x, "homes"); !strings.Contains(out, "  works with one: Acme") || strings.Contains(out, "not tested yet") {
		t.Errorf("a person does not see what their agent tested:\n%s", out)
	}
	asAgent(x, "one")
	x.choose(homes.Example + " and mobile")
	contains(t, "homes with another name", sortOK(t, x, "homes"), "not tested yet")
}

func TestHomesAtATerminal(t *testing.T) {
	x := newHomesCLI(t)
	x.Env[project.EnvActorKind] = "person"
	out := sortOK(t, x, "homes", "--test")
	contains(t, "the test", out, "only your agent reaches it", "+ decision, fact")
	if strings.Contains(out, "--seen") || testTitle.MatchString(out) {
		t.Errorf("a person is told what an agent does:\n%s", out)
	}
	// One kind alone.
	if out := sortOK(t, x, "homes", "--test", "fact"); strings.Contains(out, "your agent") {
		t.Errorf("another kind is tested:\n%s", out)
	}
	sortFails(t, x, api.ExitUsage, "a kind goes with --test", "homes", "fact")
}

func TestHomesThatDoNotWork(t *testing.T) {
	x := newHomesCLI(t)
	sortOK(t, x, "homes", "--test", "decision")
	fake := x.home("markdown")
	fake.Untested = home.Refuse("the folder is read only").Hint("give yourself the right to write there")
	r := x.run("homes", "--test")
	if r.Code != api.ExitFailure {
		t.Errorf("exit %d", r.Code)
	}
	contains(t, "the test", r.Stdout, "does not work: the folder is read only", "try: give yourself the right", "stay in the inbox until it does")
	// What worked before does not any more.
	contains(t, "homes", sortOK(t, x, "homes"), "docs/notes/", "not tested yet")
}

func TestHomesSuggest(t *testing.T) {
	x := newTestCLI(t)
	x.choose("")
	sortFails(t, x, api.ExitNotFound, "nothing to test", "homes", "--test")
	asAgent(x, "one")
	contains(t, "homes", sortOK(t, x, "homes"), "no home yet", "Suggested", "homes --with TOOL", "ask the person in one short message", "do not note it", "All as suggested:  ")

	var tried, untried string
	for _, h := range homes.All() {
		if h.Adapter == nil && h.Connectors != nil && h.Offer.Ends == homes.EndsByWork {
			if h.Tried && h.Former == nil && tried == "" {
				tried = h.Name
			} else if !h.Tried && untried == "" {
				untried = h.Name
			}
		}
	}
	out := sortOK(t, x, "homes", "--with", tried, "--with", untried)
	contains(t, "homes with connectors", out, "Found: "+tried+", "+untried, "task, idea: "+tried, "nobody has tried it with", untried+"\n")
	if strings.Contains(out, "homes --with TOOL") {
		t.Errorf("asks for what was said:\n%s", out)
	}
	if n := strings.Count(out, "\n"); n > 24 {
		t.Errorf("%d lines:\n%s", n, out)
	}

	var res homesResult
	if err := json.Unmarshal([]byte(sortOK(t, x, "homes", "--with", tried, "--json")), &res); err != nil || len(res.Advice) != 4 || len(res.Homes) != 1 {
		t.Errorf("--json: %+v, %v", res, err)
	}
}

func TestTheCodeOfATestIsForgotten(t *testing.T) {
	var p proofs
	at := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	p.ask(asked{Key: proofKey{Spot: "a"}, Code: "ABC234", At: at})
	if p.asked("Test note ABC234, please ignore", at.Add(time.Hour)) == nil || p.asked("Test note ABC2345", at) != nil || p.asked("Test note ABC234", at.Add(25*time.Hour)) != nil {
		t.Error("the code counts when it should not, or the other way round")
	}
}

// The same words can mean another place in every project, and then a test in one says nothing about
// another. A place that is the same everywhere is tested once.
func TestATestCountsForItsPlace(t *testing.T) {
	key := func(name, place string) proofKey {
		h := &homesRun{cfg: &project.Config{Project: name}}
		return h.key(rules.Kind{Place: place})
	}
	own := 0
	for _, h := range homes.All() {
		if h.Former != nil {
			own++
			if key("one", h.Place) == key("two", h.Place) {
				t.Errorf("a test of %q in one project counts for another", h.Place)
			}
		}
	}
	if own == 0 || key("one", homes.Example) != key("two", homes.Example) {
		t.Errorf("%d places of a project's own; %q is tested in every project", own, homes.Example)
	}
}
