// Package core holds the operations and the eight fixed rules. It is the only code that
// changes a store, and it is the same code in local mode and in serve mode.
//
// The core never reads the environment, flags, the working directory or the wall clock:
// everything it needs arrives in Options, in api.Meta or in the operation's arguments.
//
// # How an operation runs
//
// Hub.Dispatch validates the project name and the caller, decodes the arguments strictly
// (an unknown field is a usage error) and then runs the operation according to its kind:
//
//   - a write operation runs entirely inside one immediate transaction: the sweep that
//     releases expired claims, then the operation itself, which renews the caller's
//     claim on each task as it names it;
//   - a read operation is first refused for what its arguments alone show to be wrong
//     (its check function in the ops table), so that a refused read writes nothing;
//     then it makes one cheap check and opens a short write transaction only when a
//     claim has expired or a named claim wants renewing, then runs all its statements
//     in one read transaction, so it sees one snapshot;
//   - a detached operation gets the same sweep and then no transaction at all: it brings
//     its own connection (the read-only one, for query).
//
// A caller's deadline holds throughout: Dispatch answers within moments of the end of
// its context with an unavailable error, which is safe to retry, and nothing written,
// whether it was waiting for the store (the write lock another process holds, or this
// process's one connection) or running statements.
//
// # How to add an operation
//
// Write a method on *opCtx that takes a pointer to the operation's api.XArgs and returns
// a pointer to its api.XResult, and add one line to the ops table in ops.go: writeOp,
// readOp or detachedOp around the method (the latter two with the function that checks
// the arguments before anything is swept or renewed). Dispatch does the rest: an operation of
// api.Ops that has no line answers "not implemented yet". Inside the method:
//
//   - c.taskArg parses a task id from the arguments and records that the caller named
//     it, which renews the caller's claim on it; a read operation instead lists the
//     tasks it names in the function given to readOp (see showNames);
//   - load.go reads rows in their api shapes: c.task, c.summaries and c.detail for
//     tasks, c.notes and c.lastActorNote, c.lessons, c.questions (each question with
//     its impact count; mostBlocking orders them); event.go has c.taskEvents and
//     c.eventsWhere, and eventRow.api turns a row into an api.Event;
//   - queue.go: c.queue is the one pass over the open tasks that yields the queue
//     counts and the ready queue in hand-out order, and c.queueSummaries turns its rows
//     into listings; c.urgency is the one evaluation of task_urgency; c.newWalk yields
//     the head of the queue without scanning the store. An operation that calls none
//     of these pays for neither: summaries of single tasks cost a few indexed reads;
//   - brief.go: c.brief builds a task's brief within a token budget, and c.lessonsFor
//     asks the ranker for the lessons that match a task (c.draftOf describes one to it);
//   - groom.go: c.fixable is what grooming finds for an agent to fix, read from the
//     same one pass as the queue, and c.needsPerson the open questions with their
//     impact; groom, digest and prime all start from these two;
//   - claims.go: c.heldBy and c.releasedBy for a session's tasks, c.renewSession and
//     c.resume for the session-start hook, c.release and c.giveBack to end a claim;
//     bounce.go is the retry cap, graph.go the loop rule and the walks over parents and
//     blockers;
//   - c.event writes a log entry with its one-line summary (event.go); every change an
//     operation makes is logged in the same transaction;
//   - c.proj.queryDB is the read-only connection for a detached operation;
//   - errors are built with usage, notFound, conflict and refused (errors.go), each with
//     at least one hint, the step that respects a guard first; a command shown in a hint
//     is built with cmd, which keeps the product name in internal/brand;
//   - every text argument that is stored goes through oneLine, multiLine, lineList or
//     textList (text.go), which trim it and refuse control characters and text over the
//     size limits. A test walks the fields of every argument type and fails for one
//     that nobody classified. A text the engine composes from stored ones goes through
//     fitStored, and event data is cut to the same limit by c.event.
//
// A write operation gets c.tx; a read operation only c.q. Build the result after the
// last write: c.urgency and c.queue are computed once per operation and then kept, and
// a test fails any operation that computes either twice.
package core

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/clock"
	"github.com/ostrenkiy/bycatch/internal/rank"
	"github.com/ostrenkiy/bycatch/internal/store"
)

// DefaultClaimTTL is how long a claim lasts without any sign of life from its holder
// when the caller sends no TTL. DECISIONS.md explains the eight hours.
const DefaultClaimTTL = 8 * time.Hour

