package core

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/store"
)

// opCtx is what one operation works with: who is calling, what time it is, and the
// transaction. It lives for one Dispatch call.
type opCtx struct {
	ctx  context.Context
	hub  *Hub
	proj *project
	meta api.Meta
	now  int64 // unix seconds; one reading of the clock per operation

	q  store.Queryer // the transaction's read side; nil in a detached operation
	tx store.Tx      // nil unless the operation writes

	// named holds the tasks the caller named so far; see name.
	named []int64

	// Computed at most once per operation (DESIGN section 3, cost rules).
	urg    map[int64]int
	urgSet bool
	que    *queue
	cost   opCost

	// Effective priorities found by walking up from single tasks; see inherited.
	inh     map[int64]int
	inhDone map[int64]bool
}

func (h *Hub) newCtx(ctx context.Context, p *project, meta api.Meta, now int64, q store.Queryer, tx store.Tx) *opCtx {
	return &opCtx{ctx: ctx, hub: h, proj: p, meta: meta, now: now, q: q, tx: tx}
}

// isPerson reports whether a person is acting directly. Several guards apply to agents only.
func (c *opCtx) isPerson() bool { return c.meta.Kind == api.KindPerson }

// touched forgets what was computed from the task graph. A write that changes whether
// a task is live, a priority, a parent or a link calls it, so that a later read inside
// the same operation does not see the graph as it was.
func (c *opCtx) touched() {
	c.urg, c.urgSet, c.que = nil, false, nil
	c.inh, c.inhDone = nil, nil
}

// touchedState forgets the queue only. Claiming or releasing a task changes its state
// but not what is urgent: urgency flows through live tasks, claimed or not.
func (c *opCtx) touchedState() {
	c.que = nil
}

// ---------------------------------------------------------------------------------------
// SQL helpers. Times are bound and scanned as unix seconds, never as time.Time.
// ---------------------------------------------------------------------------------------

type scanner interface {
	Scan(dest ...any) error
}

func (c *opCtx) exec(query string, args ...any) error {
	_, err := c.tx.ExecContext(c.ctx, query, args...)
	return err
}

// execN runs a statement and returns how many rows it changed.
func (c *opCtx) execN(query string, args ...any) (int64, error) {
	res, err := c.tx.ExecContext(c.ctx, query, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// insert runs an INSERT and returns the new row's id.
func (c *opCtx) insert(query string, args ...any) (int64, error) {
	res, err := c.tx.ExecContext(c.ctx, query, args...)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// get scans the single row of a query into dest and reports whether there was one.
func (c *opCtx) get(dest []any, query string, args ...any) (bool, error) {
	err := c.q.QueryRowContext(c.ctx, query, args...).Scan(dest...)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

func (c *opCtx) exists(query string, args ...any) (bool, error) {
	var one int
	return c.get([]any{&one}, query, args...)
}

// getInt returns the single integer a query yields; zero when it yields no row or NULL.
func (c *opCtx) getInt(query string, args ...any) (int64, error) {
	var n sql.NullInt64
	_, err := c.get([]any{&n}, query, args...)
	return n.Int64, err
}

// collect runs a query and scans every row with scan.
func collect[T any](c *opCtx, scan func(scanner) (T, error), query string, args ...any) ([]T, error) {
	rows, err := c.q.QueryContext(c.ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []T
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func scanInt(s scanner) (int64, error) {
	var n int64
	err := s.Scan(&n)
	return n, err
}

func scanString(s scanner) (string, error) {
	var v string
	err := s.Scan(&v)
	return v, err
}

func (c *opCtx) ints(query string, args ...any) ([]int64, error) {
	return collect(c, scanInt, query, args...)
}

func (c *opCtx) strings(query string, args ...any) ([]string, error) {
	return collect(c, scanString, query, args...)
}

// maxInList bounds how many ids go into one statement. SQLite caps the parameters of a
// statement, and a listing of a whole queue can name more tasks than that.
const maxInList = 500

// eachChunk calls fn with the ids, at most maxInList at a time.
func eachChunk(ids []int64, fn func(part []int64) error) error {
	for len(ids) > 0 {
		n := min(len(ids), maxInList)
		if err := fn(ids[:n]); err != nil {
			return err
		}
		ids = ids[n:]
	}
	return nil
}

// inList renders ids for "IN (...)": the placeholders and their arguments.
func inList(ids []int64) (string, []any) {
	if len(ids) == 0 {
		return "", nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	return strings.Repeat("?,", len(ids)-1) + "?", args
}

func unix(sec int64) time.Time { return time.Unix(sec, 0).UTC() }

// nullable binds an empty string as NULL.
func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// nullID binds a zero id as NULL.
func nullID(id int64) any {
	if id == 0 {
		return nil
	}
	return id
}

// flag binds a boolean as the 0 or 1 the schema stores.
func flag(b bool) int {
	if b {
		return 1
	}
	return 0
}
