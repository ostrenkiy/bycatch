package core

import (
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

// Rule 2: claim is atomic; any operation by the holder that names the task renews the
// claim; expiry or session end releases it and logs it.

func TestRule2ClaimRecordsHolderAndExpiry(t *testing.T) {
	cases := []struct {
		name string
		ttl  int64 // seconds sent with the claim; 0 means the default
		want time.Duration
	}{
		{"default is eight hours", 0, 8 * time.Hour},
		{"the caller's TTL", 90 * 60, 90 * time.Minute},
		{"one second", 1, time.Second},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			a := w.codex("sess-a")
			id := a.file("work")
			res := ok[api.ClaimResult](a, api.OpClaim, api.ClaimArgs{Task: id, TTLSeconds: c.ttl})
			claim := res.Brief.Task.Claim
			if !res.Claimed || res.Already || claim == nil {
				t.Fatalf("claim result: %+v", res)
			}
			if claim.Session != "sess-a" || claim.Actor != "codex" || !claim.Yours {
				t.Errorf("claim = %+v, want session sess-a, actor codex, yours", claim)
			}
			if !claim.ClaimedAt.Equal(testEpoch) || !claim.ExpiresAt.Equal(testEpoch.Add(c.want)) {
				t.Errorf("claimed at %v until %v, want %v until %v", claim.ClaimedAt, claim.ExpiresAt, testEpoch, testEpoch.Add(c.want))
			}
			if res.Brief.Task.Status != api.StatusActive || res.Brief.Task.State != api.StateActive {
				t.Errorf("status %q, state %q, want active", res.Brief.Task.Status, res.Brief.Task.State)
			}
			got := w.one(`SELECT status, claim_session, claim_actor, claimed_at, claim_ttl, claim_expires FROM task WHERE id = ?`, num(id))
			want := strings.Join([]string{"active", "sess-a", "codex",
				itoa(testEpoch.Unix()), itoa(int64(c.want.Seconds())), itoa(testEpoch.Add(c.want).Unix())}, "|")
			if got != want {
				t.Errorf("stored claim %q, want %q", got, want)
			}
			// Another session sees whose it is, and not as its own.
			if other := w.agent("sess-b").show(id).Task.Claim; other == nil || other.Yours || other.Session != "sess-a" {
				t.Errorf("another session sees claim %+v", other)
			}
		})
	}
	t.Run("a TTL out of range is a usage error", func(t *testing.T) {
		w := newWorld(t)
		a := w.agent("s1")
		id := a.file("work")
		fails(a, api.OpClaim, api.ClaimArgs{Task: id, TTLSeconds: -5}, api.CodeUsage)
		fails(a, api.OpClaim, api.ClaimArgs{Task: id, TTLSeconds: int64((400 * 24 * time.Hour).Seconds())}, api.CodeUsage)
		if got := a.state(id); got != api.StateReady {
			t.Errorf("state after refused claims: %q", got)
		}
	})
}

