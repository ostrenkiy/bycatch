package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A session is sent to the decisions of the project, wherever a person wants them, and to no place that
// has none.
func TestTheBriefSaysWhereDecisionsAre(t *testing.T) {
	const says = "Decisions of this project are kept in "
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
		if c.place == "" && strings.Contains(got, says) || c.place != "" && !strings.Contains(got, says+c.place+". ") {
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
