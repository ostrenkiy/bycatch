package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/clock"
	"github.com/ostrenkiy/bycatch/internal/store"
)

// SPEC, done when 3: "Twenty processes running claim --next at the same time never
// receive the same task." Here each claimer has a Hub of its own on the same file,
// which is a separate connection with its own locks, as a separate process has; the
// last test does it with real processes.

const claimers = 20

// race lets every claimer run claim --next at the same moment, each through its own
// Hub, `each` times, and returns what each one was handed.
func race(t *testing.T, w *world, each int) (handed [][]string) {
	t.Helper()
	hubs := make([]*Hub, claimers)
	for i := range hubs {
		hubs[i] = w.newHub()
		// Open the stores before the start signal, so that the race is on the claim.
		if _, err := hubs[i].open(context.Background(), testProject); err != nil {
			t.Fatal(err)
		}
	}
	defer func() {
		for _, h := range hubs {
			h.Close()
		}
	}()
	handed = make([][]string, claimers)
	errs := make([]error, claimers)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range claimers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			meta := api.Meta{Actor: "claude-code", Kind: api.KindAgent, Session: "racer-" + strconv.Itoa(i)}
			<-start
			for n := 0; n < each; n++ {
				res, err := hubs[i].Dispatch(context.Background(), testProject, api.OpClaim, meta, json.RawMessage(`{"next":true}`))
				if err != nil {
					errs[i] = err
					return
				}
				var out api.ClaimResult
				if err := json.Unmarshal(res, &out); err != nil {
					errs[i] = err
					return
				}
				if !out.Claimed {
					return
				}
				if c := out.Brief.Task.Claim; c == nil || c.Session != meta.Session {
					errs[i] = fmt.Errorf("%s was handed %s with claim %+v", meta.Session, out.Brief.Task.ID, c)
					return
				}
				handed[i] = append(handed[i], out.Brief.Task.ID)
			}
		}()
	}
	close(start)
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("claimer %d: %v", i, err)
		}
	}
	return handed
}

// checkHandOut checks that no task went to two claimers and that the store agrees with
// what the claimers were told. It returns the distinct tasks handed out.
func checkHandOut(t *testing.T, w *world, handed [][]string) []string {
	t.Helper()
	owner := map[string]int{}
	for i, list := range handed {
		for _, id := range list {
			if prev, dup := owner[id]; dup {
				t.Errorf("%s was handed out twice: to claimer %d and to claimer %d", id, prev, i)
			}
			owner[id] = i
		}
	}
	var all []string
	for id, i := range owner {
		all = append(all, id)
		if got := w.one(`SELECT COALESCE(claim_session, '') FROM task WHERE id = ?`, num(id)); got != "racer-"+strconv.Itoa(i) {
			t.Errorf("%s was handed to racer-%d but the store says it is held by %q", id, i, got)
		}
		// One claim event per hand-out, by the session that got it.
		if got := w.rows(`SELECT session FROM event WHERE task_id = ? AND op = 'claim' AND session LIKE 'racer-%'`, num(id)); len(got) != 1 || got[0] != "racer-"+strconv.Itoa(i) {
			t.Errorf("%s has claim events by %v, want exactly one by racer-%d", id, got, i)
		}
	}
	if active := w.count(`SELECT count(*) FROM task WHERE status = 'active' AND claim_session LIKE 'racer-%'`); active != len(all) {
		t.Errorf("%d tasks are held by racers in the store, %d were handed out", active, len(all))
	}
	sort.Slice(all, func(i, j int) bool { return num(all[i]) < num(all[j]) })
	return all
}

