package scenario

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/bintest"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

// Scenario 2 of docs/SPEC.md, near-duplicate follow-up:
//
//	"Two sessions notice the same flaky test and file it in different words. The second
//	add creates nothing and lists the likely match. With --dup-of, the second report
//	becomes a note on the first task. A match against a recently closed task shows its
//	outcome, so the agent can reopen it as a regression."
//
//	$ bycatch add "Login test fails randomly"
//	? likely match, nothing created yet
//	  T-41 open "Fix flaky login test"
//	       filed 2h ago, session a3
//	  choose: --dup-of | --related | --new
//	$ bycatch add "Login test fails randomly" --dup-of T-41
//	+ note added to T-41
//
// Every test below starts where the transcript starts: one session has filed the first
// title, and another files the second. What differs is what the second session does
// next, so each test has a backlog of its own. The duplicate check is the binary's own
// ranker; nothing is faked. The two titles are the spec's.
const (
	s2First  = "Fix flaky login test"
	s2Second = "Login test fails randomly"
)

// The stop itself. SPEC: "The second add creates nothing and lists the likely match."
// SPEC, conventions: "Distinct exit codes for 'nothing created, candidates found' …".
func TestS2SecondReportCreatesNothingAndListsTheLikelyMatch(t *testing.T) {
	bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
		a3, b7 := s2Sessions(w)
		first := s2File(t, a3, s2First, "--done-when", "passes 50 consecutive runs")
		w.Advance(2 * time.Hour)
		before := s2Backlog(t, b7)

		// As the transcript shows it: exit code 4, the match on stderr, no result.
		r := b7.Run("add", s2Second).Exit(api.ExitCandidates)
		if r.Stdout != "" {
			t.Errorf("a stopped add printed a result:\n%s", r.Stdout)
		}
		lines := strings.Split(strings.TrimRight(r.Stderr, "\n"), "\n")
		//	? likely match, nothing created yet
		if !strings.HasPrefix(lines[0], "? ") || !s2InOrder(lines[0], "nothing", "created") {
			t.Errorf("the first line should be the question that nothing was created yet, got %q", lines[0])
		}
		//	  T-41 open "Fix flaky login test"
		//	       filed 2h ago, session a3
		at := s2Line(lines, first+` open "`+s2First+`"`)
		if at < 0 || at+1 >= len(lines) || !s2InOrder(lines[at+1], "filed 2h ago", "session a3") {
			t.Errorf("the match should be listed as\n  %s open %q\n       filed 2h ago, session a3\ngot:\n%s", first, s2First, r.Stderr)
		}
		//	  choose: --dup-of | --related | --new
		// DESIGN section 7 gives the same line with the match's id, so that each choice is a
		// flag the session can add as it stands: "choose: rerun with --dup-of T-41 |
		// --related T-41 | --new".
		last := strings.TrimSpace(lines[len(lines)-1])
		if !strings.HasPrefix(last, "choose:") || !s2InOrder(last, "--dup-of "+first, "|", "--related "+first, "|", "--new") {
			t.Errorf("the last line should offer --dup-of %s | --related %s | --new, got %q", first, first, last)
		}

		// The same stop as --json: the error of class candidates carries the match, with
		// who filed it and when (DESIGN rule 8: "a live one with who filed it and when").
		e := s2Stop(t, b7, s2Second)
		if len(e.Candidates) != 1 {
			t.Fatalf("the stop lists %d candidates, want the one task there is: %+v", len(e.Candidates), e.Candidates)
		}
		c := e.Candidates[0]
		if c.ID != first || c.Title != s2First || c.Status != api.StatusOpen || c.State != api.StateReady {
			t.Errorf("the candidate is %s %s/%s %q, want %s open/ready %q", c.ID, c.Status, c.State, c.Title, first, s2First)
		}
		if c.Actor != "claude-code" || c.Session != "a3" || !c.FiledAt.Equal(bintest.Start) {
			t.Errorf("the candidate was filed by %s, session %s, at %v; want claude-code, a3, %v", c.Actor, c.Session, c.FiledAt, bintest.Start)
		}
		if c.Score <= 0 || c.Score > 1 {
			t.Errorf("the candidate's score is %v, want it in (0,1]", c.Score)
		}
		// DESIGN section 7: "Every error has at least one hint that is a runnable command or
		// a plain next step. Two alternatives are two hint lines, never one line joined
		// with |." The three ways on are three hints.
		for _, flag := range []string{"--dup-of " + first, "--related " + first, "--new"} {
			if s2Hint(e, flag) < 0 {
				t.Errorf("no hint offers %s: %q", flag, e.Hints)
			}
		}
		for _, h := range e.Hints {
			if strings.Contains(h, " | ") {
				t.Errorf("a hint joins alternatives with |: %q", h)
			}
		}

		// "creates nothing": the same tasks and the same log as before the two attempts.
		after := s2Backlog(t, b7)
		if len(after.Tasks) != 1 || len(after.Tasks) != len(before.Tasks) {
			t.Errorf("%d tasks before the stopped adds, %d after; want 1 and 1", len(before.Tasks), len(after.Tasks))
		}
		s2Unchanged(t, "two stopped adds", before, after)

		// The first session may well be at work on it by now. A task that is held is as
		// much a match as one that waits in the queue (DESIGN rule 8: "among live tasks").
		a3.Run("claim", first).OK()
		e = s2Stop(t, b7, s2Second)
		if len(e.Candidates) != 1 || e.Candidates[0].ID != first || e.Candidates[0].Status != api.StatusActive {
			t.Errorf("with %s claimed the stop should list it as active: %+v", first, e.Candidates)
		}
		if got := len(s2Backlog(t, b7).Tasks); got != 1 {
			t.Errorf("the backlog holds %d tasks, want 1", got)
		}
	})
}

// The easy case of the scenario: the second session files it in the very words of the
// first. SPEC, commands: add "stops and shows likely duplicates before creating"; rule
// 8: "add creates nothing when strong candidates exist". No candidate is likelier than a
// live task with the same title, whether that title has four words or two. Grooming does
// not catch what add lets through: DECISIONS has it report only the pairs that add
// stopped first, because "every such pair passes through it".
func TestS2SameWordsAreStoppedToo(t *testing.T) {
	for _, title := range []string{s2First, "Refactor auth", "Add dark mode"} {
		t.Run(title, func(t *testing.T) {
			bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
				a3, b7 := s2Sessions(w)
				first := s2File(t, a3, title, "--done-when", "as the title says")
				w.Advance(2 * time.Hour)

				r := b7.JSON(nil, "add", title)
				if e := r.Err(); r.Code != api.ExitCandidates || e == nil || len(e.Candidates) != 1 || e.Candidates[0].ID != first {
					t.Errorf("add %q, the title of %s, again: exit %d, want %d and %s as the match\n%s",
						title, first, r.Code, api.ExitCandidates, first, r.Stdout)
				}
				if got := len(s2Backlog(t, b7).Tasks); got != 1 {
					t.Errorf("the backlog holds %d tasks titled %q, want 1", got, title)
				}
			})
		})
	}
}

