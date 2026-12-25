package bench

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/bintest"
	"github.com/ostrenkiy/bycatch/internal/project"
	"github.com/ostrenkiy/bycatch/internal/seed"
)

const (
	// latencyLimit is the spec's limit: "under 100 ms at the median".
	latencyLimit = 100 * time.Millisecond
	// latencyTasks is the size of the store the spec names: "a store of 10,000 tasks".
	latencyTasks = 10000
	// latencyRuns is how many times each command is run on each store. The median, the
	// 90th percentile and the maximum in a table are taken over this many processes.
	latencyRuns = 40
	// latencySeed selects the backlog internal/seed writes: the same seed, the same rows.
	latencySeed = 7
)

// TestLatency is the benchmark that SPEC, "Done when" 6, asks for:
//
//	"On a store of 10,000 tasks, `prime`, `ready` and `claim --next` each take under
//	100 ms at the median on an ordinary laptop. A benchmark shows it."
//
// DESIGN, section 10, says which store and what is timed: "a 10,000-task store of which
// half are live, with parents, blockers, questions, notes and events in realistic
// proportion; median wall time of `prime`, `ready` and `claim --next` as processes, each
// under 100 ms. It also prints the numbers for a store where all 10,000 are live."
//
// What is measured. internal/seed writes the store. A sample is one process of the built
// binary, timed by the harness from its start to its exit: what a person at a shell, an
// agent's tool call or a harness hook waits for. Every command runs latencyRuns times on
// every store, as the plain command a session types (text output, no --json). The runs
// are taken in rounds, one of each command per round, so that a busy stretch on the
// machine falls on all commands alike and not on one. Each table gives the median, the
// 90th percentile and the maximum, and the medians of the first and of the second half
// of the rounds, which would differ if the store drifted or the machine's load changed.
//
// What fails the test: a median of 100 ms or more for `prime` (asked by a new session
// and by a session that holds claims), `ready` or `claim --next`. That holds on the
// store with half of the tasks live in local mode, which is the design's contract, and
// equally on the store with every task live and through a server, because the spec's
// sentence names neither a share of live tasks nor a mode. Everything else is printed
// and held to nothing: starting the process alone (`version`), the session-start hook,
// `show`, `add`, `done`, and the first command on a store that does not exist yet.
//
// `claim --next` changes the store every time it runs. latencySeeded says how its runs
// are kept comparable.
//
// The numbers are those of the machine at that moment, and one measurement decides:
// nothing is measured again when a median is over the limit. So that a slow product can
// be told from a busy machine, each table prints the machine, its load average, how long
// seeding took and what starting the process alone took. `make bench` runs this test by
// itself; run beside the tests of other packages, it measures their load too.
func TestLatency(t *testing.T) {
	if testing.Short() {
		t.Skip("seeds four stores of 10,000 tasks and runs more than two thousand processes: not under -short")
	}
	if distinct := len(latencyWork) * len(latencyPlaces); latencyRuns > distinct {
		t.Fatalf("latencyRuns is %d, and there are %d distinct follow-ups to file: a title filed twice is stopped as a duplicate", latencyRuns, distinct)
	}

	// The machine, next to the numbers: every table carries this line.
	machine := latencyMachine()
	// The binary under test. This is also its first run, which is not timed: a system may
	// charge the first start of a new executable once (macOS checks it).
	var bin api.VersionResult
	bintest.NewWorld(t, bintest.Local).Actor("probe", api.KindAgent, "probe").JSON(&bin, "version").OK()
	built := "built by this run with that toolchain, CGO off"
	if path := os.Getenv(bintest.EnvBinary); path != "" {
		built = "prebuilt, named by " + bintest.EnvBinary
	}
	t.Logf("machine: %s\nbinary:  %s %s, schema %d (%s)\nload average as the run began: %s",
		machine, bin.Name, bin.Version, bin.Schema, built, latencyLoad())

	stores := []latencyStore{
		{name: "half live", what: "half of them live", liveShare: 0.5},
		{name: "all live", what: "every one of them live", liveShare: 1},
	}
	modes := []bintest.Mode{bintest.Local, bintest.Served}

	tables := map[string]*latencyTable{}
	var columns []string
	for _, store := range stores {
		t.Run(store.name, func(t *testing.T) {
			for _, mode := range modes {
				column := store.name + ", " + mode.String()
				columns = append(columns, column)
				t.Run(mode.String(), func(t *testing.T) {
					tables[column] = latencySeeded(t, store, mode, machine)
				})
			}
		})
	}
	t.Run("fresh store", func(t *testing.T) { latencyFresh(t, machine) })

	// The verdict at a glance: the medians the limit is held against, one column a store,
	// and under them, for comparison, what starting the process alone took.
	var b strings.Builder
	fmt.Fprintf(&b, "medians in ms of %d runs each, on %s tasks; each is held to: under %s\n%-40s",
		latencyRuns, latencyThousands(latencyTasks), latencyLimit, "")
	for _, c := range columns {
		fmt.Fprintf(&b, " %19s", c)
	}
	medians := func(row string) {
		fmt.Fprintf(&b, "\n%-40s", row)
		for _, c := range columns {
			cell := "not measured"
			if tb := tables[c]; tb != nil && tb.find(row) != nil {
				median, _, _ := latencyStats(tb.find(row).samples)
				cell = latencyMs(median)
			}
			fmt.Fprintf(&b, " %19s", cell)
		}
	}
	for _, row := range latencyHeldRows {
		medians(row)
	}
	b.WriteString("\nheld to nothing:")
	medians(latencyVersion)
	fmt.Fprintf(&b, "\nmachine: %s\nload average as the run ended: %s", machine, latencyLoad())
	t.Log(b.String())
}