func TestConcurrentClaimNext(t *testing.T) {
	rounds := 2
	if testing.Short() || raceEnabled {
		rounds = 1
	}
	for round := 1; round <= rounds; round++ {
		t.Run(fmt.Sprintf("round %d", round), func(t *testing.T) {
			t.Run("more ready tasks than claimers", func(t *testing.T) {
				w := newWorld(t)
				filer := w.person("maria")
				for i := 0; i < 30; i++ {
					filer.file("task "+strconv.Itoa(i), withPriority(i%4))
				}
				head := w.rows(`SELECT ref FROM ready LIMIT ?`, claimers)
				sort.Slice(head, func(i, j int) bool { return num(head[i]) < num(head[j]) })
				got := checkHandOut(t, w, race(t, w, 1))
				// Whatever the interleaving, each claim took the head of the queue as it
				// was at that moment, so together they took the first twenty.
				if !equal(got, head) {
					t.Errorf("handed out %v, want the head of the queue %v", got, head)
				}
			})
			t.Run("fewer ready tasks than claimers", func(t *testing.T) {
				w := newWorld(t)
				filer := w.person("maria")
				for i := 0; i < 8; i++ {
					filer.file("task " + strconv.Itoa(i))
				}
				filer.file("not ready", withoutCriteria())
				handed := race(t, w, 1)
				if got := checkHandOut(t, w, handed); len(got) != 8 {
					t.Errorf("%d tasks handed out, want all 8 ready ones", len(got))
				}
				empty := 0
				for _, list := range handed {
					if len(list) == 0 {
						empty++
					}
				}
				if empty != claimers-8 {
					t.Errorf("%d claimers went without a task, want %d", empty, claimers-8)
				}
			})
			t.Run("claims already expired when they start", func(t *testing.T) {
				w := newWorld(t)
				filer := w.person("maria")
				var expired []string
				for i := 0; i < 24; i++ {
					id := filer.file("task " + strconv.Itoa(i))
					if i%2 == 0 {
						old := w.agent("old-" + strconv.Itoa(i))
						ok[api.ClaimResult](old, api.OpClaim, api.ClaimArgs{Task: id, TTLSeconds: int64(600 + i)})
						expired = append(expired, id)
					}
				}
				w.advance(time.Hour) // every old claim is past its expiry; nothing has swept yet
				if n := w.count(`SELECT count(*) FROM event WHERE op = 'expire'`); n != 0 {
					t.Fatalf("%d expire events before the race", n)
				}
				got := checkHandOut(t, w, race(t, w, 1))
				if len(got) != claimers {
					t.Errorf("%d tasks handed out, want %d", len(got), claimers)
				}
				// Exactly one expire event per expired claim, however many processes saw it.
				for _, id := range expired {
					if n := w.eventCount(id, "expire"); n != 1 {
						t.Errorf("%s has %d expire events, want exactly 1", id, n)
					}
				}
				if n := w.count(`SELECT count(*) FROM event WHERE op = 'expire'`); n != len(expired) {
					t.Errorf("%d expire events in all, want %d", n, len(expired))
				}
				if n := w.count(`SELECT count(*) FROM task WHERE claim_session LIKE 'old-%'`); n != 0 {
					t.Errorf("%d expired claims survived the sweep", n)
				}
			})
			t.Run("claimers that keep claiming until the queue is empty", func(t *testing.T) {
				w := newWorld(t)
				filer := w.person("maria")
				// A backlog with structure: goals, blockers and boosted tasks, so that
				// the walk has both of its sources to merge under contention.
				var all []string
				for g := 0; g < 5; g++ {
					goal := filer.file("goal "+strconv.Itoa(g), withPriority(g%2))
					for c := 0; c < 6; c++ {
						all = append(all, filer.file(fmt.Sprintf("child %d of goal %d", c, g), withParent(goal), withPriority(2+c%2)))
					}
				}
				for i := 0; i < 20; i++ {
					all = append(all, filer.file("plain "+strconv.Itoa(i), withPriority(i%4)))
				}
				got := checkHandOut(t, w, race(t, w, 100))
				if !equal(got, all) {
					t.Errorf("handed out %d tasks, want every leaf (%d): %v", len(got), len(all), got)
				}
				// The goals are not ready while their children are held.
				if n := w.count(`SELECT count(*) FROM ready`); n != 0 {
					t.Errorf("%d tasks still ready after every claimer went empty-handed", n)
				}
				checkInvariants(t, w)
			})
			t.Run("no store file yet", func(t *testing.T) {
				w := newWorld(t)
				handed := raceColdStart(t, w)
				for i, list := range handed {
					if len(list) != 0 {
						t.Errorf("claimer %d was handed %v from an empty store", i, list)
					}
				}
				if n := w.count(`SELECT count(*) FROM task`); n != 0 {
					t.Errorf("%d tasks in a store nobody filed anything in", n)
				}
			})
		})
	}
}

// raceColdStart is race without opening the stores first: twenty Hubs meet a data
// directory that holds no file yet, and the first thing each does is claim --next.
func raceColdStart(t *testing.T, w *world) [][]string {
	t.Helper()
	handed := make([][]string, claimers)
	errs := make([]error, claimers)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range claimers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			h := NewHub(Options{DataDir: w.dir, Clock: w.clock, Ranker: w.ranker})
			defer h.Close()
			meta := api.Meta{Actor: "claude-code", Kind: api.KindAgent, Session: "racer-" + strconv.Itoa(i)}
			<-start
			res, err := h.Dispatch(context.Background(), testProject, api.OpClaim, meta, json.RawMessage(`{"next":true}`))
			if err != nil {
				errs[i] = err
				return
			}
			var out api.ClaimResult
			json.Unmarshal(res, &out)
			if out.Claimed {
				handed[i] = append(handed[i], out.Brief.Task.ID)
			}
		}()
	}
	close(start)
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("claimer %d: %v", i, err)
		}
	}
	return handed
}

