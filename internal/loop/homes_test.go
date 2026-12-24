package loop

import (
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/tq/internal/api"
	"github.com/ostrenkiy/tq/internal/brand"
	"github.com/ostrenkiy/tq/internal/buffer"
	"github.com/ostrenkiy/tq/internal/rules"
)

func (w *world) use(text string) {
	w.t.Helper()
	r, err := rules.Parse(text, "the rules file")
	if err != nil {
		w.t.Fatal(err)
	}
	r.Root = w.rules.Root
	w.rules = r
}

func (w *world) choose(choices ...rules.Choice) {
	w.t.Helper()
	got, err := rules.Fill(rules.Preset(), "the rules file", choices)
	if err != nil {
		w.t.Fatal(err)
	}
	w.use(got.Text)
}

// Until somebody picks a home, the item stays: no failed send, what to ask, and how to go on.
func TestSendWhereNoHomeIsChosen(t *testing.T) {
	w := newWorld(t)
	w.use(rules.Preset())
	it := w.note(w.agent(), "Fix the flaky login test", "task")

	r, err := w.agent().Send(ctx, it.ID, SendArgs{Owner: "ana"})
	if err != nil || r.Undecided == nil || !r.Item.Open() || r.Item.Failure != "" || !r.Item.FailedAt.IsZero() || r.Item.Waits {
		t.Fatalf("sent: %+v, %v", r, err)
	}
	u := *r.Undecided
	if u.Words != "tasks and ideas" || !strings.HasSuffix(u.Question, "?") || u.Record != brand.Cmd("init", "--tasks", "HOME") || u.Then != brand.Cmd("sort", "B-1", "--send", "--done-when", "TEXT") {
		t.Errorf("what is said: %+v", u)
	}
	s, _ := w.agent().State(ctx)
	if len(s.Unsorted) != 1 || len(s.Waiting) != 0 || len(s.Undecided) != 1 || s.Undecided[0].Words != "tasks and ideas" {
		t.Errorf("the buffer: %+v", s)
	}
	// It can still be done, dropped, or recorded where the person has put it.
	if r, err := w.agent().Placed(ctx, it.ID, "https://tracker.example.test/1", SendArgs{DoneWhen: "50 runs pass"}); err != nil || r.Item.Outcome != buffer.Placed {
		t.Errorf("placed: %+v, %v", r, err)
	}

	// Chosen, it goes; and what was said before is remembered.
	it = w.note(w.agent(), "Tune the cache", "task")
	w.agent().Send(ctx, it.ID, SendArgs{Owner: "ana", DoneWhen: "p95 under 200 ms"})
	w.choose(rules.Choice{Kind: "task", Home: rules.HomeGitHub})
	if r, err := w.agent().Send(ctx, it.ID, SendArgs{}); err != nil || r.Item.Outcome != buffer.Sent {
		t.Errorf("sent after the choice: %+v, %v", r, err)
	}
}

// The agent's own connector: the send says what to put where, and the address ends it.
func TestSendThroughTheAgent(t *testing.T) {
	w := newWorld(t)
	w.choose(rules.Choice{Kind: "task", Home: rules.HomeAgent, Place: "Linear, team Web"})
	it := w.note(w.agent(), "Fix the flaky login test", "task")
	_, err := w.agent().Send(ctx, it.ID, SendArgs{Owner: "ana"})
	fails(t, err, api.CodeUsage, "B-1 has no done-when")
	_, err = w.agent().Placed(ctx, it.ID, "https://linear.example.test/1", SendArgs{})
	fails(t, err, api.CodeUsage, "B-1 has no done-when")

	r, err := w.agent().Send(ctx, it.ID, SendArgs{DoneWhen: "50 runs pass"})
	if err != nil || r.Handoff == nil || r.Handoff.Place != "Linear, team Web" || r.Item.Owner != "ana" || r.Item.DoneWhen != "50 runs pass" || !r.Item.Open() || len(w.homes) != 0 {
		t.Fatalf("sent: %+v, %v", r, err)
	}
	if r, err := w.agent().Placed(ctx, it.ID, "https://linear.example.test/1", SendArgs{}); err != nil || r.Item.Pointer != "https://linear.example.test/1" {
		t.Errorf("placed: %+v, %v", r, err)
	}

	// The words come from a file that can be a stranger's.
	w.use("[kinds.task]\nhome = \"agent\"\nplace = \"\"\"a\nb" + strings.Repeat("c", 900) + "\"\"\"\n")
	it = w.note(w.agent(), "Another", "task")
	if r, err := w.agent().Send(ctx, it.ID, SendArgs{Owner: "ana"}); err != nil || strings.Contains(r.Handoff.Place, "\n") || len([]rune(r.Handoff.Place)) > 200 {
		t.Errorf("a long place: %+v, %v", r.Handoff, err)
	}
}

// The end of a turn raises a kind without a home once in a session, and a new session or a
// new subject once more.
func TestStopRaisesAMissingHomeOnce(t *testing.T) {
	w := newWorld(t)
	w.use(rules.Preset())
	stop := func(l *Loop) (refs, words string) {
		t.Helper()
		w.now = w.now.Add(time.Minute)
		l.Now = w.now
		ask, err := l.Stop(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range ask.Sort {
			refs += e.Ref + " "
		}
		for _, u := range ask.Undecided {
			words += u.Words + "; "
		}
		return refs, words
	}
	check := func(l *Loop, refs, words string) {
		t.Helper()
		if r, u := stop(l); r != refs || u != words {
			t.Errorf("asked about %q and %q, want %q and %q", r, u, refs, words)
		}
	}
	a := w.agent()
	w.note(a, "one", "task")
	check(a, "B-1 ", "tasks and ideas; ")
	w.note(a, "two", "idea")
	check(a, "", "")
	w.note(a, "three", "task")
	w.note(a, "four", "decision")
	w.note(a, "five")
	check(a, "B-4 B-5 ", "decisions and facts; ")
	b := w.as("claude-code", api.KindAgent, "sess-b")
	w.note(b, "six", "task")
	check(b, "B-6 ", "tasks and ideas; ")
	// Once there is a home, a new item is asked about like any other.
	w.choose(rules.Choice{Kind: "task", Home: rules.HomeGitHub})
	a = w.agent()
	w.note(a, "seven", "task")
	check(a, "B-7 ", "")
}
