package scenario

// Scenario 4 of docs/SPEC.md, "Digest and questions":
//
//	A session parks a task on a question with `bycatch ask`, and the task leaves the ready
//	queue. `bycatch digest` shows what needs the person first, then finished work with
//	one-line outcomes, stuck tasks, new tasks filed by agents and what was groomed.
//	`bycatch answer` returns the task to the queue. `bycatch digest --push` posts the same text to
//	a configured webhook.
//
//	$ bycatch digest
//	NEEDS YOU 2  Q-7 "Keep v1 API?"  blocks 4
//	DONE 6       T-38 CSV export works
//	STUCK 1      T-52 released 3 times
//	NEW 9        filed by agents, 2 urgent
//	GROOMED      3 merged, 1 canceled
//
// TestS4DigestAndQuestions builds the day of work behind that transcript, number for
// number, and follows the paragraph sentence by sentence. The tests after it cover what
// the paragraph leaves to the rest of the spec and to the design: the kinds of question
// and who may settle one, the YOURS line that DECISIONS adds to the digest, and --push
// with no webhook configured, with one that takes the digest with another 2xx answer,
// and with one that does not take it (an error, a redirect, a hang-up).

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/bintest"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/project"
)

func TestS4DigestAndQuestions(t *testing.T) {
	// What each mode printed, to hold the two against each other at the end.
	type printed struct{ text, typed string }
	seen := map[bintest.Mode]printed{}

	bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
		ana := w.Actor("ana", api.KindPerson, "ana-term")
		a := w.Actor("claude-code", api.KindAgent, "sess-a")
		b := w.Actor("codex", api.KindAgent, "sess-b")
		c := w.Actor("claude-code", api.KindAgent, "sess-c")
		d := w.Actor("codex", api.KindAgent, "sess-d")
		groomer := w.Actor("claude-code", api.KindAgent, "sess-groom")

		// ---------------------------------------------------------------------------
		// Three days earlier. None of this was filed or finished inside the day the
		// digest covers (DESIGN 5, digest: "window SinceSeconds (default 24 h) ending
		// now"), so it must not show up under NEW or DONE.
		// ---------------------------------------------------------------------------
		csv := s4Add(t, a, "Export reports as CSV", "--done-when", "a report downloads as CSV from the reports page")
		parser := s4Add(t, a, "Parser crashes on empty input", "--done-when", "an empty file parses to an empty document")
		bump := s4Add(t, a, "Bump parser dependency", "--done-when", "the parser module is on its current major version")
		cache := s4Add(t, a, "Cache CI dependencies", "--done-when", "a warm CI run restores the module cache")
		audit := s4Add(t, a, "Paginate the audit log", "--done-when", "the audit log loads 50 rows at a time")
		index := s4Add(t, a, "Speed up the search index rebuild", "--done-when", "a full rebuild takes under a minute")
		// A person's one-line filing, with no done-when: nobody is handed it. An agent's
		// one-liner is handed out no more than that, but it is not the person's to see to.
		footer := s4Add(t, ana, "fix the footer overlap")
		s4Add(t, a, "Tidy up the logging")
		s4Close(t, a, cache, "CI restores the module cache", "run 812 took 2m instead of 9m")

		// Three sessions took the dependency bump and gave it back (rule 6: "After
		// three reopen or release events on one task, the tool raises a problem for
		// the person and holds the task until it is answered"). Nobody has answered
		// since: the task is stuck now, whenever it got there ("STUCK 1  T-52 released
		// 3 times").
		s4Run[api.ClaimResult](t, c, "claim", bump)
		if r := s4Run[api.UpdateResult](t, c, "update", bump, "--release"); !r.Released || len(r.Raised) != 0 {
			t.Errorf("first release of %s: %+v, want it released and no problem raised yet", bump, r)
		}
		s4Run[api.ClaimResult](t, b, "claim", bump)
		if r := s4Run[api.NoteResult](t, b, "note", bump, "v3 renames Parse to ParseBytes; the callers are not updated yet", "--handoff"); !r.Released || len(r.Raised) != 0 {
			t.Errorf("second release of %s, by a handoff: %+v, want it released and no problem raised yet", bump, r)
		}
		s4Run[api.ClaimResult](t, d, "claim", bump)
		third := s4Run[api.UpdateResult](t, d, "update", bump, "--release")
		if !third.Released || len(third.Raised) != 1 {
			t.Fatalf("third release of %s: %+v, want one problem raised for the person", bump, third)
		}
		qStuck := third.Raised[0].ID
		if q := third.Raised[0]; q.Kind != api.QuestionKindProblem || q.Source != api.QuestionSourceRetryCap || q.Task != bump ||
			!q.Open || q.AskedBy != brand.SystemActor() {
			t.Errorf("the problem the retry cap raised: %+v", q)
		}

		w.Advance(72 * time.Hour)

		// ---------------------------------------------------------------------------
		// The day. Agents file nine tasks, two of them urgent ("NEW 9  filed by agents,
		// 2 urgent"). What a person files, and what an agent files for a person, is not
		// "filed by agents" (DESIGN 5: "tasks created in the window with origin kind
		// agent and no --for").
		// ---------------------------------------------------------------------------
		goal := s4Add(t, ana, "Retire the v1 API", "--done-when", "no service answers on /v1")
		// 1 to 3: the work under that goal. The first is urgent; the other two wait on it.
		remove := s4Add(t, a, "Remove the v1 endpoints", "--priority", "0", "--parent", goal, "--done-when", "the v1 router is deleted")
		sdk := s4Add(t, a, "Archive the legacy client SDK", "--blocked-by", remove, "--done-when", "sdk/v1 is gone from the repo")
		guide := s4Add(t, a, "Rewrite the API guide for v2", "--blocked-by", remove, "--done-when", "the guide mentions only v2")
		// 4 and 5: a second urgent task, and a broken build.
		token := s4Add(t, b, "Rotate the leaked staging token", "--priority", "0", "--done-when", "staging rejects the old token")
		nightly := s4Add(t, b, "Nightly build fails on arm64", "--done-when", "three nightly arm64 builds in a row are green")
		// 6 to 8: agents over-file. Three more sessions report the same broken build in
		// their own words and insist that it is new work.
		dup1 := s4Add(t, c, "arm64 nightly build is failing", "--new", "--done-when", "the nightly arm64 build is green")
		dup2 := s4Add(t, d, "Nightly arm64 build is broken", "--new", "--done-when", "the nightly arm64 build is green")
		dup3 := s4Add(t, c, "The arm64 build fails every night", "--new", "--done-when", "the nightly arm64 build is green")
		// 9: a task that will turn out not to be wanted.
		banner := s4Add(t, b, "Add a deprecation banner to v1 responses", "--done-when", "every v1 response carries a Deprecation header")
		// Not among the nine: a task an agent files for a person, and a report that is
		// folded into an existing task and so creates none.
		s4Add(t, c, "Translate the onboarding emails to Spanish", "--for", "ana", "--done-when", "the three onboarding emails exist in Spanish")
		if folded := s4Run[api.AddResult](t, d, "add", "arm64 nightly red again", "--dup-of", nightly); folded.Created != nil || folded.Noted == nil {
			t.Fatalf("add --dup-of: %+v, want a note on %s and no new task", folded, nightly)
		}

		// ---------------------------------------------------------------------------
		// "A session parks a task on a question with bycatch ask, and the task leaves the
		// ready queue."
		// ---------------------------------------------------------------------------
		// The task is the most urgent one in the backlog: while it is ready it is the
		// head of the queue, so a queue that hands out anything else has left it out.
		if ready := s4Ready(t, a); len(ready.Tasks) == 0 || ready.Tasks[0].ID != remove {
			t.Fatalf("before the question, the head of the ready queue is %v, want %s (priority 0, the oldest)", s4IDs(ready.Tasks), remove)
		}
		took := s4Run[api.ClaimResult](t, a, "claim", "--next")
		if !took.Claimed || took.Brief == nil || took.Brief.Task.ID != remove {
			t.Fatalf("claim --next handed out %+v, want %s", took.Brief, remove)
		}

		asked := s4Run[api.AskResult](t, a, "ask", remove, "Keep v1 API?")
		qKeep := asked.Question.ID
		if qKeep == "" || asked.Already {
			t.Fatalf("ask did not create a question: %+v", asked)
		}
		if q := asked.Question; q.Task != remove || q.Text != "Keep v1 API?" || q.Kind != api.QuestionKindQuestion ||
			q.Status != api.QuestionOpen || !q.Open || q.Source != api.QuestionSourceAsked {
			t.Errorf("the question as asked: %+v", q)
		}
		if q := asked.Question; q.AskedBy != "claude-code" || q.AskedKind != api.KindAgent || q.AskedSession != "sess-a" {
			t.Errorf("the question does not say who asked: by %q (%s), session %q", q.AskedBy, q.AskedKind, q.AskedSession)
		}
		// DESIGN 4, rule 2: "Parking (ask on a task the caller holds) ... clear the claim".
		if asked.Parked != remove || !asked.Released {
			t.Errorf("ask parked %q and released=%v, want %s parked and the asker's claim given back", asked.Parked, asked.Released, remove)
		}
		// "blocks 4" (DESIGN 5, question impact): the task itself, the two tasks it
		// blocks, and the goal above it cannot be ready until the question is answered.
		if asked.Question.Blocks != 4 {
			t.Errorf("the question blocks %d, want 4: %s, %s and %s that it blocks, and its goal %s", asked.Question.Blocks, remove, sdk, guide, goal)
		}

		ready := s4Ready(t, b)
		for _, id := range []string{remove, sdk, guide} {
			if slices.Contains(s4IDs(ready.Tasks), id) {
				t.Errorf("%s is in the ready queue while %s is open: %v", id, qKeep, s4IDs(ready.Tasks))
			}
		}
		if ready.Queue.Waiting != 1 {
			t.Errorf("queue counts %+v, want 1 waiting (the parked task)", ready.Queue)
		}
		parked := s4Task(t, b, remove)
		if parked.State != api.StateWaiting || parked.Status != api.StatusOpen || parked.Claim != nil {
			t.Errorf("the parked task: status %q, state %q, claim %+v; want open, waiting, unclaimed", parked.Status, parked.State, parked.Claim)
		}
		// The session did not fail; it needs a person (DECISIONS: "Parking is not counted
		// toward the retry cap").
		if parked.Bounces != 0 {
			t.Errorf("the parked task counts %d bounces, want 0", parked.Bounces)
		}

		// Not handed out by claim --next: the next session gets the other urgent task.
		next := s4Run[api.ClaimResult](t, b, "claim", "--next")
		switch {
		case !next.Claimed || next.Brief == nil:
			t.Fatalf("claim --next handed out nothing although tasks are ready: %+v", next)
		case next.Brief.Task.ID == remove:
			t.Fatalf("claim --next handed out %s although it waits on %s", remove, qKeep)
		case next.Brief.Task.ID != token:
			t.Fatalf("claim --next handed out %s, want %s, the urgent task that is ready", next.Brief.Task.ID, token)
		}
		// Nor can it be taken by name. DESIGN 5, claim: "An explicit claim of a task
		// that is not ready fails with conflict and says why and what to do (the
		// blocker, the question, ...)".
		refusal := s4Fails(t, c.JSON(nil, "claim", remove), api.CodeConflict)
		if !strings.Contains(refusal.Message, qKeep) {
			t.Errorf("the refused claim does not name the question %s: %q", qKeep, refusal.Message)
		}
		// A question is for a person. DESIGN 5, answer: "An agent needs For (the person
		// whose answer it relays) or Withdraw".
		s4Fails(t, c.JSON(nil, "answer", qKeep, "Drop it now"), api.CodeRefused)
		if q := s4Run[api.ShowResult](t, c, "show", qKeep).Question; q == nil || !q.Open || q.Answer != "" {
			t.Errorf("after an agent's refused answer the question is %+v, want it still open", q)
		}

		// ---------------------------------------------------------------------------
		// The rest of the day: six tasks are finished ("DONE 6"), three duplicates are
		// merged and one task is canceled ("GROOMED  3 merged, 1 canceled").
		// ---------------------------------------------------------------------------
		// Done, 1 of 6. The session that asked moves on to the CSV export meanwhile; it
		// will be the last to finish.
		s4Run[api.DoneResult](t, b, "done", token, "--outcome", "Staging token rotated", "--evidence", "staging answers 401 to the old token")
		s4Run[api.ClaimResult](t, a, "claim", csv)

		w.Advance(time.Hour)

		// Done, 2 to 4 of 6.
		s4Close(t, c, parser, "Parser handles empty input", "TestParseEmpty passes; the fuzz corpus has the empty file")
		s4Close(t, c, audit, "Audit log pages by 50 rows", "TestAuditPaging passes")
		s4Close(t, b, index, "Index rebuild takes 40 seconds", "bench: 40.2s, was 6m")

		w.Advance(time.Hour)

		// A grooming session folds the three duplicate reports into the first. One of
		// them goes into the wrong task first; that merge is undone and does not count
		// (DESIGN 5: "merge and cancel events in the window not since undone").
		for _, dup := range []string{dup1, dup2} {
			if r := s4Run[api.CancelResult](t, groomer, "cancel", dup, "--dup-of", nightly); r.MergedInto != nightly {
				t.Errorf("merging %s: %+v, want it merged into %s", dup, r, nightly)
			}
		}
		s4Run[api.CancelResult](t, groomer, "cancel", dup3, "--dup-of", banner)
		if r := s4Run[api.ReopenResult](t, groomer, "reopen", dup3); r.Undid != "merge" {
			t.Errorf("reopen of the merged %s: %+v, want the merge undone", dup3, r)
		}
		s4Run[api.CancelResult](t, groomer, "cancel", dup3, "--dup-of", nightly)
		s4Run[api.CancelResult](t, groomer, "cancel", banner, "--reason", "v1 is being removed, not deprecated")

		// Done, 5 of 6.
		s4Close(t, c, nightly, "arm64 nightly is green again", "nightly runs 418 to 420 are green")

		w.Advance(time.Hour)

		// Done, 6 of 6. The last thing finished that day is the first line under DONE.
		// An outcome is one line by the time it is stored (DESIGN 5, done: "Outcome (one
		// line) and Evidence, both required"), which is what lets the digest print
		// "one-line outcomes".
		s4Fails(t, a.JSON(nil, "done", csv, "--outcome", "CSV export works\nand the importer too", "--evidence", "exported the March report"), api.CodeUsage)
		s4Run[api.DoneResult](t, a, "done", csv, "--outcome", "CSV export works", "--evidence", "exported the March report: 1,204 rows, opens in a spreadsheet")

		// ---------------------------------------------------------------------------
		// "bycatch digest shows what needs the person first, then finished work with
		// one-line outcomes, stuck tasks, new tasks filed by agents and what was
		// groomed."
		// ---------------------------------------------------------------------------
		dg := s4Run[api.DigestResult](t, ana, "digest")

		if dg.Project != w.Project || !dg.Until.Equal(w.Now()) || !dg.Since.Equal(w.Now().Add(-24*time.Hour)) {
			t.Errorf("digest of %q from %v to %v, want project %q and the 24 hours up to %v", dg.Project, dg.Since, dg.Until, w.Project, w.Now())
		}

		// NEEDS YOU 2: the question, which blocks 4, comes before the problem of the
		// stuck task, which is the older of the two but blocks 1 (DESIGN 5: "all open
		// questions, most blocking first").
		if dg.NeedsYouTotal != 2 || !slices.Equal(s4QuestionIDs(dg.NeedsYou), []string{qKeep, qStuck}) {
			t.Errorf("needs you: total %d, questions %v; want 2: %s then %s", dg.NeedsYouTotal, s4QuestionIDs(dg.NeedsYou), qKeep, qStuck)
		} else {
			if q := dg.NeedsYou[0]; q.Text != "Keep v1 API?" || q.Blocks != 4 || q.Task != remove {
				t.Errorf("needs you, first: %+v, want \"Keep v1 API?\" on %s, blocks 4", q, remove)
			}
			if q := dg.NeedsYou[1]; q.Kind != api.QuestionKindProblem || q.Blocks != 1 || q.Task != bump {
				t.Errorf("needs you, second: %+v, want the problem on %s, blocks 1", q, bump)
			}
		}
		// YOURS, which DECISIONS adds to what needs the person: "tasks a person filed
		// that are not being handed out because they have no done-when". The agent's
		// one-liner is not one of them.
		if dg.UnreadyTotal != 1 || !slices.Equal(s4IDs(dg.Unready), []string{footer}) {
			t.Errorf("yours: total %d, tasks %v; want 1: %s", dg.UnreadyTotal, s4IDs(dg.Unready), footer)
		}
		// DONE 6, newest first, each with its one-line outcome. The task closed three
		// days ago is not among them.
		wantDone := []string{csv, nightly, index, audit, parser, token}
		if dg.DoneTotal != 6 || !slices.Equal(s4IDs(dg.Done), wantDone) {
			t.Errorf("done: total %d, tasks %v; want 6, newest first: %v", dg.DoneTotal, s4IDs(dg.Done), wantDone)
		}
		for _, task := range dg.Done {
			if task.Outcome == "" || strings.Contains(task.Outcome, "\n") {
				t.Errorf("done: %s has the outcome %q, want one line written for a person", task.ID, task.Outcome)
			}
		}
		if len(dg.Done) > 0 && dg.Done[0].Outcome != "CSV export works" {
			t.Errorf("done, first: %s %q, want %s \"CSV export works\"", dg.Done[0].ID, dg.Done[0].Outcome, csv)
		}
		// STUCK 1: released 3 times, held by the problem the retry cap raised.
		if dg.StuckTotal != 1 || len(dg.Stuck) != 1 {
			t.Errorf("stuck: total %d, %d listed; want 1", dg.StuckTotal, len(dg.Stuck))
		} else if s := dg.Stuck[0]; s.Task.ID != bump || s.Reason != "released 3 times" || s.Question != qStuck || s.Task.State != api.StateStuck {
			t.Errorf("stuck: %s (%s) %q, held by %q; want %s \"released 3 times\", held by %s", s.Task.ID, s.Task.State, s.Reason, s.Question, bump, qStuck)
		}
		// NEW 9, 2 urgent.
		if dg.NewByAgents != 9 || dg.NewUrgent != 2 {
			t.Errorf("new: %d filed by agents, %d urgent; want 9 and 2", dg.NewByAgents, dg.NewUrgent)
		}
		// GROOMED 3 merged, 1 canceled: the merge that was undone is not counted.
		if dg.Merged != 3 || dg.Canceled != 1 {
			t.Errorf("groomed: %d merged, %d canceled; want 3 and 1", dg.Merged, dg.Canceled)
		}

		// The same as text: the lines of the transcript, in the order of the sentence.
		text := ana.Run("digest").OK().Stdout
		seen[w.Mode] = printed{text: text, typed: s4JSON(t, dg)}
		if !strings.HasPrefix(text, "NEEDS YOU ") {
			t.Errorf("the digest does not begin with what needs the person:\n%s", text)
		}
		if got := s4Labels(text); !slices.Equal(got, s4SectionLabels) {
			t.Errorf("the sections of the digest come as %v, want %v\n%s", got, s4SectionLabels, text)
		}
		for _, line := range []struct {
			label     string   // how the section's first line begins
			fragments []string // what the transcript shows on that line
		}{
			{"NEEDS YOU 2", []string{qKeep + ` "Keep v1 API?"`, "blocks 4"}},
			{"DONE 6", []string{csv + " CSV export works"}},
			{"STUCK 1", []string{bump + " released 3 times"}},
			{"NEW 9", []string{"filed by agents, 2 urgent"}},
			{"GROOMED", []string{"3 merged, 1 canceled"}},
		} {
			first, _ := s4Section(t, text, line.label)
			for _, fragment := range line.fragments {
				if !strings.Contains(first, fragment) {
					t.Errorf("the %q line of the digest is %q, want it to show %q", line.label, first, fragment)
				}
			}
		}
		// What DESIGN's fuller transcript (section 7, "Text shapes") shows beyond the
		// spec's: the second question under NEEDS YOU, how to answer, and YOURS.
		//
		//	NEEDS YOU 2  Q-7 "Keep v1 API?"  blocks 4
		//	             Q-12 problem "T-52 bounced 3 times"  blocks 1
		//	             answer with: bycatch answer Q-7 "..."
		//	YOURS 1      T-90 "fix the footer overlap" has no done-when, 3 days
		_, more := s4Section(t, text, "NEEDS YOU 2")
		if !s4AnyLine(more, qStuck+` problem "`+bump+" bounced 3 times", "blocks 1") {
			t.Errorf("under NEEDS YOU, no line shows the problem %s on %s with \"blocks 1\":\n%s", qStuck, bump, text)
		}
		if !s4AnyLine(more, "answer with: "+brand.Cmd("answer", qKeep)) {
			t.Errorf("under NEEDS YOU, no line says how to answer %s:\n%s", qKeep, text)
		}
		if first, _ := s4Section(t, text, "YOURS 1"); !strings.Contains(first, footer+` "fix the footer overlap" has no done-when, 3 days`) {
			t.Errorf("the YOURS line is %q, want %s \"fix the footer overlap\" has no done-when, 3 days", first, footer)
		}
		// "finished work with one-line outcomes": one line per finished task.
		doneFirst, doneMore := s4Section(t, text, "DONE 6")
		for _, task := range dg.Done {
			if !s4AnyLine(append([]string{doneFirst}, doneMore...), task.ID+" "+task.Outcome) {
				t.Errorf("under DONE, no line reads %q:\n%s", task.ID+" "+task.Outcome, text)
			}
		}
		// The text does not depend on where the reader's machine thinks it is: every
		// time in it is the clock's, in UTC (DESIGN 7 prints times as "22:10 UTC").
		for _, zone := range []string{"Pacific/Kiritimati", "America/Los_Angeles"} {
			ana.Env("TZ", zone)
			if elsewhere := ana.Run("digest").OK().Stdout; elsewhere != text {
				t.Errorf("with TZ=%s the digest reads differently:\n%s\n--- without\n%s", zone, elsewhere, text)
			}
		}
		ana.Env("TZ", "")

		// The lists are bounded, the numbers beside them are not (DESIGN 7: "T-35 Parser
		// handles empty input   (+4 more)").
		short := s4Run[api.DigestResult](t, ana, "digest", "--limit", "2")
		if short.DoneTotal != 6 || !slices.Equal(s4IDs(short.Done), wantDone[:2]) {
			t.Errorf("digest --limit 2: done total %d, listed %v; want 6 and %v", short.DoneTotal, s4IDs(short.Done), wantDone[:2])
		}
		if out := ana.Run("digest", "--limit", "2").OK().Stdout; !strings.Contains(out, "(+4 more)") {
			t.Errorf("digest --limit 2 does not say that 4 more tasks were done:\n%s", out)
		}
		// The window is what --since says. A longer one takes in what was filed and
		// finished three days ago; a shorter one leaves only the last close. What needs
		// the person and what is stuck is the state now, whatever the window
		// (DECISIONS: `"needs you" and "stuck" are current state, not windowed`).
		wide := s4Run[api.DigestResult](t, ana, "digest", "--since", "4d")
		if wide.DoneTotal != 7 || wide.NewByAgents != 16 || wide.NewUrgent != 2 || !wide.Since.Equal(w.Now().Add(-96*time.Hour)) {
			t.Errorf("digest --since 4d: done %d, new %d (%d urgent), since %v; want 7, 16 (2 urgent) and a window of 96 hours",
				wide.DoneTotal, wide.NewByAgents, wide.NewUrgent, wide.Since)
		}
		if wide.DoneTotal > 0 && !slices.Contains(s4IDs(wide.Done), cache) {
			t.Errorf("digest --since 4d does not list %s, closed three days ago: %v", cache, s4IDs(wide.Done))
		}
		narrow := s4Run[api.DigestResult](t, ana, "digest", "--since", "30m")
		if !slices.Equal(s4IDs(narrow.Done), []string{csv}) || narrow.DoneTotal != 1 || narrow.NewByAgents != 0 || narrow.Merged != 0 || narrow.Canceled != 0 {
			t.Errorf("digest --since 30m: done %v, new %d, groomed %d+%d; want only %s done and nothing else in the window",
				s4IDs(narrow.Done), narrow.NewByAgents, narrow.Merged, narrow.Canceled, csv)
		}
		if narrow.NeedsYouTotal != 2 || narrow.StuckTotal != 1 || narrow.UnreadyTotal != 1 {
			t.Errorf("digest --since 30m: needs you %d, yours %d, stuck %d; want 2, 1 and 1 whatever the window",
				narrow.NeedsYouTotal, narrow.UnreadyTotal, narrow.StuckTotal)
		}

		// ---------------------------------------------------------------------------
		// "bycatch digest --push posts the same text to a configured webhook."
		// The address comes from the environment (DESIGN 5: "POSTs
		// {"project","since","until","text","digest":{…}} as JSON to the URL in
		// BYCATCH_WEBHOOK_URL, from the client side").
		// ---------------------------------------------------------------------------
		hook := s4NewHook(t, nil)
		ana.Env(project.EnvWebhookURL, hook.URL)

		// Without --push nothing leaves the machine, configured or not.
		if again := ana.Run("digest").OK().Stdout; again != text {
			t.Errorf("the digest changed between two runs at the same moment:\n%s\n--- first\n%s", again, text)
		}
		if posts := hook.Posts(); len(posts) != 0 {
			t.Fatalf("digest without --push posted %d times to the webhook", len(posts))
		}

		pushed := ana.Run("digest", "--push").OK()
		if pushed.Stdout != text {
			t.Errorf("digest --push printed something else than digest does:\n%s\n--- digest\n%s", pushed.Stdout, text)
		}
		posts := hook.Posts()
		if len(posts) != 1 {
			t.Fatalf("digest --push posted %d times to the webhook, want once", len(posts))
		}
		post := posts[0]
		if post.Method != http.MethodPost || post.Path != hook.Path || post.Query != hook.Query || !strings.HasPrefix(post.Header.Get("Content-Type"), "application/json") {
			t.Errorf("the webhook got %s %s?%s with Content-Type %q, want a JSON POST to the address as configured", post.Method, post.Path, post.Query, post.Header.Get("Content-Type"))
		}
		payload := s4Decode(t, post)
		if got, want := strings.TrimRight(payload.Text, "\n"), strings.TrimRight(text, "\n"); got != want {
			t.Errorf("the webhook got another text than the command printed:\n%s\n--- printed\n%s", got, want)
		}
		if payload.Project != w.Project || !payload.Since.Equal(dg.Since) || !payload.Until.Equal(dg.Until) {
			t.Errorf("the webhook got project %q, since %v, until %v; want %q, %v, %v", payload.Project, payload.Since, payload.Until, w.Project, dg.Since, dg.Until)
		}
		// "digest" is the typed result: what digest --json prints at the same moment.
		if got, want := s4JSON(t, payload.Digest), s4JSON(t, dg); got != want {
			t.Errorf("the webhook got another typed digest than digest --json prints:\n%s\n--- digest --json\n%s", got, want)
		}
		s4Private(t, w, hook, post, pushed)

		// With --json the result is still the one document on stdout, and the text
		// still goes to the webhook.
		viaJSON := s4Run[api.DigestResult](t, ana, "digest", "--push")
		if got, want := s4JSON(t, viaJSON), s4JSON(t, dg); got != want {
			t.Errorf("digest --push --json printed another result than digest --json:\n%s\n--- digest --json\n%s", got, want)
		}
		if posts = hook.Posts(); len(posts) != 2 {
			t.Fatalf("after digest --push --json the webhook has %d posts, want 2", len(posts))
		}
		if got, want := strings.TrimRight(s4Decode(t, posts[1]).Text, "\n"), strings.TrimRight(text, "\n"); got != want {
			t.Errorf("digest --push --json sent another text than digest prints:\n%s\n--- printed\n%s", got, want)
		}
		// "The same text" is the text of the digest that was asked for: with another
		// window, the webhook gets that window's digest, as the command prints it.
		wideText := ana.Run("digest", "--since", "4d").OK().Stdout
		if pushedWide := ana.Run("digest", "--push", "--since", "4d").OK(); pushedWide.Stdout != wideText {
			t.Errorf("digest --push --since 4d printed something else than digest --since 4d:\n%s\n--- digest --since 4d\n%s", pushedWide.Stdout, wideText)
		}
		if posts = hook.Posts(); len(posts) != 3 {
			t.Fatalf("after digest --push --since 4d the webhook has %d posts, want 3", len(posts))
		}
		widePayload := s4Decode(t, posts[2])
		if got, want := strings.TrimRight(widePayload.Text, "\n"), strings.TrimRight(wideText, "\n"); got != want {
			t.Errorf("digest --push --since 4d sent another text than digest --since 4d prints:\n%s\n--- printed\n%s", got, want)
		}
		if !widePayload.Since.Equal(w.Now().Add(-96*time.Hour)) || widePayload.Digest.DoneTotal != 7 {
			t.Errorf("digest --push --since 4d sent since %v and %d done, want the 96-hour window with its 7 done", widePayload.Since, widePayload.Digest.DoneTotal)
		}

		// ---------------------------------------------------------------------------
		// "bycatch answer returns the task to the queue."
		// ---------------------------------------------------------------------------
		answered := s4Run[api.AnswerResult](t, ana, "answer", qKeep, "Keep v1 until March, then delete it")
		if q := answered.Question; q.ID != qKeep || q.Status != api.QuestionAnswered || q.Open || q.Answer != "Keep v1 until March, then delete it" || q.AnsweredBy != "ana" {
			t.Errorf("the answered question: %+v", q)
		}
		// DESIGN 5, answer: "Returns the parked task with its new state."
		if answered.Task == nil || answered.Task.ID != remove || answered.Task.State != api.StateReady {
			t.Errorf("answer returned the task %+v, want %s, ready", answered.Task, remove)
		}
		if ready := s4Ready(t, b); len(ready.Tasks) == 0 || ready.Tasks[0].ID != remove || ready.Queue.Waiting != 0 {
			t.Errorf("after the answer the ready queue is %v with %d waiting, want %s at its head and none waiting", s4IDs(ready.Tasks), ready.Queue.Waiting, remove)
		}
		back := s4Run[api.ClaimResult](t, b, "claim", "--next")
		if !back.Claimed || back.Brief == nil || back.Brief.Task.ID != remove {
			t.Fatalf("after the answer claim --next handed out %+v, want %s", back.Brief, remove)
		}
		// The session that picks it up reads the answer in the brief (DESIGN 5, show:
		// "questions (open ones and answered ones with their answers)").
		if qs := back.Brief.Questions; len(qs) != 1 || qs[0].ID != qKeep || qs[0].Answer != "Keep v1 until March, then delete it" {
			t.Errorf("the brief of the returned task carries the questions %+v, want %s with its answer", qs, qKeep)
		}
		// And the person is no longer asked: one thing is left that needs them.
		after := s4Run[api.DigestResult](t, ana, "digest")
		if after.NeedsYouTotal != 1 || !slices.Equal(s4QuestionIDs(after.NeedsYou), []string{qStuck}) {
			t.Errorf("after the answer the digest needs the person for %v (total %d), want only %s", s4QuestionIDs(after.NeedsYou), after.NeedsYouTotal, qStuck)
		}
		if out := ana.Run("digest").OK().Stdout; !strings.HasPrefix(out, "NEEDS YOU 1 ") {
			t.Errorf("after the answer the digest begins with %q, want NEEDS YOU 1", s4FirstLine(out))
		}
	})

	// SPEC, "Done when" 2: every scenario passes "in local mode and again through Bycatch
	// serve". The same day gives the same digest either way (DESIGN 1: "cli renders
	// text or --json from the typed result, identically in both modes").
	local, okLocal := seen[bintest.Local]
	served, okServed := seen[bintest.Served]
	if okLocal && okServed {
		if local.text != served.text {
			t.Errorf("the digest text differs between the modes:\n--- local\n%s--- served\n%s", local.text, served.text)
		}
		if local.typed != served.typed {
			t.Errorf("the typed digest differs between the modes:\n--- local\n%s\n--- served\n%s", local.typed, served.typed)
		}
	}
}

