package scenario

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/bintest"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

// Scenario 3 of docs/SPEC.md, grooming:
//
//	"Start from a seeded messy backlog. bycatch groom lists each finding with ids, a reason
//	and a suggested command. A session fixes them with ordinary commands, and bycatch groom
//	then reports nothing and exits 0. Merging or canceling a task that a person filed is
//	refused without confirmation, and every merge can be undone."
//
//	$ bycatch groom
//	duplicates?  T-41 ~ T-87
//	no criteria  T-90
//	stalled      T-52  released 3 times
//	orphaned     T-66  parent canceled
//	old question Q-7   3 days, blocks 4
//
// DECISIONS.md ("Grooming and merging") records two departures that these tests follow.
// "stalled" in the transcript is the state called stuck everywhere. And "Findings that
// wait on a person (stuck tasks, old questions) are listed separately and do not count
// toward a clean backlog, so an agent told to groom until clean is not pushed into
// answering a person's questions for them": an agent fixes the first three kinds, a
// person settles the last two, and only then does groom report nothing at all.

// The scenario's first three sentences. Where groom offers two commands for a finding,
// either one settles it, so the scenario runs once taking the first command of each
// finding and once taking the last.
func TestS3MessyBacklogIsGroomedUntilClean(t *testing.T) {
	for _, choice := range []s3Choice{
		{
			// bycatch cancel B --dup-of A  ·  bycatch update T --parent none
			name: "first suggestion",
			pick: func(suggest []string) string { return suggest[0] },
			did: func(t *testing.T, a *bintest.Actor, m s3Mess) {
				if second := s3Brief(t, a, m.second).Task; second.Status != api.StatusCanceled || second.DupOf != m.first {
					t.Errorf("%s is %s, duplicate of %q; want it merged into %s", m.second, second.Status, second.DupOf, m.first)
				}
				if orphan := s3Brief(t, a, m.orphan).Task; orphan.Parent != "" || orphan.State != api.StateReady {
					t.Errorf("%s has parent %q and is %s; want no parent, and ready", m.orphan, orphan.Parent, orphan.State)
				}
			},
		},
		{
			// bycatch update B --related A  ·  bycatch cancel T --reason "..."
			name: "last suggestion",
			pick: func(suggest []string) string { return suggest[len(suggest)-1] },
			did: func(t *testing.T, a *bintest.Actor, m s3Mess) {
				second := s3Brief(t, a, m.second)
				if second.Task.Status != api.StatusOpen || len(second.Related) != 1 || second.Related[0].ID != m.first {
					t.Errorf("%s is %s and related to %+v; want it open and related to %s", m.second, second.Task.Status, second.Related, m.first)
				}
				if orphan := s3Brief(t, a, m.orphan).Task; orphan.Status != api.StatusCanceled {
					t.Errorf("%s is %s, want it canceled", m.orphan, orphan.Status)
				}
			},
		},
	} {
		t.Run(choice.name, func(t *testing.T) {
			bintest.EachMode(t, func(t *testing.T, w *bintest.World) { s3GroomUntilClean(t, w, choice) })
		})
	}
}

// s3Choice is how a session picks among the commands groom suggests for one finding.
type s3Choice struct {
	name string
	pick func(suggest []string) string
	// did checks what the picked commands did to the duplicate pair and to the orphan.
	did func(t *testing.T, a *bintest.Actor, m s3Mess)
}

