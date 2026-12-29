package cli

import (
	"context"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/loop"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// An agent may close what waits for a person's yes, if it is solved, and the person has to hear of
// it. Told so by the command, four of six sessions ended with how many notes they had closed and no names. So the
// end of the turn compares its last message with what was closed, and names what is missing: the
// person sees that line too.

// The marks in closed.log that are no item: closedOver ends what was to be told, closedAgain
// says that the session was sent back for it once.
const (
	closedOver  = 0
	closedAgain = -1
)

// closedNames is how many notes the line names.
const closedNames = 12

// loopClosed is the list of the items that sessions on this machine closed as solved. It has the
// form of asked.log, with the item in place of a size. No text is kept.
func loopClosed(cfg *project.Config) loop.Asked {
	return loop.Asked{File: filepath.Join(project.StoreDir(cfg.DataDir, cfg.Project), "closed.log")}
}

// closedNoted notes that this session closed an item that waited for a person's yes.
func closedNoted(c *Context, id int64) {
	if cfg, err := c.Config(); err == nil && cfg.DataDir != "" && cfg.Meta.Session != "" {
		loopClosed(cfg).Add(cfg.Meta.Session, id, c.Now())
	}
}

// closedMarks is what the session has closed and is not known to have told, and whether it was sent
// back for that already.
func closedMarks(cfg *project.Config, session string) (ids []int64, again bool) {
	if cfg.DataDir == "" {
		return nil, false
	}
	for _, n := range loopClosed(cfg).All(session) {
		switch n {
		case closedOver:
			ids, again = nil, false
		case closedAgain:
			again = true
		default:
			ids = append(ids, n)
		}
	}
	return ids, again
}

// closedUntold returns what the session closed and its last message does not name. It is asked for
// twice at most, and each time only if that can be noted: otherwise no turn would come to an end.
func closedUntold(ctx context.Context, c *Context, cfg *project.Config, l *loop.Loop, session string, in hookInput) []buffer.Item {
	ids, again := closedMarks(cfg, session)
	if len(ids) == 0 {
		return nil
	}
	if unseenReply(c, in) {
		loopClosed(cfg).Add(session, closedOver, c.Now())
		return nil
	}
	closed, err := l.SolvedSince(ctx, c.Now().Add(-loop.KeepFor))
	if err != nil {
		return nil // the marks stay for the next end of a turn
	}
	var untold []buffer.Item
	for _, it := range closed {
		named := func(text string) bool { return len(notSaid([]loop.Entry{{Item: it}}, text)) == 0 }
		if slices.Contains(ids, it.ID) && !named(in.LastMessage) && !toldThroughTool(in.Transcript, toldRecordSize(in)-cleanupTail, named) {
			untold = append(untold, it)
		}
	}
	mark := int64(closedAgain)
	if len(untold) == 0 || again {
		mark = closedOver
	}
	if !loopClosed(cfg).Add(session, mark, c.Now()) {
		return nil
	}
	return untold
}

// closedLine is what the hook says of them.
func closedLine(items []buffer.Item) string {
	var names []string
	for _, it := range readFirst(items, closedNames) {
		names = append(names, title(cut(oneLine(it.Title), lineTitle))+" ("+cut(readPlain(loop.Proof(it)), lineTitle)+")")
	}
	text := brand.Title + ": closed as solved without the person's yes, and not named in the reply: " + strings.Join(names, ", ")
	if more := len(items) - len(names); more > 0 {
		text += ", and " + plural(more, "other", "others")
	}
	return text + ". Your last message has to hold the whole answer to what they asked, and then name each of them by its title."
}