// The rerun the stop asks for. SPEC: "With --dup-of, the second report becomes a note on
// the first task."
//
//	$ bycatch add "Login test fails randomly" --dup-of T-41
//	+ note added to T-41
func TestS2DupOfMakesTheSecondReportANoteOnTheFirstTask(t *testing.T) {
	bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
		a3, b7 := s2Sessions(w)
		first := s2File(t, a3, s2First, "--done-when", "passes 50 consecutive runs")
		w.Advance(2 * time.Hour)
		s2Stop(t, b7, s2Second)

		r := b7.Run("add", s2Second, "--dup-of", first).OK()
		if !strings.HasPrefix(r.Stdout, "+ note added to "+first) {
			t.Errorf("want the line %q, got:\n%s", "+ note added to "+first, r.Stdout)
		}

		// Nothing was created: the backlog still holds the one task …
		store := s2Backlog(t, b7)
		if len(store.Tasks) != 1 || store.Tasks[0].ID != first {
			t.Fatalf("the backlog holds %d tasks after --dup-of, want only %s", len(store.Tasks), first)
		}
		// … and the report is a note on it, written by the session that reported.
		b := s2Brief(t, a3, first)
		if len(b.Notes) != 1 {
			t.Fatalf("%s has %d notes, want the one report: %+v", first, len(b.Notes), b.Notes)
		}
		n := b.Notes[0]
		if n.Kind != api.NoteProgress || n.Auto || n.Actor != "codex" || n.Session != "b7" || !strings.Contains(n.Body, s2Second) {
			t.Errorf("the note is %+v; want a progress note by codex, session b7, holding %q", n, s2Second)
		}
		// DESIGN section 3: the title of a folded report becomes an alias of the task.
		if len(b.Task.Aliases) != 1 || b.Task.Aliases[0] != s2Second {
			t.Errorf("aliases of %s = %q, want the second report's title", first, b.Task.Aliases)
		}
		if b.Task.Title != s2First || b.Task.State != api.StateReady {
			t.Errorf("the first task is now %q, %s; it should be itself, and ready", b.Task.Title, b.Task.State)
		}
		// DESIGN section 6: the log has `add_dup`, "a report folded into an existing task".
		if ev := s2Event(store, "add_dup", first); ev == nil || ev.Session != "b7" || ev.Actor != "codex" {
			t.Errorf("the log has no add_dup event on %s by codex, session b7: %+v", first, ev)
		}

		// A third session sees the same failure and reports it in full. DESIGN rule 8:
		// "S gets a progress note with the report (title, why, who), an alias tag with the
		// title and the report's keywords. The rest of the report (done-when, priority,
		// links, labels, paths) is not copied; NotApplied lists it with the update command
		// that would apply it."
		c2 := w.Actor("claude-code", "agent", "c2")
		const why, criterion = "Seen twice on main since Monday.", "CI is green ten times in a row"
		var res api.AddResult
		c2.JSON(&res, "add", s2Second, "--why", why, "--done-when", criterion, "--priority", "1",
			"--label", "ci", "--keyword", "intermittent", "--dup-of", first).OK()
		if res.Created != nil || res.Noted == nil || res.Noted.Task.ID != first || res.Noted.NoteID == 0 {
			t.Fatalf("--dup-of should report a note on %s and nothing created: %+v", first, res)
		}
		b = s2Brief(t, a3, first)
		if len(b.Notes) != 2 || b.Notes[0].ID != res.Noted.NoteID {
			t.Fatalf("%s should have two notes, the new report first: %+v", first, b.Notes)
		}
		if n := b.Notes[0]; !strings.Contains(n.Body, s2Second) || !strings.Contains(n.Body, why) || n.Actor != "claude-code" || n.Session != "c2" {
			t.Errorf("the note should hold the report's title and why, by claude-code, session c2: %+v", n)
		}
		if len(b.Task.Keywords) != 1 || b.Task.Keywords[0] != "intermittent" {
			t.Errorf("keywords of %s = %q, want the report's keyword", first, b.Task.Keywords)
		}
		if len(b.Task.DoneWhen) != 1 || b.Task.Priority != 2 || len(b.Task.Labels) != 0 {
			t.Errorf("done-when, priority and labels of the report were copied: %d criteria, priority %d, labels %q",
				len(b.Task.DoneWhen), b.Task.Priority, b.Task.Labels)
		}
		update := brand.Cmd("update", first)
		for _, part := range []string{"--done-when", "--priority 1", "--label ci"} {
			if s2Entry(res.NotApplied, update, part) == "" {
				t.Errorf("NotApplied does not give %q with %s: %q", update, part, res.NotApplied)
			}
		}
		// The command it gives does apply what was left out: run as printed, it adds
		// the report's criterion to the task.
		if entry := s2Entry(res.NotApplied, update, "--done-when"); entry != "" {
			c2.Run(s2Command(t, entry[strings.Index(entry, update):])...).OK()
			b = s2Brief(t, a3, first)
			if len(b.Task.DoneWhen) != 2 || b.Task.DoneWhen[1].Text != criterion {
				t.Errorf("after %q the criteria are %+v, want %q added", entry, b.Task.DoneWhen, criterion)
			}
		}
		if got := len(s2Backlog(t, b7).Tasks); got != 1 {
			t.Errorf("the backlog holds %d tasks after two folded reports, want 1", got)
		}
	})
}

