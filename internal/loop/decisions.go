package loop

import (
	"context"

	"github.com/ostrenkiy/bycatch/internal/home"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

// Decisions says where the decisions of the project are kept, in words, or "" where a session has
// nothing to read there: no place is chosen, or the place is on this machine and holds none yet.
//
// A tool that only the agent reads is named without a look into it, because nothing goes over the
// network from here. A person chose it for decisions, so it is likely to have some.
func (l *Loop) Decisions(ctx context.Context) string {
	k, ok := l.Rules.Kind("decision")
	if !ok {
		return ""
	}
	place, _ := l.kept(ctx, k)
	return place
}

// Tasks says where the open tasks of the project are kept, as Decisions does, and how many there are,
// or 0 for a tool that only the agent reads.
func (l *Loop) Tasks(ctx context.Context) (place string, count int) {
	for _, k := range l.Rules.Kinds {
		if k.NeedsDoneWhen() {
			return l.kept(ctx, k)
		}
	}
	return "", 0
}

// kept is the place of a kind and how many entries it holds, or "" where there is nothing to read.
func (l *Loop) kept(ctx context.Context, k rules.Kind) (string, int) {
	switch {
	case k.Home == rules.HomeAgent:
		return flat(rules.Shown(k.Place)), 0
	case k.Adapter() == nil || l.Homes == nil:
		return "", 0
	}
	h, err := l.Homes(k)
	if err != nil {
		return "", 0
	}
	r, ok := h.(home.Reader)
	if !ok {
		return "", 0
	}
	entries, err := r.Entries(ctx)
	if err != nil || len(entries) == 0 {
		return "", 0
	}
	return flat(k.Spot()), len(entries)
}
