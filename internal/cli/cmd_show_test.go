package cli

import (
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
)

// `show B-1` is `sort B-1`: an agent tries it first, and it runs without a prompt (issue 198).
func TestShowLeftover(t *testing.T) {
	x := sortCLI(t)
	sortOK(t, x, "add", "Refunds can pay twice", "--why", "refund() never looks at the order", "--kind", "task")
	want := sortOK(t, x, "sort", "B-1")
	for _, word := range []string{"B-1", "b1", "1"} {
		if got := sortOK(t, x, "show", word); got != want || !strings.Contains(got, "never looks at the order") {
			t.Errorf("show %s:\n%s\nsort B-1:\n%s", word, got, want)
		}
	}
	if got := sortOK(t, x, "show", "B-1", "--json"); got != sortOK(t, x, "sort", "B-1", "--json") {
		t.Errorf("--json differs:\n%s", got)
	}
	sortOK(t, x, "add", "Mails end up in spam", "--why", "seen in a test", "--kind", "task")
	want = sortOK(t, x, "sort", "B-1")
	if got := sortOK(t, x, "show", "B-1", "B-2"); got != sortOK(t, x, "sort", "B-1", "B-2") || !strings.Contains(got, "seen in a test") {
		t.Errorf("two of them:\n%s", got)
	}
	if again := sortOK(t, x, "sort", "B-1"); again != want {
		t.Errorf("showing it changed it:\n%s", again)
	}
	sortFails(t, x, api.ExitUsage, "missing id", "show")
	sortFails(t, x, api.ExitUsage, "is not the id of a leftover", "show", "refunds")
	sortFails(t, x, api.ExitUsage, "bycatch show T-41 belonged to the old task tracker", "show", "T-41")
	sortFails(t, x, api.ExitNotFound, "B-9", "show", "B-9")

	// Without a rules file there is no inbox, and it says so.
	if r := newTestCLI(t).run("show", "B-1"); r.Code != api.ExitNotFound || !strings.Contains(r.Stderr, "has no inbox") {
		t.Errorf("exit %d, %s", r.Code, r.Stderr)
	}
}

// After `setup` a repository has no file of ours, and its notes are shown all the same.
func TestShowLeftoverWithoutAFileInTheRepository(t *testing.T) {
	x, _ := newSetupCLI(t)
	x.Interactive, x.Host.Terminal = false, false
	sortOK(t, x, "setup", "--everywhere", "on", "--tasks", "Linear, team Web")
	readFixInitRepo(t, x)
	sortOK(t, x, "add", "Refunds can pay twice", "--why", "refund() never looks", "--kind", "task")
	if got := sortOK(t, x, "show", "B-1"); got != sortOK(t, x, "sort", "B-1") {
		t.Errorf("show B-1:\n%s", got)
	}
}
