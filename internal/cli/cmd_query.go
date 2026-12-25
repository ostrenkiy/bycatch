package cli

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/spf13/pflag"

	"github.com/ostrenkiy/bycatch/internal/api"
)

func init() {
	register(&Command{
		Name:    "query",
		Summary: "read-only SQL over the documented views",
		Help:    queryHelp,
		Flags: func(f *pflag.FlagSet) {
			f.Int("limit", 0, "")
		},
		Run: runQuery,
	})
}

const queryHelp = `usage: {cmd} query SQL [--limit N]

Runs one read-only statement (SELECT, WITH or VALUES) and prints the rows.
Pass - as SQL to read the statement from stdin.

views:  tasks  ready  blocked  waiting  stuck  goals  task_state  task_urgency
        criteria  tags  links  notes  lessons  questions  open_questions  events
search: task_search, lesson_search (full text; use MATCH)

  --limit N   print at most N rows (default 50); a note on stderr says when
              rows were left out

examples:
  {cmd} query "SELECT ref, state, title FROM tasks WHERE state = 'blocked'"
  {cmd} query "SELECT rowid FROM task_search WHERE task_search MATCH 'flaky'"
  {cmd} query "SELECT op, count(*) FROM events GROUP BY op ORDER BY 2 DESC"

Text output is a table with a header row; NULL is printed as NULL. Use --json
for exact values.
`

func runQuery(c *Context) error {
	sql := c.Args().Text("SQL")
	limit := c.Count("limit")

	var res api.QueryResult
	if err := c.Call(api.OpQuery, api.QueryArgs{SQL: sql, Limit: limit}, &res); err != nil {
		return err
	}
	if c.JSON {
		return c.PrintJSON(res)
	}

	var t table
	// A column is named by whoever wrote the statement, and a name can hold anything.
	header := make([]string, len(res.Columns))
	for i, name := range res.Columns {
		header[i] = queryCell(name)
	}
	t.add(header...)
	for _, row := range res.Rows {
		cells := make([]string, len(row))
		for i, v := range row {
			cells[i] = queryCell(v)
		}
		t.add(cells...)
	}
	c.Printf("%s", t.String())
	if res.Truncated {
		fmt.Fprintf(c.Stderr, "%s shown; there are more: raise --limit\n", plural(len(res.Rows), "row", "rows"))
	}
	return nil
}

// queryCell renders one value of a result row on one line. Line breaks and tabs inside
// a text are written as \n and \t so that a row stays a row and a column a column;
// every other character that has no place on a terminal is escaped by the writer the
// table is printed through.
func queryCell(v any) string {
	switch x := v.(type) {
	case nil:
		return "NULL"
	case string:
		return strings.NewReplacer("\\", `\\`, "\n", `\n`, "\r", `\r`, "\t", `\t`).Replace(x)
	case json.Number:
		return x.String()
	case bool:
		return strconv.FormatBool(x)
	case float64:
		return strconv.FormatFloat(x, 'g', -1, 64)
	default:
		b, err := encodeJSON(x, "")
		if err != nil {
			return fmt.Sprint(x)
		}
		return strings.TrimSpace(string(b))
	}
}
