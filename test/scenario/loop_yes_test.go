package scenario

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/bintest"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/loop"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

// askFirst has a repository on the loop ask a person before items of these kinds go home.
func askFirst(t *testing.T, a *bintest.Actor, kinds ...string) {
	t.Helper()
	data, err := os.ReadFile(rules.Path(a.Dir))
	if err != nil {
		t.Fatal(err)
	}
	text, err := rules.SetAskFirst(string(data), brand.RulesFile(), kinds)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rules.Path(a.Dir), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// "Done when" of issue 74: "In a scratch project whose rules file says ask first, a session
// prepares two tasks and the next brief lists both as waiting for a person, not as unsorted. One
// approval sends both as prepared, a refused one is dropped and can be undone, and a session
// cannot approve by itself. It works with a file and with a tracker as home."
func TestLoopWaitsForAYes(t *testing.T) {
	for kind, home := range map[string]string{"task": "a tracker", "decision": "a file"} {
		t.Run(home, func(t *testing.T) {
			w := bintest.NewWorld(t, bintest.Local)
			a, next := w.ClaudeCode("sess-a"), w.ClaudeCode("sess-b")
			for _, who := range []*bintest.Actor{a, next} {
				loopOn(t, who, "")
				askFirst(t, who, "task", "decision")
			}
			decisions := filepath.Join(next.Dir, "docs", "decisions.md")

			ids := []string{loopNote(t, a, "First"), loopNote(t, a, "Second"), loopNote(t, a, "Third")}
			if ask := loopStop(t, a, "sess-a", false); !strings.Contains(ask, "in place of ID --send, which only prepares the item") {
				t.Errorf("the end of the turn does not say to ask:\n%s", ask)
			}
			for _, id := range ids {
				var res loop.Result
				a.JSON(&res, "sort", id, "--send", "--kind", kind, "--owner", "ana", "--done-when", "it runs").OK()
				if !res.Proposed {
					t.Fatalf("not prepared: %+v", res)
				}
			}
			brief := loopStart(t, next, "sess-b", "startup")
			for _, want := range []string{"0 unsorted · 3 waiting for a person", "prepared, waiting for a person's yes", "First", "Second"} {
				if !strings.Contains(brief, want) {
					t.Errorf("the next brief does not say %q:\n%s", want, brief)
				}
			}
			for _, args := range [][]string{{"--yes"}, {"--no"}, {"--drop"}, {"--done"}, {"--placed", brand.RulesFile()}} {
				next.Run(append([]string{"sort", ids[0]}, args...)...).Exit(api.ExitRefused)
			}
			if _, err := os.Stat(decisions); err == nil {
				t.Fatal("something was sent before the yes")
			}

			sent := next.Run("sort", ids[0], ids[1], "--yes", "--by", "ana").OK().Stdout
			next.Run("sort", ids[2], "--no", "--by", "ana").OK()
			owner := "Owner: ana"
			if kind == "task" {
				// What the agent is handed with the yes, to file itself.
				owner = "owner      ana\n"
				for i, id := range ids[:2] {
					next.Run("sort", id, "--placed", fmt.Sprintf("https://github.com/example/repo/issues/%d", i+1)).OK()
				}
			} else {
				data, _ := os.ReadFile(decisions)
				sent = string(data)
			}
			if strings.Count(sent, owner) != 2 || !strings.Contains(sent, "First") || !strings.Contains(sent, "Second") || strings.Contains(sent, "Third") {
				t.Errorf("what went home:\n%s", sent)
			}
			var res loop.Result
			next.JSON(&res, "sort", ids[2]).OK()
			if res.Item.Outcome != buffer.Dropped {
				t.Errorf("the refused one: %+v", res.Item)
			}
			next.Run("sort", ids[2], "--undo").OK()
			if s := loopState(t, a); len(s.Proposed) != 1 || s.Proposed[0].Title != "Third" || len(s.Unsorted) != 0 {
				t.Errorf("after the undo: %+v", s)
			}
		})
	}
}

// The mark works in an inbox on a server: prepared on one machine, said yes to on the other.
func TestAYesFromAnotherMachine(t *testing.T) {
	w := bintest.NewWorld(t, bintest.Served)
	r := newRoad(t, w.Server)
	cloud, desk := machine(t, w, r, "cloud", "sess-c"), machine(t, w, r, "desk", "sess-d")
	askFirst(t, cloud, "decision")

	id := loopNote(t, cloud, "Keep v1 until March", "--kind", "decision")
	cloud.Run("sort", id, "--send", "--owner", "ana").OK()
	// The other checkout does not have the setting yet, and the item waits all the same.
	desk.Run("sort", id, "--drop").Exit(api.ExitRefused)
	desk.Run("sort", id, "--send").OK()
	if n := entriesOf(t, "Keep v1 until March", cloud, desk); n != 0 {
		t.Fatalf("%d entries before the yes", n)
	}
	desk.Run("sort", id, "--yes", "--by", "ana").OK()
	if n := entriesOf(t, "Keep v1 until March", cloud, desk); n != 1 {
		t.Errorf("%d entries after the yes", n)
	}
}
