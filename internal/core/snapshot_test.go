package core

import (
	"context"
	"encoding/json"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
)

// DESIGN section 2: "An operation that only reads runs its statements in one read
// transaction so it sees one snapshot." prime, groom, digest and export each put their
// result together from many statements; query runs one, on a connection of its own.
// While other sessions file, claim and close tasks, in this process and through a second
// Hub as another process would, every result must be one that some moment of the store
// could have produced.
func TestLaterReadsSeeOneSnapshotUnderWrites(t *testing.T) {
	w := newWorld(t)
	for i := 0; i < 30; i++ {
		w.agent("setup").file("task " + strconv.Itoa(i))
	}
	other := w.newHub()
	defer other.Close()
	ctx := context.Background()

	// run dispatches without the harness: the test's own goroutine is the only one that
	// may stop the test.
	run := func(h *Hub, meta api.Meta, op string, args any, into any) bool {
		raw, err := json.Marshal(args)
		if err != nil {
			t.Error(err)
			return false
		}
		res, err := h.Dispatch(ctx, testProject, op, meta, raw)
		if err != nil {
			t.Errorf("%s by %s: %v", op, meta.Session, err)
			return false
		}
		if err := json.Unmarshal(res, into); err != nil {
			t.Errorf("%s result: %v", op, err)
			return false
		}
		return true
	}

	rounds := 40
	if testing.Short() {
		rounds = 15
	}
	var writers, readers sync.WaitGroup
	var done atomic.Bool
	for i := 0; i < 4; i++ {
		writers.Add(1)
		go func() {
			defer writers.Done()
			h := w.hub
			if i%2 == 1 {
				h = other
			}
			meta := api.Meta{Actor: "codex", Kind: api.KindAgent, Session: "writer-" + strconv.Itoa(i)}
			for n := 0; n < rounds; n++ {
				var added api.AddResult
				run(h, meta, api.OpAdd, api.AddArgs{Title: "work " + strconv.Itoa(i) + "/" + strconv.Itoa(n), DoneWhen: []string{"x"}}, &added)
				var claimed api.ClaimResult
				if !run(h, meta, api.OpClaim, api.ClaimArgs{Next: true}, &claimed) || !claimed.Claimed {
					continue
				}
				id := claimed.Brief.Task.ID
				var note api.NoteResult
				run(h, meta, api.OpNote, api.NoteArgs{Task: id, Body: "working"}, &note)
				if n%3 == 0 {
					run(h, meta, api.OpNote, api.NoteArgs{Task: id, Kind: api.NoteHandoff, Body: "over to you"}, &note)
				} else {
					var closed api.DoneResult
					run(h, meta, api.OpDone, api.DoneArgs{Task: id, Outcome: "done", Evidence: "seen"}, &closed)
				}
			}
		}()
	}

	var exports, primes atomic.Int64
	reader := func(h *Hub, name string) {
		defer readers.Done()
		meta := api.Meta{Actor: "claude-code", Kind: api.KindAgent, Session: name}
		for !done.Load() {
			// export: every task has its add event, every event belongs to a task that
			// is there, and a task's status agrees with what its own log last said.
			var ex api.ExportResult
			if run(h, meta, api.OpExport, api.ExportArgs{}, &ex) {
				exports.Add(1)
				added := map[string]bool{}
				last := map[string]string{}
				for _, e := range ex.Events {
					if e.Task == "" {
						continue
					}
					if n := num(e.Task); n > int64(len(ex.Tasks)) {
						t.Errorf("export: event %d is about %s, and the export has %d tasks", e.ID, e.Task, len(ex.Tasks))
					}
					switch e.Op {
					case evAdd:
						added[e.Task] = true
					case evClaim, evRelease, evDone:
						last[e.Task] = e.Op
					}
				}
				for _, task := range ex.Tasks {
					if !added[task.ID] {
						t.Errorf("export: %s has no add event", task.ID)
					}
					want := map[string]string{"": api.StatusOpen, evClaim: api.StatusActive, evRelease: api.StatusOpen, evDone: api.StatusDone}[last[task.ID]]
					if task.Status != want {
						t.Errorf("export: %s is %s, and its log last said %q", task.ID, task.Status, last[task.ID])
					}
				}
			}
			// prime: the total, the counts and the list are of one pass.
			var p api.PrimeResult
			if run(h, meta, api.OpPrime, api.PrimeArgs{Limit: 1000, MaxTokens: 1 << 30}, &p) {
				primes.Add(1)
				if p.ReadyTotal != p.Queue.Ready || len(p.Ready) != p.ReadyTotal {
					t.Errorf("prime: %d ready listed, total %d, queue %+v", len(p.Ready), p.ReadyTotal, p.Queue)
				}
				for _, s := range p.Ready {
					if s.State != api.StateReady || s.Claim != nil {
						t.Errorf("prime lists %s as ready: state %s, claim %+v", s.ID, s.State, s.Claim)
					}
				}
			}
			// digest and groom: internally consistent, and never an error.
			var d api.DigestResult
			if run(h, meta, api.OpDigest, api.DigestArgs{Limit: 100000}, &d) {
				if len(d.Done) != d.DoneTotal {
					t.Errorf("digest: %d done listed of %d", len(d.Done), d.DoneTotal)
				}
				for _, s := range d.Done {
					if s.Status != api.StatusDone || s.Outcome == "" {
						t.Errorf("digest lists %s as done: %+v", s.ID, s)
					}
				}
			}
			var g api.GroomResult
			run(h, meta, api.OpGroom, api.GroomArgs{}, &g)
			// query: one statement, one snapshot: as many tasks as add events.
			var q api.QueryResult
			if run(h, meta, api.OpQuery, api.QueryArgs{SQL: `SELECT (SELECT count(*) FROM tasks), (SELECT count(*) FROM events WHERE op = 'add')`}, &q) {
				if len(q.Rows) != 1 || q.Rows[0][0] != q.Rows[0][1] {
					t.Errorf("query: %v tasks and %v add events in one statement", q.Rows[0][0], q.Rows[0][1])
				}
			}
		}
	}
	readers.Add(3)
	go reader(w.hub, "reader-1")
	go reader(other, "reader-2")
	go reader(w.hub, "reader-3")

	writers.Wait()
	done.Store(true)
	readers.Wait()
	if exports.Load() < 3 || primes.Load() < 3 {
		t.Errorf("only %d exports and %d briefings ran beside the writers", exports.Load(), primes.Load())
	}
	checkInvariants(t, w)
	checkAgainstViews(t, w, "after the readers and writers")
}
