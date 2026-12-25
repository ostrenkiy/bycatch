package scenario

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/bintest"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

// Scenario 1 of docs/SPEC.md, "Handoff across sessions":
//
//	Session A claims a task, writes a handoff note and ends. Session B runs bycatch prime,
//	then bycatch claim --next, and gets the task with A's note, the goal it belongs to and
//	matching lessons in one bycatch show. If A dies without a note, the claim expires, the
//	task returns to the queue and the log says why.
//
// The sessions are harness sessions: their commands carry only what Claude Code and
// Codex set, and their hooks run as `hook session-start|session-end --harness NAME`
// with the JSON a harness sends on stdin (DESIGN section 9).
//
//	TestS1HandoffAcrossSessions             the first two sentences
//	TestS1ClaimOfADeadSessionExpires        the third sentence
//	TestS1LiveSessionKeepsItsClaim          its other side: what counts as a sign of life
//	TestS1SessionEndWithoutHandoff          a session that ends, through its hook, without a handoff
//	TestS1ResumedSessionTakesItsTasksBack   a session that comes back under the same id
//	TestS1HandedOffTaskIsNotTakenBack       a handoff stands: neither claim --next nor a resume undoes it
//	TestS1HandoffCoversOnlyTheClaimItEnded  a later claim that ends without a word gets "ended without handoff"

// Session ids in the form the harnesses give theirs.
const (
	s1SessionA = "7d3a1c9e-52b4-4f0a-9c1d-3e5f7a9b1c2d"
	s1SessionB = "019b2f40-1a2b-7c3d-8e4f-5a6b7c8d9e0f"
)

// The backlog every test starts from, in the words of the transcript in DESIGN section 7.
const (
	s1GoalTitle  = "Stabilise CI"
	s1GoalDone   = "main is green 20 runs in a row"
	s1TaskTitle  = "Fix flaky login test"
	s1TaskWhy    = "Fails about 1 run in 10 on CI; blocks merges."
	s1TaskDone1  = "passes 50 consecutive local runs"
	s1TaskDone2  = "root cause noted"
	s1DocsTitle  = "Document the export flag"
	s1LessonText = "tests share a package-level clock; reset it in TestMain"

	s1Progress = "bisected to commit 4e1f"
	// A handoff as a session writes one: several lines, longer than the 300 characters
	// to which a tight budget cuts other notes.
	s1HandoffHead = "Reproduced with -count=50; suspect shared clock in auth_test.go."
	s1HandoffTail = "Next: reset the clock in TestMain, rerun 50 times, then note the root cause."
	s1Handoff     = s1HandoffHead + "\n" +
		"- fails about 1 run in 12, always in TestLoginRefresh, on the token expiry assertion\n" +
		"- turning t.Parallel() off makes no difference; running the test alone never fails\n" +
		"- not tried yet: resetting the package-level clock in TestMain\n" +
		s1HandoffTail
)

