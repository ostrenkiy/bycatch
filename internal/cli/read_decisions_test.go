package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/brand"
)

// A session is sent to the decisions of the project, wherever a person wants them, and to no place that
// has none.
func TestTheBriefSaysWhereDecisionsAre(t *testing.T) {
	const says = "the decisions in "
	brief := func(x *testCLI) string {
		x.Stdin = leftHookInput(t, x, map[string]any{"source": "startup"})
		return sortOK(t, x, "hook", "session-start", "--harness", "claude-code")
	}
	write := func(x *testCLI, file, text string) {
		t.Helper()
		path := filepath.Join(x.Dir, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct{ name, home, file, text, place string }{
		{"a folder", "docs/choices/", "docs/choices/one-fee.md", "# One flat fee\n", "docs/choices/"},
		{"a folder without a decision", "docs/choices/", "docs/choices/README.md", "# About\n", ""},
		{"no folder yet", "docs/choices/", "", "", ""},
		{"one file", "DECISIONS.md", "DECISIONS.md", "# Decisions\n\n- **2026-12-01 · One flat fee**\n", "DECISIONS.md"},
		{"a tool", "Notion, page Choices", "", "", "Notion, page Choices"},
		{"nobody has chosen", "", "docs/decisions/one-fee.md", "# One flat fee\n", ""},
	} {
		x := homesRepo(t, "")
		x.Real = true
		x.run("init")
		if c.home != "" {
			if r := x.run("init", "--home", "decision="+c.home); r.Code != 0 {
				t.Fatalf("%s: %s%s", c.name, r.Stdout, r.Stderr)
			}
		}
		if c.file != "" {
			write(x, c.file, c.text)
		}
		got := brief(x)
		if c.place == "" && strings.Contains(got, says) || c.place != "" && !strings.Contains(got, says+c.place+", ") {
			t.Errorf("%s: the brief says:\n%s", c.name, got)
		}
	}
}

// An answer that replaces a written decision is followed by a correction of it.
func TestAnAnswerCorrectsAWrittenDecision(t *testing.T) {
	x := sortCLI(t)
	sortOK(t, x, "add", "Six hours or seven?", "--why", "the paper says seven", "--kind", "question")
	if got := sortOK(t, x, "prime", "--mine"); strings.Contains(got, leftReplaced) {
		t.Errorf("nobody has answered yet:\n%s", got)
	}
	sortOK(t, x, "sort", "B-1", "--answer", "seven", "--owner", "Ada")
	if got := sortOK(t, x, "prime", "--mine"); !strings.Contains(got, leftReplaced) {
		t.Errorf("the old decision would stay as it is:\n%s", got)
	}
}

// It is sent to the open tasks too: it reads their names, or searches a long list and a tool that nothing here can read.
func TestTheBriefSaysWhereTasksAre(t *testing.T) {
	brief := func(x *testCLI) string {
		x.Stdin = leftHookInput(t, x, map[string]any{"source": "startup"})
		return sortOK(t, x, "hook", "session-start", "--harness", "claude-code")
	}
	x := homesRepo(t, "")
	x.Real = true
	x.run("init", "--home", "task=work/")
	if got := brief(x); strings.Contains(got, "open tasks in") {
		t.Errorf("there is no task yet:\n%s", got)
	}
	add := func(n int) {
		writeIn(t, x, fmt.Sprintf("work/%03d.md", n), fmt.Sprintf("# Thing %d\n", n))
	}
	add(0)
	contains(t, "a short list", brief(x), "read the names of the open tasks in work/, and open those")
	for n := range leftNames {
		add(n + 1)
	}
	contains(t, "a long list", brief(x), "search the open tasks in work/ for what touches your work")

	writeIn(t, x, brand.RulesFile(), "[kinds.task]\nhome = \"agent\"\nplace = \"Linear, team Web\"\nneeds = [\"done-when\"]\n[kinds.decision]\nhome = \"agent\"\nplace = \"Notion, page Choices\"\n")
	contains(t, "tools", brief(x), "read the names of the decisions in Notion, page Choices, and open those", "Search the open tasks in Linear, team Web for it too.")
}
