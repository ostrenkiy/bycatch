package store

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
)

// The query operation runs statements it did not write. When one fails it has to tell
// its caller whose fault that is: the statement's (a usage error) or the store's. The
// class comes from SQLite's result code, as it does for busy errors, never from the text.
func TestStatementErrorsAreClassifiedByCode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "p.db")
	ctx := context.Background()
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	mustWrite(t, s, insertTask, "a task")
	q, err := OpenQuery(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()

	run := func(sql string) error {
		return q.Do(ctx, func(c Queryer) error {
			rows, err := c.QueryContext(ctx, sql)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
			}
			return rows.Err()
		})
	}
	cases := []struct {
		name, sql           string
		failsAtAll          bool
		statement, readOnly bool
	}{
		{name: "a statement that works", sql: `SELECT count(*) FROM task`},
		{name: "a syntax error", sql: `SELECT FROM`, failsAtAll: true, statement: true},
		{name: "a table that does not exist", sql: `SELECT * FROM nosuch`, failsAtAll: true, statement: true},
		{name: "a column that does not exist", sql: `SELECT nosuch FROM task`, failsAtAll: true, statement: true},
		{name: "a function that is not allowed", sql: `SELECT load_extension('x')`, failsAtAll: true, statement: true},
		{name: "a value too large", sql: `SELECT zeroblob(2000000000)`, failsAtAll: true, statement: true},
		{name: "a token that never ends", sql: `SELECT 'abc`, failsAtAll: true, statement: true},
		// A write is turned down by the read-only connection: that has its own class,
		// so that the caller can say "query only reads" rather than "your SQL is wrong".
		{name: "a write", sql: `UPDATE task SET title = 'x'`, failsAtAll: true, readOnly: true},
		{name: "a write behind WITH", sql: `WITH x AS (SELECT 1) DELETE FROM task`, failsAtAll: true, readOnly: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := run(c.sql)
			if (err != nil) != c.failsAtAll {
				t.Fatalf("%s: error %v", c.sql, err)
			}
			if got := IsStatementError(err); got != c.statement {
				t.Errorf("IsStatementError(%v) = %v, want %v", err, got, c.statement)
			}
			if got := IsReadOnly(err); got != c.readOnly {
				t.Errorf("IsReadOnly(%v) = %v, want %v", err, got, c.readOnly)
			}
			if IsBusy(err) {
				t.Errorf("IsBusy(%v) = true", err)
			}
			// The class survives wrapping, as errors on their way up are wrapped.
			if err != nil && IsStatementError(fmt.Errorf("query: %w", err)) != c.statement {
				t.Errorf("the class of %v is lost when it is wrapped", err)
			}
		})
	}

	// It goes by the code: an error that only reads like one from SQLite is not one.
	if IsStatementError(errors.New("SQL logic error: no such table: nosuch (1)")) {
		t.Error("IsStatementError matched on message text")
	}
	if IsStatementError(nil) {
		t.Error("IsStatementError(nil) = true")
	}
	// A statement cut off by its deadline is not the statement being wrong; the store
	// reports it as an interruption.
	slow, cancel := context.WithTimeout(ctx, 0)
	defer cancel()
	err = q.Do(ctx, func(c Queryer) error {
		rows, err := c.QueryContext(slow, `SELECT count(*) FROM task`)
		if err != nil {
			return err
		}
		return rows.Close()
	})
	if err == nil || IsStatementError(err) || IsReadOnly(err) {
		t.Errorf("an interrupted statement: %v (statement error %v)", err, IsStatementError(err))
	}
}