func TestS1HandoffAcrossSessions(t *testing.T) {
	bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
		bl := s1Seed(t, w)
		a := s1ClaudeCode(w, s1SessionA)
		b := s1Codex(w, s1SessionB)

		// "Session A claims a task, ..."
		a.start(t, "startup")
		claim := a.Run("claim", "--next").OK().Stdout
		// In the shape of DESIGN section 7: `claimed T-41, yours until 22:10 UTC (8h)`,
		// then the "same body as: bycatch show T-41".
		first, body, _ := strings.Cut(claim, "\n")
		if !strings.HasPrefix(first, "claimed "+bl.task+", yours until ") || !strings.HasSuffix(first, " UTC (8h)") {
			t.Errorf("claim --next should start with \"claimed %s, yours until HH:MM UTC (8h)\":\n%s", bl.task, claim)
		}
		if shown := a.Run("show", bl.task).OK().Stdout; body != shown {
			t.Errorf("claim should print the brief that show prints.\n--- claim, after its first line\n%s--- show\n%s", body, shown)
		}
		if cl := s1Show(t, a.Actor, bl.task).Task.Claim; cl == nil || !cl.Yours || cl.Session != a.id {
			t.Fatalf("after claim --next session A should hold %s: %+v", bl.task, cl)
		}

		// It works for an hour and notes where it got to. No task is named: the note
		// goes to the one task the session holds.
		w.Advance(time.Hour)
		a.Run("note", s1Progress).OK()

		// "... writes a handoff note ..."
		w.Advance(2 * time.Hour)
		var noted api.NoteResult
		a.JSON(&noted, "note", bl.task, "--handoff", s1Handoff).OK()
		handedAt := w.Now()
		// DECISIONS: "note --handoff gives the claim back. A handoff means the session
		// has stopped".
		if noted.Task != bl.task || noted.Kind != api.NoteHandoff || !noted.Released {
			t.Errorf("the handoff should be a note on %s that gives the claim back: %+v", bl.task, noted)
		}

		// "... and ends." Its harness runs the session-end hook. The task was handed
		// off already, so there is nothing left for the hook to give back.
		a.end(t, "prompt_input_exit")
		if got := s1ReadyIDs(t, bl.ana); !slices.Equal(got, []string{bl.task, bl.docs}) {
			t.Fatalf("after the handoff the ready queue is %v, want %v", got, []string{bl.task, bl.docs})
		}

		// "Session B runs bycatch prime, ..." Two hours later, another harness, another worktree.
		w.Advance(2 * time.Hour)
		before := s1Prime(t, b)
		if len(before.Claims) != 0 || before.ReadyTotal != 2 || len(before.Ready) != 2 || before.Ready[0].ID != bl.task {
			t.Errorf("prime should show session B no claims and %s at the top of 2 ready tasks: claims %+v, ready %+v of %d",
				bl.task, before.Claims, before.Ready, before.ReadyTotal)
		}
		if text := b.Run("prime").OK().Stdout; !s1ListsTask(text, bl.task, "p1", s1TaskTitle) {
			t.Errorf("the text of prime should list %s as ready for session B:\n%s", bl.task, text)
		}

		// "... then bycatch claim --next, and gets the task with A's note, the goal it belongs
		// to and matching lessons ..."
		var got api.ClaimResult
		b.JSON(&got, "claim", "--next").OK()
		if !got.Claimed || got.Brief == nil || got.Brief.Task.ID != bl.task {
			t.Fatalf("claim --next should hand session B the task A handed off, %s: %+v", bl.task, got)
		}
		s1CheckHandedOff(t, "the brief of claim --next", got.Brief, bl, a, b, handedAt)

		// "... in one bycatch show."
		shown := s1Show(t, b.Actor, bl.task)
		s1CheckHandedOff(t, "show", shown, bl, a, b, handedAt)
		if c, s := s1JSON(t, got.Brief), s1JSON(t, shown); c != s {
			t.Errorf("claim should return the brief that show returns.\n--- claim\n%s\n--- show\n%s", c, s)
		}

		// The same show as text, in the shape of DESIGN section 7:
		//
		//	T-41  p1  "Fix flaky login test"   active, yours
		//	goal     T-12 "Stabilise CI" — done when: main is green 20 runs in a row
		//	why      Fails about 1 run in 10 on CI; blocks merges.
		//	done when
		//	  1. passes 50 consecutive local runs
		//	  2. root cause noted
		//	handoff  b7c1, 2h ago: Reproduced with -count=50; suspect shared clock in auth_test.go.
		//	notes    progress a3f2 5h ago: bisected to commit 4e1f
		//	lessons  L-3 gotcha: tests share a package-level clock; reset it in TestMain
		//	history  released by b7c1 with a handoff 2h ago · claimed by b7c1 5h ago
		text := b.Run("show", bl.task).OK().Stdout
		head, _, _ := strings.Cut(text, "\n")
		if !strings.HasPrefix(head, bl.task+`  p1  "`+s1TaskTitle+`"`) || !strings.Contains(head, "active, yours") {
			t.Errorf("show should start with the task line, `%s  p1  \"%s\"   active, yours`:\n%s", bl.task, s1TaskTitle, text)
		}
		if !strings.Contains(text, "\ndone when\n  1. "+s1TaskDone1+"\n  2. "+s1TaskDone2+"\n") {
			t.Errorf("show should list the criteria, numbered, under \"done when\":\n%s", text)
		}
		for _, line := range []struct {
			label string
			holds []string
		}{
			{"goal", []string{bl.goal + ` "` + s1GoalTitle + `"`, "done when: " + s1GoalDone}},
			{"why", []string{s1TaskWhy}},
			{"handoff", []string{s1Short(a.id), "2h ago: " + s1HandoffHead}},
			{"notes", []string{"progress " + s1Short(a.id), "4h ago: " + s1Progress}},
			{"lessons", []string{bl.lesson + " gotcha: " + s1LessonText}},
			{"history", []string{"released by " + s1Short(a.id), "with a handoff 2h ago", "claimed by " + s1Short(a.id), "5h ago"}},
		} {
			have := s1Labelled(text, line.label)
			for _, part := range line.holds {
				if !strings.Contains(have, part) {
					t.Errorf("show: the %q line should hold %q, but it reads %q\n%s", line.label, part, have, text)
				}
			}
		}
		if !strings.Contains(text, s1HandoffTail) {
			t.Errorf("show should print the handoff note to its last line:\n%s", text)
		}

		// "show: the full brief for one task, within a token budget". However small the
		// budget, what session B resumes from stays whole. DESIGN section 5: "Never cut:
		// the title, done-when, questions with their answers, and the latest handoff note
		// an actor wrote."
		var tight api.ShowResult
		b.JSON(&tight, "show", bl.task, "--max-tokens", "25").OK()
		if tight.Brief == nil || tight.Brief.Omitted == nil {
			t.Fatalf("a brief asked to fit 25 tokens should say what it left out: %+v", tight.Brief)
		}
		if br := tight.Brief; br.Task.Title != s1TaskTitle || len(br.Task.DoneWhen) != 2 || br.Task.DoneWhen[0].Text != s1TaskDone1 || br.Task.DoneWhen[1].Text != s1TaskDone2 {
			t.Errorf("a tight budget cut the title or the criteria: %q, %+v", br.Task.Title, br.Task.DoneWhen)
		}
		if n := s1Note(tight.Brief.Notes, api.NoteHandoff); n == nil || n.Body != s1Handoff || n.Cut {
			t.Errorf("a tight budget cut A's handoff note: %+v", n)
		}
		// The goal and the lesson are not among what the budget's cut order lets go
		// either: of the goal only its why, of lessons only those beyond three.
		if g := tight.Brief.Goals; len(g) != 1 || g[0].ID != bl.goal || len(g[0].DoneWhen) != 1 || g[0].DoneWhen[0].Text != s1GoalDone {
			t.Errorf("a tight budget dropped the goal or its done-when: %+v", g)
		}
		if ids := s1LessonIDs(tight.Brief.Lessons); !slices.Equal(ids, []string{bl.lesson}) {
			t.Errorf("a tight budget leaves the lessons %v, want [%s]", ids, bl.lesson)
		}

		// From now on the briefing of session B carries the task with A's note, and the
		// lesson that matches it. SPEC, "Lesson": "show and prime surface the few that
		// match the task at hand."
		after := s1Prime(t, b)
		if len(after.Claims) != 1 || after.Claims[0].Task.ID != bl.task {
			t.Fatalf("prime should list %s as the one claim of session B: %+v", bl.task, after.Claims)
		}
		if n := after.Claims[0].LastNote; n == nil || n.Kind != api.NoteHandoff || n.Body != s1Handoff || n.Session != a.id {
			t.Errorf("prime should show the claim with A's handoff note: %+v", n)
		}
		if ids := s1LessonIDs(after.Lessons); !slices.Equal(ids, []string{bl.lesson}) {
			t.Errorf("prime lists the lessons %v, want the one that matches the claim, [%s]", ids, bl.lesson)
		}

		// The log of the task, through the documented events view: every step, under
		// the harness and the session that took it, and nothing else. The session end
		// after the handoff released nothing and logged nothing.
		want := []string{
			s1Entry("add", "ana", bl.filer),
			s1Entry("claim", a.harness, a.id),
			s1Entry("note", a.harness, a.id),
			s1Entry("note", a.harness, a.id),
			s1Entry("release", a.harness, a.id),
			s1Entry("claim", b.harness, b.id),
		}
		if got := s1Entries(s1Log(t, bl.ana, bl.task)); !slices.Equal(got, want) {
			t.Errorf("the log of %s is\n  %s\nwant\n  %s", bl.task, strings.Join(got, "\n  "), strings.Join(want, "\n  "))
		}
	})
}

