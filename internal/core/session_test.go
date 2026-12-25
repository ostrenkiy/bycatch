package core

import (
	"context"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/store"
)

// Session end and resume (DESIGN section 4, rule 2, and section 9).

// inWrite runs fn the way a write operation runs: inside one immediate transaction,
// after the sweep, as the given caller. The session-start operation is added on top of
// this package later; its two rule pieces, renewSession and resume, are tested here.
func (w *world) inWrite(a *actor, fn func(c *opCtx) error) {
	w.t.Helper()
	ctx := context.Background()
	p, err := w.hub.open(ctx, testProject)
	if err != nil {
		w.t.Fatal(err)
	}
	if err := p.st.Write(ctx, func(tx store.Tx) error {
		c := w.hub.newCtx(ctx, p, a.meta, w.now().Unix(), tx, tx)
		if err := c.sweep(); err != nil {
			return err
		}
		return fn(c)
	}); err != nil {
		w.t.Fatal(err)
	}
}

// resume runs the resume step for a session and returns the tasks it took back.
func (a *actor) resume() []string {
	a.w.t.Helper()
	var back []string
	a.w.inWrite(a, func(c *opCtx) error {
		ids, err := c.resume()
		for _, id := range ids {
			back = append(back, ref(id))
		}
		return err
	})
	return back
}

// Session end releases every claim of the session. A task the holder wrote no handoff
// note for during this claim also gets an automatic handoff note.
func TestSessionEndReleasesEveryClaim(t *testing.T) {
	w := newWorld(t)
	a, other := w.agent("sess-a"), w.agent("sess-b")
	handed := a.file("handed off")
	held1 := a.file("held one")
	held2 := a.file("held two")
	theirs := a.file("someone else's")
	for _, id := range []string{handed, held1, held2} {
		ok[api.ClaimResult](a, api.OpClaim, api.ClaimArgs{Task: id, TTLSeconds: 7200})
	}
	other.claim(theirs)
	a.handoff(handed, "Bisected to commit 4e1f; next: revert it.")
	a.note(held1, "half way")

	res := ok[api.SessionEndResult](a, api.OpSessionEnd, api.SessionEndArgs{Reason: "prompt_input_exit"})
	want := []api.ReleasedClaim{{Task: held1}, {Task: held2}}
	if len(res.Released) != 2 || res.Released[0] != want[0] || res.Released[1] != want[1] {
		t.Fatalf("released %+v, want %+v", res.Released, want)
	}
	for _, id := range []string{held1, held2} {
		if got := w.one(`SELECT status, claim_session IS NULL FROM task WHERE id = ?`, num(id)); got != "open|1" {
			t.Errorf("%s is %q after the session ended", id, got)
		}
		ev := w.one(`SELECT json_extract(data, '$.reason'), json_extract(data, '$.hook'), json_extract(data, '$.ttl'), summary
		               FROM event WHERE task_id = ? AND op = 'release'`, num(id))
		if ev != "session_end|prompt_input_exit|7200|released at session end by sess-a, without a handoff" {
			t.Errorf("%s release event %q", id, ev)
		}
		// The automatic note is the newest; it is a handoff, and marked as the tool's.
		notes := a.show(id).Notes
		if len(notes) == 0 || notes[0].Kind != api.NoteHandoff || !notes[0].Auto || notes[0].Body != "ended without handoff" {
			t.Errorf("%s notes %+v, want the automatic handoff note first", id, notes)
		}
		if got := a.show(id).Task.Bounces; got != 1 {
			t.Errorf("%s: a session end counted as %d bounces, want 1", id, got)
		}
	}
	// The automatic note only at session end, and only where no handoff was written: the
	// task that was handed off has the holder's note alone.
	if got := w.rows(`SELECT kind, auto FROM note WHERE task_id = ?`, num(handed)); !equal(got, []string{"handoff|0"}) {
		t.Errorf("notes on the handed-off task: %v", got)
	}
	if n := w.count(`SELECT count(*) FROM note WHERE auto = 1`); n != 2 {
		t.Errorf("%d automatic notes, want 2", n)
	}
	// Another session's claim is untouched.
	if got := other.show(theirs).Task.Claim; got == nil || !got.Yours {
		t.Errorf("another session's claim after the session end: %+v", got)
	}
	// Every note has an event.
	if n := w.count(`SELECT count(*) FROM note n WHERE NOT EXISTS (SELECT 1 FROM event e WHERE e.note_id = n.id)`); n != 0 {
		t.Errorf("%d notes without an event", n)
	}

	// With nothing held the result is an empty list, not a missing one.
	again := ok[api.SessionEndResult](a, api.OpSessionEnd, api.SessionEndArgs{})
	if again.Released == nil || len(again.Released) != 0 {
		t.Errorf("second session end: %+v", again.Released)
	}
}

