package loop

import (
	"context"
	"errors"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/buffer"
)

// The night shift works on small leftovers while nobody watches. The person's own agent does it, in
// a run that they put on a schedule: Bycatch starts none and touches no code. It hands out what a
// person let the night shift have, one item at a time and no more than the rules allow for a night,
// and keeps what came of it for the morning.
//
// A yes is for one try. An item that was taken is not taken again before a person says so once
// more, also when its run died: what fails at night would otherwise fail every night.

// nightSpan is how far back one night goes. What was taken in it counts for its limits.
const nightSpan = 12 * time.Hour

// maxNightNote is the length of what a run says about an item.
const maxNightNote = 300

// nightEnds is when a run that took an item then has to be over.
func (l *Loop) nightEnds(it buffer.Item) time.Time { return it.Night.At.Add(l.Rules.NightTime) }

// NightWorks reports whether a run is working on the item. After the time of a night it is not: it
// was stopped, or forgot to say what came of it.
func (l *Loop) NightWorks(it buffer.Item) bool {
	return it.Night.State == buffer.NightTaken && l.Now.Before(l.nightEnds(it))
}

func (l *Loop) shift(it buffer.Item) string {
	switch {
	case it.Night.State == buffer.NightTaken && !l.NightWorks(it):
		return buffer.NightFailed
	case it.Night.State == buffer.NightLet && l.Rules.NightItems == 0:
		return ""
	}
	return it.Night.State
}

// byNight reports whether an item is the night shift's for now, or waits with its draft for a
// person, so that no session has to be asked about it.
func (l *Loop) byNight(it buffer.Item) bool {
	s := l.shift(it)
	return s != "" && s != buffer.NightFailed
}

// Let passes on that a person lets the night shift have an item. A session says who they are, as
// with an answer. Their yes ends another waiting for one: the item is done now, and not filed.
func (l *Loop) Let(ctx context.Context, id int64, by, doneWhen string) (Result, error) {
	by, badBy := oneLine("owner", by, MaxOwner)
	if badBy != nil {
		return Result{}, badBy
	}
	doneWhen, badDone := text("done-when", doneWhen, MaxDoneWhen)
	if badDone != nil {
		return Result{}, badDone
	}
	it, err := l.get(ctx, id)
	if err != nil {
		return Result{}, err
	}
	switch {
	case !it.Open():
		return Result{}, api.Errorf(api.CodeConflict, "%s left the buffer before: %s", it.Ref, left(it))
	case it.Waits && !it.Prepared:
		return Result{}, api.Errorf(api.CodeRefused, "%s waits for an answer, and the night shift has none", it.Ref).
			Hint("pass the answer on first: %s", brand.Cmd("sort", it.Ref, "--answer", `"..."`, "--owner", "NAME"))
	case l.NightWorks(it):
		return Result{}, api.Errorf(api.CodeConflict, "a night shift is working on %s", it.Ref).
			Hint("wait until it is over, at %s at the latest", l.nightEnds(it).Format("15:04 MST"))
	case doneWhen == "" && it.DoneWhen == "":
		return Result{}, api.Errorf(api.CodeUsage, "%s does not say when it is done, and at night nobody is there to ask", it.Ref).
			Hint("ask the person and don't make one up; then --done-when \"the test runs 50 times\"")
	}
	if err := readable(it); err != nil {
		return Result{}, err
	}
	if by == "" {
		if !l.person() {
			return Result{}, api.Errorf(api.CodeRefused, "only a person lets the night shift have %s", it.Ref).
				Hint("ask them, and pass their yes on: %s", brand.Cmd("night", it.Ref, "--owner", "NAME"))
		}
		by = l.Who.Actor
	}
	no := false
	ch := buffer.Change{Night: &buffer.Night{State: buffer.NightLet, By: by, At: l.Now}, Holder: l.ownHold()}
	if doneWhen != "" {
		ch.DoneWhen = &doneWhen
	}
	if it.Waits {
		ch.Waits, ch.Prepared = &no, &no
	}
	return l.nightChange(ctx, id, ch)
}

