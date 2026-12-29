package loop

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/ostrenkiy/bycatch/internal/buffer"
)

// The offer to clean up is made once and then rests for cleanUpRest, whatever it is about and whether
// the person said anything or not. A clean-up and a person's "later" start the rest too. An offer in
// chat after chat is a nag (docs/decisions/2026-12-27-a-clean-up-is-offered-once.md). After the rest a list is
// offered again only when enough has come in since; notes that sleep are, for nothing else speaks for them.
//
// When that was is kept with the inbox and not only on the machine: a session in the cloud is a new
// machine each time, and people who share an inbox are not to hear it from every computer. The
// inbox has no place of its own for it, and a new one would be a new format for every server. So
// it stands among the records of closed sessions, under a name that no session has.
const (
	cleanUpRest = 30 * 24 * time.Hour

	cleanUpRecord = "the clean-up" // a session id has no space in it
)

// What such a record says. The one of an offer goes on with the session that made it. A version from
// before takes that for a clean-up and keeps quiet too.
const (
	cleanUpOffered = "offered"
	CleanUpLater   = "later"
	CleanUpDone    = "done"
)

// CleanUp records that a clean-up was put off or done. On an inbox that does not exist it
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

// cleanUps returns what the inbox says of the clean-up, the oldest first.
func (l *Loop) cleanUps(ctx context.Context) ([]buffer.End, error) {
	ends, err := l.Buffer.Ends(ctx)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(slices.Clone(ends), func(e buffer.End) bool { return e.Session != cleanUpRecord }), nil
}

// rests reports whether the offer still rests after what this record says.
func (l *Loop) rests(e buffer.End) bool { return l.Now.Sub(e.At) < cleanUpRest }

// resting returns those of cleanUps since the rest began.
func (l *Loop) resting(ctx context.Context) ([]buffer.End, error) {
	ends, err := l.cleanUps(ctx)
	return slices.DeleteFunc(ends, func(e buffer.End) bool { return !l.rests(e) }), err
}

// Offer takes the offer for the session of this loop, and reports whether it is the one to make it.
// Of sessions that start at the same moment each writes first and reads then, so only the one that
// wrote first makes it. An inbox that nobody has put a note into keeps no record. Then the tally
// of this machine has to do, and where shared is asked for, as on a machine of the cloud, there is
// no offer. Where the records cannot be read there is none either: one in each session is worse.
func (l *Loop) Offer(ctx context.Context, t Tally, shared bool) bool {
	own := strings.TrimSpace(cleanUpOffered + " " + l.Who.Session)
	if l.CleanUp(ctx, own) != nil {
		return false
	}
	ends, err := l.resting(ctx)
	switch {
	case err != nil, len(ends) == 0 && shared, len(ends) > 0 && ends[0].Reason != own:
		return false
	}
	t.Offered(l.Now, l.Who.Session)
	return t.File == "" || t.Read().By == strings.TrimSpace(l.Who.Session)
}
