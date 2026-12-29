package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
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
	var out []string
	check := false
	for _, line := range strings.Split(text, "\n") {
		if !strings.HasPrefix(line, " ") {
			check = line == "To check, in todo/:"
		} else if m := regexp.MustCompile(`^  \S.*  ([\w-]+\.md)$`).FindStringSubmatch(line); check && m != nil {
			out = append(out, m[1])
		}
	}
	return out
}

// oldTaskAll reads the list of old tasks as a session does, part by part, and leaves it open.
func oldTaskAll(t *testing.T, x *testCLI, session, near string) string {
	t.Helper()
	x.Env["BYCATCH_SESSION"] = session
	all := sortOK(t, x, "prime", "--near", near)
	m := regexp.MustCompile(`^Old tasks, part 1 of (\d+)\.`).FindStringSubmatch(all)
	if m == nil {
		return all
	}
	most, _ := strconv.Atoi(m[1])
	for n := 2; n <= most; n++ {
		part := sortOK(t, x, "prime", "--part", strconv.Itoa(n))
		contains(t, "the part", part, fmt.Sprintf("Old tasks, part %d of %d.", n, most))
		all += part
	}
	return all
}

// oldTaskLook goes through the list and says so, where there is one.
func oldTaskLook(t *testing.T, x *testCLI, session, near string) string {
	t.Helper()
	all := oldTaskAll(t, x, session, near)
	if len(oldTaskFiles(all)) > 0 {
		contains(t, "the end", sortOK(t, x, "prime", "--looked"), "are looked through")
	}
	return all
}