// Why the report's title is kept. DESIGN section 3: an alias is "the title of a report
// folded into this task; searched as an alternative title so the next paraphrase still
// matches"; rule 8: "folding a report into a task never makes the next match weaker."
// Here a session describes the same failure in words so far from the task's title that
// the check does not connect the two (a second backlog shows that). Once that report is
// folded into the task, the next session to use those words is shown the task.
func TestS2FoldedReportIsFoundByItsOwnWords(t *testing.T) {
	const words = "Auth suite times out on CI"
	bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
		// Without the fold, a report in those words is filed without a stop.
		control := bintest.NewWorld(t, w.Mode)
		a3, b7 := s2Sessions(control)
		s2File(t, a3, s2First, "--done-when", "passes 50 consecutive runs")
		s2File(t, b7, words)

		// A session that knows it is the same failure folds its report into the task.
		a3, b7 = s2Sessions(w)
		first := s2File(t, a3, s2First, "--done-when", "passes 50 consecutive runs")
		b7.Run("add", words, "--dup-of", first).OK()

		// The next session to use those words is shown the task.
		c2 := w.Actor("claude-code", "agent", "c2")
		e := s2Stop(t, c2, words)
		if len(e.Candidates) != 1 || e.Candidates[0].ID != first || e.Candidates[0].Title != s2First {
			t.Errorf("the stop should list %s %q, found through its alias: %+v", first, s2First, e.Candidates)
		}
		if got := len(s2Backlog(t, c2).Tasks); got != 1 {
			t.Errorf("the backlog holds %d tasks, want 1", got)
		}
	})
}

// A report filed as new work and later merged into the first task is gone as a task: its
// title lives on as an alias of the task that survived. DESIGN rule 8: candidates are
// live tasks and "tasks closed in the last 30 days that were not merged away";
// DECISIONS, Duplicates: "Candidates exclude tasks merged away (their survivor carries
// their title)". So the next session to report it in those very words is shown the
// survivor, once, and not the canceled copy; and the copy takes no reports. When the
// merge is undone (SPEC, scenario 3: "every merge can be undone"), the copy is work of
// its own again and a match again.
func TestS2MergedAwayTaskIsNotACandidate(t *testing.T) {
	bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
		a3, b7 := s2Sessions(w)
		// A backlog that holds other work too, as a real one does (see
		// TestS2StopListsAtMostThreeCandidates on why that matters to the check).
		s2File(t, a3, "Add CSV export to the billing page", "--done-when", "the billing page downloads a CSV")
		s2File(t, a3, "Bump parser dependency", "--done-when", "go.mod names parser v2 and the build passes")
		s2File(t, a3, "Document the export flag", "--done-when", "the README shows the flag with an example")
		first := s2File(t, a3, s2First, "--done-when", "passes 50 consecutive runs")
		second := s2File(t, b7, s2Second, "--done-when", "CI is green ten times in a row", "--new")

		// The second session sees that it is the same work after all and merges its task.
		var merged api.CancelResult
		b7.JSON(&merged, "cancel", second, "--dup-of", first).OK()
		if merged.MergedInto != first || merged.Undo == "" {
			t.Fatalf("the merge of %s into %s: %+v", second, first, merged)
		}
		w.Advance(24 * time.Hour)

		// A third session reports it in the merged task's own words: the survivor is the
		// one match.
		c2 := w.Actor("claude-code", "agent", "c2")
		e := s2Stop(t, c2, s2Second)
		if got := s2CandidateIDs(e); len(got) != 1 || got[0] != first {
			t.Errorf("the stop lists %q, want only %s, which %s was merged into", got, first, second)
		}
		r := c2.Run("add", s2Second).Exit(api.ExitCandidates)
		for _, line := range strings.Split(r.Stderr, "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), second+" ") {
				t.Errorf("the stop lists the merged-away %s:\n%s", second, r.Stderr)
			}
		}

		// Nor can a report be folded into the copy: rule 8, "--dup-of S (S live or
		// done)". The refusal points at the survivor, and nothing is written.
		before := s2Backlog(t, c2)
		refused := c2.JSON(nil, "add", s2Second, "--dup-of", second).Exit(api.ExitConflict)
		if e := refused.Err(); e == nil || e.Code != api.CodeConflict || !strings.Contains(e.Message+strings.Join(e.Hints, "\n"), first) {
			t.Errorf("--dup-of the merged-away %s: %+v, want a conflict that names %s", second, e, first)
		}
		s2Unchanged(t, "a refused --dup-of", before, s2Backlog(t, c2))

		// The merge is undone with the command it printed: the two are two live tasks
		// again, and the report matches both.
		b7.Run(s2Command(t, merged.Undo)...).OK()
		e = s2Stop(t, c2, s2Second)
		if got := s2CandidateIDs(e); len(got) != 2 || !s2Has(got, first) || !s2Has(got, second) {
			t.Errorf("after the undo the stop lists %q, want %s and %s", got, first, second)
		}
		if got := len(s2Backlog(t, c2).Tasks); got != 5 {
			t.Errorf("the backlog holds %d tasks, want the 5 that were filed", got)
		}
	})
}

// The second choice of the stop. DESIGN rule 8: "--related S: created and linked related
// to S."
func TestS2RelatedFilesTheSecondReportLinkedToTheFirst(t *testing.T) {
	bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
		a3, b7 := s2Sessions(w)
		first := s2File(t, a3, s2First, "--done-when", "passes 50 consecutive runs")
		w.Advance(2 * time.Hour)
		s2Stop(t, b7, s2Second)

		var res api.AddResult
		b7.JSON(&res, "add", s2Second, "--related", first).OK()
		if res.Created == nil || res.Noted != nil || res.Created.Title != s2Second {
			t.Fatalf("--related should create the task: %+v", res)
		}
		second := res.Created.ID
		if len(res.Similar) != 0 {
			t.Errorf("--related named the match, so nothing was overridden; similar = %+v", res.Similar)
		}
		if got := len(s2Backlog(t, b7).Tasks); got != 2 {
			t.Errorf("the backlog holds %d tasks, want 2", got)
		}
		// The link is seen from both ends.
		if got := s2IDs(s2Brief(t, b7, second).Related); len(got) != 1 || got[0] != first {
			t.Errorf("%s is related to %q, want %s", second, got, first)
		}
		if got := s2IDs(s2Brief(t, b7, first).Related); len(got) != 1 || got[0] != second {
			t.Errorf("%s is related to %q, want %s", first, got, second)
		}
		// Linked on purpose is not a suspected duplicate: grooming has no pair to report.
		if pairs := s2Pairs(s2Groom(t, b7)); len(pairs) != 0 {
			t.Errorf("groom reports %v as duplicates although they were filed as related", pairs)
		}
	})
}

