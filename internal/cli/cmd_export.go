package cli

import (
	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

func init() {
	register(&Command{
		Name:    "export",
		Summary: "a full JSON dump of the backlog",
		Help:    exportHelp,
		Run:     runExport,
	})
}

const exportHelp = `usage: {cmd} export

Prints everything in this project's backlog as one JSON document: tasks with
their criteria, tags, links and notes, questions, lessons and the event log.
The output is JSON either way: indented by default, on one line with --json.

Use it for a backup, to move a backlog, or to read the whole history at once.
For a narrower read use: {cmd} query "SELECT ..."

example:
  {cmd} export > backlog.json
`

func runExport(c *Context) error {
	var res api.ExportResult
	if err := c.Call(api.OpExport, api.ExportArgs{}, &res); err != nil {
		return err
	}
	if c.JSON {
		return c.PrintJSON(res)
	}
	// The dump is JSON in text mode too; indenting is what makes it text for a reader.
	b, err := encodeJSON(res, "  ")
	if err != nil {
		return api.Errorf(api.CodeInternal, "cannot encode the dump: %v", err).
			Hint("this is a bug in %s: report it with the command that caused it", brand.Title)
	}
	// Escaped as a JSON document is, before it meets the writer for text: that one
	// would write a control character as \x7f, which no JSON parser reads back.
	c.Stdout.Write(escapeJSON(b))
	return nil
}
