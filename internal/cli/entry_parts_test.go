package cli

import (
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
		"  before you make it: " + brand.Cmd("sort", "ID", "--send", "--owner", "NAME") + ", for work with --done-when TEXT, prints all that it has to contain. An item that you skip this for needs the same two with --placed\n",
	} {
		if !strings.Contains(list, want) {
			t.Errorf("the list lacks %q:\n%s", want, list)
		}
	}
	one := sortOK(t, x, "sort", "B-1")
	if want := "before you make the entry: " + brand.Cmd("sort", "B-1", "--send", "--owner", "NAME", "--done-when", "TEXT") + " prints all that it has to contain\n"; !strings.Contains(one, want) {
		t.Errorf("the item lacks %q:\n%s", want, one)
	}

	// The connection broke while the entry was made: whoever repeats it looks first.
	out := sortOK(t, x, "sort", "B-1", "--send", "--owner", "ana", "--done-when", "50 runs pass")
	for _, want := range []string{"with all of this in the entry itself, the reason word for word:\n", "If a call fails or its answer is lost, look for the title there before you try again, and once more after a minute: the entry may have been made, and a list can lag behind.\n"} {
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
	out = sortOK(t, x, "sort", "B-2", "--placed", "https://plankton.test/2", "--owner", "ana", "--done-when", "p95 under 200 ms")
	if want := "  if you made that entry, it has to say this itself, and Bycatch does not add it:\n    owner: ana\n    done when: p95 under 200 ms\n"; !strings.Contains(out, want) {
		t.Errorf("placed without the send lacks %q:\n%s", want, out)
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
