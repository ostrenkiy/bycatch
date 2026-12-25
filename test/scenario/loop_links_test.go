package scenario

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/bintest"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/rules"
	"github.com/ostrenkiy/bycatch/internal/rules/rulestest"
)

// Issue 38: "In a scratch project whose home is GitHub Issues, one whose home is a tool without an
// adapter, and one whose home is a file, a reader gets from the item to the change and back." The
// change is the agent's to make. What Bycatch does is to say, for each home, what the two have to say.
func TestLoopItemAndChangeNameEachOther(t *testing.T) {
	const backByItself, backByHand = "shows the change by itself", "then add the address of the change to the item"
	for name, c := range map[string]struct {
		home string   // the home of tasks, as a person names it
		at   string   // where the agent puts the item, for a tool without an adapter
		says []string // what the answer says
	}{
		"GitHub Issues":         {"github", loopIssue, []string{`says "Closes example/repo#12", in its commit message`, "description", backByItself}},
		"a tracker, no adapter": {"Linear, team Web", "https://linear.app/acme/issue/ENG-12/login", []string{`says "Fixes ENG-12"`, "title", backByItself}},
		"a tool nobody foresaw": {"the wall in room 4", "https://wall.example.com/cards/77", []string{`says "https://wall.example.com/cards/77"`, backByHand}},
		"a file":                {"docs/tasks.md", "", []string{"ends the entry in the same commit"}},
	} {
		t.Run(name, func(t *testing.T) {
			w := bintest.NewWorld(t, bintest.Local)
			a := w.ClaudeCode("sess-a")
			choice, bad := rules.ParseChoice("--tasks", "task", c.home)
			if bad != nil {
				t.Fatal(bad)
			}
			filled, err := rules.Fill(rules.Preset(), "the preset", []rules.Choice{choice})
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(rules.Path(a.Dir), []byte(filled.Text), 0o644); err != nil {
				t.Fatal(err)
			}
			id := loopNote(t, a, "Fix the login")
			out := a.Run("sort", id, "--send", "--kind", "task", "--owner", "ana", "--done-when", "it works").OK().Stdout
			if c.at != "" {
				out = a.Run("sort", id, "--placed", c.at, "--owner", "ana").OK().Stdout
			}
			later := a.Run("sort", id).OK().Stdout // the session that makes the change asks again
			for _, want := range c.says {
				if !strings.Contains(out, want) || !strings.Contains(later, want) {
					t.Errorf("%q is missing in\n%s\nor in\n%s", want, out, later)
				}
			}
		})
	}
}

// "Each of the three settings does what it says", and "with the default, a change without an item
// brings no question and no new item".
func TestLoopSettingForLinks(t *testing.T) {
	for setting, says := range map[string]string{
		`changes = "item"`:   "A change without one is fine",
		`changes = "always"`: "make one first",
		`changes = "off"`:    "",
	} {
		w := bintest.NewWorld(t, bintest.Local)
		a := w.ClaudeCode("sess-a")
		text := strings.Replace(rulestest.ByAgent(), `changes = "item"`, setting, 1)
		if err := os.WriteFile(rules.Path(a.Dir), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		a.Run("init").OK()
		agents, err := os.ReadFile(filepath.Join(a.Dir, "AGENTS.md"))
		if err != nil {
			t.Fatal(err)
		}
		if on := strings.Contains(string(agents), "Closes #12"); on != (says != "") || !strings.Contains(string(agents), says) {
			t.Errorf("%s: AGENTS.md says\n%s", setting, agents)
		}
		id := loopNote(t, a, "Fix the login")
		a.Run("sort", id, "--send", "--kind", "task", "--owner", "ana", "--done-when", "it works").OK()
		out := a.Run("sort", id, "--placed", "https://linear.app/acme/issue/ENG-12", "--kind", "task", "--owner", "ana", "--done-when", "it works").OK().Stdout
		if on := strings.Contains(out, "Fixes ENG-12"); on != (says != "") {
			t.Errorf("%s: %s says\n%s", setting, brand.Cmd("sort"), out)
		}
		// Work that has no item: the end of the turn asks nothing.
		if asked := loopStop(t, a, "sess-b", false); asked != "" {
			t.Errorf("%s: a session without a leftover is asked:\n%s", setting, asked)
		}
	}
}
