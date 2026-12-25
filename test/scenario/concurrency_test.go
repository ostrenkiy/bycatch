package scenario

// The concurrency proof.
//
// SPEC, "Done when" 3: "Twenty processes running `bycatch claim --next` at the same time never
// receive the same task. A test proves it."
//
// DESIGN, section 10, says what the proof covers: "20 processes run `claim --next` at once,
// several rounds: more ready tasks than processes; fewer; claims already expired when the
// processes start (one `expire` event per claim); and no store file yet (first open). No task
// is handed out twice and no process fails."
//
// The first four tests below are those four rounds. Five more hold the same promises (a
// claim is atomic, an expiry is logged once, a store is created once) under the same load
// from the other sides a working day has: twenty subagents that share one session, twenty
// sessions that name the same task, twenty sessions that read their briefing, twenty
// sessions that drain a backlog, and twenty sessions whose first command on a new backlog
// is a write.
//
// How a round is run. It is set up one command after the other. Then twenty goroutines,
// one per process, are parked on a barrier and the barrier is lifted: twenty processes of
// the built binary start at the same instant. (Each run logs how many of them were in
// flight at once.) Afterwards the round is held to the contract from the outside: by how
// each process exited and what it printed, and by what the store says through `query`
// over the tasks and events views.
//
// How often. Every run gets a world of its own, and every round is run in local mode, where
// the twenty processes open the same SQLite file, and through the server, where twenty
// clients meet in one process. A round is run concRepeats times in each mode; under -short
// once.

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/bintest"
)

const (
	// concProcesses is the spec's number: twenty processes at the same time.
	concProcesses = 20

	// concRepeats is how many times a round is run in each mode: four races of twenty
	// processes on one SQLite file and four through the server. A store that loses a
	// race only now and then needs more than one try to show it, and nine rounds run
	// four times in two modes still finish well inside a minute.
	concRepeats = 4

	// concDrainTasks is the backlog a drain works down: two tasks for each session on
	// average, so sessions come back for more while the others claim and close.
	concDrainTasks = 40
)

// DESIGN 10, the first round: "more ready tasks than processes".
//
// Thirty tasks are ready and twenty sessions ask for the next one at the same instant.
// Each is handed a task of its own. Together they take the twenty most urgent and leave
// the other ten ready: SPEC rule 3, "`claim --next` orders by effective priority, then age."
func TestConcurrentClaimMoreTasksThanProcesses(t *testing.T) {
	concRuns(t, func(t *testing.T, w *bintest.World) {
		maria := w.Actor("maria", api.KindPerson, "desk")
		tasks := concFile(t, maria, 30)
		racers := concSessions(w, "racer", concProcesses)
		mark := concMark(t, maria)

		answers := concClaimNext(t, racers)

		concCheckRound(t, maria, mark, tasks, nil, answers)
	})
}

// DESIGN 10, the second round: "fewer".
//
// Seven tasks are ready and twenty sessions ask. Seven are handed a task each. The other
// thirteen have not failed: DESIGN section 5, "`--next` with nothing to hand out:
// `Claimed=false`, no error, `Queue` counts and `Held`, up to three tasks other sessions
// hold, most urgent first."
func TestConcurrentClaimFewerTasksThanProcesses(t *testing.T) {
	concRuns(t, func(t *testing.T, w *bintest.World) {
		maria := w.Actor("maria", api.KindPerson, "desk")
		tasks := concFile(t, maria, 7)
		racers := concSessions(w, "racer", concProcesses)
		mark := concMark(t, maria)

		answers := concClaimNext(t, racers)

		concCheckRound(t, maria, mark, tasks, nil, answers)

		// A process is told there is nothing only when all seven are taken, and nobody
		// gives a task back in this round: what it is shown is seven tasks held by others.
		mostUrgent := concQueue(tasks)[:3]
		for _, a := range answers {
			if !a.Nothing {
				continue
			}
			if got := a.Result.Queue.Active; got != len(tasks) {
				t.Errorf("%s was told there was nothing to claim and that %d tasks were held; all %d were", a.Session, got, len(tasks))
			}
			var held []string
			for _, task := range a.Result.Held {
				held = append(held, task.ID)
				if task.Claim == nil || task.Claim.Yours || task.Claim.Session == a.Session {
					t.Errorf("%s was shown %s as held by another session, with the claim %+v", a.Session, task.ID, task.Claim)
				}
			}
			if !slices.Equal(held, mostUrgent) {
				t.Errorf("%s was shown %v as held by other sessions, want the three most urgent: %v", a.Session, held, mostUrgent)
			}
		}

		// The same answer as a session reads it without --json. DECISIONS: "`claim --next`
		// with nothing to hand out exits 0 and says where the live work is."
		late := concSessions(w, "late", 1)[0]
		if r := late.Run("claim", "--next"); r.Code != api.ExitOK || r.Stderr != "" || !strings.Contains(r.Stdout, mostUrgent[0]+" ") {
			t.Errorf("%s: claim --next with nothing left: exit %d; want exit 0, nothing on stderr, and %s among the tasks held\n%s",
				late.ID, r.Code, mostUrgent[0], concDump(r))
		}
	})
}