// The model behind the scenario (SPEC, "Question"): "A question has a text, an optional
// task, a kind (question, problem or approval) and an answer. An open question on a task
// keeps it out of the ready queue." And who may settle one (DESIGN 5, answer): a
// person; an agent passing a person's answer on; an agent retiring a question that no
// longer matters. Each of them returns the task to the queue.
func TestS4QuestionKindsAndWhoSettlesThem(t *testing.T) {
	bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
		ana := w.Actor("ana", api.KindPerson, "ana-term")
		a := w.Actor("claude-code", api.KindAgent, "sess-a")
		b := w.Actor("codex", api.KindAgent, "sess-b")

		export := s4Add(t, a, "Export reports as CSV", "--done-when", "a report downloads as CSV from the reports page")
		audit := s4Add(t, a, "Paginate the audit log", "--done-when", "the audit log loads 50 rows at a time")
		index := s4Add(t, a, "Speed up the search index rebuild", "--done-when", "a full rebuild takes under a minute")

		// A question on the task the session holds; the task need not be named (DESIGN
		// 5, ask: "Task empty means the one task this session holds").
		s4Run[api.ClaimResult](t, a, "claim", export)
		delimiter := s4Run[api.AskResult](t, a, "ask", "Comma or semicolon as the delimiter?")
		if q := delimiter.Question; q.Task != export || q.Kind != api.QuestionKindQuestion || delimiter.Parked != export || !delimiter.Released {
			t.Errorf("a question asked while holding %s: %+v, want it about that task, which is parked and given back", export, delimiter)
		}
		// Asking the same thing again is a retry, not a second question (DESIGN 5,
		// ask: "If the same text is already open on that task the existing question is
		// returned (Already)").
		if again := s4Run[api.AskResult](t, a, "ask", export, "Comma or semicolon as the delimiter?"); !again.Already || again.Question.ID != delimiter.Question.ID {
			t.Errorf("the same question asked again: %+v, want the existing %s", again, delimiter.Question.ID)
		}
		// A problem with the environment, about no task (SPEC: "The problem kind covers
		// anything wrong with the task or the environment, such as a missing
		// credential"; DESIGN 5: "Task-less questions block 0").
		expired := s4Run[api.AskResult](t, a, "ask", "The staging token in CI has expired", "--problem")
		if q := expired.Question; q.Task != "" || q.Kind != api.QuestionKindProblem || q.Blocks != 0 || !q.Open || expired.Parked != "" {
			t.Errorf("a problem asked while holding nothing: %+v, want it open, about no task, blocking 0", expired)
		}
		// An approval, on a task the asker does not hold: the task is parked all the same.
		approval := s4Run[api.AskResult](t, b, "ask", audit, "Cancel this? The new log viewer pages already.", "--approval")
		if q := approval.Question; q.Task != audit || q.Kind != api.QuestionKindApproval || approval.Parked != audit || approval.Released {
			t.Errorf("an approval asked on %s: %+v, want it parked, with no claim to give back", audit, approval)
		}

		// "An open question on a task keeps it out of the ready queue."
		if ready := s4Ready(t, b); !slices.Equal(s4IDs(ready.Tasks), []string{index}) || ready.Queue.Waiting != 2 {
			t.Errorf("with two tasks parked the ready queue is %v and %d wait, want only %s and 2 waiting", s4IDs(ready.Tasks), ready.Queue.Waiting, index)
		}

		// The person sees all three, the ones that hold work up first, and each says
		// what kind it is (DESIGN 7: `Q-12 problem "T-52 bounced 3 times"  blocks 1`).
		dg := s4Run[api.DigestResult](t, ana, "digest")
		all := []string{delimiter.Question.ID, expired.Question.ID, approval.Question.ID}
		if got := s4QuestionIDs(dg.NeedsYou); dg.NeedsYouTotal != 3 || !s4SameSet(got, all) || got[len(got)-1] != expired.Question.ID {
			t.Errorf("needs you: total %d, questions %v; want the three of %v, the one that blocks nothing last", dg.NeedsYouTotal, got, all)
		}
		text := ana.Run("digest").OK().Stdout
		first, more := s4Section(t, text, "NEEDS YOU 3")
		lines := append([]string{first}, more...)
		for _, want := range [][]string{
			{delimiter.Question.ID + ` "Comma or semicolon as the delimiter?"`, "blocks 1"},
			{expired.Question.ID + ` problem "The staging token in CI has expired"`},
			{approval.Question.ID + ` approval "Cancel this? The new log viewer pages already."`, "blocks 1"},
		} {
			if !s4AnyLine(lines, want...) {
				t.Errorf("under NEEDS YOU, no line shows %q:\n%s", want, text)
			}
		}

		// An agent passes a person's answer on (DESIGN 5, answer: "An agent needs For
		// (the person whose answer it relays)"). The record keeps both names.
		relayed := s4Run[api.AnswerResult](t, b, "answer", delimiter.Question.ID, "Semicolon: the German office opens it in Excel", "--for", "ana")
		if q := relayed.Question; q.Status != api.QuestionAnswered || q.Open || q.AnsweredBy != "codex" || q.AnsweredFor != "ana" {
			t.Errorf("the relayed answer: %+v, want it answered by codex for ana", q)
		}
		if relayed.Task == nil || relayed.Task.ID != export || relayed.Task.State != api.StateReady {
			t.Errorf("the relayed answer returned the task %+v, want %s, ready", relayed.Task, export)
		}
		// DESIGN 5, answer: "Already answered: conflict showing the existing answer,
		// unless the text is identical (Already)."
		if retry := s4Run[api.AnswerResult](t, b, "answer", delimiter.Question.ID, "Semicolon: the German office opens it in Excel", "--for", "ana"); !retry.Already {
			t.Errorf("the same answer again: %+v, want it taken as a retry", retry)
		}
		second := s4Fails(t, ana.JSON(nil, "answer", delimiter.Question.ID, "Comma"), api.CodeConflict)
		if !strings.Contains(second.Message, "Semicolon") {
			t.Errorf("the refused second answer does not show the first: %q", second.Message)
		}

		// An agent retires a question that no longer matters (DESIGN 5, answer:
		// "Withdraw (the question is moot ...)").
		withdrawn := s4Run[api.AnswerResult](t, b, "answer", approval.Question.ID, "No need: the task stays, the viewer does not page the export", "--withdraw")
		if q := withdrawn.Question; q.Status != api.QuestionWithdrawn || q.Open {
			t.Errorf("the withdrawn question: %+v", q)
		}
		if withdrawn.Task == nil || withdrawn.Task.ID != audit || withdrawn.Task.State != api.StateReady {
			t.Errorf("the withdrawal returned the task %+v, want %s, ready", withdrawn.Task, audit)
		}
		// The person answers the one about no task; there is no task to return.
		if settled := s4Run[api.AnswerResult](t, ana, "answer", expired.Question.ID, "Rotated; the new token is in the vault"); settled.Task != nil || settled.Question.Open {
			t.Errorf("the answer to a question about no task: %+v", settled)
		}

		// All three tasks are back in the queue, and nothing needs the person.
		if ready := s4Ready(t, b); !s4SameSet(s4IDs(ready.Tasks), []string{export, audit, index}) || ready.Queue.Waiting != 0 {
			t.Errorf("after the three answers the ready queue is %v and %d wait, want all three tasks and none waiting", s4IDs(ready.Tasks), ready.Queue.Waiting)
		}
		if dg := s4Run[api.DigestResult](t, ana, "digest"); dg.NeedsYouTotal != 0 || len(dg.NeedsYou) != 0 {
			t.Errorf("after the three answers the digest still needs the person for %v", s4QuestionIDs(dg.NeedsYou))
		}

		// A question goes quiet with its task and comes back with it (DESIGN 3:
		// "closing a task silences its questions without touching them and reopening
		// it brings them back").
		open := s4Run[api.AskResult](t, a, "ask", index, "May the rebuild lock the index for a minute?")
		gone := s4Run[api.CancelResult](t, a, "cancel", index, "--reason", "the index moves to the search service next month")
		if !slices.Equal(gone.Questions, []string{open.Question.ID}) {
			t.Errorf("cancel reports the questions %v as gone quiet, want %s", gone.Questions, open.Question.ID)
		}
		if dg := s4Run[api.DigestResult](t, ana, "digest"); dg.NeedsYouTotal != 0 {
			t.Errorf("the question of a canceled task still needs the person: %v", s4QuestionIDs(dg.NeedsYou))
		}
		s4Run[api.ReopenResult](t, a, "reopen", index)
		if dg := s4Run[api.DigestResult](t, ana, "digest"); dg.NeedsYouTotal != 1 || !slices.Equal(s4QuestionIDs(dg.NeedsYou), []string{open.Question.ID}) {
			t.Errorf("after the cancel was undone the digest needs the person for %v, want %s again", s4QuestionIDs(dg.NeedsYou), open.Question.ID)
		}
		if got := s4Task(t, a, index); got.State != api.StateWaiting {
			t.Errorf("after the cancel was undone the task is %q, want it waiting on its question again", got.State)
		}

		// A task with two open questions waits for both (DESIGN 5, answer: "Returns the
		// parked task with its new state").
		also := s4Run[api.AskResult](t, b, "ask", index, "Is a full rebuild allowed during office hours?")
		if one := s4Run[api.AnswerResult](t, ana, "answer", open.Question.ID, "Yes, a minute is fine"); one.Task == nil || one.Task.State != api.StateWaiting {
			t.Errorf("with a second question open, the first answer returned the task %+v, want it still waiting", one.Task)
		}
		if two := s4Run[api.AnswerResult](t, ana, "answer", also.Question.ID, "Only after six in the evening"); two.Task == nil || two.Task.State != api.StateReady {
			t.Errorf("the last answer returned the task %+v, want it ready", two.Task)
		}

		// A session that holds two tasks has to say which one it asks about, or that it
		// asks about neither (DESIGN 5, ask: "with several, a usage error listing them;
		// with none, or with General, the question is about no task").
		s4Run[api.ClaimResult](t, a, "claim", export)
		s4Run[api.ClaimResult](t, a, "claim", audit)
		which := s4Fails(t, a.JSON(nil, "ask", "Is the staging database safe to truncate?"), api.CodeUsage)
		if !strings.Contains(which.Message, export) || !strings.Contains(which.Message, audit) {
			t.Errorf("the error does not list the two tasks the session holds (%s, %s): %q", export, audit, which.Message)
		}
		general := s4Run[api.AskResult](t, a, "ask", "Is the staging database safe to truncate?", "--general")
		if q := general.Question; q.Task != "" || !q.Open || general.Parked != "" || general.Released {
			t.Errorf("a general question asked while holding two tasks: %+v, want it about no task, with nothing parked or given back", general)
		}
		for _, held := range []string{export, audit} {
			if got := s4Task(t, a, held); got.Claim == nil || !got.Claim.Yours {
				t.Errorf("after a general question the session no longer holds %s: %+v", held, got.Claim)
			}
		}
	})
}

