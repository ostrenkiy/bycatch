package core

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/clock"
	"github.com/ostrenkiy/bycatch/internal/seed"
	"github.com/ostrenkiy/bycatch/internal/store"
)

// SPEC, done when 6: on a store of 10,000 tasks, prime, ready and claim --next each take
// under 100 ms at the median as whole processes. The process benchmark is in test/bench;
// this test holds the in-process share of that budget to 30 ms on the backlog
// internal/seed writes, half of it live, and prints the numbers for a backlog where
// every task is live. A query that scans where it should seek shows up here first.
func TestTimingOnASeededStore(t *testing.T) {
	if testing.Short() || raceEnabled {
		t.Skip("seeds two stores of 10,000 tasks and times single operations; not under -short or the race detector")
	}
	type result struct {
		name string
		d    time.Duration
	}
	for _, c := range []struct {
		name    string
		share   float64
		enforce bool
	}{
		{"half of the tasks live", 0.5, true},
		{"all tasks live", 1.0, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx := context.Background()
			dir := t.TempDir()
			began := time.Now()
			if err := seed.Fill(ctx, dir, testProject, seed.Options{Tasks: 10000, LiveShare: c.share, Seed: 7, Now: testEpoch}); err != nil {
				t.Fatal(err)
			}
			filled := time.Since(began)
			h := NewHub(Options{DataDir: dir, Clock: clock.Fixed(testEpoch), Ranker: &fakeRanker{}})
			t.Cleanup(func() { h.Close() })
			costs := map[string]opCost{}
			h.observe = func(op string, cost opCost) {
				if cost.Urgency > 1 || cost.Scans > 1 {
					t.Errorf("%s: %+v", op, cost)
				}
				costs[op] = cost
			}
			run := func(meta api.Meta, op, args string) json.RawMessage {
				res, err := h.Dispatch(ctx, testProject, op, meta, json.RawMessage(args))
				if err != nil {
					t.Fatalf("%s: %v", op, err)
				}
				return res
			}
			visitor := api.Meta{Actor: "codex", Kind: api.KindAgent, Session: "visitor"}

			var shape api.ReadyResult
			json.Unmarshal(run(visitor, api.OpReady, `{}`), &shape)
			q := shape.Queue
			live := q.Ready + q.Active + q.Blocked + q.Waiting + q.Stuck + q.Goals + q.NoCriteria
			if q.Ready < 3000 || q.Active < 100 || q.Blocked == 0 || q.Goals == 0 || q.Waiting == 0 || q.Stuck == 0 || q.NoCriteria == 0 {
				t.Fatalf("the seeded store is not the shape the test assumes: %+v", q)
			}
			// A session that holds seeded claims, and has given some tasks up.
			p, err := h.open(ctx, testProject)
			if err != nil {
				t.Fatal(err)
			}
			var holder api.Meta
			holder.Kind = api.KindAgent
			if err := p.st.Peek(ctx, `SELECT claim_session, claim_actor FROM task WHERE status = 'active'
			       GROUP BY claim_session ORDER BY count(*) DESC, claim_session LIMIT 1`).Scan(&holder.Session, &holder.Actor); err != nil {
				t.Fatal(err)
			}
			var theirs api.PrimeResult
			json.Unmarshal(run(holder, api.OpPrime, `{}`), &theirs)
			if len(theirs.Claims) < 3 || theirs.GroomFindings == 0 || theirs.QuestionsOpen == 0 {
				t.Fatalf("prime for a seeded holder: %d claims, %d findings, %d questions", len(theirs.Claims), theirs.GroomFindings, theirs.QuestionsOpen)
			}

			measure := func(tag string) []result {
				return []result{
					{"prime", median(t, 15, func(int) time.Duration {
						return timed(func() { run(visitor, api.OpPrime, `{}`) })
					})},
					{"prime, with claims", median(t, 15, func(int) time.Duration {
						return timed(func() { run(holder, api.OpPrime, `{}`) })
					})},
					{"session_start", median(t, 9, func(int) time.Duration {
						return timed(func() { run(holder, api.OpSessionStart, `{"source":"resume"}`) })
					})},
					{"ready", median(t, 15, func(int) time.Duration {
						return timed(func() { run(visitor, api.OpReady, `{}`) })
					})},
					{"claim --next", median(t, 15, func(i int) time.Duration {
						var res api.ClaimResult
						meta := api.Meta{Actor: "codex", Kind: api.KindAgent, Session: "claimer-" + tag + strconv.Itoa(i)}
						d := timed(func() { json.Unmarshal(run(meta, api.OpClaim, `{"next":true}`), &res) })
						if !res.Claimed {
							t.Fatalf("claim --next handed out nothing")
						}
						return d
					})},
					{"groom", median(t, 9, func(int) time.Duration {
						return timed(func() { run(visitor, api.OpGroom, `{}`) })
					})},
					{"digest", median(t, 9, func(int) time.Duration {
						return timed(func() { run(visitor, api.OpDigest, `{}`) })
					})},
					{"show", median(t, 9, func(int) time.Duration {
						return timed(func() { run(visitor, api.OpShow, `{"id":"`+shape.Tasks[0].ID+`"}`) })
					})},
					{"query, 50 rows of tasks", median(t, 5, func(int) time.Duration {
						return timed(func() { run(visitor, api.OpQuery, `{"sql":"SELECT ref, state, title FROM tasks ORDER BY id DESC"}`) })
					})},
					{"export", median(t, 3, func(int) time.Duration {
						return timed(func() { run(visitor, api.OpExport, `{}`) })
					})},
				}
			}
			report := func(label string, rs []result) {
				var b strings.Builder
				fmt.Fprintf(&b, "10,000 tasks from seed.Fill (%.0f ms), %d live, %s:", float64(filled.Microseconds())/1000, live, label)
				for _, r := range rs {
					fmt.Fprintf(&b, "\n    %-24s %7.2f ms", r.name, float64(r.d.Microseconds())/1000)
				}
				t.Log(b.String())
				if !c.enforce {
					return
				}
				for _, r := range rs {
					switch r.name {
					case "prime", "prime, with claims", "ready", "claim --next":
						if r.d > timingLimit {
							t.Errorf("%s took %v at the median, %s; the in-process limit is %v", r.name, r.d, label, timingLimit)
						}
					}
				}
			}

			// As Fill leaves it: without planner statistics, which the store never
			// gathers. Then with true statistics, as after somebody's ANALYZE on this
			// connection: the plans must be good either way.
			report("as seeded", measure("a"))
			if err := p.st.Write(ctx, func(tx store.Tx) error {
				_, err := tx.ExecContext(ctx, "ANALYZE")
				return err
			}); err != nil {
				t.Fatal(err)
			}
			report("after ANALYZE", measure("b"))

			for _, op := range []string{api.OpPrime, api.OpReady, api.OpClaim, api.OpSessionStart} {
				if got := costs[op]; got.Urgency != 1 || got.Scans != 1 {
					t.Errorf("%s cost %+v, want one evaluation of the urgency closure and one pass", op, got)
				}
			}
		})
	}
}
