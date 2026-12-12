//go:build unix

package core

import (
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
)

// What a statement costs in memory is measured where it can be: in a process of its own,
// by the most that process ever held (its peak resident set size, from the operating
// system). The process is this test binary as TestMain's query helper: it opens a Hub on
// a seeded store, runs the one statement through the query operation and exits.

// peakRSS runs a statement in a child process and returns the peak resident set size of
// that process in bytes, with the line it printed.
func peakRSS(t *testing.T, dir, sql string) (int64, string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Errorf("cannot find the test binary: %v", err)
		return 0, ""
	}
	cmd := exec.Command(exe, "-test.run=^$")
	// The time limit of a statement is two seconds here, not five: the statements that
	// run into it hold no more memory the longer they run, and what they write to
	// temporary files meanwhile is the test machine's disk.
	// The garbage collector runs as it does by default, whatever the environment of the
	// test says: the figure is that of the program as it ships.
	cmd.Env = append(os.Environ(), helperQueryEnv+"="+dir, helperSQLEnv+"="+sql, helperTimeoutEnv+"=2s", "GOGC=100", "GOMEMLIMIT=off")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Errorf("the query process failed: %v\n%s", err, out)
		return 0, ""
	}
	usage, ok := cmd.ProcessState.SysUsage().(*syscall.Rusage)
	if !ok {
		t.Errorf("no resource usage for the query process: %T", cmd.ProcessState.SysUsage())
		return 0, ""
	}
	peak := int64(usage.Maxrss)
	if runtime.GOOS != "darwin" && runtime.GOOS != "ios" {
		peak *= 1024 // kilobytes everywhere but on Darwin, which counts bytes
	}
	return peak, strings.TrimSpace(string(out))
}

const mib = 1 << 20

// The stated bound: a process that runs any of the hostile statements of
// TestQueryHostileStatementsAreBounded through query never holds more than 64 MiB, of
// which some 11 MiB are the process itself with the store open. Before the bounds the
// first statement of the list, SELECT zeroblob(1000000000), took 13 GiB measured the
// same way, and the group_concat over a recursive CTE 780 MiB by the time it was
// stopped.
//
// The largest share is the one result a query may carry (maxQueryBytes, 4 MiB) in the
// forms it passes through on its way out: the rows, their encoding, and what the
// garbage collector has not yet taken back.
const queryMemoryBound = 64 * mib

// queryMemoryGrowth is how much more than an ordinary statement a hostile one may hold
// where the operating system's figure for an ordinary statement is itself over the
// bound.
const queryMemoryGrowth = 32 * mib

func TestQueryMemoryInAChildProcess(t *testing.T) {
	if testing.Short() || raceEnabled {
		t.Skip("starts a process per statement; under the race detector memory is not the program's own")
	}
	w := newWorld(t)
	a := w.agent("s1")
	for i := 0; i < 50; i++ {
		a.file("task number "+itoa(int64(i)), withWhy(strings.Repeat("word ", 200)))
	}
	w.hub.Close()
	w.hub = w.newHub()

	base, line := peakRSS(t, w.dir, `SELECT count(*) FROM tasks`)
	t.Logf("%6.1f MiB  %-52s %s", float64(base)/mib, "an ordinary statement", line)

	// Each statement in a process of its own, a few at a time: several of them run
	// until the time limit stops them.
	peaks, lines := make([]int64, len(hostileStatements)), make([]string, len(hostileStatements))
	var wg sync.WaitGroup
	slots := make(chan struct{}, 4)
	for i, c := range hostileStatements {
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			peaks[i], lines[i] = peakRSS(t, w.dir, c.sql)
		}()
	}
	wg.Wait()
	if t.Failed() {
		return
	}
	// On Linux a child's peak includes what this test process held when it started the
	// child, so an ordinary statement can already read above the bound there. What a
	// statement adds is then held against the ordinary statement's own figure.
	bound := max(int64(queryMemoryBound), base+queryMemoryGrowth)
	worst, worstName := int64(0), ""
	for i, c := range hostileStatements {
		peak, line := peaks[i], lines[i]
		t.Logf("%6.1f MiB  %-52s %s", float64(peak)/mib, c.name, cut(line, 90))
		if peak > worst {
			worst, worstName = peak, c.name
		}
		if peak > bound {
			t.Errorf("%s: the process held %.1f MiB at its peak; the bound is %.1f MiB", c.name, float64(peak)/mib, float64(bound)/mib)
		}
		// Each ends as the in-process test says it does: a usage error or a result.
		if !strings.HasPrefix(line, "usage in ") && !strings.HasPrefix(line, "ok in ") {
			t.Errorf("%s: the process reported %q", c.name, line)
		}
	}
	t.Logf("the worst of them, %q, peaked at %.1f MiB; an ordinary statement at %.1f MiB; the bound is %d MiB",
		worstName, float64(worst)/mib, float64(base)/mib, queryMemoryBound/mib)
}

// What the bounds do not cover, measured so that it is a known number and not a guess.
// A value is at most a mebibyte, but a statement can be written to keep many values
// alive at once: a result row holds one per column, and the row is held again at every
// level of a subquery it passes through and in every term of a compound SELECT. SQLite
// has no limit on the memory of one connection that this driver enforces (see
// store.QueryDB), so what such a statement costs is the number of values it holds times
// the value limit. Here: fifty columns, then the same row behind two subqueries, each
// of which but the outermost keeps the row once more. Deeper nesting costs in
// proportion (sixty levels of a hundred columns, in a statement of 2.5 KB, came to
// 6 GiB when it was tried); the limit on columns keeps one level to a hundred values,
// and nothing in the driver keeps the levels down. The test holds the two figures to
// what the count of values predicts, so that a limit raised by mistake shows up here.
func TestQueryMemoryGrowsWithTheValuesAStatementHolds(t *testing.T) {
	if testing.Short() || raceEnabled {
		t.Skip("starts a process per statement; under the race detector memory is not the program's own")
	}
	w := newWorld(t)
	w.agent("s1").file("task")
	w.hub.Close()
	w.hub = w.newHub()

	// Fifty values of the largest size, each different, so that no two share a buffer.
	parts := make([]string, 50)
	for i := range parts {
		parts[i] = `v||` + itoa(int64(i)) + ` c` + itoa(int64(i))
	}
	row := `SELECT ` + strings.Join(parts, ",") + ` FROM (SELECT hex(zeroblob(524000)) v)`
	for _, c := range []struct {
		name, sql string
		values    int64 // values of a mebibyte held at once
	}{
		{"a row of fifty columns", row, 50},
		{"the same row behind two subqueries", `SELECT * FROM (SELECT * FROM (` + row + ` LIMIT 5) LIMIT 5)`, 100},
	} {
		peak, line := peakRSS(t, w.dir, c.sql)
		t.Logf("%6.1f MiB  %-36s %d bytes of SQL, %d values held: %s", float64(peak)/mib, c.name, len(c.sql), c.values, cut(line, 70))
		if most := (c.values*5/4 + 64) * mib; peak > most {
			t.Errorf("%s: the process held %.1f MiB at its peak; %d values of a mebibyte and the result explain %d MiB", c.name, float64(peak)/mib, c.values, most/mib)
		}
		// The result itself is refused: its first row is larger than a result may be.
		if !strings.HasPrefix(line, "usage in ") {
			t.Errorf("%s: the process reported %q", c.name, line)
		}
	}
}