// latencyStore is one of the two backlogs the benchmark seeds.
type latencyStore struct {
	name      string  // in the subtest's name
	what      string  // in the table's heading: how many of the tasks are live
	liveShare float64 // seed.Options.LiveShare
}

// The rows of a table. The first four are the commands the spec's limit names.
const (
	latencyPrimeNew    = "prime (a new session)"
	latencyPrimeHolder = "prime (a session that holds claims)"
	latencyReady       = "ready"
	latencyClaimNext   = "claim --next (a new session each run)"

	latencyVersion    = "version (starting the process alone)"
	latencyHookNew    = "hook session-start (a new session)"
	latencyHookHolder = "hook session-start (a session that holds claims)"
	latencyShow       = "show (the holder, its task)"
	latencyAdd        = "add (a follow-up, filed by the holder)"
	latencyDone       = "done (the holder closes its task)"
)

// latencyHookChars is the size the session-start hook's text stays under (DESIGN,
// section 9: "under 2,000 characters by default").
const latencyHookChars = 2000

// latencyHeldRows are the rows whose median fails the test at latencyLimit or more.
var latencyHeldRows = []string{latencyPrimeNew, latencyPrimeHolder, latencyReady, latencyClaimNext}

// The follow-ups the benchmark's sessions file with `add`: engineering work in the words
// a backlog like the seeded one is written in, so that the duplicate check has rows to
// rank, and each of them different work from every other and from every seeded task, so
// that none is stopped as a likely duplicate. A title is one entry of latencyWork with
// one of latencyPlaces.
var latencyWork = []string{
	"Add a contract test for",
	"Write the on-call runbook for",
	"Record p95 latency of",
	"Remove dead code around",
	"Add structured logging to",
	"Draw the sequence diagram of",
	"Set an error budget for",
	"Review the access rules of",
}

var latencyPlaces = []struct{ name, label, path string }{
	{"the login service", "auth", "internal/auth/login.go"},
	{"the CSV export worker", "export", "internal/export/csv.go"},
	{"the billing gateway", "billing", "internal/billing/gateway.go"},
	{"the search indexer", "search", "internal/search/index.go"},
	{"the upload proxy", "infra", "internal/infra/proxy.go"},
}

