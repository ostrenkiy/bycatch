package rank_test

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"unicode"

	"github.com/ostrenkiy/tq/internal/rank"
	"github.com/ostrenkiy/tq/internal/rank/eval"
)

// decisions says for each pair of a fixture whether its report was stopped: a paraphrase
// by its own stored task, an unrelated report by any task.
type decisions map[string]bool

// tally counts the paraphrases stopped and the unrelated reports stopped.
func (d decisions) tally(f *eval.Fixture) (hits, wrong int) {
	for _, p := range f.Paraphrases {
		if d[p.ID] {
			hits++
		}
	}
	for _, p := range f.Unrelated {
		if d[p.ID] {
			wrong++
		}
	}
	return hits, wrong
}

// otherwise lists the pairs that d decides differently from the standard run.
func (d decisions) otherwise(standard decisions) []string {
	var ids []string
	for id, stopped := range d {
		if stopped != standard[id] {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return ids
}

// inOneStore is the standard protocol: every stored task of the fixture in one store.
func inOneStore(t *testing.T, r rank.Ranker, f *eval.Fixture) decisions {
	t.Helper()
	res, err := eval.Run(context.Background(), r, f, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d := decisions{}
	for _, p := range f.Paraphrases {
		d[p.ID] = true
	}
	for _, id := range res.Missed {
		d[id] = false
	}
	for _, p := range f.Unrelated {
		d[p.ID] = false
	}
	for _, id := range res.FalseAlarms {
		d[id] = true
	}
	return d
}

// pairByPair scores each pair in a store of its own: its stored task and the tasks that
// company returns for it.
func pairByPair(t *testing.T, r rank.Ranker, f *eval.Fixture, company func(i int, p eval.Pair) []eval.Task) decisions {
	t.Helper()
	d := decisions{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	busy := make(chan struct{}, 8)
	for i, p := range append(append([]eval.Pair{}, f.Paraphrases...), f.Unrelated...) {
		one := &eval.Fixture{Background: company(i, p)}
		if i < len(f.Paraphrases) {
			one.Paraphrases = []eval.Pair{p}
		} else {
			one.Unrelated = []eval.Pair{p}
		}
		dir := t.TempDir()
		wg.Add(1)
		go func() {
			defer wg.Done()
			busy <- struct{}{}
			defer func() { <-busy }()
			res, err := eval.Run(context.Background(), r, one, dir)
			if err != nil {
				t.Errorf("pair %s: %v", p.ID, err)
			}
			mu.Lock()
			d[p.ID] = res.Hits+res.FalsePositives > 0
			mu.Unlock()
		}()
	}
	wg.Wait()
	return d
}

// TestAliasesReachTheRanker runs the measuring protocol on a task with an alias: the
// eval seeds the aliases of a fixture as core stores them, and a wording that matches
// only the alias is a hit.
func TestAliasesReachTheRanker(t *testing.T) {
	pair := eval.Pair{ID: "third",
		Stored: eval.Task{Title: "Stabilise the auth suite", Aliases: []string{"Login test fails randomly"}},
		Report: eval.Task{Title: "Login test fails randomly on CI after the runner upgrade"}}
	background := []eval.Task{{Title: "Compress API responses with gzip"}, {Title: "Rate-limit login attempts per IP"}}
	for _, withAlias := range []bool{true, false} {
		if !withAlias {
			pair.Stored.Aliases = nil
		}
		res, err := eval.Run(context.Background(), rank.Default(), &eval.Fixture{Background: background, Paraphrases: []eval.Pair{pair}}, t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		if (res.Hits == 1) != withAlias {
			t.Errorf("stored task with alias = %v: %s", withAlias, res)
		}
	}
}

// plainWordsOf are the words of a title, lower-cased, without the shortest.
func plainWordsOf(title string) map[string]bool {
	ws := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(title), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if len(w) > 2 {
			ws[w] = true
		}
	}
	return ws
}

// TestPairsInSmallStores scores the development fixture pair by pair, because a project
// starts with a handful of tasks and the standard run says nothing about that: each pair
// alone in a store of one task, each among nine tasks of the fixture's background, and
// each among the nine stored tasks that share most words with its report (the hard case
// for a small store: the words of the pair are as common as in the full store, in a
// store a twentieth of the size).
//
// All pairs but one must be decided alone as they are in the standard run (without the
// floor under the store size, smallStore, eight are not), and no unrelated report may be
// stopped in any of the stores. Run with -floors, the test prints the same table for
// other floors.
func TestPairsInSmallStores(t *testing.T) {
	if testing.Short() {
		t.Skip("seeds a store for every pair, three times over")
	}
	f, err := eval.Load(filepath.Join("eval", "testdata", "dev.json"))
	if err != nil {
		t.Skip(err)
	}
	var all []eval.Task // every stored task of the fixture
	all = append(all, f.Background...)
	for _, p := range append(append([]eval.Pair{}, f.Paraphrases...), f.Unrelated...) {
		all = append(all, p.Stored)
	}
	protocols := []struct {
		name    string
		company func(i int, p eval.Pair) []eval.Task
	}{
		{"alone", func(int, eval.Pair) []eval.Task { return nil }},
		{"among ten", func(i int, _ eval.Pair) []eval.Task {
			var nine []eval.Task
			for k := 0; k < 9; k++ {
				nine = append(nine, f.Background[(7*i+3*k)%len(f.Background)])
			}
			return nine
		}},
		{"among the ten nearest", func(_ int, p eval.Pair) []eval.Task {
			report := plainWordsOf(p.Report.Title)
			shared := func(x eval.Task) (n int) {
				for w := range plainWordsOf(x.Title) {
					if report[w] {
						n++
					}
				}
				return n
			}
			var others []eval.Task
			for _, x := range all {
				if x.Title != p.Stored.Title {
					others = append(others, x)
				}
			}
			sort.SliceStable(others, func(i, j int) bool { return shared(others[i]) > shared(others[j]) })
			return others[:9]
		}},
	}
	// measure prints one row per protocol for r and returns the decisions taken alone.
	measure := func(name string, r rank.Ranker) (standard, alone decisions) {
		standard = inOneStore(t, r, f)
		hits, wrong := standard.tally(f)
		t.Logf("%-22s %-22s %2d/%d stopped, %d/%d wrongly", name, "one store (standard)", hits, len(f.Paraphrases), wrong, len(f.Unrelated))
		for i, p := range protocols {
			d := pairByPair(t, r, f, p.company)
			if i == 0 {
				alone = d
			}
			hits, wrong := d.tally(f)
			diff := d.otherwise(standard)
			t.Logf("%-22s %-22s %2d/%d stopped, %d/%d wrongly; decided otherwise than in one store: %d %v",
				name, p.name, hits, len(f.Paraphrases), wrong, len(f.Unrelated), len(diff), diff)
			if wrong > 0 && name == "shipped" {
				t.Errorf("%s: %d unrelated reports stopped", p.name, wrong)
			}
		}
		return standard, alone
	}
	standard, alone := measure("shipped", rank.Default())
	if diff := alone.otherwise(standard); len(diff) > 1 {
		t.Errorf("%d pairs are decided alone otherwise than among the other tasks of the fixture: %v", len(diff), diff)
	}
	if *rank.OtherFloors {
		for _, floor := range []float64{0, 10, 20, 34, 100} {
			measure(fmt.Sprintf("floor %.0f", floor), rank.WithSmallStore(floor))
		}
	}
}
