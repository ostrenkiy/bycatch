package loop

import (
	"context"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/home"
)

// What was noted must not get lost, and sorting an item takes its text out of the buffer. So
// where the sort may turn out wrong, a copy of the text is kept for a while: of an item that
// its home does not hold for certain yet, and of one that was done, dropped or put somewhere
// by hand. A copy ends in one of three ways. The home says that the item is safe, and it is
// erased. The item got lost, and it goes back into the buffer, for the next brief. Or its
// time is up.
//
// The loop goes by what a home answers (home.Safety, home.Standing) and never by which home
// it is. What an answer rests on, such as a commit, is the home's business.

// KeepFor is how long a copy is kept at most (the owner's choice of 2026-12-24). The buffer
// holds things for days and keeps no history.
const KeepFor = 14 * 24 * time.Hour

func (l *Loop) keepUntil() time.Time { return l.Now.Add(KeepFor) }

// keepSent says in a sorting what to keep of an item that a home has just taken, and returns
// what makes the item safe there, for the caller to read.
func (l *Loop) keepSent(s *buffer.Sorting, h home.Home, it home.Item, p home.Pointer) (next string) {
	safety := h.Safety()
	if safety == home.OnArrival {
		return ""
	}
	s.Keep = l.keepUntil()
	if c, ok := h.(home.Checker); ok && safety == home.Later {
		s.Trace, next = c.Trace(it, p)
	}
	return next
}

// tracePlaced is what is needed to look for a file of the repository that an agent put an
// item into. For any other place there is nothing to look for.
func (l *Loop) tracePlaced(where string) string {
	file, ok := l.repositoryFile(where)
	if !ok || l.Files == nil {
		return ""
	}
	return l.Files.Trace(file)
}

// settle goes through the copies and does what is due with each: every brief, every list of
// the buffer and every command about one item starts with it. id is the item a command is
// about, or 0 for all of them.
//
// It is done as well as it can be and reports nothing. What it leaves undone is done the next
// time, and the brief or the command that it stands in front of must not fail for it.
//
// It returns the copies that it read, without those of items that are safe.
func (l *Loop) settle(ctx context.Context, id int64) (left []buffer.Kept) {
	copies, err := l.Buffer.Kept(ctx)
	if err != nil {
		return nil
	}
	if id != 0 {
		var one []buffer.Kept
		for _, k := range copies {
			if k.Item.ID == id {
				one = append(one, k)
			}
		}
		copies = one
	}
	for i, standing := range l.look(ctx, copies) {
		if ctx.Err() != nil {
			return nil
		}
		if standing != home.Safe {
			left = append(left, copies[i])
		}
		if copies[i].Back != "" {
			l.settleBack(ctx, copies[i], standing)
		} else {
			l.settleKept(ctx, copies[i], standing)
		}
	}
	return left
}

// settleKept is settle for a copy of an item that is out of the buffer.
func (l *Loop) settleKept(ctx context.Context, k buffer.Kept, s home.Standing) {
	over := !l.Now.Before(k.Until)
	restore := func() {
		l.Buffer.Restore(ctx, k.ID, l.left(k.Item)+", and is not there any more")
	}
	switch s {
	case home.Safe:
		l.Buffer.Erase(ctx, k.ID)
		return
	case home.Lost:
		restore()
		return
	case home.NotFound:
		// It may be on its way, on a branch that is not merged yet for example. It gets as
		// long to turn up as an item may lie unsorted, and no longer than the copy is kept.
		switch {
		case over || (!k.Missed.IsZero() && l.Now.Sub(k.Missed) >= l.Rules.AgeLimit):
			restore()
		case k.Missed.IsZero():
			l.Buffer.Missed(ctx, k.ID, l.Now)
		}
		return
	case home.Stands:
		if !k.Missed.IsZero() && !over {
			l.Buffer.Missed(ctx, k.ID, time.Time{})
		}
	}
	// It stands, or nobody can tell. Not to know is no reason to bring it back.
	if over {
		l.Buffer.Erase(ctx, k.ID)
	}
}

