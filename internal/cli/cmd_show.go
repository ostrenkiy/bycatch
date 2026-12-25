package cli

import (
	"regexp"

	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/buffer"
)

func init() {
	register(&Command{
		Name:    "show",
		Summary: "one note, or several, in full",
		Help:    showHelp,
		Run:     runShow,
	})
}

const showHelp = `usage: {cmd} show B-n...

Shows leftovers in full, and which entries at their homes are worded like them:
the same as {cmd} sort B-n. It changes nothing.

examples:
  {cmd} show B-12
  {cmd} show B-12 B-14
`

// showOldID is an id of the old task tracker, whose command had this name too.
var showOldID = regexp.MustCompile(`^[TQLtql]-?[0-9]+$`)

// runShow is `sort B-n` under the name that an agent tries first. A harness lets `show` run
// without a prompt, since it only reads.
func runShow(c *Context) error {
	a := c.Args()
	if !a.More() {
		return usagef("missing id").Hint("the ids of leftovers look like B-12; %s lists them", brand.Cmd("sort"))
	}
	var ids []int64
	for a.More() {
		word := a.take()
		id, err := buffer.ParseRef(word)
		if err != nil {
			if showOldID.MatchString(word) {
				return c.app.oldCommand(c.Context(), "show", word)
			}
			return sortNoID(word)
		}
		ids = append(ids, id)
	}
	if err := c.Err(); err != nil {
		return err
	}
	l, err := c.Loop()
	if err != nil {
		return err
	}
	if l == nil {
		return loopOff(c)
	}
	return sortShow(c, l, ids)
}