// Unlet takes an item back from the night shift: a yes that was given, or what is left of a try.
func (l *Loop) Unlet(ctx context.Context, id int64) (Result, error) {
	it, err := l.get(ctx, id)
	if err != nil {
		return Result{}, err
	}
	switch {
	case !it.Open():
		return Result{}, api.Errorf(api.CodeConflict, "%s left the buffer before: %s", it.Ref, left(it))
	case it.Night.State == "":
		return Result{Item: it, Already: true}, nil
	case l.NightWorks(it):
		return Result{}, api.Errorf(api.CodeConflict, "a night shift is working on %s", it.Ref).
			Hint("stop that run in the agent app; what it did so far is on a branch of its own")
	}
	return l.nightChange(ctx, id, buffer.Change{Night: &buffer.Night{}, Holder: l.ownHold()})
}

func (l *Loop) nightChange(ctx context.Context, id int64, ch buffer.Change) (Result, error) {
	it, err := l.Buffer.Update(ctx, id, ch)
	var e *api.Error
	if errors.As(err, &e) && e.Code == api.CodeUsage && strings.Contains(e.Message, "unknown field") {
		return Result{}, api.Errorf(api.CodeUnavailable, "the server of this inbox is older than the night shift, and nothing was changed").
			Hint("update the server first; then try again")
	}
	if err != nil {
		return Result{}, changedSince(err)
	}
	return Result{Item: it}, nil
}

// NightTurn is what a run is to do next: work on Item, or stop, and why.
type NightTurn struct {
	Item  *buffer.Item `json:"item,omitempty"`
	No    int          `json:"no,omitempty"` // which one of this night it is
	Most  int          `json:"most,omitempty"`
	Until time.Time    `json:"until,omitzero"` // when the night is over

	Stop  string `json:"stop,omitempty"`
	Began bool   `json:"began,omitempty"` // this night has taken something before
}

// NightNext takes the next item for a run. Two runs never get the same one, because an item is
// reserved before it is taken; and one that finds another at work stops.
func (l *Loop) NightNext(ctx context.Context) (NightTurn, error) {
	most := l.Rules.NightItems
	if most <= 0 {
		return NightTurn{Stop: "the night shift is switched off in this project; the schedule in the app can go"}, nil
	}
	items, err := l.Buffer.List(ctx)
	if err != nil {
		return NightTurn{}, err
	}
	var let []buffer.Item
	var began time.Time
	taken := 0
	for _, it := range items {
		switch {
		case it.Night.State == buffer.NightLet:
			if !it.Waits && it.DoneWhen != "" && !it.Locked() {
				let = append(let, it)
			}
			continue
		case it.Night.State == "" || l.Now.Sub(it.Night.At) >= nightSpan:
			continue
		case l.NightWorks(it):
			return NightTurn{Began: true, Stop: it.Ref + " is being worked on, and it goes one at a time. If that is you, say first what came of it"}, nil
		}
		taken++
		if began.IsZero() || it.Night.At.Before(began) {
			began = it.Night.At
		}
	}
	stop := NightTurn{Began: taken > 0}
	until := l.Now.Add(l.Rules.NightTime)
	if taken > 0 {
		until = began.Add(l.Rules.NightTime)
	}
	switch {
	case taken >= most:
		stop.Stop = "this night had " + count(taken) + ", and that is the limit"
		return stop, nil
	case !l.Now.Before(until):
		stop.Stop = "the time of this night is over"
		return stop, nil
	}
	sort.SliceStable(let, func(i, j int) bool { return let[i].Night.At.Before(let[j].Night.At) })
	for _, it := range let {
		now, ok, err := l.nightTake(ctx, it.ID)
		if err != nil {
			return NightTurn{}, err
		}
		if ok {
			return NightTurn{Item: &now, No: taken + 1, Most: most, Until: until, Began: true}, nil
		}
	}
	stop.Stop = "nobody let the night shift have anything"
	if taken > 0 {
		stop.Stop += " more"
	}
	return stop, nil
}

