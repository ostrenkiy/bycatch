package core

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/store"
)

// The pieces the remaining operations (groom, digest, prime, session_start, query,
// export) are built from. Each is used by an operation already or tested here.

// A detached operation gets the sweep and then no transaction: it brings its own
// connection, the read-only one. This is how query will run.
func TestDetachedOperationAndQueryConnection(t *testing.T) {
	w := newWorld(t)
	a := w.agent("s1")
	task := a.file("task")
	ok[api.ClaimResult](a, api.OpClaim, api.ClaimArgs{Task: task, TTLSeconds: 60})
	w.advance(time.Hour)

	type args struct {
		SQL string `json:"sql"`
	}
	type result struct {
		Values []string `json:"values"`
	}
	ops["test_query"] = detachedOp(func(c *opCtx, a *args) (*result, error) {
		if c.q != nil || c.tx != nil {
			t.Errorf("a detached operation was given a transaction")
		}
		db, err := c.proj.queryDB(c.ctx)
		if err != nil {
			return nil, err
		}
		res := &result{}
		err = db.Do(c.ctx, func(q store.Queryer) error {
			rows, err := q.QueryContext(c.ctx, a.SQL)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var v string
				if err := rows.Scan(&v); err != nil {
					return err
				}
				res.Values = append(res.Values, v)
			}
			return rows.Err()
		})
		return res, err
	}, nil)
	defer delete(ops, "test_query")

	// The sweep ran before the statement: the expired claim is gone from what it reads.
	got := ok[result](a, "test_query", args{SQL: `SELECT state FROM tasks WHERE id = 1`})
	if !equal(got.Values, []string{api.StateReady}) {
		t.Errorf("the query saw %v, want the task ready after the sweep", got.Values)
	}
	if n := w.eventCount(task, "expire"); n != 1 {
		t.Errorf("%d expire events", n)
	}
	// It reads what the operations commit...
	a.file("another")
	got = ok[result](a, "test_query", args{SQL: `SELECT count(*) FROM tasks`})
	if !equal(got.Values, []string{"2"}) {
		t.Errorf("task count %v", got.Values)
	}
	// ...and cannot write. (The query operation will turn this into a usage error;
	// here it surfaces as the store reported it.)
	_, err := w.hub.Dispatch(context.Background(), testProject, "test_query", a.meta,
		[]byte(`{"sql":"UPDATE task SET title = 'changed' RETURNING title"}`))
	if err == nil || !store.IsReadOnly(errors.Unwrap(err)) && !strings.Contains(err.Error(), "readonly") {
		t.Errorf("a write through the query connection: %v, want it refused as read-only", err)
	}
	if got := w.one(`SELECT title FROM task WHERE id = 1`); got != "task" {
		t.Errorf("title is %q", got)
	}
	// Close closes it with the store.
	if err := w.hub.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
	w.hub = w.newHub()
}

// releasedBy: the tasks a session gave up that nobody has taken since.
func TestReleasedBy(t *testing.T) {
	w := newWorld(t)
	a, b := w.agent("sess-a"), w.agent("sess-b")
	handed, released, ended := a.file("handed off"), a.file("released"), a.file("held at session end")
	taken, closed, freed, back := a.file("taken by another"), a.file("closed since"), a.file("freed by a person"), a.file("claimed again")
	parked := a.file("parked on a question")
	for _, id := range []string{handed, released, taken, closed, freed, back, parked} {
		a.claim(id)
	}
	a.handoff(handed, "stopping")
	a.release(released)
	a.handoff(taken, "stopping")
	a.handoff(closed, "stopping")
	a.handoff(back, "stopping")
	w.person("maria").release(freed)
	a.ask(parked, "Which way?")
	a.claim(ended)
	a.endSession()
	b.claim(taken)
	b.done(closed)
	a.claim(back)

	var got []string
	w.inRead(a, func(c *opCtx) error {
		ids, err := c.releasedBy("sess-a")
		for _, id := range ids {
			got = append(got, ref(id))
		}
		return err
	})
	// Most recently released first. Not listed: tasks someone holds or closed, the
	// claim a person freed (the session did not give that one up), and the parked one
	// (it waits on a question, not on a session).
	if want := []string{ended, released, handed}; !equal(got, want) {
		t.Errorf("released by sess-a: %v, want %v", got, want)
	}
	// Freeing another session's claim is not giving up one's own: the task is not the
	// business of whoever freed it.
	for _, who := range []*actor{b, w.person("maria")} {
		var other []int64
		w.inRead(who, func(c *opCtx) error {
			var err error
			other, err = c.releasedBy(who.meta.Session)
			return err
		})
		if len(other) != 0 {
			t.Errorf("released by %s: %v, want nothing", who.meta.Session, other)
		}
	}
}