// DESIGN 10, the third round: "claims already expired when the processes start (one
// `expire` event per claim)".
//
// Sixteen of twenty-four tasks are held by sessions that died without a word. When their
// claims have run out, twenty sessions ask for the next task at the same instant and
// every one of them finds the expired claims: SPEC rule 2, "Expiry or session end releases
// it and logs it." However many find a claim expired, it is released once and logged once,
// and its task is back in the queue, where at least twelve of the twenty need it.
func TestConcurrentClaimExpiredClaims(t *testing.T) {
	concRuns(t, func(t *testing.T, w *bintest.World) {
		maria := w.Actor("maria", api.KindPerson, "desk")
		tasks := concFile(t, maria, 24)
		var held []concTask
		for i, task := range tasks {
			if i%3 != 0 { // every third task is never claimed and stays ready
				held = append(held, task)
			}
		}
		expired := concAbandon(t, w, held)
		mark := concMark(t, maria)
		// The claims were taken for an hour. Two hours on they are all past their expiry,
		// and no command has run since: nothing has released them yet.
		w.Advance(2 * time.Hour)
		racers := concSessions(w, "racer", concProcesses)

		answers := concClaimNext(t, racers)

		// With the expired claims released all twenty-four tasks are ready, so the twenty
		// are owed the head of that queue.
		concCheckRound(t, maria, mark, tasks, expired, answers)
	})
}

// DESIGN 10, the fourth round: "no store file yet (first open)".
//
// Twenty sessions run the first command a backlog has ever seen, at the same instant.
// DESIGN section 2: "Schema creation and migration run inside one immediate transaction
// keyed on `PRAGMA user_version`, so twenty processes opening a fresh store at once
// converge." There is nothing to claim, which is an answer and not an error, and the store
// they made together is whole.
func TestConcurrentClaimFirstOpen(t *testing.T) {
	concRuns(t, func(t *testing.T, w *bintest.World) {
		maria := w.Actor("maria", api.KindPerson, "desk")
		racers := concSessions(w, "racer", concProcesses)
		concNoStoreYet(t, w)

		answers := concClaimNext(t, racers)

		concCheckRound(t, maria, 0, nil, nil, answers)
		for _, a := range answers {
			if a.Nothing && (*a.Result.Queue != api.QueueCounts{} || len(a.Result.Held) != 0) {
				t.Errorf("%s was shown live work in a backlog nobody has filed anything in: %+v", a.Session, a.Result)
			}
		}
		concStoreExists(t, w)

		// Whole: a task filed in it afterwards is handed to the next session that asks.
		filed := concFile(t, maria, 1)
		next := concReadClaim(t, racers[0], racers[0].Run("claim", "--next", "--json"))
		if next.Task != filed[0].ID {
			t.Errorf("after the first open %s was filed, and %s asked for the next task and got %q", filed[0].ID, next.Session, next.Task)
		}
	})
}

// One session, twenty processes. The spec's sentence is about processes, and the twenty
// that start at one instant are most often the subagents of a single session. DESIGN
// section 5: "`--next` is not repeat-safe on purpose: subagents share their parent's
// session id and each needs its own task, so a second `--next` takes a second task and
// `AlsoHeld` makes that visible."
//
// Twenty processes of one session, in one working directory, ask for the next task at
// the same instant. Each is handed a task of its own; none is answered that the session
// holds one already.
func TestConcurrentClaimOneSession(t *testing.T) {
	concRuns(t, func(t *testing.T, w *bintest.World) {
		maria := w.Actor("maria", api.KindPerson, "desk")
		tasks := concFile(t, maria, 24)
		parent := concSessions(w, "parent", 1)[0]
		subagents := slices.Repeat([]concSession{parent}, concProcesses)
		mark := concMark(t, maria)

		answers := concClaimNext(t, subagents)

		concCheckRound(t, maria, mark, tasks, nil, answers)
	})
}

// Twenty sessions, one task. Every session was shown the same top of the queue, and each
// names it: SPEC rule 2, "`claim` is atomic."
//
// One session gets the task. The other nineteen have not crashed either: each is refused
// with the exit code of a conflict and a next step. DESIGN section 5: "An explicit claim
// of a task that is not ready fails with `conflict` and says why and what to do"; section
// 7: "6 conflict". SPEC, "Done when" 7: "Errors say what to do next."
func TestConcurrentClaimSameTask(t *testing.T) {
	concRuns(t, func(t *testing.T, w *bintest.World) {
		maria := w.Actor("maria", api.KindPerson, "desk")
		tasks := concFile(t, maria, 3)
		top := concQueue(tasks)[0]
		racers := concSessions(w, "racer", concProcesses)
		mark := concMark(t, maria)

		results := concRelease(t, racers, func(int) []string { return []string{"claim", top, "--json"} })

		holder := map[string]string{}
		for i, r := range results {
			racer := racers[i]
			if r.Code == api.ExitOK {
				if a := concReadClaim(t, racer, r); a.Task != top {
					t.Errorf("%s claimed %s and was handed %q", racer.ID, top, a.Task)
				}
				if first, twice := holder[top]; twice {
					t.Errorf("%s was handed out twice: to %s and to %s", top, first, racer.ID)
				}
				holder[top] = racer.ID
				continue
			}
			if e := r.Err(); r.Code != api.ExitConflict || e == nil || e.Code != api.CodeConflict || len(e.Hints) == 0 {
				t.Errorf("%s: claim %s: exit %d; a session that came too late is owed exit %d, a conflict and a next step\n%s",
					racer.ID, top, r.Code, api.ExitConflict, concDump(r))
			}
		}
		if len(holder) == 0 {
			t.Errorf("twenty sessions claimed %s and none of them got it", top)
		}

		// The store agrees: one holder, one claim event, and the other two tasks untouched.
		concCheckTasks(t, maria, tasks, holder)
		concCheckLog(t, concLog(t, maria, mark), []concEvent{{"claim", top, holder[top]}})
	})
}

