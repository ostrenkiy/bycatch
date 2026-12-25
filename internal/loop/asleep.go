package loop

import (
	"context"
	"time"

	"github.com/ostrenkiy/bycatch/internal/buffer"
)

// Notes that sleep ask for nothing, so a full inbox looks tidy. The offer to clean it up is what
// brings it up again: on asleepDays days at most, and then not for asleepRest. A clean-up and a
// person's "later" start the rest too.
//
// When that was is kept with the inbox and not on the machine: a session in the cloud is a new
// machine each time, and people who share an inbox are not to hear it from every computer. The
// inbox has no place of its own for it, and a new one would be a new format for every server. So
// it stands among the records of closed sessions, under a name that no session has.
const (
	asleepDays = 2
	asleepRest = 14 * 24 * time.Hour

	cleanUpRecord = "bycatch clean-up" // a session id has no space in it
)

// What such a record says.
const (
	CleanUpOffered = "offered"
	CleanUpLater   = "later"
	CleanUpDone    = "done"
)

// CleanUp records that a clean-up was offered, put off or done. On an inbox that does not exist it
// records nothing.
func (l *Loop) CleanUp(ctx context.Context, what string) error {
	_, err := l.Buffer.EndSession(ctx, buffer.End{Session: cleanUpRecord, Actor: l.Who.Actor, Reason: what, At: l.Now})
	return err
}

// AsleepDue reports whether that many sleeping notes are worth a clean-up at all. The number is the
// one of the rules file for items that went home.
func (l *Loop) AsleepDue(asleep int) bool {
	return l.Rules.OfferAfter > 0 && asleep >= l.Rules.OfferAfter
}

// asleepDue reports whether the offer is to be made now. The records are only read where enough
// notes sleep. Where they cannot be read there is no offer: one in each session is worse than none.
func (l *Loop) asleepDue(ctx context.Context, t Tallied, asleep int) bool {
	if !l.AsleepDue(asleep) || l.Now.Sub(t.Since) < asleepRest {
		return false
	}
	ends, err := l.Buffer.Ends(ctx)
	if err != nil {
		return false
	}
	var rest, first, last time.Time // of the last clean-up or "later", and of the offers in the round that is on
	days := 0
	day := func(at time.Time) string { return at.UTC().Format(time.DateOnly) }
	for _, e := range ends {
		switch {
		case e.Session != cleanUpRecord:
		case e.Reason != CleanUpOffered:
			rest = e.At
		case e.At.Sub(first) >= asleepRest:
			first, last, days = e.At, e.At, 1
		case day(e.At) != day(last):
			last = e.At
			days++
		}
	}
	return l.Now.Sub(rest) >= asleepRest && day(last) != day(l.Now) &&
		(l.Now.Sub(first) >= asleepRest || days < asleepDays)
}
