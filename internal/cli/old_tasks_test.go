package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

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

// oldTaskFiles are the files of the tasks to check that a text names, in its order.
func oldTaskFiles(text string) []string {
	_, text, _ = strings.Cut(text, "To check, in todo/:\n")
	text, _, _ = strings.Cut(text, "\nDecisions")
	text, _, _ = strings.Cut(text, "\nOther open tasks")
	var out []string
	for _, m := range regexp.MustCompile(`(?m)^  \S.*  ([\w-]+\.md)$`).FindAllStringSubmatch(text, -1) {
		out = append(out, m[1])
	}
	return out
}

// Issue 409: agents left finished tasks in the list, and told to look for some they did not. So the program
// names them: all of them once, and then it is quiet until there are enough new ones.
func TestOldTasksAreLookedThroughOnce(t *testing.T) {
	x := oldTaskCLI(t, 27)
	writeIn(t, x, "todo/lamp.md", "# The hall is dark\n\nNobody finds the switch of the lamp.\n")
	near := func(session string) []string {
		x.Env["BYCATCH_SESSION"] = session
		return oldTaskFiles(sortOK(t, x, "prime", "--near", "a lamp"))
	}
	first := sortOK(t, x, "prime", "--near", "a lamp with a switch")
	contains(t, "the first", first, "The hall is dark", "Nobody finds the switch", "no order to you", oldTasksPut)
	if strings.Contains(first, leftFinished) {
		t.Error("the look closes nothing before the person says yes")
	}
	seen := oldTaskFiles(first)
	if len(seen) != 28 || seen[0] != "lamp.md" {
		t.Fatalf("want all 28, the nearest first: %v", seen)
	}
	new := func(from, to int) {
		for i := from; i < to; i++ {
			writeIn(t, x, fmt.Sprintf("todo/new-%02d.md", i), fmt.Sprintf("# Mend roof %02d\n\nIt drips.\n", i))
		}
	}
	new(0, 9)
	if again := append(near("first"), near("second")...); len(again) != 0 {
		t.Errorf("nine new ones are not worth a look: %v", again)
	}
	new(9, 10)
	x.Env["BYCATCH_SESSION"] = "third"
	later := sortOK(t, x, "prime", "--near", "a lamp")
	contains(t, "a later look", later, leftFinished, oldTaskParts, oldTasksTell)
	if got := oldTaskFiles(later); len(got) != 10 || slices.Contains(got, "lamp.md") {
		t.Errorf("want the ten new ones: %v", got)
	}
	x.Now = x.Now.Add(100 * 24 * time.Hour)
	if got := near("fourth"); len(got) != 0 {
		t.Errorf("want quiet after 100 days: %v", got)
	}
	x.Now = x.Now.Add(100 * 24 * time.Hour)
	if got := near("fifth"); len(got) != 38 {
		t.Errorf("want the whole list again after half a year: %v", got)
	}
}

// Another machine that shares the inbox, such as the next session in the cloud, knows of the look. An inbox
// keeps records from the first note on.
func TestOldTasksAreLookedThroughOnceForAllMachines(t *testing.T) {
	x := oldTaskCLI(t, 100)
	sortOK(t, x, "add", "A note", "--why", "x")
	if n := len(oldTaskFiles(sortOK(t, x, "prime", "--near", "walls"))); n != 100 {
		t.Errorf("want 100, got %d", n)
	}
	if err := os.Remove(filepath.Join(filepath.Dir(sortBufferFile(x)), "old-tasks.log")); err != nil {
		t.Fatal(err)
	}
	x.Env["BYCATCH_SESSION"] = "second"
	if got := oldTaskFiles(sortOK(t, x, "prime", "--near", "walls")); len(got) != 0 {
		t.Errorf("they were looked at elsewhere: %v", got)
	}
}

// A long list is gone through in several looks, and no text is so long that Claude Code would cut it.
func TestOldTasksOfALongList(t *testing.T) {
	x := oldTaskCLI(t, 0)
	writeIn(t, x, brand.RulesFile(), tasksInFolder+"[kinds.decision]\nhome = \"markdown\"\npath = \"docs/choices/\"\n")
	long := strings.Repeat("a wall that nobody has painted for years ", 8)
	for i := range 250 {
		writeIn(t, x, fmt.Sprintf("todo/%03d.md", i), fmt.Sprintf("# Paint %03d %s\n\n%s\n", i, long, long))
		writeIn(t, x, fmt.Sprintf("docs/choices/%03d.md", i), fmt.Sprintf("# Leave %03d %s\n\n%s\n", i, long, long))
	}
	var seen []string
	for i, want := range []int{100, 100, 50, 0} {
		x.Env["BYCATCH_SESSION"] = fmt.Sprint("s", i)
		out := sortOK(t, x, "prime", "--near", "walls")
		got := oldTaskFiles(out)
		if want > 0 && !strings.Contains(out, oldTasksPut) {
			t.Errorf("look %d is still of the first round, and asks", i)
		}
		if n := utf8.RuneCountInString(out); len(got) != want || n > oldTaskChars {
			t.Errorf("look %d: want %d tasks, got %d in %d characters", i, want, len(got), n)
		}
		seen = append(seen, got...)
	}
	slices.Sort(seen)
	if len(slices.Compact(seen)) != 250 {
		t.Error("a task came up twice")
	}
}