// s3GroomUntilClean is the scenario: a backlog with one finding of each of the
// transcript's five kinds, groomed by a session that made none of the mess, with a
// person doing what only a person can do.
func s3GroomUntilClean(t *testing.T, w *bintest.World, choice s3Choice) {
	m := s3SeedMess(t, w)
	groomer := w.Actor("codex", "agent", "sess-groom")
	ana := w.Actor("ana", "person", "ana-laptop")

	// Two days on, the question is not an old one yet: the other four findings are
	// there, one of them waiting on a person.
	w.Advance(2 * 24 * time.Hour)
	if g := s3Groom(t, groomer); len(s3Of(g, api.FindingOldQuestion)) != 0 || g.Total != 3 || g.Waiting != 1 || len(g.Findings) != 4 {
		t.Fatalf("two days after the question was asked: %+v", g)
	}
	// "old question Q-7   3 days": a day later it is.
	w.Advance(25 * time.Hour)

	// "bycatch groom lists each finding with ids, a reason and a suggested command." The
	// commands are the ones DESIGN section 5 gives for each kind.
	g := s3Groom(t, groomer)
	want := []struct {
		kind    string
		ids     []string
		reason  []string   // what the reason says, in this order
		suggest [][]string // each suggested command, as arguments
		waits   string     // the question a person has to answer first
	}{
		{api.FindingDuplicates, []string{m.first, m.second}, nil,
			[][]string{{"cancel", m.second, "--dup-of", m.first}, {"update", m.second, "--related", m.first}}, ""},
		{api.FindingNoCriteria, []string{m.bare}, nil,
			[][]string{{"update", m.bare, "--done-when", s3Text}}, ""},
		{api.FindingOrphaned, []string{m.orphan}, []string{"parent", m.goal, "canceled"},
			[][]string{{"update", m.orphan, "--parent", "none"}, {"cancel", m.orphan, "--reason", s3Text}}, ""},
		{api.FindingStuck, []string{m.bounced}, []string{"released 3 times"},
			[][]string{{"show", m.problem}}, m.problem},
		{api.FindingOldQuestion, []string{m.question}, []string{"3 days", "blocks 4"},
			[][]string{{"show", m.question}}, m.question},
	}
	if len(g.Findings) != len(want) {
		t.Fatalf("groom lists %d findings, want one of each of the %d kinds: %+v", len(g.Findings), len(want), g.Findings)
	}
	for _, wf := range want {
		found := s3Of(g, wf.kind)
		if len(found) != 1 {
			t.Errorf("groom lists %d findings of kind %s, want 1: %+v", len(found), wf.kind, g.Findings)
			continue
		}
		f := found[0]
		if !s3Equal(f.IDs, wf.ids) {
			t.Errorf("%s: ids %q, want %q", wf.kind, f.IDs, wf.ids)
		}
		if f.Reason == "" || !s3InOrder(f.Reason, wf.reason...) {
			t.Errorf("%s: reason %q, want one that says %q", wf.kind, f.Reason, wf.reason)
		}
		if len(f.Suggest) != len(wf.suggest) {
			t.Errorf("%s: suggests %q, want %d commands", wf.kind, f.Suggest, len(wf.suggest))
			continue
		}
		for i, line := range f.Suggest {
			if got := s3Args(t, line, s3Text); !s3Equal(got, wf.suggest[i]) {
				t.Errorf("%s: suggestion %d is %q, want %s", wf.kind, i+1, line, brand.Cmd(wf.suggest[i]...))
			}
		}
		if f.WaitingOn != wf.waits {
			t.Errorf("%s: waits on %q, want %q", wf.kind, f.WaitingOn, wf.waits)
		}
	}
	// DESIGN section 5: "Those an agent can fix come first and make up Total; those that
	// wait on a person come last, carry WaitingOn, and count in Waiting only."
	if g.Total != 3 || g.Waiting != 2 {
		t.Errorf("total %d and waiting %d, want 3 that an agent can fix and 2 that wait on a person", g.Total, g.Waiting)
	}
	for i, f := range g.Findings {
		if waits := f.WaitingOn != ""; waits != (i >= g.Total) {
			t.Errorf("finding %d (%s) is out of place: the ones an agent can fix come first", i+1, f.Kind)
		}
	}

	// The transcript. Each of its lines is there (the stalled one under the name stuck);
	// under a finding an agent can fix stand its commands, one per line; and the two that
	// wait on a person come last, under their own heading, each with the command that
	// shows its question (DESIGN section 7, text shapes).
	listing := groomer.Run("groom").OK() // exit 0: "findings are its result, not a failure"
	lines := strings.Split(strings.TrimRight(listing.Stdout, "\n"), "\n")
	row := map[string]int{}
	for _, r := range []struct {
		label string
		says  []string
	}{
		{"duplicates?", []string{m.first + " ~ " + m.second}},
		{"no criteria", []string{m.bare}},
		{"orphaned", []string{m.orphan, "parent", "canceled"}},
		{"waiting on a person", nil},
		{"stuck", []string{m.bounced, "released 3 times", brand.Cmd("show", m.problem)}},
		{"old question", []string{m.question, "3 days, blocks 4", brand.Cmd("show", m.question)}},
	} {
		if row[r.label] = s3Row(lines, r.label, r.says...); row[r.label] < 0 {
			t.Errorf("groom prints no line %q … %q:\n%s", r.label, r.says, listing.Stdout)
		}
	}
	for _, f := range g.Findings[:min(g.Total, len(g.Findings))] {
		for _, cmd := range f.Suggest {
			if !s3HasLine(lines, cmd) {
				t.Errorf("the suggested command %q is not on a line of its own:\n%s", cmd, listing.Stdout)
			}
		}
	}
	if at := row["waiting on a person"]; at < row["duplicates?"] || at < row["no criteria"] || at < row["orphaned"] ||
		at > row["stuck"] || at > row["old question"] {
		t.Errorf("\"waiting on a person\" should stand between what an agent can fix and what it cannot:\n%s", listing.Stdout)
	}

	// DESIGN section 7: exit code 7 is "groom --check with fixable findings"; with
	// --json the findings are still the one document on stdout.
	groomer.Run("groom", "--check").Exit(api.ExitFindings)
	groomer.JSON(nil, "groom", "--check").Exit(api.ExitFindings)
	// The session briefing counts the same findings: that is how a session learns that
	// there is something to groom (SPEC, prime: "… open questions, grooming count").
	if n := s3Prime(t, groomer).GroomFindings; n != g.Total {
		t.Errorf("prime counts %d grooming findings, groom %d", n, g.Total)
	}

	// "A session fixes them with ordinary commands": the commands groom printed, run as
	// printed. Where one needs text that only the session can write (the placeholder
	// "..."), the session writes it.
	texts := map[string]string{
		api.FindingNoCriteria: "the README shows the flag with an example",
		api.FindingOrphaned:   "nothing to cache once CI runs on hosted runners",
	}
	for _, f := range g.Findings {
		if f.WaitingOn == "" {
			groomer.Run(s3Args(t, choice.pick(f.Suggest), texts[f.Kind])...).OK()
		}
	}
	choice.did(t, groomer, m)
	if bare := s3Brief(t, groomer, m.bare).Task; bare.State != api.StateReady || len(bare.DoneWhen) != 1 {
		t.Errorf("%s is %s with %d criteria; want it ready with the one the session wrote", m.bare, bare.State, len(bare.DoneWhen))
	}

	// The backlog is clean as far as an agent is concerned (DESIGN section 5: "A clean
	// backlog is Total == 0"): the check passes and the briefing counts nothing. What is
	// left is still listed, and waits on a person.
	g = s3Groom(t, groomer)
	if g.Total != 0 || g.Waiting != 2 || len(g.Findings) != 2 {
		t.Fatalf("after the session's fixes: %+v, want nothing to fix and 2 findings waiting on a person", g)
	}
	groomer.Run("groom", "--check").OK()
	if n := s3Prime(t, groomer).GroomFindings; n != 0 {
		t.Errorf("prime still counts %d grooming findings", n)
	}
	// It is not the session's to settle. DESIGN section 5, answer: "An agent needs For
	// (the person whose answer it relays) or Withdraw (the question is moot; refused for
	// retry-cap questions). A person needs neither."
	for _, f := range g.Findings {
		s3Refused(t, groomer, "answer", f.WaitingOn, "Carry on.")
	}
	s3Refused(t, groomer, "answer", m.problem, "--withdraw", "It will sort itself out.")

	// The person does what groom says: the suggested command shows the question, and
	// she answers it.
	answers := map[string]string{
		m.problem:  "Pin the parser at v2.3 and take it again.",
		m.question: "No. Remove it in March.",
	}
	for _, f := range g.Findings {
		shown := ana.Run(s3Args(t, f.Suggest[0], "")...).OK()
		if !strings.HasPrefix(shown.Stdout, f.WaitingOn) {
			t.Errorf("%q should show %s:\n%s", f.Suggest[0], f.WaitingOn, shown.Stdout)
		}
		ana.Run("answer", f.WaitingOn, answers[f.WaitingOn]).OK()
	}

	// "and bycatch groom then reports nothing and exits 0."
	clean := groomer.Run("groom").OK()
	if clean.Stdout != "" || clean.Stderr != "" {
		t.Errorf("groom on a clean backlog should print nothing; stdout %q, stderr %q", clean.Stdout, clean.Stderr)
	}
	if g := s3Groom(t, groomer); g.Total != 0 || g.Waiting != 0 || len(g.Findings) != 0 {
		t.Errorf("groom on a clean backlog: %+v", g)
	}
	groomer.Run("groom", "--check").OK()
	// And the work that was held is work again.
	for _, id := range []string{m.bounced, m.parked} {
		if state := s3Brief(t, groomer, id).Task.State; state != api.StateReady {
			t.Errorf("%s is %s after its question was answered, want ready", id, state)
		}
	}
}