// latencySeeded seeds one store of 10,000 tasks, checks through the binary that it is
// the store DESIGN section 10 describes, measures the commands on it and returns the
// table. It fails the test when a held median is at the limit or over it.
//
// One round is the life of one new session, as scenario 1 of the spec has it ("Session B
// runs `bycatch prime`, then `bycatch claim --next`"): the session starts (its harness runs the
// session-start hook), asks for `prime` and `ready`, takes the top task with
// `claim --next`, reads its brief again with `show`, files a follow-up with `add` and
// closes its task with `done`. Then a session that the seed left holding claims gets
// its briefing, from the hook and from `prime`.
//
// That is also how the runs of `claim --next` are kept comparable. Every run is the
// first claim of a session that has never been seen, so no run pays for what the session
// already holds or has given up, and every run takes the head of the queue, the most
// urgent and oldest ready task, which the test checks against `ready`. The session
// closes that task before the round ends, so no run finds claims left over by the runs
// before it: the store holds the seeded claims and nothing else each time. What does
// change from run to run is the task (one brief is longer than another) and, by one
// closed and one filed task in ten thousand, the store. The table's two half-medians
// show whether that mattered. Restoring the store file between runs would have made
// the runs identical, but it cannot be done under a running server, and it would time
// a store no session ever meets.
//
// The harness clock moves one second before every measured command, as time passes
// between the commands of a real session; a holder's `show` and its hook then renew its
// claims, which is a write, as it is outside a test. Nothing expires in those few
// minutes, and the test checks that: a command that swept expired claims would not be
// the command timed.
func latencySeeded(t *testing.T, store latencyStore, mode bintest.Mode, machine string) *latencyTable {
	w := bintest.NewWorld(t, mode)
	start := w.Now()

	// seed.Fill writes the store where the binary, or the server, looks for it: both are
	// given the world's data directory and project. Now is the harness clock's time, as
	// the seed's doc asks: read with a later clock, the claims it writes would all have
	// run out, and the first command would spend its time releasing them.
	began := time.Now()
	if err := seed.Fill(context.Background(), w.DataDir, w.Project, seed.Options{
		Tasks: latencyTasks, LiveShare: store.liveShare, Seed: latencySeed, Now: start,
	}); err != nil {
		t.Fatalf("seeding the store: %v", err)
	}
	seeding := time.Since(began)

	// What the binary sees in that store, in the typed results of --json. These first
	// commands are not timed; they also warm the file cache, as any store in use is warm.
	probe := w.Actor("probe", api.KindAgent, "probe")
	var shape api.ReadyResult
	probe.JSON(&shape, "ready").OK()
	q := shape.Queue
	live := q.Ready + q.Active + q.Blocked + q.Waiting + q.Stuck + q.Goals + q.NoCriteria
	had := latencyCount(t, probe, start)
	switch {
	case had.tasks != latencyTasks:
		t.Fatalf("the binary sees %d tasks where seed.Fill wrote %d: the two do not agree on where the store of a project is",
			had.tasks, latencyTasks)
	case store.liveShare == 1 && live != latencyTasks:
		t.Fatalf("%d of the %d tasks are live; the store was to have every task live", live, latencyTasks)
	case store.liveShare == 0.5 && (live < latencyTasks*45/100 || live > latencyTasks*56/100):
		t.Fatalf("%d of the %d tasks are live; the store was to have half of them live", live, latencyTasks)
	case q.Ready < 1000 || q.Active == 0 || q.Blocked == 0 || q.Waiting == 0 || q.Stuck == 0 || q.Goals == 0 || q.NoCriteria == 0:
		t.Fatalf("the seeded store lacks a state a real backlog has, or a queue worth the name: %+v", q)
	case had.children < latencyTasks/10 || had.blockers < latencyTasks/20 || had.questions < latencyTasks/100 ||
		had.notes < latencyTasks || had.events < 3*latencyTasks:
		t.Fatalf("the seeded store does not have parents, blockers, questions, notes and events in realistic proportion: %+v", had)
	case had.expired != 0:
		t.Fatalf("%d claims expired when the store was first read: the seeded claims were to run past the harness clock", had.expired)
	}

	// A session the seed left holding claims: the one that holds the most. Its briefing
	// lists every task the tasks view says it holds.
	var busiest api.QueryResult
	probe.JSON(&busiest, "query", `SELECT claim_session, claim_actor, count(*) FROM tasks WHERE status = 'active'
		GROUP BY claim_session, claim_actor ORDER BY count(*) DESC, claim_session LIMIT 1`).OK()
	if len(busiest.Rows) != 1 || len(busiest.Rows[0]) != 3 {
		t.Fatalf("looking for a session that holds claims: %+v", busiest)
	}
	holderSession, holderActor := fmt.Sprint(busiest.Rows[0][0]), fmt.Sprint(busiest.Rows[0][1])
	holds := latencyInt(t, busiest.Rows[0][2])
	holder := w.Actor(holderActor, api.KindAgent, holderSession)
	var theirs api.PrimeResult
	holder.JSON(&theirs, "prime").OK()
	if len(theirs.Claims) != holds || holds < 3 {
		t.Fatalf("session %s holds %d tasks by the tasks view and %d by its own prime; the benchmark wants one that holds several",
			holderSession, holds, len(theirs.Claims))
	}
	// (A header line abbreviates a session id as long as a harness's; its beginning is there.)
	holderShort := holderSession[:min(8, len(holderSession))]

	tb := &latencyTable{}
	var (
		versionRow    = tb.row(latencyVersion)
		primeRow      = tb.row(latencyPrimeNew)
		holderRow     = tb.row(latencyPrimeHolder)
		readyRow      = tb.row(latencyReady)
		claimRow      = tb.row(latencyClaimNext)
		hookRow       = tb.row(latencyHookNew)
		holderHookRow = tb.row(latencyHookHolder)
		showRow       = tb.row(latencyShow)
		addRow        = tb.row(latencyAdd)
		doneRow       = tb.row(latencyDone)
	)
	tick := func() { w.Advance(time.Second) }

	claimed := map[string]bool{}
	for i := 0; i < latencyRuns; i++ {
		// A session nobody has seen, as Claude Code runs its commands: the binary works
		// out who is calling from the harness's own variables.
		session := fmt.Sprintf("bench-%02d", i)
		s := w.ClaudeCode(session)

		tick()
		versionRow.add(s.Run("version").OK())

		// The session starts: its harness runs the hook, which prints what prime prints.
		tick()
		r := hookRow.add(s.RunStdin(latencyHookInput(t, session, s.Dir, "startup"), "hook", "session-start", "--harness", project.ActorClaudeCode).OK())
		latencyHookSays(t, r, w.Project, session)

		// "prime | session briefing: your claims, the top of the queue, open questions,
		// grooming count" (SPEC, Commands). Its header line names the project and the session.
		tick()
		r = primeRow.add(s.Run("prime").OK())
		latencySays(t, r, "prime", w.Project, session)

		// "ready, groom, digest | named views with stable output": `ready 14, showing 3`.
		tick()
		r = readyRow.add(s.Run("ready").OK())
		latencySays(t, r, "ready", "ready ", ", showing ")

		// "claim | take a task atomically; --next takes the top ready one". Which one that
		// is, the typed queue says first (not timed).
		var queue api.ReadyResult
		s.JSON(&queue, "ready", "--limit", "1").OK()
		if len(queue.Tasks) != 1 {
			t.Fatalf("round %d: ready --limit 1 lists %d tasks of %d ready", i, len(queue.Tasks), queue.Total)
		}
		tick()
		r = claimRow.add(s.Run("claim", "--next").OK())
		// Which task it took, from the typed briefing of the session (not timed), and
		// the same in the text of the timed run: `claimed T-41, yours until 22:10 UTC (8h)`.
		var mine api.PrimeResult
		s.JSON(&mine, "prime").OK()
		if len(mine.Claims) != 1 {
			t.Fatalf("round %d: after claim --next the session holds %d tasks, want the one it was handed\n%s", i, len(mine.Claims), r.Stdout)
		}
		task := mine.Claims[0].Task.ID
		latencySays(t, r, "claim --next", "claimed "+task, "yours until ")
		// Every run is to be the same piece of work: handing a session with no history
		// the head of the queue. "`claim --next` orders by effective priority, then age"
		// (SPEC, rule 3), and that is the order `ready` lists.
		if head := queue.Tasks[0].ID; task != head {
			t.Errorf("round %d: claim --next handed out %s, and the head of the ready queue was %s", i, task, head)
		}
		if claimed[task] {
			t.Fatalf("round %d: claim --next handed out %s, which an earlier round had claimed and closed", i, task)
		}
		claimed[task] = true

		// "show | the full brief for one task, within a token budget". The task line:
		// `T-41  p1  "Fix flaky login test"   active, yours`.
		tick()
		r = showRow.add(s.Run("show", task).OK())
		latencySays(t, r, "show", task+" ", "active, yours")

		// "add | file a task; stops and shows likely duplicates before creating": a
		// follow-up found while working, out of scope for the task at hand, written as a
		// brief. `+ T-92 created, ready`.
		tick()
		place := latencyPlaces[i/len(latencyWork)%len(latencyPlaces)]
		r = addRow.add(s.Run("add", latencyWork[i%len(latencyWork)]+" "+place.name,
			"--why", "Found while working on "+task+"; it is out of scope there.",
			"--done-when", "it is merged, and a test or a page in the docs shows it",
			"--label", place.label, "--path", place.path))
		if r.Code == api.ExitCandidates {
			t.Fatalf("round %d: add was stopped as a likely duplicate, and what is timed here is an add that files its task. Either the follow-ups of latencyWork are no longer new work to the seeded store, or the duplicate check stops work that is not the same:\n%s", i, r.Stderr)
		}
		latencySays(t, r.OK(), "add", "+ T-", " created, ready")

		// "done | close with a one-line outcome and evidence".
		tick()
		doneRow.add(s.Run("done", task, "--outcome", "Works as its done-when says", "--evidence", "go test ./... passes").OK())

		// And the briefing again, for a session that has claims to be told about: its
		// hook, as after a compaction of its context, which also renews the claims, and
		// its prime.
		tick()
		r = holderHookRow.add(holder.RunStdin(latencyHookInput(t, holderSession, holder.Dir, "compact"), "hook", "session-start", "--harness", holderActor).OK())
		latencyHookSays(t, r, w.Project, holderShort)
		tick()
		r = holderRow.add(holder.Run("prime").OK())
		latencySays(t, r, "prime", w.Project, holderShort)
	}

	// What the rounds left behind, typed again: each round claimed a task of its own,
	// filed one and closed the one it claimed; nothing is still held by a benchmark
	// session, the seeded claims are all still held, and no claim expired on the way.
	var after api.ReadyResult
	probe.JSON(&after, "ready").OK()
	has := latencyCount(t, probe, start)
	switch {
	case len(claimed) != latencyRuns || has.closed != latencyRuns || has.filed != latencyRuns || has.held != 0:
		t.Errorf("after %d rounds: %d distinct tasks claimed, %d closed, %d filed, %d still held; want %d, %d, %d and 0",
			latencyRuns, len(claimed), has.closed, has.filed, has.held, latencyRuns, latencyRuns, latencyRuns)
	case has.tasks != had.tasks+latencyRuns:
		t.Errorf("the store holds %d tasks after %d rounds that filed one each; it held %d before", has.tasks, latencyRuns, had.tasks)
	case has.expired != 0 || after.Queue.Active != q.Active:
		t.Errorf("%d claims expired while the benchmark ran, and %d tasks are active where %d were: some command paid for a sweep, and the numbers are not those of the store as seeded",
			has.expired, after.Queue.Active, q.Active)
	}

	where := "local mode: every process opens the store itself"
	if mode == bintest.Served {
		where = "served mode: every process is a client of one server process, which holds the store open"
	}
	load := latencyLoad()
	n := latencyThousands
	t.Logf("%s tasks, %s; %s\n"+
		"store:   %s live: %s ready, %s active, %s blocked, %s waiting, %s stuck, %s goals, %s without done-when\n"+
		"         %s tasks with a parent, %s blocker links, %s questions, %s notes, %s lessons, %s events; seeded in %s\n"+
		"         the session that holds claims holds %d tasks and has given up %d that nobody has taken since\n"+
		"machine: %s; load average after these runs: %s\n%s",
		n(latencyTasks), store.what, where,
		n(live), n(q.Ready), n(q.Active), n(q.Blocked), n(q.Waiting), n(q.Stuck), n(q.Goals), n(q.NoCriteria),
		n(had.children), n(had.blockers), n(had.questions), n(had.notes), n(had.lessons), n(had.events),
		seeding.Round(10*time.Millisecond), holds, len(theirs.Released), machine, load, tb)

	// SPEC, "Done when" 6: "`prime`, `ready` and `claim --next` each take under 100 ms at
	// the median".
	floor, _, _ := latencyStats(versionRow.samples)
	for _, name := range latencyHeldRows {
		median, p90, worst := latencyStats(tb.find(name).samples)
		if median >= latencyLimit {
			t.Errorf("%s took %s ms at the median of %d runs (90th percentile %s, maximum %s) on %s tasks, %s, in %s mode: the spec wants it under %s. "+
				"On this machine, then: starting the process alone took %s ms at the median, and the load average was %s.",
				name, latencyMs(median), latencyRuns, latencyMs(p90), latencyMs(worst), latencyThousands(latencyTasks), store.what, mode,
				latencyLimit, latencyMs(floor), load)
		}
	}
	return tb
}