// YOURS, the line DECISIONS adds to the digest: "tasks a person filed that are not being
// handed out because they have no done-when. Otherwise a person's one-line filing waits
// unnoticed." Filed by a person includes what an agent filed for one (DESIGN 3: "Filed
// by a person means origin_kind = 'person' or origin_for is set").
func TestS4YoursIsWhatAPersonFiledWithoutDoneWhen(t *testing.T) {
	bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
		ana := w.Actor("ana", api.KindPerson, "ana-term")
		a := w.Actor("claude-code", api.KindAgent, "sess-a")

		footer := s4Add(t, ana, "fix the footer overlap")
		relayed := s4Add(t, a, "Make the invoice PDF fit on one page", "--for", "ana")
		// Not the person's to see to: an agent's own one-liner. And nothing to see to:
		// a task of the person's that says when it is done.
		s4Add(t, a, "Tidy up the logging")
		s4Add(t, ana, "Rename the Reports tab to Insights", "--done-when", "the tab reads Insights")

		w.Advance(50 * time.Hour)

		dg := s4Run[api.DigestResult](t, ana, "digest")
		if dg.UnreadyTotal != 2 || !s4SameSet(s4IDs(dg.Unready), []string{footer, relayed}) {
			t.Errorf("yours: total %d, tasks %v; want 2: %s and %s", dg.UnreadyTotal, s4IDs(dg.Unready), footer, relayed)
		}
		// They are what the person is shown right after the questions, although nothing
		// about them happened inside the window (DESIGN 5: "Unready ... (current)").
		text := ana.Run("digest").OK().Stdout
		if got := s4Labels(text); !slices.Equal(got, s4SectionLabels) {
			t.Errorf("the sections of the digest come as %v, want %v\n%s", got, s4SectionLabels, text)
		}
		first, more := s4Section(t, text, "YOURS 2")
		lines := append([]string{first}, more...)
		for _, want := range []string{
			footer + ` "fix the footer overlap" has no done-when, 2 days`,
			relayed + ` "Make the invoice PDF fit on one page" has no done-when, 2 days`,
		} {
			if !s4AnyLine(lines, want) {
				t.Errorf("under YOURS, no line reads %q:\n%s", want, text)
			}
		}

		// Saying when it is done is all it takes: the task is handed out and the person
		// is no longer shown it.
		s4Run[api.UpdateResult](t, ana, "update", footer, "--done-when", "the footer does not cover the last table row at 1280 px")
		if ready := s4Ready(t, a); !slices.Contains(s4IDs(ready.Tasks), footer) || slices.Contains(s4IDs(ready.Tasks), relayed) {
			t.Errorf("the ready queue is %v, want it to hold %s, which has a done-when now, and not %s, which has none", s4IDs(ready.Tasks), footer, relayed)
		}
		if after := s4Run[api.DigestResult](t, ana, "digest"); after.UnreadyTotal != 1 || !slices.Equal(s4IDs(after.Unready), []string{relayed}) {
			t.Errorf("yours after the done-when was added: total %d, tasks %v; want only %s", after.UnreadyTotal, s4IDs(after.Unready), relayed)
		}
	})
}

