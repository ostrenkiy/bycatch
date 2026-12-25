package loop

import (
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/home"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

// asking is a world whose rules file asks a person first about these kinds.
func asking(t *testing.T, kinds ...string) *world {
	w := newWorld(t)
	for i := range w.rules.Kinds {
		for _, name := range kinds {
			w.rules.Kinds[i].AskFirst = w.rules.Kinds[i].AskFirst || w.rules.Kinds[i].Name == name
		}
	}
	return w
}

func (w *world) sentTo(key string) int {
	if w.homes[key] == nil {
		return 0
	}
	return len(w.homes[key].Sent())
}

var taskArgs = SendArgs{Kind: "task", Owner: "ana", DoneWhen: "50 runs pass", PartOf: "12"}

// Issue 74: a session prepares, one word sends, a refused item is dropped and can be undone, and
// a session cannot approve by itself.
func TestATaskWaitsForAYes(t *testing.T) {
	w := asking(t, "task")
	a, b := w.note(w.agent(), "Fix the flaky login test"), w.note(w.agent(), "Tune the cache")

	// What is missing is asked for before a person is.
	_, err := w.agent().Send(ctx, a.ID, SendArgs{Kind: "task", Owner: "ana"})
	fails(t, err, api.CodeUsage, "done-when")
	for _, e := range []Entry{a, b} {
		if r, err := w.agent().Send(ctx, e.ID, taskArgs); err != nil || !r.Proposed || !r.Item.Proposed() || r.Item.PartOf != "#12" {
			t.Fatalf("prepared: %+v, %v", r, err)
		}
	}
	// Once more changes nothing.
	if r, err := w.agent().Send(ctx, a.ID, SendArgs{}); err != nil || !r.Proposed {
		t.Errorf("sent again: %+v, %v", r, err)
	}
	s, _ := w.agent().State(ctx)
	if len(s.Unsorted) != 0 || len(s.Waiting) != 0 || len(s.Proposed) != 2 || w.sentTo("github-issues") != 0 {
		t.Fatalf("the buffer: %+v", s)
	}

	for what, do := range map[string]func() error{
		"yes":      func() error { _, err := w.agent().Approve(ctx, a.ID, ""); return err },
		"no":       func() error { _, err := w.agent().Refuse(ctx, a.ID, " "); return err },
		"done":     func() error { _, err := w.agent().Done(ctx, a.ID); return err },
		"drop":     func() error { _, err := w.agent().Drop(ctx, a.ID); return err },
		"kind":     func() error { _, err := w.agent().SetKind(ctx, a.ID, "idea"); return err },
		"question": func() error { _, err := w.agent().SetKind(ctx, a.ID, "question"); return err },
		"placed": func() error {
			_, err := w.agent().Placed(ctx, a.ID, "https://example.com/1", SendArgs{})
			return err
		},
		"under": func() error { _, err := w.agent().Under(ctx, a.ID, "item 1", testNow); return err },
	} {
		t.Run(what, func(t *testing.T) { fails(t, do(), api.CodeRefused, "waits for a person's yes", "--yes --by NAME") })
	}
	// Another kind, which nobody is asked about, is no way around it.
	if r, err := w.agent().Send(ctx, a.ID, SendArgs{Kind: "idea"}); err != nil || !r.Proposed {
		t.Errorf("as another kind: %+v, %v", r, err)
	}
	if r, err := w.agent().Send(ctx, a.ID, SendArgs{Kind: "task"}); err != nil || !r.Proposed {
		t.Errorf("and back: %+v, %v", r, err)
	}

	r, err := w.agent().Approve(ctx, a.ID, "ana")
	if err != nil || r.Item.Outcome != buffer.Sent || r.Item.Approved != "ana" {
		t.Fatalf("approved: %+v, %v", r, err)
	}
	got := w.homes["github-issues"].Sent()[0]
	if got.Title != a.Title || got.Owner != "ana" || got.DoneWhen != "50 runs pass" || got.PartOf != "#12" || strings.Contains(got.Why, "Answer") {
		t.Errorf("it was not sent as it was prepared: %+v", got)
	}
	if r, err := w.agent().Approve(ctx, a.ID, "ana"); err != nil || !r.Already {
		t.Errorf("a second yes: %+v, %v", r, err)
	}

	if r, err = w.agent().Refuse(ctx, b.ID, "ana"); err != nil || r.Item.Outcome != buffer.Dropped || r.Item.Pointer != "ana said no" {
		t.Fatalf("refused: %+v, %v", r, err)
	}
	if r, err = w.agent().Undo(ctx, b.ID); err != nil || !r.Item.Proposed() || r.Item.Owner != "ana" || r.Item.Title != b.Title {
		t.Errorf("brought back: %+v, %v", r, err)
	}
}

// Without the setting nothing changes, and --ask makes any single item wait.
func TestAskingIsAChoice(t *testing.T) {
	w := newWorld(t)
	a, b := w.note(w.agent(), "Fix the flaky login test"), w.note(w.agent(), "Tune the cache")
	if r, err := w.agent().Send(ctx, a.ID, taskArgs); err != nil || r.Item.Outcome != buffer.Sent {
		t.Errorf("sent: %+v, %v", r, err)
	}
	args := taskArgs
	args.Ask = true
	if r, err := w.agent().Send(ctx, b.ID, args); err != nil || !r.Proposed {
		t.Fatalf("prepared: %+v, %v", r, err)
	}
	if r, err := w.agent().Send(ctx, b.ID, SendArgs{}); err != nil || !r.Proposed {
		t.Errorf("a send without a yes: %+v, %v", r, err)
	}
	// A person's own command is their word.
	if r, err := w.person().Send(ctx, b.ID, SendArgs{}); err != nil || r.Item.Outcome != buffer.Sent {
		t.Errorf("sent by a person: %+v, %v", r, err)
	}
	c := w.note(w.agent(), "Drop Windows 10")
	fails(t, second(w.agent().Approve(ctx, c.ID, "ana")), api.CodeUsage, "does not wait for a yes")
	q := w.note(w.agent(), "May we drop Windows 10?", "question")
	fails(t, second(w.agent().Approve(ctx, q.ID, "ana")), api.CodeUsage, "waits for an answer")
}

func second(_ Result, err error) error { return err }

// The yes stays with an item whose home could not be reached, and is to what was shown: whoever
// changes that asks again, also for a kind that the rules do not ask about.
func TestAYesIsToTheItemAsItStands(t *testing.T) {
	w := newWorld(t)
	args := taskArgs
	args.Ask = true
	var ids []int64
	for _, title := range []string{"one", "two", "three"} {
		e := w.note(w.agent(), title)
		if _, err := w.agent().Send(ctx, e.ID, args); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, e.ID)
	}
	gh := w.homes["github-issues"]
	if gh == nil {
		w.agent().Homes(rules.Kind{Home: "github-issues"})
		gh = w.homes["github-issues"]
	}
	gh.Fail = home.Unreached("no network")
	for _, id := range ids {
		fails(t, second(w.agent().Approve(ctx, id, "ana")), api.CodeUnavailable, "no network")
	}
	if s, _ := w.agent().State(ctx); len(s.Unsorted) != 3 || s.Unsorted[0].Approved != "ana" {
		t.Fatalf("after the failure: %+v", s)
	}
	gh.Fail = nil
	if r, err := w.agent().Send(ctx, ids[0], SendArgs{Owner: "ana"}); err != nil || r.Item.Outcome != buffer.Sent {
		t.Errorf("sent later: %+v, %v", r, err)
	}
	fails(t, second(w.agent().SetKind(ctx, ids[1], "idea")), api.CodeRefused, "ana said yes to B-2 as a task")
	if r, err := w.agent().Send(ctx, ids[1], SendArgs{DoneWhen: "something else"}); err != nil || !r.Proposed || r.Item.Approved != "" {
		t.Errorf("changed after the yes: %+v, %v", r, err)
	}
	// Not even as a question, whose kind its session could take back.
	fails(t, second(w.agent().SetKind(ctx, ids[2], "question")), api.CodeRefused, "ana said yes")
	fails(t, second(w.agent().Send(ctx, ids[2], SendArgs{Kind: "question"})), api.CodeRefused, "ana said yes")
	fails(t, second(w.agent().Send(ctx, ids[1], SendArgs{Kind: "question"})), api.CodeRefused, "waits for a person's yes")
	fails(t, second(w.agent().Under(ctx, ids[2], "item 1", testNow)), api.CodeRefused, "an entry of its own")
	// A later no is the last word: what comes back waits again.
	if _, err := w.agent().Refuse(ctx, ids[2], "ana"); err != nil {
		t.Fatal(err)
	}
	if r, err := w.agent().Undo(ctx, ids[2]); err != nil || !r.Item.Proposed() || r.Item.Approved != "" {
		t.Errorf("brought back after a no: %+v, %v", r, err)
	}
	if r, err := w.agent().Send(ctx, ids[2], SendArgs{}); err != nil || !r.Proposed {
		t.Errorf("sent after a no: %+v, %v", r, err)
	}
	if n := len(gh.Sent()); n != 1 {
		t.Errorf("%d items were sent, want 1", n)
	}
}

