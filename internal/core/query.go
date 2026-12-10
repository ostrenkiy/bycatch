package core

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ostrenkiy/tq/internal/api"
	"github.com/ostrenkiy/tq/internal/store"
)

const (
	// defaultQueryLimit is how many rows query returns when the caller sets no limit.
	defaultQueryLimit = 50
	// queryViews names the stable read interface in hints. A test holds it to the schema.
	queryViews = "tasks, ready, blocked, waiting, stuck, goals, criteria, tags, links, notes, lessons, questions, " +
		"open_questions, events, task_state and task_urgency"
	// queryExample is a statement that works, for hints.
	queryExample = `"SELECT ref, state, title FROM tasks ORDER BY id DESC LIMIT 5"`
)

// queryTimeout is how long a statement may run. It is a variable so that a test can
// see the timeout work without waiting for it.
var queryTimeout = 5 * time.Second

// query runs one read-only statement that the tool did not write, over the documented
// views. Three things keep it from changing anything. The statement must be a single
// SELECT, WITH or VALUES: a driver handed two statements runs both, so what follows the
// first top-level ';' is refused here, before SQLite sees it. It runs on a connection of
// its own that was opened read-only, which refuses the writes a WITH can still lead
// into. And that connection may attach no database, which closes the ways to reach
// another file. A timeout and a row limit keep a careless statement from costing more
// than a moment.
//
// It is a detached operation: the sweep has run, and there is no transaction of the
// store's own around it.
func (c *opCtx) query(a *api.QueryArgs) (*api.QueryResult, error) {
	if a.Limit < 0 {
		return nil, usage("a limit cannot be negative").Hint("leave --limit out for the default of %d rows", defaultQueryLimit)
	}
	limit := a.Limit
	if limit == 0 {
		limit = defaultQueryLimit
	}
	stmt, err := singleStatement(a.SQL)
	if err != nil {
		return nil, err
	}
	db, err := c.proj.queryDB(c.ctx)
	if err != nil {
		return nil, err
	}

	res := &api.QueryResult{Columns: []string{}, Rows: [][]any{}}
	timedOut := false
	err = db.Do(c.ctx, func(q store.Queryer) error {
		// The clock starts once the connection is in hand: a statement is not charged
		// for the time it waited behind someone else's.
		ctx, cancel := context.WithTimeout(c.ctx, queryTimeout)
		defer cancel()
		err := runQuery(ctx, q, stmt, limit, res)
		// The store reports any interrupted statement as unavailable. Only this timer
		// running out, with the caller still waiting, makes it the statement's fault.
		timedOut = err != nil && ctx.Err() == context.DeadlineExceeded && c.ctx.Err() == nil
		return err
	})
	switch {
	case err == nil:
		return res, nil
	case timedOut:
		return nil, usage("the statement ran for more than %s and was stopped", queryTimeout).
			Hint("narrow it with a WHERE or a LIMIT, or join fewer views").
			Hint("the tasks and ready views work out priorities over the whole store; task_state is cheaper when the state is all that is wanted")
	case store.IsReadOnly(err):
		return nil, usage("%s only reads, and this statement would change the store", cmd("query")).
			Hint("a change goes through a command of its own, such as %s", cmd("update", "--help"))
	case store.IsStatementError(err):
		return nil, usage("the statement was not accepted: %s", line(err.Error(), 300)).
			Hint("the views are %s; the full-text tables are task_search and lesson_search", queryViews).
			Hint("%s lists the columns of a view", cmd("query", `"SELECT name FROM pragma_table_info('tasks')"`))
	}
	return nil, err
}

// runQuery executes the statement and reads at most limit rows into res.
func runQuery(ctx context.Context, q store.Queryer, stmt string, limit int, res *api.QueryResult) error {
	rows, err := q.QueryContext(ctx, stmt)
	if err != nil {
		return err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return err
	}
	res.Columns = append(res.Columns, cols...)
	vals := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	for rows.Next() {
		if len(res.Rows) == limit {
			res.Truncated = true
			break
		}
		if err := rows.Scan(ptrs...); err != nil {
			return err
		}
		row := make([]any, len(cols))
		for i, v := range vals {
			row[i] = jsonValue(v)
		}
		res.Rows = append(res.Rows, row)
	}
	return rows.Err()
}

// maxFloat is the largest finite float64.
const maxFloat = 1.7976931348623157e308

