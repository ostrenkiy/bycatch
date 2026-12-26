package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/client"
	"github.com/ostrenkiy/bycatch/internal/project"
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
		filepath.Join(x.Env["CLAUDE_CONFIG_DIR"], "projects", "p", session+".jsonl"): `{"type":"user","timestamp":"` + x.Now.Format(time.RFC3339) + `","message":{"role":"user","content":"Keep what somebody typed in the form"}}` + "\n",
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

// A session that went into a worktree and back has a record in both folders. The old one sorts last.
func TestAddTakesNoWordsFromAnOldRecord(t *testing.T) {
	x := originCLI(t, `origin = "lines"`)
	projects := filepath.Join(x.Env["CLAUDE_CONFIG_DIR"], "projects")
	name := x.Env[brand.Env("SESSION")] + ".jsonl"
	say := func(folder string, at time.Time, text string) {
		file := filepath.Join(projects, folder, name)
		line := `{"type":"assistant","timestamp":"` + at.Format(time.RFC3339) + `","message":{"role":"assistant","content":[{"type":"text","text":"` + text + `"}]}}` + "\n"
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		f, err := os.OpenFile(file, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if _, err := f.WriteString(line); err != nil {
			t.Fatal(err)
		}
		f.Close()
		if err := os.Chtimes(file, at, at); err != nil {
			t.Fatal(err)
		}
	}
	say("p", x.Now, "The form tries three times.")
	say("p-worktree", x.Now.Add(-48*time.Hour), "The invoices are sorted by year.")
	sortOK(t, x, "add", "One", "--why", "x", "--kind", "task")
	out := sortOK(t, x, "sort", "B-1")
	if strings.Contains(out, "invoices") || !strings.Contains(out, "said: The form tries three times.") {
		t.Errorf("%s", out)
	}
}

// With the inbox on a server the words and the code stay out until the project says otherwise.
func TestAddKeepsTheWordsOffAServer(t *testing.T) {
	for setting, words := range map[string]bool{
		`origin = "lines"`: false,
		"origin = \"lines\"\nlines_on_server = false": false,
		"origin = \"lines\"\nlines_on_server = true":  true,
		"origin = \"facts\"\nlines_on_server = true":  false,
	} {
		x := originCLI(t, setting)
		x.Env[project.EnvServer] = inboxServer(t, t.TempDir(), "laptop", "the-key")
		x.Env[project.EnvToken] = "the-key"
		x.Client = func(cfg *project.Config) (client.Client, error) {
			return client.New(client.Config{Project: cfg.Project, Meta: cfg.Meta, Server: cfg.Server, Token: cfg.Token})
		}
		sortOK(t, x, "add", "One", "--why", "a/form.go:4 has no wait", "--kind", "task")
		out := sortOK(t, x, "sort", "B-1")
		if !strings.Contains(out, "on branch fix/login (1a2b3c4), in a/form.go:4") {
			t.Errorf("%s: the facts are missing:\n%s", setting, out)
		}
		if strings.Contains(out, "asked: Keep") != words || strings.Contains(out, "func Form()") != words {
			t.Errorf("%s: words %v wanted:\n%s", setting, words, out)
		}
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

// What was noticed in an old conversation keeps that day and that conversation, and nothing of now.
func TestAddNoticedEarlier(t *testing.T) {
	const old = "3f0c2a11-81c0-7800-8aa1-bbab2a035a53"
	args := []string{"add", "The export drops the last row", "--why", "Seen in a/form.go:4", "--kind", "task", "--noticed", "2026-06-03", "--session", old}

	x := originCLI(t, `origin = "lines"`)
	x.Now = time.Date(2026, 6, 20, 9, 0, 0, 0, time.UTC)
	sortOK(t, x, args...)
	out := sortOK(t, x, "sort", "B-1")
	if !strings.Contains(out, "noticed    2026-06-03 in a/form.go:4 · session "+old[:8]) {
		t.Errorf("the day and the session are not shown:\n%s", out)
	}
	for _, now := range []string{"fix/login", "1a2b3c4", "asked:"} {
		if strings.Contains(out, now) {
			t.Errorf("%q is of now:\n%s", now, out)
		}
	}
	if !strings.Contains(out, "func Form() {") {
		t.Errorf("the code of the file is missing:\n%s", out)
	}
	if out = sortOK(t, x, "sort", "B-1", "--json"); !strings.Contains(out, old) || !strings.Contains(out, "2026-06-03T12:00:00Z") {
		t.Errorf("%s", out)
	}

	// Where the project keeps no such facts, they stand under the reason.
	x = originCLI(t, `origin = "off"`)
	x.Now = time.Date(2026, 6, 20, 9, 0, 0, 0, time.UTC)
	sortOK(t, x, args...)
	if out = sortOK(t, x, "sort", "B-1"); !strings.Contains(out, "Noticed 2026-06-03 in session "+old) || strings.Contains(out, "\nnoticed ") {
		t.Errorf("%s", out)
	}
	for _, c := range [][]string{
		{"--noticed is a day such as 2026-06-20", "--noticed", "3 Jun"},
		{"--noticed is a day in the past", "--noticed", "2026-06-22"},
		{"--session goes with --noticed", "--session", old},
		{"--session is one id", "--noticed", "2026-06-03", "--session", "a\nb"},
	} {
		sortFails(t, x, api.ExitUsage, c[0], append([]string{"add", "One", "--why", "x"}, c[1:]...)...)
	}
}