// Twenty sessions start their day. What a session runs first is its briefing (SPEC,
// plugin: "A session-start hook that injects `bycatch prime` output"), and the claims of the
// sessions that died overnight have expired. A read releases them too, on a path of its
// own. DESIGN section 2: "An operation that only reads … makes a cheap check and opens a
// short write transaction only when there is something to sweep or renew."
//
// Twenty processes make that check at the same instant and all of them find something to
// sweep. Each claim is still released once and logged once, and no briefing shows a task
// as held by a dead session. (An expiry that was logged twice would also count twice
// toward the retry cap of rule 6.)
func TestConcurrentPrimeExpiredClaims(t *testing.T) {
	concRuns(t, func(t *testing.T, w *bintest.World) {
		maria := w.Actor("maria", api.KindPerson, "desk")
		tasks := concFile(t, maria, 6)
		expired := concAbandon(t, w, tasks)
		mark := concMark(t, maria)
		w.Advance(2 * time.Hour) // past the hour the claims were taken for; nothing has run since
		sessions := concSessions(w, "morning", concProcesses)

		results := concRelease(t, sessions, func(int) []string { return []string{"prime", "--json"} })

		for i, r := range results {
			var res api.PrimeResult
			switch {
			case r.Code != api.ExitOK:
				t.Errorf("%s: prime: exit %d, want 0\n%s", sessions[i].ID, r.Code, concDump(r))
			case r.Decode(&res) != nil:
				t.Errorf("%s: prime did not print one result\n%s", sessions[i].ID, concDump(r))
			case res.ReadyTotal != len(tasks) || res.Queue.Ready != len(tasks) || res.Queue.Active != 0:
				t.Errorf("%s was briefed that %d tasks are ready (queue: %+v); the claims on all %d have expired",
					sessions[i].ID, res.ReadyTotal, res.Queue, len(tasks))
			}
		}
		concCheckTasks(t, maria, tasks, nil)
		concCheckLog(t, concLog(t, maria, mark), expired)
	})
}

// The drain. Twenty sessions do what a session does, all at once: claim the next task,
// close it, ask again, until they are told that nothing is left. Forty tasks go through
// claim and done while other sessions claim and close around them.
//
// SPEC rule 2: "`claim` is atomic." Every task is handed to exactly one session, which
// closes it, and it is closed once.
func TestConcurrentDrain(t *testing.T) {
	concRuns(t, func(t *testing.T, w *bintest.World) {
		maria := w.Actor("maria", api.KindPerson, "desk")
		tasks := concFile(t, maria, concDrainTasks)
		workers := concSessions(w, "worker", concProcesses)
		mark := concMark(t, maria)

		turns := make([][]concTurn, len(workers))
		concTogether(len(workers), func(i int) {
			turns[i] = concWorkUntilEmpty(workers[i], len(tasks))
		})

		// No process failed, no task went to two sessions, and every session stopped
		// because it was told that nothing was left.
		closer := map[string]string{} // task → the session that claimed and closed it
		busiest := 0
		for i, worker := range workers {
			busiest = max(busiest, len(turns[i])-1)
			toldNothing := false
			for _, turn := range turns[i] {
				answer := concReadClaim(t, worker, turn.Claim)
				if answer.Task == "" {
					toldNothing = answer.Nothing
					break
				}
				if first, twice := closer[answer.Task]; twice {
					t.Errorf("%s was handed out twice: to %s and to %s", answer.Task, first, worker.ID)
				}
				closer[answer.Task] = worker.ID
				// A draining session closes its task before it asks for the next one, so
				// it is never shown another task as its own.
				if n := len(answer.Result.AlsoHeld); n != 0 {
					t.Errorf("%s was handed %s and shown %d more tasks as its own", worker.ID, answer.Task, n)
				}

				var done api.DoneResult
				switch r := turn.Done; {
				case r.Code != api.ExitOK:
					t.Errorf("%s: done %s: exit %d, want 0\n%s", worker.ID, answer.Task, r.Code, concDump(r))
				case r.Decode(&done) != nil:
					t.Errorf("%s: done %s did not print one result\n%s", worker.ID, answer.Task, concDump(r))
				case done.Task.ID != answer.Task || done.Task.Status != api.StatusDone || done.Already:
					t.Errorf("%s: done %s was answered %+v", worker.ID, answer.Task, done)
				}
			}
			if !toldNothing {
				t.Errorf("%s stopped after %d turns without being told that nothing was left", worker.ID, len(turns[i]))
			}
		}

		// "Every task ends done exactly once by exactly one session." The tasks view: each
		// task is done, closed by the session that was handed it, with that session's outcome.
		rows := concTaskRows(t, maria)
		if len(rows) != len(tasks) {
			t.Errorf("the store has %d tasks, %d were filed", len(rows), len(tasks))
		}
		var want []concEvent
		for _, task := range tasks {
			by, row := closer[task.ID], rows[task.ID]
			if by == "" {
				t.Errorf("%s was handed to nobody; the store says %+v", task.ID, row)
				continue
			}
			if row.Status != api.StatusDone || row.ClosedBy != by || row.Outcome != concOutcome(by) || row.Holder != "" {
				t.Errorf("%s was claimed and closed by %s, but the store says %+v", task.ID, by, row)
			}
			want = append(want, concEvent{"claim", task.ID, by}, concEvent{"done", task.ID, by})
		}
		// The events view: one claim and one done for each task, by that same session,
		// and no release, no expiry, nothing else.
		log := concLog(t, maria, mark)
		concCheckLog(t, log, want)
		// Forty times over, the task handed out was the head of the queue as it stood.
		concCheckOrder(t, log, concQueue(tasks))

		// The queue is empty: a session that comes late finds nothing ready and nothing held.
		late := concSessions(w, "late", 1)[0]
		answer := concReadClaim(t, late, late.Run("claim", "--next", "--json"))
		if !answer.Nothing || *answer.Result.Queue != (api.QueueCounts{}) {
			t.Errorf("after the drain a late session was answered %+v", answer.Result)
		}
		t.Logf("%d sessions closed %d tasks; the busiest closed %d", len(workers), len(closer), busiest)
	})
}