// --push with nowhere to post. DESIGN 5 says only where the address comes from ("the URL
// in BYCATCH_WEBHOOK_URL ... read from the environment only"), so what is asserted here is
// what the general rules give: nothing is sent, the command fails as a usage error
// (exit 2: the caller asked for something the setup cannot do, and repeating it will
// not help), and the error says what to do next (SPEC, Commands: "Errors say what to do
// next") by naming the variable.
func TestS4DigestPushWithoutAWebhook(t *testing.T) {
	bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
		ana := w.Actor("ana", api.KindPerson, "ana-term")
		a := w.Actor("claude-code", api.KindAgent, "sess-a")
		s4SmallDay(t, a)

		text := ana.Run("digest", "--push")
		if text.Code != api.ExitUsage {
			t.Errorf("digest --push with no webhook configured: exit %d, want %d\n%s", text.Code, api.ExitUsage, text.Stderr)
		}
		// DESIGN 7: "an error explains itself on stderr as error: <message> followed by
		// one try: <hint> line per hint".
		if !strings.HasPrefix(text.Stderr, "error: ") || !strings.Contains(text.Stderr, "\n  try: ") {
			t.Errorf("the error is not an error line with a hint under it:\n%s", text.Stderr)
		}
		if !strings.Contains(text.Stderr, project.EnvWebhookURL) {
			t.Errorf("the error does not name %s, the variable to set:\n%s", project.EnvWebhookURL, text.Stderr)
		}

		e := s4Fails(t, ana.JSON(nil, "digest", "--push"), api.CodeUsage)
		if said := e.Message + "\n" + strings.Join(e.Hints, "\n"); !strings.Contains(said, project.EnvWebhookURL) {
			t.Errorf("the error does not name %s, the variable to set: %+v", project.EnvWebhookURL, e)
		}

		// The committed project file is not a place for the address (DESIGN 5: "The URL
		// is read from the environment only: webhook URLs are secrets and .bycatch.toml is
		// committed"; DESIGN 2: "An unknown key in .bycatch.toml ... is an error that says
		// so"). A checkout whose project file names a webhook gets told so, and the
		// digest goes nowhere.
		hook := s4NewHook(t, nil)
		eve := w.Actor("eve", api.KindPerson, "eve-term")
		s4Append(t, filepath.Join(eve.Dir, brand.ProjectFile()), "webhook_url = \""+hook.URL+"\"\n")
		inFile := s4Fails(t, eve.JSON(nil, "digest", "--push"), api.CodeUsage)
		if !strings.Contains(inFile.Message, "webhook_url") {
			t.Errorf("the error does not name the key the project file may not hold: %q", inFile.Message)
		}
		if posts := hook.Posts(); len(posts) != 0 {
			t.Fatalf("a webhook named in the project file was posted to %d times", len(posts))
		}

		// The digest itself is not affected, and once the variable is set the same
		// command delivers it.
		plain := ana.Run("digest").OK().Stdout
		ana.Env(project.EnvWebhookURL, hook.URL)
		ana.Run("digest", "--push").OK()
		if posts := hook.Posts(); len(posts) != 1 {
			t.Fatalf("with the webhook configured, digest --push posted %d times, want once", len(posts))
		} else if got, want := strings.TrimRight(s4Decode(t, posts[0]).Text, "\n"), strings.TrimRight(plain, "\n"); got != want {
			t.Errorf("the webhook got another text than digest prints:\n%s\n--- printed\n%s", got, want)
		}
	})
}

