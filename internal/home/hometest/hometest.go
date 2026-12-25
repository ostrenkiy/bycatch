// Package hometest is the test suite of the home contract (see package home) and a home
// for tests to send to. Every adapter passes Run; a new adapter is done when it does.
package hometest

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/home"
)

// Subject is a home under test, with the ways the suite needs to look into it.
type Subject struct {
	// New makes a home that works, in a place of its own that holds nothing yet.
	New func(t *testing.T) home.Home

	// Item returns a whole item of a kind this home takes. The suite sends changed copies.
	Item func() home.Item

	// Read returns what the home holds at a pointer it returned: that one item, as text.
	Read func(t *testing.T, h home.Home, p home.Pointer) string

	// Entries counts the items the home holds.
	Entries func(t *testing.T, h home.Home) int

	// Lose makes a home of the kind home.Later lose the item at a pointer, the way its
	// items get lost before they are safe. Nil for a home of another kind.
	Lose func(t *testing.T, h home.Home, p home.Pointer)

	// Together says that the home claims to take two items at the same moment
	// (home.Adapter.Together). The claim is tried.
	Together bool

	// Unreachable makes a home of the same kind that cannot be reached. Nil for a home
	// that is always in reach.
	Unreachable func(t *testing.T) home.Home
}

// Day is the date the suite's items carry.
var Day = time.Date(2026, 12, 22, 15, 4, 5, 0, time.UTC)

