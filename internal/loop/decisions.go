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
	switch {
	case !ok:
		return ""
	case k.Home == rules.HomeAgent:
		return flat(rules.Shown(k.Place))
	case k.Adapter() == nil || l.Homes == nil:
		return ""
	}
	h, err := l.Homes(k)
	if err != nil {
		return ""
	}
	r, ok := h.(home.Reader)
	if !ok {
		return ""
	}
	if entries, err := r.Entries(ctx); err != nil || len(entries) == 0 {
		return ""
	}
	return flat(k.Spot())
}
