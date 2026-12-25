package core

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/clock"
	"github.com/ostrenkiy/bycatch/internal/store"
)

// SPEC, done when 6: on a store of 10,000 tasks, prime, ready and claim --next each
// take under 100 ms at the median as whole processes. The process benchmark lives in
// test/bench; this test holds the in-process share of that budget to 30 ms, so that a
// slow query shows up here, next to the query, and not at the end.

const timingBase = 30 * time.Millisecond

// timingLimit is that share on the machine the tests run on. The 30 ms were set on a
// developer's laptop, and a median is a statement about one machine: a shared runner or
// an older machine says in the environment how many times slower it is, and a query
// that got slower by more than that still fails here.
var timingLimit = timingBase * time.Duration(timingFactor())

// timingFactor reads that number, a whole number of at least 1, which it is without one.
func timingFactor() int {
	n, err := strconv.Atoi(os.Getenv(brand.Env("TEST_TIMING_FACTOR")))
	if err != nil || n < 1 {
		return 1
	}
	return n
}

// seededHub builds a store of 10,000 tasks straight in the tables and opens a Hub on it.
func seededHub(t *testing.T, liveFrac float64) (*Hub, string) {
	t.Helper()
	dir := t.TempDir()
	now := testEpoch.Unix()
	st, err := store.Open(context.Background(), store.Path(dir, testProject))
	if err != nil {
		t.Fatal(err)
	}
	seedStore(t, st, seedSpec{Tasks: 10000, LiveFrac: liveFrac, Seed: 7, Now: now})
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	h := NewHub(Options{DataDir: dir, Clock: clock.Fixed(testEpoch), Ranker: &fakeRanker{}})
	t.Cleanup(func() { h.Close() })
	return h, dir
}

// median runs fn n times after one warm-up run and returns the median of the durations
// fn reports. fn times the part that counts with timed, and may prepare outside it.
func median(t *testing.T, n int, fn func(i int) time.Duration) time.Duration {
	t.Helper()
	fn(-1)
	ds := make([]time.Duration, n)
	for i := range ds {
		ds[i] = fn(i)
	}
	sort.Slice(ds, func(i, j int) bool { return ds[i] < ds[j] })
	return ds[n/2]
}

func timed(f func()) time.Duration {
	start := time.Now()
	f()
	return time.Since(start)
}