// "If A dies without a note, the claim expires, the task returns to the queue and the
// log says why."
func TestS1ClaimOfADeadSessionExpires(t *testing.T) {
	bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
		bl := s1Seed(t, w)
		a := s1Codex(w, s1SessionA)
		b := s1ClaudeCode(w, s1SessionB)

		// Session A claims the task.
		taken := s1Next(t, a)
		if taken.Brief.Task.ID != bl.task {
			t.Fatalf("claim --next handed out %s, want %s", taken.Brief.Task.ID, bl.task)
		}
		// DESIGN section 4, rule 2: "Default TTL: 8 hours."
		if cl := taken.Brief.Task.Claim; cl == nil || !cl.ClaimedAt.Equal(w.Now()) || cl.ExpiresAt.Sub(cl.ClaimedAt) != 8*time.Hour {
			t.Fatalf("the claim should run from now for 8 hours: %+v", cl)
		}

		// Then it dies: no handoff note, and no session-end hook either. DESIGN section
		// 9: "Neither end hook runs on a crash or a kill [...] which is why claims expire".

		// A minute before the claim runs out the task is still A's, and nobody else
		// gets it.
		w.Advance(8*time.Hour - time.Minute)
		if held := s1Show(t, bl.ana, bl.task).Task; held.State != api.StateActive || held.Claim == nil || held.Claim.Session != a.id {
			t.Errorf("a minute before its claim runs out the task should still be held by session A: state %q, claim %+v", held.State, held.Claim)
		}
		if got := s1ReadyIDs(t, bl.ana); !slices.Equal(got, []string{bl.docs}) {
			t.Errorf("a minute before the claim runs out the ready queue is %v, want only %s", got, bl.docs)
		}
		refused := b.JSON(nil, "claim", bl.task).Exit(api.ExitConflict)
		if e := refused.Err(); e == nil || e.Code != api.CodeConflict || !strings.Contains(e.Message, s1Short(a.id)) || len(e.Hints) == 0 {
			t.Errorf("claiming a held task should fail as a conflict that names the holding session and says what to do: %+v", e)
		}

		// "... the claim expires, the task returns to the queue ..."
		w.Advance(2 * time.Minute)
		if got := s1ReadyIDs(t, bl.ana); !slices.Equal(got, []string{bl.task, bl.docs}) {
			t.Fatalf("a minute after the claim ran out the ready queue is %v, want %v", got, []string{bl.task, bl.docs})
		}
		back := s1Show(t, bl.ana, bl.task)
		if back.Task.Status != api.StatusOpen || back.Task.State != api.StateReady || back.Task.Claim != nil {
			t.Errorf("the task should be open, ready and unclaimed: status %q, state %q, claim %+v", back.Task.Status, back.Task.State, back.Task.Claim)
		}

		// "... and the log says why." First where a session looks: the history in show.
		// DESIGN section 4, rule 2: "event expire attributed to actor Bycatch with the old
		// holder's session, summary "claim by <session> expired after <ttl> without a
		// write"".
		if len(back.History) == 0 {
			t.Fatalf("show %s has no history", bl.task)
		}
		why := back.History[0]
		if why.Op != "expire" || why.Actor != brand.Name || why.Session != a.id {
			t.Errorf("the newest history entry should be the expiry, by %s, of session A's claim: %+v", brand.Name, why)
		}
		if !strings.Contains(why.Summary, "claim by "+s1Short(a.id)) || !strings.Contains(why.Summary, "expired after 8h without a write") {
			t.Errorf("the history should say why the task came back, got %q", why.Summary)
		}
		// A session reads show as text. DESIGN section 6: the summary is what "show's
		// history, the events view and export all print as it is".
		shown := bl.ana.Run("show", bl.task).OK().Stdout
		if line := s1Labelled(shown, "history"); !strings.HasPrefix(line, why.Summary+" ") {
			t.Errorf("the history line of show should start with why the task came back, %q:\n%s", why.Summary, shown)
		}
		var dump api.ExportResult
		bl.ana.JSON(&dump, "export").OK()
		if last := dump.Events[len(dump.Events)-1]; last.Op != "expire" || last.Task != bl.task || last.Summary != why.Summary || last.Session != a.id {
			t.Errorf("export should end with the expiry of session A's claim, %q: %+v", why.Summary, last)
		}
		// Then where an audit looks: the events view, through query.
		log := s1Log(t, bl.ana, bl.task)
		if got := s1Ops(log); !slices.Equal(got, []string{"add", "claim", "expire"}) {
			t.Fatalf("the log of %s holds %v, want [add claim expire]", bl.task, got)
		}
		if e := log[2]; e.Actor != brand.Name || e.Session != a.id || e.Summary != why.Summary {
			t.Errorf("the events view should hold the expiry as show's history does (%q), by %s for session A: %+v", why.Summary, brand.Name, e)
		}
		if e := log[1]; e.Actor != a.harness || e.Kind != api.KindAgent || e.Session != a.id {
			t.Errorf("the claim before it should be logged for %s, session A: %+v", a.harness, e)
		}

		// The task is in the queue for another session. Session B gets it, and its brief
		// says what became of the attempt before: an expiry, and no handoff to resume from.
		b.start(t, "startup")
		got := s1Next(t, b)
		if got.Brief.Task.ID != bl.task {
			t.Fatalf("claim --next handed session B %s, want %s", got.Brief.Task.ID, bl.task)
		}
		if cl := got.Brief.Task.Claim; cl == nil || !cl.Yours || cl.Session != b.id {
			t.Errorf("session B should hold the task now: %+v", cl)
		}
		if ops := s1HistoryOps(got.Brief.History); !slices.Equal(ops, []string{"claim", "expire", "claim"}) {
			t.Errorf("the history of the brief, newest first, is %v, want [claim expire claim]", ops)
		}
		if n := s1Note(got.Brief.Notes, api.NoteHandoff); n != nil {
			t.Errorf("a session that died left no handoff note, yet the brief has one: %+v", n)
		}
		// DESIGN section 4, rule 2, on the sweep: "It is a bounce (rule 6)."
		if got.Brief.Task.Bounces != 1 {
			t.Errorf("the expiry should count as one bounce, got %d", got.Brief.Task.Bounces)
		}

		// What is left of session A cannot disturb session B. Codex runs its session-end
		// hook "some time after the session goes idle" (DESIGN section 9). Should that
		// turn out to be now, the hook finds nothing that is A's to give back.
		a.end(t, "other")
		if cl := s1Show(t, bl.ana, bl.task).Task.Claim; cl == nil || cl.Session != b.id {
			t.Errorf("after a late session end of A the task should still be held by session B: %+v", cl)
		}
		if got := s1Ops(s1Log(t, bl.ana, bl.task)); !slices.Equal(got, []string{"add", "claim", "expire", "claim"}) {
			t.Errorf("after a late session end of A the log of %s holds %v, want [add claim expire claim]", bl.task, got)
		}
	})
}