// DESIGN rule 8: "--related S … answers the question for S only", and "if any strong
// candidate is named by neither --related nor --dup-of, and --new is not given, nothing
// is created". DECISIONS, Duplicates: "an agent linking a follow-up to its current task
// would then skip a duplicate it was never shown."
func TestS2RelatedAnswersOnlyForTheTaskItNames(t *testing.T) {
	bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
		a3, b7 := s2Sessions(w)
		// A backlog that holds other work too, as a real one does.
		s2File(t, a3, "Add CSV export to the billing page", "--done-when", "the billing page downloads a CSV")
		s2File(t, a3, "Bump parser dependency", "--done-when", "go.mod names parser v2 and the build passes")
		s2File(t, a3, "Document the export flag", "--done-when", "the README shows the flag with an example")
		// Two live tasks about the same flaky test: the second was filed with --new.
		first := s2File(t, a3, s2First, "--done-when", "passes 50 consecutive runs")
		second := s2File(t, b7, s2Second, "--done-when", "CI is green ten times in a row", "--new")

		// A third session reports it once more: both are likely matches.
		c2 := w.Actor("claude-code", "agent", "c2")
		e := s2Stop(t, c2, s2Second)
		if got := s2CandidateIDs(e); len(got) != 2 || !s2Has(got, first) || !s2Has(got, second) {
			t.Fatalf("the stop lists %q, want %s and %s", got, first, second)
		}
		// Naming one of them answers for that one only.
		before := len(s2Backlog(t, c2).Tasks)
		e = s2Stop(t, c2, s2Second, "--related", first)
		if got := s2CandidateIDs(e); len(got) != 1 || got[0] != second {
			t.Errorf("with --related %s the stop lists %q, want only %s", first, got, second)
		}
		if after := len(s2Backlog(t, c2).Tasks); after != before {
			t.Errorf("%d tasks before the stopped add, %d after", before, after)
		}
		// Naming both files it, linked to both.
		third := s2File(t, c2, s2Second, "--related", first, "--related", second)
		if got := s2IDs(s2Brief(t, c2, third).Related); len(got) != 2 || !s2Has(got, first) || !s2Has(got, second) {
			t.Errorf("%s is related to %q, want %s and %s", third, got, first, second)
		}
	})
}

// DESIGN rule 8: "nothing is created and the error is candidates (exit 4), listing up to
// 3". Four live tasks describe the same flaky test, each filed with --new; a fifth report
// is shown three of them. (The other work in the backlog is there because the ranker
// weighs a word by how few tasks mention it: in a backlog that holds nothing but these
// tasks their shared words would weigh too little to count as a match.)
func TestS2StopListsAtMostThreeCandidates(t *testing.T) {
	bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
		a3, b7 := s2Sessions(w)
		for _, other := range []string{
			"Add CSV export to the billing page", "Bump parser dependency", "Document the export flag",
			"Cache module downloads on the CI runners", "Remove the v1 API endpoints",
			"Translate the onboarding emails into French", "Rotate the staging database password",
			"Upgrade the charting library", "Archive last year's invoices", "Speed up the nightly backup",
			"Rename the settings menu entries", "Add dark mode to the dashboard",
		} {
			s2File(t, a3, other, "--done-when", "as the title says")
		}
		alike := []string{s2File(t, a3, s2First, "--done-when", "passes 50 consecutive runs")}
		for _, title := range []string{s2Second, "Login test randomly fails", "Login test is flaky"} {
			alike = append(alike, s2File(t, b7, title, "--done-when", "CI is green ten times in a row", "--new"))
		}

		c2 := w.Actor("claude-code", "agent", "c2")
		e := s2Stop(t, c2, s2Second)
		listed := s2CandidateIDs(e)
		if len(listed) != 3 {
			t.Errorf("the stop lists %d candidates, want 3: %q", len(listed), listed)
		}
		for i, id := range listed {
			if !s2Has(alike, id) || s2Has(listed[:i], id) {
				t.Errorf("the stop lists %q; want three different tasks out of %q", listed, alike)
			}
		}
		// All four were matches: filing it anyway names each of them as overridden.
		var res api.AddResult
		c2.JSON(&res, "add", s2Second, "--new").OK()
		if res.Created == nil || len(res.Similar) != len(alike) {
			t.Errorf("--new should name all %d tasks it was filed in spite of: %+v", len(alike), res.Similar)
		}
	})
}

// The third choice. DESIGN rule 8: "--new: created; each strong candidate is recorded in
// suspect so grooming reports the pair until it is merged, linked related, or one of the
// two closes." Each of the three ways out is run once.
func TestS2NewFilesItAnywayAndGroomReportsThePair(t *testing.T) {
	ways := []struct {
		name   string
		settle func(a *bintest.Actor, first, second string)
	}{
		{"until merged", func(a *bintest.Actor, first, second string) {
			a.Run("cancel", second, "--dup-of", first).OK()
		}},
		{"until linked related", func(a *bintest.Actor, first, second string) {
			a.Run("update", second, "--related", first).OK()
		}},
		{"until one closes", func(a *bintest.Actor, first, second string) {
			a.Run("done", first, "--outcome", "pinned the clock in auth tests", "--evidence", "50 green runs locally; CI run 812").OK()
		}},
	}
	for _, way := range ways {
		t.Run(way.name, func(t *testing.T) {
			bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
				a3, b7 := s2Sessions(w)
				first := s2File(t, a3, s2First, "--done-when", "passes 50 consecutive runs")
				w.Advance(2 * time.Hour)
				s2Stop(t, b7, s2Second, "--done-when", "CI is green ten times in a row")

				// "created": the same command with --new goes through and says what it
				// was filed in spite of.
				var res api.AddResult
				b7.JSON(&res, "add", s2Second, "--done-when", "CI is green ten times in a row", "--new").OK()
				if res.Created == nil || res.Noted != nil {
					t.Fatalf("--new should create the task: %+v", res)
				}
				second := res.Created.ID
				if len(res.Similar) != 1 || res.Similar[0].ID != first {
					t.Errorf("the result should name %s as the match that was overridden: %+v", first, res.Similar)
				}
				if got := len(s2Backlog(t, b7).Tasks); got != 2 {
					t.Errorf("the backlog holds %d tasks, want 2", got)
				}

				// Grooming reports the pair, earlier task first, with the two commands
				// that settle it (DESIGN section 5, groom: `bycatch cancel B --dup-of A` ·
				// `bycatch update B --related A`).
				g := s2Groom(t, a3)
				var pair *api.Finding
				for i, f := range g.Findings {
					if f.Kind == api.FindingDuplicates {
						pair = &g.Findings[i]
					}
				}
				if pair == nil || g.Total != 1 || len(g.Findings) != 1 {
					t.Fatalf("groom should report the one pair and nothing else: %+v", g)
				}
				if len(pair.IDs) != 2 || pair.IDs[0] != first || pair.IDs[1] != second || pair.Reason == "" {
					t.Errorf("the finding is %+v, want ids %s and %s and a reason", *pair, first, second)
				}
				want := []string{brand.Cmd("cancel", second, "--dup-of", first), brand.Cmd("update", second, "--related", first)}
				if len(pair.Suggest) != 2 || pair.Suggest[0] != want[0] || pair.Suggest[1] != want[1] {
					t.Errorf("the finding suggests %q, want %q", pair.Suggest, want)
				}
				a3.Run("groom", "--check").Exit(api.ExitFindings)

				// Work on one of the two does not settle the question. DESIGN section 5,
				// groom: "a suspect pair, both live"; section 3: "Live means open or
				// active". The first session takes its task, and the pair is still there.
				a3.Run("claim", first).OK()
				if pairs := s2Pairs(s2Groom(t, b7)); len(pairs) != 1 || len(pairs[0]) != 2 || pairs[0][0] != first || pairs[0][1] != second {
					t.Errorf("with %s at work groom reports the pairs %v, want %s ~ %s", first, pairs, first, second)
				}

				// "until it is merged, linked related, or one of the two closes."
				way.settle(a3, first, second)
				if g := s2Groom(t, a3); g.Total != 0 || len(g.Findings) != 0 {
					t.Errorf("groom still reports %+v", g.Findings)
				}
				a3.Run("groom", "--check").OK()
			})
		})
	}
}