// Two sessions file the same report at the same moment (scenario 2's premise). The
// duplicate check runs inside the write transaction, so the second one sees the first.
func TestConcurrentAddSeesTheOtherReport(t *testing.T) {
	for round := 0; round < 5; round++ {
		w := newWorld(t)
		w.ranker.strong(loginReport, "T-1") // whichever is filed first is a strong match for the second
		hubs := []*Hub{w.newHub(), w.newHub()}
		created := make([]bool, 2)
		errs := make([]*api.Error, 2)
		start := make(chan struct{})
		var wg sync.WaitGroup
		for i := range hubs {
			hubs[i].open(context.Background(), testProject)
			wg.Add(1)
			go func() {
				defer wg.Done()
				a := w.agent("s" + strconv.Itoa(i)).on(hubs[i])
				<-start
				res, err := call[api.AddResult](a, api.OpAdd, api.AddArgs{Title: loginReport})
				created[i], errs[i] = res.Created != nil, err
			}()
		}
		close(start)
		wg.Wait()
		for _, h := range hubs {
			h.Close()
		}
		if created[0] == created[1] {
			t.Fatalf("round %d: created %v; want exactly one of the two reports to become a task", round, created)
		}
		loser := 0
		if created[0] {
			loser = 1
		}
		if errs[loser] == nil || errs[loser].Code != api.CodeCandidates || errs[loser].Candidates[0].ID != "T-1" {
			t.Errorf("round %d: the second report got %v, want the first listed as a candidate", round, errs[loser])
		}
		if n := w.count(`SELECT count(*) FROM task`); n != 1 {
			t.Errorf("round %d: %d tasks", round, n)
		}
	}
}

// ---------------------------------------------------------------------------------------
// The same race with real processes
// ---------------------------------------------------------------------------------------

const (
	helperDirEnv     = "CORE_TEST_HELPER_DIR"
	helperSessionEnv = "CORE_TEST_HELPER_SESSION"
	helperClockEnv   = "CORE_TEST_HELPER_CLOCK"
	helperLockEnv    = "CORE_TEST_HELPER_LOCK"  // a data directory: hold the write lock of its store
	helperQueryEnv   = "CORE_TEST_HELPER_QUERY" // a data directory: run helperSQLEnv through query
	helperSQLEnv     = "CORE_TEST_HELPER_SQL"
	helperTimeoutEnv = "CORE_TEST_HELPER_TIMEOUT" // with helperQueryEnv: the time limit of a statement
)

// TestMain doubles as the helper process of the tests that need a second process. With
// helperDirEnv set it behaves like one short-lived command, `claim --next`, against the
// given data directory, and prints the id it was handed
// (TestConcurrentClaimNextAcrossProcesses). With helperLockEnv set it holds the write
// lock of a store until its standard input closes (deadline_test.go). With
// helperQueryEnv set it runs one statement through the query operation and prints how
// that ended (query_bounds_test.go measures what it cost).
func TestMain(m *testing.M) {
	switch {
	case os.Getenv(helperDirEnv) != "":
		os.Exit(claimHelper(os.Getenv(helperDirEnv), os.Getenv(helperSessionEnv), os.Getenv(helperClockEnv)))
	case os.Getenv(helperLockEnv) != "":
		os.Exit(lockHelper(os.Getenv(helperLockEnv)))
	case os.Getenv(helperQueryEnv) != "":
		os.Exit(queryHelper(os.Getenv(helperQueryEnv), os.Getenv(helperSQLEnv)))
	}
	os.Exit(m.Run())
}

