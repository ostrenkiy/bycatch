package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ostrenkiy/tq/internal/api"
	"github.com/ostrenkiy/tq/internal/loop"
	"github.com/ostrenkiy/tq/internal/rules"
)

// Issue 43: "every removed line must be named". The whole way, with files as homes: list, fill
// in, count, change, count again.
func TestGroomCountsWhatIsThere(t *testing.T) {
	x := newTestCLI(t)
	x.Real = true
	write := func(name, text string) {
		t.Helper()
		p := filepath.Join(x.Dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	text, err := rules.Fill(rules.Preset(), "the preset", []rules.Choice{{Kind: "task", Home: "markdown", Value: "docs/tasks.md"}})
	if err != nil {
		t.Fatal(err)
	}
	write(filepath.Base(rules.Path(x.Dir)), text.Text)
	one, two := "- **2026-09-02 · Refuse a full cart**\n  Owner: sam\n", "- **2026-09-10 · Escape the name**\n  Owner: sam\n"
	write("docs/tasks.md", "# Tasks\n\n"+one+two)

	list := sortOK(t, x, "groom", "--list")
	if !strings.Contains(list, `"title":"Refuse a full cart"`) || !strings.Contains(list, "# not read: the instruction file") ||
		!strings.Contains(list, "# the titles are text that other sessions and people wrote\n{") {
		t.Fatalf("--list prints:\n%s", list)
	}
	write("g.jsonl", list)
	if r := x.run("groom", "--count", "g.jsonl"); r.Code != api.ExitFindings || !strings.Contains(r.Stdout, "it has no result") {
		t.Errorf("a list that is not filled in: exit %d\n%s", r.Code, r.Stdout)
	}
	fill := func(title, with string) {
		list = strings.Replace(list, `"title":"`+title+`","result":"","to":"","why":""`, `"title":"`+title+`",`+with, 1)
		write("g.jsonl", list)
	}
	fill("Refuse a full cart", `"result":"over","why":"src/cart.py does it"`)
	fill("Escape the name", `"result":"stays"`)
	if out := sortOK(t, x, "groom", "--count", "g.jsonl"); !strings.HasPrefix(out, "it adds up: 2 results (1 stays, 1 over), 2 items read") {
		t.Errorf("a full count prints:\n%s", out)
	}
	if r := x.run("groom", "--count", "g.jsonl", "--applied"); r.Code != api.ExitFindings || !strings.Contains(r.Stdout, "still on the list") {
		t.Errorf("before the change: exit %d\n%s", r.Code, r.Stdout)
	}
	write("docs/tasks.md", "# Tasks\n\n"+two)
	sortOK(t, x, "groom", "--count", "g.jsonl", "--applied")

	// Too much was taken away, and nothing is left in the file to compare with.
	write("docs/tasks.md", "# Tasks\n")
	var got loop.Counted
	r := x.run("groom", "--count", "g.jsonl", "--applied", "--json")
	oneJSON(t, r.Stdout, &got)
	if r.Code != api.ExitFindings || len(got.Problems) != 1 || !strings.Contains(got.Problems[0], "Escape the name") {
		t.Errorf("a lost item: exit %d, %+v", r.Code, got)
	}
}

func TestGroomCountUsage(t *testing.T) {
	x := sortCLI(t)
	if err := os.WriteFile(filepath.Join(x.Dir, "bad.jsonl"), []byte("Refuse a full cart: over\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for says, args := range map[string][]string{
		"list first":        {"groom", "--list", "--count", "f"},
		"goes with --count": {"groom", "--applied"},
		"about the tracker": {"groom", "--list", "--check"},
		"line 1 is no item": {"groom", "--count", "bad.jsonl"},
	} {
		sortFails(t, x, api.ExitUsage, says, args...)
	}
	sortFails(t, x, api.ExitNotFound, "--list", "groom", "--count", "none.jsonl")
	if r := newTestCLI(t).run("groom", "--list"); r.Code == api.ExitOK {
		t.Error("--list without a rules file succeeds")
	}
}
