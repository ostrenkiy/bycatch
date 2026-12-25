package scenario

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/bintest"
)

// Scenario 5 of docs/SPEC.md, "Priority and blocking":
//
//	A low-priority task blocks an urgent one. claim --next hands out the blocker first.
//	Closing it makes the urgent task ready with no manual step.
//
// Behind it stand two of the spec's fixed rules:
//
//	3. Order. claim --next orders by effective priority, then age. A task inherits the
//	   most urgent priority among its ancestors and the tasks it blocks, so a minor
//	   blocker cannot starve urgent work.
//	4. Unblocking. Closing a blocker frees its dependents.

// The scenario itself, in a backlog that holds other ready work of middling priority:
// without rule 3 the blocker, the youngest task of the lowest priority, would be handed
// out last of all.
func TestS5LowPriorityBlockerOfUrgentWorkIsHandedOutFirst(t *testing.T) {
	bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
		ana := w.Actor("ana", "person", "s5-ana")
		one := w.Actor("claude-code", "agent", "s5-one")
		two := w.Actor("codex", "agent", "s5-two")

		// Ordinary work, filed over four days. By priority and age alone it is handed
		// out as: changelog (p1), docs (p2, older), quiet (p2, younger), rename (p3).
		docs := s5File(t, ana, "Document the export command", "--priority", "2",
			"--done-when", "the README shows an example")
		w.Advance(24 * time.Hour)
		changelog := s5File(t, ana, "Tidy the changelog", "--priority", "1",
			"--done-when", "entries are grouped by release")
		w.Advance(24 * time.Hour)
		quiet := s5File(t, ana, "Add a --quiet mode to the importer", "--priority", "2",
			"--done-when", "an import with --quiet prints nothing on success")
		w.Advance(24 * time.Hour)
		rename := s5File(t, ana, "Rename the config file", "--priority", "3",
			"--done-when", "the old name is still read")
		w.Advance(24 * time.Hour)

		// "A low-priority task blocks an urgent one."
		blocker := s5File(t, ana, "Bump parser dependency", "--priority", "3",
			"--done-when", "go.mod names parser v2 and the tests pass")
		w.Advance(2 * time.Hour)
		urgent := s5File(t, ana, "Ship the hotfix for the crash on empty input", "--priority", "0",
			"--blocked-by", blocker,
			"--done-when", "release v1.0.1 is tagged")
		w.Advance(time.Hour)

		// Blocked is derived from the data, never set by hand: the urgent task is not in
		// the queue, and its brief names what stands in the way.
		var brief api.ShowResult
		ana.JSON(&brief, "show", urgent).OK()
		if brief.Brief == nil {
			t.Fatalf("show %s returned no brief", urgent)
		}
		if got := brief.Brief.Task.State; got != api.StateBlocked {
			t.Errorf("the urgent task is %q, want %q while its blocker is open", got, api.StateBlocked)
		}
		if got := s5IDs(brief.Brief.BlockedBy); !slices.Equal(got, []string{blocker}) {
			t.Errorf("the urgent task is blocked by %v, want [%s]", got, blocker)
		}

		// Rule 3: the blocker inherits the urgency of the task that waits on it, so it
		// heads the queue although its own priority is the lowest there is.
		ready := s5Ready(t, ana)
		order := []string{blocker, changelog, docs, quiet, rename}
		if got := s5IDs(ready.Tasks); !slices.Equal(got, order) {
			t.Fatalf("ready lists %v, want %v (the blocker, then by priority, then by age)", got, order)
		}
		if ready.Total != len(order) {
			t.Errorf("ready counts %d tasks, want %d", ready.Total, len(order))
		}
		if q := ready.Queue; q.Ready != len(order) || q.Blocked != 1 || q.Active != 0 {
			t.Errorf("the queue counts %+v, want %d ready, 1 blocked (the urgent task), 0 active", q, len(order))
		}
		head := ready.Tasks[0]
		if head.Priority != 3 || head.EffectivePriority != 0 {
			t.Errorf("the blocker has priority %d and effective priority %d, want 3 and 0", head.Priority, head.EffectivePriority)
		}
		if !slices.Equal(head.Unblocks, []string{urgent}) {
			t.Errorf("the blocker's row says it unblocks %v, want [%s]", head.Unblocks, urgent)
		}
		for _, row := range ready.Tasks[1:] {
			if row.EffectivePriority != row.Priority {
				t.Errorf("%s waits on nothing urgent, yet its effective priority is %d and its own %d", row.ID, row.EffectivePriority, row.Priority)
			}
		}

		// The order ready prints, in the shape of DESIGN section 7:
		//
		//	ready 14, showing 3
		//	T-52  p3→p0  "Bump parser dependency"     unblocks T-60 · 3d
		//	T-41  p1     "Fix flaky login test"       2h
		text := ana.Run("ready").OK().Stdout
		lines := s5TaskLines(text)
		if got := s5LineIDs(lines); !slices.Equal(got, order) {
			t.Fatalf("ready prints the tasks as %v, want %v\n%s", got, order, text)
		}
		if first, _, _ := strings.Cut(text, "\n"); first != "ready 5" && !strings.HasPrefix(first, "ready 5,") {
			t.Errorf("ready's first line is %q, want it to count the ready tasks: %q", first, "ready 5")
		}
		if f := strings.Fields(lines[0]); len(f) < 2 || f[1] != "p3→p0" {
			t.Errorf("the blocker's line should show its priority as raised, p3→p0:\n%s", lines[0])
		}
		if !strings.Contains(lines[0], `"Bump parser dependency"`) || !strings.HasSuffix(lines[0], "unblocks "+urgent+" · 3h") {
			t.Errorf("the blocker's line should carry its title in quotes, then what it unblocks and its age:\n%s", lines[0])
		}
		if f := strings.Fields(lines[1]); len(f) < 2 || f[1] != "p1" || !strings.Contains(lines[1], `"Tidy the changelog"`) {
			t.Errorf("a task nothing urgent waits on shows its own priority:\n%s", lines[1])
		}
		short := ana.Run("ready", "--limit", "2").OK().Stdout
		if first, _, _ := strings.Cut(short, "\n"); first != "ready 5, showing 2" {
			t.Errorf("ready --limit 2 starts with %q, want %q", first, "ready 5, showing 2")
		}
		if got := s5LineIDs(s5TaskLines(short)); !slices.Equal(got, order[:2]) {
			t.Errorf("ready --limit 2 prints %v, want the top of the queue %v", got, order[:2])
		}

		// The session briefing shows the same top of the queue.
		var prime api.PrimeResult
		one.JSON(&prime, "prime").OK()
		if got := s5IDs(prime.Ready); !slices.Equal(got, order) || prime.ReadyTotal != len(order) {
			t.Errorf("prime lists %v of %d ready, want %v of %d", got, prime.ReadyTotal, order, len(order))
		}

		// A session cannot jump the queue by naming the urgent task: the refusal says
		// what is in the way.
		refused := one.JSON(nil, "claim", urgent).Exit(api.ExitConflict)
		if e := refused.Err(); e == nil || e.Code != api.CodeConflict || !strings.Contains(e.Message, blocker) || len(e.Hints) == 0 {
			t.Errorf("claiming the blocked task should fail as a conflict that names %s and says what to do: %+v", blocker, e)
		}

		// "claim --next hands out the blocker first."
		handed := s5Next(t, one).Brief
		if handed.Task.ID != blocker {
			t.Fatalf("claim --next handed out %s, want the blocker %s", handed.Task.ID, blocker)
		}
		if got := s5IDs(handed.Blocks); !slices.Equal(got, []string{urgent}) {
			t.Errorf("the blocker's brief says it blocks %v, want [%s]", got, urgent)
		}
		if handed.Task.Priority != 3 || handed.Task.EffectivePriority != 0 {
			t.Errorf("the claimed blocker has priority %d and effective priority %d, want 3 and 0", handed.Task.Priority, handed.Task.EffectivePriority)
		}

		// A blocker that is being worked on still blocks. The next session gets the
		// next task in order, not the urgent one.
		if got := s5Next(t, two).Brief.Task.ID; got != changelog {
			t.Fatalf("with the blocker claimed, claim --next handed out %s, want %s", got, changelog)
		}
		if got := s5Ready(t, ana); !slices.Equal(s5IDs(got.Tasks), []string{docs, quiet, rename}) || got.Queue.Blocked != 1 {
			t.Errorf("while the blocker is active, ready lists %v with %d blocked, want %v with 1 blocked",
				s5IDs(got.Tasks), got.Queue.Blocked, []string{docs, quiet, rename})
		}

		// "Closing it makes the urgent task ready with no manual step."
		w.Advance(3 * time.Hour)
		var closed api.DoneResult
		one.JSON(&closed, "done", blocker,
			"--outcome", "parser v2 is in go.mod and the suite is green",
			"--evidence", "go test ./... passes at 4e1f").OK()
		if closed.Task.Status != api.StatusDone {
			t.Errorf("the blocker is %q after done", closed.Task.Status)
		}
		if got := s5IDs(closed.NowReady); !slices.Equal(got, []string{urgent}) {
			t.Errorf("done reports %v as now ready, want [%s]", got, urgent)
		}
		after := s5Ready(t, ana)
		if got, want := s5IDs(after.Tasks), []string{urgent, docs, quiet, rename}; !slices.Equal(got, want) {
			t.Fatalf("after the blocker closed, ready lists %v, want %v", got, want)
		}
		if top := after.Tasks[0]; top.State != api.StateReady || top.Priority != 0 || after.Queue.Blocked != 0 {
			t.Errorf("the urgent task is %q with priority %d and %d tasks are blocked; want ready, 0 and 0", top.State, top.Priority, after.Queue.Blocked)
		}

		// The urgent task is what the next claim --next hands out.
		if got := s5Next(t, one).Brief.Task.ID; got != urgent {
			t.Fatalf("after the blocker closed, claim --next handed out %s, want the urgent task %s", got, urgent)
		}
		// No manual step: between its filing and this claim nothing was written on it.
		if got := s5Ops(t, ana, urgent); !slices.Equal(got, []string{"add", "claim"}) {
			t.Errorf("the log of the urgent task is %v, want [add claim]", got)
		}
	})
}

