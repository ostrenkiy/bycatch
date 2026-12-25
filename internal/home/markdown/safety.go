package markdown

import (
	"context"

	"github.com/ostrenkiy/bycatch/internal/home"
	"github.com/ostrenkiy/bycatch/internal/home/watch"
)

// Safety implements home.Home: an entry is in a file of one working tree until it is
// committed.
func (h *Home) Safety() home.Safety { return home.Later }

// Trace implements home.Checker. An entry is known by the text of its first line, the day
// and the title, wherever in the file it stands by then; one with a file of its own by the
// title.
func (h *Home) Trace(it home.Item, p home.Pointer) (trace, next string) {
	file, _, line := larger(string(p))
	mark := firstLine(it)
	if line == 0 {
		mark = titleLine(it) // a file of its own
	}
	return watch.Trace(h.Root, file, mark),
		"commit " + file + " with the work it belongs to: until then only this working tree has the entry"
}

// Look implements home.Checker.
func (h *Home) Look(_ context.Context, traces []string) []home.Standing {
	return watch.Look(h.Root, traces)
}
