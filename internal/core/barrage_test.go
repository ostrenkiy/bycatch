package core

import (
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
)

// groom, digest, prime, session_start, query and export under the same barrage as the
// other operations (torture_test.go): whatever the arguments, the answer is a result or
// an error of a class a caller can act on, never an internal error or a panic, and the
// store is whole afterwards. The backlog keeps changing underneath them.
func TestLaterOperationsSurviveAnyArguments(t *testing.T) {
	calls := 1500
	if testing.Short() || raceEnabled {
		calls = 400
	}
	s := newSimulation(t, 77)
	w := s.w
	r := rand.New(rand.NewPCG(5, 8))

	nums := []int{0, 0, 0, 1, 2, 3, 20, 99, -1, -99, 1 << 30}
	windows := []int64{0, 0, 60, 3600, 86400, 30 * 86400, -1, -1 << 40, 1 << 40, 1 << 62}
	sources := []string{"", "startup", "resume", "resume", "clear", "compact", "fork", "RESUME", "two\nlines", strings.Repeat("x", 5000), "\x00"}
	statements := []string{
		``, ` `, `;`, `SELECT 1`, `select * from tasks`, `SELECT * FROM ready`, `SELECT ref, text FROM open_questions`,
		`SELECT * FROM events ORDER BY id DESC`, `SELECT * FROM lessons`, `SELECT * FROM links`, `SELECT * FROM task_urgency`,
		`VALUES (1), (NULL), (x'00'), (1e400), ('text')`,
		`WITH RECURSIVE n(x) AS (SELECT 1 UNION ALL SELECT x + 1 FROM n WHERE x < 300) SELECT x, x * 1.5, 'n' || x FROM n`,
		`SELECT * FROM task_search WHERE task_search MATCH 'task OR number'`,
		`SELECT * FROM task_search WHERE task_search MATCH '"'`,
		`SELECT abs(-9223372036854775808)`, `SELECT 1 / 0, 1 % 0`, `SELECT json_extract('not json', '$.a')`,
		`SELECT * FROM nosuch`, `SELECT FROM`, `SELECT 'never closed`, `SELECT "a" /* never closed`,
		`PRAGMA journal_mode = DELETE`, `ATTACH DATABASE ':memory:' AS m`, `VACUUM INTO 'copy.db'`, `DROP TABLE task`,
		`SELECT 1; DELETE FROM task`, `SELECT 1;;`, `WITH x AS (SELECT 1) DELETE FROM task`, `WITH x AS (SELECT 1) UPDATE task SET title = 'changed'`,
		`SELECT load_extension('x')`, `SELECT * FROM pragma_optimize`, "\x00", "SELECT '\x00', '\x1b[31m', char(10)",
		strings.Repeat("SELECT 1 UNION ALL ", 300) + "SELECT 1",
		`SELECT ` + strings.Repeat("(", 300) + `1` + strings.Repeat(")", 300),
	}
	pick := func(list []int) int { return list[r.IntN(len(list))] }

	for i := 0; i < calls; i++ {
		a := s.actors[r.IntN(len(s.actors))]
		switch r.IntN(10) {
		case 0, 1, 2, 3:
			s.step()
		case 4:
			try[api.GroomResult](a, api.OpGroom, api.GroomArgs{Limit: pick(nums)})
		case 5:
			try[api.DigestResult](a, api.OpDigest, api.DigestArgs{SinceSeconds: windows[r.IntN(len(windows))], Limit: pick(nums)})
		case 6:
			try[api.PrimeResult](a, api.OpPrime, api.PrimeArgs{Limit: pick(nums), MaxTokens: pick(nums) * 50})
		case 7:
			try[api.PrimeResult](a, api.OpSessionStart, api.SessionStartArgs{Source: sources[r.IntN(len(sources))], Limit: pick(nums), MaxTokens: pick(nums) * 50})
		case 8:
			try[api.QueryResult](a, api.OpQuery, api.QueryArgs{SQL: statements[r.IntN(len(statements))], Limit: pick(nums)})
		case 9:
			try[api.ExportResult](a, api.OpExport, api.ExportArgs{})
		}
		if t.Failed() {
			t.Fatalf("stopped after call %d", i)
		}
	}

	// The reads changed nothing they should not have: no statement got through to the
	// tables, and what the operations report still agrees with the views.
	if n := w.count(`SELECT count(*) FROM task WHERE title = 'changed'`); n != 0 {
		t.Errorf("%d tasks were changed through query", n)
	}
	if n := w.count(`SELECT count(*) FROM task`); n < 10 {
		t.Errorf("%d tasks are left", n)
	}
	t.Logf("events by op: %v", w.rows(`SELECT op || ' ' || count(*) FROM event GROUP BY op ORDER BY op`))
	if n := w.count(`SELECT count(*) FROM event WHERE op = 'claim' AND json_extract(data, '$.resumed')`); n == 0 && calls > 1000 {
		t.Errorf("no session ever resumed a claim; the barrage does not reach that path")
	}
	checkAgainstViews(t, w, "after the barrage")
	checkInvariants(t, w)
	checkGroomAgainstTables(t, w, "after the barrage")
	if got := w.one(`PRAGMA integrity_check`); got != "ok" {
		t.Errorf("integrity check: %s", got)
	}
	if got := w.rows(`PRAGMA foreign_key_check`); len(got) != 0 {
		t.Errorf("foreign key violations: %v", got)
	}
	if got := dataDir(t, w.dir); !equal(got, storeFiles(w.dir, testProject)) {
		t.Errorf("the data directory holds %v", got)
	}
}