// SPEC: "A match against a recently closed task shows its outcome, so the agent can
// reopen it as a regression." DESIGN rule 8: the stop lists "a done one with its outcome
// and `bycatch reopen S --because "…"`"; and for --dup-of, "if S is done the hints include
// the reopen command."
func TestS2MatchAgainstARecentlyClosedTaskShowsItsOutcome(t *testing.T) {
	const outcome, evidence = "pinned the clock in auth tests", "50 green runs locally; CI run 812"
	const regression = "fails again on CI since the clock change, about 1 run in 10"
	bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
		a3, b7 := s2Sessions(w)
		first := s2File(t, a3, s2First, "--done-when", "passes 50 consecutive runs")
		a3.Run("claim", first).OK()
		w.Advance(time.Hour)
		a3.Run("done", first, "--outcome", outcome, "--evidence", evidence).OK()
		closed := w.Now()

		// Three days later the test is flaky again and another session reports it.
		w.Advance(3 * 24 * time.Hour)
		reopen := brand.Cmd("reopen", first, "--because")

		// As text, in the shape DESIGN section 7 fixes:
		//	  T-38 done 3d ago "Stabilise auth tests" — outcome: pinned the clock in auth tests
		//	       if it is back: bycatch reopen T-38 --because "..."
		r := b7.Run("add", s2Second).Exit(api.ExitCandidates)
		lines := strings.Split(strings.TrimRight(r.Stderr, "\n"), "\n")
		at := s2Line(lines, first+" done 3d ago", `"`+s2First+`"`, outcome)
		if at < 0 || at+1 >= len(lines) || !strings.Contains(lines[at+1], reopen) {
			t.Errorf("the match should be listed as done, with its outcome, and under it %q; got:\n%s", reopen, r.Stderr)
		}

		// As --json: the candidate carries the outcome and when it was closed.
		e := s2Stop(t, b7, s2Second)
		if len(e.Candidates) != 1 {
			t.Fatalf("the stop lists %d candidates, want 1: %+v", len(e.Candidates), e.Candidates)
		}
		c := e.Candidates[0]
		if c.ID != first || c.Status != api.StatusDone || c.Outcome != outcome {
			t.Errorf("the candidate is %s %s with outcome %q, want %s done with %q", c.ID, c.Status, c.Outcome, first, outcome)
		}
		if c.ClosedAt == nil || !c.ClosedAt.Equal(closed) {
			t.Errorf("the candidate was closed at %v, want %v", c.ClosedAt, closed)
		}
		if s2Hint(e, reopen) < 0 {
			t.Errorf("no hint gives %q: %q", reopen, e.Hints)
		}
		if got := len(s2Backlog(t, b7).Tasks); got != 1 {
			t.Fatalf("the backlog holds %d tasks after the stopped add, want 1", got)
		}

		// The session puts its report on the closed task, and is told again how to
		// reopen it.
		var noted api.AddResult
		b7.JSON(&noted, "add", s2Second, "--dup-of", first).OK()
		if noted.Noted == nil || noted.Noted.Task.ID != first || noted.Noted.Task.Status != api.StatusDone {
			t.Fatalf("--dup-of on the done task: %+v", noted)
		}
		if s2Entry(noted.Hints, reopen) == "" {
			t.Errorf("the result of --dup-of on a done task should say how to reopen it: %q", noted.Hints)
		}

		// "so the agent can reopen it as a regression": the task is live again and
		// carries the specific failure.
		var back api.ReopenResult
		b7.JSON(&back, "reopen", first, "--because", regression).OK()
		if back.Task.ID != first || back.Task.Status != api.StatusOpen || back.Task.State != api.StateReady || back.Undid != "" {
			t.Errorf("after reopen: %+v, want %s open and ready", back, first)
		}
		b := s2Brief(t, b7, first)
		if b.Task.Outcome != "" || b.Task.Evidence != "" || b.Task.ClosedAt != nil {
			t.Errorf("the reopened task still carries its old result: outcome %q, evidence %q, closed %v",
				b.Task.Outcome, b.Task.Evidence, b.Task.ClosedAt)
		}
		if len(b.Notes) == 0 || b.Notes[0].Kind != api.NoteProblem || b.Notes[0].Body != regression || b.Notes[0].Session != "b7" {
			t.Errorf("the newest note should be the failure, as a problem note by b7: %+v", b.Notes)
		}
		// The regression is on the record: DESIGN section 5, show, has "the history lines
		// for claims, releases, expiries and reopens", and SPEC: "Every change is logged
		// with actor, session and time."
		reopened := false
		for _, ev := range b.History {
			reopened = reopened || ev.Op == "reopen" && ev.Session == "b7" && ev.Actor == "codex"
		}
		if !reopened {
			t.Errorf("the history of %s should show that b7 reopened it: %+v", first, b.History)
		}
		if ev := s2Event(s2Backlog(t, b7), "reopen", first); ev == nil || ev.Session != "b7" || !ev.At.Equal(w.Now()) {
			t.Errorf("the log should hold the reopen of %s by b7, now: %+v", first, ev)
		}

		// And it is work again: the next session to ask for a task gets it, with the
		// failure in its brief.
		c2 := w.Actor("claude-code", "agent", "c2")
		var claim api.ClaimResult
		c2.JSON(&claim, "claim", "--next").OK()
		if !claim.Claimed || claim.Brief == nil || claim.Brief.Task.ID != first {
			t.Fatalf("claim --next should hand out %s: %+v", first, claim)
		}
		found := false
		for _, n := range claim.Brief.Notes {
			found = found || n.Kind == api.NoteProblem && n.Body == regression
		}
		if !found {
			t.Errorf("the brief of the reopened task does not carry the failure: %+v", claim.Brief.Notes)
		}
	})
}