// Issue 409: agents left finished tasks in the list, and told to look for some they did not. So the program
// names them: all of them once, and then it is quiet until there are enough new ones.
func TestOldTasksAreLookedThroughOnce(t *testing.T) {
	x := oldTaskCLI(t, 27)
	writeIn(t, x, "todo/lamp.md", "# The hall is dark\n\nNobody finds the switch of the lamp.\n")
	near := func(session string) []string { return oldTaskFiles(oldTaskLook(t, x, session, "a lamp")) }
	first := oldTaskLook(t, x, "first", "a lamp with a switch")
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
	later := oldTaskLook(t, x, "third", "a lamp")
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
	if n := len(oldTaskFiles(oldTaskLook(t, x, "first", "walls"))); n != 100 {
		t.Errorf("want 100, got %d", n)
	}
	if err := os.Remove(filepath.Join(filepath.Dir(sortBufferFile(x)), "old-tasks.log")); err != nil {
		t.Fatal(err)
	}
	if got := oldTaskFiles(oldTaskLook(t, x, "second", "walls")); len(got) != 0 {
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
		out := oldTaskLook(t, x, fmt.Sprint("s", i), "walls")
		got := oldTaskFiles(out)
		if want > 0 && !strings.Contains(out, oldTasksPut) {
			t.Errorf("look %d is still of the first round, and asks", i)
		}
		if n := utf8.RuneCountInString(out); len(got) != want || n > 32_000 {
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
	if got := oldTaskFiles(oldTaskAll(t, x, "first", "new")); !slices.Equal(got, []string{"old.md"}) {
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
	sortFails(t, x, 2, "give one alone", "prime", "--mine", "--told", "--near", "walls")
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
	out := oldTaskAll(t, x, "first", "wall 03")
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
	out := oldTaskAll(t, x, "first", "wall 03")
	contains(t, "the check", out, "Decisions, in docs/choices/:\n  No letters on paper  paper.md\n", "Other open tasks, in todo/:\n  Too new to check  new.md\n", "wants the same")
	// A long list is cut to the names closest to the tasks above, and says so.
	x = oldTaskCLI(t, 250)
	out = oldTaskAll(t, x, "first", "wall 03")
	contains(t, "a long list", out, "Other open tasks, those closest to the ones to check, in todo/:\n")
	if n := strings.Count(out, ".md\n") - 100; n != 100 {
		t.Errorf("want 100 names beside the 100 to check, got %d", n)
	}
}

// Issue 433: a wish that held for several places was closed when one of them was done.
func TestOldTasksAreClosedPartByPart(t *testing.T) {
	x := oldTaskCLI(t, 12)
	out := oldTaskAll(t, x, "first", "wall 03")
	contains(t, "the check", out, "does all of it already", oldTaskShown)
	writeIn(t, x, brand.RulesFile(), "[kinds.task]\nhome = \"agent\"\nplace = \"Linear, team Web\"\nneeds = [\"done-when\"]\n")
	x.Env["BYCATCH_SESSION"] = "second"
	contains(t, "a tool", sortOK(t, x, "prime", "--near", "walls"), oldTaskParts)
}

// An agent read the list in one command with several long files. Claude Code cut what they printed, the list was
// gone, and the next call said that there is none. So a look counts when the agent says that it is through.
func TestOldTasksComeAgainUntilTheyAreLookedThrough(t *testing.T) {
	x := oldTaskCLI(t, 60)
	for i := range 60 {
		writeIn(t, x, fmt.Sprintf("todo/%02d.md", i), fmt.Sprintf("# Paint wall %02d\n\n%s\n", i, strings.Repeat("The colour comes off. ", 12)))
	}
	first := sortOK(t, x, "prime", "--near", "walls")
	contains(t, "the look back", sortOK(t, x, "prime", "--mine", "--told"), oldTasksLeft)
	contains(t, "the first part", first, "part 1 of", "each with a command of its own: "+brand.Cmd("prime", "--part", "2"))
	if again := sortOK(t, x, "prime", "--near", "walls"); again != first {
		t.Errorf("the same session asks again and gets another list:\n%s", again)
	}
	if again := sortOK(t, x, "prime", "--part", "1"); again != first {
		t.Errorf("a part can be read again:\n%s", again)
	}
	sortFails(t, x, 2, "part 2 of the list of old tasks was not read yet", "prime", "--looked")
	sortFails(t, x, 2, "the list of old tasks has", "prime", "--part", "9")
	// The list stays what it is while the session closes tasks of it.
	if err := os.Remove(filepath.Join(x.Dir, "todo/00.md")); err != nil {
		t.Fatal(err)
	}
	if n := len(oldTaskFiles(oldTaskAll(t, x, "first", "walls"))); n != 60 {
		t.Errorf("want the same 60 in the same session, got %d", n)
	}
	// The session ends here without a word. The next one gets the list, as it is by then.
	x.Now = x.Now.Add(24 * time.Hour)
	if n := len(oldTaskFiles(oldTaskLook(t, x, "second", "walls"))); n != 59 {
		t.Errorf("want 59 in the next session, got %d", n)
	}
	for _, s := range []string{"second", "third"} {
		if got := oldTaskFiles(oldTaskAll(t, x, s, "walls")); len(got) != 0 {
			t.Errorf("%s: it was looked through: %v", s, got)
		}
	}
	contains(t, "nothing open", sortOK(t, x, "prime", "--looked"), "no list of old tasks is open in this session")
}

// Two sessions at the same time don't look through the same list, and don't ask the person twice.
func TestOldTasksGoToOneSessionAtATime(t *testing.T) {
	x := oldTaskCLI(t, 5)
	oldTaskAll(t, x, "first", "walls")
	contains(t, "the other", oldTaskAll(t, x, "second", "walls"), "another session is looking through the old tasks now")
	contains(t, "the other", sortOK(t, x, "prime", "--looked"), "no list of old tasks is open in this session")
	x.Now = x.Now.Add(3 * time.Hour)
	if n := len(oldTaskFiles(oldTaskAll(t, x, "second", "walls"))); n != 5 {
		t.Errorf("the first one never came back, and the second gets %d", n)
	}
	x.Env["BYCATCH_SESSION"] = "first"
	contains(t, "the one that comes back", sortOK(t, x, "prime", "--looked"), "no list of old tasks is open in this session")
	if n := len(oldTaskFiles(oldTaskLook(t, x, "second", "walls"))); n != 5 {
		t.Errorf("the second still has its list, got %d", n)
	}
	if got := oldTaskFiles(oldTaskAll(t, x, "first", "walls")); len(got) != 0 {
		t.Errorf("it is done: %v", got)
	}
}

// The other session can be on another machine that shares the inbox.
func TestOldTasksGoToOneMachineAtATime(t *testing.T) {
	x := oldTaskCLI(t, 5)
	sortOK(t, x, "add", "A note", "--why", "x")
	oldTaskAll(t, x, "first", "walls")
	for _, f := range []string{"old-tasks.log", "old-tasks-open.json"} {
		if err := os.Remove(filepath.Join(filepath.Dir(sortBufferFile(x)), f)); err != nil {
			t.Fatal(err)
		}
	}
	contains(t, "the other machine", oldTaskAll(t, x, "second", "walls"), "another session is looking through the old tasks now")
}

// An agent that never says that it is through does not make every later session read the list.
func TestOldTasksComeLessOftenAfterThreeTries(t *testing.T) {
	x := oldTaskCLI(t, 5)
	want := []int{5, 5, 5, 0, 0, 0, 0, 0, 0, 5, 0}
	for day, n := range want {
		if got := oldTaskFiles(oldTaskAll(t, x, fmt.Sprint("day", day), "walls")); len(got) != n {
			t.Errorf("day %d: want %d, got %d", day, n, len(got))
		}
		x.Now = x.Now.Add(24 * time.Hour)
	}
}

// Each part stays below what a harness shows, in every script, and no task is lost between two of them.
func TestOldTasksComeInParts(t *testing.T) {
	for _, word := range []string{"wall ", "стена ", "壁の色"} {
		x := oldTaskCLI(t, 0)
		for i := range 100 {
			writeIn(t, x, fmt.Sprintf("todo/%03d.md", i), fmt.Sprintf("# %03d %s\n\n%s\n", i, strings.Repeat(word, 12), strings.Repeat(word, 60)))
		}
		all := sortOK(t, x, "prime", "--near", "walls")
		m := regexp.MustCompile(`part 1 of (\d+)`).FindStringSubmatch(all)
		if m == nil {
			t.Fatalf("%s: no parts:\n%s", word, all)
		}
		most, _ := strconv.Atoi(m[1])
		for n := 1; n <= most; n++ {
			part := sortOK(t, x, "prime", "--part", strconv.Itoa(n))
			if c := utf8.RuneCountInString(part); c > oldPartChars+400 || len(part) > oldPartBytes+800 {
				t.Errorf("%s: part %d has %d characters and %d bytes", word, n, c, len(part))
			}
			if n > 1 {
				all += part
			}
		}
		seen := oldTaskFiles(all)
		slices.Sort(seen)
		if len(seen) != 100 || len(slices.Compact(seen)) != 100 {
			t.Errorf("%s: want each of the 100 once, got %d", word, len(seen))
		}
		if n := strings.Count(all, "prime --looked"); n != 1 {
			t.Errorf("%s: what closes the look stands there %d times", word, n)
		}
	}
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

// Asked about "012, 034", the person had to ask which ones. A note that had its answer went on with the old
// number, and a later session put the whole list to them again.
func TestTheFirstLookNamesEachTask(t *testing.T) {
	contains(t, "the question", oldTasksPut, "night export (012)", "never a number alone", "May 6 old tasks go: night export", oldTasksSeen, oldTasksRestOf)
	contains(t, "the note", oldTasksSeen, "have seen this list", "only with the title", "take this note out")
	contains(t, "a later look", oldTasksTell, "the name of each task")
	if n := len([]rune(oldTasksTitle + oldTasksSeen)); n > 600 {
		t.Errorf("the agent copies this into the note: %d characters", n)
	}
}