// The other side of expiry: a session that is alive is not taken for dead, however long
// it works. SPEC, rule 2: "Any write by the holder renews the claim." DESIGN section 4
// widens that, for the reason DECISIONS gives ("a show is proof of life as much as a
// note is"): "any operation by the holder that names the task, reads included, sets
// claim_expires = now + claim_ttl on it. [...] The session-start hook renews every
// claim of its session. Renewals are not logged."
func TestS1LiveSessionKeepsItsClaim(t *testing.T) {
	bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
		bl := s1Seed(t, w)
		a := s1ClaudeCode(w, s1SessionA)
		b := s1Codex(w, s1SessionB)
		// expires reads when the claim on the task runs out, as a bystander: a read by
		// somebody who is not the holder renews nothing.
		expires := func() time.Time {
			t.Helper()
			cl := s1Show(t, bl.ana, bl.task).Task.Claim
			if cl == nil || cl.Session != a.id {
				t.Fatalf("the task should be held by session A: %+v", cl)
			}
			return cl.ExpiresAt
		}

		a.start(t, "startup")
		if got := s1Next(t, a).Brief.Task.ID; got != bl.task {
			t.Fatalf("claim --next handed out %s, want %s", got, bl.task)
		}
		if got, want := expires(), w.Now().Add(8*time.Hour); !got.Equal(want) {
			t.Fatalf("a new claim runs out at %s, want %s", got.Format(time.RFC3339), want.Format(time.RFC3339))
		}

		// Six hours in, the session writes a note: eight hours from then.
		w.Advance(6 * time.Hour)
		a.Run("note", bl.task, "the flake is in TestLoginRefresh; bisecting").OK()
		if got, want := expires(), w.Now().Add(8*time.Hour); !got.Equal(want) {
			t.Errorf("after a write by the holder the claim runs out at %s, want %s", got.Format(time.RFC3339), want.Format(time.RFC3339))
		}

		// Six hours later its context is compacted and the harness runs the
		// session-start hook again: eight hours from then.
		w.Advance(6 * time.Hour)
		a.start(t, "compact")
		if got, want := expires(), w.Now().Add(8*time.Hour); !got.Equal(want) {
			t.Errorf("after the holder's session-start hook the claim runs out at %s, want %s", got.Format(time.RFC3339), want.Format(time.RFC3339))
		}

		// Six hours later it reads its task again: eight hours from then, and the brief
		// it reads already says so.
		w.Advance(6 * time.Hour)
		if cl := s1Show(t, a.Actor, bl.task).Task.Claim; cl == nil || !cl.Yours || !cl.ExpiresAt.Equal(w.Now().Add(8*time.Hour)) {
			t.Errorf("the brief the holder reads should show its claim renewed until %s: %+v", w.Now().Add(8*time.Hour).Format(time.RFC3339), cl)
		}
		end := expires()
		if want := w.Now().Add(8 * time.Hour); !end.Equal(want) {
			t.Errorf("after a read by the holder the claim runs out at %s, want %s", end.Format(time.RFC3339), want.Format(time.RFC3339))
		}

		// A minute before that, almost twenty-six hours after it was taken, the claim
		// still stands: the task is not in the queue and no other session can have it.
		w.Advance(end.Sub(w.Now()) - time.Minute)
		if got := s1ReadyIDs(t, bl.ana); !slices.Equal(got, []string{bl.docs}) {
			t.Errorf("while session A's claim stands the ready queue is %v, want only %s", got, bl.docs)
		}
		if e := b.JSON(nil, "claim", bl.task).Exit(api.ExitConflict).Err(); e == nil || e.Code != api.CodeConflict {
			t.Errorf("claiming the task of a live session should fail as a conflict: %+v", e)
		}

		// From its last sign of life the session is silent. Eight hours after that sign
		// the claim is over, and the log holds the claim, the note and the expiry: none
		// of the three renewals left an entry.
		w.Advance(2 * time.Minute)
		if got := s1ReadyIDs(t, bl.ana); !slices.Equal(got, []string{bl.task, bl.docs}) {
			t.Errorf("eight hours after the holder's last sign of life the ready queue is %v, want %v", got, []string{bl.task, bl.docs})
		}
		if got := s1Ops(s1Log(t, bl.ana, bl.task)); !slices.Equal(got, []string{"add", "claim", "note", "expire"}) {
			t.Errorf("the log of %s holds %v, want [add claim note expire]", bl.task, got)
		}
	})
}

// A session that ends in the ordinary way, without having written a handoff. SPEC,
// "Plugin": "A session-end hook that releases that session's claims with an "ended
// without handoff" note."
func TestS1SessionEndWithoutHandoff(t *testing.T) {
	bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
		bl := s1Seed(t, w)
		a := s1Codex(w, s1SessionA)
		b := s1ClaudeCode(w, s1SessionB)

		a.start(t, "startup")
		if got := s1Next(t, a).Brief.Task.ID; got != bl.task {
			t.Fatalf("claim --next handed out %s, want %s", got, bl.task)
		}
		w.Advance(40 * time.Minute)
		a.Run("note", "narrowed to the auth package").OK()
		w.Advance(20 * time.Minute)

		// The session ends and Codex runs the session-end hook. The directory it reports
		// is the one the session was last working in, somewhere inside its worktree. The
		// hook process itself runs elsewhere: DESIGN section 9 says of the process
		// directory that it "can be the main checkout", and a main checkout need not have
		// the project file that the worktree's branch has.
		a.cwd = filepath.Join(a.Dir, "internal", "auth")
		if err := os.MkdirAll(a.cwd, 0o755); err != nil {
			t.Fatal(err)
		}
		a.hookDir = t.TempDir()
		a.end(t, "other")
		endedAt := w.Now()

		// The claim is released at once: nobody has to wait eight hours for it.
		if got := s1ReadyIDs(t, bl.ana); !slices.Equal(got, []string{bl.task, bl.docs}) {
			t.Fatalf("after the session ended the ready queue is %v, want %v", got, []string{bl.task, bl.docs})
		}
		left := s1Show(t, bl.ana, bl.task)
		if left.Task.State != api.StateReady || left.Task.Claim != nil {
			t.Errorf("the task should be ready and unclaimed: state %q, claim %+v", left.Task.State, left.Task.Claim)
		}
		// The note is the tool's, not the session's: it is marked as automatic.
		if len(left.Notes) != 2 {
			t.Fatalf("the task should have the automatic note and A's progress note, got %+v", left.Notes)
		}
		if n := left.Notes[0]; n.Kind != api.NoteHandoff || n.Body != "ended without handoff" || !n.Auto || !n.CreatedAt.Equal(endedAt) {
			t.Errorf("the newest note should be the automatic handoff note \"ended without handoff\": %+v", n)
		}
		if n := left.Notes[1]; n.Kind != api.NoteProgress || n.Auto || n.Session != a.id {
			t.Errorf("A's progress note should still be there: %+v", n)
		}

		// SPEC, rule 2: "Expiry or session end releases it and logs it." The release is
		// logged for the harness the hook named and the session its JSON named: DESIGN
		// section 2, the hook "takes the actor from --harness and the session from the
		// session_id on stdin". The reason is the one DESIGN section 4 gives for a
		// session end.
		log := s1Log(t, bl.ana, bl.task)
		if got := s1Ops(log); !slices.Equal(got, []string{"add", "claim", "note", "note", "release"}) {
			t.Fatalf("the log of %s holds %v, want [add claim note note release]", bl.task, got)
		}
		if e := log[4]; e.Actor != a.harness || e.Kind != api.KindAgent || e.Session != a.id || e.Data["reason"] != "session_end" {
			t.Errorf("the release should be logged for %s, session A, with the reason session_end: %+v", a.harness, e)
		}

		// The next session gets the task, and its brief tells an unfinished task from
		// an untouched one: the last session ended without a handoff, after noting this much.
		w.Advance(time.Hour)
		if state := b.start(t, "startup"); !s1ListsTask(state, bl.task, "p1", s1TaskTitle) {
			t.Errorf("the session-start text of session B should list %s as ready:\n%s", bl.task, state)
		}
		got := s1Next(t, b)
		if got.Brief.Task.ID != bl.task {
			t.Fatalf("claim --next handed session B %s, want %s", got.Brief.Task.ID, bl.task)
		}
		if n := s1Note(got.Brief.Notes, api.NoteHandoff); n == nil || !n.Auto || n.Body != "ended without handoff" {
			t.Errorf("the brief should carry the note \"ended without handoff\": %+v", got.Brief.Notes)
		}
		if n := s1Note(got.Brief.Notes, api.NoteProgress); n == nil || n.Body != "narrowed to the auth package" {
			t.Errorf("the brief should carry A's progress note: %+v", got.Brief.Notes)
		}
		if ops := s1HistoryOps(got.Brief.History); !slices.Equal(ops, []string{"claim", "release", "claim"}) {
			t.Errorf("the history of the brief, newest first, is %v, want [claim release claim]", ops)
		}
		// The briefing of session B picks the task up where a session left it, not where
		// the tool did. DESIGN section 5, prime: "claims of this session, each with the
		// newest handoff or progress note an actor wrote".
		p := s1Prime(t, b)
		if len(p.Claims) != 1 || p.Claims[0].Task.ID != bl.task {
			t.Fatalf("prime should list %s as the one claim of session B: %+v", bl.task, p.Claims)
		}
		if n := p.Claims[0].LastNote; n == nil || n.Auto || n.Body != "narrowed to the auth package" || n.Session != a.id {
			t.Errorf("prime should show the claim with A's progress note, not the tool's automatic one: %+v", n)
		}
	})
}

