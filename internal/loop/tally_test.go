package loop

import (
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"
)

func TestTally(t *testing.T) {
	day := time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)
	c := Tally{File: filepath.Join(t.TempDir(), "p", "groom.log")}
	if got := c.Read(); got != (Tallied{}) {
		t.Errorf("nothing noted: %+v", got)
	}
	var all sync.WaitGroup
	for range 50 {
		all.Go(func() { c.Home(day) })
	}
	all.Wait()
	c.Offered(day)
	if got := c.Read(); got.Items != 50 || !got.Since.IsZero() || !got.Offered.Equal(day) {
		t.Errorf("50 sessions at once: %+v", got)
	}
	for _, anew := range []func(time.Time){c.Groomed, c.Later} {
		anew(day)
		if got := c.Read(); got.Items != 0 || !got.Since.Equal(day) || !got.Offered.IsZero() {
			t.Errorf("started anew: %+v", got)
		}
		c.Home(day)
		if got := c.Read(); got.Items != 1 {
			t.Errorf("one more: %+v", got)
		}
	}
	Tally{}.Home(day) // no place on this machine: nothing happens
}

// The offer to clean up what sleeps comes on two days and then rests: it is not to become a nag.
func TestTheOfferForSleepingNotesRests(t *testing.T) {
	w := newWorld(t)
	w.rules.OfferAfter = 20
	c := Tally{File: filepath.Join(t.TempDir(), "groom.log")}
	due := func(day, asleep int) bool {
		w.now = testNow.Add(time.Duration(day) * 24 * time.Hour)
		l := w.agent()
		l.Homes = nil
		d := l.GroomDue(ctx, c.Read(), asleep)
		if d != nil && d.Asleep != asleep {
			t.Errorf("day %d: %+v", day, d)
		}
		return d != nil
	}
	if due(0, 19) {
		t.Error("19 notes are not worth an offer")
	}
	var days []int
	for day := range 40 {
		if due(day, 280) {
			days = append(days, day)
			c.AsleepOffered(w.now)
		}
	}
	if want := []int{0, 1, 14, 15, 28, 29}; !slices.Equal(days, want) {
		t.Errorf("offered on the days %v, want %v", days, want)
	}
	c.Later(w.now) // on day 39
	if due(52, 280) || !due(53, 280) {
		t.Error("a person's later holds for 14 days")
	}
	c.Groomed(w.now) // on day 53
	if due(66, 280) || !due(67, 280) {
		t.Error("a clean-up holds for 14 days")
	}
	w.rules.OfferAfter = 0
	if due(100, 280) {
		t.Error("offer_after = 0 offers nothing")
	}
}