// The other way a task closes. DESIGN rule 8: the stop lists "a canceled one with its
// reason", and --dup-of takes a task that is "live or done".
func TestS2MatchAgainstACanceledTaskShowsWhyItWasCanceled(t *testing.T) {
	const reason = "the login suite moves to the new e2e runner"
	bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
		a3, b7 := s2Sessions(w)
		first := s2File(t, a3, s2First, "--done-when", "passes 50 consecutive runs")
		a3.Run("cancel", first, "--reason", reason).OK()
		w.Advance(3 * 24 * time.Hour)

		r := b7.Run("add", s2Second).Exit(api.ExitCandidates)
		lines := strings.Split(strings.TrimRight(r.Stderr, "\n"), "\n")
		if s2Line(lines, first+" canceled 3d ago", `"`+s2First+`"`, reason) < 0 {
			t.Errorf("the match should be listed as canceled, with the reason; got:\n%s", r.Stderr)
		}
		e := s2Stop(t, b7, s2Second)
		if len(e.Candidates) != 1 {
			t.Fatalf("the stop lists %d candidates, want 1: %+v", len(e.Candidates), e.Candidates)
		}
		if c := e.Candidates[0]; c.ID != first || c.Status != api.StatusCanceled || c.Reason != reason {
			t.Errorf("the candidate is %s %s with reason %q, want %s canceled with %q", c.ID, c.Status, c.Reason, first, reason)
		}

		// A report folded into a canceled task would be seen by nobody: refused as a
		// conflict, with what to do instead, and nothing is written.
		before := s2Backlog(t, b7)
		refused := b7.JSON(nil, "add", s2Second, "--dup-of", first).Exit(api.ExitConflict)
		if e := refused.Err(); e == nil || e.Code != api.CodeConflict || len(e.Hints) == 0 {
			t.Errorf("--dup-of on a canceled task: %+v, want a conflict with hints", e)
		}
		s2Unchanged(t, "a refused --dup-of", before, s2Backlog(t, b7))

		// The session decides that the work is wanted after all and files it.
		second := s2File(t, b7, s2Second, "--new")
		if got := len(s2Backlog(t, b7).Tasks); got != 2 {
			t.Errorf("the backlog holds %d tasks, want 2 (%s canceled, %s new)", got, first, second)
		}
	})
}

// The stop's hints are its way on (SPEC, done when 7: "Errors say what to do next";
// DESIGN section 7: "Every error has at least one hint that is a runnable command or a
// plain next step"). Here the report matches a task canceled yesterday and a live one.
// Rule 8 lists the canceled one "with its reason", but a report can be neither folded
// into it ("--dup-of S (S live or done)") nor filed by naming it alone, because
// "--related S … answers the question for S only" and the live match still stops the
// add. So the reruns the hints offer have to name the live task: each of them, run as
// the hint words it, files the report or folds it in, and does not stop again.
func TestS2TheStopsRerunHintsGoThrough(t *testing.T) {
	const reason = "the login suite moves to the new e2e runner"
	bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
		a3, b7 := s2Sessions(w)
		s2File(t, a3, "Add CSV export to the billing page", "--done-when", "the billing page downloads a CSV")
		s2File(t, a3, "Bump parser dependency", "--done-when", "go.mod names parser v2 and the build passes")
		s2File(t, a3, "Document the export flag", "--done-when", "the README shows the flag with an example")
		canceled := s2File(t, a3, s2Second, "--done-when", "CI is green ten times in a row")
		a3.Run("cancel", canceled, "--reason", reason).OK()
		live := s2File(t, b7, s2First, "--done-when", "passes 50 consecutive runs", "--new")
		w.Advance(24 * time.Hour)

		c2 := w.Actor("claude-code", "agent", "c2")
		e := s2Stop(t, c2, s2Second)
		if got := s2CandidateIDs(e); len(got) != 2 || !s2Has(got, canceled) || !s2Has(got, live) {
			t.Fatalf("the stop lists %q, want %s (canceled) and %s (open)", got, canceled, live)
		}
		// The reruns the hints offer, in the order --dup-of, --related: the first folds the
		// report in and creates nothing, so the second meets the same backlog.
		for _, flag := range []string{"--dup-of", "--related"} {
			at := s2Hint(e, "rerun with "+flag+" ")
			if at < 0 {
				t.Errorf("no hint offers a rerun with %s: %q", flag, e.Hints)
				continue
			}
			// The rerun as the hint words it: the flag, the task it names, and any further
			// flag that follows directly (with two matches, --related needs --new as well).
			rerun := []string{"add", s2Second, flag}
			for i, f := range strings.Fields(strings.SplitN(e.Hints[at], "rerun with "+flag+" ", 2)[1]) {
				f = strings.TrimRight(f, ",.;")
				if i > 0 && !strings.HasPrefix(f, "--") {
					break
				}
				rerun = append(rerun, f)
			}
			r := c2.JSON(nil, rerun...)
			if r.Code != 0 {
				t.Errorf("the hint %q, followed as it says (%q), exits %d, want 0: the rerun must not stop again\n%s",
					e.Hints[at], rerun, r.Code, r.Stdout)
			}
		}
	})
}

