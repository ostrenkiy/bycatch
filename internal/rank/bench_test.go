package rank

import (
	"context"
	"database/sql"
	"fmt"
	"math/rand"
	"sort"
	"strings"
	"testing"
	"time"
)

// backlog writes task titles that look like a backlog to the full-text index: one word
// of the concept table (an action or a symptom), two to four component names from a
// Zipf-distributed vocabulary of 400, so that the commonest is in every twelfth task,
// and up to three words from a long tail.
type backlog struct {
	rng        *rand.Rand
	concepts   []string
	components *rand.Zipf
}

func newBacklog(seed int64) *backlog {
	g := &backlog{rng: rand.New(rand.NewSource(seed))}
	seen := map[string]bool{}
	for _, w := range strings.FieldsFunc(conceptTable, func(r rune) bool { return r < 'a' || r > 'z' }) {
		if len(w) > 2 && !seen[w] {
			seen[w] = true
			g.concepts = append(g.concepts, w)
		}
	}
	g.components = rand.NewZipf(g.rng, 1.07, 4, 399)
	return g
}

func (g *backlog) title() string {
	ws := []string{g.concepts[g.rng.Intn(len(g.concepts))]}
	for i, n := 0, 2+g.rng.Intn(3); i < n; i++ {
		ws = append(ws, fmt.Sprintf("part%d", g.components.Uint64()))
	}
	for i, n := 0, g.rng.Intn(4); i < n; i++ {
		ws = append(ws, fmt.Sprintf("rare%d", g.rng.Intn(6000)))
	}
	g.rng.Shuffle(len(ws), func(i, j int) { ws[i], ws[j] = ws[j], ws[i] })
	return strings.Join(ws, " ")
}

// syntheticStore holds n such tasks. A third are open, the rest were closed long ago; one
// in five has a why, keywords and a path.
func syntheticStore(tb testing.TB, n int) *sql.DB {
	tb.Helper()
	db := newStore(tb)
	g := newBacklog(1)
	tx, err := db.Begin()
	if err != nil {
		tb.Fatal(err)
	}
	for i := 0; i < n; i++ {
		x := testTask{Title: g.title()}
		if i%5 == 0 {
			x.Why = g.title() + " " + g.title()
			x.Keywords = []string{fmt.Sprintf("rare%d", g.rng.Intn(6000))}
			x.Paths = []string{fmt.Sprintf("internal/part%d/file%d.go", g.rng.Intn(60), g.rng.Intn(40))}
		}
		if i%3 != 0 {
			x.Status, x.ClosedAt = "done", testNow.AddDate(0, -6, 0)
		}
		addTask(tb, tx, x)
	}
	if err := tx.Commit(); err != nil {
		tb.Fatal(err)
	}
	return db
}

// benchDrafts are reports against syntheticStore: sixteen that look like its tasks, each
// with a path and a parent, and four of the commonest words only, which is the worst
// case for the search because nothing in them is rare enough to select by.
func benchDrafts() (typical, common []Draft) {
	g := newBacklog(2)
	for i := 0; i < 16; i++ {
		typical = append(typical, Draft{
			Title:  g.title(),
			Paths:  []string{fmt.Sprintf("internal/part%d/file%d.go", i, i)},
			Parent: int64(1 + i*100),
		})
	}
	for _, title := range []string{
		"upgrade part0 part1 part2 test", "flaky part0 part1 login timeout part3",
		"remove part1 part2 cache config part0", "slow part0 part2 part4 database docs",
	} {
		common = append(common, Draft{Title: title})
	}
	return typical, common
}

// BenchmarkDuplicates times one duplicate check against a store of 10,000 tasks:
//
//	go test ./internal/rank -run '^$' -bench Duplicates -benchtime 500x
func BenchmarkDuplicates(b *testing.B) {
	db := syntheticStore(b, 10000)
	typical, common := benchDrafts()
	ctx, since, r := context.Background(), testNow.AddDate(0, 0, -30), Default()
	for name, drafts := range map[string][]Draft{"typical": typical, "common-words": common} {
		b.Run(name, func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				if _, err := r.Duplicates(ctx, db, drafts[i%len(drafts)], since); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// TestDuplicatesLatency reports the time of one call on the same store, and holds it to
// a budget generous enough for a slow machine.
func TestDuplicatesLatency(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a 10,000-task store")
	}
	db := syntheticStore(t, 10000)
	typical, common := benchDrafts()
	ctx, since, r := context.Background(), testNow.AddDate(0, 0, -30), Default()
	for name, drafts := range map[string][]Draft{"typical reports": typical, "reports of common words only": common} {
		var times []time.Duration
		found := 0
		for round := 0; round < 10; round++ {
			for _, d := range drafts {
				start := time.Now()
				ms, err := r.Duplicates(ctx, db, d, since)
				if err != nil {
					t.Fatal(err)
				}
				times = append(times, time.Since(start))
				found += len(ms)
			}
		}
		sort.Slice(times, func(i, j int) bool { return times[i] < times[j] })
		median, worst := times[len(times)/2], times[len(times)-1]
		t.Logf("%s: median %v, slowest %v, %d candidates a call", name, median, worst, found/len(times))
		if median > 20*time.Millisecond {
			t.Errorf("%s: median %v on a 10,000-task store", name, median)
		}
	}
}