// It holds for a home that the agent reaches with its own tools: the yes comes before the entry.
func TestAYesForAHomeOfTheAgents(t *testing.T) {
	w := asking(t, "task", "rule")
	a, b := w.note(w.agent(), "Run gofmt", "rule"), w.note(w.agent(), "No emoji", "rule")
	fails(t, second(w.agent().Placed(ctx, a.ID, "https://example.com/1", SendArgs{Owner: "ana"})), api.CodeRefused, "a person says yes before a rule goes anywhere")
	if it := w.held(a.ID); it.Owner != "" {
		t.Errorf("the refusal changed the item: %+v", it)
	}
	for _, id := range []int64{a.ID, b.ID} {
		if r, err := w.agent().Send(ctx, id, SendArgs{Owner: "ana"}); err != nil || !r.Proposed || r.Handoff != nil {
			t.Fatalf("prepared: %+v, %v", r, err)
		}
	}
	r, err := w.agent().Approve(ctx, a.ID, "ana")
	if err != nil || r.Handoff == nil {
		t.Fatalf("approved: %+v, %v", r, err)
	}
	if r, err = w.agent().Placed(ctx, a.ID, "https://example.com/1", SendArgs{}); err != nil || r.Item.Outcome != buffer.Placed {
		t.Errorf("placed: %+v, %v", r, err)
	}
	// A person at a terminal cannot put it there; the next session does.
	if r, err = w.person().Approve(ctx, b.ID, ""); err != nil || !r.Later || r.Item.Approved != "ana" {
		t.Errorf("a person's yes: %+v, %v", r, err)
	}
	if r, err = w.as("codex", api.KindAgent, "sess-b").Send(ctx, b.ID, SendArgs{}); err != nil || r.Handoff == nil {
		t.Errorf("the next session: %+v, %v", r, err)
	}
}

// A fact goes to a doc that is named with it, and the person is asked about the doc too.
func TestAProposalNamesItsDoc(t *testing.T) {
	w := asking(t, "fact")
	a := w.note(w.agent(), "The token is cached", "fact")
	fails(t, second(w.agent().Send(ctx, a.ID, SendArgs{Owner: "ana"})), api.CodeUsage, "does not say where it goes", "--to FILE")
	if r, err := w.agent().Send(ctx, a.ID, SendArgs{To: "AUTH.md"}); err != nil || !r.Proposed {
		t.Errorf("%+v, %v", r, err)
	}
}

func TestStopNamesProposalsOnce(t *testing.T) {
	w := asking(t, "task")
	a := w.note(w.agent(), "Tune the cache")
	if _, err := w.agent().Send(ctx, a.ID, taskArgs); err != nil {
		t.Fatal(err)
	}
	if ask, err := w.agent().Stop(ctx); err != nil || len(ask.Proposed) != 1 || len(ask.Sort) != 0 || len(ask.Waiting) != 0 {
		t.Errorf("the end of the turn: %+v, %v", ask, err)
	}
	if ask, _ := w.agent().Stop(ctx); !ask.Empty() {
		t.Errorf("asked twice: %+v", ask)
	}
}
