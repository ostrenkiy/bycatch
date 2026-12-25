package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/store"
)

const (
	// defaultQueryLimit is how many rows query returns when the caller sets no limit.
	defaultQueryLimit = 50
	// maxQueryBytes is how much one result carries, whatever row limit the caller
	// sets. Every cell counts as it is sent, as JSON, so text counts with its escapes
	// and a blob, which is sent as a hexadecimal literal, counts double; queryCellCost
	// is added for each cell and each row, for what holding them costs beside the
	// bytes. Four mebibytes is four of the largest value the connection handles, and
	// some thirty times a result of the default fifty rows of every column of a view;
	// the memory a result takes while it is built and encoded is a small multiple of
	// that, per query in flight.
	maxQueryBytes = 4 << 20
	queryCellCost = 32
	// queryViews names the stable read interface in hints. A test holds it to the schema.
	queryViews = "tasks, ready, blocked, waiting, stuck, goals, criteria, tags, links, notes, lessons, questions, " +
		"open_questions, events, task_state and task_urgency"
	// queryExample is a statement that works, for hints.
	queryExample = `"SELECT ref, state, title FROM tasks ORDER BY id DESC LIMIT 5"`
)

// queryTimeout is how long a statement may run. It is a variable so that a test can
// see the timeout work without waiting for it.
var queryTimeout = 5 * time.Second

// checkQuery refuses what can be told from the arguments: a negative limit, and text
// that is not one reading statement of a size the operation takes.
func checkQuery(a *api.QueryArgs) error {
	_, err := queryStatement(a)
	return err
}

// queryStatement checks the arguments of query and returns the statement to run.
func queryStatement(a *api.QueryArgs) (string, error) {
	if a.Limit < 0 {
		return "", usage("a limit cannot be negative").Hint("leave --limit out for the default of %d rows", defaultQueryLimit)
	}
	stmt, err := singleStatement(a.SQL)
	if err != nil {
		return "", err
	}
	if len(stmt) > store.QueryStatementLimit {
		return "", usage("the statement is %d bytes long; %s takes one of at most %d", len(stmt), cmd("query"), store.QueryStatementLimit).
			Hint("ask for less in one statement: name the columns and narrow the rows with a WHERE").
			Hint("a long list of ids fits in several statements, a few hundred ids each")
	}
	return stmt, nil
}