// A task of the last days is not old, where a day stands in it.
func TestOldTasksLeaveOutNewOnes(t *testing.T) {
	x := oldTaskCLI(t, 0)
	writeIn(t, x, "todo/new.md", "# New\n\n"+x.Now.Format("2006-01-02")+" · Owner: ana\n\nText.\n")
	writeIn(t, x, "todo/old.md", "# Old\n\n2001-01-01 · Owner: ana\n\nText.\n")
	if got := oldTaskFiles(sortOK(t, x, "prime", "--near", "new")); !slices.Equal(got, []string{"old.md"}) {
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
	x := oldTaskCLI(t, 20)
	writeIn(t, x, brand.RulesFile(), tasksInFolder+"[kinds.decision]\nhome = \"markdown\"\npath = \"docs/choices/\"\n")
	writeIn(t, x, "docs/choices/fax.md", "# Orders by fax are over\n\nNobody has a fax machine.\n")
	writeIn(t, x, "todo/fax.md", "# Orders by fax\n\nPrint a sheet for the fax machine.\n")
	writeIn(t, x, "todo/closed/lamp.md", "# The hall is dark\n\nNobody finds the switch of the lamp.\n")
	writeIn(t, x, "todo/dark.md", "# A lamp for the dark hall\n\nI looked for the switch again.\n")
	out := sortOK(t, x, "prime", "--near", "wall 03")
	if got := oldTaskFiles(out); len(got) != 22 || got[0] != "03.md" || slices.Index(got, "fax.md") > 3 || slices.Index(got, "dark.md") > 3 {
		t.Errorf("want the nearest first, and then what looks over:\n%s", out)
	}
	contains(t, "the hint", out, `worded like "Orders by fax are over"  docs/choices/fax.md`, `worded like "The hall is dark"  todo/closed/lamp.md`)
}

// Two tasks that ask for the same in different words, and a task beside the decision that rules it out, are
// recognised by who reads both names. So the names of the whole list stand beside those to check.
func TestOldTasksStandBesideTheWholeList(t *testing.T) {
	x := oldTaskCLI(t, 12)
	writeIn(t, x, brand.RulesFile(), tasksInFolder+"[kinds.decision]\nhome = \"markdown\"\npath = \"docs/choices/\"\n")
	writeIn(t, x, "docs/choices/paper.md", "# No letters on paper\n\nStamps cost too much.\n")
	writeIn(t, x, "todo/new.md", "# Too new to check\n\n"+x.Now.Format("2006-01-02")+" · Owner: ana\n\nText.\n")
	out := sortOK(t, x, "prime", "--near", "wall 03")
	contains(t, "the check", out, "Decisions, in docs/choices/:\n  No letters on paper  paper.md\n", "Other open tasks, in todo/:\n  Too new to check  new.md\n", "wants the same")
	// A long list is cut to the names closest to the tasks above, and says so.
	x = oldTaskCLI(t, 250)
	out = sortOK(t, x, "prime", "--near", "wall 03")
	contains(t, "a long list", out, "Other open tasks, those closest to the ones above, in todo/:\n")
	_, names, _ := strings.Cut(out, "Other open tasks")
	if n := strings.Count(names, ".md\n"); n != 100 {
		t.Errorf("want 100 names, got %d", n)
	}
}

// Issue 433: a wish that held for several places was closed when one of them was done.
func TestOldTasksAreClosedPartByPart(t *testing.T) {
	x := oldTaskCLI(t, 12)
	out := sortOK(t, x, "prime", "--near", "wall 03")
	contains(t, "the check", out, "does all of it already", oldTaskShown)
	writeIn(t, x, brand.RulesFile(), "[kinds.task]\nhome = \"agent\"\nplace = \"Linear, team Web\"\nneeds = [\"done-when\"]\n")
	x.Env["BYCATCH_SESSION"] = "second"
	contains(t, "a tool", sortOK(t, x, "prime", "--near", "walls"), oldTaskParts)
}

func TestShortFile(t *testing.T) {
	for _, s := range [][3]string{
		{"012-paint-the-wall.md", "Paint the wall", "012-….md"},
		{"2026-02-08-paint-the.md", "Paint the wall, twice", "2026-02-08-….md"},
		{"todo/7_Paint_the_wall.md", "Paint the wall", "todo/7_….md"},
		{"012-colour.md", "Paint the wall", "012-colour.md"},         // says something else
		{"paint-the-wall.md", "Paint the wall", "paint-the-wall.md"}, // nothing would tell it from the others
		{"012.md", "Paint the wall", "012.md"},
		{"TODO.md:14", "Paint the wall", "TODO.md:14"},
	} {
		if got := shortFile(s[0], s[1]); got != s[2] {
			t.Errorf("%s: %s, want %s", s[0], got, s[2])
		}
	}
}
