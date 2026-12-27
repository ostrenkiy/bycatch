package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// Issue 271: an old note leaves the lists, and is found by who asks for it.
func TestAnOldNoteSleepsAndIsFound(t *testing.T) {
	x := originCLI(t, `origin = "facts"`)
	sortOK(t, x, "add", "The form tries three times", "--why", "a/form.go:4 has no wait", "--kind", "task")
	for i := range 30 {
		sortOK(t, x, "add", fmt.Sprintf("Something newer, number %d", i), "--why", "it came up")
	}
	x.Env[project.EnvSession] = "the-next-session"
	header := brand.Title + " leftovers · 20 unsorted · 0 waiting for a person · 11 older asleep, not listed here (" + brand.Cmd("sort", "--all") + ")\n"
	for _, args := range [][]string{{"sort"}, {"prime"}} {
		if got := sortOK(t, x, args...); !strings.HasPrefix(got, header) || strings.Contains(got, "B-1 ") || !strings.Contains(got, "B-31 ") {
			t.Errorf("%v:\n%s", args, got)
		}
	}
	if got := sortOK(t, x, "sort", "--all"); !strings.HasPrefix(got, brand.Title+" leftovers · 31 unsorted · 0 waiting for a person\n") || !strings.Contains(got, "B-1 ") {
		t.Errorf("sort --all:\n%s", got)
	}
	if got := sortOK(t, x, "sort", "--json"); !strings.Contains(got, `"asleep":11`) && !strings.Contains(got, `"asleep": 11`) {
		t.Errorf("sort --json does not count what sleeps:\n%s", got)
	}
	if got := sortOK(t, x, "prime", "--overview"); !strings.Contains(got, "\n11 older asleep") || !strings.Contains(got, "unsorted leftovers: 20,") {
		t.Errorf("the overview:\n%s", got)
	}
	// Where the agent looks, it is sent to the sleeping ones too, and not from the list that has them.
	for _, list := range [][]string{{"sort"}, {"prime", "--overview"}} {
		contains(t, "the list", sortOK(t, x, list...), "do not choose from this list alone", "among the 11 that sleep", brand.Cmd("sort", "--all"))
	}
	if got := sortOK(t, x, "sort", "--all"); strings.Contains(got, "this list alone") {
		t.Errorf("sort --all sends to itself:\n%s", got)
	}
}

func TestAPersonSeesHowManySleep(t *testing.T) {
	x := lookCLI(t)
	for i := range 25 {
		sortOK(t, x, "add", fmt.Sprintf("Leftover %d", i), "--why", "it came up")
	}
	x.Env[project.EnvSession] = "another"
	got := bare(sortOK(t, x, "sort"))
	if !strings.HasPrefix(got, "◆ 25 in the net   5 asleep\n") || !strings.Contains(got, "and 5 more") {
		t.Errorf("a person sees:\n%s", got)
	}
}

func TestSleepersLeadToAnOffer(t *testing.T) {
	x := sortCLI(t)
	sortOK(t, x, "add", "The form tries three times", "--why", "it has no wait", "--kind", "task")
	x.Env[envCloud] = "true"
	for i := range 46 {
		sortOK(t, x, "add", fmt.Sprintf("Something newer, number %d", i), "--why", "it came up")
	}
	x.Env[project.EnvSession] = "the-next-session"
	start := func(session string) string {
		x.Stdin = leftHookInput(t, x, map[string]any{"session_id": session, "source": "startup"})
		return sortOK(t, x, "hook", "session-start", "--harness", "claude-code")
	}
	if got := start("s-2"); strings.Contains(got, "notes sleep in the inbox") {
		t.Errorf("a machine of the cloud whose inbox goes with it offers it, and so would each:\n%s", got)
	}
	delete(x.Env, envCloud)
	if got := start("s-2"); !strings.Contains(got, "27 older notes sleep in the inbox") {
		t.Errorf("no offer to clean up:\n%s", got)
	}
	if got := start("s-3"); strings.Contains(got, "notes sleep in the inbox") {
		t.Errorf("a second session of the same day offers it again:\n%s", got)
	}
	if got := sortOK(t, x, "prime", "--overview"); !strings.Contains(got, `they can say "clean up"`) {
		t.Errorf("the overview, which a person asked for, says nothing of it:\n%s", got)
	}
}

func TestAddShowsWhatWasNotedBeforeAndSameJoinsIt(t *testing.T) {
	x := sortCLI(t)
	if err := os.WriteFile(filepath.Join(x.Dir, "mail.py"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := sortOK(t, x, "add", "Errors of the mail are thrown away", "--why", "mail.py: the person sees success"); strings.Contains(got, "noted before") {
		t.Errorf("the first one: %s", got)
	}
	contains(t, "the second one", sortOK(t, x, "add", "A failed mail looks sent", "--why", "mail.py catches OSError"),
		"noted before about the same file", "B-1  ", "Errors of the mail are thrown away", brand.Cmd("sort", "B-2", "--same", "OLDER"))
	contains(t, "in JSON", sortOK(t, x, "add", "Another", "--why", "mail.py", "--json"), `"before"`, "B-1")
	contains(t, "the join", sortOK(t, x, "sort", "B-2", "--same", "B-1"), "+ B-2 is joined with B-1: ", "Errors of the mail are thrown away", "noted before")
	contains(t, "the older one", sortOK(t, x, "sort", "B-1"), "the person sees success", "A failed mail looks sent", "catches OSError")
	contains(t, "what was dropped", sortOK(t, x, "sort", "--dropped"), "A failed mail looks sent")
	sortFails(t, x, api.ExitUsage, "", "sort", "B-3", "--same", "x")
}