// query runs one read-only statement that the tool did not write, over the documented
// views. Three things keep it from changing anything. The statement must be a single
// SELECT, WITH or VALUES: a driver handed two statements runs both, so what follows the
// first top-level ';' is refused here, before SQLite sees it. It runs on a connection of
// its own that was opened read-only, which refuses the writes a WITH can still lead
// into. And that connection may attach no database, which closes the ways to reach
// another file.
//
// Four things bound what it costs, which matters most in serve mode, where the time and
// the memory are everybody's: a timeout; a row limit; the connection's limits on the
// size of a value and of a statement (store.QueryDB), under which a value that would be
// larger than a mebibyte is an error, not an allocation, whatever function builds it;
// and maxQueryBytes for the result as a whole, which is cut at a row boundary like a
// result with too many rows. What they do not bound, the number of values a statement
// written for the purpose keeps alive at once, is said at store.QueryDB.
//
// It is a detached operation: the sweep has run, and there is no transaction of the
// store's own around it.
func (c *opCtx) query(a *api.QueryArgs) (*api.QueryResult, error) {
	stmt, err := queryStatement(a)
	if err != nil {
		return nil, err
	}
	limit := a.Limit
	if limit == 0 {
		limit = defaultQueryLimit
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
	var denied *store.FunctionDenied
	var deniedPragma *store.PragmaDenied
	switch {
	case err == nil:
		return res, nil
	case errors.Is(err, errRowTooBig):
		return nil, usage("the first row of the result is larger than a whole result may be (%s)", size(maxQueryBytes)).
			Hint("select fewer or shorter columns: name the ones that are wanted instead of *, and shorten a long text with substr(text, 1, 200)")
	case timedOut:
		return nil, usage("the statement ran for more than %s and was stopped", queryTimeout).
			Hint("narrow it with a WHERE or a LIMIT, or join fewer views").
			Hint("the tasks and ready views work out priorities over the whole store; task_state is cheaper when the state is all that is wanted")
	case errors.As(err, &denied):
		return nil, deniedFunction(denied.Name)
	case errors.As(err, &deniedPragma):
		return nil, usage("pragma_%s cannot be used in %s: it tells where the store's file is on the machine that holds it", deniedPragma.Name, cmd("query")).
			Hint("the views are %s; the full-text tables are task_search and lesson_search", queryViews).
			Hint("%s lists the columns of a view", cmd("query", `"SELECT name FROM pragma_table_info('tasks')"`))
	case store.IsReadOnly(err):
		return nil, usage("%s only reads, and this statement would change the store", cmd("query")).
			Hint("a change goes through a command of its own, such as %s", cmd("update", "--help"))
	case store.IsTooBig(err):
		return nil, usage("the statement reads or builds a value that is too big: %s handles values of at most %s", cmd("query"), size(store.QueryValueLimit)).
			Hint("select fewer or shorter columns, or shorten what the statement puts together (group_concat, ||, printf, replace)").
			Hint("a stored text of that size is shown whole by %s and %s", cmd("show"), cmd("export"))
	case store.IsOutOfSpace(err):
		return nil, usage("the statement needed more memory or temporary space than %s has for one statement", cmd("query")).
			Hint("narrow it with a WHERE or a LIMIT, or join fewer views")
	case store.IsStatementError(err):
		return nil, usage("the statement was not accepted: %s", line(err.Error(), 300)).
			Hint("the views are %s; the full-text tables are task_search and lesson_search", queryViews).
			Hint("%s lists the columns of a view", cmd("query", `"SELECT name FROM pragma_table_info('tasks')"`))
	}
	return nil, err
}

// deniedFunction is the usage error for a function the query connection refuses, with
// what does the same job within its limits.
func deniedFunction(name string) *api.Error {
	e := usage("%s cannot be used in %s: its result can grow without limit", name, cmd("query"))
	switch name {
	case "json_group_array", "jsonb_group_array":
		return e.Hint("group_concat builds the same list and stops at %s: '[' || group_concat(json_quote(x)) || ']'", size(store.QueryValueLimit))
	case "json_group_object", "jsonb_group_object":
		return e.Hint("group_concat builds the same object and stops at %s: '{' || group_concat(json_quote(k) || ':' || json_quote(v)) || '}'", size(store.QueryValueLimit))
	case "highlight":
		return e.Hint("snippet marks the matches in an excerpt of at most 64 words: snippet(task_search, 0, '[', ']', '...', 16)")
	}
	return e.Hint("select the value as it is and format it after it has been read")
}

// size writes a number of bytes for a message: "1 MiB", "16 KiB".
func size(n int) string {
	switch {
	case n >= 1<<20 && n%(1<<20) == 0:
		return fmt.Sprintf("%d MiB", n>>20)
	case n >= 1<<10 && n%(1<<10) == 0:
		return fmt.Sprintf("%d KiB", n>>10)
	}
	return fmt.Sprintf("%d bytes", n)
}

// errRowTooBig is runQuery finding that the first row alone is more than a result holds.
var errRowTooBig = errors.New("the first row is larger than a result may be")

// errOverBudget stops the scan of a row at the cell that no longer fits.
var errOverBudget = errors.New("the result is full")

// budget is what a result may still take, in bytes as counted by cell.
type budget struct {
	left int
}

func (b *budget) take(n int) error {
	if n > b.left {
		b.left = 0
		return errOverBudget
	}
	b.left -= n
	return nil
}

// cell is one value of a result row in the form in which it is sent: its JSON text. It
// is the destination the row is scanned into. database/sql asks the driver for a row one
// column at a time and stops at the first destination that fails, so a row that does not
// fit stops at the cell that is too much: what is copied out of SQLite beyond the budget
// is at most one value.
type cell struct {
	budget *budget
	json   json.RawMessage
}

// Scan implements sql.Scanner. src belongs to the driver until Scan returns; nothing
// of it is kept.
func (c *cell) Scan(src any) error {
	c.json = nil
	switch x := src.(type) {
	case string:
		// Its JSON is at least as long as the text and two quotes; if not even that
		// fits there is no need to write it out.
		if err := c.budget.take(len(x) + 2 + queryCellCost); err != nil {
			return err
		}
		raw, err := json.Marshal(x)
		if err != nil {
			return err
		}
		if err := c.budget.take(len(raw) - len(x) - 2); err != nil {
			return err
		}
		c.json = raw
		return nil
	case []byte:
		// A blob is written as the SQL literal that would produce it, x'00ff', which
		// cannot be mistaken for text: two digits for every byte.
		n := 2*len(x) + len(`"x''"`)
		if err := c.budget.take(n + queryCellCost); err != nil {
			return err
		}
		raw := make([]byte, 0, n)
		raw = append(raw, `"x'`...)
		raw = fmt.Appendf(raw, "%x", x)
		c.json = append(raw, `'"`...)
		return nil
	}
	raw, err := json.Marshal(jsonValue(src))
	if err != nil {
		return err
	}
	if err := c.budget.take(len(raw) + queryCellCost); err != nil {
		return err
	}
	c.json = raw
	return nil
}

// runQuery executes the statement and reads rows into res until the statement has no
// more, the row limit is reached or the result is full. In the last two cases the result
// is marked truncated; it always ends at a row boundary. A first row that does not fit
// by itself is errRowTooBig: an empty result marked truncated would say nothing.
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
	room := &budget{left: maxQueryBytes}
	cells := make([]cell, len(cols))
	ptrs := make([]any, len(cols))
	for i := range cells {
		cells[i].budget = room
		ptrs[i] = &cells[i]
	}
	for rows.Next() {
		if len(res.Rows) == limit {
			res.Truncated = true
			break
		}
		err := room.take(queryCellCost)
		if err == nil {
			err = rows.Scan(ptrs...)
		}
		if errors.Is(err, errOverBudget) {
			if len(res.Rows) == 0 {
				return errRowTooBig
			}
			res.Truncated = true
			break
		}
		if err != nil {
			return err
		}
		row := make([]any, len(cells))
		for i := range cells {
			row[i] = cells[i].json
		}
		res.Rows = append(res.Rows, row)
	}
	return rows.Err()
}

// maxFloat is the largest finite float64.
const maxFloat = 1.7976931348623157e308

// jsonValue turns a value as the driver returns it, other than text and blobs, which
// cell writes itself, into one JSON can carry: an integer, a float, a string or null.
// SQLite has something JSON lacks: an infinite float is written the way SQLite prints
// it.
func jsonValue(v any) any {
	switch x := v.(type) {
	case nil, int64:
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
