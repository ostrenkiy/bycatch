package inbox

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/buffer/buffertest"
)

// pair is a session that asked, on one machine, and another machine on which people answer.
type pair struct {
	t           *testing.T
	line        *wire
	asks, other buffer.Buffer
	dir         string
}

func newPair(t *testing.T) *pair {
	hub, dir := newHub(t), t.TempDir()
	line := &wire{hub: hub}
	return &pair{t, line, Shared(line, dir), Shared(&wire{hub: hub}, t.TempDir()), dir}
}

// question notes an item that waits for a person, and ends the turn in which the session hears of it.
func (p *pair) question(title string) buffer.Item {
	p.t.Helper()
	n := note(title, "s1")
	n.Waits = true
	it, err := p.asks.Add(context.Background(), n)
	if err != nil {
		p.t.Fatal(err)
	}
	if got := p.turn(); len(got) != 1 || !got[0].Waits {
		p.t.Fatalf("the turn it was asked in: %+v", got)
	}
	return it
}

// turn ends a turn of the session, in a process of its own as a hook is.
func (p *pair) turn() []buffer.Item {
	p.t.Helper()
	p.line.calls = nil
	items, err := Shared(p.line, p.dir).Ask(context.Background(), "s1", 1, buffertest.Start)
	if err != nil {
		p.t.Fatal(err)
	}
	return items
}

// quiet ends turns until the server is asked nothing any more.
func (p *pair) quiet(within int) {
	p.t.Helper()
	for range within {
		if got := p.turn(); len(got) != 0 {
			p.t.Fatalf("asked about %+v", got)
		}
	}
	if p.turn(); len(p.line.calls) != 0 {
		p.t.Errorf("nothing waits, and the server is asked %v", p.line.calls)
	}
}

func answer(b buffer.Buffer, id int64, text string) error {
	no := false
	_, err := b.Update(context.Background(), id, buffer.Change{Answer: &text, Waits: &no, Unask: true})
	return err
}

// "The session that asked hears an answer given on the other computer at the end of its next turn,
// and a session with nothing waiting asks the server nothing."
func TestAnAnswerFromAnotherMachineReachesTheSessionThatAsked(t *testing.T) {
	p := newPair(t)
	first, second := p.question("Keep v1?"), p.question("Rename it?")
	if got := p.turn(); len(got) != 0 || len(p.line.calls) == 0 {
		t.Errorf("while both wait: %+v, calls %v", got, p.line.calls)
	}
	for _, it := range []buffer.Item{second, first} {
		if err := answer(p.other, it.ID, "yes"); err != nil {
			t.Fatal(err)
		}
		if got := p.turn(); len(got) != 1 || got[0].ID != it.ID || got[0].Answer != "yes" {
			t.Fatalf("after the answer to %s: %+v", it.Ref, got)
		}
	}
	p.quiet(0)
	if _, err := os.Stat(filepath.Join(p.dir, "waits", short("s1"))); !os.IsNotExist(err) {
		t.Errorf("something is left of it: %v", err)
	}
}

// What was dropped or sent home elsewhere is no news, and the looking ends.
func TestAnItemThatIsGoneIsNotLookedForForever(t *testing.T) {
	p := newPair(t)
	for _, title := range []string{"one", "two", "three"} {
		it := p.question(title)
		if _, err := p.other.Sort(context.Background(), it.ID, buffer.Sorting{Outcome: buffer.Dropped, At: buffertest.Start}); err != nil {
			t.Fatal(err)
		}
	}
	p.quiet(3)
}

// An item can begin to wait after its session was asked about it: when it is prepared for a yes.
func TestAnItemThatIsPreparedLaterIsFollowed(t *testing.T) {
	ctx := context.Background()
	p := newPair(t)
	it, err := p.asks.Add(ctx, note("one", "s1"))
	if err != nil {
		t.Fatal(err)
	}
	p.turn()
	p.quiet(0)
	yes, no, ana := true, false, "ana"
	if _, err := p.asks.Update(ctx, it.ID, buffer.Change{Waits: &yes, Prepared: &yes}); err != nil {
		t.Fatal(err)
	}
	if got := p.turn(); len(got) != 0 {
		t.Errorf("before the yes: %+v", got)
	}
	if _, err := p.other.Update(ctx, it.ID, buffer.Change{Waits: &no, Prepared: &no, Approved: &ana, Unask: true}); err != nil {
		t.Fatal(err)
	}
	if got := p.turn(); len(got) != 1 || got[0].Approved != "ana" {
		t.Errorf("after the yes: %+v", got)
	}
	p.quiet(0)
}

// Sorted on this machine, an item is not looked for again.
func TestWhatIsSortedHereIsForgottenAtOnce(t *testing.T) {
	p := newPair(t)
	it := p.question("one")
	if _, err := p.asks.Sort(context.Background(), it.ID, buffer.Sorting{Outcome: buffer.Dropped, At: buffertest.Start}); err != nil {
		t.Fatal(err)
	}
	p.quiet(0)
}

// A server that is away costs a session with an open question one try, and not one in each turn.
func TestAServerThatIsAwayIsLeftAloneForAWhile(t *testing.T) {
	p := newPair(t)
	it := p.question("one")
	if err := answer(p.other, it.ID, "yes"); err != nil {
		t.Fatal(err)
	}
	p.line.cut = true
	if _, err := Shared(p.line, p.dir).Ask(context.Background(), "s1", 1, buffertest.Start); err == nil {
		t.Error("no error from a server that is away")
	}
	if p.turn(); len(p.line.calls) != 0 {
		t.Errorf("tried again at once: %v", p.line.calls)
	}
	p.line.cut = false
	past := time.Now().Add(-2 * lookAgain)
	if err := os.Chtimes(filepath.Join(p.dir, "waits", short("s1"), lookedInVain), past, past); err != nil {
		t.Fatal(err)
	}
	if got := p.turn(); len(got) != 1 || got[0].Answer != "yes" {
		t.Errorf("when the server is back: %+v", got)
	}
	p.quiet(0)
}

func TestSessionsThatAreLongGoneAreNotRemembered(t *testing.T) {
	p := newPair(t)
	old := filepath.Join(p.dir, "waits", short("gone"))
	if err := os.MkdirAll(old, 0o700); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-2 * waitsFor)
	if err := os.Chtimes(old, past, past); err != nil {
		t.Fatal(err)
	}
	p.question("one")
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Errorf("it is still there: %v", err)
	}
}