// DESIGN rule 8: candidates are "live tasks and tasks closed in the last 30 days". A task
// closed longer ago than that is history, and a new report of the same thing is new work.
func TestS2TaskClosedLongAgoNoLongerStopsTheAdd(t *testing.T) {
	bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
		a3, b7 := s2Sessions(w)
		first := s2File(t, a3, s2First, "--done-when", "passes 50 consecutive runs")
		a3.Run("done", first, "--outcome", "pinned the clock in auth tests", "--evidence", "50 green runs locally; CI run 812").OK()

		// Inside the window the closed task still stops the add.
		w.Advance(29 * 24 * time.Hour)
		if e := s2Stop(t, b7, s2Second); len(e.Candidates) != 1 || e.Candidates[0].ID != first {
			t.Errorf("29 days after it closed, the stop should list %s: %+v", first, e.Candidates)
		}

		// Beyond it the same command files the task, and overrides nothing.
		w.Advance(2 * 24 * time.Hour)
		var res api.AddResult
		r := b7.JSON(&res, "add", s2Second).OK()
		if res.Created == nil || res.Created.Title != s2Second || len(res.Similar) != 0 {
			t.Fatalf("31 days after %s closed, the add should create the task with no match:\n%s", first, r.Stdout)
		}
		store := s2Backlog(t, b7)
		if len(store.Tasks) != 2 {
			t.Errorf("the backlog holds %d tasks, want 2", len(store.Tasks))
		}
		if pairs := s2Pairs(s2Groom(t, b7)); len(pairs) != 0 {
			t.Errorf("groom reports %v as duplicates; nothing was overridden", pairs)
		}
	})
}

// The window is for closed tasks only (DESIGN rule 8: "among live tasks and tasks closed
// in the last 30 days"): work that is still open stops the add however old it is.
func TestS2OpenTaskStopsTheAddHoweverOldItIs(t *testing.T) {
	bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
		a3, b7 := s2Sessions(w)
		first := s2File(t, a3, s2First, "--done-when", "passes 50 consecutive runs")
		w.Advance(60 * 24 * time.Hour)

		e := s2Stop(t, b7, s2Second)
		if len(e.Candidates) != 1 || e.Candidates[0].ID != first || e.Candidates[0].Status != api.StatusOpen {
			t.Errorf("60 days on, the stop should still list %s, open: %+v", first, e.Candidates)
		}
		r := b7.Run("add", s2Second).Exit(api.ExitCandidates)
		if !strings.Contains(r.Stderr, "filed 60d ago") {
			t.Errorf("the match should say that it was filed 60 days ago:\n%s", r.Stderr)
		}
	})
}

// The other side of rule 8: the check must not get in the way of new work. A report
// about something else is filed at once, also when it shares a word with a task.
//
//	$ bycatch add "Export CSV" --done-when "bycatch export | head works"
//	+ T-92 created, ready
func TestS2DifferentWorkIsFiledWithoutAStop(t *testing.T) {
	bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
		a3, b7 := s2Sessions(w)
		s2File(t, a3, s2First, "--done-when", "passes 50 consecutive runs")
		w.Advance(2 * time.Hour)

		for i, report := range []struct{ title, doneWhen string }{
			{"Add CSV export to the billing page", "the billing page downloads a CSV"},
			{"Add a rate limit to the login endpoint", "the sixth attempt in a minute gets a 429"},
		} {
			r := b7.Run("add", report.title, "--done-when", report.doneWhen).OK()
			if !strings.HasPrefix(r.Stdout, "+ T-") || !s2InOrder(r.Stdout, "created", "ready") || r.Stderr != "" {
				t.Errorf("add %q should print \"+ T-n created, ready\" and nothing else; stdout %q, stderr %q", report.title, r.Stdout, r.Stderr)
			}
			store := s2Backlog(t, b7)
			if len(store.Tasks) != i+2 || store.Tasks[len(store.Tasks)-1].Title != report.title {
				t.Fatalf("after add %q the backlog holds %d tasks, want %d with that one last", report.title, len(store.Tasks), i+2)
			}
		}
		// Nothing was overridden, so grooming has nothing to say about them.
		if g := s2Groom(t, b7); g.Total != 0 || len(g.Findings) != 0 {
			t.Errorf("groom reports %+v on three different tasks", g.Findings)
		}
	})
}

// DESIGN rule 8: "Tasks the report names itself (its parent and that parent's ancestors,
// --blocks, --blocked-by) are not candidates." A session that splits a task into parts,
// or files what a task waits on, is not asked whether the new work is that task. The
// second title stands in for such a part here: against the first task alone it is
// stopped, as every test above shows.
func TestS2TasksTheReportNamesAreNotCandidates(t *testing.T) {
	for _, flag := range []string{"--parent", "--blocks", "--blocked-by"} {
		t.Run(flag, func(t *testing.T) {
			bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
				a3, b7 := s2Sessions(w)
				first := s2File(t, a3, s2First, "--done-when", "passes 50 consecutive runs")
				other := s2File(t, a3, "Add CSV export to the billing page", "--done-when", "the billing page downloads a CSV")

				// Naming some other task changes nothing: the match stops the add.
				if e := s2Stop(t, b7, s2Second, flag, other); len(e.Candidates) != 1 || e.Candidates[0].ID != first {
					t.Errorf("with %s %s the stop should list %s: %+v", flag, other, first, e.Candidates)
				}
				// Naming the match itself files the task, and nothing was overridden.
				var res api.AddResult
				r := b7.JSON(&res, "add", s2Second, flag, first).OK()
				if res.Created == nil || len(res.Similar) != 0 {
					t.Fatalf("with %s %s the add should create the task with no match:\n%s", flag, first, r.Stdout)
				}
				if pairs := s2Pairs(s2Groom(t, b7)); len(pairs) != 0 {
					t.Errorf("groom reports %v as duplicates; the report named %s itself", pairs, first)
				}
			})
		})
	}
	t.Run("ancestor of the parent", func(t *testing.T) {
		bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
			a3, b7 := s2Sessions(w)
			first := s2File(t, a3, s2First, "--done-when", "passes 50 consecutive runs")
			part := s2File(t, a3, "Make the auth suite deterministic", "--parent", first, "--done-when", "no test reads the wall clock")
			under := s2File(t, b7, s2Second, "--parent", part)
			if goals := s2Brief(t, b7, under).Goals; len(goals) != 2 || goals[0].ID != part || goals[1].ID != first {
				t.Errorf("%s should stand under %s and, above that, %s: %+v", under, part, first, goals)
			}
		})
	})
}

// ---------------------------------------------------------------------------------------
// Helpers of this file
// ---------------------------------------------------------------------------------------