// nightTake takes one item, unless somebody was faster or it is no longer the night shift's.
func (l *Loop) nightTake(ctx context.Context, id int64) (it buffer.Item, ok bool, err error) {
	it, holder, release, err := l.reserve(ctx, id)
	var before *buffer.SortedError
	var held *buffer.ReservedError
	if errors.As(err, &before) || errors.As(err, &held) || errors.Is(err, buffer.ErrNotFound) {
		return it, false, nil
	}
	if err != nil {
		return it, false, err
	}
	defer release()
	if it.Night.State != buffer.NightLet || it.Waits || it.DoneWhen == "" {
		return it, false, nil
	}
	res, err := l.nightChange(ctx, id, buffer.Change{Holder: holder, Night: &buffer.Night{State: buffer.NightTaken, By: it.Night.By, At: l.Now}})
	return res.Item, err == nil, err
}

// NightSaid records what came of an item that a run took: a draft, where it is and what it says of
// it, or none and why.
func (l *Loop) NightSaid(ctx context.Context, id int64, state, note, says string) (Result, error) {
	note, bad := oneLine("what came of it", note, maxNightNote)
	if bad != nil {
		return Result{}, bad.Hint("one sentence is enough: a person reads it in the morning")
	}
	if note == "" {
		return Result{}, api.Errorf(api.CodeUsage, "say where the draft is, or why there is none")
	}
	if state == buffer.NightDraft && strings.ContainsAny(note, " \t") {
		return Result{}, api.Errorf(api.CodeUsage, "%s is no place where a draft can be", quote(note)).
			Hint("give the address of the draft, or the name of its branch")
	}
	says, bad = oneLine("what is said of the draft", says, maxNightNote)
	if bad != nil {
		return Result{}, bad.Hint("one sentence is enough: what it does, and how it was checked")
	}
	note = strings.TrimSpace(note + " " + says)
	it, err := l.get(ctx, id)
	if err != nil {
		return Result{}, err
	}
	said := it.Night
	said.State, said.Note = state, note
	switch {
	case !it.Open():
		return Result{}, api.Errorf(api.CodeConflict, "%s left the buffer before: %s", it.Ref, left(it))
	case it.Night == said:
		return Result{Item: it, Already: true}, nil
	case it.Night.State == "" || it.Night.State == buffer.NightLet:
		return Result{}, api.Errorf(api.CodeConflict, "no night shift has taken %s", it.Ref).
			Hint("%s takes the next item and says which it is", brand.Cmd("night", "--next"))
	}
	return l.nightChange(ctx, id, buffer.Change{Night: &said, Holder: l.ownHold()})
}

// NightDraft is where the draft of an item is, and what the run said of it. A place has no space.
func NightDraft(it buffer.Item) (place, says string) {
	place, says, _ = strings.Cut(it.Night.Note, " ")
	return place, says
}

// Nights is how all items of the night shift stand, each group oldest first.
type Nights struct {
	Drafts []buffer.Item `json:"drafts"` // wait for a review
	Failed []buffer.Item `json:"failed"` // no draft, with the reason, or with none where the run stopped
	Works  []buffer.Item `json:"works"`  // a run is on it now
	Let    []buffer.Item `json:"let"`    // for the next night
}

// Morning reports whether there is something to tell a person.
func (n Nights) Morning() bool { return len(n.Drafts)+len(n.Failed) > 0 }

// Nights sorts out what the night shift has among some items.
func (l *Loop) Nights(items []buffer.Item) Nights {
	n := Nights{Drafts: []buffer.Item{}, Failed: []buffer.Item{}, Works: []buffer.Item{}, Let: []buffer.Item{}}
	for _, it := range items {
		switch {
		case !it.Open() || it.Night.State == "":
		case it.Night.State == buffer.NightLet:
			n.Let = append(n.Let, it)
		case it.Night.State == buffer.NightDraft:
			n.Drafts = append(n.Drafts, it)
		case l.NightWorks(it):
			n.Works = append(n.Works, it)
		default:
			n.Failed = append(n.Failed, it)
		}
	}
	return n
}

// NightBranch is the branch that a run works on.
func NightBranch(it buffer.Item) string { return "night/b-" + strconv.FormatInt(it.ID, 10) }