// First open with a write. Twenty sessions have each noticed something else, and the
// first command each runs on a new backlog is `add`, at the same instant: SPEC, "Local
// mode. … Several processes use it at once." Twenty distinct tasks exist afterwards, each
// filed once, by the session that was told so.
func TestConcurrentAddFirstOpen(t *testing.T) {
	concRuns(t, func(t *testing.T, w *bintest.World) {
		maria := w.Actor("maria", api.KindPerson, "desk")
		filers := concSessions(w, "filer", concProcesses)
		concNoStoreYet(t, w)

		// --new: SPEC rule 8, "`add` creates nothing when strong candidates exist, unless
		// `--new`, `--dup-of` or `--related` is given." The reports have nothing to do
		// with each other, but whether a ranker agrees is not what this round is about.
		results := concRelease(t, filers, func(i int) []string {
			return []string{"add", concReports[i], "--done-when", "the round is over", "--new", "--json"}
		})

		filedBy := map[string]string{} // task → the session that was told it created it
		titleOf := map[string]string{}
		for i, r := range results {
			filer, title := filers[i], concReports[i]
			var res api.AddResult
			switch {
			case r.Code != api.ExitOK:
				t.Errorf("%s: add: exit %d, want 0\n%s", filer.ID, r.Code, concDump(r))
				continue
			case r.Decode(&res) != nil || res.Created == nil:
				t.Errorf("%s: add did not answer with the task it created\n%s", filer.ID, concDump(r))
				continue
			}
			id := res.Created.ID
			if first, twice := filedBy[id]; twice {
				t.Errorf("%s and %s were both told that they created %s", first, filer.ID, id)
			}
			filedBy[id], titleOf[id] = filer.ID, title
			if res.Created.Title != title || res.Created.State != api.StateReady {
				t.Errorf("%s filed %q and was answered %+v", filer.ID, title, *res.Created)
			}
		}

		// The store agrees: twenty tasks, each with the title and the session of the
		// process that was told it created it, and one add event for each.
		concStoreExists(t, w)
		rows := concRows(t, maria, `SELECT ref, title, origin_session, state FROM tasks ORDER BY id`)
		if len(rows) != concProcesses {
			t.Errorf("the store has %d tasks after %d processes filed one each", len(rows), concProcesses)
		}
		var want []concEvent
		for _, row := range rows {
			id, title, session, state := concText(row[0]), concText(row[1]), concText(row[2]), concText(row[3])
			if filedBy[id] == "" || session != filedBy[id] || title != titleOf[id] || state != api.StateReady {
				t.Errorf("the store has %s %q, %s, filed by %q; the processes were told of %q, filed by %q",
					id, title, state, session, titleOf[id], filedBy[id])
			}
			want = append(want, concEvent{"add", id, session})
		}
		concCheckLog(t, concLog(t, maria, 0), want)
	})
}