// s2Sessions are the two sessions of the scenario. The first is named as the
// transcript names it ("session a3").
func s2Sessions(w *bintest.World) (a3, b7 *bintest.Actor) {
	return w.Actor("claude-code", "agent", "a3"), w.Actor("codex", "agent", "b7")
}

// s2File files a task and returns its id. The add has to create it.
func s2File(t *testing.T, a *bintest.Actor, title string, flags ...string) string {
	t.Helper()
	var res api.AddResult
	r := a.JSON(&res, append([]string{"add", title}, flags...)...).OK()
	if res.Created == nil || res.Created.ID == "" {
		t.Fatalf("add %q created nothing:\n%s", title, r.Stdout)
	}
	return res.Created.ID
}

// s2Stop runs an add that rule 8 has to stop: exit code 4 and, with --json, an error of
// class candidates on stdout. It returns that error, which carries the likely matches.
func s2Stop(t *testing.T, a *bintest.Actor, title string, flags ...string) *api.Error {
	t.Helper()
	r := a.JSON(nil, append([]string{"add", title}, flags...)...).Exit(api.ExitCandidates)
	e := r.Err()
	if e == nil || e.Code != api.CodeCandidates {
		t.Fatalf("add %q exited 4 without an error of class candidates:\n%s", title, r.Stdout)
	}
	if r.Stderr != "" {
		t.Errorf("add %q --json wrote to stderr:\n%s", title, r.Stderr)
	}
	return e
}

// s2Backlog reads the whole store through `export`: the tasks, in id order, and the log.
func s2Backlog(t *testing.T, a *bintest.Actor) api.ExportResult {
	t.Helper()
	var res api.ExportResult
	a.JSON(&res, "export").OK()
	return res
}

// s2Unchanged fails the test when the tasks, the questions or the log differ between
// two exports: a command that was stopped or refused changes nothing.
func s2Unchanged(t *testing.T, what string, before, after api.ExportResult) {
	t.Helper()
	part := func(e api.ExportResult) string {
		b, err := json.MarshalIndent(struct {
			Tasks     []api.ExportTask
			Questions []api.Question
			Events    []api.Event
		}{e.Tasks, e.Questions, e.Events}, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if was, is := part(before), part(after); was != is {
		t.Errorf("%s changed the store.\n--- before\n%s\n--- after\n%s", what, was, is)
	}
}

// s2Brief returns what `show` says about a task.
func s2Brief(t *testing.T, a *bintest.Actor, id string) api.Brief {
	t.Helper()
	var res api.ShowResult
	r := a.JSON(&res, "show", id).OK()
	if res.Brief == nil {
		t.Fatalf("show %s returned no brief:\n%s", id, r.Stdout)
	}
	return *res.Brief
}

// s2Groom returns the grooming findings.
func s2Groom(t *testing.T, a *bintest.Actor) api.GroomResult {
	t.Helper()
	var res api.GroomResult
	a.JSON(&res, "groom").OK()
	return res
}

// s2Pairs returns the ids of each pair that grooming reports as likely duplicates.
func s2Pairs(g api.GroomResult) [][]string {
	var out [][]string
	for _, f := range g.Findings {
		if f.Kind == api.FindingDuplicates {
			out = append(out, f.IDs)
		}
	}
	return out
}

// s2Event returns the newest event of the log with the given op on the given task.
func s2Event(store api.ExportResult, op, task string) *api.Event {
	for i := len(store.Events) - 1; i >= 0; i-- {
		if ev := store.Events[i]; ev.Op == op && ev.Task == task {
			return &ev
		}
	}
	return nil
}

func s2IDs(tasks []api.TaskSummary) []string {
	ids := make([]string, len(tasks))
	for i, t := range tasks {
		ids[i] = t.ID
	}
	return ids
}

func s2CandidateIDs(e *api.Error) []string {
	ids := make([]string, len(e.Candidates))
	for i, c := range e.Candidates {
		ids[i] = c.ID
	}
	return ids
}

func s2Has(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}

// s2Hint returns the index of the first hint of e that holds the fragment, or -1.
func s2Hint(e *api.Error, fragment string) int {
	for i, h := range e.Hints {
		if strings.Contains(h, fragment) {
			return i
		}
	}
	return -1
}

// s2Entry returns the first entry of a list that holds every fragment, or "".
func s2Entry(list []string, fragments ...string) string {
next:
	for _, entry := range list {
		for _, f := range fragments {
			if !strings.Contains(entry, f) {
				continue next
			}
		}
		return entry
	}
	return ""
}

// s2InOrder reports whether the fragments appear in s in the order given.
func s2InOrder(s string, fragments ...string) bool {
	for _, f := range fragments {
		i := strings.Index(s, f)
		if i < 0 {
			return false
		}
		s = s[i+len(f):]
	}
	return true
}

// s2Line returns the index of the first line that holds the fragments in order, or -1.
func s2Line(lines []string, fragments ...string) int {
	for i, line := range lines {
		if s2InOrder(line, fragments...) {
			return i
		}
	}
	return -1
}

// s2Command turns a command line that the tool printed into the arguments to run it
// with: the words a POSIX shell would make of it, without the program's name. A printed
// command quotes text that holds spaces, so splitting at spaces would not do.
func s2Command(t *testing.T, line string) []string {
	t.Helper()
	var words []string
	var word strings.Builder
	inWord, quote := false, rune(0)
	rs := []rune(line)
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		switch {
		case quote == '\'': // everything up to the next single quote is literal
			if r == '\'' {
				quote = 0
			} else {
				word.WriteRune(r)
			}
		case quote == '"': // a backslash escapes only what is special in double quotes
			switch {
			case r == '"':
				quote = 0
			case r == '\\' && i+1 < len(rs) && strings.ContainsRune("\"\\$`", rs[i+1]):
				i++
				word.WriteRune(rs[i])
			default:
				word.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote, inWord = r, true
		case r == '\\' && i+1 < len(rs):
			i++
			word.WriteRune(rs[i])
			inWord = true
		case r == ' ' || r == '\t':
			if inWord {
				words = append(words, word.String())
				word.Reset()
				inWord = false
			}
		default:
			word.WriteRune(r)
			inWord = true
		}
	}
	if quote != 0 {
		t.Fatalf("the printed command ends inside a quoted text: %q", line)
	}
	if inWord {
		words = append(words, word.String())
	}
	if len(words) < 2 || words[0] != brand.Name {
		t.Fatalf("the printed command is not a %s command: %q", brand.Name, line)
	}
	return words[1:]
}