// maxClaimTTL keeps now + ttl far from overflow and a typo from locking a task for good.
const maxClaimTTL = 366 * 24 * time.Hour

// Options configure a Hub.
type Options struct {
	DataDir string      // directory holding one directory per project, with its store (store.Path)
	Clock   clock.Clock // nil means the system clock
	Ranker  rank.Ranker // nil means the default lexical ranker
	Version string      // binary version, reported by the info operation
}

// Hub owns the stores of one data directory and runs operations against them.
// It is safe for concurrent use.
type Hub struct {
	opts Options

	mu       sync.Mutex
	projects map[string]*project
	closed   bool

	// observe, when set by a test, is called after every operation with what it cost.
	observe func(op string, cost opCost)
}

// project is one store, opened on first use and kept open.
type project struct {
	name string
	path string

	// token guards the fields below; the store serialises its own use. It is a
	// channel holding one token rather than a mutex so that a caller can stop waiting
	// for it when its context ends.
	token   chan struct{}
	st      *store.Store
	opening *attempt // the store is being opened; nil once that is over
	query   *store.QueryDB
}

// attempt is one opening of a project's store. It runs on a goroutine of its own,
// because the one wait the driver does not end with a context is the wait of a new
// connection for a file that another process has locked as a whole, and that wait is
// as long as the busy timeout. The commands that need the store wait for the attempt,
// each no longer than its own deadline; the attempt goes on and serves whoever comes
// next.
type attempt struct {
	done chan struct{} // closed when the attempt is over
	err  error         // why it failed; set before done is closed
}

// lock takes the project's token, or gives up when ctx is done.
func (p *project) lock(ctx context.Context) error {
	select {
	case p.token <- struct{}{}:
		return nil
	case <-ctx.Done():
		return store.Classify(ctx, ctx.Err())
	}
}

func (p *project) unlock() { <-p.token }

// opCost counts the expensive passes an operation made. DESIGN section 3 allows one of
// each; a test holds every operation to that.
type opCost struct {
	Urgency int // evaluations of the task_urgency closure
	Scans   int // passes over the state of all open tasks
}

// NewHub returns a Hub. Stores are opened, and created, on first use.
func NewHub(opts Options) *Hub {
	if opts.Clock == nil {
		opts.Clock = clock.System()
	}
	if opts.Ranker == nil {
		opts.Ranker = rank.Default()
	}
	return &Hub{opts: opts, projects: map[string]*project{}}
}

// Dispatch runs one operation against a project's store and returns its result as JSON.
// args is the JSON form of the operation's api.*Args type. A failure is always an
// *api.Error.
func (h *Hub) Dispatch(ctx context.Context, project, op string, meta api.Meta, args json.RawMessage) (result json.RawMessage, err error) {
	defer func() {
		if r := recover(); r != nil {
			// The transaction, if one was open, is already rolled back. A request to a
			// long-lived server must fail as an error, not take the process down.
			result, err = nil, api.Errorf(api.CodeInternal, "%v (%s)", r, panicSite())
		}
		if err != nil {
			// Whatever a context that ended left behind on the way up is that one
			// failure, and safe to retry.
			result, err = nil, finishError(op, store.Classify(ctx, err))
		}
	}()

	spec, ok := ops[op]
	if !ok {
		if isKnownOp(op) {
			return nil, api.Errorf(api.CodeInternal, "operation %q is not implemented yet", op).
				Hint("this build does not include the %s operation; the others work", op)
		}
		return nil, usage("unknown operation %q", op).
			Hint("the operations are: %s", strings.Join(api.Ops, ", "))
	}
	// No path is built from a name that is not a project name (store.Path).
	if !store.ValidProject(project) {
		return nil, usage("%q is not a project name", project).
			Hint("a project name is lower-case letters, digits, '.', '_' or '-', at most 64 characters, starting with a letter or digit; check `project` in %s", brand.ProjectFile())
	}
	if err := checkMeta(meta); err != nil {
		return nil, err
	}
	a, err := spec.decode(args)
	if err != nil {
		return nil, err
	}
	p, err := h.open(ctx, project)
	if err != nil {
		return nil, err
	}

	var out any
	var cost opCost
	switch spec.kind {
	case kindWrite:
		err = p.st.Write(ctx, func(tx store.Tx) error {
			// The clock is read once the write lock is held, so that times recorded
			// by consecutive operations never run backwards.
			c := h.newCtx(ctx, p, meta, h.opts.Clock.Now().Unix(), tx, tx)
			defer func() { cost = c.cost }()
			if err := c.sweep(); err != nil {
				return err
			}
			var err error
			out, err = spec.run(c, a)
			return err
		})
	default:
		// Arguments that can be refused without the store are refused before the
		// upkeep, which is committed by itself: a refused operation writes nothing.
		if err = spec.check(a); err != nil {
			break
		}
		now := h.opts.Clock.Now().Unix()
		named := spec.names(a)
		if err = h.upkeep(ctx, p, meta, now, named); err != nil {
			break
		}
		if spec.kind == kindDetached {
			c := h.newCtx(ctx, p, meta, now, nil, nil)
			out, err = spec.run(c, a)
			cost = c.cost
			break
		}
		err = p.st.Read(ctx, func(q store.Queryer) error {
			c := h.newCtx(ctx, p, meta, now, q, nil)
			defer func() { cost = c.cost }()
			var err error
			out, err = spec.run(c, a)
			return err
		})
	}
	if h.observe != nil {
		h.observe(op, cost)
	}
	if err != nil {
		return nil, err
	}
	b, err := json.Marshal(out)
	if err != nil {
		return nil, fmt.Errorf("encode the result: %w", err)
	}
	return b, nil
}

