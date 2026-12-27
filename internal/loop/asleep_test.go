package loop

import (
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// The offer to clean up comes once and then rests, whatever a person says: it is not to become a nag.
// It rests for other computers too, which have no tally of it.
func TestACleanUpIsOfferedOnce(t *testing.T) {
	w := newWorld(t)
	w.rules.OfferAfter = 20
	w.note(w.agent(), "one") // there is an inbox
	at := func(d int) *Loop {
		w.now = testNow.Add(time.Duration(d) * day)
		l := w.agent()
		l.Homes = nil
		return l
	}
	full := []struct {
		name   string
		tally  Tallied
		asleep int
	}{{"notes that sleep", Tallied{}, 280}, {"a long list", Tallied{Items: 20}, 0}}
	due := func(d int) bool {
		t.Helper()
		first := at(d).GroomDue(ctx, full[0].tally, full[0].asleep) != nil
		if second := at(d).GroomDue(ctx, full[1].tally, full[1].asleep) != nil; second != first {
			t.Errorf("day %d: offered for %s is %v, for %s %v", d, full[0].name, first, full[1].name, second)
		}
		return first
	}
	if at(0).GroomDue(ctx, Tallied{Items: 19}, 19) != nil {
		t.Error("19 are not worth an offer")
	}
	var days []int
	for d := range 70 {
		if due(d) {
			days = append(days, d)
			if !at(d).Offer(ctx, Tally{}, true) {
				t.Errorf("day %d: nobody makes the offer", d)
			}
			if due(d) {
				t.Errorf("day %d: a second session offers it again", d)
			}
		}
	}
	if want := []int{0, 30, 60}; !slices.Equal(days, want) {
		t.Errorf("offered on the days %v, want %v", days, want)
	}
	for i, what := range []string{CleanUpLater, CleanUpDone} {
		said := 100 + 40*i
		if err := at(said).CleanUp(ctx, what); err != nil {
			t.Fatal(err)
		}
		if due(said+29) || !due(said+30) {
			t.Errorf("%q holds for 30 days", what)
		}
	}
	w.rules.OfferAfter = 0
	if due(300) {
		t.Error("offer_after = 0 offers nothing")
	}
	w.rules.OfferAfter = 20
	l := at(300)
	for _, own := range []Tallied{{Since: l.Now.Add(-day), Items: 20}, {Offered: l.Now.Add(-day), Items: 20}} {
		if l.GroomDue(ctx, own, 280) != nil {
			t.Errorf("what only this machine knows of holds too: %+v", own)
		}
	}
}

// Of many sessions that start at the same moment one makes the offer, on one computer or on several.
func TestOneOfManySessionsOffers(t *testing.T) {
	for _, c := range []struct {
		name         string
		inbox, cloud bool
		want         int32
	}{
		{"an inbox", true, false, 1},
		{"machines of the cloud", true, true, 1},
		{"no note yet, so only the tally of the machine", false, false, 1},
		{"no note yet, in the cloud", false, true, 0},
	} {
		w := newWorld(t)
		w.rules.OfferAfter = 20
		if c.inbox {
			w.note(w.agent(), "one")
		}
		shared := Tally{File: filepath.Join(t.TempDir(), "groom.log")}
		var all sync.WaitGroup
		var made atomic.Int32
		for i := range 20 {
			l := w.agent()
			l.Who.Session = "s-" + string(rune('a'+i))
			tally := shared
			if c.cloud {
				tally.File = filepath.Join(t.TempDir(), "groom.log")
			}
			all.Go(func() {
				if l.Offer(ctx, tally, c.cloud) {
					made.Add(1)
				}
			})
		}
		all.Wait()
		if got := made.Load(); got != c.want {
			t.Errorf("%s: %d sessions make the offer, want %d", c.name, got, c.want)
		}
	}
}