// A handoff is the session's word that it has stopped work on the task. DECISIONS:
// "note --handoff gives the claim back. A handoff means the session has stopped". So the
// session that wrote it is not handed the task straight back (DESIGN section 4, rule 3:
// "tasks whose latest bounce is this session's own voluntary release (handoff, released
// or failed check): it just gave the task up, so it is not handed straight back. claim T
// still works"), and a resume does not take it back either (rule 2: a resume takes back
// "each task whose latest event is this session's own release with reason session_end").
// Only what its session end released comes back to it.
func TestS1HandedOffTaskIsNotTakenBack(t *testing.T) {
	bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
		bl := s1Seed(t, w)
		a := s1ClaudeCode(w, s1SessionA)

		a.start(t, "startup")
		if got := s1Next(t, a).Brief.Task.ID; got != bl.task {
			t.Fatalf("claim --next handed out %s, want %s", got, bl.task)
		}
		w.Advance(time.Hour)
		var noted api.NoteResult
		a.JSON(&noted, "note", bl.task, "--handoff", s1Handoff).OK()
		if !noted.Released {
			t.Fatalf("the handoff should give the claim back: %+v", noted)
		}

		// The session's briefing still shows what it gave up and nobody has taken since.
		// DESIGN section 5, prime: "tasks this session released that are still unclaimed".
		p := s1Prime(t, a)
		if len(p.Claims) != 0 || !slices.Equal(s1SummaryIDs(p.Released), []string{bl.task}) {
			t.Errorf("after the handoff prime should show session A no claims and %s as released: claims %+v, released %v",
				bl.task, p.Claims, s1SummaryIDs(p.Released))
		}

		// The same session asks for work again (a subagent shares its id): it is not
		// handed back the task it has just handed off, but the next one, and it is told
		// what was passed over.
		next := s1Next(t, a)
		if next.Brief.Task.ID != bl.docs {
			t.Fatalf("after its handoff, claim --next handed session A %s, want the next task %s", next.Brief.Task.ID, bl.docs)
		}
		if len(next.Skipped) != 1 || next.Skipped[0].ID != bl.task || next.Skipped[0].Reason == "" {
			t.Errorf("claim --next should report that it passed over %s, which session A gave up: %+v", bl.task, next.Skipped)
		}
		// For every other session the handed-off task is ready, at the top of the queue.
		if got := s1ReadyIDs(t, bl.ana); !slices.Equal(got, []string{bl.task}) {
			t.Errorf("with %s held, the ready queue is %v, want [%s]", bl.docs, got, bl.task)
		}

		// The session ends, holding the second task only, and is later resumed.
		w.Advance(time.Hour)
		a.end(t, "prompt_input_exit")
		w.Advance(30 * time.Minute)
		text := a.start(t, "resume")

		// It takes back what its session end released, and not what it handed off.
		p = s1Prime(t, a)
		if len(p.Claims) != 1 || p.Claims[0].Task.ID != bl.docs {
			t.Fatalf("after resuming, session A should hold %s and nothing else, not the task it handed off: %+v", bl.docs, p.Claims)
		}
		if !slices.Equal(s1SummaryIDs(p.Released), []string{bl.task}) {
			t.Errorf("after resuming, prime should still show %s as released by session A and unclaimed: %v", bl.task, s1SummaryIDs(p.Released))
		}
		if !s1ListsTask(text, bl.docs, "p2", s1DocsTitle) {
			t.Errorf("the session-start text on resume should list %s, the task taken back:\n%s", bl.docs, text)
		}
		if got := s1ReadyIDs(t, bl.ana); !slices.Equal(got, []string{bl.task}) {
			t.Errorf("after the resume the ready queue is %v, want the handed-off task [%s]", got, bl.task)
		}
		log := s1Log(t, bl.ana, bl.task)
		if got := s1Ops(log); !slices.Equal(got, []string{"add", "claim", "note", "release"}) {
			t.Errorf("the log of the handed-off task holds %v, want [add claim note release]: nothing since the handoff", got)
		} else if log[3].Data["reason"] != "handoff" {
			t.Errorf("the release of %s should have the reason handoff: %+v", bl.task, log[3])
		}

		// "claim T still works."
		var again api.ClaimResult
		a.JSON(&again, "claim", bl.task).OK()
		if !again.Claimed || again.Brief == nil || again.Brief.Task.Claim == nil || again.Brief.Task.Claim.Session != a.id {
			t.Errorf("session A should be able to take %s back by naming it: %+v", bl.task, again)
		}
	})
}

// A handoff covers the claim it ended, and no later one. DESIGN section 4, rule 2: "At
// session end, a task the holder wrote no handoff note for during this claim also gets
// an automatic handoff note, "ended without handoff"." A session that hands a task off,
// takes it back and then stops without a word has left it unfinished again; the next
// session must not take the old note for the last word.
func TestS1HandoffCoversOnlyTheClaimItEnded(t *testing.T) {
	bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
		const progress = "the clock reset helps; two flakes left in 200 runs"
		bl := s1Seed(t, w)
		a := s1Codex(w, s1SessionA)
		b := s1ClaudeCode(w, s1SessionB)

		a.start(t, "startup")
		if got := s1Next(t, a).Brief.Task.ID; got != bl.task {
			t.Fatalf("claim --next handed out %s, want %s", got, bl.task)
		}
		w.Advance(time.Hour)
		a.Run("note", bl.task, "--handoff", s1Handoff).OK()

		// An hour later the same session takes the task again, by name, works on it and
		// ends without writing a new handoff.
		w.Advance(time.Hour)
		a.Run("claim", bl.task).OK()
		w.Advance(time.Hour)
		a.Run("note", bl.task, progress).OK()
		w.Advance(time.Hour)
		a.end(t, "other")
		endedAt := w.Now()

		left := s1Show(t, bl.ana, bl.task)
		if left.Task.State != api.StateReady || left.Task.Claim != nil {
			t.Fatalf("the session end should have released %s: state %q, claim %+v", bl.task, left.Task.State, left.Task.Claim)
		}
		if len(left.Notes) == 0 || left.Notes[0].Kind != api.NoteHandoff || !left.Notes[0].Auto ||
			left.Notes[0].Body != "ended without handoff" || !left.Notes[0].CreatedAt.Equal(endedAt) {
			t.Errorf("the newest note should be the automatic \"ended without handoff\": the handoff A wrote belonged to its earlier claim: %+v", left.Notes)
		}
		log := s1Log(t, bl.ana, bl.task)
		want := []string{"add", "claim", "note", "release", "claim", "note", "note", "release"}
		if got := s1Ops(log); !slices.Equal(got, want) {
			t.Fatalf("the log of %s holds %v, want %v", bl.task, got, want)
		}
		if r := log[len(log)-1]; r.Data["reason"] != "session_end" || r.Session != a.id {
			t.Errorf("the last release should be session A's, with the reason session_end: %+v", r)
		}

		// The next session gets both: the old handoff, and the word that the session
		// stopped again without one; its briefing resumes from A's newest note.
		w.Advance(time.Hour)
		got := s1Next(t, b)
		if got.Brief.Task.ID != bl.task {
			t.Fatalf("claim --next handed session B %s, want %s", got.Brief.Task.ID, bl.task)
		}
		if n := s1Note(got.Brief.Notes, api.NoteHandoff); n == nil || !n.Auto || n.Body != "ended without handoff" {
			t.Errorf("the newest handoff note in B's brief should be the automatic one: %+v", got.Brief.Notes)
		}
		p := s1Prime(t, b)
		if len(p.Claims) != 1 || p.Claims[0].LastNote == nil || p.Claims[0].LastNote.Body != progress {
			t.Errorf("prime should show B's claim with A's newest note, %q: %+v", progress, p.Claims)
		}
	})
}