// concReports are what twenty sessions file at the same instant: one report each, about
// twenty different things.
var concReports = [concProcesses]string{
	"Login test flakes on CI", "CSV export drops the header row",
	"Parser dependency is two majors behind", "Footer overlaps the cookie banner",
	"Webhook retries never back off", "Search index misses renamed files",
	"Password reset mail lands in spam", "Image upload ignores EXIF rotation",
	"Rate limiter counts health probes", "Audit log omits the acting user",
	"Onboarding wizard skips step three", "Dark mode leaves charts white",
	"Cache eviction thrashes under load", "Session cookie lacks SameSite",
	"Invoice PDF clips long addresses", "Timezone picker hides Kolkata",
	"Docker build pulls an unpinned base", "Migration script locks the orders table",
	"Tooltip text overflows on Safari", "Billing page double-charges on refresh",
}

// ---------------------------------------------------------------------------------------
// Runs, sessions and the barrier
// ---------------------------------------------------------------------------------------

// concRuns runs a round concRepeats times (once under -short), each time in local mode
// and through the server, each time in a world of its own.
func concRuns(t *testing.T, round func(t *testing.T, w *bintest.World)) {
	t.Helper()
	runs := concRepeats
	if testing.Short() {
		runs = 1
	}
	for n := 1; n <= runs; n++ {
		t.Run(fmt.Sprintf("run %d", n), func(t *testing.T) {
			bintest.EachMode(t, round)
		})
	}
}

// concSession is a session of a round: its id, and the actor whose processes carry it.
type concSession struct {
	ID string
	*bintest.Actor
}

// concSessions makes n agent sessions, each with a working directory of its own, as
// worktrees of one repository would be.
func concSessions(w *bintest.World, prefix string, n int) []concSession {
	sessions := make([]concSession, n)
	for i := range sessions {
		id := fmt.Sprintf("%s-%02d", prefix, i+1)
		sessions[i] = concSession{ID: id, Actor: w.Actor("claude-code", api.KindAgent, id)}
	}
	return sessions
}

// concTogether runs fn(0) … fn(n-1), each on a goroutine of its own, and releases them at
// the same instant: every goroutine is parked at the barrier before it is lifted.
func concTogether(n int, fn func(i int)) {
	var parked, finished sync.WaitGroup
	barrier := make(chan struct{})
	for i := range n {
		parked.Add(1)
		finished.Add(1)
		go func() {
			defer finished.Done()
			parked.Done()
			<-barrier
			fn(i)
		}()
	}
	parked.Wait()
	close(barrier)
	finished.Wait()
}

// concRelease starts one process per session at the same instant, each with the command
// line args(i) gives it, waits for all of them and returns their results in session order.
func concRelease(t *testing.T, sessions []concSession, args func(i int) []string) []bintest.Result {
	t.Helper()
	results := make([]bintest.Result, len(sessions))
	began, ended := make([]time.Time, len(sessions)), make([]time.Time, len(sessions))
	concTogether(len(sessions), func(i int) {
		began[i] = time.Now()
		results[i] = sessions[i].Run(args(i)...)
		ended[i] = time.Now()
	})
	// For the reader of the log only. Nothing is asserted on it: a test must not depend
	// on how fast the machine is.
	t.Logf("%d processes released together; at the peak %d were in flight at once", len(sessions), concPeak(began, ended))
	return results
}

// concPeak returns the largest number of the given intervals that were open at one moment.
func concPeak(began, ended []time.Time) int {
	type edge struct {
		at    time.Time
		delta int
	}
	var edges []edge
	for i := range began {
		edges = append(edges, edge{began[i], +1}, edge{ended[i], -1})
	}
	sort.Slice(edges, func(i, j int) bool {
		if !edges[i].at.Equal(edges[j].at) {
			return edges[i].at.Before(edges[j].at)
		}
		return edges[i].delta < edges[j].delta
	})
	peak, running := 0, 0
	for _, e := range edges {
		running += e.delta
		peak = max(peak, running)
	}
	return peak
}

// ---------------------------------------------------------------------------------------
// Tasks, and the order they are handed out in
// ---------------------------------------------------------------------------------------

// concTask is a task as the test filed it.
type concTask struct {
	ID       string
	Priority int
}

// concFile files n tasks, one command after the other, with priorities cycling through 0
// to 3, and returns them in the order filed. Each has a done-when and nothing in its way,
// so each is ready (rule 1). Setting a round up is never a race itself: the only commands
// that meet in a round are the ones the round is about.
func concFile(t *testing.T, filer *bintest.Actor, n int) []concTask {
	t.Helper()
	tasks := make([]concTask, n)
	for i := range tasks {
		priority := i % 4
		var res api.AddResult
		// A title of one word that no other title has, and --new on top: rule 8 is not
		// what a round is about, so the duplicate check is given nothing to weigh.
		filer.JSON(&res, "add", fmt.Sprintf("task%02d", i+1),
			"--done-when", "the round is over", "--priority", strconv.Itoa(priority), "--new").OK()
		if res.Created == nil || res.Created.State != api.StateReady {
			t.Fatalf("filing task %d of a round did not create a ready task: %+v", i+1, res)
		}
		tasks[i] = concTask{ID: res.Created.ID, Priority: priority}
	}
	return tasks
}

