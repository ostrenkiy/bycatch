package loop

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

// Issue 82: Codex made entries through a connector before it had asked what goes into one, and
// none of them named the owner. So whoever lists the buffer hears it first.

func TestTheListNamesThePlacesTheAgentFills(t *testing.T) {
	w := newWorld(t)
	w.choose(rules.Choice{Kind: "task", Home: rules.HomeAgent, Value: "Linear, team Web"}, rules.Choice{Kind: "idea", Home: rules.HomeAgent, Value: "Linear, team Web"},
		rules.Choice{Kind: "decision", Home: rules.HomeAgent, Value: "Notion"}, rules.Choice{Kind: "fact", Home: "markdown"})
	state := func() []Reach {
		t.Helper()
		s, err := w.agent().State(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return s.ByAgent
	}
	w.note(w.agent(), "The cache is off in tests", "fact")
	if got := state(); got != nil {
		t.Errorf("a fact goes to a file, and yet: %+v", got)
	}
	w.note(w.agent(), "Fix the login", "task")
	w.note(w.agent(), "Tune the cache", "task")
	w.note(w.agent(), "Offer dark colours", "idea")
	if got, want := state(), []Reach{{Kinds: []string{"task", "idea"}, Place: "Linear, team Web"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("tasks and an idea: %+v, want %+v", got, want)
	}
	// What it is has not been said yet, so it can be any of them.
	w.note(w.agent(), "Something", "")
	if got, want := state(), []Reach{{Kinds: []string{"task", "idea"}, Place: "Linear, team Web"}, {Kinds: []string{"decision"}, Place: "Notion"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("with one of no kind: %+v, want %+v", got, want)
	}
}

// Owner and done-when that are said only with the address were not in what the agent was shown,
// so the entry may lack them.
func TestPlacedSaysWhatTheEntryMayLack(t *testing.T) {
	w := newWorld(t)
	w.choose(rules.Choice{Kind: "task", Home: rules.HomeAgent, Value: "Linear, team Web"})
	placed := func(where string, before *SendArgs, a SendArgs) []string {
		t.Helper()
		it := w.note(w.agent(), "Fix the login", "task")
		if before != nil {
			if _, err := w.person().Send(ctx, it.ID, *before); err != nil {
				t.Fatal(err)
			}
		}
		r, err := w.person().Placed(ctx, it.ID, where, a)
		if err != nil {
			t.Fatal(err)
		}
		return r.Check
	}
	full := SendArgs{Owner: "ana", DoneWhen: "50 runs pass"}
	const at = "https://linear.example.test/1"
	if got, want := placed(at, nil, full), []string{"owner: ana", "done when: 50 runs pass"}; !reflect.DeepEqual(got, want) {
		t.Errorf("said with the address: %q, want %q", got, want)
	}
	if got := placed(at, &full, SendArgs{}); got != nil {
		t.Errorf("asked first: %q", got)
	}
	if got := placed(at, &full, full); got != nil {
		t.Errorf("asked first, and said again: %q", got)
	}
}

// An agent that never asked what an entry says is told once, before its address is recorded.
func TestPlacedTellsFirstWhatWasNotRead(t *testing.T) {
	w := newWorld(t)
	w.choose(rules.Choice{Kind: "task", Home: rules.HomeAgent, Value: "Plankton"})
	full := SendArgs{Owner: "ana", DoneWhen: "50 runs pass"}
	const at = "https://plankton.test/1"
	it := w.note(w.agent(), "Fix the login", "task")

	// A number comes with the words too, and does not count as having read them.
	for _, where := range []string{"BYC-3", at} {
		it := w.note(w.agent(), "Tune "+where, "task")
		r, err := w.agent().Placed(ctx, it.ID, where, full)
		if err != nil || !r.Unread || r.Handoff == nil || r.Handoff.Add == "" || !r.Item.Open() {
			t.Fatalf("%s: %+v, %v", where, r, err)
		}
	}
	if r, err := w.agent().Placed(ctx, it.ID, at, full); err != nil || !r.Unread {
		t.Fatalf("never read: %+v, %v", r, err)
	}
	if r, err := w.agent().Placed(ctx, it.ID, at, full); err != nil || r.Unread || r.Item.Outcome != buffer.Placed {
		t.Errorf("read: %+v, %v", r, err)
	}

	// An address that somebody cut is no address, and a wrong one can be put right.
	_, err := w.agent().Placed(ctx, w.note(w.agent(), "Cut", "task").ID, at+"23...", full)
	fails(t, err, api.CodeUsage, "is cut short")
	_, err = w.agent().Placed(ctx, it.ID, at+"2", full)
	fails(t, err, api.CodeConflict, "left the buffer before", "--undo")

	// A file of the repository has entries of its own form.
	it = w.note(w.agent(), "Write it down", "task")
	if err := os.WriteFile(filepath.Join(w.rules.Root, "TODO.md"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if r, err := w.agent().Placed(ctx, it.ID, "TODO.md", full); err != nil || r.Unread {
		t.Errorf("a file: %+v, %v", r, err)
	}
}