// A session that comes back. DESIGN section 9: "A session that comes back with the same
// id (resume) takes its tasks back (rule 2) and the release is forgiven (rule 6)." It
// takes back only what nobody took in the meantime (rule 2: "each task whose latest
// event is this session's own release with reason session_end and which is ready now").
func TestS1ResumedSessionTakesItsTasksBack(t *testing.T) {
	bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
		const progress = "README section drafted; the example is still missing"
		bl := s1Seed(t, w)
		a := s1ClaudeCode(w, s1SessionA)
		b := s1Codex(w, s1SessionB)

		// Session A holds both ready tasks: claim --next takes one task per call.
		a.start(t, "startup")
		if got := s1Next(t, a).Brief.Task.ID; got != bl.task {
			t.Fatalf("the first claim --next handed out %s, want %s", got, bl.task)
		}
		second := s1Next(t, a)
		if second.Brief.Task.ID != bl.docs || len(second.AlsoHeld) != 1 || second.AlsoHeld[0].ID != bl.task {
			t.Fatalf("the second claim --next should hand out %s and say that %s is held too: %s, also held %+v",
				bl.docs, bl.task, second.Brief.Task.ID, second.AlsoHeld)
		}
		w.Advance(time.Hour)
		a.Run("note", bl.docs, progress).OK()

		// The session is closed for now, without a handoff. Its end hook gives both
		// tasks back.
		a.end(t, "prompt_input_exit")
		if got := s1ReadyIDs(t, bl.ana); !slices.Equal(got, []string{bl.task, bl.docs}) {
			t.Fatalf("after the session ended the ready queue is %v, want %v", got, []string{bl.task, bl.docs})
		}

		// Meanwhile another session takes the task at the top of the queue.
		w.Advance(30 * time.Minute)
		if got := s1Next(t, b).Brief.Task.ID; got != bl.task {
			t.Fatalf("claim --next handed session B %s, want %s", got, bl.task)
		}

		// Session A is resumed. The harness runs the session-start hook with the same
		// session id and the source "resume".
		w.Advance(90 * time.Minute)
		text := a.start(t, "resume")

		// It holds the task nobody took, with the note it left on it; the other task
		// stays with session B and is no business of A's any more.
		p := s1Prime(t, a)
		if len(p.Claims) != 1 || p.Claims[0].Task.ID != bl.docs {
			t.Fatalf("after resuming, session A should hold %s and nothing else: %+v", bl.docs, p.Claims)
		}
		if n := p.Claims[0].LastNote; n == nil || n.Body != progress {
			t.Errorf("the claim taken back should come with A's last progress note: %+v", n)
		}
		if len(p.Released) != 0 {
			t.Errorf("the task session B took is not A's to pick up any more, yet prime lists it as released and unclaimed: %+v", p.Released)
		}
		if ids := s1LessonIDs(p.Lessons); !slices.Equal(ids, []string{bl.other}) {
			t.Errorf("prime lists the lessons %v, want the one that matches the task taken back, [%s]", ids, bl.other)
		}
		// The text the hook printed into the resumed session says the same.
		if !s1ListsTask(text, bl.docs, "p2", s1DocsTitle) || !strings.Contains(text, progress) {
			t.Errorf("the session-start text should list %s with A's note on it:\n%s", bl.docs, text)
		}
		if strings.Contains(text, s1TaskTitle) {
			t.Errorf("the session-start text should not list the task session B holds:\n%s", text)
		}

		// DESIGN section 4, rule 2: "event claim with resumed: true".
		docs := s1Show(t, a.Actor, bl.docs)
		if cl := docs.Task.Claim; cl == nil || !cl.Yours || cl.Session != a.id {
			t.Errorf("%s should be held by session A again: %+v", bl.docs, cl)
		}
		if len(docs.History) == 0 || docs.History[0].Op != "claim" || docs.History[0].Session != a.id || s1Data(t, docs.History[0])["resumed"] != true {
			t.Errorf("the newest history entry of %s should be A's claim, marked as resumed: %+v", bl.docs, docs.History)
		}
		// DESIGN section 4, rule 6: "A release or expiry is forgiven when the next claim
		// event on that task is by the same session: the session came back." The task
		// that went to another session did bounce.
		if docs.Task.Bounces != 0 {
			t.Errorf("the release of %s should be forgiven, yet it counts %d bounces", bl.docs, docs.Task.Bounces)
		}
		other := s1Show(t, bl.ana, bl.task)
		if cl := other.Task.Claim; cl == nil || cl.Session != b.id {
			t.Errorf("%s should stay with session B: %+v", bl.task, cl)
		}
		if other.Task.Bounces != 1 {
			t.Errorf("%s went from session A to session B, which is one bounce; it counts %d", bl.task, other.Task.Bounces)
		}
		if got := s1Ops(s1Log(t, bl.ana, bl.docs)); !slices.Equal(got, []string{"add", "claim", "note", "note", "release", "claim"}) {
			t.Errorf("the log of %s holds %v, want [add claim note note release claim]", bl.docs, got)
		}

		// The claim is a claim like any other: the session finishes the task under it.
		var done api.DoneResult
		a.JSON(&done, "done", bl.docs,
			"--outcome", "the README shows how to export the backlog",
			"--evidence", "README.md, section Export, added in 7ab3").OK()
		if done.Task.Status != api.StatusDone {
			t.Errorf("%s is %q after done", bl.docs, done.Task.Status)
		}
	})
}

// ---------------------------------------------------------------------------------------
// The backlog
// ---------------------------------------------------------------------------------------

// s1Backlog is what every test of the scenario starts from: a goal with the task under
// it, a second ready task beside them, and two lessons an earlier session left. One
// lesson matches the task and the other matches the second task, so "matching lessons"
// has something to leave out.
type s1Backlog struct {
	ana   *bintest.Actor // the person who filed the tasks; reads as ana renew nobody's claim
	filer string         // the session ana filed from

	goal, task, docs string // task ids: the goal, the task under it, the task beside them
	lesson, other    string // lesson ids: the one that matches task, the one that matches docs
}