// The urgent work need not be the task next in line. Rule 3 lets urgency flow down from
// "its ancestors and the tasks it blocks", and DESIGN section 4 adds "transitively and in
// any mix". Here it comes from a goal, through the goal's child, along two blockers:
//
//	staging (p3) --blocks--> rehearse (p3) --blocks--> migrate (p2) --part of--> goal (p0)
//
// Rule 4 says that closing a blocker frees its dependents. A canceled task is closed
// too (DESIGN section 4: "A canceled blocker frees its dependents as a done one does"),
// so one link of the chain is closed with done and the other with cancel.
func TestS5UrgencyPassesDownAChainOfBlockers(t *testing.T) {
	bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
		ana := w.Actor("ana", "person", "s5-ana")
		agent := w.Actor("codex", "agent", "s5-chain")

		// The urgent goal and its one task are filed first; what has to happen before
		// that task is found later. A task of priority 1 competes with them.
		goal := s5File(t, ana, "Serve orders from the new schema before the freeze", "--priority", "0",
			"--done-when", "production reads and writes orders in the new schema")
		migrate := s5File(t, ana, "Migrate the orders table", "--priority", "2", "--parent", goal,
			"--done-when", "every order row is in the new table")
		w.Advance(time.Hour)
		review := s5File(t, ana, "Review the wording of the billing dashboard", "--priority", "1",
			"--done-when", "every label is approved by support")
		w.Advance(time.Hour)
		rehearse := s5File(t, ana, "Rehearse the migration on staging", "--priority", "3",
			"--blocks", migrate,
			"--done-when", "the rehearsal log shows no lost rows")
		w.Advance(time.Hour)
		staging := s5File(t, ana, "Give staging a copy of last night's backup", "--priority", "3",
			"--blocks", rehearse,
			"--done-when", "staging answers queries on yesterday's data")
		w.Advance(time.Hour)

		// Only the far end of the chain can be worked on. It carries the urgency of the
		// goal three links away, which puts it ahead of the task of priority 1.
		ready := s5Ready(t, ana)
		if got, want := s5IDs(ready.Tasks), []string{staging, review}; !slices.Equal(got, want) {
			t.Fatalf("ready lists %v, want %v", got, want)
		}
		if head := ready.Tasks[0]; head.Priority != 3 || head.EffectivePriority != 0 {
			t.Errorf("the far end of the chain has priority %d and effective priority %d, want 3 and 0", head.Priority, head.EffectivePriority)
		}
		if q := ready.Queue; q.Blocked != 2 || q.Goals != 1 {
			t.Errorf("the queue counts %d blocked and %d goals, want 2 (the rehearsal and the migration) and 1", q.Blocked, q.Goals)
		}

		if got := s5Next(t, agent).Brief.Task.ID; got != staging {
			t.Fatalf("claim --next handed out %s, want the far end of the chain, %s", got, staging)
		}
		var closed api.DoneResult
		agent.JSON(&closed, "done", staging,
			"--outcome", "staging runs on last night's backup",
			"--evidence", "select max(created_at) from orders on staging returns yesterday").OK()
		if got := s5IDs(closed.NowReady); !slices.Equal(got, []string{rehearse}) {
			t.Errorf("done reports %v as now ready, want the next link [%s]", got, rehearse)
		}

		// The next link is ready now and has the same urgency; the migration still waits.
		ready = s5Ready(t, ana)
		if got, want := s5IDs(ready.Tasks), []string{rehearse, review}; !slices.Equal(got, want) {
			t.Fatalf("after the first blocker closed, ready lists %v, want %v", got, want)
		}
		if head := ready.Tasks[0]; head.EffectivePriority != 0 || !slices.Equal(head.Unblocks, []string{migrate}) {
			t.Errorf("the rehearsal has effective priority %d and unblocks %v, want 0 and [%s]", head.EffectivePriority, head.Unblocks, migrate)
		}

		// The person decides that the rehearsal is not needed. Canceling it closes it,
		// and that frees the migration as a done would.
		var canceled api.CancelResult
		ana.JSON(&canceled, "cancel", rehearse, "--reason", "staging now mirrors production; the rehearsal adds nothing").OK()
		if canceled.Task.Status != api.StatusCanceled {
			t.Errorf("the rehearsal is %q after cancel", canceled.Task.Status)
		}
		ready = s5Ready(t, ana)
		if got, want := s5IDs(ready.Tasks), []string{migrate, review}; !slices.Equal(got, want) {
			t.Fatalf("after the last blocker was canceled, ready lists %v, want %v", got, want)
		}
		// The migration's own priority is 2. It comes before the task of priority 1
		// because the goal it is a part of is urgent.
		if head := ready.Tasks[0]; head.State != api.StateReady || head.Priority != 2 || head.EffectivePriority != 0 {
			t.Errorf("the migration is %q with priority %d and effective priority %d, want ready, 2 and 0", head.State, head.Priority, head.EffectivePriority)
		}
		if ready.Queue.Blocked != 0 {
			t.Errorf("%d tasks are still blocked, want 0", ready.Queue.Blocked)
		}
		if got := s5Next(t, agent).Brief.Task.ID; got != migrate {
			t.Fatalf("claim --next handed out %s, want the migration %s", got, migrate)
		}
	})
}