// settleBack is settle for an item that came back because it was not to be found. Should it
// turn up after all, it leaves the buffer again, sorted as it was: sending it once more would
// put it into its home twice. One that waits for a person by now stays: nobody but them takes
// it out (guard).
func (l *Loop) settleBack(ctx context.Context, k buffer.Kept, s home.Standing) {
	if s != home.Safe && s != home.Stands {
		return
	}
	again := buffer.Sorting{Outcome: k.Item.Outcome, Pointer: k.Item.Pointer, At: k.Item.SortedAt, NotWaiting: true}
	if s == home.Stands && l.Now.Before(k.Until) {
		again.Keep, again.Trace = k.Until, k.Trace
	}
	l.Buffer.Sort(ctx, k.Item.ID, again)
}

// look asks where the items of the copies are now, one answer for each. Each home is asked
// once, about all of its items.
func (l *Loop) look(ctx context.Context, copies []buffer.Kept) []home.Standing {
	type asker interface {
		Look(ctx context.Context, traces []string) []home.Standing
	}
	out := make([]home.Standing, len(copies)) // CannotTell
	ask := func(a asker, which []int) {
		traces := make([]string, len(which))
		for n, i := range which {
			traces[n] = copies[i].Trace
		}
		if answers := a.Look(ctx, traces); len(answers) == len(which) {
			for n, i := range which {
				out[i] = answers[n]
			}
		}
	}

	var placed []int
	sent := map[string][]int{} // by kind, which names the home
	for i, k := range copies {
		switch {
		case k.Trace == "":
		case k.Item.Outcome == buffer.Placed:
			placed = append(placed, i)
		case k.Item.Outcome == buffer.Sent:
			sent[k.Item.Kind] = append(sent[k.Item.Kind], i)
		}
	}
	if len(placed) > 0 && l.Files != nil {
		ask(l.Files, placed)
	}
	for name, which := range sent {
		// The rules may have changed since the send: a kind that is gone, or goes to another
		// home now, leaves nobody to ask, or one who cannot read the trace.
		k, ok := l.Rules.Kind(name)
		if !ok || l.Homes == nil {
			continue
		}
		h, err := l.Homes(k)
		if err != nil {
			continue
		}
		if c, ok := h.(home.Checker); ok && h.Safety() == home.Later {
			ask(c, which)
		}
	}
	return out
}

// undoable reports whether Undo brings a sorted item back.
func undoable(it buffer.Item) bool { return !it.KeptUntil.IsZero() && it.Outcome != buffer.Sent }

// Show returns one item, in the buffer or sorted.
func (l *Loop) Show(ctx context.Context, id int64) (buffer.Item, error) { return l.get(ctx, id) }

// Link is how the item and the change that settles it name each other, for one that is shown.
func (l *Loop) Link(it buffer.Item) *home.Link { return l.link(it) }

// Undo puts an item back into the buffer that was done, dropped or placed, with the text it
// had. An item that was sent stays where it is: its home has it, and would keep it.
func (l *Loop) Undo(ctx context.Context, id int64) (Result, error) {
	it, err := l.get(ctx, id)
	if err != nil {
		return Result{}, err
	}
	switch {
	case it.Open():
		return Result{Item: it, Already: true}, nil
	case it.Outcome == buffer.Sent:
		return Result{}, api.Errorf(api.CodeConflict, "%s cannot be taken back: %s", it.Ref, l.left(it)).
			Hint("change or delete it there, and note what is left of it anew: %s", brand.Cmd("add", "TITLE", "--why", `"..."`))
	}
	copies, err := l.Buffer.Kept(ctx)
	if err != nil {
		return Result{}, err
	}
	for _, k := range copies {
		if k.Item.ID != id || k.Back != "" {
			continue
		}
		back, err := l.Buffer.Restore(ctx, k.ID, "")
		if err != nil {
			// Another command was faster, or the buffer failed.
			return Result{}, api.Errorf(api.CodeUnavailable, "%s could not be brought back: %v", it.Ref, err).
				Hint("try again: %s", brand.Cmd("sort", it.Ref, "--undo"))
		}
		res := Result{Item: back}
		if it.Outcome == buffer.Placed {
			res.Next = "what was put into " + it.Pointer + " is still there: take it out if it goes somewhere else now"
		}
		return res, nil
	}
	return Result{}, api.Errorf(api.CodeNotFound, "the text of %s is gone: %s, and a copy is kept for %d days", it.Ref, l.left(it), int(KeepFor.Hours()/24)).
		Hint("note it anew: %s", brand.Cmd("add", "TITLE", "--why", `"..."`))
}
