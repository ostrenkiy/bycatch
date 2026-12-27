package cli

import (
	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/home/markdown"
	"github.com/ostrenkiy/bycatch/internal/loop"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/brand"
)

// Issue 82: before an agent makes an entry with its own tools, it has read what goes into one.
// The tool is any tool: Bycatch knows only the words in the rules file.
func TestTheAgentHearsFirstWhatAnEntryContains(t *testing.T) {
	x := sortCLI(t)
	text := "[kinds.task]\nhome = \"agent\"\nplace = \"Plankton, board Web, with the label night\"\nneeds = [\"done-when\"]\n"
	if err := os.WriteFile(filepath.Join(x.Dir, ".bycatch.rules.toml"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	sortOK(t, x, "add", "Fix the login", "--why", "It fails.", "--kind", "task")

	list := sortOK(t, x, "sort")
	for _, want := range []string{
		"you make the entry yourself for task, in: Plankton, board Web, with the label night\n",
		"  before you make it or add to one that is there: " + brand.Cmd("sort", "ID", "--send", "--owner", "NAME") + ", for work with --done-when TEXT, prints all that it has to contain. --placed records nothing for an item that skipped this\n",
	} {
		if !strings.Contains(list, want) {
			t.Errorf("the list lacks %q:\n%s", want, list)
		}
	}
	one := sortOK(t, x, "sort", "B-1")
	if want := "before you make the entry or add to one: " + brand.Cmd("sort", "B-1", "--send", "--owner", "NAME", "--done-when", "TEXT") + " prints all that it has to contain\n"; !strings.Contains(one, want) {
		t.Errorf("the item lacks %q:\n%s", want, one)
	}

	// The connection broke while the entry was made: whoever repeats it looks first.
	out := sortOK(t, x, "sort", "B-1", "--send", "--owner", "ana", "--done-when", "50 runs pass")
	for _, want := range []string{"with all of this in the entry itself, the reason word for word and in full:\n", "If a call fails or its answer is lost, look for the title there before you try again, and once more after a minute: the entry may have been made, and a list can lag behind.\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("the send lacks %q:\n%s", want, out)
		}
	}
	if one := sortOK(t, x, "sort", "B-1"); !strings.Contains(one, brand.Cmd("sort", "B-1", "--send")+" prints all") {
		t.Errorf("what was said is asked for again:\n%s", one)
	}
	if out := sortOK(t, x, "sort", "B-1", "--placed", "https://plankton.test/1"); strings.Contains(out, "has to say") {
		t.Errorf("placed after the send:\n%s", out)
	}

	sortOK(t, x, "add", "Tune the cache", "--why", "It is slow.", "--kind", "task")
	r := x.run("sort", "B-2", "--placed", "https://plankton.test/2", "--owner", "ana", "--done-when", "p95 under 200 ms")
	if r.Code == api.ExitOK || !strings.Contains(r.Stderr, "B-2 is not recorded yet") || !strings.Contains(r.Stdout, "  done when  p95 under 200 ms\n") {
		t.Errorf("placed without the send: exit %d\n%s%s", r.Code, r.Stdout, r.Stderr)
	}
	if out := sortOK(t, x, "sort", "B-2", "--placed", "https://plankton.test/2"); !strings.HasPrefix(out, "+ B-2 placed in https://plankton.test/2\n") {
		t.Errorf("placed after that:\n%s", out)
	}
}

// Where Bycatch writes the entry, there is nothing to say about it.
func TestTheListIsQuietWhereItMakesTheEntry(t *testing.T) {
	x := sortCLI(t)
	sortOK(t, x, "add", "Fix the login", "--why", "It fails.", "--kind", "task")
	if out := sortOK(t, x, "sort") + sortOK(t, x, "sort", "B-1"); strings.Contains(out, "yourself for") || strings.Contains(out, "before you make") {
		t.Errorf("GitHub Issues:\n%s", out)
	}
}

// Issue 150: nine agents gave an idea, an owner and an addition nine shapes, and two entries that
// were there lost their text. So the send says how each looks, for a tool of any name.
func TestTheSendSaysHowAnEntryLooks(t *testing.T) {
	x := sortCLI(t)
	text := "[weight]\ndetails = \"quiet\"\n[kinds.task]\nhome = \"agent\"\nplace = \"Plankton\"\nneeds = [\"done-when\"]\n[kinds.idea]\nhome = \"agent\"\nplace = \"Plankton\"\n[kinds.rule]\nhome = \"agent\"\nplace = \"the instruction file\"\n"
	if err := os.WriteFile(filepath.Join(x.Dir, ".bycatch.rules.toml"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	sortOK(t, x, "add", "Fix the login", "--why", "It fails\nin Safari.", "--kind", "task")
	sortOK(t, x, "add", "Try a dark theme", "--why", "Two people asked.", "--kind", "idea")
	sortOK(t, x, "add", "Run the linter", "--why", "CI fails.", "--kind", "rule")

	task := sortOK(t, x, "sort", "B-1", "--send", "--owner", "ana", "--done-when", "50 runs pass")
	idea := sortOK(t, x, "sort", "B-2", "--send", "--owner", "ana")
	rule := sortOK(t, x, "sort", "B-3", "--send", "--owner", "ana")
	mark := `begin the title with "Idea: "`
	for _, want := range []string{`"Owner: ana". Assign nobody`, " · Fix the login. It fails in Safari. Done when: 50 runs pass. Owner: ana\n", "All that the entry says already stays, word for word."} {
		if !strings.Contains(task, want) {
			t.Errorf("the task lacks %q:\n%s", want, task)
		}
	}
	if !strings.Contains(idea, mark) || !strings.Contains(idea, " · Try a dark theme. Two people asked. Owner: ana\n") || strings.Contains(task, mark) {
		t.Errorf("only an idea is marked:\n%s\n%s", idea, task)
	}
	if strings.Contains(rule, "Unless the place says otherwise") || strings.Contains(rule, "Details") {
		t.Errorf("a rule goes into a file:\n%s", rule)
	}
	// A detail is added in the same way.
	sortOK(t, x, "add", "The button is grey", "--why", "Only in Safari.")
	if out := sortOK(t, x, "sort", "B-4", "--under", "Plankton 12"); !strings.Contains(out, "All that the entry says already stays, word for word.") {
		t.Errorf("the detail:\n%s", out)
	}
}

// Issue 148: several items in full with one command, so that nobody writes a loop.
func TestSortShowsSeveralInFull(t *testing.T) {
	x := sortCLI(t)
	long := strings.Repeat("It fails in Safari. ", 30) + "The end."
	sortOK(t, x, "add", "Fix the login", "--why", long, "--kind", "task")
	sortOK(t, x, "add", "Tune the cache", "--why", "It is slow.")
	if list := sortOK(t, x, "sort"); strings.Contains(list, "The end.") || !strings.Contains(list, brand.Cmd("sort", "--show", "ID", "ID")+" shows as many as you name in full\n") {
		t.Errorf("the list:\n%s", list)
	}
	out := sortOK(t, x, "sort", "B-1", "b2")
	if !strings.Contains(out, "The end.") || !strings.Contains(out, "\n\nB-2 · unsorted") || strings.Count(out, "Only titles were compared.") > 1 {
		t.Errorf("both:\n%s", out)
	}
	if shown := sortOK(t, x, "sort", "--show", "B-1", "B-2"); shown != out {
		t.Errorf("--show with two:\n%s\nwithout it:\n%s", shown, out)
	}
	var both struct{ Items []loop.Result }
	r := x.run("sort", "B-1", "B-2", "--json")
	oneJSON(t, r.Stdout, &both)
	if len(both.Items) != 2 || both.Items[0].Item.Ref != "B-1" || !strings.HasSuffix(both.Items[0].Item.Why, "The end.") || both.Items[1].Item.Ref != "B-2" {
		t.Errorf("--json: %s", r.Stdout)
	}
	sortFails(t, x, api.ExitNotFound, "there is no leftover B-9", "sort", "B-1", "B-9")
	sortFails(t, x, api.ExitUsage, `"x"`, "sort", "B-1", "x")
}

// Issue 199: agents name several ids in one command, and each is done with a line of its own.
func TestSortTakesSeveral(t *testing.T) {
	x := sortCLI(t)
	for _, title := range []string{"Keep the v1 importer", "Prices are in cents", "Tidy the login", "An old thought"} {
		sortOK(t, x, "add", title, "--why", "ana said so")
	}
	contains(t, "--kind", sortOK(t, x, "sort", "B-1", "B-2", "--kind", "decision"), "B-1", "B-2")
	contains(t, "--send", sortOK(t, x, "sort", "B-1", "B-2", "B-1", "--send", "--owner", "ana"), "+ B-1 sent to ", "+ B-2 sent to ")
	if sent := x.home(markdown.Adapter.Key).Sent(); len(sent) != 2 {
		t.Errorf("sent: %+v", sent)
	}
	// One that fails keeps none of the others from going, and the command says so.
	r := x.run("sort", "B-3", "B-99", "B-4", "--drop")
	if r.Code != api.ExitNotFound {
		t.Errorf("exit %d", r.Code)
	}
	contains(t, "--drop", r.Stdout, "B-3", "! B-99: there is no leftover B-99", "B-4")
	contains(t, "--undo", sortOK(t, x, "sort", "--undo", "B-3", "B-4"), "B-3", "B-4")
	contains(t, "--done", sortOK(t, x, "sort", "--done", "B-3", "B-4", "--proof", "https://example.test/changes/7"), "B-3", "B-4")
	contains(t, "at the end", sortOK(t, x, "sort"), "the buffer is empty")
}