// jsonValue turns a value as the driver returns it into one JSON can carry: an integer,
// a float, a string or null. SQLite has two things JSON lacks. An infinite float is
// written the way SQLite prints it. A blob is written as the SQL literal that would
// produce it, x'00ff', which cannot be mistaken for text.
func jsonValue(v any) any {
	switch x := v.(type) {
	case nil, int64, string:
		return x
	case float64:
		switch {
		case x > maxFloat:
			return "Inf"
		case x < -maxFloat:
			return "-Inf"
		case x != x: // not a number; SQLite itself stores that as NULL
			return nil
		}
		return x
	case []byte:
		return fmt.Sprintf("x'%x'", x)
	case bool:
		if x {
			return int64(1)
		}
		return int64(0)
	case time.Time:
		return x.UTC().Format(time.RFC3339)
	}
	return fmt.Sprint(v)
}

// singleStatement returns the one statement in sql, without its terminator, or the
// usage error that says why sql is not one read-only statement.
//
// It follows SQLite's own tokenizer for everything that can hide a ';': string literals
// and quoted names (' " ` with the quote doubled inside, and [...]), and the two kinds
// of comment. Where the two could ever disagree, this one must see more text as plain
// SQL, never less: a ';' found here that SQLite would have read as part of a literal
// only cuts the statement short, and SQLite then rejects the fragment.
func singleStatement(sql string) (string, error) {
	start := skipBlank(sql, 0)
	if start == len(sql) {
		return "", usage("no statement was given").Hint("%s", cmd("query", queryExample))
	}
	word := start
	for word < len(sql) && isLetter(sql[word]) {
		word++
	}
	switch strings.ToUpper(sql[start:word]) {
	case "SELECT", "WITH", "VALUES":
	default:
		first := sql[start:word]
		if first == "" {
			_, size := utf8.DecodeRuneInString(sql[start:])
			first = sql[start : start+size]
		}
		return "", usage("%s runs one SELECT, WITH or VALUES statement, and this one begins with %s", cmd("query"), quoted(first, 20)).
			Hint("%s", cmd("query", queryExample)).
			Hint("%s only reads; a change goes through a command of its own, such as %s", cmd("query"), cmd("update", "--help"))
	}
	for i := word; i < len(sql); {
		switch c := sql[i]; {
		case c == ';':
			if rest := skipBlank(sql, i+1); rest < len(sql) {
				return "", usage("%s runs one statement, and there is more after the first ';': %s", cmd("query"), quoted(sql[rest:], 30)).
					Hint("run the statements one at a time")
			}
			return sql[start:i], nil
		case c == '\'' || c == '"' || c == '`':
			i = endOfQuoted(sql, i)
		case c == '[':
			if end := strings.IndexByte(sql[i:], ']'); end >= 0 {
				i += end + 1
			} else {
				i = len(sql)
			}
		case strings.HasPrefix(sql[i:], "--") || strings.HasPrefix(sql[i:], "/*"):
			i = skipBlank(sql, i)
		default:
			i++
		}
	}
	return sql[start:], nil
}

// skipBlank returns the index of the first byte at or after i that is neither white
// space nor inside a comment. A comment that is never closed runs to the end.
func skipBlank(s string, i int) int {
	for i < len(s) {
		switch {
		case isSQLSpace(s[i]):
			i++
		case strings.HasPrefix(s[i:], "--"):
			nl := strings.IndexByte(s[i:], '\n')
			if nl < 0 {
				return len(s)
			}
			i += nl + 1
		case strings.HasPrefix(s[i:], "/*"):
			end := strings.Index(s[i+2:], "*/")
			if end < 0 {
				return len(s)
			}
			i += 2 + end + 2
		default:
			return i
		}
	}
	return i
}

// endOfQuoted returns the index just past the literal or quoted name that opens at i.
// The closing quote is the first one that is not doubled; without one the literal runs
// to the end, and SQLite will say that it is not a statement.
func endOfQuoted(s string, i int) int {
	quote := s[i]
	for j := i + 1; j < len(s); j++ {
		if s[j] != quote {
			continue
		}
		if j+1 < len(s) && s[j+1] == quote {
			j++
			continue
		}
		return j + 1
	}
	return len(s)
}

// isSQLSpace is SQLite's notion of white space.
func isSQLSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\v' || c == '\f' || c == '\r'
}

func isLetter(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}
