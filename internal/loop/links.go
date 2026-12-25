package loop

import (
	"strings"

	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/home"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

// An item goes home, and later a change settles it. Each names the other in one line, so that
// what happened is found from either end without the session that did it. The loop only says
// which line; whether there is a change, and where, it does not know.

// link is how a change names an item that has gone home, where the repository wants that.
func (l *Loop) link(it buffer.Item) *home.Link {
	if l.Rules.Changes == rules.ChangesOff || it.Outcome != buffer.Sent && it.Outcome != buffer.Placed ||
		strings.HasSuffix(it.Pointer, detailsPart) {
		return nil
	}
	if link, ok := home.LinkTo(home.Pointer(it.Pointer), it.Outcome == buffer.Sent); ok {
		return &link
	}
	if k, ok := l.Rules.Kind(it.Kind); ok && k.NeedsDoneWhen() {
		if _, ok := l.repositoryFile(it.Pointer); ok {
			// Work in a file: the change that settles it is where the entry ends.
			return &home.Link{}
		}
	}
	return nil
}
