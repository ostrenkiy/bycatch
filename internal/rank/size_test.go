package rank

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// unrelatedTasks stores n tasks in a vocabulary of their own: they change the size of a
// store and nothing else about it.
func unrelatedTasks(t testing.TB, db *sql.DB, n int) {
	t.Helper()
	rng := rand.New(rand.NewSource(int64(n)))
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < n; i++ {
		ws := make([]string, 4+rng.Intn(6))
		for j := range ws {
			ws[j] = fmt.Sprintf("zq%d", rng.Intn(3000))
		}
		addTask(t, tx, testTask{Title: strings.Join(ws, " ")})
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

// stopped reports whether r stops the report in a store that holds the given tasks beside
// what db holds already: by the first of them when own is set, by any task otherwise.
// The tasks are gone again when it returns.
func stopped(t testing.TB, r Ranker, db *sql.DB, report Draft, own bool, tasks ...testTask) bool {
	t.Helper()
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	var first int64
	for i, x := range tasks {
		if id := addTask(t, tx, x); i == 0 {
			first = id
		}
	}
	ms, err := r.Duplicates(context.Background(), tx, report, testNow.AddDate(0, 0, -30))
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range ms {
		if m.Strong && (!own || m.TaskID == first) {
			return true
		}
	}
	return false
}

// TestStoreSizeDoesNotDecide stores each pair of the development fixture alone and then
// among more and more unrelated tasks, and asks at every size whether the report is
// stopped. Term weights depend on the number of tasks, so without a floor under that
// number (smallStore) eight pairs are stopped among a hundred tasks and pass in a store
// that holds nothing else. With the floor one pair is left that the size decides (four
// shared words against two new ones, stopped from 34 tasks on), and no unrelated report
// is stopped at any size.
//
// Run with -v, it also prints the table for other floors and what the same growth does
// to the two hand-written sets of TestOtherWording, whose stores hold 24 and 20 tasks:
// a floor of 34 or more leaves no pair to the size, and stops one unrelated report of
// the first set in its own store, as 34 tasks stop it under any floor.
func TestStoreSizeDoesNotDecide(t *testing.T) {
	if testing.Short() {
		t.Skip("seeds stores of up to 1,000 tasks")
	}
	b, err := os.ReadFile(filepath.Join("eval", "testdata", "dev.json"))
	if err != nil {
		t.Skip(err)
	}
	var f devFixture
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	sizes := []int{1, 2, 3, 5, 10, 30, 100, 300, 1000}
	stores := make([]*sql.DB, len(sizes))
	for i, n := range sizes {
		stores[i] = newStore(t)
		unrelatedTasks(t, stores[i], n-1)
	}
	// sweep returns the table row of r and the pairs it decides differently at some size.
	sweep := func(r Ranker) (row string, unsteady []string, wrong int) {
		changed := map[string]bool{}
		at := map[string]bool{} // the decision in the smallest store
		for i, db := range stores {
			hits, fps := 0, 0
			for _, p := range f.Paraphrases {
				s := stopped(t, r, db, draftOf(p.Report), true, p.Stored)
				if s {
					hits++
				}
				if i == 0 {
					at[p.ID] = s
				} else if at[p.ID] != s {
					changed[p.ID] = true
				}
			}
			for _, p := range f.Unrelated {
				s := stopped(t, r, db, draftOf(p.Report), false, p.Stored)
				if s {
					fps++
				}
				if i == 0 {
					at[p.ID] = s
				} else if at[p.ID] != s {
					changed[p.ID] = true
				}
			}
			wrong += fps
			row += fmt.Sprintf("  %2d/%d", hits, fps)
		}
		for id := range changed {
			unsteady = append(unsteady, id)
		}
		sort.Strings(unsteady)
		return row, unsteady, wrong
	}
	head := ""
	for _, n := range sizes {
		head += fmt.Sprintf(" %5d", n)
	}
	t.Logf("paraphrases stopped (of %d) / unrelated reports stopped (of %d), each pair in a store of", len(f.Paraphrases), len(f.Unrelated))
	t.Logf("%-18s%s tasks", "", head)
	row, unsteady, wrong := sweep(Default())
	t.Logf("%-18s%s   decided differently at some size: %d %v", fmt.Sprintf("floor %d (shipped)", smallStore), row, len(unsteady), unsteady)
	if len(unsteady) > 1 {
		t.Errorf("%d pairs are stopped at one store size and not at another: %v", len(unsteady), unsteady)
	}
	if wrong > 0 {
		t.Errorf("%d unrelated reports stopped", wrong)
	}
	if !testing.Verbose() {
		return
	}
	for _, floor := range []float64{0, 10, 20, 34, 50, 100, 1000} {
		row, unsteady, _ := sweep(lexical{margin: strongMargin, minTasks: floor})
		t.Logf("%-18s%s   decided differently at some size: %d %v", fmt.Sprintf("floor %.0f", floor), row, len(unsteady), unsteady)
	}

	// The hand-written sets: each set is one store, grown by unrelated tasks.
	grown := []int{0, 5, 10, 20, 80, 160, 1000}
	head = ""
	for _, n := range grown {
		head += fmt.Sprintf(" %5s", fmt.Sprintf("+%d", n))
	}
	t.Logf("the hand-written sets, each in its own store and among more unrelated tasks:")
	t.Logf("%-18s%s", "", head)
	for _, set := range []struct {
		name        string
		paraphrases [][2]string
		unrelated   []string
	}{{"first set", otherParaphrases, otherUnrelated}, {"second set", blindParaphrases, blindUnrelated}} {
		for _, floor := range []float64{0, smallStore, 34, 100} {
			r := lexical{margin: strongMargin, minTasks: floor}
			row := ""
			for _, n := range grown {
				db := newStore(t)
				unrelatedTasks(t, db, n)
				var tasks []testTask
				for _, p := range set.paraphrases {
					tasks = append(tasks, testTask{Title: p[0]})
				}
				hits, fps := 0, 0
				for i, p := range set.paraphrases {
					// The task of the pair goes first: stops looks at the first for its own.
					own := append([]testTask{tasks[i]}, append(append([]testTask{}, tasks[:i]...), tasks[i+1:]...)...)
					if stopped(t, r, db, Draft{Title: p[1]}, true, own...) {
						hits++
					}
				}
				for _, report := range set.unrelated {
					if stopped(t, r, db, Draft{Title: report}, false, tasks...) {
						fps++
					}
				}
				row += fmt.Sprintf("  %2d/%d", hits, fps)
				db.Close()
			}
			t.Logf("%-18s%s", fmt.Sprintf("%s, floor %.0f", set.name, floor), row)
		}
	}
}
