package loop

import (
	"context"
	"testing"

	"github.com/ostrenkiy/tq/internal/api"
	"github.com/ostrenkiy/tq/internal/buffer"
	"github.com/ostrenkiy/tq/internal/home"
	"github.com/ostrenkiy/tq/internal/home/hometest"
	"github.com/ostrenkiy/tq/internal/rules"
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

// A send that did not happen leaves the item to everybody at once, whatever stopped it. The
// buffer is a file here, which does nothing for a command that was told to stop.
func TestASendThatStoppedLeavesTheItemFree(t *testing.T) {
	task := SendArgs{Kind: "task", Owner: "ana", DoneWhen: "p95 under 200 ms"}
	to := func(h home.Home) Homes { return func(rules.Kind) (home.Home, error) { return h, nil } }
	for what, send := range map[string]func(l *Loop, id int64) error{
		"a part is missing": func(l *Loop, id int64) error {
			_, err := l.Send(ctx, id, SendArgs{Kind: "task"})
			return err
		},
		"the kind has no adapter": func(l *Loop, id int64) error {
			_, err := l.Send(ctx, id, SendArgs{Kind: "rule", Owner: "ana"})
			return err
		},
		"the home is out of reach": func(l *Loop, id int64) error {
			l.Homes = to(&hometest.Fake{Fail: home.Unreached("no answer")})
			_, err := l.Send(ctx, id, task)
			return err
		},
		"the command was stopped": func(l *Loop, id int64) error {
			ctx, cancel := context.WithCancel(ctx)
			l.Homes = func(rules.Kind) (home.Home, error) {
				cancel()
				return &hometest.Fake{Fail: home.Unreached("stopped")}, nil
			}
			_, err := l.Send(ctx, id, task)
			return err
		},
	} {
		w := newWorld(t)
		b := buffer.Open(buffer.Path(t.TempDir()))
		t.Cleanup(func() { b.Close() })
		first, second := w.agent(), w.as("codex", api.KindAgent, "sess-b")
		first.Buffer, second.Buffer = b, b
		it := w.note(first, "Tune the cache size")
		if err := send(first, it.ID); err == nil {
			t.Errorf("%s: no error", what)
		}
		if _, err := second.Drop(ctx, it.ID); err != nil {
			t.Errorf("%s: a drop right after: %v", what, err)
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
