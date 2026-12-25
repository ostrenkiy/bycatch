package loop

import (
	"reflect"
	"testing"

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
			if _, err := w.agent().Send(ctx, it.ID, *before); err != nil {
				t.Fatal(err)
			}
		}
		r, err := w.agent().Placed(ctx, it.ID, where, a)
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
