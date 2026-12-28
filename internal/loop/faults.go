package loop

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/buffer"
)

// A fault that hits somebody is the one thing a person is reminded of. It waits for their yes like
// anything else, and unlike anything else it does harm while it waits
// (docs/decisions/2026-12-28-a-fault-comes-back-until-the-person-answers.md).
//
// When they were reminded stands with the inbox, among the records of closed sessions, as with the
// offer to clean up (asleep.go): a session in the cloud is a new machine each time.
const (
	faultRecord = "the faults" // a session id has no space in it
	faultLater  = "later"      // begins the record of a person's "later"
	faultTold   = "told"       // begins the record of a reminder; the session and the items follow
)

// The days between the note and the reminders. An agent puts a fault to the person when it notes it. The
// first reminder comes on another day, and faultRest later at the earliest, because work can go on
// past midnight.
const (
	faultRest      = 6 * time.Hour
	faultFirst     = 1
	faultSecond    = 3
	faultWeekly    = 7
	faultLaterDays = 30
	faultDay       = 24 * time.Hour
)

// IsFault reports whether an item waits for a person's word and says that it hits somebody.
func IsFault(it buffer.Item) bool {
	return it.Open() && it.Waits && Advice(it.Why) == AdviceFault
}

// Remind returns the faults that the session of this loop is to remind the person of, those that wait
// longest first, and records it. One session a day does it, of all that share the inbox. Where that
// cannot be recorded nobody is reminded: a line in every chat is worse.
func (l *Loop) Remind(ctx context.Context, waiting []Entry) []Entry {
	due := slices.DeleteFunc(slices.Clone(waiting), func(e Entry) bool { return !IsFault(e.Item) })
	if len(due) == 0 {
		return nil
	}
	ends, err := l.Buffer.Ends(ctx)
	if err != nil || len(l.toldToday(ends)) > 0 {
		return nil
	}
	due = slices.DeleteFunc(due, func(e Entry) bool { return !l.faultDue(e.Item, ends) })
	if len(due) == 0 {
		return nil
	}
	slices.SortStableFunc(due, func(a, b Entry) int { return cmp.Or(a.NotedAt.Compare(b.NotedAt), cmp.Compare(a.ID, b.ID)) })
	own := faultTold + " " + strings.Join(strings.Fields(l.Who.Session), "")
	for _, e := range due {
		own += " " + e.Ref
	}
	if l.faultRecord(ctx, own) != nil {
		return nil
	}
	// Of sessions that start at the same moment the one that wrote first reminds.
	if ends, err = l.Buffer.Ends(ctx); err != nil {
		return nil
	}
	if told := l.toldToday(ends); len(told) == 0 || told[0] != own {
		return nil
	}
	return due
}

// Later records a person's "later": the item goes on waiting, and nobody reminds them of it for a while.
func (l *Loop) Later(ctx context.Context, id int64) (Result, error) {
	it, err := l.get(ctx, id)
	if err != nil {
		return Result{}, err
	}
	if !it.Open() || !it.Waits {
		return Result{}, api.Errorf(api.CodeConflict, "%s does not wait for a person, so nobody is reminded of it", it.Ref)
	}
	if err := l.faultRecord(ctx, faultLater+" "+it.Ref); err != nil {
		return Result{}, err
	}
	return Result{Item: it, Quiet: l.Day(l.Now.Add(faultLaterDays * faultDay))}, nil
}

// PutOff reports for which items the person's "later" still holds. Where that cannot be read, it holds
// for none.
func (l *Loop) PutOff(ctx context.Context) func(buffer.Item) bool {
	ends, err := l.Buffer.Ends(ctx)
	return func(it buffer.Item) bool {
		return err == nil && slices.ContainsFunc(ends, func(e buffer.End) bool {
			words := strings.Fields(e.Reason)
			return e.Session == faultRecord && len(words) > 1 && words[0] == faultLater && slices.Contains(words[1:], it.Ref) &&
				!e.At.Before(it.NotedAt) && l.daysSince(e.At) < faultLaterDays
		})
	}
}

func (l *Loop) faultRecord(ctx context.Context, what string) error {
	_, err := l.Buffer.EndSession(ctx, buffer.End{Session: faultRecord, Actor: l.Who.Actor, Reason: what, At: l.Now})
	return err
}

// toldToday returns what the reminders of today say, the first first.
func (l *Loop) toldToday(ends []buffer.End) []string {
	var out []string
	for _, e := range ends {
		if e.Session == faultRecord && strings.HasPrefix(e.Reason, faultTold+" ") && l.Day(e.At) == l.Day(l.Now) {
			out = append(out, e.Reason)
		}
	}
	return out
}

// faultDue reports whether the person is to hear of a fault again today.
func (l *Loop) faultDue(it buffer.Item, ends []buffer.End) bool {
	since, wait := it.NotedAt, faultFirst
	if l.Now.Sub(since) < faultRest {
		return false
	}
	for _, e := range ends {
		words := strings.Fields(e.Reason)
		if e.Session != faultRecord || e.At.Before(it.NotedAt) || !slices.Contains(words, it.Ref) {
			continue
		}
		switch {
		case words[0] == faultLater:
			wait = faultLaterDays // and from then on every week
		case wait == faultFirst:
			wait = faultSecond
		default:
			wait = faultWeekly
		}
		since = e.At
	}
	return l.daysSince(since) >= wait
}

// daysSince counts calendar days where the caller is.
func (l *Loop) daysSince(at time.Time) int {
	return int(l.Today().Sub(midnight(l.there(at))) / faultDay)
}