func s1Seed(t *testing.T, w *bintest.World) s1Backlog {
	t.Helper()
	bl := s1Backlog{filer: "s1-ana"}
	bl.ana = w.Actor("ana", "person", bl.filer)
	earlier := w.Actor("claude-code", "agent", "s1-earlier")

	file := func(title string, flags ...string) string {
		t.Helper()
		var res api.AddResult
		bl.ana.JSON(&res, append([]string{"add", title}, flags...)...).OK()
		if res.Created == nil || res.Created.ID == "" {
			t.Fatalf("add %q created no task: %+v", title, res)
		}
		return res.Created.ID
	}
	learn := func(kind, text string, flags ...string) string {
		t.Helper()
		var res api.NoteResult
		earlier.JSON(&res, append([]string{"note", "--lesson", kind, text}, flags...)...).OK()
		if res.Lesson == "" {
			t.Fatalf("note --lesson recorded no lesson: %+v", res)
		}
		return res.Lesson
	}

	bl.goal = file(s1GoalTitle,
		"--why", "Main is red about one run in ten; merges wait on reruns.",
		"--done-when", s1GoalDone)
	bl.task = file(s1TaskTitle, "--parent", bl.goal, "--priority", "1",
		"--why", s1TaskWhy,
		"--done-when", s1TaskDone1, "--done-when", s1TaskDone2,
		"--path", "auth/login_test.go")
	bl.docs = file(s1DocsTitle,
		"--why", "Users ask how to get the backlog out as JSON.",
		"--done-when", "the README shows an example",
		"--path", "docs/export.md")
	bl.lesson = learn("gotcha", s1LessonText,
		"--keyword", "flaky", "--keyword", "login", "--path", "auth/login_test.go")
	bl.other = learn("howto", "export examples are generated by docs/gen.sh; edit the template, not the README",
		"--keyword", "export", "--path", "docs/export.md")
	return bl
}

// ---------------------------------------------------------------------------------------
// Sessions and their hooks
// ---------------------------------------------------------------------------------------

// s1Session is one harness session at work in a worktree of its own.
type s1Session struct {
	*bintest.Actor
	harness string // what its hooks pass as --harness, and the actor the log records
	id      string // the harness's own session id
	// cwd is the directory the harness reports to its hooks: where the session is
	// working, which may be anywhere inside its worktree. Empty means the worktree's root.
	cwd string
	// hookDir is the directory the hook processes themselves run in, when that is not
	// the session's worktree.
	hookDir string
	// hookLacks names the variable that carries the session id in the commands the
	// harness runs but not in its hook processes; empty when the hooks carry it too.
	hookLacks string
}

// s1ClaudeCode is a Claude Code session. DESIGN section 9: its id reaches shell commands
// as CLAUDE_CODE_SESSION_ID and hooks as "stdin JSON session_id (and the env var)".
func s1ClaudeCode(w *bintest.World, id string) *s1Session {
	return &s1Session{Actor: w.ClaudeCode(id), harness: "claude-code", id: id}
}

// s1Codex is a Codex session. DESIGN section 9: its id reaches shell commands as
// CODEX_SESSION_ID and hooks as "stdin JSON session_id only".
func s1Codex(w *bintest.World, id string) *s1Session {
	return &s1Session{Actor: w.Codex(id), harness: "codex", id: id, hookLacks: "CODEX_SESSION_ID"}
}

// hook runs `hook EVENT --harness NAME` as the harness does, with the event's JSON on
// stdin. The JSON holds more than the tool reads, as the real one does. Who the session
// is and where its repository is come from there: DESIGN section 9 has the hook resolve
// "the project from cwd", and section 2 has it take "the actor from --harness and the
// session from the session_id on stdin, because hook processes do not reliably carry
// the variables" that commands get.
func (s *s1Session) hook(t *testing.T, event, name, field, value string) bintest.Result {
	t.Helper()
	cwd := s.cwd
	if cwd == "" {
		cwd = s.Dir
	}
	input, err := json.Marshal(map[string]string{
		"session_id":      s.id,
		"transcript_path": "/home/dev/." + s.harness + "/sessions/" + s.id + ".jsonl",
		"cwd":             cwd,
		"hook_event_name": name,
		field:             value,
	})
	if err != nil {
		t.Fatal(err)
	}
	if s.hookLacks != "" {
		s.Env(s.hookLacks, "")
		defer s.Env(s.hookLacks, s.id)
	}
	if s.hookDir != "" {
		worktree := s.Dir
		s.Dir = s.hookDir
		defer func() { s.Dir = worktree }()
	}
	return s.RunStdin(string(input), "hook", event, "--harness", s.harness)
}

// start runs the session-start hook with the given source (startup, resume, ...) and
// returns what it printed: the text the harness puts into the session's context.
func (s *s1Session) start(t *testing.T, source string) string {
	t.Helper()
	r := s.hook(t, "session-start", "SessionStart", "source", source).OK()
	if r.Stdout == "" || r.Stderr != "" {
		t.Errorf("the session-start hook of %s should print the backlog state and nothing on stderr:\nstdout %q\nstderr %q", s.harness, r.Stdout, r.Stderr)
	}
	return r.Stdout
}

// end runs the session-end hook with the reason the harness gives. DESIGN section 9: it
// "prints nothing, exits 0 always".
func (s *s1Session) end(t *testing.T, reason string) {
	t.Helper()
	r := s.hook(t, "session-end", "SessionEnd", "reason", reason).OK()
	if r.Stdout != "" || r.Stderr != "" {
		t.Errorf("the session-end hook of %s should print nothing:\nstdout %q\nstderr %q", s.harness, r.Stdout, r.Stderr)
	}
}

// ---------------------------------------------------------------------------------------
// Reading results
// ---------------------------------------------------------------------------------------

// s1CheckHandedOff holds a brief to the first half of the scenario: session B has "the
// task with A's note, the goal it belongs to and matching lessons".
func s1CheckHandedOff(t *testing.T, what string, br *api.Brief, bl s1Backlog, a, b *s1Session, handedAt time.Time) {
	t.Helper()
	if cl := br.Task.Claim; br.Task.ID != bl.task || cl == nil || !cl.Yours || cl.Session != b.id || cl.Actor != b.harness {
		t.Errorf("%s: should be the brief of %s, held by session B: %s, claim %+v", what, bl.task, br.Task.ID, cl)
	}

	// "the goal it belongs to", with what the goal is checked against.
	if len(br.Goals) != 1 || br.Goals[0].ID != bl.goal || br.Goals[0].Title != s1GoalTitle ||
		len(br.Goals[0].DoneWhen) != 1 || br.Goals[0].DoneWhen[0].Text != s1GoalDone {
		t.Errorf("%s: should name the goal %s %q with its done-when %q: %+v", what, bl.goal, s1GoalTitle, s1GoalDone, br.Goals)
	}

	// "A's note": the handoff as A wrote it, newest first, then A's progress note. The
	// session end after the handoff added no note of its own.
	if len(br.Notes) != 2 {
		t.Errorf("%s: should carry A's handoff and A's progress note, got %d notes: %+v", what, len(br.Notes), br.Notes)
	} else {
		if n := br.Notes[0]; n.Kind != api.NoteHandoff || n.Body != s1Handoff || n.Auto || n.Cut ||
			n.Actor != a.harness || n.ActorKind != api.KindAgent || n.Session != a.id || !n.CreatedAt.Equal(handedAt) {
			t.Errorf("%s: the newest note should be A's handoff, whole, written by %s in session A at %s: %+v",
				what, a.harness, handedAt.Format(time.RFC3339), n)
		}
		if n := br.Notes[1]; n.Kind != api.NoteProgress || n.Body != s1Progress || n.Session != a.id {
			t.Errorf("%s: the older note should be A's progress note: %+v", what, n)
		}
	}

	// "matching lessons": the one about this task's area, not the one about another.
	if ids := s1LessonIDs(br.Lessons); !slices.Equal(ids, []string{bl.lesson}) || br.Lessons[0].Body != s1LessonText {
		t.Errorf("%s: lists the lessons %v, want the one that matches, [%s]: %+v", what, ids, bl.lesson, br.Lessons)
	}

	// Who held the task before, newest first: B's claim, A's release with the handoff
	// (DESIGN section 4, rule 2: "note --handoff (reason handoff)"), A's claim.
	if ops := s1HistoryOps(br.History); !slices.Equal(ops, []string{"claim", "release", "claim"}) {
		t.Errorf("%s: the history, newest first, is %v, want [claim release claim]", what, ops)
	} else {
		if e := br.History[0]; e.Session != b.id || e.Actor != b.harness {
			t.Errorf("%s: the newest history entry should be B's claim: %+v", what, e)
		}
		if e := br.History[1]; e.Session != a.id || e.Actor != a.harness || s1Data(t, e)["reason"] != "handoff" || !e.At.Equal(handedAt) {
			t.Errorf("%s: the release should be A's, with the reason handoff, at the time of the note: %+v", what, e)
		}
		if e := br.History[2]; e.Session != a.id || e.Actor != a.harness {
			t.Errorf("%s: the oldest history entry should be A's claim: %+v", what, e)
		}
	}

	if br.Omitted != nil {
		t.Errorf("%s: nothing of a brief this small should be left out: %+v", what, br.Omitted)
	}
}