// --push to a webhook that takes the digest without answering 200. Webhooks differ in
// how they say they took a post; any 2xx answer says it (the DESIGN default for the
// target: "a generic JSON POST to a configured URL"), so the push succeeded, and the
// command says so by exiting 0 with the digest on stdout.
func TestS4DigestPushToAWebhookThatAnswersAnother2xx(t *testing.T) {
	for _, status := range []int{http.StatusAccepted, http.StatusNoContent} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
				ana := w.Actor("ana", api.KindPerson, "ana-term")
				a := w.Actor("claude-code", api.KindAgent, "sess-a")
				s4SmallDay(t, a)
				plain := ana.Run("digest").OK().Stdout

				hook := s4NewHook(t, func(rw http.ResponseWriter, r *http.Request) { rw.WriteHeader(status) })
				ana.Env(project.EnvWebhookURL, hook.URL)
				pushed := ana.Run("digest", "--push")
				if pushed.Code != api.ExitOK || pushed.Stdout != plain {
					t.Errorf("digest --push to a webhook that answers %d: exit %d, stdout\n%s\n--- want exit 0 and the digest\n%s--- stderr\n%s", status, pushed.Code, pushed.Stdout, plain, pushed.Stderr)
				}
				posts := hook.Posts()
				if len(posts) != 1 {
					t.Fatalf("the webhook got %d posts, want one", len(posts))
				}
				if got, want := strings.TrimRight(s4Decode(t, posts[0]).Text, "\n"), strings.TrimRight(plain, "\n"); got != want {
					t.Errorf("the webhook got another text than digest prints:\n%s\n--- printed\n%s", got, want)
				}
				s4Private(t, w, hook, posts[0], pushed)
			})
		})
	}
}

