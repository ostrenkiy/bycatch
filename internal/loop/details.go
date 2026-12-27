package loop

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/home"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

// A leftover has one of three weights. One that the person asked for or
// decided, or that hits somebody who uses the project, gets an entry of its own (Send). One that
// changes how a larger item is done is a detail: one line under that item, where it is found by
// whoever opens it and in no list. Anything else is dropped (Drop), and its text stays for a while. The caller says which
// it is; what the loop knows is whether the repository keeps details at all.
//
// A detail needs no kind, no owner and no done-when: those are the larger item's.

// MaxDetail is how long the line of a detail may be.
const MaxDetail = 500

// detailsPart is the end of the address of a detail in a tracker, whichever it is.
const detailsPart = "#details"

// detailsKept is the error in a repository that keeps no details, or nil.
func (l *Loop) detailsKept(ref string) error {
	switch l.Rules.Details {
	case rules.DetailsQuiet:
		return nil
	case rules.DetailsDrop:
		return api.Errorf(api.CodeConflict, "this repository keeps no details: %s says details = %q", brand.RulesFile(), rules.DetailsDrop).
			Hint("drop it: %s", brand.Cmd("sort", "--drop", ref)).
			Hint("or give it an entry of its own, if the person asked for it or somebody who uses the project is hit: %s", brand.Cmd("sort", ref, "--send"))
	}
	return api.Errorf(api.CodeConflict, "in this repository every leftover that is kept gets an entry of its own").
		Hint("send it home: %s", brand.Cmd("sort", ref, "--send")).
		Hint("details = %q under [weight] in %s makes room for details; that is a person's to say", rules.DetailsQuiet, brand.RulesFile())
}

// detail is an item as one line.
func (l *Loop) detail(it buffer.Item, date time.Time) (home.Detail, error) {
	if date.IsZero() {
		date = l.Now
	}
	why := withoutAdvice(it.Why)
	if it.Answer != "" {
		why += " Answer: " + it.Answer
	}
	d := home.MakeDetail(it.Title, why, date)
	if n := utf8.RuneCountInString(d.Text); n > MaxDetail {
		return d, api.Errorf(api.CodeUsage, "%s has %d characters with its reason, and a detail is one line of %d at most", it.Ref, n, MaxDetail).
			Hint("if all of it matters, give it an entry of its own: %s", brand.Cmd("sort", it.Ref, "--send")).
			Hint("if not, note it in short, and drop this one: %s", brand.Cmd("add", "TITLE", "--why", `"..."`))
	}
	return d, nil
}

// Under makes an item a detail of a larger one, which under names: a document of the
// repository, an entry in one, an issue, or in words whatever the agent reaches with its own
// tools. Where a home knows the place, the line is written; otherwise the item stays until the
// agent has written it.
func (l *Loop) Under(ctx context.Context, id int64, under string, date time.Time) (Result, error) {
	under, bad := oneLine("place", under, MaxPointer)
	if bad != nil {
		return Result{}, bad
	}
	if under == "" {
		return Result{}, api.Errorf(api.CodeUsage, "--under is empty: it names the larger item that this is a detail of").
			Hint("an address, the number of an issue, or a document: FILE, FILE#Heading or FILE:LINE")
	}
	it, err := l.get(ctx, id)
	if err != nil {
		return Result{}, err
	}
	if !it.Open() {
		return l.gone(it, buffer.Placed)
	}
	if err := readable(it); err != nil {
		return Result{}, err
	}
	if err := l.guard(it, guardLeaves); err != nil {
		return Result{}, err
	}
	if err := l.detailsKept(it.Ref); err != nil {
		return Result{}, err
	}
	if err := l.approvedDetail(it); err != nil {
		return Result{}, err
	}
	d, err := l.detail(it, date)
	if err != nil {
		return Result{}, err
	}
	it, holder, release, err := l.reserve(ctx, id)
	var before *buffer.SortedError
	if errors.As(err, &before) {
		return l.gone(before.Item, buffer.Placed)
	}
	if err != nil {
		return Result{}, l.changedSince(err)
	}
	defer release()
	// Somebody may have made it a question in between.
	if err := l.guard(it, guardLeaves); err != nil {
		return Result{}, err
	}

	h := l.quiet(under)
	if h == nil {
		// From here on the line is this session's to write, and no other's.
		release()
		if _, err := l.Buffer.Reserve(ctx, id, l.ownHold(), handoffFor); err != nil {
			return Result{}, l.changedSince(err)
		}
		return Result{Item: it, Detail: true, Handoff: &Handoff{
			Place: under, Line: d.Line(), Record: brand.Cmd("sort", it.Ref, "--placed", "ADDRESS", "--detail"),
		}}, nil
	}
	added, err := h.AddDetail(ctx, under, d)
	if err != nil {
		return Result{}, notAdded(it, under, home.AsError(err))
	}
	sorted, err := l.Buffer.Sort(ctx, id, buffer.Sorting{
		Outcome: buffer.Placed, Pointer: string(added.Pointer), At: l.Now, Keep: l.keepUntil(), Trace: added.Trace, Holder: holder,
	})
	if err != nil {
		return Result{}, api.Errorf(api.CodeInternal, "%s is in %s, and the buffer could not record that: %v", it.Ref, added.Pointer, err).
			Hint("record it: %s", brand.Cmd("sort", it.Ref, "--placed", inCommand(string(added.Pointer), "ADDRESS"), "--detail"))
	}
	return Result{Item: sorted, Next: added.Next, Detail: true, Under: added.Under}, nil
}

