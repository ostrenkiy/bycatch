package cli

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// lookCLI is a repository on the loop with a person at a terminal.
func lookCLI(t *testing.T) *testCLI {
	t.Helper()
	x := sortCLI(t)
	x.Env[project.EnvActorKind] = api.KindPerson
	x.Env["TERM_PROGRAM"] = "a-terminal" // or Windows takes it for its classic console, which has no ◈
	x.Screen = 80
	x.Env["TERM"] = "xterm-256color" // on Windows, where none is named, it would be the old console
	return x
}

var lookStyle = regexp.MustCompile("\x1b\\[[0-9;]+m")

func bare(s string) string { return lookStyle.ReplaceAllString(s, "") }

func TestLookListsWhatIsInTheNet(t *testing.T) {
	x := lookCLI(t)
	noted := sortOK(t, x, "add", "Retry the payment webhook", "--why", "A failed payment is never tried again", "--kind", "task")
	if want := "\x1b[38;5;202m◆\x1b[0m B-1 noted as a task, unsorted\n"; noted != want {
		t.Errorf("add prints %q, want %q", noted, want)
	}
	sortOK(t, x, "add", "May the export hold addresses?", "--why", "It would show them", "--kind", "question")
	got := sortOK(t, x, "sort")
	want := `◆ 2 in the net   ◈ 1 waits for you

  ◈ B-2  May the export hold addresses?
         question · <1m · It would show them
  ◆ B-1  Retry the payment webhook
         task · <1m · A failed payment is never tried again

Answer       bycatch sort B-2 --answer TEXT
Your agent is asked to sort the rest before it stops.
`
	if bare(got) != want {
		t.Errorf("sort prints\n%s\nwant\n%s", bare(got), want)
	}
	if !strings.Contains(got, "\x1b[1mRetry the payment webhook\x1b[0m") {
		t.Errorf("a title is not bold: %q", got)
	}

	for _, c := range []struct{ args, want string }{
		{"--drop", "\x1b[2m◇\x1b[0m B-1 dropped\n"},
		{"--undo", "\x1b[38;5;202m◆\x1b[0m B-1 is in the buffer again: \"Retry the payment webhook\"\n"},
		{"--done", "\x1b[38;5;30m◆\x1b[0m B-1 done\n"},
	} {
		if got := sortOK(t, x, "sort", "B-1", c.args); got != c.want {
			t.Errorf("sort %s prints %q, want %q", c.args, got, c.want)
		}
	}
	sortOK(t, x, "sort", "B-2", "--answer", "No")
	sortOK(t, x, "sort", "B-2", "--drop")
	if got := bare(sortOK(t, x, "sort")); got != "◇ Net is empty.\n" {
		t.Errorf("an empty net prints %q", got)
	}
}

// An agent, a pipe, --json and a terminal that shows nothing but text get what they always got.
func TestLookIsForAPersonAtATerminal(t *testing.T) {
	x := lookCLI(t)
	sortOK(t, x, "add", "One", "--why", "w")
	x.Screen = 0
	plain := sortOK(t, x, "sort")
	if !strings.Contains(plain, "sort --done ID records it as done") {
		t.Fatalf("not the plain list:\n%s", plain)
	}
	x.Screen = 80
	x.Env["TERM"] = "xterm-256color" // on Windows, where none is named, it would be the old console
	for name, set := range map[string]func(){
		"an agent":        func() { x.Env[project.EnvActorKind] = api.KindAgent },
		"a dumb terminal": func() { x.Env[project.EnvActorKind] = api.KindPerson; x.Env["TERM"] = "dumb" },
	} {
		set()
		if got := sortOK(t, x, "sort"); got != plain {
			t.Errorf("%s gets\n%s\nwant\n%s", name, got, plain)
		}
	}
	delete(x.Env, "TERM")
	x.Env[project.EnvActorKind] = api.KindPerson
	if got := sortOK(t, x, "sort", "--json"); strings.Contains(got, "\x1b") || !strings.HasPrefix(got, "{") {
		t.Errorf("--json prints %q", got)
	}
	x.Env["NO_COLOR"] = "1"
	if got := sortOK(t, x, "sort"); strings.Contains(got, "\x1b") || !strings.HasPrefix(got, "◆ 1 in the net\n") {
		t.Errorf("NO_COLOR prints %q", got)
	}
}

// Text that others wrote brings no escape sequence of its own through a look.
func TestLookPrintsTextAsData(t *testing.T) {
	x := lookCLI(t)
	const evil = "red \x1b[31m\u202e hidden \u200b"
	sortOK(t, x, "add", evil+"title", "--why", evil+"why", "--kind", "question")
	sortOK(t, x, "sort", "B-1", "--answer", evil+"answer")
	got := sortOK(t, x, "sort")
	ours := regexp.MustCompile("\x1b\\[(0|1|2|38;5;202|38;5;30)m").ReplaceAllString(got, "")
	if strings.ContainsAny(ours, "\x1b\u202e\u200b") {
		t.Errorf("a control character reaches the terminal: %q", ours)
	}
	for _, want := range []string{`\x1b[31m`, `\u202e`} {
		if !strings.Contains(ours, want) {
			t.Errorf("%s is not shown: %q", want, ours)
		}
	}
}

// However many items there are and however narrow the window: a list fits on a screen, no line
// of an item wraps, and what is left out is counted.
func TestLookFitsOnAScreen(t *testing.T) {
	x := lookCLI(t)
	x.Screen = 60
	for i := 1; i <= 40; i++ {
		kind := []string{"task", "question"}[i%2]
		sortOK(t, x, "add", fmt.Sprintf("Number %d has a title that is a good deal longer than the window is wide", i),
			"--why", strings.Repeat("because ", 30), "--kind", kind)
		got := bare(sortOK(t, x, "sort"))
		if n := strings.Count(got, "\n"); n > 23 {
			t.Fatalf("%d items take %d lines:\n%s", i, n, got)
		}
		for _, line := range strings.Split(got, "\n") {
			if strings.HasPrefix(line, "  ") && utf8.RuneCountInString(line) > 60 {
				t.Fatalf("a line is wider than the window: %q", line)
			}
		}
		if more := fmt.Sprintf("and %d more", i-lookMost); i > lookMost && !strings.Contains(got, more) {
			t.Fatalf("%q is not said:\n%s", more, got)
		}
	}
}

// The classic console of Windows has no ◈, and Windows Terminal has.
func TestLookInTheOldConsoleOfWindows(t *testing.T) {
	for _, c := range []struct {
		goos, name string
		want       bool
	}{{"windows", "", true}, {"windows", "WT_SESSION", false}, {"windows", "TERM_PROGRAM", false}, {"windows", "TERM", false}, {"linux", "", false}} {
		get := func(name string) string {
			if name == c.name {
				return "x"
			}
			return ""
		}
		if got := oldConsole(c.goos, get); got != c.want {
			t.Errorf("oldConsole(%s, %q) = %v", c.goos, c.name, got)
		}
	}
	k := look{old: true}
	k.mark(markWaits)
	k.mark(markCaught)
	if got := k.b.String(); got != "? ◆ " {
		t.Errorf("the old console gets %q", got)
	}
}