// latencyFresh measures the first command on a store that does not exist yet: it has to
// create the data directory, the store file and the schema before it can answer. The
// command is `prime`, which is what the session-start hook of the first session in a new
// repository runs. The same command run again, on the store that now exists and is
// empty, is the comparison: the difference is what creating the store costs. Nothing
// here is held to a limit.
func latencyFresh(t *testing.T, machine string) {
	tb := &latencyTable{}
	var (
		versionRow  = tb.row(latencyVersion)
		firstLocal  = tb.row("local: prime, the first command (it creates the store)")
		againLocal  = tb.row("local: prime again (the store is there, and empty)")
		firstServed = tb.row("served: prime, the first command (the server creates the store)")
		againServed = tb.row("served: prime again (the store is there, and empty)")
	)
	// The backlog the first command made is an empty one, by the typed result of ready.
	empty := func(a *bintest.Actor) {
		t.Helper()
		var res api.ReadyResult
		a.JSON(&res, "ready").OK()
		if res.Total != 0 || len(res.Tasks) != 0 || res.Queue != (api.QueueCounts{}) {
			t.Fatalf("a store that was just created is not empty: %+v", res)
		}
	}

	// Local mode: a world of its own for every sample, so that no store exists.
	for i := 0; i < latencyRuns; i++ {
		w := bintest.NewWorld(t, bintest.Local)
		s := w.ClaudeCode(fmt.Sprintf("bench-%02d", i))
		versionRow.add(s.Run("version").OK())
		// The harness has made the directory of the store, for its record of the
		// actor's repository; the store itself is the first command's to create.
		if _, err := os.Stat(w.StorePath()); !os.IsNotExist(err) {
			t.Fatalf("the store of a new world is there before any command used it (%v)", err)
		}
		r := firstLocal.add(s.Run("prime").OK())
		latencySays(t, r, "prime", w.Project, "bench-")
		againLocal.add(s.Run("prime").OK())
		if _, err := os.Stat(w.StorePath()); err != nil {
			t.Fatalf("the first command did not create the store: %v", err)
		}
		empty(s)
	}

	// Served mode: one server, and for every sample a project it has never heard of. The
	// server's own first request is made before, and not timed.
	w := bintest.NewWorld(t, bintest.Served)
	w.ClaudeCode("bench-warm-up").Run("prime").OK()
	for i := 0; i < latencyRuns; i++ {
		s := w.ClaudeCode(fmt.Sprintf("bench-%02d", i))
		fresh := fmt.Sprintf("fresh-%02d", i)
		s.Env(project.EnvProject, fresh)
		before, err := os.ReadDir(w.DataDir)
		if err != nil {
			t.Fatalf("the server's data directory: %v", err)
		}
		r := firstServed.add(s.Run("prime").OK())
		latencySays(t, r, "prime", fresh, "bench-")
		againServed.add(s.Run("prime").OK())
		if now, err := os.ReadDir(w.DataDir); err != nil || len(now) <= len(before) {
			t.Fatalf("the first command for project %s left nothing new in the server's data directory (%v)", fresh, err)
		}
		empty(s)
	}

	t.Logf("the first command on a store that does not exist yet, and the same command again\nmachine: %s; load average after these runs: %s\n%s",
		machine, latencyLoad(), tb)
}