func TestTimingOnTenThousandTasks(t *testing.T) {
	if testing.Short() || raceEnabled {
		t.Skip("seeds two stores of 10,000 tasks and times single operations; not under -short or the race detector")
	}
	type result struct {
		name string
		d    time.Duration
	}
	for _, c := range []struct {
		name     string
		liveFrac float64
		enforce  bool
	}{
		{"half of the tasks live", 0.5, true},
		{"all tasks live", 1.0, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			h, _ := seededHub(t, c.liveFrac)
			ctx := context.Background()
			run := func(session, op, args string) json.RawMessage {
				res, err := h.Dispatch(ctx, testProject, op, api.Meta{Actor: "codex", Kind: api.KindAgent, Session: session}, json.RawMessage(args))
				if err != nil {
					t.Fatalf("%s: %v", op, err)
				}
				return res
			}
			var costs = map[string]opCost{}
			h.observe = func(op string, cost opCost) {
				if cost.Urgency > 1 || cost.Scans > 1 {
					t.Errorf("%s: %+v", op, cost)
				}
				costs[op] = cost
			}

			var shape api.ReadyResult
			json.Unmarshal(run("probe", api.OpReady, `{}`), &shape)
			if shape.Queue.Ready < 1000 || shape.Queue.Blocked == 0 || shape.Queue.Goals == 0 || shape.Queue.Waiting == 0 || shape.Queue.Active == 0 {
				t.Fatalf("the seeded store is not the shape the test assumes: %+v", shape.Queue)
			}
			live := shape.Queue.Ready + shape.Queue.Active + shape.Queue.Blocked + shape.Queue.Waiting + shape.Queue.Stuck + shape.Queue.Goals + shape.Queue.NoCriteria

			measure := func(withStats string) []result {
				first := shape.Tasks[0].ID
				return []result{
					{"ready", median(t, 15, func(int) time.Duration {
						return timed(func() { run("reader", api.OpReady, `{}`) })
					})},
					{"ready --limit 50", median(t, 9, func(int) time.Duration {
						return timed(func() { run("reader", api.OpReady, `{"limit":50}`) })
					})},
					{"ready --label", median(t, 9, func(int) time.Duration {
						return timed(func() { run("reader", api.OpReady, `{"labels":["auth"]}`) })
					})},
					{"claim --next", median(t, 15, func(i int) time.Duration {
						var res api.ClaimResult
						d := timed(func() {
							json.Unmarshal(run("claimer-"+withStats+strconv.Itoa(i), api.OpClaim, `{"next":true}`), &res)
						})
						if !res.Claimed {
							t.Fatalf("claim --next handed out nothing")
						}
						return d
					})},
					{"claim --next --label", median(t, 9, func(i int) time.Duration {
						return timed(func() {
							run("labelled-"+withStats+strconv.Itoa(i), api.OpClaim, `{"next":true,"labels":["billing"]}`)
						})
					})},
					{"show", median(t, 9, func(int) time.Duration {
						return timed(func() { run("reader", api.OpShow, `{"id":"`+first+`"}`) })
					})},
					{"add", median(t, 9, func(i int) time.Duration {
						return timed(func() {
							run("filer", api.OpAdd, `{"title":"timing task `+withStats+strconv.Itoa(i)+`","done_when":["x"]}`)
						})
					})},
					{"note", median(t, 9, func(int) time.Duration {
						return timed(func() { run("filer", api.OpNote, `{"task":"`+first+`","body":"progress"}`) })
					})},
					{"done", median(t, 9, func(int) time.Duration {
						var res api.ClaimResult
						json.Unmarshal(run("closer", api.OpClaim, `{"next":true}`), &res)
						return timed(func() {
							run("closer", api.OpDone, `{"task":"`+res.Brief.Task.ID+`","outcome":"done","evidence":"seen"}`)
						})
					})},
				}
			}

			report := func(label string, rs []result) {
				var b strings.Builder
				fmt.Fprintf(&b, "10,000 tasks, %d live, %s:", live, label)
				for _, r := range rs {
					fmt.Fprintf(&b, "\n    %-22s %6.2f ms", r.name, float64(r.d.Microseconds())/1000)
				}
				t.Log(b.String())
				if !c.enforce {
					return
				}
				for _, r := range rs {
					if r.name != "ready" && r.name != "claim --next" {
						continue
					}
					if r.d > timingLimit {
						t.Errorf("%s took %v at the median, %s; the in-process limit is %v", r.name, r.d, label, timingLimit)
					}
				}
			}

			// A store without planner statistics, as right after it was created...
			report("no planner statistics", measure("a"))
			// ...and one with true statistics, as after somebody's ANALYZE on this
			// connection: the plans must be good either way.
			p, err := h.open(ctx, testProject)
			if err != nil {
				t.Fatal(err)
			}
			if err := p.st.Write(ctx, func(tx store.Tx) error {
				_, err := tx.ExecContext(ctx, "ANALYZE")
				return err
			}); err != nil {
				t.Fatal(err)
			}
			report("after ANALYZE", measure("b"))

			// claim --next does not scan the store: it evaluated task_urgency once and
			// walked only the head of the queue.
			if got := costs[api.OpClaim]; got.Urgency != 1 || got.Scans != 1 {
				t.Errorf("claim --next cost %+v", got)
			}
			if got := costs[api.OpReady]; got.Urgency != 1 || got.Scans != 1 {
				t.Errorf("ready cost %+v", got)
			}
		})
	}
}

// claim --next reads the head of the queue, not the queue: on a store with thousands of
// ready tasks its first chunk is all it fetches.
func TestClaimNextDoesNotScanTheStore(t *testing.T) {
	if testing.Short() || raceEnabled {
		t.Skip("seeds a store of 10,000 tasks")
	}
	h, _ := seededHub(t, 1.0)
	ctx := context.Background()
	p, err := h.open(ctx, testProject)
	if err != nil {
		t.Fatal(err)
	}
	var open, read int
	err = p.st.Read(ctx, func(q store.Queryer) error {
		c := h.newCtx(ctx, p, api.Meta{Actor: "codex", Kind: api.KindAgent, Session: "s"}, testEpoch.Unix(), q, nil)
		if err := q.QueryRowContext(ctx, `SELECT count(*) FROM task WHERE status = 'open'`).Scan(&open); err != nil {
			return err
		}
		w, err := c.newWalk()
		if err != nil {
			return err
		}
		if _, more, err := w.next(); err != nil || !more {
			return fmt.Errorf("the walk found nothing: %v", err)
		}
		c2 := w.counts
		read = c2.Ready + c2.Blocked + c2.Waiting + c2.Stuck + c2.Goals + c2.NoCriteria
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if read > 64 || open < 5000 {
		t.Errorf("the walk read the state of %d of %d open tasks to find the head of the queue; it should stop within its first chunk of 64", read, open)
	}
}