// upkeep is the part of a read operation that may write: releasing expired claims and
// renewing the caller's claim on the tasks it named. One cheap read decides whether the
// write transaction is opened at all; what it saw is selected again inside it.
func (h *Hub) upkeep(ctx context.Context, p *project, meta api.Meta, now int64, named []int64) error {
	in, args := inList(named)
	query := `SELECT EXISTS (` + sqlAnyExpired + `)`
	qargs := []any{now}
	if len(named) > 0 {
		query += ` OR EXISTS (SELECT 1 FROM task WHERE id IN (` + in + `) AND claim_session = ?
		                        AND claim_expires < ? + claim_ttl)`
		qargs = append(append(qargs, args...), meta.Session, now)
	}
	var need bool
	if err := p.st.Peek(ctx, query, qargs...).Scan(&need); err != nil {
		return store.Classify(ctx, err)
	}
	if !need {
		return nil
	}
	return p.st.Write(ctx, func(tx store.Tx) error {
		c := h.newCtx(ctx, p, meta, now, tx, tx)
		if err := c.sweep(); err != nil {
			return err
		}
		return c.renew(named)
	})
}

// open returns the project's store, opening it on first use. A command whose context
// ends while the store is being opened stops waiting; the opening itself is not given up
// (see attempt), so nothing is opened twice. A failure is not remembered: the next
// command tries again.
func (h *Hub) open(ctx context.Context, name string) (*project, error) {
	if err := ctx.Err(); err != nil {
		return nil, store.Classify(ctx, err)
	}
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return nil, closedError()
	}
	if h.opts.DataDir == "" {
		h.mu.Unlock()
		return nil, api.Errorf(api.CodeInternal, "no data directory is configured").
			Hint("set %s to a directory this user may write to", brand.Env("DATA_DIR"))
	}
	p := h.projects[name]
	if p == nil {
		p = &project{name: name, path: store.Path(h.opts.DataDir, name), token: make(chan struct{}, 1)}
		h.projects[name] = p
	}
	h.mu.Unlock()

	for {
		if err := p.lock(ctx); err != nil {
			return nil, err
		}
		if p.st != nil {
			p.unlock()
			return p, nil
		}
		a := p.opening
		if a == nil {
			a = &attempt{done: make(chan struct{})}
			p.opening = a
			go h.openStore(context.WithoutCancel(ctx), p, a)
		}
		p.unlock()
		select {
		case <-a.done:
			if a.err != nil {
				return nil, a.err
			}
		case <-ctx.Done():
			return nil, store.Classify(ctx, ctx.Err())
		}
	}
}

// openStore is one attempt to open a project's store. The store is kept unless the Hub
// was closed meanwhile.
func (h *Hub) openStore(ctx context.Context, p *project, a *attempt) {
	st, err := store.Open(ctx, p.path)
	p.token <- struct{}{}
	h.mu.Lock()
	closed := h.closed
	h.mu.Unlock()
	switch {
	case err != nil:
		a.err = err
	case closed:
		st.Close()
		a.err = closedError()
	default:
		p.st = st
	}
	p.opening = nil
	p.unlock()
	close(a.done)
}