// SPEC: "Merging or canceling a task that a person filed is refused without
// confirmation". Rule 7: "On a task filed by a person they need --for <person> or
// --confirmed <question id>. This is a guardrail and an audit trail, not access
// control." This test cancels, and takes the way through a question; the next one
// merges, and takes --for.
func TestS3CancelingAPersonsTaskNeedsAPersonsWord(t *testing.T) {
	const reason = "the footer was rebuilt in the new layout"
	bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
		ana := w.Actor("ana", "person", "ana-laptop")
		agent := w.Actor("claude-code", "agent", "sess-a")

		var filed api.AddResult
		ana.JSON(&filed, "add", "fix the footer overlap", "--done-when", "the footer no longer covers the last row on a phone").OK()
		if filed.Created == nil || !filed.Created.FiledByPerson {
			t.Fatalf("a task filed by a person should say so: %+v", filed)
		}
		footer := filed.Created.ID
		untouched := s3Backlog(t, agent)

		// Refused, with the exit code the spec asks for ("refused, needs confirmation").
		// DESIGN section 7: "an error explains itself on stderr as error: <message>
		// followed by one try: <hint> line per hint."
		r := agent.Run("cancel", footer, "--reason", reason).Exit(api.ExitRefused)
		e := s3Refused(t, agent, "cancel", footer, "--reason", reason)
		if r.Stdout != "" || !strings.HasPrefix(r.Stderr, "error: "+e.Message+"\n") {
			t.Errorf("the refusal should be the error on stderr and nothing else; stdout %q, stderr:\n%s", r.Stdout, r.Stderr)
		}
		for _, h := range e.Hints {
			if !strings.Contains(r.Stderr, "\n  try: "+h+"\n") {
				t.Errorf("the hint %q is not a try: line of the error:\n%s", h, r.Stderr)
			}
		}
		// DESIGN rule 7: "The refusal's hints put the step that respects the guard first:
		// … bycatch ask T-5 --approval "…"; then, in words, 'if a person told you to, add
		// --for NAME'."
		ask := brand.Cmd("ask", footer, "--approval")
		if s3Hint(e, ask) != 0 || s3Hint(e, "--for") < 1 {
			t.Fatalf("the hints should say to ask for approval first, and name --for after that: %q", e.Hints)
		}
		s3Unchanged(t, "a refused cancel", untouched, s3Backlog(t, agent))

		// The agent takes the first hint: the command as printed, with its question.
		var asked api.AskResult
		agent.JSON(&asked, s3Args(t, e.Hints[0][strings.Index(e.Hints[0], ask):], "May I cancel this? "+reason+".")...).OK()
		q := asked.Question
		if q.ID == "" || q.Kind != api.QuestionKindApproval || q.Task != footer || !q.Open {
			t.Fatalf("the hint's command should ask for approval on %s: %+v", footer, asked)
		}

		// Asking is not an answer. Two days later the cancel is still refused, and the
		// first hint now points at the question instead of asking again (DESIGN rule 7:
		// "an approval question already open on the task ('already asked: Q-9, 2 days
		// ago')").
		w.Advance(2 * 24 * time.Hour)
		e = s3Refused(t, agent, "cancel", footer, "--reason", reason)
		if s3Hint(e, q.ID) != 0 || s3Hint(e, ask) >= 0 || s3Hint(e, "--for") < 1 {
			t.Errorf("with %s open the hints should point at it first, not ask again, and name --for after that: %q", q.ID, e.Hints)
		}
		// Nor does a question that nobody has answered confirm anything.
		s3Refused(t, agent, "cancel", footer, "--reason", reason, "--confirmed", q.ID)
		if status := s3Brief(t, agent, footer).Task.Status; status != api.StatusOpen {
			t.Fatalf("%s is %s after three refused cancels, want open", footer, status)
		}

		// The person answers, and with that answer the same cancel goes through.
		ana.Run("answer", q.ID, "Yes, cancel it.").OK()
		before := s3Shown(t, agent, footer)
		canceled := agent.Run("cancel", footer, "--reason", reason, "--confirmed", q.ID).OK()
		if !strings.HasPrefix(canceled.Stdout, "canceled "+footer) {
			t.Errorf("want a line that starts %q, got:\n%s", "canceled "+footer, canceled.Stdout)
		}
		if status := s3Brief(t, agent, footer).Task.Status; status != api.StatusCanceled {
			t.Fatalf("%s is %s after the confirmed cancel", footer, status)
		}
		// "an audit trail": rule 7, "The event records which."
		if ev := s3Event(s3Backlog(t, agent), "cancel", footer); ev == nil || ev.Question != q.ID || ev.Session != "sess-a" || ev.ActorKind != api.KindAgent {
			t.Errorf("the log should hold the cancel by the agent's session, with %s as its confirmation: %+v", q.ID, ev)
		}

		// Rule 7: "cancel and merge can be undone and are logged." The cancel printed
		// the command that undoes it; run as printed, it puts the task back as it was.
		undo := s3Printed(canceled.Stdout, "undo:")
		if undo == "" {
			t.Fatalf("the cancel did not print how to undo it:\n%s", canceled.Stdout)
		}
		w.Advance(time.Hour)
		var back api.ReopenResult
		agent.JSON(&back, s3Args(t, undo, "")...).OK()
		if back.Task.ID != footer || back.Undid != "cancel" || back.Task.Status != api.StatusOpen {
			t.Errorf("the undo: %+v, want %s open again and the cancel named as undone", back, footer)
		}
		if after := s3Shown(t, agent, footer); after != before {
			t.Errorf("%s is not as it was before the cancel.\n--- before\n%s\n--- after the undo\n%s", footer, before, after)
		}

		// DESIGN rule 7: "A person acting directly needs neither."
		ana.Run("cancel", footer, "--reason", "not needed after the redesign").OK()
		if status := s3Brief(t, ana, footer).Task.Status; status != api.StatusCanceled {
			t.Errorf("%s is %s after the person canceled it", footer, status)
		}
	})
}