// Run holds a home to the contract.
func Run(t *testing.T, s Subject) {
	t.Helper()
	ctx := context.Background()

	// refused sends an item that the home has to refuse, and checks that it did so
	// without taking anything.
	refused := func(t *testing.T, h home.Home, it home.Item, parts ...string) *home.Error {
		t.Helper()
		before := s.Entries(t, h)
		p, err := h.Send(ctx, it)
		if err == nil {
			t.Fatalf("an item without %v was sent to %q; want a refusal", parts, p)
		}
		e := home.AsError(err)
		if !home.IsRefused(err) {
			t.Errorf("an item without %v: the error is %s, want a refusal: %v", parts, e.Cause, err)
		}
		if p != "" {
			t.Errorf("a refused send returned the pointer %q", p)
		}
		for _, part := range parts {
			if !slices.Contains(e.Missing, part) {
				t.Errorf("an item without %s: the error lists %v as missing", part, e.Missing)
			}
			if !strings.Contains(e.Message, part) {
				t.Errorf("an item without %s: the message does not name it: %q", part, e.Message)
			}
		}
		if len(e.Missing) != len(parts) {
			t.Errorf("an item without %v: the error lists %v as missing", parts, e.Missing)
		}
		if after := s.Entries(t, h); after != before {
			t.Errorf("a refused send left the home with %d items where it had %d", after, before)
		}
		oneLine(t, e)
		return e
	}

	t.Run("a whole item goes home", func(t *testing.T) {
		h := s.New(t)
		it := s.Item()
		if missing := home.Missing(it); len(missing) > 0 {
			t.Fatalf("the suite's own item lacks %v", missing)
		}
		p, err := h.Send(ctx, it)
		if err != nil {
			t.Fatalf("a whole item was not taken: %v", err)
		}
		if strings.TrimSpace(string(p)) == "" || strings.ContainsAny(string(p), "\r\n") || strings.TrimSpace(string(p)) != string(p) {
			t.Fatalf("the pointer is %q, want one line that says where the item went", p)
		}
		if n := s.Entries(t, h); n != 1 {
			t.Errorf("after one send the home holds %d items", n)
		}
		held := s.Read(t, h, p)
		for what, text := range map[string]string{"title": it.Title, "owner": it.Owner, "date": it.Day()} {
			if !strings.Contains(held, text) {
				t.Errorf("what the home holds lacks the %s %q:\n%s", what, text, held)
			}
		}
		for _, line := range strings.Split(it.Why, "\n") {
			if line = strings.TrimSpace(line); line != "" && !strings.Contains(held, line) {
				t.Errorf("what the home holds lacks the line %q of the reason:\n%s", line, held)
			}
		}
		if it.Noticed != "" && strings.Count(held, it.Noticed) != 1 {
			t.Errorf("what the home holds does not say once where it was noticed, %q:\n%s", it.Noticed, held)
		}
		if it.DoneWhen != "" && !strings.Contains(held, it.DoneWhen) {
			t.Errorf("what the home holds lacks the done-when %q:\n%s", it.DoneWhen, held)
		}
	})

	t.Run("an item that lacks a part of its shape is refused, and the error names the part", func(t *testing.T) {
		h := s.New(t)
		for part, strip := range map[string]func(*home.Item){
			home.PartKind:     func(it *home.Item) { it.Kind = "" },
			home.PartTitle:    func(it *home.Item) { it.Title = "" },
			home.PartOwner:    func(it *home.Item) { it.Owner = "" },
			home.PartReason:   func(it *home.Item) { it.Why = "" },
			home.PartDate:     func(it *home.Item) { it.Date = time.Time{} },
			home.PartDoneWhen: func(it *home.Item) { it.NeedsDoneWhen, it.DoneWhen = true, "" },
		} {
			it := s.Item()
			strip(&it)
			refused(t, h, it, part)
		}
	})

	t.Run("blank space is not an owner", func(t *testing.T) {
		it := s.Item()
		it.Owner = " \t "
		refused(t, s.New(t), it, home.PartOwner)
	})

	t.Run("every missing part is named in one error", func(t *testing.T) {
		it := s.Item()
		it.Owner, it.Why, it.Date = "", "", time.Time{}
		refused(t, s.New(t), it, home.PartOwner, home.PartReason, home.PartDate)
	})

	t.Run("two items go to two places", func(t *testing.T) {
		h := s.New(t)
		one, two := s.Item(), s.Item()
		one.Title, two.Title = "Keep the v1 importer until March", "Pin the clock in the auth tests"
		p1, err := h.Send(ctx, one)
		if err != nil {
			t.Fatal(err)
		}
		p2, err := h.Send(ctx, two)
		if err != nil {
			t.Fatal(err)
		}
		if p1 == p2 {
			t.Fatalf("two items got the same pointer %q", p1)
		}
		if n := s.Entries(t, h); n != 2 {
			t.Errorf("after two sends the home holds %d items", n)
		}
		// The first pointer still leads to the first item after the second was sent.
		if held := s.Read(t, h, p1); !strings.Contains(held, one.Title) || strings.Contains(held, two.Title) {
			t.Errorf("the first pointer leads to:\n%s\nwant the item %q alone", held, one.Title)
		}
		if held := s.Read(t, h, p2); !strings.Contains(held, two.Title) || strings.Contains(held, one.Title) {
			t.Errorf("the second pointer leads to:\n%s\nwant the item %q alone", held, two.Title)
		}
	})

	t.Run("text arrives as it was written", func(t *testing.T) {
		h := s.New(t)
		it := s.Item()
		it.Title = `Größe "max" of the *cache* is 2 < 3 & [fixed] — ok`
		it.Why = "p95 went over budget after the deploy.\nThe cache is cold then: 40% misses."
		p, err := h.Send(ctx, it)
		if err != nil {
			t.Fatal(err)
		}
		held := s.Read(t, h, p)
		for _, text := range []string{it.Title, "p95 went over budget after the deploy.", "The cache is cold then: 40% misses."} {
			if !strings.Contains(held, text) {
				t.Errorf("what the home holds lacks %q:\n%s", text, held)
			}
		}
	})

	t.Run("a send that was called off takes nothing", func(t *testing.T) {
		h := s.New(t)
		gone, cancel := context.WithCancel(ctx)
		cancel()
		p, err := h.Send(gone, s.Item())
		if err == nil {
			t.Fatalf("a send under a context that has ended returned %q; want an error", p)
		}
		if !home.IsUnreachable(err) {
			t.Errorf("the error is %s, want unreachable: the item is not at fault: %v", home.AsError(err).Cause, err)
		}
		if n := s.Entries(t, h); n != 0 {
			t.Errorf("a send that was called off left %d items in the home", n)
		}
		oneLine(t, home.AsError(err))
	})

	t.Run("two sends at the same moment both arrive whole", func(t *testing.T) {
		if !s.Together {
			t.Skip("this home does not claim it")
		}
		h := s.New(t)
		titles := []string{"Keep the v1 importer until March", "Pin the clock in the auth tests"}
		var at [2]home.Pointer
		var failed [2]error
		var done sync.WaitGroup
		start := make(chan struct{})
		for i, title := range titles {
			it := s.Item()
			it.Title = title
			done.Add(1)
			go func() {
				defer done.Done()
				<-start
				at[i], failed[i] = h.Send(ctx, it)
			}()
		}
		close(start)
		done.Wait()
		if failed[0] != nil || failed[1] != nil {
			t.Fatalf("two sends at once: %v, %v", failed[0], failed[1])
		}
		if n := s.Entries(t, h); n != 2 || at[0] == at[1] {
			t.Errorf("the home holds %d items, at %q and %q", n, at[0], at[1])
		}
		for i := range titles {
			held := s.Read(t, h, at[i])
			for _, text := range []string{titles[i], s.Item().Owner, strings.Split(s.Item().Why, "\n")[0]} {
				if !strings.Contains(held, text) {
					t.Errorf("the item at %s lacks %q:\n%s", at[i], text, held)
				}
			}
			if strings.Contains(held, titles[1-i]) {
				t.Errorf("the item at %s holds the other one too:\n%s", at[i], held)
			}
		}
	})

	t.Run("a home says when an item is safe, and what became of one that is not yet", func(t *testing.T) {
		safety(t, s)
	})

	t.Run("a home that cannot be reached says so, and does not blame the item", func(t *testing.T) {
		if s.Unreachable == nil {
			t.Skip("this home is always in reach")
		}
		h := s.Unreachable(t)
		p, err := h.Send(ctx, s.Item())
		if err == nil {
			t.Fatalf("a home that cannot be reached returned %q; want an error", p)
		}
		e := home.AsError(err)
		if !home.IsUnreachable(err) || home.IsRefused(err) || len(e.Missing) != 0 {
			t.Errorf("the error is %s with %v missing, want unreachable and nothing missing: %v", e.Cause, e.Missing, err)
		}
		if p != "" {
			t.Errorf("a failed send returned the pointer %q", p)
		}
		oneLine(t, e)

		// What is wrong with the item is said before the home is tried: an item that
		// lacks a part is refused by a home that cannot be reached as well.
		it := s.Item()
		it.Owner = ""
		if _, err := h.Send(ctx, it); !home.IsRefused(err) {
			t.Errorf("an item without an owner, sent to a home that cannot be reached: %v; want the refusal", err)
		}
	})
}