func closedError() *api.Error {
	return api.Errorf(api.CodeInternal, "the store was closed while the command was running").
		Hint("run the command again")
}

// queryDB returns the project's read-only connection for statements the tool did not
// write (the query operation), opening it on first use.
func (p *project) queryDB(ctx context.Context) (*store.QueryDB, error) {
	if err := p.lock(ctx); err != nil {
		return nil, err
	}
	defer p.unlock()
	if p.query == nil {
		q, err := store.OpenQuery(ctx, p.path)
		if err != nil {
			return nil, err
		}
		p.query = q
	}
	return p.query, nil
}

// Close closes every open store. It does not wait for a store that is still being
// opened: that one is closed as soon as it is open.
func (h *Hub) Close() error {
	h.mu.Lock()
	projects := h.projects
	h.projects = map[string]*project{}
	h.closed = true
	h.mu.Unlock()

	// The fields are left as they are: an operation that is still running reads them
	// without the lock, and fails cleanly on a closed store.
	var first error
	for _, p := range projects {
		p.token <- struct{}{}
		if p.query != nil {
			if err := p.query.Close(); err != nil && first == nil {
				first = err
			}
		}
		if p.st != nil {
			if err := p.st.Close(); err != nil && first == nil {
				first = err
			}
		}
		p.unlock()
	}
	return first
}

// checkMeta validates who is calling. Every event records the actor and the session,
// and a claim belongs to a session, so none of the three may be missing.
func checkMeta(m api.Meta) error {
	switch {
	case strings.TrimSpace(m.Actor) == "":
		return usage("the caller has no actor name").
			Hint("set %s to the name to record on events", brand.Env("ACTOR"))
	case m.Kind != api.KindPerson && m.Kind != api.KindAgent:
		return usage("actor kind %q is neither %q nor %q", m.Kind, api.KindPerson, api.KindAgent).
			Hint("set %s to %s or %s", brand.Env("ACTOR_KIND"), api.KindPerson, api.KindAgent)
	case strings.TrimSpace(m.Session) == "":
		return usage("the caller has no session id").
			Hint("set %s to an id that is stable for this session", brand.Env("SESSION"))
	}
	// Both are stored with every event and shown in every listing: single-line fields
	// like any other (text.go), and short.
	for _, f := range []struct{ what, v, env string }{
		{"the actor", m.Actor, "ACTOR"}, {"the session", m.Session, "SESSION"},
	} {
		more := fmt.Sprintf("use one line of at most 200 characters with no surrounding spaces; it comes from %s", brand.Env(f.env))
		if _, err := oneLine(f.what, f.v, more); err != nil {
			return err
		}
		if len(f.v) > 200 || f.v != strings.TrimSpace(f.v) {
			return usage("%s %q is not usable as a name", f.what, f.v).Hint("%s", more)
		}
	}
	return nil
}

func isKnownOp(op string) bool {
	for _, known := range api.Ops {
		if known == op {
			return true
		}
	}
	return false
}

// finishError makes sure whatever leaves Dispatch is an *api.Error that says what to do
// next. Operations attach their own hints; this is the floor for failures nobody planned.
func finishError(op string, err error) *api.Error {
	e, ok := err.(*api.Error)
	if !ok {
		e = api.Errorf(api.CodeInternal, "%s failed: %v", op, err)
	}
	e.Retryable = e.Code == api.CodeUnavailable
	if len(e.Hints) == 0 {
		switch e.Code {
		case api.CodeUnavailable:
			e.Hint("run the command again; nothing was changed")
		case api.CodeUsage:
			// The two session operations are reached through the hook command.
			if name, isHook := strings.CutPrefix(op, "session_"); isHook {
				e.Hint("see %s", cmd("hook", "session-"+name, "--help"))
			} else {
				e.Hint("see %s", cmd(op, "--help"))
			}
		default:
			e.Hint("nothing was changed; run the command again, and report this message if it repeats")
		}
	}
	return e
}

// panicSite names where a recovered panic was raised: the first frame that is neither
// the runtime nor this function.
func panicSite() string {
	pcs := make([]uintptr, 32)
	n := runtime.Callers(3, pcs)
	frames := runtime.CallersFrames(pcs[:n])
	for {
		f, more := frames.Next()
		if !strings.HasPrefix(f.Function, "runtime.") && f.File != "" {
			return fmt.Sprintf("%s:%d", filepath.Base(f.File), f.Line)
		}
		if !more {
			return "unknown location"
		}
	}
}