func TestLoadersForLaterOperations(t *testing.T) {
	w := newWorld(t)
	a := w.agent("s1")
	task := a.file("Fix flaky login test", withWhy("fails 1 in 10"), withKeywords("auth"), withLabels("ci"), withPaths("internal/auth"), withPriority(1))
	child := a.file("child", withParent(task))
	a.note(task, "first progress")
	a.claim(child)
	a.handoff(child, "the real handoff")
	a.claim(child)
	a.endSession() // an automatic handoff note, newer than the real one
	q1 := a.ask(child, "Which way?").Question.ID
	a.file("blocked by the child", blockedBy(child))
	a.file("also blocked by the child", blockedBy(child))
	q2 := a.ask(task, "And the goal?").Question.ID

	w.inRead(a, func(c *opCtx) error {
		// The newest note an actor wrote, of the kinds asked for: the briefing resumes from it.
		n, err := c.lastActorNote(num(child), api.NoteHandoff, api.NoteProgress)
		if err != nil || n == nil || n.Body != "the real handoff" || n.Auto {
			t.Errorf("last actor note: %+v (%v)", n, err)
		}
		if n, err := c.lastActorNote(num(task), api.NoteHandoff); err != nil || n != nil {
			t.Errorf("last handoff on a task without one: %+v (%v)", n, err)
		}

		// A stored task as the ranker sees it.
		row, err := c.task(num(task))
		if err != nil {
			return err
		}
		d, err := c.draftOf(row)
		if err != nil || d.Title != "Fix flaky login test" || d.Why != "fails 1 in 10" || !equal(d.Keywords, []string{"auth"}) ||
			!equal(d.Labels, []string{"ci"}) || !equal(d.Paths, []string{"internal/auth"}) || d.Exclude != num(task) || d.Parent != 0 {
			t.Errorf("draft %+v (%v)", d, err)
		}

		// Open questions, most blocking first.
		qs, err := c.questions(`q.status = 'open'`)
		if err != nil {
			return err
		}
		mostBlocking(qs)
		// The child's question holds up the child, the two tasks it blocks and the goal;
		// the goal's own question holds up the goal alone.
		if len(qs) != 2 || qs[0].ID != q1 || qs[0].Blocks != 4 || qs[1].ID != q2 || qs[1].Blocks != 1 {
			t.Errorf("questions most blocking first: %+v", qs)
		}

		// The log across tasks.
		evs, err := c.eventsWhere(`op = ? AND at >= ?`, evAsk, w.now().Unix())
		if err != nil || len(evs) != 2 || evs[0].Question != num(q1) || evs[1].api().Question != q2 {
			t.Errorf("ask events: %+v (%v)", evs, err)
		}

		// Summaries keep the order asked for and leave out ids that do not exist.
		sums, err := c.summaries([]int64{num(child), 999, num(task)})
		if err != nil || len(sums) != 2 || sums[0].ID != child || sums[1].ID != task || sums[0].EffectivePriority != 1 {
			t.Errorf("summaries: %+v (%v)", sums, err)
		}

		// The queue: counts and the ready rows in hand-out order, from one pass.
		qu, err := c.queue()
		if err != nil {
			return err
		}
		if qu.Counts != (api.QueueCounts{Waiting: 2, Blocked: 2}) || len(qu.Ready) != 0 {
			t.Errorf("queue %+v", qu)
		}
		if again, _ := c.queue(); again != qu || c.cost.Scans != 1 || c.cost.Urgency != 1 {
			t.Errorf("the queue was computed again: cost %+v", c.cost)
		}
		return nil
	})
}