// --push to a webhook that does not take the digest. The spec asks for the digest to
// be posted; when it was not, the command must not look as if it had been: it exits
// non-zero, says what happened and what to do next, and keeps the address to itself
// (DESIGN 5: "webhook URLs are secrets"). DESIGN does not say which error class a
// failed delivery is. Where the right next step is to run the command again, the test
// asks for the one class that says so (api.Error: "Retryable ... true only for
// CodeUnavailable"); for the rest it asks only for a failure.
func TestS4DigestPushToAFailingWebhook(t *testing.T) {
	for _, tt := range []struct {
		name      string
		answer    http.HandlerFunc
		says      string // what the error has to mention, "" for nothing in particular
		retryable bool   // running it again in a moment is the thing to do
	}{
		{
			name: "it answers 500",
			answer: func(rw http.ResponseWriter, r *http.Request) {
				http.Error(rw, "upstream is down", http.StatusInternalServerError)
			},
			says:      "500",
			retryable: true,
		},
		{
			// As a web server's own error page does: it repeats the address.
			name: "it answers 404 and repeats its address",
			answer: func(rw http.ResponseWriter, r *http.Request) {
				http.Error(rw, "The requested URL "+r.URL.RequestURI()+" was not found on this server.", http.StatusNotFound)
			},
			says: "404",
		},
		{
			// The digest is posted to the configured webhook and nowhere else: a
			// redirect would send it to an address nobody configured (and a 307 keeps
			// the POST and its body).
			name: "it redirects to another address",
			answer: func(rw http.ResponseWriter, r *http.Request) {
				if r.URL.Path == s4Elsewhere {
					io.WriteString(rw, "ok")
					return
				}
				http.Redirect(rw, r, s4Elsewhere, http.StatusTemporaryRedirect)
			},
		},
		{
			name: "it hangs up without an answer",
			answer: func(rw http.ResponseWriter, r *http.Request) {
				conn, _, err := rw.(http.Hijacker).Hijack()
				if err == nil {
					conn.Close()
				}
			},
			retryable: true,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
				ana := w.Actor("ana", api.KindPerson, "ana-term")
				a := w.Actor("claude-code", api.KindAgent, "sess-a")
				s4SmallDay(t, a)
				plain := ana.Run("digest").OK().Stdout

				hook := s4NewHook(t, tt.answer)
				ana.Env(project.EnvWebhookURL, hook.URL)

				text := ana.Run("digest", "--push")
				if text.Code == api.ExitOK {
					t.Errorf("digest --push exited 0 although the webhook did not take the digest\n--- stderr\n%s", text.Stderr)
				}
				if !strings.Contains(text.Stderr, "error: ") || !strings.Contains(text.Stderr, "\n  try: ") {
					t.Errorf("the failed push is not reported as an error line with a hint under it:\n%s", text.Stderr)
				}
				if tt.says != "" && !strings.Contains(text.Stderr, tt.says) {
					t.Errorf("the error does not say that the webhook answered %s:\n%s", tt.says, text.Stderr)
				}
				// Whatever the command printed before it failed is the digest, whole,
				// or nothing: never half of it.
				if text.Stdout != "" && text.Stdout != plain {
					t.Errorf("the failed push printed neither the digest nor nothing:\n%s\n--- digest\n%s", text.Stdout, plain)
				}
				posts := hook.Posts()
				if len(posts) == 0 {
					t.Fatalf("the webhook was never called")
				}
				s4Private(t, w, hook, posts[0], text)
				s4NothingElsewhere(t, hook)

				// With --json: one document on stdout, and it is the error.
				viaJSON := ana.JSON(nil, "digest", "--push")
				e := viaJSON.Err()
				if e == nil || viaJSON.Code == api.ExitOK || viaJSON.Code != e.Code.ExitCode() {
					t.Fatalf("digest --push --json: exit %d, error %+v; want the error as the one document and its exit code\n%s", viaJSON.Code, e, viaJSON.Stdout)
				}
				if len(e.Hints) == 0 {
					t.Errorf("the error has no hint: %+v", e)
				}
				if tt.says != "" && !strings.Contains(e.Message, tt.says) {
					t.Errorf("the error does not say that the webhook answered %s: %q", tt.says, e.Message)
				}
				if tt.retryable && (e.Code != api.CodeUnavailable || !e.Retryable || viaJSON.Code != api.ExitFailure) {
					t.Errorf("a delivery that may work a moment later is reported as %s (retryable=%v, exit %d), want %s, retryable, exit %d",
						e.Code, e.Retryable, viaJSON.Code, api.CodeUnavailable, api.ExitFailure)
				}
				if !tt.retryable && e.Code != api.CodeUsage && e.Code != api.CodeUnavailable {
					t.Errorf("a webhook that refuses the digest is reported as %s; want a usage error or an unavailable one", e.Code)
				}
				s4Private(t, w, hook, posts[0], viaJSON)
				s4NothingElsewhere(t, hook)
			})
		})
	}
}