// concQueue returns the ids of filed tasks, all of them ready, in the order `claim --next`
// hands them out. SPEC rule 3: "`claim --next` orders by effective priority, then age."
// These tasks have no parent and block nothing, so their effective priority is their own.
// The test clock stands still while they are filed, so among equals the order is that of
// filing, in which their ids rise: DESIGN, rule 3, "Effective priority, then `created_at`,
// then `id`."
func concQueue(filed []concTask) []string {
	sorted := slices.Clone(filed)
	slices.SortStableFunc(sorted, func(a, b concTask) int { return a.Priority - b.Priority })
	ids := make([]string, len(sorted))
	for i, task := range sorted {
		ids[i] = task.ID
	}
	return ids
}

// concAbandon has each of the given tasks claimed for an hour by a session of its own that
// is never heard from again. It returns the expire events those claims are owed once the
// hour is over: DESIGN, rule 2, "event `expire` attributed to actor `bycatch` with the old
// holder's session".
func concAbandon(t *testing.T, w *bintest.World, tasks []concTask) []concEvent {
	t.Helper()
	dead := concSessions(w, "dead", len(tasks))
	owed := make([]concEvent, len(tasks))
	for i, task := range tasks {
		if a := concReadClaim(t, dead[i], dead[i].Run("claim", task.ID, "--ttl", "1h", "--json")); a.Task != task.ID {
			t.Fatalf("%s could not claim %s to set the round up", dead[i].ID, task.ID)
		}
		owed[i] = concEvent{"expire", task.ID, dead[i].ID}
	}
	return owed
}

// ---------------------------------------------------------------------------------------
// What a process was told
// ---------------------------------------------------------------------------------------

// concAnswer is what one claim told its session.
type concAnswer struct {
	Session string
	Task    string // the task it was handed; "" when it was handed none
	Nothing bool   // it was answered, without an error, that there was nothing to hand out
	Result  api.ClaimResult
}

// concClaimNext releases one `claim --next` per session at the same instant and returns
// what each was told, in session order.
func concClaimNext(t *testing.T, sessions []concSession) []concAnswer {
	t.Helper()
	results := concRelease(t, sessions, func(int) []string { return []string{"claim", "--next", "--json"} })
	answers := make([]concAnswer, len(sessions))
	for i, r := range results {
		answers[i] = concReadClaim(t, sessions[i], r)
	}
	return answers
}

// concReadClaim holds one claim process to what it owes its session whatever the round:
// "no process fails". It exited 0 and printed one result. That result is either a task
// which is now this session's, or the answer that there was nothing to hand out, which is
// right only when nothing was ready.
func concReadClaim(t *testing.T, s concSession, r bintest.Result) concAnswer {
	t.Helper()
	answer := concAnswer{Session: s.ID}
	if r.Code != api.ExitOK {
		t.Errorf("%s: claim: exit %d, want 0\n%s", s.ID, r.Code, concDump(r))
		return answer
	}
	if err := r.Decode(&answer.Result); err != nil {
		t.Errorf("%s: claim: %v\n%s", s.ID, err, concDump(r))
		return answer
	}
	res := answer.Result
	if !res.Claimed {
		if res.Brief != nil || res.Queue == nil || res.Queue.Ready != 0 {
			t.Errorf("%s was handed nothing, which is right only when nothing is ready: %s", s.ID, r.Stdout)
			return answer
		}
		answer.Nothing = true
		return answer
	}
	if res.Brief == nil || res.Brief.Task.ID == "" {
		t.Errorf("%s was told that it claimed a task, but not which: %s", s.ID, r.Stdout)
		return answer
	}
	task := res.Brief.Task
	answer.Task = task.ID
	if task.Status != api.StatusActive || task.Claim == nil || task.Claim.Session != s.ID || !task.Claim.Yours {
		t.Errorf("%s was handed %s, but the brief does not say that it holds it: status %s, claim %+v", s.ID, task.ID, task.Status, task.Claim)
	}
	// Every claim in this file is a first one: nothing is already held, nothing passed over.
	if res.Already || len(res.Skipped) != 0 {
		t.Errorf("%s was handed %s with already=%v and %d tasks skipped; want a fresh claim of the head of the queue",
			s.ID, task.ID, res.Already, len(res.Skipped))
	}
	return answer
}

// concTurn is one pass of a draining session: a claim, and the close of what it handed out.
type concTurn struct {
	Claim bintest.Result
	Done  bintest.Result // not run when the claim handed out nothing
}

// concWorkUntilEmpty is the loop of a draining session: `claim --next`, then `done` on the
// task it was handed, until a claim hands out nothing or a command fails. It runs on a
// goroutine of its own, so it only records; the test reads the turns afterwards. A session
// can be handed every task of the backlog at most, which bounds the loop.
func concWorkUntilEmpty(s concSession, backlog int) []concTurn {
	var turns []concTurn
	for range backlog + 1 {
		turn := concTurn{Claim: s.Run("claim", "--next", "--json")}
		var res api.ClaimResult
		if turn.Claim.Code != api.ExitOK || turn.Claim.Decode(&res) != nil || !res.Claimed || res.Brief == nil {
			return append(turns, turn)
		}
		turn.Done = s.Run("done", res.Brief.Task.ID, "--outcome", concOutcome(s.ID), "--evidence", "the drain round", "--json")
		turns = append(turns, turn)
		if turn.Done.Code != api.ExitOK {
			break
		}
	}
	return turns
}

