package rank

import (
	"context"
	"database/sql"
	"fmt"
	"math/rand"
	"strings"
	"testing"
	"time"
)

// syntheticStore fills a store with n tasks whose titles draw on a Zipf-distributed
// vocabulary: the words of the concept table first (so that synonym groups are busy),
// then a long tail of invented ones. A third of the tasks are open, the rest were closed
// long ago; one in five has a why, tags and a path.
func syntheticStore(tb testing.TB, n int) *sql.DB {
	tb.Helper()
	db := newStore(tb)
	var vocab []string
	seen := map[string]bool{}
	for _, w := range strings.FieldsFunc(conceptTable, func(r rune) bool { return r < 'a' || r > 'z' }) {
		if len(w) > 2 && !seen[w] {
			seen[w] = true
			vocab = append(vocab, w)
		}
	}
	rng := rand.New(rand.NewSource(1))
	rng.Shuffle(len(vocab), func(i, j int) { vocab[i], vocab[j] = vocab[j], vocab[i] })
	for i := 0; len(vocab) < 4000; i++ {
		vocab = append(vocab, fmt.Sprintf("%c%c%c%d", 'a'+rng.Intn(26), 'a'+rng.Intn(26), 'a'+rng.Intn(26), i))
	}
	zipf := rand.NewZipf(rng, 1.1, 8, uint64(len(vocab)-1))
	words := func(k int) string {
		ws := make([]string, k)
		for i := range ws {
			ws[i] = vocab[zipf.Uint64()]
		}
		return strings.Join(ws, " ")
	}
	tx, err := db.Begin()
	if err != nil {
		tb.Fatal(err)
	}
	for i := 0; i < n; i++ {
		x := testTask{Title: words(4 + rng.Intn(6))}
		if i%5 == 0 {
			x.Why = words(10 + rng.Intn(15))
			x.Keywords = []string{words(1), words(2)}
			x.Paths = []string{fmt.Sprintf("internal/%s/%s.go", words(1), words(1))}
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

// BenchmarkDuplicates times one duplicate check against a store of 10,000 tasks:
//
//	go test ./internal/rank -run '^$' -bench Duplicates -benchtime 200x
func BenchmarkDuplicates(b *testing.B) {
	db := syntheticStore(b, 10000)
	drafts := []Draft{
		{Title: "Login test fails randomly"},
		{Title: "CSV export times out for accounts with more than 50k rows", Why: "The load balancer cuts the request."},
		{Title: "Upgrade postgres image in docker-compose.yml", Paths: []string{"internal/cache/queue.go"}, Parent: 42},
		{Title: "Add retry with exponential backoff to outbound webhook delivery", Keywords: []string{"webhooks", "retries"}},
	}
	ctx, since, r := context.Background(), testNow.AddDate(0, 0, -30), Default()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := r.Duplicates(ctx, db, drafts[i%len(drafts)], since); err != nil {
			b.Fatal(err)
		}
	}
}

// TestDuplicatesLatency reports the median time of one call on the same store.
func TestDuplicatesLatency(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a 10,000-task store")
	}
	db := syntheticStore(t, 10000)
	ctx, since, r := context.Background(), testNow.AddDate(0, 0, -30), Default()
	d := Draft{Title: "CSV export times out for accounts with more than 50k rows"}
	var times []time.Duration
	for i := 0; i < 101; i++ {
		start := time.Now()
		ms, err := r.Duplicates(ctx, db, d, since)
		if err != nil {
			t.Fatal(err)
		}
		times = append(times, time.Since(start))
		if i == 0 {
			t.Logf("%d candidates returned", len(ms))
		}
	}
	for i := range times {
		for j := i + 1; j < len(times); j++ {
			if times[j] < times[i] {
				times[i], times[j] = times[j], times[i]
			}
		}
	}
	t.Logf("median %v, p95 %v", times[50], times[95])
}
