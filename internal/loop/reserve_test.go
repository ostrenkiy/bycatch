package loop

import (
	"context"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/home"
	"github.com/ostrenkiy/bycatch/internal/home/hometest"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

// slow is a home that says when a send has begun, and then waits until it may go on.
type slow struct {
	hometest.Fake
	begun, goOn chan struct{}
}

func (s *slow) Send(ctx context.Context, it home.Item) (home.Pointer, error) {
	s.begun <- struct{}{}
	<-s.goOn
	return s.Fake.Send(ctx, it)
}

// Two sessions sort the same item at the same moment: its home gets it once, whichever home
// that is, and the second session changes nothing while the first is at it.
func TestAnItemIsSentByOneSessionAtATime(t *testing.T) {
	w := newWorld(t)
	it := w.note(w.agent(), "Tune the cache size")
	h := &slow{begun: make(chan struct{}), goOn: make(chan struct{})}
	first := w.as("claude-code", api.KindAgent, "sess-a")
	first.Homes = func(rules.Kind) (home.Home, error) { return h, nil }
	second := w.as("codex", api.KindAgent, "sess-b")

	done := make(chan error)
	go func() {
		_, err := first.Send(ctx, it.ID, SendArgs{Kind: "task", Owner: "ana", DoneWhen: "p95 under 200 ms"})
		done <- err
	}()
	<-h.begun
	busy := func(what string, err error) {
		t.Helper()
		if err == nil {
			t.Errorf("%s went through during the send", what)
			return
		}
		fails(t, err, api.CodeUnavailable, "B-1", "another command", "try again")
	}
	_, err := second.Send(ctx, it.ID, SendArgs{Kind: "idea", Owner: "bob"})
	busy("a second send", err)
	_, err = second.Drop(ctx, it.ID)
	busy("a drop", err)
	_, err = second.SetKind(ctx, it.ID, "idea")
	busy("another kind", err)
	_, err = second.Placed(ctx, it.ID, "https://example.test/7", SendArgs{Kind: "task", Owner: "bob"})
	busy("a placing", err)
	h.goOn <- struct{}{}
	if err := <-done; err != nil {
		t.Fatalf("the first send: %v", err)
	}

	r, err := second.Send(ctx, it.ID, SendArgs{Kind: "idea", Owner: "bob"})
	if err != nil || !r.Already || r.Item.Owner != "ana" || r.Item.Kind != "task" {
		t.Errorf("the second send afterwards: %+v, %v", r, err)
	}
	if sent := h.Sent(); len(sent) != 1 {
		t.Errorf("the home got it %d times", len(sent))
	}
}

// A send that did not happen leaves the item to everybody at once, whatever stopped it: an
// error, or a home that nobody has chosen yet. The buffer is a file here, which does
// nothing for a command that was told to stop.
func TestASendThatStoppedLeavesTheItemFree(t *testing.T) {
	task := SendArgs{Kind: "task", Owner: "ana", DoneWhen: "p95 under 200 ms"}
	to := func(h home.Home) Homes { return func(rules.Kind) (home.Home, error) { return h, nil } }
	for what, tc := range map[string]struct {
		send func(l *Loop, id int64) (Result, error)
		// stays is set where the send ends without an error: it says why the item stays.
		stays func(Result) bool
	}{
		"a part is missing": {send: func(l *Loop, id int64) (Result, error) {
			return l.Send(ctx, id, SendArgs{Kind: "task"})
		}},
		"the kind has no home yet": {send: func(l *Loop, id int64) (Result, error) {
			r, err := rules.Parse(rules.Preset(), "the rules file")
			if err != nil {
				return Result{}, err
			}
			l.Rules = r
			return l.Send(ctx, id, task)
		}, stays: func(r Result) bool { return r.Undecided != nil }},
		"the home is out of reach": {send: func(l *Loop, id int64) (Result, error) {
			l.Homes = to(&hometest.Fake{Fail: home.Unreached("no answer")})
			return l.Send(ctx, id, task)
		}},
		"the command was stopped": {send: func(l *Loop, id int64) (Result, error) {
			ctx, cancel := context.WithCancel(ctx)
			l.Homes = func(rules.Kind) (home.Home, error) {
				cancel()
				return &hometest.Fake{Fail: home.Unreached("stopped")}, nil
			}
			return l.Send(ctx, id, task)
		}},
	} {
		w := newWorld(t)
		b := buffer.Open(buffer.Path(t.TempDir()))
		t.Cleanup(func() { b.Close() })
		first, second := w.agent(), w.as("codex", api.KindAgent, "sess-b")
		first.Buffer, second.Buffer = b, b
		it := w.note(first, "Tune the cache size")
		r, err := tc.send(first, it.ID)
		switch {
		case tc.stays == nil && err == nil:
			t.Errorf("%s: no error", what)
		case tc.stays != nil && (err != nil || !tc.stays(r) || !r.Item.Open()):
			t.Errorf("%s: %+v, %v; want the item to stay, and why", what, r, err)
		}
		if _, err := second.Drop(ctx, it.ID); err != nil {
			t.Errorf("%s: a drop right after: %v", what, err)
		}
	}
}

// An item that the agent puts into its home itself is that session's own for a while, or two
// sessions would each make the same ticket. The session is never in its own way.
func TestAnItemThatIsHandedOverIsOneSessions(t *testing.T) {
	const address = "https://linear.example/T-7"
	handed := func(t *testing.T) (w *world, own, other *Loop, id int64) {
		w = newWorld(t)
		own, other = w.agent(), w.as("codex", api.KindAgent, "sess-b")
		id = w.note(own, "Run the linter before every commit").ID
		if r, err := own.Send(ctx, id, SendArgs{Kind: "rule", Owner: "ana"}); err != nil || r.Handoff == nil {
			t.Fatalf("the send: %+v, %v", r, err)
		}
		return w, own, other, id
	}

	_, own, other, id := handed(t)
	_, err := other.Send(ctx, id, SendArgs{})
	fails(t, err, api.CodeUnavailable, "another command or session")
	_, err = other.Placed(ctx, id, address, SendArgs{})
	fails(t, err, api.CodeUnavailable, "another command or session")
	if r, err := own.Send(ctx, id, SendArgs{}); err != nil || r.Handoff == nil {
		t.Errorf("the same session sends it once more: %+v, %v", r, err)
	}
	if r, err := own.Placed(ctx, id, address, SendArgs{}); err != nil || r.Item.Pointer != address {
		t.Errorf("the session records it: %+v, %v", r, err)
	}

	for what, do := range map[string]func(l *Loop, id int64) (Result, error){
		"drop": func(l *Loop, id int64) (Result, error) { return l.Drop(ctx, id) },
		"done": func(l *Loop, id int64) (Result, error) { return l.Done(ctx, id) },
		"kind": func(l *Loop, id int64) (Result, error) { return l.SetKind(ctx, id, "idea") },
	} {
		_, own, _, id := handed(t)
		if _, err := do(own, id); err != nil {
			t.Errorf("%s by the session that has the item: %v", what, err)
		}
	}
}

// keys is a buffer that remembers the keys of its notes.
type keys struct {
	buffer.Buffer
	seen []string
}

func (k *keys) Add(ctx context.Context, n buffer.Note) (buffer.Item, error) {
	k.seen = append(k.seen, n.Key)
	return k.Buffer.Add(ctx, n)
}

// Every note gets a key of its own, so that it can be sent again: two notes with the same
// words are still two.
func TestEveryNoteHasAKey(t *testing.T) {
	w := newWorld(t)
	l := w.agent()
	k := &keys{Buffer: l.Buffer}
	l.Buffer = k
	if a, b := w.note(l, "Tune the cache size"), w.note(l, "Tune the cache size"); a.ID == b.ID {
		t.Errorf("two notes became %s", a.Ref)
	}
	if len(k.seen) != 2 || len(k.seen[0]) < 26 || k.seen[0] == k.seen[1] {
		t.Errorf("the keys: %q", k.seen)
	}
}
