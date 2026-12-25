package loop

import (
	"slices"
	"testing"
	"time"
)

// The offer to clean up what sleeps comes on two days and then rests: it is not to become a nag.
func TestTheOfferForSleepingNotesRests(t *testing.T) {
	w := newWorld(t)
	w.rules.OfferAfter = 20
	w.note(w.agent(), "one") // there is an inbox
	say := func(what string) {
		if err := w.agent().CleanUp(ctx, what); err != nil {
			t.Fatal(err)
		}
	}
	due := func(day, asleep int) bool {
		w.now = testNow.Add(time.Duration(day) * 24 * time.Hour)
		l := w.agent()
		l.Homes = nil
		d := l.GroomDue(ctx, Tallied{}, asleep)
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
			say(CleanUpOffered)
			if due(day, 280) {
				t.Errorf("day %d: a second session of the day offers it again", day)
			}
		}
	}
	if want := []int{0, 1, 14, 15, 28, 29}; !slices.Equal(days, want) {
		t.Errorf("offered on the days %v, want %v", days, want)
	}
	say(CleanUpLater) // on day 39
	if due(52, 280) || !due(53, 280) {
		t.Error("a person's later holds for 14 days")
	}
	say(CleanUpDone) // on day 53
	if due(66, 280) || !due(67, 280) {
		t.Error("a clean-up holds for 14 days")
	}
	w.rules.OfferAfter = 0
	if due(100, 280) {
		t.Error("offer_after = 0 offers nothing")
	}
	w.rules.OfferAfter = 20
	l := w.agent()
	l.Homes = nil
	if l.GroomDue(ctx, Tallied{Since: w.now.Add(-24 * time.Hour)}, 280) != nil {
		t.Error("a clean-up that only this machine knows of holds too")
	}
}