// ---------------------------------------------------------------------------------------
// Helpers of this file
// ---------------------------------------------------------------------------------------

// s4Run runs a command with --json, expects it to succeed and returns its typed result.
func s4Run[T any](t *testing.T, a *bintest.Actor, args ...string) T {
	t.Helper()
	var v T
	a.JSON(&v, args...).OK()
	return v
}

// s4Add files a task and returns its id.
func s4Add(t *testing.T, a *bintest.Actor, title string, flags ...string) string {
	t.Helper()
	res := s4Run[api.AddResult](t, a, append([]string{"add", title}, flags...)...)
	if res.Created == nil || res.Created.ID == "" {
		t.Fatalf("add %q created nothing: %+v", title, res)
	}
	return res.Created.ID
}

// s4Close takes a task by name and finishes it.
func s4Close(t *testing.T, a *bintest.Actor, task, outcome, evidence string) {
	t.Helper()
	s4Run[api.ClaimResult](t, a, "claim", task)
	if res := s4Run[api.DoneResult](t, a, "done", task, "--outcome", outcome, "--evidence", evidence); res.Task.Status != api.StatusDone {
		t.Fatalf("done %s left it %s", task, res.Task.Status)
	}
}

// s4Ready returns the ready queue, all of it.
func s4Ready(t *testing.T, a *bintest.Actor) api.ReadyResult {
	t.Helper()
	return s4Run[api.ReadyResult](t, a, "ready", "--limit", "100")
}