// quiet returns the home that knows the place, or nil. A home that every project has, such as
// the documents of the repository, can have details whichever homes were chosen. Any other home is asked only where the rules name it.
func (l *Loop) quiet(under string) home.Quiet {
	if l.Homes == nil {
		return nil
	}
	for _, k := range append(l.adapters(), rules.Always()...) {
		h, err := l.Homes(k)
		if err != nil {
			continue
		}
		if q, ok := h.(home.Quiet); ok && q.Holds(under) {
			return q
		}
	}
	return nil
}

// adapters returns a kind for each home that has an adapter, the first that names it.
func (l *Loop) adapters() []rules.Kind {
	var out []rules.Kind
	seen := map[string]bool{}
	for _, k := range l.Rules.Kinds {
		if k.Adapter() == nil {
			continue
		}
		if place := k.Home + "\x00" + k.Spot(); !seen[place] {
			seen[place] = true
			out = append(out, k)
		}
	}
	return out
}

// notAdded is the error of a detail that its home did not take. The item stays as it was.
func notAdded(it buffer.Item, under string, e *home.Error) error {
	code := api.CodeConflict
	if e.Cause == home.Unreachable {
		code = api.CodeUnavailable
	}
	out := api.Errorf(code, "the detail is not under %s: %s; %s stays in the buffer", under, flat(e.Message), it.Ref)
	for _, hint := range e.Hints {
		out.Hint("%s", flat(hint))
	}
	if len(e.Hints) == 0 {
		out.Hint("%s shows the item as it stands", brand.Cmd("sort", it.Ref))
	}
	return out
}

// PlacedDetail records where the agent itself wrote the line of a detail.
func (l *Loop) PlacedDetail(ctx context.Context, id int64, where string) (Result, error) {
	where, err := pointer(where)
	if err != nil {
		return Result{}, err
	}
	if strings.Contains(where, "://") && !strings.Contains(where, "#") {
		// The address is the larger item's. This tells it from an item that was put there whole.
		where += detailsPart
	}
	it, err := l.get(ctx, id)
	if err != nil {
		return Result{}, err
	}
	if !it.Open() {
		return l.gonePlaced(it, where)
	}
	if err := readable(it); err != nil {
		return Result{}, err
	}
	if err := l.guard(it, guardLeaves); err != nil {
		return Result{}, err
	}
	if err := l.detailsKept(it.Ref); err != nil {
		return Result{}, err
	}
	if err := l.approvedDetail(it); err != nil {
		return Result{}, err
	}
	if err := l.placedFile(it, where); err != nil {
		return Result{}, err
	}
	sorted, err := l.Buffer.Sort(ctx, id, buffer.Sorting{Outcome: buffer.Placed, Pointer: where, At: l.Now, Keep: l.keepUntil(), Trace: l.tracePlaced(where), Holder: l.ownHold()})
	if err != nil {
		return Result{}, l.changedSince(err)
	}
	return Result{Item: sorted, Detail: true}, nil
}

// Dropped returns the items that were dropped and can be brought back, with their text, the
// latest first.
func (l *Loop) Dropped(ctx context.Context) ([]buffer.Item, error) {
	copies, err := l.Buffer.Kept(ctx)
	if err != nil {
		return nil, err
	}
	out := []buffer.Item{}
	for i := len(copies) - 1; i >= 0; i-- {
		if k := copies[i]; k.Item.Outcome == buffer.Dropped && k.Back == "" && l.Now.Before(k.Until) {
			k.Item.KeptUntil = k.Until
			out = append(out, k.Item)
		}
	}
	return out, nil
}
