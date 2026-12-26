package loop

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/home"
)

const vat = "Harbour office wants prices without VAT in every new file made for them"

// Issue 319: a rule was written into CLAUDE.md on a branch, and the session on the next branch
// built the opposite.
func TestARuleOfAnotherBranchStaysInView(t *testing.T) {
	n := newNet(t)
	n.files.now["CLAUDE.md"] = home.Stands
	if err := os.WriteFile(filepath.Join(n.rules.Root, "CLAUDE.md"), []byte("# Boats\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	place := func(title, kind, where, branch string) string {
		t.Helper()
		l := n.loop()
		e, err := l.Note(ctx, NoteArgs{Title: title, Why: "They said so.", Kind: kind, DoneWhen: "x", Origin: buffer.Origin{Branch: branch}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := l.Placed(ctx, e.ID, where, SendArgs{Owner: "ana"}); err != nil {
			t.Fatal(err)
		}
		return e.Ref
	}
	rule := place(vat, "rule", "CLAUDE.md#Rules", "weekend")
	place("Send the harbour office its file on Fridays", "task", "CLAUDE.md", "weekend")
	place("Keep the file on the wiki", "rule", "https://wiki.example.test/1", "weekend")
	place("Nobody knows the branch", "rule", "CLAUDE.md", "")

	state := func(l *Loop) []Elsewhere {
		t.Helper()
		s, err := l.State(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return s.Elsewhere
	}
	got := state(n.after(day))
	if len(got) != 1 || got[0].Ref != rule || got[0].Title != vat || got[0].File != "CLAUDE.md" || got[0].On != "weekend" {
		t.Fatalf("elsewhere: %+v", got)
	}
	n.files.text = map[string]string{"CLAUDE.md": "# Boats\n\nEvery new file made for the harbour office shows prices without VAT.\n"}
	if got := state(n.after(day)); len(got) != 0 {
		t.Errorf("the file here has it: %+v", got)
	}
	n.files.text = nil
	if got := state(n.after(KeepFor + day)); len(got) != 0 {
		t.Errorf("after its time: %+v", got)
	}
}

func TestWhatAFileSays(t *testing.T) {
	for name, c := range map[string]struct {
		text string
		says bool
	}{
		"in other words":     {"Every new file made for the harbour office\nshows prices without VAT (`pricing.without_vat()`).", true},
		"as a heading":       {"## " + vat + "\n\nSince December.", true},
		"an item of a list":  {"- Boats are cheap.\n- New files for the harbour office have prices without VAT.\n", true},
		"an empty file":      {"", false},
		"words all over it":  {"- Prices include VAT.\n- Every file has a header.\n- The office is at the harbour.\n- Tests are new.\n", false},
		"one word in common": {"The harbour is closed in winter.", false},
	} {
		if got := says(c.text, vat); got != c.says {
			t.Errorf("%s: %v", name, got)
		}
	}
}