// Renewal is per task: any operation by the holder that names it, reads included, sets
// the expiry to now plus the claim's own TTL. `add` renews the task it was filed from.
// Nothing is logged.
func TestRule2Renewal(t *testing.T) {
	const ttl = 2 * time.Hour
	cases := []struct {
		name  string
		op    func(w *world, holder *actor, task, other string)
		renew bool
	}{
		{"show by the holder", func(w *world, h *actor, task, _ string) { h.show(task) }, true},
		{"note by the holder", func(w *world, h *actor, task, _ string) { h.note(task, "still at it") }, true},
		{"note without a task, by the holder", func(w *world, h *actor, _, _ string) { h.note("", "still at it") }, true},
		{"update by the holder", func(w *world, h *actor, task, _ string) {
			h.update(api.UpdateArgs{Task: task, AddLabels: []string{"ci"}})
		}, true},
		{"claim again by the holder", func(w *world, h *actor, task, _ string) {
			if res := h.claim(task); !res.Already {
				w.t.Errorf("second claim: Already = false")
			}
		}, true},
		{"add from the task the session holds", func(w *world, h *actor, _, _ string) { h.file("a follow-up") }, true},
		{"add --while the task", func(w *world, h *actor, task, _ string) { h.file("a follow-up", whileOn(task)) }, true},
		{"add that names the task as a blocker", func(w *world, h *actor, task, _ string) { h.file("needs it", blockedBy(task)) }, true},
		{"update of another task that links to it", func(w *world, h *actor, task, other string) {
			h.update(api.UpdateArgs{Task: other, AddRelated: []string{task}})
		}, true},
		{"show of another task by the holder", func(w *world, h *actor, _, other string) { h.show(other) }, false},
		{"ready by the holder", func(w *world, h *actor, _, _ string) { h.ready() }, false},
		{"show by another session", func(w *world, _ *actor, task, _ string) { w.agent("visitor").show(task) }, false},
		{"note by another session", func(w *world, _ *actor, task, _ string) { w.agent("visitor").note(task, "fyi") }, false},
		{"update by another session", func(w *world, _ *actor, task, _ string) {
			w.agent("visitor").update(api.UpdateArgs{Task: task, AddLabels: []string{"ci"}})
		}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			h := w.agent("holder")
			task := h.file("held")
			other := w.agent("filer").file("another task")
			ok[api.ClaimResult](h, api.OpClaim, api.ClaimArgs{Task: task, TTLSeconds: int64(ttl.Seconds())})
			w.advance(time.Hour)
			renewalEvents := func() int {
				return w.count(`SELECT count(*) FROM event WHERE op NOT IN ('add','claim','note','update')`)
			}
			before := renewalEvents()

			c.op(w, h, task, other)

			want := testEpoch.Add(ttl)
			if c.renew {
				want = testEpoch.Add(time.Hour + ttl)
			}
			if got := w.count(`SELECT claim_expires FROM task WHERE id = ?`, num(task)); int64(got) != want.Unix() {
				t.Errorf("expiry %v, want %v", time.Unix(int64(got), 0).UTC(), want)
			}
			// The TTL itself never changes, and no renewal is logged.
			if got := w.count(`SELECT claim_ttl FROM task WHERE id = ?`, num(task)); got != int(ttl.Seconds()) {
				t.Errorf("claim_ttl = %d after the operation", got)
			}
			if after := renewalEvents(); after != before {
				t.Errorf("the operation logged %d events that are not its own", after-before)
			}
			// The holder's next look shows the expiry the store has.
			if got := h.show(task).Task.Claim.ExpiresAt; !got.Equal(testEpoch.Add(time.Hour + ttl)) {
				t.Errorf("show by the holder reports expiry %v", got)
			}
		})
	}
}

// A renewal never shortens a claim, and a result shows the renewed expiry.
func TestRule2RenewalShownInResult(t *testing.T) {
	w := newWorld(t)
	h := w.agent("holder")
	task := h.file("held")
	h.claim(task)
	w.advance(3 * time.Hour)
	res := h.update(api.UpdateArgs{Task: task, AddLabels: []string{"ci"}})
	if got, want := res.Task.Claim.ExpiresAt, testEpoch.Add(3*time.Hour+DefaultClaimTTL); !got.Equal(want) {
		t.Errorf("update result shows expiry %v, want the renewed %v", got, want)
	}
	if got := h.claim(task).Brief.Task.Claim.ExpiresAt; !got.Equal(testEpoch.Add(3*time.Hour + DefaultClaimTTL)) {
		t.Errorf("repeated claim shows expiry %v", got)
	}
}

