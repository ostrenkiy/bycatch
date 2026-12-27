package loop

import (
	"context"
	"errors"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/home"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

// Some people want to be asked before anything is filed. A session then prepares the item: it
// says all that a send needs, and the item waits in the buffer for a yes. The person says yes or
// no to one or to many, and what got a yes goes home as it was prepared.
//
// As with a question, a session may pass a person's word on and not give it: an agent names who
// said it. The yes is to the item as it stands. Whoever changes the kind, the owner, the
// done-when or the place afterwards has prepared something else, and asks again.

// person reports whether the caller is a person at a terminal, whose command is their word.
func (l *Loop) person() bool { return l.Who.Kind == api.KindPerson }

// asksFirst reports whether a person has to say yes before this send. ch is what the send
// changes about the item.
func (l *Loop) asksFirst(it buffer.Item, k rules.Kind, ch buffer.Change, a SendArgs) bool {
	if a.Ask {
		return true
	}
	if l.person() {
		return false
	}
	if it.Approved != "" {
		differs := func(now *string, was string) bool { return now != nil && *now != was }
		return differs(ch.Kind, it.Kind) || differs(ch.Owner, it.Owner) || differs(ch.DoneWhen, it.DoneWhen) ||
			differs(ch.To, it.To) || a.PartOf != "" && a.PartOf != it.PartOf
	}
	return it.Proposed() || k.AskFirst
}

// keepWord keeps the marks of a person's word right in a change to an item. One that they were
// asked about, or said yes to, goes on waiting for them when it is changed, also while something
// is still missing: otherwise the change would be the way around them.
func (l *Loop) keepWord(it buffer.Item, waits, ask bool, ch *buffer.Change) {
	yes, no, none := true, false, ""
	again := ask && (it.Proposed() || it.Approved != "")
	switch {
	case again:
		ch.Waits, ch.Prepared = &yes, &yes
	case it.Prepared:
		ch.Prepared = &no
	}
	if it.Approved != "" && (again || waits) {
		ch.Approved = &none
	}
}

// rekind is keepWord for a kind that is set alone.
func (l *Loop) rekind(it buffer.Item, k rules.Kind, ch *buffer.Change) error {
	if err := l.guardWord(it, k); err != nil {
		return err
	}
	no, none := false, ""
	if it.Prepared {
		ch.Prepared = &no
	}
	if it.Approved != "" && k.Name != it.Kind {
		ch.Approved = &none
	}
	return nil
}

// guardWord keeps an agent from giving another kind to an item that a person was asked about,
// without asking again. That holds for a question too: its own session could take that kind back
// for a while (ownSlip), and nothing would be left of the asking.
func (l *Loop) guardWord(it buffer.Item, k rules.Kind) error {
	switch {
	case l.person():
		return nil
	case it.Proposed():
		return refuseProposed(it)
	case it.Approved == "" || k.Name == it.Kind:
		return nil
	}
	return api.Errorf(api.CodeRefused, "%s said yes to %s as %s", it.Approved, it.Ref, home.WithArticle(it.Kind)).
		Hint("send it as that: %s", brand.Cmd("sort", it.Ref, "--send")).
		Hint("or prepare it as something else, and ask again: %s", brand.Cmd("sort", "--ask", it.Ref, "--kind", "KIND"))
}

// approvedDetail is the error of an agent that would make a detail of an item that a person said
// yes to as an entry of its own.
func (l *Loop) approvedDetail(it buffer.Item) error {
	if it.Approved == "" || l.person() {
		return nil
	}
	return api.Errorf(api.CodeRefused, "%s said yes to an entry of its own for %s", it.Approved, it.Ref).
		Hint("send it: %s", brand.Cmd("sort", it.Ref, "--send"))
}

// propose leaves a complete item in the buffer until a person has said yes or no.
func (l *Loop) propose(ctx context.Context, it buffer.Item, k rules.Kind, partOf, holder string) (Result, error) {
	if a := k.Adapter(); a != nil && a.Open != nil && a.Open(k.Set) != "" && it.To == "" {
		// The yes is to the place as well.
		return Result{}, api.Errorf(api.CodeUsage, "%s does not say where it goes, and a person is asked about that too", it.Ref).
			Hint("name the doc it belongs in: %s", brand.Cmd("sort", it.Ref, "--send", "--to", "FILE"))
	}
	yes := true
	ch := buffer.Change{Waits: &yes, Prepared: &yes, Holder: holder}
	if partOf != it.PartOf {
		ch.PartOf = &partOf
	}
	it, err := l.Buffer.Update(ctx, it.ID, ch)
	if err != nil {
		return Result{}, l.changedSince(err)
	}
	return Result{Item: it, Proposed: true}, nil
}

// refuseProposed is the error of an agent that would end the waiting for a yes by itself.
func refuseProposed(it buffer.Item) *api.Error {
	return api.Errorf(api.CodeRefused, "%s waits for a person's yes, and only their word takes it out of the buffer", it.Ref).
		Hint("ask the person; then pass their answer on with the name of who gave it: %s", brand.Cmd("sort", it.Ref, "--yes", "--by", "NAME")).
		Hint("--yes files it; --no drops it, also when they said yes to dropping it; --answer TEXT --owner NAME passes on any other answer").
		Hint("if it is solved already, close it with what shows that, and tell the person: %s", brand.Cmd("sort", "--done", it.Ref, "--proof", `"fixed in COMMIT"`)).
		Hint("to change what you ask about: %s", brand.Cmd("sort", "--ask", it.Ref, "--kind", "KIND"))
}

// refusePlaced is the error of an agent that made the entry before anybody was asked.
func refusePlaced(it buffer.Item, k rules.Kind) *api.Error {
	return api.Errorf(api.CodeRefused, "in this project a person says yes before %s goes anywhere, and nobody said it of %s", home.WithArticle(k.Name), it.Ref).
		Hint("prepare it and ask them: %s", brand.Cmd("sort", "--ask", it.Ref, "--owner", "NAME")).
		Hint("if the entry is there already, tell them so when you ask, and record it after their yes")
}

// said checks who a yes or a no is from: the caller, when that is a person, or whoever an agent
// names.
func (l *Loop) said(it buffer.Item, by string) (string, error) {
	by, bad := oneLine("name", by, MaxOwner)
	if bad != nil {
		return "", bad
	}
	if by == "" {
		if !l.person() {
			return "", refuseProposed(it)
		}
		by = l.Who.Actor
	}
	return by, nil
}

// proposed reads an item for a yes or a no. One that got its yes and did not get home counts.
func (l *Loop) proposed(ctx context.Context, id int64, word, instead string) (buffer.Item, error) {
	it, err := l.get(ctx, id)
	switch {
	case err != nil || !it.Open() || it.Proposed() || it.Approved != "":
		return it, err
	case it.Waits:
		return it, api.Errorf(api.CodeUsage, "%s waits for an answer, and %s is none", it.Ref, word).
			Hint("pass on what the person said: %s", brand.Cmd("sort", it.Ref, "--answer", `"..."`, "--owner", "NAME"))
	}
	return it, api.Errorf(api.CodeUsage, "%s does not wait for a yes: it is a leftover to sort", it.Ref).Hint("%s", brand.Cmd("sort", it.Ref, instead))
}

// Approve records a person's yes and sends the item as it was prepared. by is who said it. Where
// the send fails the yes stays with the item, and the next send needs no other.
func (l *Loop) Approve(ctx context.Context, id int64, by string) (Result, error) {
	it, err := l.proposed(ctx, id, "a yes", "--send")
	if err != nil {
		return Result{}, err
	}
	if !it.Open() {
		return l.gone(it, buffer.Sent)
	}
	if err := readable(it); err != nil {
		return Result{}, err
	}
	if by, err = l.said(it, by); err != nil {
		return Result{}, err
	}
	k, ok := l.Rules.Kind(it.Kind)
	if !ok {
		return Result{}, l.Rules.NotAKind(it.Kind)
	}
	if it.Proposed() {
		// Nobody changes it between this look at it and the yes.
		var holder string
		var release func()
		if it, holder, release, err = l.reserve(ctx, id); err != nil {
			return Result{}, l.changedSince(err)
		}
		defer release()
		if !it.Proposed() || it.Kind != k.Name {
			return Result{}, api.Errorf(api.CodeConflict, "%s was changed in the meantime, and the yes was to what it was before", it.Ref).
				Hint("look at it again: %s", brand.Cmd("sort", it.Ref))
		}
		// The rules may have changed since it was prepared. Then it is not what they were asked.
		if k.Home == rules.HomeUndecided {
			return l.stays(it, k), nil
		}
		if parts := home.Missing(l.item(it, k, l.Now)); len(parts) > 0 {
			return Result{}, missing(it, parts, "--ask")
		}
		no := false
		it, err = l.Buffer.Update(ctx, id, buffer.Change{Waits: &no, Prepared: &no, Approved: &by, Unask: true, Holder: holder})
		if err != nil {
			return Result{}, l.changedSince(err)
		}
		release()
	}
	if k.Home == rules.HomeAgent && l.person() {
		// An agent has the tools for it. The next one finds the yes in its brief.
		return Result{Item: it, Later: true}, nil
	}
	return l.Send(ctx, id, SendArgs{})
}

// Refuse records a person's no: the item is dropped, and can be brought back for a while.
func (l *Loop) Refuse(ctx context.Context, id int64, by string) (Result, error) {
	it, err := l.proposed(ctx, id, "a no", "--drop")
	if err != nil {
		return Result{}, err
	}
	if !it.Open() {
		return l.gone(it, buffer.Dropped)
	}
	if by, err = l.said(it, by); err != nil {
		return Result{}, err
	}
	if it.Approved != "" {
		// The no is the last word. Brought back, the item waits for a yes again.
		yes, none := true, ""
		if _, err := l.Buffer.Update(ctx, id, buffer.Change{Waits: &yes, Prepared: &yes, Approved: &none, Holder: l.ownHold()}); err != nil {
			return Result{}, l.changedSince(err)
		}
	}
	sorted, err := l.Buffer.Sort(ctx, id, buffer.Sorting{Outcome: buffer.Dropped, Pointer: by + " said no", At: l.Now, Keep: l.keepUntil(), Holder: l.ownHold()})
	var before *buffer.SortedError
	if errors.As(err, &before) {
		return l.gone(before.Item, buffer.Dropped)
	}
	if err != nil {
		return Result{}, l.changedSince(err)
	}
	return Result{Item: sorted}, nil
}

// Proposals returns the ids of the items in view that wait for a yes, for a person who says one
// word to all of them. The word is not for what sleeps: they were not shown it.
func (l *Loop) Proposals(ctx context.Context, keep ...string) ([]int64, error) {
	s, err := l.State(ctx)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for _, e := range l.InView(s, keep...).Proposed {
		ids = append(ids, e.ID)
	}
	return ids, nil
}