// s4Task returns one task as show sees it.
func s4Task(t *testing.T, a *bintest.Actor, task string) api.TaskDetail {
	t.Helper()
	res := s4Run[api.ShowResult](t, a, "show", task)
	if res.Brief == nil {
		t.Fatalf("show %s returned no brief", task)
	}
	return res.Brief.Task
}

// s4Fails checks a --json run that has to fail: the error class, the exit code that
// goes with it, and that the error says what to do next. It returns the error.
func s4Fails(t *testing.T, r bintest.Result, want api.Code) *api.Error {
	t.Helper()
	e := r.Err()
	if e == nil {
		t.Fatalf("exit %d and no error document, want a %s error\n--- stdout\n%s--- stderr\n%s", r.Code, want, r.Stdout, r.Stderr)
	}
	if e.Code != want || r.Code != want.ExitCode() {
		t.Errorf("failed as %s with exit %d, want %s with exit %d: %s", e.Code, r.Code, want, want.ExitCode(), e.Message)
	}
	if len(e.Hints) == 0 {
		t.Errorf("the error has no hint that says what to do next: %+v", e)
	}
	return e
}

func s4IDs(tasks []api.TaskSummary) []string {
	ids := make([]string, len(tasks))
	for i, task := range tasks {
		ids[i] = task.ID
	}
	return ids
}

func s4QuestionIDs(qs []api.Question) []string {
	ids := make([]string, len(qs))
	for i, q := range qs {
		ids[i] = q.ID
	}
	return ids
}

// s4SameSet reports whether two lists of ids hold the same ids, in any order.
func s4SameSet(a, b []string) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(a, b)
}

// s4SmallDay puts a little into a backlog, so that a digest of it has something to
// say: one task filed by an agent and finished.
func s4SmallDay(t *testing.T, a *bintest.Actor) {
	t.Helper()
	task := s4Add(t, a, "Export reports as CSV", "--done-when", "a report downloads as CSV from the reports page")
	s4Close(t, a, task, "CSV export works", "exported the March report: 1,204 rows")
}

// s4Append adds text to the end of a file.
func s4Append(t *testing.T, path, text string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(text); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

// s4SectionLabels are the sections of the digest in the order of the spec's sentence,
// with the YOURS that DECISIONS adds to what needs the person.
var s4SectionLabels = []string{"NEEDS YOU", "YOURS", "DONE", "STUCK", "NEW", "GROOMED"}

// s4Labels returns the labels that begin a line of the digest text, in the order in
// which they come.
func s4Labels(text string) []string {
	var found []string
	for _, line := range strings.Split(text, "\n") {
		for _, label := range s4SectionLabels {
			if line == label || strings.HasPrefix(line, label+" ") {
				found = append(found, label)
			}
		}
	}
	return found
}

// s4Section finds the section of the digest text whose first line begins with label
// ("DONE 6") and returns that line and the indented lines under it. It reports the
// test as failed when there is no such line, or more than one.
func s4Section(t *testing.T, text, label string) (first string, more []string) {
	t.Helper()
	lines := strings.Split(text, "\n")
	at := -1
	for i, line := range lines {
		if line == label || strings.HasPrefix(line, label+" ") {
			if at >= 0 {
				t.Errorf("the digest has two lines that begin with %q:\n%s", label, text)
			}
			at = i
		}
	}
	if at < 0 {
		t.Errorf("the digest has no line that begins with %q:\n%s", label, text)
		return "", nil
	}
	for _, line := range lines[at+1:] {
		if !strings.HasPrefix(line, " ") {
			break
		}
		more = append(more, line)
	}
	return lines[at], more
}

// s4AnyLine reports whether one of the lines holds all the fragments.
func s4AnyLine(lines []string, fragments ...string) bool {
	for _, line := range lines {
		all := true
		for _, fragment := range fragments {
			all = all && strings.Contains(line, fragment)
		}
		if all {
			return true
		}
	}
	return false
}

func s4FirstLine(text string) string {
	first, _, _ := strings.Cut(text, "\n")
	return first
}

// s4JSON renders a value as JSON, for comparing two typed results as a whole.
func s4JSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("encoding %T: %v", v, err)
	}
	return string(b)
}

// s4Hook is the webhook of a test: a web server on loopback that keeps what is sent to
// it. Everything after the host stands for the secret part of a real webhook address.
type s4Hook struct {
	URL   string // the whole address, as it goes into the environment
	Path  string // the secret parts of it
	Query string

	mu    sync.Mutex
	posts []s4Post
}

// s4Post is one request the webhook received.
type s4Post struct {
	Method string
	Path   string
	Query  string
	Header http.Header
	Body   []byte
}

// s4NewHook starts a webhook that records every request and then answers with answer,
// or with 200 when answer is nil. It is closed when the test ends.
func s4NewHook(t *testing.T, answer http.HandlerFunc) *s4Hook {
	t.Helper()
	h := &s4Hook{Path: "/hooks/T04S4/B09DIGEST/s3cr3tPartOfTheAddress", Query: "key=an0therS3cr3tInTheQuery"}
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		h.mu.Lock()
		h.posts = append(h.posts, s4Post{Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery, Header: r.Header.Clone(), Body: body})
		h.mu.Unlock()
		if answer != nil {
			answer(rw, r)
			return
		}
		io.WriteString(rw, "ok")
	}))
	t.Cleanup(srv.Close)
	h.URL = srv.URL + h.Path + "?" + h.Query
	return h
}

// Posts returns what the webhook has received so far.
func (h *s4Hook) Posts() []s4Post {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.posts)
}

// s4Elsewhere is an address on the webhook's server that nobody configured.
const s4Elsewhere = "/elsewhere"

// s4NothingElsewhere checks that the digest went to the configured address only
// (SPEC: "posts the same text to a configured webhook").
func s4NothingElsewhere(t *testing.T, hook *s4Hook) {
	t.Helper()
	for _, post := range hook.Posts() {
		if post.Path != hook.Path {
			t.Errorf("a %s request went to %s on the webhook's server, an address nobody configured", post.Method, post.Path)
		}
	}
}

// s4Payload is what --push sends (DESIGN 5, digest).
type s4Payload struct {
	Project string           `json:"project"`
	Since   time.Time        `json:"since"`
	Until   time.Time        `json:"until"`
	Text    string           `json:"text"`
	Digest  api.DigestResult `json:"digest"`
}

// s4Decode reads a post as the payload of DESIGN 5: one JSON object with the five
// members "project", "since", "until", "text" and "digest".
func s4Decode(t *testing.T, post s4Post) s4Payload {
	t.Helper()
	var members map[string]json.RawMessage
	if err := json.Unmarshal(post.Body, &members); err != nil {
		t.Fatalf("the webhook got a body that is not a JSON object: %v\n%s", err, post.Body)
	}
	for _, name := range []string{"project", "since", "until", "text", "digest"} {
		if _, ok := members[name]; !ok {
			t.Errorf("the posted JSON has no %q member:\n%s", name, post.Body)
		}
	}
	var p s4Payload
	if err := json.Unmarshal(post.Body, &p); err != nil {
		t.Fatalf("the posted JSON does not have the shape of DESIGN 5: %v\n%s", err, post.Body)
	}
	return p
}

// s4Private checks what a push must keep to itself. The address of the webhook is a
// secret (DESIGN 5: "webhook URLs are secrets"), so the command does not print its
// secret parts, whether the push worked or not. And the webhook is not the Bycatch server:
// the bearer token never goes there (DESIGN 8: "The client sends the token only to the
// server named by BYCATCH_SERVER").
func s4Private(t *testing.T, w *bintest.World, hook *s4Hook, post s4Post, r bintest.Result) {
	t.Helper()
	for _, secret := range []string{hook.Path, hook.Query} {
		if strings.Contains(r.Stdout, secret) || strings.Contains(r.Stderr, secret) {
			t.Errorf("the command printed a secret part of the webhook address (%s):\n--- stdout\n%s--- stderr\n%s", secret, r.Stdout, r.Stderr)
		}
	}
	if auth := post.Header.Get("Authorization"); auth != "" {
		t.Errorf("the webhook was sent an Authorization header: %q", auth)
	}
	if w.Token != "" {
		for name, values := range post.Header {
			if strings.Contains(strings.Join(values, "\n"), w.Token) {
				t.Errorf("the webhook was sent the server's bearer token in the %s header", name)
			}
		}
		if bytes.Contains(post.Body, []byte(w.Token)) {
			t.Errorf("the webhook was sent the server's bearer token in the body")
		}
	}
}