// concOutcome is the outcome a draining session closes its tasks with. It names the
// session, so the store shows whose close it kept.
func concOutcome(session string) string { return "closed by " + session }

// concDump prints what a process wrote, for a failure message.
func concDump(r bintest.Result) string {
	return fmt.Sprintf("--- stdout\n%s--- stderr\n%s", r.Stdout, r.Stderr)
}

// ---------------------------------------------------------------------------------------
// What the store says
// ---------------------------------------------------------------------------------------

// concRows runs one statement through `query`, the documented read interface, and returns
// every row.
func concRows(t *testing.T, observer *bintest.Actor, sql string) [][]any {
	t.Helper()
	var res api.QueryResult
	observer.JSON(&res, "query", sql, "--limit", "5000").OK()
	if res.Truncated {
		t.Fatalf("more than 5000 rows: %s", sql)
	}
	return res.Rows
}

// concText reads a text cell; NULL reads as "".
func concText(cell any) string {
	s, _ := cell.(string)
	return s
}

// concNumber reads an integer cell; NULL reads as 0.
func concNumber(cell any) int64 {
	n, _ := cell.(float64)
	return int64(n)
}

// concTaskRow is a task as the tasks view shows it.
type concTaskRow struct {
	Status   string
	State    string
	Holder   string // claim_session
	ClosedBy string
	Outcome  string
}

// concTaskRows reads the tasks view, by task id.
func concTaskRows(t *testing.T, observer *bintest.Actor) map[string]concTaskRow {
	t.Helper()
	rows := map[string]concTaskRow{}
	for _, r := range concRows(t, observer, `SELECT ref, status, state, claim_session, closed_by, outcome FROM tasks ORDER BY id`) {
		rows[concText(r[0])] = concTaskRow{
			Status: concText(r[1]), State: concText(r[2]), Holder: concText(r[3]),
			ClosedBy: concText(r[4]), Outcome: concText(r[5]),
		}
	}
	return rows
}

// concCheckTasks compares the tasks view with what the processes were told. Each task that
// was handed out is active and held by the session that got it; every other task is ready
// and held by nobody. A task has one holder in the store, so a task that is not active for
// two sessions is one whose holder is the only session that was told it has the task.
func concCheckTasks(t *testing.T, observer *bintest.Actor, filed []concTask, holder map[string]string) {
	t.Helper()
	rows := concTaskRows(t, observer)
	if len(rows) != len(filed) {
		t.Errorf("the store has %d tasks, %d were filed", len(rows), len(filed))
	}
	for _, task := range filed {
		row, by := rows[task.ID], holder[task.ID]
		switch {
		case by != "" && (row.Status != api.StatusActive || row.Holder != by):
			t.Errorf("%s was handed to %s, but the store says %+v", task.ID, by, row)
		case by == "" && (row.Status != api.StatusOpen || row.State != api.StateReady || row.Holder != ""):
			t.Errorf("%s was handed to nobody, but the store says %+v", task.ID, row)
		}
	}
}

// concEvent is a line of the log as far as a round cares: what happened, to which task,
// and the session the event carries.
type concEvent struct {
	Op      string
	Task    string
	Session string
}

func (e concEvent) String() string { return e.Op + " " + e.Task + " by " + e.Session }

// concMark returns the id of the newest event. What the log holds up to the mark is the
// setup of a round; what comes after it is the round. (DESIGN section 3: "Order is by id.")
func concMark(t *testing.T, observer *bintest.Actor) int64 {
	t.Helper()
	rows := concRows(t, observer, `SELECT COALESCE(MAX(id), 0) FROM events`)
	if len(rows) != 1 || len(rows[0]) != 1 {
		t.Fatalf("the id of the newest event: %v", rows)
	}
	return concNumber(rows[0][0])
}

// concLog reads the events view after the mark, oldest first.
func concLog(t *testing.T, observer *bintest.Actor, mark int64) []concEvent {
	t.Helper()
	var log []concEvent
	for _, r := range concRows(t, observer, fmt.Sprintf(`SELECT op, task, session FROM events WHERE id > %d ORDER BY id`, mark)) {
		log = append(log, concEvent{Op: concText(r[0]), Task: api.TaskID(concNumber(r[1])), Session: concText(r[2])})
	}
	return log
}

// concCheckLog fails unless the log holds exactly the wanted events, each of them once,
// in any order.
func concCheckLog(t *testing.T, log, want []concEvent) {
	t.Helper()
	count := map[concEvent]int{}
	for _, e := range log {
		count[e]++
	}
	for _, e := range want {
		if n := count[e]; n != 1 {
			t.Errorf("the log has %d events %q, want exactly one", n, e)
		}
		delete(count, e)
	}
	var extra []string
	for e, n := range count {
		extra = append(extra, fmt.Sprintf("%d of %q", n, e))
	}
	if sort.Strings(extra); len(extra) > 0 {
		t.Errorf("the log has events that nothing in the round accounts for: %s", strings.Join(extra, ", "))
	}
}

