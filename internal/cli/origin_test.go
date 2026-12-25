package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

// originCLI is a repository on the branch fix/login, with a file and a record of the session, that
// keeps of where an item was noticed what setting says.
func originCLI(t *testing.T, setting string) *testCLI {
	t.Helper()
	x := sortCLI(t)
	const session = "0199a213-81c0-7800-8aa1-bbab2a035a53"
	x.Env[brand.Env("SESSION")] = session
	x.Env["CLAUDE_CONFIG_DIR"] = filepath.Join(x.Dir, "..", "claude-"+filepath.Base(x.Dir))
	for name, text := range map[string]string{
		filepath.Join(x.Dir, ".git", "HEAD"):                                         "ref: refs/heads/fix/login\n",
		filepath.Join(x.Dir, ".git", "refs", "heads", "fix", "login"):                "1a2b3c4d5e6f708192a3b4c5d6e7f8091a2b3c4d\n",
		filepath.Join(x.Dir, "a", "form.go"):                                         "package a\n\nfunc Form() {\n\ttry()\n}\n",
		filepath.Join(x.Env["CLAUDE_CONFIG_DIR"], "projects", "p", session+".jsonl"): `{"type":"user","message":{"role":"user","content":"Keep what somebody typed in the form"}}` + "\n",
	} {
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	file := rules.Path(x.Dir)
	text, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	const usual = `origin = "lines"`
	if !strings.Contains(string(text), usual) {
		t.Fatalf("the rules do not say %s:\n%s", usual, text)
	}
	if err := os.WriteFile(file, []byte(strings.Replace(string(text), usual, setting, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	return x
}

func TestSortSaysWhereAnItemWasNoticed(t *testing.T) {
	const facts = "noticed    on branch fix/login (1a2b3c4), in a/form.go:4\n"
	for setting, want := range map[string]string{
		`origin = "lines"`: facts +
			"goes to    an issue in this repository\n" +
			"around it  asked: Keep what somebody typed in the form\n" +
			"           a/form.go\n" +
			"           2\n" +
			"           3  func Form() {\n" +
			"           4    try()\n" +
			"           5  }\n",
		`origin = "facts"`: facts + "goes to    an issue in this repository\n",
		`origin = "off"`:   "goes to    an issue in this repository\n",
		"":                 "goes to    an issue in this repository\n",
	} {
		t.Run(setting, func(t *testing.T) {
			x := originCLI(t, setting)
			sortOK(t, x, "add", "The form tries three times", "--why", "a/form.go:4 has no wait", "--kind", "task")
			out := sortOK(t, x, "sort", "B-1")
			_, after, _ := strings.Cut(out, "a/form.go:4 has no wait\n")
			if !strings.HasPrefix(after, want) {
				t.Errorf("%s\nwant after the reason:\n%s", out, want)
			}
			if n := strings.Count(out, "\n"); n > 24 {
				t.Errorf("it takes %d lines", n)
			}
			// Once it is sorted the facts stay and the lines are gone.
			sortOK(t, x, "sort", "B-1", "--placed", "https://example.com/1", "--owner", "ana", "--done-when", "it waits")
			out = sortOK(t, x, "sort", "B-1")
			if strings.Contains(out, facts) != strings.HasPrefix(want, facts) || strings.Contains(out, "around it") {
				t.Errorf("sorted:\n%s", out)
			}
		})
	}
}

func TestAddPathOnTheLoop(t *testing.T) {
	x := originCLI(t, `origin = "facts"`)
	if out := sortOK(t, x, "add", "One", "--why", "x", "--path", "a/form.go:4"); out != "+ B-1 noted, unsorted\n" {
		t.Errorf("%s", out)
	}
	// The note is worth more than a file that is not there.
	if out := sortOK(t, x, "add", "Two", "--why", "x", "--path", "nope.go"); !strings.HasPrefix(out, "+ B-2 noted, unsorted\n") || !strings.Contains(out, `there is no "nope.go" here, and the item is noted without it`) {
		t.Errorf("%s", out)
	}
	sortFails(t, x, api.ExitUsage, "--path is empty", "add", "Three", "--why", "x", "--path", " ")

	x = originCLI(t, "")
	if out := sortOK(t, x, "add", "One", "--why", "x", "--path", "a/form.go:4"); !strings.HasPrefix(out, "+ B-1 noted, unsorted\n") || !strings.Contains(out, `origin = "facts"`) {
		t.Errorf("%s", out)
	}
}