// Rule 3: "claim --next orders by effective priority, then age." An inherited priority
// is a priority like any other: a blocker raised to 0 stands among the tasks of priority
// 0 by its age, ahead of a younger urgent task and behind an older one, and two blockers
// raised alike are handed out oldest first whatever their own priorities. Every task of
// effective priority 0 comes before the oldest task of priority 1.
func TestS5EqualUrgencyIsHandedOutOldestFirst(t *testing.T) {
	bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
		ana := w.Actor("ana", "person", "s5-ana")
		agent := w.Actor("codex", "agent", "s5-order")

		changelog := s5File(t, ana, "Tidy the changelog", "--priority", "1",
			"--done-when", "entries are grouped by release")
		w.Advance(time.Hour)
		key := s5File(t, ana, "Rotate the leaked deploy key", "--priority", "0",
			"--done-when", "the old key is revoked")
		w.Advance(time.Hour)
		parser := s5File(t, ana, "Bump parser dependency", "--priority", "3",
			"--done-when", "go.mod names parser v2 and the tests pass")
		w.Advance(time.Hour)
		regression := s5File(t, ana, "Add a regression test for empty input", "--priority", "2",
			"--done-when", "the test fails on v1.0.0 and passes on the fix")
		w.Advance(time.Hour)
		urgent := s5File(t, ana, "Ship the hotfix for the crash on empty input", "--priority", "0",
			"--blocked-by", parser, "--blocked-by", regression,
			"--done-when", "release v1.0.1 is tagged")
		w.Advance(time.Hour)
		backup := s5File(t, ana, "Restore the nightly backup job", "--priority", "0",
			"--done-when", "last night's backup exists")
		w.Advance(time.Hour)

		order := []string{key, parser, regression, backup, changelog}
		ready := s5Ready(t, ana)
		if got := s5IDs(ready.Tasks); !slices.Equal(got, order) {
			t.Fatalf("ready lists %v, want %v: effective priority 0 oldest first (the deploy key, the two blockers, the backup), then the task of priority 1", got, order)
		}
		for i, want := range []struct{ own, eff int }{{0, 0}, {3, 0}, {2, 0}, {0, 0}, {1, 1}} {
			if row := ready.Tasks[i]; row.Priority != want.own || row.EffectivePriority != want.eff {
				t.Errorf("%s has priority %d and effective priority %d, want %d and %d", row.ID, row.Priority, row.EffectivePriority, want.own, want.eff)
			}
		}
		for _, row := range ready.Tasks[1:3] {
			if !slices.Equal(row.Unblocks, []string{urgent}) {
				t.Errorf("%s should say it unblocks %s: %v", row.ID, urgent, row.Unblocks)
			}
		}
		lines := s5TaskLines(ana.Run("ready").OK().Stdout)
		if got := s5LineIDs(lines); !slices.Equal(got, order) {
			t.Fatalf("ready prints the tasks as %v, want %v", got, order)
		}
		for i, want := range []string{"p0", "p3→p0", "p2→p0", "p0", "p1"} {
			if f := strings.Fields(lines[i]); f[1] != want {
				t.Errorf("the line of %s shows the priority %q, want %q:\n%s", f[0], f[1], want, lines[i])
			}
		}

		// claim --next hands them out in that order, one per call.
		for _, want := range order {
			if got := s5Next(t, agent).Brief.Task.ID; got != want {
				t.Fatalf("claim --next handed out %s, want %s (the order %v)", got, want, order)
			}
		}
		if got := s5Ready(t, ana); got.Total != 0 || got.Queue.Blocked != 1 {
			t.Errorf("with everything else claimed, ready counts %d tasks and %d blocked, want 0 and 1 (the hotfix)", got.Total, got.Queue.Blocked)
		}
	})
}