// "During this claim" is decided by event id: a handoff written under an earlier claim
// does not count for the present one, and one written under the present claim does.
func TestSessionEndHandoffDuringThisClaim(t *testing.T) {
	t.Run("a handoff from an earlier claim", func(t *testing.T) {
		w := newWorld(t)
		a := w.agent("sess-a")
		task := a.file("task")
		a.claim(task)
		a.handoff(task, "first sitting")
		a.claim(task) // back again; the clock has not moved at all
		res := a.endSession()
		if len(res.Released) != 1 || res.Released[0].Handoff {
			t.Errorf("released %+v, want no handoff for this claim", res.Released)
		}
		if got := w.rows(`SELECT kind, auto FROM note WHERE task_id = ? ORDER BY id`, num(task)); !equal(got, []string{"handoff|0", "handoff|1"}) {
			t.Errorf("notes %v, want the automatic note after the earlier handoff", got)
		}
	})
	t.Run("a handoff note written under the present claim", func(t *testing.T) {
		// No operation leaves a claim in place after a handoff note, so the note is
		// placed directly: this is the case the rule guards if that ever changes.
		w := newWorld(t)
		a := w.agent("sess-a")
		task := a.file("task")
		a.claim(task)
		w.exec(`INSERT INTO note(task_id, kind, body, auto, actor, actor_kind, session, created_at)
		        VALUES(?, 'handoff', 'written while holding', 0, 'claude-code', 'agent', 'sess-a', ?)`, num(task), w.now().Unix())
		w.exec(`INSERT INTO event(at, actor, actor_kind, session, op, task_id, note_id, summary)
		        VALUES(?, 'claude-code', 'agent', 'sess-a', 'note', ?, (SELECT max(id) FROM note), 'handoff note by sess-a')`, w.now().Unix(), num(task))
		res := a.endSession()
		if len(res.Released) != 1 || !res.Released[0].Handoff {
			t.Errorf("released %+v, want the handoff recognised", res.Released)
		}
		if n := w.count(`SELECT count(*) FROM note WHERE task_id = ? AND auto = 1`, num(task)); n != 0 {
			t.Errorf("%d automatic notes although a handoff was written", n)
		}
		if got := w.one(`SELECT summary FROM event WHERE task_id = ? AND op = 'release'`, num(task)); got != "released at session end by sess-a, with a handoff" {
			t.Errorf("release summary %q", got)
		}
	})
	t.Run("another session's handoff note does not count", func(t *testing.T) {
		w := newWorld(t)
		a := w.agent("sess-a")
		task := a.file("task")
		a.claim(task)
		w.agent("sess-b").handoff(task, "a note from a bystander")
		if res := a.endSession(); res.Released[0].Handoff {
			t.Errorf("a bystander's handoff note counted as the holder's")
		}
	})
}