// ---------------------------------------------------------------------------------------
// The table
// ---------------------------------------------------------------------------------------

// latencyRow is one command and how long each of its runs took.
type latencyRow struct {
	name    string
	samples []time.Duration
}

// add records the wall time of one process, start to exit, as the harness measured it,
// and hands the result on to the checks.
func (r *latencyRow) add(res bintest.Result) bintest.Result {
	r.samples = append(r.samples, res.Elapsed)
	return res
}

// latencyTable is the rows of one store, in the order they are printed.
type latencyTable struct {
	rows []*latencyRow
}

func (tb *latencyTable) row(name string) *latencyRow {
	r := &latencyRow{name: name}
	tb.rows = append(tb.rows, r)
	return r
}

func (tb *latencyTable) find(name string) *latencyRow {
	for _, r := range tb.rows {
		if r.name == name {
			return r
		}
	}
	return nil
}

// String renders the table: for each command the number of runs, the median, the 90th
// percentile and the maximum of the process wall time in ms, the medians of the first
// and of the second half of the runs, and whether the number is held to the limit.
func (tb *latencyTable) String() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%-64s %4s %8s %8s %8s   %-15s %s", "wall time of the whole process, start to exit, in ms", "runs", "median", "p90", "max", "1st / 2nd half", "held to")
	for _, r := range tb.rows {
		median, p90, worst := latencyStats(r.samples)
		half := len(r.samples) / 2
		first, _, _ := latencyStats(r.samples[:half])
		second, _, _ := latencyStats(r.samples[half:])
		held := "nothing: printed only"
		for _, name := range latencyHeldRows {
			if name != r.name {
				continue
			}
			held = fmt.Sprintf("median under %s: yes", latencyLimit)
			if median >= latencyLimit {
				held = fmt.Sprintf("median under %s: NO", latencyLimit)
			}
		}
		fmt.Fprintf(&b, "\n%-64s %4d %8s %8s %8s   %-15s %s", r.name, len(r.samples), latencyMs(median), latencyMs(p90), latencyMs(worst),
			latencyMs(first)+" / "+latencyMs(second), held)
	}
	return b.String()
}