// The sweep runs at the start of every operation: each expired claim is released, with
// one `expire` event attributed to the tool and carrying the old holder's session.
func TestRule2SweepRunsFirstInEveryOperation(t *testing.T) {
	ops := []struct {
		name string
		run  func(w *world, bystander *actor, spare string)
	}{
		{"ready", func(w *world, b *actor, _ string) { b.ready() }},
		{"show", func(w *world, b *actor, spare string) { b.show(spare) }},
		{"add", func(w *world, b *actor, _ string) { b.file("something new") }},
		{"claim", func(w *world, b *actor, spare string) { b.claim(spare) }},
		{"note", func(w *world, b *actor, spare string) { b.note(spare, "fyi") }},
		{"update", func(w *world, b *actor, spare string) {
			b.update(api.UpdateArgs{Task: spare, AddLabels: []string{"x"}})
		}},
		{"done", func(w *world, b *actor, spare string) { b.done(spare) }},
		{"cancel", func(w *world, b *actor, spare string) { b.cancel(spare, "not needed") }},
		{"ask", func(w *world, b *actor, spare string) { b.ask(spare, "Why?") }},
		{"session end", func(w *world, b *actor, _ string) { b.endSession() }},
		{"an operation that fails", func(w *world, b *actor, _ string) {
			fails(b, api.OpShow, api.ShowArgs{ID: "T-999"}, api.CodeNotFound)
		}},
	}
	for _, o := range ops {
		t.Run(o.name, func(t *testing.T) {
			w := newWorld(t)
			h := w.agent("holder-session")
			task := h.file("held")
			spare := h.file("spare")
			ok[api.ClaimResult](h, api.OpClaim, api.ClaimArgs{Task: task, TTLSeconds: 3600})
			w.advance(time.Hour + time.Second)

			o.run(w, w.agent("bystander"), spare)

			if got := w.one(`SELECT status, claim_session IS NULL, claim_expires IS NULL FROM task WHERE id = ?`, num(task)); got != "open|1|1" {
				t.Errorf("after the sweep the task is %q, want open and unclaimed", got)
			}
			got := w.rows(`SELECT actor, actor_kind, session, summary FROM event WHERE task_id = ? AND op = 'expire'`, num(task))
			want := brand.SystemActor() + "|agent|holder-session|claim by holder-s expired after 1h without a write"
			if len(got) != 1 || got[0] != want {
				t.Errorf("expire events: %q, want one: %q", got, want)
			}
		})
	}
}

// Once swept, a claim stays released: the sweep finds nothing a second time, and the
// former holder's own late write does not bring the claim back.
func TestRule2ExpiredClaimIsNotRevived(t *testing.T) {
	w := newWorld(t)
	h := w.agent("holder")
	task := h.file("held")
	h.claim(task)
	w.advance(DefaultClaimTTL + time.Minute)

	h.note(task, "I am back") // the former holder's own command sweeps its claim first
	if got := h.state(task); got != api.StateReady {
		t.Errorf("state after the former holder's late note: %q, want ready", got)
	}
	for i := 0; i < 3; i++ {
		w.agent("bystander").ready()
	}
	if n := w.eventCount(task, "expire"); n != 1 {
		t.Errorf("%d expire events, want exactly 1", n)
	}
	// The same session can claim it again, and that is logged as an ordinary claim.
	if res := h.claim(task); res.Already || !res.Claimed {
		t.Errorf("claim after expiry: %+v", res)
	}
	if got := w.events(task); !equal(got, []string{"add", "claim", "expire", "note", "claim"}) {
		t.Errorf("events: %v", got)
	}
}