// safety holds a home to what it says of itself: whoever sends keeps a copy of the item, or
// gives it back to the person, by these answers alone.
func safety(t *testing.T, s Subject) {
	ctx := context.Background()
	h := s.New(t)
	it := s.Item()
	p, err := h.Send(ctx, it)
	if err != nil {
		t.Fatal(err)
	}
	c, checks := h.(home.Checker)
	switch h.Safety() {
	case home.OnArrival, home.Unknown:
		if s.Lose != nil {
			t.Error("the subject knows how an item gets lost, and the home does not say that one can")
		}
		return
	case home.Later:
		if !checks {
			t.Fatal("an item is safe only later, and the home cannot say what became of it: it has to be a home.Checker, or answer home.Unknown")
		}
		if s.Lose == nil {
			t.Fatal("an item is safe only later: the subject has to say how one gets lost")
		}
	default:
		t.Fatalf("safety %d is none of the answers", h.Safety())
	}

	trace, next := c.Trace(it, p)
	if trace == "" || strings.ContainsAny(trace, "\r\n") {
		t.Errorf("the trace is %q, want one line", trace)
	}
	if next == "" || strings.ContainsAny(next, "\r\n") {
		t.Errorf("what makes the item safe is %q, want one line", next)
	}
	two := s.Item()
	two.Title = "Pin the clock in the auth tests"
	p2, err := h.Send(ctx, two)
	if err != nil {
		t.Fatal(err)
	}
	trace2, _ := c.Trace(two, p2)

	there := func(s home.Standing) bool { return s == home.Stands || s == home.Safe }
	got := c.Look(ctx, []string{trace, "", "no trace of this home", `{"other":"home"}`, trace2})
	if len(got) != 5 {
		t.Fatalf("%d answers to 5 traces", len(got))
	}
	if !there(got[0]) || !there(got[4]) {
		t.Errorf("two items that were just sent: %v and %v", got[0], got[4])
	}
	for _, other := range got[1:4] {
		if other != home.CannotTell {
			t.Errorf("a trace that is none of this home's: %v, want CannotTell: the item is not to be called lost", other)
		}
	}
	if got := c.Look(ctx, nil); len(got) != 0 {
		t.Errorf("%d answers to no trace", len(got))
	}

	s.Lose(t, h, p)
	got = c.Look(ctx, []string{trace, trace2})
	if len(got) != 2 || (got[0] != home.Lost && got[0] != home.NotFound) {
		t.Errorf("an item that got lost: %v, want Lost or NotFound", got)
	}
}