// Resume: a session that comes back with the same id takes back each task whose latest
// event is its own release at session end and which is ready now. The claim event says
// resumed, and the release is forgiven.
func TestResumeTakesTasksBack(t *testing.T) {
	cases := []struct {
		name    string
		between func(w *world, a *actor, task string) // what happens between session end and resume
		back    bool
	}{
		{"nothing happened", func(w *world, a *actor, task string) {}, true},
		{"time passed", func(w *world, a *actor, task string) { w.advance(72 * time.Hour) }, true},
		{"another session claimed it", func(w *world, a *actor, task string) { w.agent("other").claim(task) }, false},
		{"another session claimed and released it", func(w *world, a *actor, task string) {
			w.agent("other").claim(task)
			w.agent("other").release(task)
		}, false},
		{"someone wrote a note on it since", func(w *world, a *actor, task string) {
			w.person("maria").note(task, "please wait with this")
		}, false},
		{"it was parked on a question", func(w *world, a *actor, task string) { w.person("maria").ask(task, "Still wanted?") }, false},
		{"it got a blocker", func(w *world, a *actor, task string) { w.person("maria").file("do this first", blocking(task)) }, false},
		{"it was closed", func(w *world, a *actor, task string) { w.agent("other").done(task) }, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			a := w.agent("sess-a")
			task := a.file("task")
			ok[api.ClaimResult](a, api.OpClaim, api.ClaimArgs{Task: task, TTLSeconds: 5400})
			a.endSession()
			c.between(w, a, task)
			before := w.snapshot()

			back := a.resume()
			if !c.back {
				if len(back) != 0 {
					t.Errorf("resume took back %v", back)
				}
				if after := w.snapshot(); after != before {
					t.Errorf("a resume that took nothing back changed the store:\n%s", diffLines(before, after))
				}
				return
			}
			if !equal(back, []string{task}) {
				t.Fatalf("resume took back %v, want [%s]", back, task)
			}
			d := a.show(task).Task
			if d.Claim == nil || !d.Claim.Yours || !d.Claim.ExpiresAt.Equal(w.now().Add(90*time.Minute)) {
				t.Errorf("claim after resume %+v, want this session's, with the old TTL from now", d.Claim)
			}
			if got := w.one(`SELECT json_extract(data, '$.resumed'), json_extract(data, '$.ttl'), summary FROM event
			                  WHERE task_id = ? AND op = 'claim' ORDER BY id DESC LIMIT 1`, num(task)); got != "1|5400|claimed again by sess-a on resume" {
				t.Errorf("claim event %q", got)
			}
			// The session came back: the release no longer counts (rule 6).
			if d.Bounces != 0 {
				t.Errorf("bounces after resume: %d, want the release forgiven", d.Bounces)
			}
			// A second resume finds nothing to do.
			if again := a.resume(); len(again) != 0 {
				t.Errorf("second resume took back %v", again)
			}
		})
	}
	t.Run("only a release at session end, not a handoff or a plain release", func(t *testing.T) {
		w := newWorld(t)
		a := w.agent("sess-a")
		handed, released, ended := a.file("handed"), a.file("released"), a.file("ended")
		for _, id := range []string{handed, released, ended} {
			a.claim(id)
		}
		a.handoff(handed, "done for today")
		a.release(released)
		a.endSession()
		if back := a.resume(); !equal(back, []string{ended}) {
			t.Errorf("resume took back %v, want only [%s]", back, ended)
		}
	})
	t.Run("another session resuming takes nothing", func(t *testing.T) {
		w := newWorld(t)
		a := w.agent("sess-a")
		task := a.file("task")
		a.claim(task)
		a.endSession()
		if back := w.agent("sess-b").resume(); len(back) != 0 {
			t.Errorf("another session's resume took back %v", back)
		}
	})
	t.Run("a goal held for its check keeps the kind of check", func(t *testing.T) {
		w := newWorld(t)
		goal, _ := goalWithChildren(w, "worker")
		checker := w.agent("checker")
		checker.claim(goal)
		checker.endSession()
		if back := checker.resume(); !equal(back, []string{goal}) {
			t.Fatalf("resume took back %v", back)
		}
		// Still a completion check: reopening a child fails it.
		if res := checker.claim(goal); res.Check != api.CheckIndependent {
			t.Errorf("check after resume = %q", res.Check)
		}
	})
	t.Run("an expired claim was not released at session end and is not resumed", func(t *testing.T) {
		w := newWorld(t)
		a := w.agent("sess-a")
		task := a.file("task")
		a.claim(task)
		w.advance(DefaultClaimTTL + time.Hour)
		if res := a.endSession(); len(res.Released) != 0 {
			t.Errorf("session end released %+v; the sweep had released it as expired", res.Released)
		}
		if back := a.resume(); len(back) != 0 {
			t.Errorf("resume took back %v", back)
		}
	})
}

// The session-start hook renews every claim of its session.
func TestRenewSession(t *testing.T) {
	w := newWorld(t)
	a, b := w.agent("sess-a"), w.agent("sess-b")
	one, two, theirs := a.file("one"), a.file("two"), a.file("theirs")
	a.claim(one)
	ok[api.ClaimResult](a, api.OpClaim, api.ClaimArgs{Task: two, TTLSeconds: 3600})
	b.claim(theirs)
	w.advance(30 * time.Minute)
	events := w.count(`SELECT count(*) FROM event`)

	w.inWrite(a, func(c *opCtx) error { return c.renewSession() })

	for id, want := range map[string]time.Duration{one: 30*time.Minute + DefaultClaimTTL, two: 90 * time.Minute, theirs: DefaultClaimTTL} {
		if got := w.count(`SELECT claim_expires FROM task WHERE id = ?`, num(id)); int64(got) != testEpoch.Add(want).Unix() {
			t.Errorf("%s expires at %v, want %v", id, time.Unix(int64(got), 0).UTC(), testEpoch.Add(want))
		}
	}
	if got := w.count(`SELECT count(*) FROM event`); got != events {
		t.Errorf("renewal logged %d events", got-events)
	}
}