// A blocker is urgent for as long as the urgent work waits on it, and no longer. Rule 3
// gives a task the urgency of "the tasks it blocks", and DESIGN section 4 says whose:
// "the priority of every live task that waits on it". When the person drops the urgent
// task, its blocker goes back to its own place in the queue; when the person undoes
// that, the blocker is first again. Both by derivation, with no step on the blocker.
func TestS5UrgencyLastsAsLongAsTheUrgentWork(t *testing.T) {
	bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
		ana := w.Actor("ana", "person", "s5-ana")
		agent := w.Actor("claude-code", "agent", "s5-after")

		review := s5File(t, ana, "Review the error messages of the importer", "--priority", "1",
			"--done-when", "every message names the line it is about")
		w.Advance(time.Hour)
		docs := s5File(t, ana, "Document the export command", "--priority", "2",
			"--done-when", "the README shows an example")
		w.Advance(time.Hour)
		blocker := s5File(t, ana, "Bump parser dependency", "--priority", "3",
			"--done-when", "go.mod names parser v2 and the tests pass")
		w.Advance(time.Hour)
		urgent := s5File(t, ana, "Ship the hotfix for the crash on empty input", "--priority", "0",
			"--blocked-by", blocker, "--done-when", "release v1.0.1 is tagged")
		w.Advance(time.Hour)

		if got, want := s5IDs(s5Ready(t, ana).Tasks), []string{blocker, review, docs}; !slices.Equal(got, want) {
			t.Fatalf("while the urgent task waits on it, ready lists %v, want %v (the blocker first)", got, want)
		}

		// The crash turns out to be fixed upstream: the person cancels the hotfix.
		var canceled api.CancelResult
		ana.JSON(&canceled, "cancel", urgent, "--reason", "fixed upstream in parser v1.9.3").OK()
		ready := s5Ready(t, ana)
		if got, want := s5IDs(ready.Tasks), []string{review, docs, blocker}; !slices.Equal(got, want) {
			t.Fatalf("with the urgent task canceled, ready lists %v, want %v (by own priority: nothing urgent waits on the blocker)", got, want)
		}
		if last := ready.Tasks[2]; last.EffectivePriority != 3 || len(last.Unblocks) != 0 {
			t.Errorf("the blocker of a canceled task should have effective priority 3 and unblock nothing: %d, %v", last.EffectivePriority, last.Unblocks)
		}
		lines := s5TaskLines(ana.Run("ready").OK().Stdout)
		if len(lines) != 3 || strings.Fields(lines[2])[1] != "p3" {
			t.Errorf("the blocker's line should show its own priority, p3, and no raise:\n%s", strings.Join(lines, "\n"))
		}

		// The person changes their mind and undoes the cancel (DESIGN section 4, rule 7:
		// "reopen T on a canceled task undoes it"). The blocker heads the queue again.
		var undone api.ReopenResult
		ana.JSON(&undone, "reopen", urgent).OK()
		ready = s5Ready(t, ana)
		if got, want := s5IDs(ready.Tasks), []string{blocker, review, docs}; !slices.Equal(got, want) {
			t.Fatalf("with the cancel undone, ready lists %v, want %v", got, want)
		}
		if head := ready.Tasks[0]; head.EffectivePriority != 0 || !slices.Equal(head.Unblocks, []string{urgent}) {
			t.Errorf("the blocker should again have effective priority 0 and unblock %s: %d, %v", urgent, head.EffectivePriority, head.Unblocks)
		}
		if got := s5Next(t, agent).Brief.Task.ID; got != blocker {
			t.Errorf("claim --next handed out %s, want the blocker %s", got, blocker)
		}
		// Nothing was written on the blocker: the log holds its filing and the claim.
		if got := s5Ops(t, ana, blocker); !slices.Equal(got, []string{"add", "claim"}) {
			t.Errorf("the log of the blocker is %v, want [add claim]", got)
		}
	})
}