// SPEC: "Merging … a task that a person filed is refused without confirmation, and every
// merge can be undone." The merge is the one groom itself suggests: a suggestion is a
// command like any other, and the guard stands in front of it too. With the person's
// name it goes through; the command it prints undoes it; and afterwards show says about
// each task what it said before.
func TestS3MergingAPersonsTaskNeedsAPersonsWordAndCanBeUndone(t *testing.T) {
	bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
		ana := w.Actor("ana", "person", "ana-laptop")
		author := w.Actor("claude-code", "agent", "sess-a")
		groomer := w.Actor("codex", "agent", "sess-groom")

		// An agent files the flaky test. A person files it too, in her own words and on
		// purpose (--new). By the time anyone grooms, her task has a life of its own:
		// another task waits on it, it has a note, and it is parked on a question.
		first := s3File(t, author, "Fix flaky login test", "--why", "Fails about 1 run in 10 on CI; blocks merges.",
			"--done-when", "passes 50 consecutive runs", "--label", "ci")
		hers := s3File(t, ana, "Login test fails randomly", "--why", "Saw it twice this week on main.",
			"--done-when", "CI is green ten times in a row", "--priority", "1", "--keyword", "intermittent", "--new")
		nightly := s3File(t, author, "Re-enable the nightly deploy job", "--blocked-by", hers,
			"--done-when", "the nightly job ran three nights in a row")
		author.Run("note", hers, "Seen again on build 4411.").OK()
		var asked api.AskResult
		author.JSON(&asked, "ask", hers, "Does it also fail on the release branch?").OK()
		question := asked.Question.ID
		w.Advance(time.Hour)

		tasks := []string{first, hers, nightly}
		before := map[string]string{}
		for _, id := range tasks {
			before[id] = s3Shown(t, groomer, id)
		}
		untouched := s3Backlog(t, groomer)

		// Groom suggests the merge, and the agent runs the suggestion as printed.
		dup := s3Of(s3Groom(t, groomer), api.FindingDuplicates)
		if len(dup) != 1 || len(dup[0].Suggest) == 0 || !s3Equal(s3Args(t, dup[0].Suggest[0], ""), []string{"cancel", hers, "--dup-of", first}) {
			t.Fatalf("groom should suggest merging %s into %s first: %+v", hers, first, dup)
		}
		merge := s3Args(t, dup[0].Suggest[0], "")

		// Refused: exit code 5, and the same hints as for a cancel. Nothing changed, and
		// the finding is still there.
		groomer.Run(merge...).Exit(api.ExitRefused)
		e := s3Refused(t, groomer, merge...)
		if s3Hint(e, brand.Cmd("ask", hers, "--approval")) != 0 || s3Hint(e, "--for") < 1 {
			t.Errorf("the hints should say to ask for approval first, and name --for after that: %q", e.Hints)
		}
		s3Unchanged(t, "a refused merge", untouched, s3Backlog(t, groomer))
		if len(s3Of(s3Groom(t, groomer), api.FindingDuplicates)) != 1 {
			t.Errorf("the refused merge made the finding go away")
		}

		// Ana says to go ahead, and the agent says so: the same command, --for ana.
		var merged api.CancelResult
		groomer.JSON(&merged, append(merge, "--for", "ana")...).OK()
		if merged.Task.ID != hers || merged.Task.Status != api.StatusCanceled || merged.MergedInto != first || merged.Undo == "" {
			t.Fatalf("the merge: %+v, want %s canceled, merged into %s, with the command that undoes it", merged, hers, first)
		}
		// What a merge does, DESIGN rule 7: "as cancel, plus dup_of = S; S gains an alias
		// tag with T's title, an automatic progress note 'merged T-87: <title> — <why>',
		// and T's outgoing blocks links … No tags are copied".
		into := s3Brief(t, groomer, first)
		if !s3Equal(into.Task.Aliases, []string{"Login test fails randomly"}) || len(into.Task.Keywords) != 0 || !s3Equal(into.Task.Labels, []string{"ci"}) {
			t.Errorf("%s after the merge: aliases %q, keywords %q, labels %q; want the other title as its alias and its own tags only",
				first, into.Task.Aliases, into.Task.Keywords, into.Task.Labels)
		}
		if len(into.Notes) != 1 || !into.Notes[0].Auto || !s3InOrder(into.Notes[0].Body, hers, "Login test fails randomly", "Saw it twice this week on main.") {
			t.Errorf("%s should carry one note, written by the tool, that says what was merged into it: %+v", first, into.Notes)
		}
		if got := s3IDs(into.Blocks); !s3Equal(got, []string{nightly}) {
			t.Errorf("%s blocks %q after the merge, want %s, which waited on %s", first, got, nightly, hers)
		}
		if got := s3IDs(s3Brief(t, groomer, nightly).BlockedBy); !s3Equal(got, []string{first}) {
			t.Errorf("%s is blocked by %q after the merge, want %s", nightly, got, first)
		}
		if gone := s3Brief(t, groomer, hers).Task; gone.Status != api.StatusCanceled || gone.DupOf != first {
			t.Errorf("%s is %s, duplicate of %q; want canceled, duplicate of %s", hers, gone.Status, gone.DupOf, first)
		}
		if !s3Equal(merged.Questions, []string{question}) {
			t.Errorf("the merge should report %s as a question that went quiet with the task: %q", question, merged.Questions)
		}
		if len(s3Of(s3Groom(t, groomer), api.FindingDuplicates)) != 0 {
			t.Errorf("the pair is still reported after the merge")
		}
		// "an audit trail": the log says who merged it and on whose word.
		if ev := s3Event(s3Backlog(t, groomer), "merge", hers); ev == nil || ev.Session != "sess-groom" || !s3Names(ev, "ana") {
			t.Errorf("the log should hold the merge by the agent's session, for ana: %+v", ev)
		}

		// The question on her task went quiet with it, and stays quiet however old it gets:
		// DECISIONS, Questions, "A question is open while it is unanswered and its task is
		// live. Closing or canceling a task silences its questions without touching them;
		// reopening brings them back." Three days on, nothing waits on a person.
		w.Advance(3*24*time.Hour + time.Hour)
		if g := s3Groom(t, groomer); g.Waiting != 0 || len(s3Of(g, api.FindingOldQuestion)) != 0 {
			t.Errorf("%s belongs to the merged task, yet groom lists it as waiting on a person: %+v", question, g)
		}

		// "every merge can be undone": the command the merge printed, run as printed.
		var back api.ReopenResult
		groomer.JSON(&back, s3Args(t, merged.Undo, "")...).OK()
		if back.Task.ID != hers || back.Undid != "merge" || back.Task.Status != api.StatusOpen || len(back.Restored) == 0 {
			t.Errorf("the undo: %+v, want %s open again, the merge named as undone, and what it put back", back, hers)
		}
		// "afterwards both tasks are as they were": show says about the two, and about
		// the task that waited on one of them, what it said before the merge.
		for _, id := range tasks {
			if after := s3Shown(t, groomer, id); after != before[id] {
				t.Errorf("%s is not as it was before the merge.\n--- before\n%s\n--- after the undo\n%s", id, before[id], after)
			}
		}
		// What stays is the trail (rule 7: "can be undone and are logged"; DESIGN: "S
		// gets a note that the merge was undone"): two notes by the tool on the task
		// that survived, and the undo in the history of the task that came back.
		if notes := s3Brief(t, groomer, first).Notes; len(notes) != 2 || !notes[0].Auto || !notes[1].Auto || !strings.Contains(notes[0].Body, hers) {
			t.Errorf("%s should carry the tool's two notes, the newer one about the undo of %s: %+v", first, hers, notes)
		}
		if history := s3Brief(t, groomer, hers).History; len(history) != 1 || history[0].Op != "undo" {
			t.Errorf("the history of %s should hold the undo: %+v", hers, history)
		}
		// Findings are derived: the pair is two live tasks again, so it is reported again;
		// and the question came back with her task, now three days old.
		g := s3Groom(t, groomer)
		if len(s3Of(g, api.FindingDuplicates)) != 1 {
			t.Errorf("the pair is not reported again after the merge was undone")
		}
		if old := s3Of(g, api.FindingOldQuestion); len(old) != 1 || !s3Equal(old[0].IDs, []string{question}) || old[0].WaitingOn != question {
			t.Errorf("after the undo groom should list %s as an old question again: %+v", question, g.Findings)
		}

		// DESIGN rule 7: "A person acting directly needs neither." Ana runs groom's
		// suggestion herself, as printed, and it goes through.
		var hersMerged api.CancelResult
		ana.JSON(&hersMerged, merge...).OK()
		if hersMerged.MergedInto != first || hersMerged.Task.Status != api.StatusCanceled {
			t.Errorf("the person's own merge of %s into %s: %+v", hers, first, hersMerged)
		}
		if ev := s3Event(s3Backlog(t, ana), "merge", hers); ev == nil || ev.ActorKind != api.KindPerson || ev.Session != "ana-laptop" {
			t.Errorf("the log should hold the merge by ana herself: %+v", ev)
		}
	})
}