// Release has three forms, each with its reason. A handoff carries the holder's note, a
// plain release writes none (the history line says so), and a session end writes an
// automatic note for a task that got no handoff.
func TestRule2Release(t *testing.T) {
	cases := []struct {
		name      string
		release   func(h *actor, task string)
		reason    string
		summary   string
		notes     []string // kind|auto|body of the task's notes afterwards
		wantNoted bool
	}{
		{"note --handoff", func(h *actor, task string) {
			if res := h.handoff(task, "Reproduced with -count=50."); !res.Released {
				h.w.t.Errorf("handoff: Released = false")
			}
		}, "handoff", "released by holder with a handoff", []string{"handoff|0|Reproduced with -count=50."}, true},
		{"update --release", func(h *actor, task string) {
			if res := h.release(task); !res.Released {
				h.w.t.Errorf("release: Released = false")
			}
		}, "released", "released by holder without a note", nil, false},
		{"session end", func(h *actor, task string) {
			res := h.endSession()
			if len(res.Released) != 1 || res.Released[0].Task != task || res.Released[0].Handoff {
				h.w.t.Errorf("session end released %+v", res.Released)
			}
		}, "session_end", "released at session end by holder, without a handoff", []string{"handoff|1|ended without handoff"}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			h := w.agent("holder")
			task := h.file("held")
			h.claim(task)
			c.release(h, task)

			if got := w.one(`SELECT status, claim_session IS NULL FROM task WHERE id = ?`, num(task)); got != "open|1" {
				t.Errorf("task is %q after the release, want open and unclaimed", got)
			}
			got := w.rows(`SELECT session, json_extract(data, '$.reason'), json_extract(data, '$.holder'), summary
			                 FROM event WHERE task_id = ? AND op = 'release'`, num(task))
			want := "holder|" + c.reason + "|holder|" + c.summary
			if len(got) != 1 || got[0] != want {
				t.Errorf("release events %q, want one: %q", got, want)
			}
			notes := w.rows(`SELECT kind, auto, body FROM note WHERE task_id = ? ORDER BY id`, num(task))
			if !equal(notes, c.notes) {
				t.Errorf("notes %q, want %q", notes, c.notes)
			}
			// The next session's history line tells the three apart.
			hist := w.agent("next").show(task).History
			if len(hist) == 0 || hist[0].Op != "release" || hist[0].Summary != c.summary {
				t.Errorf("history starts with %+v, want the release line %q", hist, c.summary)
			}
			// Released tasks are back in the queue for others.
			if got := w.agent("next").nextID(); got != task {
				t.Errorf("another session's claim --next got %q, want %q", got, task)
			}
		})
	}
}

// Who may release: the holder; a person, any claim; an agent, another session's claim
// only with the name of the person who said to free it. The event records it.
func TestRule2WhoMayRelease(t *testing.T) {
	cases := []struct {
		name    string
		who     func(w *world) *actor
		forWhom string
		refused bool
	}{
		{"the holder", func(w *world) *actor { return w.agent("holder") }, "", false},
		{"a person", func(w *world) *actor { return w.person("maria") }, "", false},
		{"another agent", func(w *world) *actor { return w.agent("other") }, "", true},
		{"another agent, for a person", func(w *world) *actor { return w.agent("other") }, "maria", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			h := w.agent("holder")
			task := h.file("held")
			h.claim(task)
			who := c.who(w)
			args := api.UpdateArgs{Task: task, Release: true, For: c.forWhom}
			if c.refused {
				e := fails(who, api.OpUpdate, args, api.CodeRefused)
				// The step that respects the guard comes before the flag that overrides it.
				if len(e.Hints) != 2 || !contains(e.Hints[0], "claim --next") || !contains(e.Hints[1], "--for NAME") {
					t.Errorf("hints %q, want leaving it first and --for second", e.Hints)
				}
				if got := h.state(task); got != api.StateActive {
					t.Errorf("state after a refused release: %q", got)
				}
				return
			}
			if res := who.update(args); !res.Released || res.Task.State != api.StateReady {
				t.Errorf("release result %+v", res)
			}
			got := w.one(`SELECT session, json_extract(data, '$.holder'), COALESCE(json_extract(data, '$.for'), '')
			                FROM event WHERE task_id = ? AND op = 'release'`, num(task))
			if want := who.meta.Session + "|holder|" + c.forWhom; got != want {
				t.Errorf("release event %q, want %q", got, want)
			}
		})
	}
	t.Run("releasing a task nobody holds changes nothing", func(t *testing.T) {
		w := newWorld(t)
		a := w.agent("s1")
		task := a.file("free")
		if res := a.release(task); res.Released || len(res.Changed) != 0 {
			t.Errorf("release of an unclaimed task: %+v", res)
		}
		if got := w.events(task); !equal(got, []string{"add"}) {
			t.Errorf("events: %v", got)
		}
	})
	t.Run("--for without --release is a usage error", func(t *testing.T) {
		w := newWorld(t)
		a := w.agent("s1")
		task := a.file("free")
		fails(a, api.OpUpdate, api.UpdateArgs{Task: task, For: "maria", AddLabels: []string{"x"}}, api.CodeUsage)
	})
}

