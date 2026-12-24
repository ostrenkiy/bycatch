package markdown

import (
	"context"
	"strings"

	"github.com/ostrenkiy/tq/internal/home"
	"github.com/ostrenkiy/tq/internal/home/watch"
)

// Safety implements home.Home: an entry is in a file of one working tree until it is
// committed.
func (h *Home) Safety() home.Safety { return home.Later }

// Trace implements home.Checker. An entry is known by the text of its first line, the day
// and the title, wherever in the file it stands by then.
func (h *Home) Trace(it home.Item, p home.Pointer) (trace, next string) {
	file := string(p)
	if at := strings.LastIndexByte(file, ':'); at >= 0 {
		file = file[:at]
	}
	mark := firstLine(it)
	return watch.Trace(h.Root, file, mark),
		"commit " + file + " with the work it belongs to: until then only this working tree has the entry"
}

// Look implements home.Checker.
func (h *Home) Look(_ context.Context, traces []string) []home.Standing {
	return watch.Look(h.Root, traces)
}

// Files watches files of the repository at Root that something else than this home wrote. It
// implements home.Files.
type Files struct{ Root string }

// Trace implements home.Files.
func (f Files) Trace(file string) string { return watch.Trace(f.Root, file, "") }

// Look implements home.Files.
func (f Files) Look(_ context.Context, traces []string) []home.Standing {
	return watch.Look(f.Root, traces)
}