// Who "a person filed" covers. SPEC, the task's origin: "who filed it (a person, an
// agent, or an agent on a person's behalf using the --for flag)"; DESIGN section 3:
// "Filed by a person means origin_kind = 'person' or origin_for is set … Rule 7 guards
// these." The guard is about that, not about cancel as such: an agent cancels an agent's
// follow-up without asking anyone.
func TestS3TaskFiledForAPersonIsGuardedLikeHerOwn(t *testing.T) {
	const reason = "the pricing page is being replaced"
	bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
		filer := w.Actor("claude-code", "agent", "sess-a")
		other := w.Actor("codex", "agent", "sess-b")

		var filed api.AddResult
		filer.JSON(&filed, "add", "Update the pricing page copy", "--done-when", "the page shows the 2026 prices", "--for", "ana").OK()
		if filed.Created == nil || !filed.Created.FiledByPerson {
			t.Fatalf("a task filed with --for should count as filed by a person: %+v", filed)
		}
		hers := filed.Created.ID
		own := s3File(t, filer, "Delete the unused checkout fixtures", "--done-when", "testdata/checkout is gone and the build passes")

		// Hers is guarded against every agent, the one that filed it included.
		for _, agent := range []*bintest.Actor{other, filer} {
			if e := s3Refused(t, agent, "cancel", hers, "--reason", reason); !strings.Contains(e.Message, "ana") {
				t.Errorf("the refusal should name the person it was filed for: %q", e.Message)
			}
		}
		// The agent's own follow-up is not.
		other.Run("cancel", own, "--reason", "the docs build still reads them").OK()

		// With her name it goes through, and the log keeps the name.
		var canceled api.CancelResult
		other.JSON(&canceled, "cancel", hers, "--reason", reason, "--for", "ana").OK()
		if canceled.Task.Status != api.StatusCanceled || !s3Equal(s3Args(t, canceled.Undo, ""), []string{"reopen", hers}) {
			t.Errorf("the cancel: %+v, want %s canceled and %q to undo it", canceled, hers, brand.Cmd("reopen", hers))
		}
		if ev := s3Event(s3Backlog(t, other), "cancel", hers); ev == nil || ev.Session != "sess-b" || !s3Names(ev, "ana") {
			t.Errorf("the log should hold the cancel by sess-b, for ana: %+v", ev)
		}
	})
}