func TestEachChunkVisitsEveryID(t *testing.T) {
	for _, n := range []int{0, 1, maxInList - 1, maxInList, maxInList + 1, 3*maxInList + 7} {
		ids := make([]int64, n)
		for i := range ids {
			ids[i] = int64(i + 1)
		}
		var seen []int64
		calls := 0
		if err := eachChunk(ids, func(part []int64) error {
			if len(part) == 0 || len(part) > maxInList {
				t.Errorf("n=%d: a chunk of %d ids", n, len(part))
			}
			calls++
			seen = append(seen, part...)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if len(seen) != n || (n > 0 && seen[n-1] != int64(n)) || calls != (n+maxInList-1)/maxInList {
			t.Errorf("n=%d: %d ids seen in %d calls", n, len(seen), calls)
		}
	}
}

// A listing of a whole queue names more tasks than one statement may bind.
func TestReadyWithoutALimitOnALargeStore(t *testing.T) {
	if testing.Short() || raceEnabled {
		t.Skip("seeds a store of 10,000 tasks")
	}
	h, _ := seededHub(t, 1.0)
	res, err := h.Dispatch(context.Background(), testProject, api.OpReady, agentMeta, []byte(`{"limit":1000000}`))
	if err != nil {
		t.Fatal(err)
	}
	var ready api.ReadyResult
	if err := jsonUnmarshal(res, &ready); err != nil {
		t.Fatal(err)
	}
	if len(ready.Tasks) != ready.Total || ready.Total < 3000 {
		t.Errorf("%d rows listed of %d ready", len(ready.Tasks), ready.Total)
	}
	for i := 1; i < len(ready.Tasks); i++ {
		a, b := ready.Tasks[i-1], ready.Tasks[i]
		if a.EffectivePriority > b.EffectivePriority ||
			(a.EffectivePriority == b.EffectivePriority && a.CreatedAt.After(b.CreatedAt)) {
			t.Fatalf("row %d (%s p%d %v) is listed before row %d (%s p%d %v)", i-1, a.ID, a.EffectivePriority, a.CreatedAt, i, b.ID, b.EffectivePriority, b.CreatedAt)
		}
	}
}

// What an operation computed from the task graph is kept for the rest of the operation,
// and forgotten when the operation changes the graph: a result built after a write shows
// the store as the write left it.
func TestGraphCachesAreForgottenOnWrite(t *testing.T) {
	w := newWorld(t)
	a := w.agent("s1")
	parent := a.file("parent", withPriority(2))
	child := a.file("child", withParent(parent), withPriority(3))
	for _, full := range []bool{false, true} {
		w.inWrite(a, func(c *opCtx) error {
			if full {
				// As an operation that lists the queue would: the whole closure is known.
				if _, err := c.queue(); err != nil {
					return err
				}
			}
			before, err := c.summary(num(child))
			if err != nil {
				return err
			}
			if err := c.exec(`UPDATE task SET priority = priority - 1 WHERE id = ?`, num(parent)); err != nil {
				return err
			}
			c.touched()
			after, err := c.summary(num(child))
			if err != nil {
				return err
			}
			if after.EffectivePriority != before.EffectivePriority-1 {
				t.Errorf("full=%v: effective priority %d before the parent became more urgent and %d after",
					full, before.EffectivePriority, after.EffectivePriority)
			}
			q, err := c.queue()
			if err != nil {
				return err
			}
			if len(q.Ready) != 1 || q.Ready[0].Eff != after.EffectivePriority {
				t.Errorf("full=%v: the queue after the write: %+v", full, q.Ready)
			}
			return nil
		})
	}
}
