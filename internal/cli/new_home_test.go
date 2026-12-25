package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/home"
	"github.com/ostrenkiy/bycatch/internal/home/hometest"
	"github.com/ostrenkiy/bycatch/internal/homes"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

// Issue 24: a home is added with one entry, and nothing else is touched. The tool here is made
// up, and the entry is all that these tests give.

// A description alone: init recognises the tool, advises it with a reason, and the agent is told
// what to put there.
func TestANewToolIsADescription(t *testing.T) {
	x := homesRepo(t, "https://git.plankton.test/ana/shop")
	if r := x.run("init", "--json"); strings.Contains(r.Stdout, `"home":"Plankton`) {
		t.Fatalf("the made-up tool is known already:\n%s", r.Stdout)
	}
	t.Cleanup(homes.Extend(homes.Home{Name: "Plankton", Offer: homes.Tracker, Item: "a drop",
		Words: []string{"plankton"}, Connectors: []string{"plankton"}, Hosts: []string{"plankton.test"}}))

	r := x.run("init")
	for _, want := range []string{"a Git remote on git.plankton.test", "task      Plankton, as a drop", "good fit: it can be closed", "'task=Plankton, as a drop'"} {
		if !strings.Contains(r.Stdout, want) {
			t.Errorf("init does not say %q:\n%s", want, r.Stdout)
		}
	}
	if err := os.WriteFile(filepath.Join(x.Dir, ".mcp.json"), []byte(`{"mcpServers":{"my-plankton":{}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if r := x.run("init"); !strings.Contains(r.Stdout, "a connector for Plankton in .mcp.json") {
		t.Errorf("its connector is not recognised:\n%s", r.Stdout)
	}
	// Chosen for a decision, what it lacks is said, as for any tracker.
	if r := x.run("init", "--tasks", "Plankton, as a drop", "--home", "decision=Plankton"); !strings.Contains(r.Stdout, "poor fit: once closed it looks over") {
		t.Errorf("the choice:\n%s", r.Stdout)
	}
	sortOK(t, x, "add", "Fix the login", "--why", "It fails.", "--kind", "task")
	if out := sortOK(t, x, "sort", "B-1", "--send", "--owner", "ana", "--done-when", "50 runs pass"); !strings.HasPrefix(out, "B-1 goes to: Plankton, as a drop\n") {
		t.Errorf("the send:\n%s", out)
	}
}

// An adapter: its key, its setting with the check, its answers, what is missing on the machine
// and the send itself all come from the entry.
func TestANewAdapterIsAnEntry(t *testing.T) {
	shelf := &hometest.Fake{}
	var at home.Place
	t.Cleanup(homes.Extend(homes.Home{Name: "The Shelf", Offer: homes.Tracker, Words: []string{"shelf"}, Hosts: []string{"shelf.test"},
		Adapter: &home.Adapter{
			Key: "shelf", Answers: []string{"shelf"}, Doc: "a slip on the shelf",
			Settings: []home.Setting{{Key: "room", Check: func(v string) (string, string) {
				if strings.Contains(v, " ") {
					return "a room with a blank in it", "write it as room = \"hall\""
				}
				return "", ""
			}}},
			Default:  func(kind string) string { return kind + "-room" },
			Goes:     func(set home.Settings) string { return "a slip in " + set["room"] },
			New:      func(p home.Place) home.Home { at = p; return shelf },
			Together: true,
			Program:  &home.Program{Name: "shelve", Called: "the shelf program (shelve)"},
			Ready: func(m home.Machine, what string) []string {
				if !m.Has("shelve") {
					return []string{what + ", and shelve is not on PATH"}
				}
				return nil
			},
		}}))

	x := homesRepo(t, "https://shelf.test/ana/shop")
	x.Real = true
	r := x.run("init")
	if !strings.Contains(r.Stdout, "task-room") || !strings.Contains(r.Stdout, "it takes the shelf program (shelve), which is not on PATH") {
		t.Errorf("the advice:\n%s", r.Stdout)
	}
	if text, _ := os.ReadFile(rules.Path(x.Dir)); !strings.Contains(string(text), "a slip on the shelf") {
		t.Errorf("the rules file does not explain the home:\n%s", text)
	}
	if help := x.run("init", "--help").Stdout; !strings.Contains(strings.Join(strings.Fields(help), " "), "files, shelf, ") {
		t.Errorf("the help:\n%s", help)
	}
	r = x.run("init", "--home", "task=shelf")
	if r.Code != api.ExitOK || !strings.Contains(r.Stdout, "a slip in task-room") || !strings.Contains(r.Stdout, "The Shelf was chosen for task, and shelve is not on PATH") {
		t.Errorf("the choice: exit %d\n%s%s", r.Code, r.Stdout, r.Stderr)
	}
	sortOK(t, x, "add", "Fix the login", "--why", "It fails.", "--kind", "task")
	if out := sortOK(t, x, "sort", "B-1", "--send", "--owner", "ana", "--done-when", "50 runs pass"); out != "+ B-1 sent to fake://items/1\n" {
		t.Errorf("the send prints %q", out)
	}
	if sent := shelf.Sent(); len(sent) != 1 || sent[0].Title != "Fix the login" || at.Set["room"] != "task-room" || at.Run == nil || at.Run.Has("git") {
		t.Errorf("sent %+v, made for %+v", sent, at)
	}

	// The rules file is held to the entry.
	for text, says := range map[string]string{
		"[kinds.task]\nhome = \"shelf\"\nroom = \"a b\"\n": "gives the kind task a room with a blank in it",
		"[kinds.task]\nhome = \"agent\"\nroom = \"a\"\n":   "gives the kind task a room, which only the home shelf takes",
		"[kinds.task]\nhome = \"shelf\"\nplace = \"a\"\n":  "gives the kind task a place, which only the home agent takes",
	} {
		if _, err := rules.Parse(text, "the file"); err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("%q: %v, want %q", text, err, says)
		}
	}
}