// Which question is a confirmation. DESIGN rule 7: "--confirmed Q-n, where Q-n was
// answered by or for a person (not withdrawn) and is task-less or attached to T or S."
// Each clause is tried once; the question that nobody has answered yet is in the cancel
// test above.
func TestS3WhichQuestionConfirmsACancelOrAMerge(t *testing.T) {
	const reason = "the page it belongs to is being replaced"
	bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
		ana := w.Actor("ana", "person", "ana-laptop")
		agent := w.Actor("claude-code", "agent", "sess-a")
		ask := func(args ...string) string {
			t.Helper()
			var res api.AskResult
			agent.JSON(&res, append([]string{"ask"}, args...)...).OK()
			if res.Question.ID == "" || res.Question.Kind != api.QuestionKindApproval {
				t.Fatalf("%s should ask for approval: %+v", brand.Cmd(append([]string{"ask"}, args...)...), res)
			}
			return res.Question.ID
		}
		canceled := func(id string) bool {
			t.Helper()
			return s3Brief(t, agent, id).Task.Status == api.StatusCanceled
		}
		footer := s3File(t, ana, "fix the footer overlap", "--done-when", "the footer no longer covers the last row on a phone")
		pricing := s3File(t, ana, "Update the pricing page copy", "--done-when", "the page shows the 2026 prices")
		emails := s3File(t, ana, "Translate the onboarding emails into French", "--done-when", "a French account gets French emails")

		// "not withdrawn": a question the agent took back approved nothing.
		withdrawn := ask(footer, "--approval", "May I cancel this?")
		agent.Run("answer", withdrawn, "--withdraw", "asked too early").OK()
		s3Refused(t, agent, "cancel", footer, "--reason", reason, "--confirmed", withdrawn)

		// "attached to T": an answer about another task does not carry over …
		aboutPricing := ask(pricing, "--approval", "May I cancel the pricing task?")
		ana.Run("answer", aboutPricing, "Yes.").OK()
		s3Refused(t, agent, "cancel", footer, "--reason", reason, "--confirmed", aboutPricing)
		if canceled(footer) {
			t.Fatalf("%s was canceled by a refused command", footer)
		}
		// … and confirms for the task it is about.
		agent.Run("cancel", pricing, "--reason", reason, "--confirmed", aboutPricing).OK()
		if !canceled(pricing) {
			t.Errorf("%s is not canceled although %s approved it", pricing, aboutPricing)
		}

		// "task-less": a question about no task, answered by a person.
		general := ask("--general", "--approval", "May I cancel "+footer+"? The footer was rebuilt.")
		ana.Run("answer", general, "Yes.").OK()
		agent.Run("cancel", footer, "--reason", reason, "--confirmed", general).OK()
		if !canceled(footer) {
			t.Errorf("%s is not canceled although %s approved it", footer, general)
		}

		// "by or for a person": an answer that an agent passes on for a person.
		relayed := ask(emails, "--approval", "May I cancel this?")
		agent.Run("answer", relayed, "Yes, she said so in the standup.", "--for", "ana").OK()
		agent.Run("cancel", emails, "--reason", reason, "--confirmed", relayed).OK()
		if !canceled(emails) {
			t.Errorf("%s is not canceled although %s was answered for a person", emails, relayed)
		}

		// "or S": for a merge, a question on the task that survives will do.
		first := s3File(t, agent, "Fix flaky login test", "--done-when", "passes 50 consecutive runs")
		hers := s3File(t, ana, "Login test fails randomly", "--done-when", "CI is green ten times in a row", "--new")
		s3Refused(t, agent, "cancel", hers, "--dup-of", first)
		onSurvivor := ask(first, "--approval", "May I merge "+hers+" into this one?")
		ana.Run("answer", onSurvivor, "Yes.").OK()
		var merged api.CancelResult
		agent.JSON(&merged, "cancel", hers, "--dup-of", first, "--confirmed", onSurvivor).OK()
		if merged.MergedInto != first || !canceled(hers) {
			t.Errorf("the merge of %s into %s, confirmed by %s: %+v", hers, first, onSurvivor, merged)
		}
		// Rule 7, "The event records which": the log names the question.
		if ev := s3Event(s3Backlog(t, agent), "merge", hers); ev == nil || ev.Question != onSurvivor {
			t.Errorf("the log should hold the merge of %s with %s as its confirmation: %+v", hers, onSurvivor, ev)
		}
	})
}

// DESIGN section 5, groom: a no-criteria finding is an "open task with no criterion;
// person-filed ones first". DECISIONS says why: "a person's one-line filing waits
// unnoticed" otherwise. Giving such a task its done-when is an ordinary update, which
// rule 7 does not guard (DESIGN, update: "Anyone may update; the event records who").
func TestS3NoCriteriaListsWhatAPersonFiledFirst(t *testing.T) {
	bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
		agent := w.Actor("claude-code", "agent", "sess-a")
		ana := w.Actor("ana", "person", "ana-laptop")
		early := s3File(t, agent, "Document the export flag")
		hers := s3File(t, ana, "fix the footer overlap")
		late := s3File(t, agent, "Tidy the changelog headings")

		bare := s3Of(s3Groom(t, agent), api.FindingNoCriteria)
		var ids []string
		for _, f := range bare {
			ids = append(ids, f.IDs...)
		}
		if !s3Equal(ids, []string{hers, early, late}) {
			t.Fatalf("groom lists the tasks without criteria as %q; want the person's %s first, then %s and %s", ids, hers, early, late)
		}

		// The agent writes the criterion with the command groom printed, no questions
		// asked, and the finding is gone. The log says who wrote it.
		agent.Run(s3Args(t, bare[0].Suggest[0], "the footer no longer covers the last row on a phone")...).OK()
		ids = nil
		for _, f := range s3Of(s3Groom(t, agent), api.FindingNoCriteria) {
			ids = append(ids, f.IDs...)
		}
		if !s3Equal(ids, []string{early, late}) {
			t.Errorf("after the update groom lists %q, want %s and %s", ids, early, late)
		}
		if task := s3Brief(t, agent, hers).Task; task.State != api.StateReady || len(task.DoneWhen) != 1 {
			t.Errorf("%s is %s with %d criteria, want it ready with one", hers, task.State, len(task.DoneWhen))
		}
		if ev := s3Event(s3Backlog(t, agent), "update", hers); ev == nil || ev.Session != "sess-a" || ev.ActorKind != api.KindAgent {
			t.Errorf("the log should hold the update of %s by the agent's session: %+v", hers, ev)
		}
	})
}