// latencyStats returns the median, the 90th percentile and the maximum of the samples.
// The median of an even number of samples is the mean of the middle two; the 90th
// percentile is the nearest rank, the smallest sample that nine runs in ten do not exceed.
func latencyStats(samples []time.Duration) (median, p90, worst time.Duration) {
	n := len(samples)
	if n == 0 {
		return 0, 0, 0
	}
	s := append([]time.Duration(nil), samples...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	median = s[n/2]
	if n%2 == 0 {
		median = (s[n/2-1] + s[n/2]) / 2
	}
	return median, s[(9*n+9)/10-1], s[n-1]
}

// latencyMs prints a duration in milliseconds, to a tenth.
func latencyMs(d time.Duration) string {
	return fmt.Sprintf("%.1f", float64(d.Microseconds())/1000)
}

// latencyThousands prints a count with its thousands apart: 10,000.
func latencyThousands(n int) string {
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// ---------------------------------------------------------------------------------------
// What the binary says about the store, and about a run
// ---------------------------------------------------------------------------------------

// latencyCounts is what a store holds, counted over the documented views.
type latencyCounts struct {
	tasks, children, blockers, questions, notes, lessons, events int

	expired int // claims the sweep released at or after the time the harness clock started at
	filed   int // tasks filed by the benchmark's sessions
	closed  int // tasks done by them
	held    int // tasks they still hold
}

// latencyCount asks the binary, with one `query --json`, what the store holds.
func latencyCount(t *testing.T, a *bintest.Actor, start time.Time) latencyCounts {
	t.Helper()
	var res api.QueryResult
	a.JSON(&res, "query", `SELECT
		(SELECT count(*) FROM task_state),
		(SELECT count(*) FROM links WHERE kind = 'child-of'),
		(SELECT count(*) FROM links WHERE kind = 'blocks'),
		(SELECT count(*) FROM questions),
		(SELECT count(*) FROM notes),
		(SELECT count(*) FROM lessons),
		(SELECT count(*) FROM events),
		(SELECT count(*) FROM events WHERE op = 'expire' AND at >= '`+start.UTC().Format(time.RFC3339)+`'),
		(SELECT count(*) FROM tasks WHERE origin_session LIKE 'bench-%'),
		(SELECT count(*) FROM tasks WHERE status = 'done' AND closed_by LIKE 'bench-%'),
		(SELECT count(*) FROM tasks WHERE claim_session LIKE 'bench-%')`).OK()
	if len(res.Rows) != 1 || len(res.Rows[0]) != 11 {
		t.Fatalf("counting what the store holds: %d rows, want one row of 11 counts: %+v", len(res.Rows), res.Rows)
	}
	n := make([]int, len(res.Rows[0]))
	for i, cell := range res.Rows[0] {
		n[i] = latencyInt(t, cell)
	}
	return latencyCounts{tasks: n[0], children: n[1], blockers: n[2], questions: n[3], notes: n[4], lessons: n[5], events: n[6],
		expired: n[7], filed: n[8], closed: n[9], held: n[10]}
}

// latencyInt reads a count from a cell of a query result: JSON numbers arrive as float64.
func latencyInt(t *testing.T, cell any) int {
	t.Helper()
	f, ok := cell.(float64)
	if !ok || f != float64(int(f)) {
		t.Fatalf("a count came back from query as %v (%T)", cell, cell)
	}
	return int(f)
}

// latencySays fails the test unless the first line a timed command printed has every
// fragment. A run that did something other than the work being timed must not count as
// a sample. The fragments are those of the transcripts in DESIGN section 7 and of the
// header line that section 9 gives the prime text.
func latencySays(t *testing.T, r bintest.Result, command string, fragments ...string) {
	t.Helper()
	first, _, _ := strings.Cut(r.Stdout, "\n")
	for _, f := range fragments {
		if !strings.Contains(first, f) {
			t.Fatalf("%s: the first line of its output lacks %q:\n--- stdout\n%s--- stderr\n%s", command, f, r.Stdout, r.Stderr)
		}
	}
}

// latencyHookInput is the JSON a harness hands its session-start hook on stdin.
func latencyHookInput(t *testing.T, session, cwd, source string) string {
	t.Helper()
	b, err := json.Marshal(map[string]string{"hook_event_name": "SessionStart", "session_id": session, "cwd": cwd, "source": source})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// latencyHookSays checks what a timed session-start hook printed: the block prime
// prints, whose header line names the project and the session, and within the size
// DESIGN section 9 gives the hook: "under 2,000 characters by default". A hook that
// could not read the backlog exits 0 as well and prints one line that says so; that run
// would not have done the work being timed.
func latencyHookSays(t *testing.T, r bintest.Result, backlog, session string) {
	t.Helper()
	latencySays(t, r, "hook session-start", backlog, session)
	if n := utf8.RuneCountInString(r.Stdout); n >= latencyHookChars {
		t.Errorf("hook session-start printed %d characters for session %s; DESIGN section 9 keeps it under %d:\n%s", n, session, latencyHookChars, r.Stdout)
	}
}

// ---------------------------------------------------------------------------------------
// The machine
// ---------------------------------------------------------------------------------------

// latencyMachine names the machine the numbers were taken on: operating system and its
// release, architecture, CPU count and model, and the Go version that built the test
// and, unless a prebuilt binary was named, the binary under test.
func latencyMachine() string {
	release, model := "", ""
	switch runtime.GOOS {
	case "darwin":
		if v := latencySysctl("kern.osproductversion"); v != "" {
			release = "macOS " + v
		}
		model = latencySysctl("machdep.cpu.brand_string")
	case "linux":
		if data, err := os.ReadFile("/proc/sys/kernel/osrelease"); err == nil {
			release = "kernel " + strings.TrimSpace(string(data))
		}
		if data, err := os.ReadFile("/proc/cpuinfo"); err == nil {
			for _, line := range strings.Split(string(data), "\n") {
				if key, value, ok := strings.Cut(line, ":"); ok && strings.TrimSpace(key) == "model name" {
					model = strings.TrimSpace(value)
					break
				}
			}
		}
	}
	s := runtime.GOOS + "/" + runtime.GOARCH
	if release != "" {
		s += " (" + release + ")"
	}
	s += fmt.Sprintf(", %d CPUs", runtime.NumCPU())
	if model != "" {
		s += " (" + model + ")"
	}
	return s + ", " + runtime.Version()
}

// latencyLoad is the system's load average over the last 1, 5 and 15 minutes, to tell a
// run on a quiet machine from one that shared it with other work. It is printed and
// nothing depends on it.
func latencyLoad() string {
	load := ""
	switch runtime.GOOS {
	case "linux":
		if data, err := os.ReadFile("/proc/loadavg"); err == nil {
			if f := strings.Fields(string(data)); len(f) >= 3 {
				load = strings.Join(f[:3], " ")
			}
		}
	case "darwin", "freebsd", "netbsd", "openbsd", "dragonfly":
		load = strings.TrimSpace(strings.Trim(latencySysctl("vm.loadavg"), "{}"))
	}
	if load == "" {
		return "not known on this system"
	}
	return load + " (1, 5 and 15 minutes)"
}

// latencySysctl reads one value from the system, or returns "" when it cannot.
func latencySysctl(name string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, bin := range []string{"sysctl", "/usr/sbin/sysctl", "/sbin/sysctl"} {
		if out, err := exec.CommandContext(ctx, bin, "-n", name).Output(); err == nil {
			return strings.TrimSpace(string(out))
		}
	}
	return ""
}