// A handoff note on a task the session does not hold is still a note; there is just no
// claim to give back.
func TestRule2HandoffWithoutClaim(t *testing.T) {
	w := newWorld(t)
	a := w.agent("s1")
	task := a.file("work")
	if res := a.handoff(task, "Notes for whoever takes this."); res.Released {
		t.Errorf("Released = true without a claim")
	}
	if n := w.eventCount(task, "release"); n != 0 {
		t.Errorf("%d release events for a handoff without a claim", n)
	}
	// And another session's claim is left alone by someone else's handoff note.
	b := w.agent("s2")
	b.claim(task)
	a.handoff(task, "More notes.")
	if got := b.state(task); got != api.StateActive {
		t.Errorf("state after another session's handoff note: %q", got)
	}
}

// Parking a task on a question and splitting it into children both give the claim back,
// with their own events. Neither is a bounce: the session did not fail.
func TestRule2ParkAndSplitGiveTheClaimBack(t *testing.T) {
	t.Run("park", func(t *testing.T) {
		w := newWorld(t)
		a := w.agent("s1")
		task := a.file("unclear")
		a.claim(task)
		res := a.ask("", "Which way?") // no task named: the one this session holds
		if res.Parked != task || !res.Released || res.Question.Task != task {
			t.Errorf("ask result %+v", res)
		}
		if got := w.one(`SELECT status, claim_session IS NULL FROM task WHERE id = ?`, num(task)); got != "open|1" {
			t.Errorf("parked task is %q", got)
		}
		if got := w.events(task); !equal(got, []string{"add", "claim", "ask", "park"}) {
			t.Errorf("events %v", got)
		}
		if got := a.show(task).Task.Bounces; got != 0 {
			t.Errorf("parking counted as %d bounces", got)
		}
	})
	t.Run("split", func(t *testing.T) {
		w := newWorld(t)
		a := w.agent("s1")
		task := a.file("too big")
		a.claim(task)
		res := a.add(api.AddArgs{Title: "first half", DoneWhen: []string{"works"}, Parent: task})
		if res.Split != task || res.CheckFailed != "" {
			t.Errorf("add result: split %q, check failed %q", res.Split, res.CheckFailed)
		}
		if got := a.state(task); got != api.StateGoal {
			t.Errorf("split task is %q, want goal", got)
		}
		if got := w.events(task); !equal(got, []string{"add", "claim", "split"}) {
			t.Errorf("events %v", got)
		}
		if got := a.show(task).Task.Bounces; got != 0 {
			t.Errorf("splitting counted as %d bounces", got)
		}
		// The session carries on with the child, as the hint says.
		if !contains(strings.Join(res.Hints, "\n"), "claim "+res.Created.ID) {
			t.Errorf("hints %q do not say how to carry on", res.Hints)
		}
		a.claim(res.Created.ID)
	})
}

func itoa(n int64) string {
	var b [20]byte
	i := len(b)
	neg := n < 0
	if neg {
		n = -n
	}
	for {
		i--
		b[i] = byte('0' + n%10)
		if n /= 10; n == 0 {
			break
		}
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}