// s1Next runs claim --next for a session that expects to be handed a task.
func s1Next(t *testing.T, s *s1Session) api.ClaimResult {
	t.Helper()
	var res api.ClaimResult
	s.JSON(&res, "claim", "--next").OK()
	if !res.Claimed || res.Brief == nil {
		t.Fatalf("claim --next handed out nothing: %+v", res)
	}
	return res
}

// s1Show returns the brief of a task as the given actor sees it.
func s1Show(t *testing.T, a *bintest.Actor, task string) *api.Brief {
	t.Helper()
	var res api.ShowResult
	a.JSON(&res, "show", task).OK()
	if res.Brief == nil {
		t.Fatalf("show %s returned no brief", task)
	}
	return res.Brief
}

// s1Prime returns the briefing of a session and checks that the binary took the caller
// for who it is: the harness as the actor, an agent, under the harness's own session id.
func s1Prime(t *testing.T, s *s1Session) api.PrimeResult {
	t.Helper()
	var res api.PrimeResult
	s.JSON(&res, "prime").OK()
	if want := (api.Meta{Actor: s.harness, Kind: api.KindAgent, Session: s.id}); res.Actor != want {
		t.Errorf("the binary took the caller for %+v, want %+v", res.Actor, want)
	}
	return res
}

// s1ReadyIDs returns the ids of the ready queue, in hand-out order.
func s1ReadyIDs(t *testing.T, a *bintest.Actor) []string {
	t.Helper()
	var res api.ReadyResult
	a.JSON(&res, "ready").OK()
	ids := make([]string, len(res.Tasks))
	for i, task := range res.Tasks {
		ids[i] = task.ID
	}
	return ids
}

// s1Note returns the newest note of a kind, or nil.
func s1Note(notes []api.Note, kind string) *api.Note {
	for i := range notes {
		if notes[i].Kind == kind {
			return &notes[i]
		}
	}
	return nil
}

func s1SummaryIDs(tasks []api.TaskSummary) []string {
	ids := make([]string, len(tasks))
	for i, task := range tasks {
		ids[i] = task.ID
	}
	return ids
}

func s1LessonIDs(lessons []api.Lesson) []string {
	ids := make([]string, len(lessons))
	for i, l := range lessons {
		ids[i] = l.ID
	}
	return ids
}

func s1HistoryOps(history []api.Event) []string {
	ops := make([]string, len(history))
	for i, e := range history {
		ops[i] = e.Op
	}
	return ops
}

// s1Data decodes the data object of a history entry.
func s1Data(t *testing.T, e api.Event) map[string]any {
	t.Helper()
	data := map[string]any{}
	if len(e.Data) > 0 {
		if err := json.Unmarshal(e.Data, &data); err != nil {
			t.Fatalf("the data of the %s event is not a JSON object: %s", e.Op, e.Data)
		}
	}
	return data
}

// s1Event is one row of the documented events view.
type s1Event struct {
	Op, Actor, Kind, Session, Summary string
	Data                              map[string]any
}

// s1Log reads the log of one task through `query`, oldest entry first.
func s1Log(t *testing.T, a *bintest.Actor, task string) []s1Event {
	t.Helper()
	_, n, err := api.ParseID(task, api.PrefixTask)
	if err != nil {
		t.Fatalf("%q is not a task id: %v", task, err)
	}
	var res api.QueryResult
	a.JSON(&res, "query", fmt.Sprintf(
		"SELECT op, actor, actor_kind, session, summary, data FROM events WHERE task = %d ORDER BY id", n)).OK()
	log := make([]s1Event, 0, len(res.Rows))
	for _, row := range res.Rows {
		if len(row) != 6 {
			t.Fatalf("a row of the events view has %d cells, want 6: %v", len(row), row)
		}
		cell := func(i int) string {
			s, _ := row[i].(string)
			return s
		}
		e := s1Event{Op: cell(0), Actor: cell(1), Kind: cell(2), Session: cell(3), Summary: cell(4)}
		if err := json.Unmarshal([]byte(cell(5)), &e.Data); err != nil {
			t.Fatalf("the data of the %s event is not a JSON object: %q", e.Op, cell(5))
		}
		log = append(log, e)
	}
	return log
}

func s1Ops(log []s1Event) []string {
	ops := make([]string, len(log))
	for i, e := range log {
		ops[i] = e.Op
	}
	return ops
}

// s1Entry writes a log entry as the tests compare them: what was done, by whom, in
// which session.
func s1Entry(op, actor, session string) string {
	return op + " by " + actor + ", session " + session
}

func s1Entries(log []s1Event) []string {
	entries := make([]string, len(log))
	for i, e := range log {
		entries[i] = s1Entry(e.Op, e.Actor, e.Session)
	}
	return entries
}

// s1Labelled returns the line of a brief's text that starts with the label, without
// the label, or "".
func s1Labelled(text, label string) string {
	for _, line := range strings.Split(text, "\n") {
		if rest, ok := strings.CutPrefix(line, label+" "); ok {
			return strings.TrimSpace(rest)
		}
	}
	return ""
}

// s1ListsTask reports whether a text has a task line for the task. DESIGN section 9:
// "One task per line: id, priority, the title in quotes".
func s1ListsTask(text, task, priority, title string) bool {
	for _, line := range strings.Split(text, "\n") {
		if f := strings.Fields(line); len(f) > 2 && f[0] == task && f[1] == priority && strings.Contains(line, `"`+title+`"`) {
			return true
		}
	}
	return false
}

// s1Short is a session id as a line of text may abbreviate it.
func s1Short(session string) string { return session[:8] }

// s1JSON renders a value for comparison.
func s1JSON(t *testing.T, v any) string {
	t.Helper()
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