// A finding is about the backlog, not about who is busy. DESIGN section 5, groom: a
// duplicates finding is "a suspect pair, both live", an orphaned one a "live task whose
// parent is canceled"; section 3: "Live means open or active". So a session at work on
// one of the two tasks, or on the orphan, does not hide the finding from the session
// that grooms.
func TestS3TasksAtWorkAreStillFindings(t *testing.T) {
	bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
		a := w.Actor("claude-code", "agent", "sess-a")
		b := w.Actor("codex", "agent", "sess-b")
		c := w.Actor("claude-code", "agent", "sess-c")
		groomer := w.Actor("codex", "agent", "sess-groom")

		first := s3File(t, a, "Fix flaky login test", "--done-when", "passes 50 consecutive runs")
		b.Run("add", "Login test fails randomly", "--done-when", "CI is green ten times in a row").Exit(api.ExitCandidates)
		second := s3File(t, b, "Login test fails randomly", "--done-when", "CI is green ten times in a row", "--new")
		goal := s3File(t, a, "Stabilise CI", "--done-when", "main is green 20 runs in a row")
		orphan := s3File(t, a, "Cache module downloads on the CI runners", "--parent", goal, "--done-when", "a cold job takes under two minutes")

		// Sessions take the work: one of the pair, and the child of the goal. Then the goal
		// is canceled under the child's feet.
		a.Run("claim", first).OK()
		c.Run("claim", orphan).OK()
		a.Run("cancel", goal, "--reason", "CI moves to hosted runners next quarter").OK()
		for _, id := range []string{first, orphan} {
			if status := s3Brief(t, groomer, id).Task.Status; status != api.StatusActive {
				t.Fatalf("%s is %s, want it active: the test is about tasks at work", id, status)
			}
		}

		g := s3Groom(t, groomer)
		if dup := s3Of(g, api.FindingDuplicates); len(dup) != 1 || !s3Equal(dup[0].IDs, []string{first, second}) {
			t.Errorf("with %s at work groom should still report %s ~ %s: %+v", first, first, second, g.Findings)
		}
		if orph := s3Of(g, api.FindingOrphaned); len(orph) != 1 || !s3Equal(orph[0].IDs, []string{orphan}) || !s3InOrder(orph[0].Reason, "parent", goal, "canceled") {
			t.Errorf("with %s at work groom should still report it orphaned, its parent %s canceled: %+v", orphan, goal, g.Findings)
		}
		if g.Total != 2 {
			t.Errorf("groom counts %d findings an agent can fix, want 2: %+v", g.Total, g.Findings)
		}
		groomer.Run("groom", "--check").Exit(api.ExitFindings)
	})
}

// ---------------------------------------------------------------------------------------
// The seeded backlog
// ---------------------------------------------------------------------------------------

// s3Mess names what is wrong in the seeded backlog: one finding of each kind.
type s3Mess struct {
	first, second string // duplicates?   filed apart although the check found them alike
	bare          string // no criteria   filed without done-when
	bounced       string // stalled       taken and given back by three sessions …
	problem       string //               … and held by this problem, which the tool raised
	goal, orphan  string // orphaned      the open child of a canceled goal
	parked        string // old question  the task a session parked on a question …
	question      string //               … which is this one; three more tasks wait on that task
}

// s3SeedMess makes a backlog messy the way backlogs get messy: by several sessions, with
// ordinary commands, over a few hours. Nothing is written to the store behind the tool's
// back. Each step is checked as far as it takes to know that the mess is the intended
// one; what groom makes of it is the test's business.
func s3SeedMess(t *testing.T, w *bintest.World) s3Mess {
	t.Helper()
	a := w.Actor("claude-code", "agent", "sess-a")
	b := w.Actor("codex", "agent", "sess-b")
	c := w.Actor("claude-code", "agent", "sess-c")
	var m s3Mess

	// duplicates?  Two sessions file the same flaky test in different words (scenario
	// 2), and the second one insists that it is new work.
	m.first = s3File(t, a, "Fix flaky login test", "--done-when", "passes 50 consecutive runs")
	w.Advance(2 * time.Hour)
	b.Run("add", "Login test fails randomly", "--done-when", "CI is green ten times in a row").Exit(api.ExitCandidates)
	m.second = s3File(t, b, "Login test fails randomly", "--done-when", "CI is green ten times in a row", "--new")

	// no criteria  A one-line follow-up: nobody can tell when it is done.
	m.bare = s3File(t, a, "Document the export flag")

	// stalled  Three sessions take the same task and give it back, one with a handoff
	// note and two without a word. Rule 6: "After three reopen or release events on one
	// task, the tool raises a problem for the person and holds the task until it is
	// answered."
	m.bounced = s3File(t, b, "Bump parser dependency", "--done-when", "go.mod names parser v2 and the build passes")
	a.Run("claim", m.bounced).OK()
	w.Advance(time.Hour)
	a.Run("note", m.bounced, "--handoff", "v2 changes the Parse signature; fourteen call sites to touch").OK()
	b.Run("claim", m.bounced).OK()
	w.Advance(time.Hour)
	b.Run("update", m.bounced, "--release").OK()
	c.Run("claim", m.bounced).OK()
	w.Advance(time.Hour)
	var released api.UpdateResult
	c.JSON(&released, "update", m.bounced, "--release").OK()
	if len(released.Raised) != 1 || released.Raised[0].Source != api.QuestionSourceRetryCap || released.Task.State != api.StateStuck {
		t.Fatalf("the third release should raise the retry cap's problem and leave %s stuck: %+v", m.bounced, released)
	}
	m.problem = released.Raised[0].ID

	// orphaned  A goal is canceled while a child of it is still open.
	m.goal = s3File(t, a, "Stabilise CI", "--done-when", "main is green 20 runs in a row")
	m.orphan = s3File(t, a, "Cache module downloads on the CI runners", "--parent", m.goal, "--done-when", "a cold job takes under two minutes")
	var canceled api.CancelResult
	a.JSON(&canceled, "cancel", m.goal, "--reason", "CI moves to hosted runners next quarter").OK()
	if !s3Equal(canceled.Orphans, []string{m.orphan}) {
		t.Fatalf("canceling %s should report %s as left behind: %+v", m.goal, m.orphan, canceled)
	}

	// old question  A session parks a task on a question for a person. Three more tasks
	// wait on that task, each in one of the ways DESIGN section 5 counts ("Question
	// impact": "T, every task T blocks transitively, and every ancestor of those"): one
	// it blocks, one at one remove, and the goal it belongs to. So the question holds up
	// four ("blocks 4").
	retire := s3File(t, a, "Retire the v1 API", "--done-when", "nothing answers under /v1 and the docs say so")
	m.parked = s3File(t, a, "Remove the v1 API endpoints", "--parent", retire, "--done-when", "no route under /v1 answers")
	docs := s3File(t, a, "Delete the old API reference pages", "--blocked-by", m.parked, "--done-when", "the docs site has no v1 section")
	s3File(t, a, "Announce the shutdown date in the changelog", "--blocked-by", docs, "--done-when", "the changelog names the date")
	a.Run("claim", m.parked).OK()
	var asked api.AskResult
	a.JSON(&asked, "ask", m.parked, "Keep v1 API?").OK()
	if asked.Question.ID == "" || asked.Question.Blocks != 4 || asked.Parked != m.parked {
		t.Fatalf("the question should park %s and hold up 4 tasks: %+v", m.parked, asked)
	}
	m.question = asked.Question.ID
	return m
}

// ---------------------------------------------------------------------------------------
// Helpers of this file
// ---------------------------------------------------------------------------------------