// s5File files one task and returns its id.
func s5File(t *testing.T, a *bintest.Actor, title string, flags ...string) string {
	t.Helper()
	var res api.AddResult
	a.JSON(&res, append([]string{"add", title}, flags...)...).OK()
	if res.Created == nil || res.Created.ID == "" {
		t.Fatalf("add %q created no task: %+v", title, res)
	}
	return res.Created.ID
}

// s5Ready returns the ready queue as `ready --json` reports it.
func s5Ready(t *testing.T, a *bintest.Actor) api.ReadyResult {
	t.Helper()
	var res api.ReadyResult
	a.JSON(&res, "ready").OK()
	return res
}

// s5Next runs claim --next for a session that expects to be handed a task.
func s5Next(t *testing.T, a *bintest.Actor) api.ClaimResult {
	t.Helper()
	var res api.ClaimResult
	a.JSON(&res, "claim", "--next").OK()
	if !res.Claimed || res.Brief == nil {
		t.Fatalf("claim --next handed out nothing: %+v", res)
	}
	return res
}

// s5IDs lists the ids of tasks in the order given.
func s5IDs(tasks []api.TaskSummary) []string {
	ids := make([]string, len(tasks))
	for i, task := range tasks {
		ids[i] = task.ID
	}
	return ids
}

// s5TaskLines returns the lines of a listing that are task lines: those that start
// with a task id.
func s5TaskLines(text string) []string {
	var lines []string
	for _, line := range strings.Split(text, "\n") {
		if f := strings.Fields(line); len(f) > 0 && api.LooksLikeID(f[0]) {
			lines = append(lines, line)
		}
	}
	return lines
}

// s5LineIDs returns the id each task line starts with.
func s5LineIDs(lines []string) []string {
	ids := make([]string, len(lines))
	for i, line := range lines {
		ids[i] = strings.Fields(line)[0]
	}
	return ids
}

// s5Ops reads the operations logged on one task, oldest first, from the documented
// events view.
func s5Ops(t *testing.T, a *bintest.Actor, task string) []string {
	t.Helper()
	_, n, err := api.ParseID(task, api.PrefixTask)
	if err != nil {
		t.Fatalf("%q is not a task id: %v", task, err)
	}
	var res api.QueryResult
	a.JSON(&res, "query", fmt.Sprintf("SELECT op FROM events WHERE task = %d ORDER BY id", n)).OK()
	ops := make([]string, len(res.Rows))
	for i, row := range res.Rows {
		ops[i], _ = row[0].(string)
	}
	return ops
}