// lockHelper opens the store of the test project as another process would, takes the
// write lock, says so on standard output and keeps the lock until standard input
// closes. It writes nothing.
func lockHelper(dir string) int {
	ctx := context.Background()
	st, err := store.Open(ctx, store.Path(dir, testProject))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer st.Close()
	if err := st.Write(ctx, func(store.Tx) error {
		fmt.Println("locked")
		io.Copy(io.Discard, os.Stdin)
		return nil
	}); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

// queryHelper runs one statement through the query operation, as `query` run from the
// command line would, and prints one line saying how it ended.
func queryHelper(dir, sql string) int {
	if limit := os.Getenv(helperTimeoutEnv); limit != "" {
		d, err := time.ParseDuration(limit)
		if err != nil {
			fmt.Println(err)
			return 1
		}
		queryTimeout = d
	}
	h := NewHub(Options{DataDir: dir, Clock: clock.Fixed(testEpoch), Ranker: &fakeRanker{}})
	defer h.Close()
	args, _ := json.Marshal(api.QueryArgs{SQL: sql, Limit: 1 << 30})
	start := time.Now()
	raw, err := h.Dispatch(context.Background(), testProject, api.OpQuery, agentMeta, args)
	took := time.Since(start).Round(time.Millisecond)
	var ae *api.Error
	switch {
	case errors.As(err, &ae):
		fmt.Printf("%s in %v: %s\n", ae.Code, took, ae.Message)
	case err != nil:
		fmt.Printf("failed in %v: %v\n", took, err)
		return 1
	default:
		var res api.QueryResult
		if err := json.Unmarshal(raw, &res); err != nil {
			fmt.Println(err)
			return 1
		}
		fmt.Printf("ok in %v: %d rows, %d bytes, truncated %v\n", took, len(res.Rows), len(raw), res.Truncated)
	}
	return 0
}

func claimHelper(dir, session, clockFile string) int {
	h := NewHub(Options{DataDir: dir, Clock: clock.File(clockFile), Ranker: &fakeRanker{}})
	meta := api.Meta{Actor: "codex", Kind: api.KindAgent, Session: session}
	res, err := h.Dispatch(context.Background(), testProject, api.OpClaim, meta, json.RawMessage(`{"next":true}`))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	var out api.ClaimResult
	if err := json.Unmarshal(res, &out); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if out.Claimed {
		fmt.Println(out.Brief.Task.ID)
	}
	if err := h.Close(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func TestConcurrentClaimNextAcrossProcesses(t *testing.T) {
	if testing.Short() {
		t.Skip("starts 20 processes per round")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Skip("cannot find the test binary:", err)
	}
	cases := []struct {
		name    string
		ready   int
		expired int
		want    int // tasks handed out
	}{
		{"more ready tasks than processes", 30, 0, claimers},
		{"fewer ready tasks than processes", 7, 0, 7},
		{"claims already expired when the processes start", 10, 15, claimers},
		{"no store file yet", 0, 0, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			clockFile := filepath.Join(t.TempDir(), "clock")
			var expired []string
			if c.ready+c.expired > 0 {
				filer := w.person("maria")
				for i := 0; i < c.ready; i++ {
					filer.file("ready " + strconv.Itoa(i))
				}
				for i := 0; i < c.expired; i++ {
					id := filer.file("held " + strconv.Itoa(i))
					ok[api.ClaimResult](w.agent("old-"+strconv.Itoa(i)), api.OpClaim, api.ClaimArgs{Task: id, TTLSeconds: 60})
					expired = append(expired, id)
				}
				w.advance(time.Hour)
				// The processes are the only users of the file, as on a real machine.
				w.hub.Close()
				w.hub = w.newHub()
			}
			if err := os.WriteFile(clockFile, []byte(strconv.FormatInt(w.now().Unix(), 10)), 0o600); err != nil {
				t.Fatal(err)
			}

			out := make([]string, claimers)
			errs := make([]error, claimers)
			var wg sync.WaitGroup
			for i := range claimers {
				wg.Add(1)
				go func() {
					defer wg.Done()
					cmd := exec.Command(exe, "-test.run=^$")
					cmd.Env = append(os.Environ(), helperDirEnv+"="+w.dir, helperSessionEnv+"=proc-"+strconv.Itoa(i), helperClockEnv+"="+clockFile)
					var stderr strings.Builder
					cmd.Stderr = &stderr
					b, err := cmd.Output()
					if err != nil {
						err = fmt.Errorf("%w: %s", err, stderr.String())
					}
					out[i], errs[i] = strings.TrimSpace(string(b)), err
				}()
			}
			wg.Wait()

			seen := map[string]int{}
			for i, err := range errs {
				if err != nil {
					t.Errorf("process %d failed: %v", i, err)
					continue
				}
				if out[i] == "" {
					continue
				}
				if prev, dup := seen[out[i]]; dup {
					t.Errorf("%s was handed to process %d and to process %d", out[i], prev, i)
				}
				seen[out[i]] = i
			}
			if len(seen) != c.want {
				t.Errorf("%d tasks handed out, want %d", len(seen), c.want)
			}
			for id, i := range seen {
				if got := w.one(`SELECT claim_session FROM task WHERE id = ?`, num(id)); got != "proc-"+strconv.Itoa(i) {
					t.Errorf("%s: the store says %q holds it, process %d was told it does", id, got, i)
				}
			}
			for _, id := range expired {
				if n := w.eventCount(id, "expire"); n != 1 {
					t.Errorf("%s has %d expire events, want exactly 1", id, n)
				}
			}
		})
	}
}
