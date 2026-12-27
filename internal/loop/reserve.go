package loop

import (
	"context"
	"crypto/rand"
	"errors"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/buffer"
)

// An item goes home once. A send first writes to the home and then records it in the buffer,
// so two sessions that send the same item at the same moment would both write it. Therefore a
// send reserves the item first, in the buffer that both of them use, whichever home it is for.

// reserveFor is how long a send may take. The slowest home there is, GitHub, stops after 30
// seconds of questions and 30 of making the issue. It is also how long an item stays blocked
// after a send that was killed.
const reserveFor = 2 * time.Minute

// handoffFor is how long an item is a session's own that is to put it into its home itself,
// with a tool that this program cannot use. The session records it with Placed; one that
// never comes back blocks the item no longer than this.
const handoffFor = 15 * time.Minute

// ownHold is the holder of an item that was handed to the calling session. Whatever that
// session does with the item goes by it, so that it is never in its own way.
func (l *Loop) ownHold() string { return "session " + l.Who.Session }

// releaseFor is how long a send that stopped may take to free its item, also when the command
// was told to stop. The reservation runs out by itself if that is not enough.
const releaseFor = 2 * time.Second

// newKey is a random text that nobody else has: the key of a note, or the holder of one send.
// The session would not do as a holder, because a session can run two sends at a time.
func newKey() string { return rand.Text() }

// reserve keeps an item for one send and returns it as it is now, with who holds it and what
// frees it again. Freeing an item that was sorted does nothing.
func (l *Loop) reserve(ctx context.Context, id int64) (it buffer.Item, holder string, release func(), err error) {
	holder = newKey()
	it, err = l.Buffer.Reserve(ctx, id, holder, reserveFor)
	var held *buffer.ReservedError
	if errors.As(err, &held) {
		// It may have been handed to this very session, which sends it once more.
		if l.Buffer.Release(ctx, id, l.ownHold()) == nil {
			it, err = l.Buffer.Reserve(ctx, id, holder, reserveFor)
		}
	}
	if err != nil {
		return buffer.Item{}, "", nil, err
	}
	return it, holder, func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), releaseFor)
		defer cancel()
		l.Buffer.Release(ctx, id, holder)
	}, nil
}

// changedSince turns the buffer's word that somebody else was faster into the error a caller
// reads: the item was sorted in between, or somebody is sending it right now.
func (l *Loop) changedSince(err error) error {
	var before *buffer.SortedError
	if errors.As(err, &before) {
		return api.Errorf(api.CodeConflict, "%s left the buffer in the meantime: %s", before.Item.Ref, l.left(before.Item)).
			Hint("%s lists what is still in the buffer", brand.Cmd("sort"))
	}
	var held *buffer.ReservedError
	if errors.As(err, &held) {
		return api.Errorf(api.CodeUnavailable, "%s is being sent by another command or session, and nothing was changed", held.Item.Ref).
			Hint("try again later; if the other one was stopped, the item is free after %s", held.Until.Format("15:04:05 MST"))
	}
	return err
}