// concCheckOrder fails unless the claims in the log, oldest first, are for exactly the
// given tasks in the given order. A claim is one transaction and events are numbered as
// they are written, so the log shows which process was served first; whichever it was,
// it was owed the head of the queue as it stood (rule 3).
func concCheckOrder(t *testing.T, log []concEvent, want []string) {
	t.Helper()
	var claimed []string
	for _, e := range log {
		if e.Op == "claim" {
			claimed = append(claimed, e.Task)
		}
	}
	if !slices.Equal(claimed, want) {
		t.Errorf("tasks were handed out in the order\n  %v\nwant the head of the queue, most urgent first and then oldest:\n  %v", claimed, want)
	}
}

// concCheckRound holds a finished race of `claim --next` to the contract, from the outside.
// filed are the tasks of the round, all of them claimable when the processes start: ready,
// or held on a claim that has expired. expired are the expire events those claims are owed.
//
//   - No task was handed to two processes.
//   - Together the processes took the head of the queue and nothing else (rule 3).
//   - They were served one after the other: the k-th process of a session to be served
//     was shown the k-1 tasks its session held by then.
//   - The tasks view agrees: each task handed out is active and held by the session that
//     was told so, and every other task is ready and held by nobody.
//   - The events view agrees: the round wrote one claim event for each task handed out,
//     by the session that got it, one expire event for each expired claim, and no more.
func concCheckRound(t *testing.T, observer *bintest.Actor, mark int64, filed []concTask, expired []concEvent, answers []concAnswer) {
	t.Helper()

	// SPEC: "Twenty processes … never receive the same task."
	holder := map[string]string{}  // task → the session that was handed it
	alsoHeld := map[string][]int{} // session → how many other tasks each of its processes was shown as its own
	for _, a := range answers {
		if a.Task == "" {
			continue
		}
		if first, twice := holder[a.Task]; twice {
			t.Errorf("%s was handed out twice: to %s and to %s", a.Task, first, a.Session)
		}
		holder[a.Task] = a.Session
		alsoHeld[a.Session] = append(alsoHeld[a.Session], len(a.Result.AlsoHeld))
	}

	// Nobody went without while a task was ready, and nobody was handed a task from
	// further down the queue than the processes reach.
	queue := concQueue(filed)
	head := queue[:min(len(queue), len(answers))]
	var unserved []string
	for _, id := range head {
		if holder[id] == "" {
			unserved = append(unserved, id)
		}
	}
	if len(unserved) > 0 || len(holder) != len(head) {
		t.Errorf("%d processes met %d tasks to claim and were handed %d distinct ones; want the first %d of the queue, of which %v went to nobody",
			len(answers), len(queue), len(holder), len(head), unserved)
	}

	// DESIGN section 5: "The result carries the brief (as `show`) and `AlsoHeld`, the
	// other tasks this session holds." A session of one process is shown none. Processes
	// that share a session are shown 0, 1, 2, … in the order they were served: two that
	// were shown the same number were served from the same state of the store.
	for session, shown := range alsoHeld {
		sort.Ints(shown)
		for k, n := range shown {
			if n != k {
				t.Errorf("the %d processes of %s were shown %v other tasks as their session's; served one after the other they are shown 0 to %d",
					len(shown), session, shown, len(shown)-1)
				break
			}
		}
	}

	concCheckTasks(t, observer, filed, holder)

	want := slices.Clone(expired)
	for task, session := range holder {
		want = append(want, concEvent{"claim", task, session})
	}
	log := concLog(t, observer, mark)
	concCheckLog(t, log, want)
	concCheckOrder(t, log, head)
}

// ---------------------------------------------------------------------------------------
// First open
// ---------------------------------------------------------------------------------------

// concStores lists the SQLite databases under the world's data directory, wherever in it
// a store is kept and whatever it is called. None means that no store has been created.
func concStores(t *testing.T, w *bintest.World) []string {
	t.Helper()
	const magic = "SQLite format 3\x00" // how every SQLite database file begins
	var stores []string
	err := filepath.WalkDir(w.DataDir, func(path string, d fs.DirEntry, err error) error {
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return nil // no data directory yet, or a file that went away while we looked
		case err != nil:
			return err
		case d.IsDir():
			return nil
		}
		if f, err := os.Open(path); err == nil {
			head := make([]byte, len(magic))
			if _, err := io.ReadFull(f, head); err == nil && string(head) == magic {
				stores = append(stores, path)
			}
			f.Close()
		}
		return nil
	})
	if err != nil {
		t.Fatalf("looking for stores under %s: %v", w.DataDir, err)
	}
	return stores
}

// concNoStoreYet stops a first-open round whose world already has a store: the round
// would prove nothing about a first open.
func concNoStoreYet(t *testing.T, w *bintest.World) {
	t.Helper()
	if stores := concStores(t, w); len(stores) != 0 {
		t.Fatalf("the world has a store before its first command: %v", stores)
	}
}

// concStoreExists checks that the first commands left a store behind. DESIGN section 2:
// the data directory "is created on first use".
func concStoreExists(t *testing.T, w *bintest.World) {
	t.Helper()
	if len(concStores(t, w)) == 0 {
		t.Errorf("%d commands have run and there is no store under %s", concProcesses, w.DataDir)
	}
}
