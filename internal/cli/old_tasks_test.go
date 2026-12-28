package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/brand"
)

const tasksInFolder = "[kinds.task]\nhome = \"markdown\"\npath = \"todo/\"\nneeds = [\"done-when\"]\n"

// oldTaskCLI is an agent's session in a project with that many tasks, each in a file of its own.
func oldTaskCLI(t *testing.T, tasks int) *testCLI {
	t.Helper()
	x := sortCLI(t)
	x.Real = true
	x.Env["BYCATCH_SESSION"] = "first"
	writeIn(t, x, brand.RulesFile(), tasksInFolder)
	for i := range tasks {
		writeIn(t, x, fmt.Sprintf("todo/%02d.md", i), fmt.Sprintf("# Paint wall %02d\n\nThe colour comes off.\n", i))
	}
	return x
}

// oldTaskFiles are the files that a text names, in its order.
func oldTaskFiles(text string) []string {
	return regexp.MustCompile(`todo/[\w-]+\.md`).FindAllString(text, -1)
}

// Issue 409: agents left finished tasks in the list, and told to look for some they did not. So the
// program names a few, and in time each one of the list.
func TestOldTasksGoRound(t *testing.T) {
	x := oldTaskCLI(t, 11)
	writeIn(t, x, "todo/lamp.md", "# The hall is dark\n\nNobody finds the switch of the lamp.\n")
	first := sortOK(t, x, "prime", "--near", "a lamp with a switch")
	contains(t, "the first", first, "The hall is dark", "Nobody finds the switch", leftFinished, "no order to you")
	seen := oldTaskFiles(first)
	if len(seen) != 3 || seen[0] != "todo/lamp.md" {
		t.Fatalf("want 3, the nearest first: %v", seen)
	}
	if again := sortOK(t, x, "prime", "--near", "a lamp"); len(oldTaskFiles(again)) != 0 {
		t.Errorf("a session gets them once:\n%s", again)
	}
	for _, s := range []string{"second", "third", "fourth", "fifth"} {
		x.Env["BYCATCH_SESSION"] = s
		seen = append(seen, oldTaskFiles(sortOK(t, x, "prime", "--near", "a lamp"))...)
	}
	slices.Sort(seen)
	if len(seen) != 12 || len(slices.Compact(seen)) != 12 {
		t.Errorf("each of the 12 comes up once, and then there is quiet: %v", seen)
	}
}

// Another machine that shares the inbox, such as the next session in the cloud, goes on where this one
// stopped. An inbox keeps records from the first note on.
func TestOldTasksGoRoundOnANewMachine(t *testing.T) {
	x := oldTaskCLI(t, 6)
	sortOK(t, x, "add", "A note", "--why", "x")
	seen := oldTaskFiles(sortOK(t, x, "prime", "--near", "walls"))
	if err := os.Remove(filepath.Join(filepath.Dir(sortBufferFile(x)), "old-tasks.log")); err != nil {
		t.Fatal(err)
	}
	x.Env["BYCATCH_SESSION"] = "second"
	seen = append(seen, oldTaskFiles(sortOK(t, x, "prime", "--near", "walls"))...)
	slices.Sort(seen)
	if len(seen) != 6 || len(slices.Compact(seen)) != 6 {
		t.Errorf("want each of the 6 once: %v", seen)
	}
}

// A task of the last days is not old, where a day stands in it.
func TestOldTasksLeaveOutNewOnes(t *testing.T) {
	x := oldTaskCLI(t, 0)
	writeIn(t, x, "todo/new.md", "# New\n\n"+x.Now.Format("2006-01-02")+" · Owner: ana\n\nText.\n")
	writeIn(t, x, "todo/old.md", "# Old\n\n2001-01-01 · Owner: ana\n\nText.\n")
	if got := oldTaskFiles(sortOK(t, x, "prime", "--near", "new")); !slices.Equal(got, []string{"todo/old.md"}) {
		t.Errorf("got %v", got)
	}
}

// The check stood right before the last message, and turns ended with it and without an answer. It comes before
// the work, and the look back at the end has no word of it.
func TestOldTasksComeBeforeTheWork(t *testing.T) {
	x := oldTaskCLI(t, 3)
	x.Stdin = leftHookInput(t, x, map[string]any{"session_id": "first", "source": "startup"})
	brief := sortOK(t, x, "hook", "session-start", "--harness", "claude-code")
	contains(t, "the brief", brief, leftNear)
	out := sortOK(t, x, "prime", "--mine", "--told")
	if strings.Contains(out, "ld task") || strings.Contains(out, "--near") {
		t.Errorf("the look back speaks of old tasks:\n%s", out)
	}
	sortFails(t, x, 2, "give it alone", "prime", "--mine", "--told", "--near", "walls")
	contains(t, "the check", sortOK(t, x, "prime", "--near", "walls"), "before your own work", "Then do what the person asked for")
	// Without a place for tasks there is no list to check.
	writeIn(t, x, brand.RulesFile(), "ask_told = true\n[kinds.task]\nhome = \"undecided\"\nneeds = [\"done-when\"]\n")
	x.Stdin = leftHookInput(t, x, map[string]any{"session_id": "second", "source": "startup"})
	if brief := sortOK(t, x, "hook", "session-start", "--harness", "claude-code"); strings.Contains(brief, "--near") {
		t.Errorf("no place is chosen:\n%s", brief)
	}
}

// Tasks in a tool are the agent's to look up. Where nobody has chosen a place there is no list.
func TestOldTasksElsewhere(t *testing.T) {
	x := oldTaskCLI(t, 0)
	writeIn(t, x, brand.RulesFile(), "[kinds.task]\nhome = \"agent\"\nplace = \"Linear, team Web\"\nneeds = [\"done-when\"]\n")
	contains(t, "a tool", sortOK(t, x, "prime", "--near", "walls"), "In Linear, team Web, search the open tasks", "at most 3", leftFinished)
	writeIn(t, x, brand.RulesFile(), "[kinds.task]\nhome = \"undecided\"\nneeds = [\"done-when\"]\n")
	if out := sortOK(t, x, "prime", "--near", "walls"); strings.Contains(out, "Old tasks") {
		t.Errorf("no place is chosen:\n%s", out)
	}
}

// A task that looks ruled out, done before or doubled comes up before its turn, with what it looks like.
func TestOldTasksThatLookOverComeFirst(t *testing.T) {
	x := oldTaskCLI(t, 9)
	writeIn(t, x, brand.RulesFile(), tasksInFolder+"[kinds.decision]\nhome = \"markdown\"\npath = \"docs/choices/\"\n")
	writeIn(t, x, "docs/choices/fax.md", "# Orders by fax are over\n\nNobody has a fax machine.\n")
	writeIn(t, x, "todo/fax.md", "# Orders by fax\n\nPrint a sheet for the fax machine.\n")
	writeIn(t, x, "todo/closed/lamp.md", "# The hall is dark\n\nNobody finds the switch of the lamp.\n")
	writeIn(t, x, "todo/dark.md", "# A lamp for the dark hall\n\nI looked for the switch again.\n")
	out := sortOK(t, x, "prime", "--near", "wall 03")
	if got := oldTaskFiles(out); len(got) < 4 || got[0] != "todo/03.md" || !strings.Contains(out, "todo/fax.md") || !strings.Contains(out, "todo/dark.md") {
		t.Errorf("want the nearest first, and then what looks over:\n%s", out)
	}
	contains(t, "the hint", out, `worded like "Orders by fax are over"  docs/choices/fax.md`, `worded like "The hall is dark"  todo/closed/lamp.md`, "be other work")
}