// oneLine checks the form of an error: a message and hints that each fit one line.
func oneLine(t *testing.T, e *home.Error) {
	t.Helper()
	if strings.TrimSpace(e.Message) == "" || strings.ContainsAny(e.Message, "\r\n") {
		t.Errorf("the message of the error is %q, want one line", e.Message)
	}
	for _, hint := range e.Hints {
		if strings.TrimSpace(hint) == "" || strings.ContainsAny(hint, "\r\n") {
			t.Errorf("a hint of the error is %q, want one line", hint)
		}
	}
}

// Fake is a home that keeps what it is sent in memory: for the tests of whatever sends
// items home. It holds to the contract, which its own test checks with Run.
type Fake struct {
	// Fail, when set, is what every send returns once the item's shape was checked.
	Fail error

	// Unsure makes it a home that cannot tell what becomes of an item. Otherwise an item is
	// safe on arrival; Loose is the home where it is not.
	Unsure bool

	// Told is what Tell answers.
	Told []home.Told

	// Ready is what Desk answers beside it.
	Ready []home.Entry

	// Untested, when set, is what Test fails with. Tried are the titles of the test notes.
	Untested error
	Tried    []string

	mu   sync.Mutex
	sent []home.Item
}

// Tell implements home.Teller.
func (f *Fake) Tell(context.Context) ([]home.Told, []string, error) { return f.Told, nil, f.Fail }

// Desk implements home.Desk.
func (f *Fake) Desk(context.Context) ([]home.Told, []home.Entry, []string, error) {
	return f.Told, f.Ready, nil, f.Fail
}

// Safety implements home.Home.
func (f *Fake) Safety() home.Safety {
	if f.Unsure {
		return home.Unknown
	}
	return home.OnArrival
}

// Loose is a Fake whose items are safe only later. A test says what became of them.
type Loose struct {
	Fake

	// Now is what became of the items, by pointer; one that is not in it stands.
	Now map[home.Pointer]home.Standing
}

// Safety implements home.Home.
func (l *Loose) Safety() home.Safety { return home.Later }

// Trace implements home.Checker.
func (l *Loose) Trace(_ home.Item, p home.Pointer) (trace, next string) {
	return string(p), "make " + string(p) + " safe"
}

// Look implements home.Checker.
func (l *Loose) Look(_ context.Context, traces []string) []home.Standing {
	out := make([]home.Standing, len(traces))
	for i, trace := range traces {
		if _, ok := l.At(home.Pointer(trace)); !ok {
			continue
		}
		out[i] = home.Stands
		if s, ok := l.Now[home.Pointer(trace)]; ok {
			out[i] = s
		}
	}
	return out
}

// Send implements home.Home.
func (f *Fake) Send(ctx context.Context, it home.Item) (home.Pointer, error) {
	if err := home.Check(it); err != nil {
		return "", err
	}
	if err := home.Reachable(ctx); err != nil {
		return "", err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Fail != nil {
		return "", f.Fail
	}
	f.sent = append(f.sent, it)
	return home.Pointer(fmt.Sprintf("fake://items/%d", len(f.sent))), nil
}

// Sent returns the items the home holds, in the order they arrived.
func (f *Fake) Sent() []home.Item {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.sent)
}

// At returns the item a pointer of this home leads to.
func (f *Fake) At(p home.Pointer) (home.Item, bool) {
	var n int
	if _, err := fmt.Sscanf(string(p), "fake://items/%d", &n); err != nil {
		return home.Item{}, false
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if n < 1 || n > len(f.sent) {
		return home.Item{}, false
	}
	return f.sent[n-1], true
}

// Text is an item as one text, for a Subject's Read.
func Text(it home.Item) string {
	return strings.Join([]string{it.Kind, it.Title, it.Why, it.Owner, it.Day(), it.DoneWhen, it.To}, "\n")
}

// Test implements home.Tester. With Untested set the test fails with it.
func (f *Fake) Test(_ context.Context, title string) (home.Tested, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Tried = append(f.Tried, title)
	return home.Tested{Site: "a home for tests", At: "test/1"}, f.Untested
}
