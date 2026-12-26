package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/home"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

// onLoopWith is a repository on the loop, with its project file and the rules file as given.
func onLoopWith(t *testing.T, choices ...rules.Choice) *testCLI {
	t.Helper()
	x := newTestCLI(t)
	x.onLoop()
	if choices != nil {
		filled, err := rules.Fill(rules.Preset(), "the preset", choices)
		if err != nil {
			t.Fatal(err)
		}
		writeIn(t, x, brand.RulesFile(), filled.Text)
	}
	writeIn(t, x, brand.ProjectFile(), "project = \""+testProject+"\"\n")
	return x
}

func writeIn(t *testing.T, x *testCLI, name, text string) {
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

// Every entry in a file of its own, which is what a new project gets (issue 14).
func TestGroomingOfAFolder(t *testing.T) {
	x := onLoopWith(t, rules.Choice{Kind: "task", Home: "markdown", Value: "docs/tasks/"})
	x.Real = true
	bill, slow := "docs/tasks/2026-09-02-pay-the-bill.md", "docs/tasks/2026-12-20-improve-performance.md"
	writeIn(t, x, bill, "# Pay the bill\n\n2026-09-02 · Owner: bo\n\nThe bill of the last quarter is due on Monday, says Bo.\n\nDone when: the bill is paid\n")
	writeIn(t, x, slow, "# Improve performance\n\n2026-12-20 · Owner: bo\n")
	list := sortOK(t, x, "groom", "--list")
	list = strings.Replace(list, `"title":"Pay the bill","result":""`, `"title":"Pay the bill","result":"stays"`, 1)
	list = strings.Replace(list, `"title":"Improve performance","result":"","to":"","why":""`, `"title":"Improve performance","result":"over","why":"nobody knows what is slow"`, 1)
	writeIn(t, x, "g.jsonl", list)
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

// A list that an agent brings is read line by line, and a line that is no item is named.
func TestListThatIsBrought(t *testing.T) {
	x := onLoopWith(t, rules.Choice{Kind: "task", Home: "agent", Value: "Linear"})
	for text, says := range map[string]string{
		strings.Repeat(`{"place":"WEB-1","title":"a"}`+"\n", 2): "line 2 has the place of an earlier line",
		"# from Linear\n" + `{"title":"a"}`:                     "line 2 has no place or no title",
	} {
		x.Stdin = text
		if r := x.run("prime", "--overview", "--from", "-"); r.Code != api.ExitUsage || !strings.Contains(r.Stderr, says) {
			t.Errorf("%q: exit %d\n%s", text, r.Code, r.Stderr)
		}
	}
}

// `health` was in the program up to v0.8, and skills of that time still name it.
func TestHealthSaysThatItIsGone(t *testing.T) {
	x := onLoopWith(t)
	for _, args := range [][]string{{"health"}, {"health", "--from", "l.jsonl", "--closest", "all"}, {"health", "--help"}} {
		r := x.run(args...)
		if r.Code != api.ExitUsage || !strings.Contains(r.Stderr, "is gone") || !strings.Contains(r.Stderr, "open the code") || !strings.Contains(r.Stderr, brand.Cmd("groom")) {
			t.Errorf("%v: exit %d\n%s", args, r.Code, r.Stderr)
		}
	}
}