// s3File files a task and returns its id. The add has to create it.
func s3File(t *testing.T, a *bintest.Actor, title string, flags ...string) string {
	t.Helper()
	var res api.AddResult
	r := a.JSON(&res, append([]string{"add", title}, flags...)...).OK()
	if res.Created == nil || res.Created.ID == "" {
		t.Fatalf("add %q created nothing:\n%s", title, r.Stdout)
	}
	return res.Created.ID
}

// s3Groom returns the grooming findings.
func s3Groom(t *testing.T, a *bintest.Actor) api.GroomResult {
	t.Helper()
	var res api.GroomResult
	a.JSON(&res, "groom").OK()
	return res
}

// s3Of returns the findings of one kind.
func s3Of(g api.GroomResult, kind string) []api.Finding {
	var out []api.Finding
	for _, f := range g.Findings {
		if f.Kind == kind {
			out = append(out, f)
		}
	}
	return out
}

// s3Prime returns the session briefing.
func s3Prime(t *testing.T, a *bintest.Actor) api.PrimeResult {
	t.Helper()
	var res api.PrimeResult
	a.JSON(&res, "prime").OK()
	return res
}

// s3Brief returns what `show` says about a task, with every note.
func s3Brief(t *testing.T, a *bintest.Actor, id string) api.Brief {
	t.Helper()
	var res api.ShowResult
	r := a.JSON(&res, "show", id, "--notes", "all").OK()
	if res.Brief == nil {
		t.Fatalf("show %s returned no brief:\n%s", id, r.Stdout)
	}
	return *res.Brief
}

// s3Shown is what `show` says about a task, for comparing before and after: the whole
// brief as JSON text, without the trail that a cancel or a merge and its undo leave on
// purpose. That trail is the time of the last change, the notes the tool wrote itself,
// and the undo in the task's history. Everything else has to be as it was: the task's
// fields, criteria, tags and links, its questions, and the notes people and agents wrote.
func s3Shown(t *testing.T, a *bintest.Actor, id string) string {
	t.Helper()
	b := s3Brief(t, a, id)
	b.Task.UpdatedAt = time.Time{}
	var notes []api.Note
	for _, n := range b.Notes {
		if !n.Auto {
			notes = append(notes, n)
		}
	}
	b.Notes = notes
	var history []api.Event
	for _, ev := range b.History {
		if ev.Op != "undo" {
			history = append(history, ev)
		}
	}
	b.History = history
	out, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// s3Backlog reads the whole store through `export`.
func s3Backlog(t *testing.T, a *bintest.Actor) api.ExportResult {
	t.Helper()
	var res api.ExportResult
	a.JSON(&res, "export").OK()
	return res
}

// s3Unchanged fails the test when the tasks, the questions or the log differ between two
// exports: a command that was refused changes nothing.
func s3Unchanged(t *testing.T, what string, before, after api.ExportResult) {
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

// s3Event returns the newest event of the log with the given op on the given task.
func s3Event(store api.ExportResult, op, task string) *api.Event {
	for i := len(store.Events) - 1; i >= 0; i-- {
		if ev := store.Events[i]; ev.Op == op && ev.Task == task {
			return &ev
		}
	}
	return nil
}

// s3Names reports whether an event of the log names a person: in its readable line or
// in its data.
func s3Names(ev *api.Event, person string) bool {
	return strings.Contains(ev.Summary, "for "+person) || strings.Contains(string(ev.Data), strconv.Quote(person))
}

// s3Refused runs a command that a guard has to refuse: exit code 5 and, with --json, an
// error of class refused that says what to do next. It returns that error.
func s3Refused(t *testing.T, a *bintest.Actor, args ...string) *api.Error {
	t.Helper()
	r := a.JSON(nil, args...).Exit(api.ExitRefused)
	e := r.Err()
	if e == nil || e.Code != api.CodeRefused || len(e.Hints) == 0 {
		t.Fatalf("%s exited 5 without an error of class refused that has hints:\n%s", brand.Cmd(args...), r.Stdout)
	}
	return e
}

// s3Hint returns the index of the first hint of e that holds the fragment, or -1.
func s3Hint(e *api.Error, fragment string) int {
	for i, h := range e.Hints {
		if strings.Contains(h, fragment) {
			return i
		}
	}
	return -1
}

func s3IDs(tasks []api.TaskSummary) []string {
	ids := make([]string, len(tasks))
	for i, t := range tasks {
		ids[i] = t.ID
	}
	return ids
}

func s3Equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// s3InOrder reports whether the fragments appear in s in the order given.
func s3InOrder(s string, fragments ...string) bool {
	for _, f := range fragments {
		i := strings.Index(s, f)
		if i < 0 {
			return false
		}
		s = s[i+len(f):]
	}
	return true
}

// s3Row returns the index of the first line that, leading blanks aside, starts with
// label and then holds the fragments in order; -1 when there is none.
func s3Row(lines []string, label string, fragments ...string) int {
	for i, line := range lines {
		if rest, ok := strings.CutPrefix(strings.TrimLeft(line, " "), label); ok && s3InOrder(rest, fragments...) {
			return i
		}
	}
	return -1
}

// s3HasLine reports whether one of the lines, blanks around it aside, is exactly text.
func s3HasLine(lines []string, text string) bool {
	for _, line := range lines {
		if strings.TrimSpace(line) == text {
			return true
		}
	}
	return false
}

// s3Printed returns what follows label on the first line of text that, leading blanks
// aside, starts with it: the command after "undo:" in the result of a cancel. It is ""
// when there is no such line.
func s3Printed(text, label string) string {
	for _, line := range strings.Split(text, "\n") {
		if rest, ok := strings.CutPrefix(strings.TrimLeft(line, " "), label); ok {
			return strings.TrimSpace(rest)
		}
	}
	return ""
}

// s3Text stands, in an expected command, for text that the session has to write.
const s3Text = "<text>"

// s3Args turns a command the tool printed (a suggestion of groom, a hint of an error, the
// undo of a cancel) into the arguments that run it: the words a POSIX shell would make
// of the line, without the program's name. Where the line holds the placeholder for
// text the caller has to write ("..."), text takes its place.
func s3Args(t *testing.T, line, text string) []string {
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
	args := words[1:]
	for i, arg := range args {
		if arg == "..." || arg == "…" {
			if text == "" {
				t.Fatalf("the command %q needs text, and the test has none for it", line)
			}
			args[i] = text
		}
	}
	return args
}
