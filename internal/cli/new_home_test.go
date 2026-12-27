package cli

import (
	"os"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/home"
	"github.com/ostrenkiy/bycatch/internal/home/hometest"
	"github.com/ostrenkiy/bycatch/internal/homes"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

// Issue 24: a home is added with one entry, and nothing else is touched. The tool here is made
// up, and the entry is all that these tests give.

// An adapter: its key, its setting with the check, its answers, and
// the send itself all come from the entry.
func TestANewAdapterIsAnEntry(t *testing.T) {
	shelf := &hometest.Fake{}
	var at home.Place
	t.Cleanup(homes.Extend(homes.Home{Name: "The Shelf",
		Adapter: &home.Adapter{
			Key: "shelf", Answers: []string{"shelf"}, Doc: "a slip on the shelf",
			Settings: []home.Setting{{Key: "room", Check: func(v string) (string, string) {
				if strings.Contains(v, " ") {
					return "a room with a blank in it", "write it as room = \"hall\""
				}
				return "", ""
			}}},
			Default:  func(kind string) string { return kind + "-room" },
			Goes:     func(set home.Settings) string { return "a slip in " + set["room"] },
			New:      func(p home.Place) home.Home { at = p; return shelf },
			Together: true,
		}}))

	x := homesRepo(t, "")
	x.Real = true
	x.run("init")
	if text, _ := os.ReadFile(rules.Path(x.Dir)); !strings.Contains(string(text), "a slip on the shelf") {
		t.Errorf("the rules file does not explain the home:\n%s", text)
	}
	if help := x.run("init", "--help").Stdout; !strings.Contains(strings.Join(strings.Fields(help), " "), "files, tracker, shelf, ") {
		t.Errorf("the help:\n%s", help)
	}
	r := x.run("init", "--home", "task=shelf")
	if r.Code != api.ExitOK || !strings.Contains(r.Stdout, "a slip in task-room") {
		t.Errorf("the choice: exit %d\n%s%s", r.Code, r.Stdout, r.Stderr)
	}
	sortOK(t, x, "add", "Fix the login", "--why", "It fails.", "--kind", "task")
	if out := sortOK(t, x, "sort", "B-1", "--send", "--owner", "ana", "--done-when", "50 runs pass"); out != "+ B-1 sent to fake://items/1\n" {
		t.Errorf("the send prints %q", out)
	}
	if sent := shelf.Sent(); len(sent) != 1 || sent[0].Title != "Fix the login" || at.Set["room"] != "task-room" {
		t.Errorf("sent %+v, made for %+v", sent, at)
	}

	// The rules file is held to the entry.
	for text, says := range map[string]string{
		"[kinds.task]\nhome = \"shelf\"\nroom = \"a b\"\n": "gives the kind task a room with a blank in it",
		"[kinds.task]\nhome = \"agent\"\nroom = \"a\"\n":   "gives the kind task a room, which only the home shelf takes",
		"[kinds.task]\nhome = \"shelf\"\nplace = \"a\"\n":  "gives the kind task a place, which only the home agent takes",
	} {
		if _, err := rules.Parse(text, "the file"); err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("%q: %v, want %q", text, err, says)
		}
	}
}
