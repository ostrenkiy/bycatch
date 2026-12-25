package home_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/home"
	"github.com/ostrenkiy/bycatch/internal/home/hometest"
)

func whole() home.Item {
	return home.Item{
		Kind:  "decision",
		Title: "Keep the v1 importer until March",
		Why:   "Two customers still send v1 files.",
		Owner: "ana",
		Date:  hometest.Day,
	}
}

// One made-up home for each answer about when an item is safe.
func TestFakesOfEverySafetyHoldToTheContract(t *testing.T) {
	subject := hometest.Subject{
		Together: true,
		Item: func() home.Item {
			return home.Item{Kind: "decision", Title: "Keep v1", Why: "Two customers.", Owner: "ana", Date: hometest.Day}
		},
		Read: func(t *testing.T, h home.Home, p home.Pointer) string {
			it, _ := h.(interface {
				At(home.Pointer) (home.Item, bool)
			}).At(p)
			return hometest.Text(it)
		},
		Entries: func(t *testing.T, h home.Home) int { return len(h.(interface{ Sent() []home.Item }).Sent()) },
	}
	t.Run("unknown", func(t *testing.T) {
		s := subject
		s.New = func(t *testing.T) home.Home { return &hometest.Fake{Unsure: true} }
		hometest.Run(t, s)
	})
	t.Run("later", func(t *testing.T) {
		s := subject
		s.New = func(t *testing.T) home.Home { return &hometest.Loose{Now: map[home.Pointer]home.Standing{}} }
		s.Lose = func(t *testing.T, h home.Home, p home.Pointer) { h.(*hometest.Loose).Now[p] = home.Lost }
		hometest.Run(t, s)
	})
}

// The suite itself, run against the home the other packages' tests send to: a contract
// that nothing could pass would prove nothing about the adapters.
func TestFakeHoldsToTheContract(t *testing.T) {
	hometest.Run(t, hometest.Subject{
		Together: true,
		New:      func(t *testing.T) home.Home { return &hometest.Fake{} },
		Item:     whole,
		Read: func(t *testing.T, h home.Home, p home.Pointer) string {
			it, ok := h.(*hometest.Fake).At(p)
			if !ok {
				t.Fatalf("the pointer %q leads nowhere", p)
			}
			return hometest.Text(it)
		},
		Entries: func(t *testing.T, h home.Home) int { return len(h.(*hometest.Fake).Sent()) },
		Unreachable: func(t *testing.T) home.Home {
			return &hometest.Fake{Fail: home.Unreached("the tracker did not answer")}
		},
	})
}

func TestCheckNamesEveryMissingPart(t *testing.T) {
	if err := home.Check(whole()); err != nil {
		t.Fatalf("a whole item was refused: %v", err)
	}

	// Work says when it is done; anything else may leave that out.
	it := whole()
	it.NeedsDoneWhen = true
	e := home.AsError(home.Check(it))
	if e == nil || e.Cause != home.Refused || len(e.Missing) != 1 || e.Missing[0] != home.PartDoneWhen {
		t.Fatalf("work without a done-when: %+v", e)
	}
	it.DoneWhen = "50 runs pass"
	if err := home.Check(it); err != nil {
		t.Fatalf("work with a done-when was refused: %v", err)
	}

	e = home.AsError(home.Check(home.Item{NeedsDoneWhen: true}))
	want := []string{home.PartKind, home.PartTitle, home.PartOwner, home.PartReason, home.PartDate, home.PartDoneWhen}
	if e == nil || len(e.Missing) != len(want) {
		t.Fatalf("an empty item: %+v", e)
	}
	for i, part := range want {
		if e.Missing[i] != part {
			t.Errorf("missing[%d] = %q, want %q", i, e.Missing[i], part)
		}
	}
	if got, want := e.Message, "the item has no kind, title, owner, reason, date and done-when, and nothing is sent home without it"; got != want {
		t.Errorf("message %q\nwant    %q", got, want)
	}
}

func TestErrorsSayWhichOfTheTwo(t *testing.T) {
	refusal := home.Refuse("a fact needs the doc it goes to").Hint("name the doc with --to")
	if !home.IsRefused(refusal) || home.IsUnreachable(refusal) || len(refusal.Hints) != 1 {
		t.Errorf("Refuse: %+v", refusal)
	}
	gone := home.Unreached("the tracker did not answer")
	if !home.IsUnreachable(gone) || home.IsRefused(gone) {
		t.Errorf("Unreached: %+v", gone)
	}
	// An error nobody classified does not blame the item.
	if err := errors.New("connection reset"); !home.IsUnreachable(err) || home.AsError(err).Message != "connection reset" {
		t.Errorf("a plain error: %+v", home.AsError(err))
	}
	if home.AsError(nil) != nil || home.IsRefused(nil) || home.IsUnreachable(nil) {
		t.Error("no error is neither a refusal nor a home out of reach")
	}
	if home.Refused.String() != "refused" || home.Unreachable.String() != "unreachable" {
		t.Errorf("causes print as %q and %q", home.Refused, home.Unreachable)
	}
}

func TestReachable(t *testing.T) {
	if err := home.Reachable(context.Background()); err != nil {
		t.Errorf("a live context: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := home.Reachable(ctx); !home.IsUnreachable(err) {
		t.Errorf("a canceled context: %v", err)
	}
	late, stop := context.WithDeadline(context.Background(), time.Unix(0, 0))
	defer stop()
	if err := home.Reachable(late); !home.IsUnreachable(err) {
		t.Errorf("a context past its deadline: %v", err)
	}
}

func TestDayIsTheUTCDay(t *testing.T) {
	it := whole()
	it.Date = time.Date(2026, 12, 22, 23, 30, 0, 0, time.FixedZone("west", -5*3600))
	if got := it.Day(); got != "2026-12-23" {
		t.Errorf("Day() = %q, want the day in UTC", got)
	}
}
