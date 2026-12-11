package rank

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

type devPair struct {
	ID     string   `json:"id"`
	Stored testTask `json:"stored"`
	Report testTask `json:"report"`
	Note   string   `json:"note"`
}

type devFixture struct {
	Background  []testTask `json:"background"`
	Paraphrases []devPair  `json:"paraphrases"`
	Unrelated   []devPair  `json:"unrelated"`
}

// devTasks are the stored tasks of the development fixture, background first: all of
// them different pieces of work.
func devTasks(t testing.TB) []testTask {
	b, err := os.ReadFile(filepath.Join("eval", "testdata", "dev.json"))
	if err != nil {
		t.Skip(err)
	}
	var f devFixture
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	tasks := append([]testTask{}, f.Background...)
	for _, p := range append(append([]devPair{}, f.Paraphrases...), f.Unrelated...) {
		tasks = append(tasks, p.Stored)
	}
	return tasks
}

// devOutcome is how far one report of the development fixture is from being stopped:
// for a paraphrase the largest margin at which its own stored task would still be a
// strong match (evidence.lead), for an unrelated report the largest of any stored task.
// Titles ruled out as parallel do not count.
type devOutcome struct {
	id         string
	paraphrase bool
	margin     float64
}

func devOutcomes(t testing.TB) []devOutcome {
	return devOutcomesIn(t, newStore(t))
}

// devOutcomesIn seeds the fixture into db, which may already hold other tasks.
func devOutcomesIn(t testing.TB, db *sql.DB) []devOutcome {
	b, err := os.ReadFile(filepath.Join("eval", "testdata", "dev.json"))
	if err != nil {
		t.Skip(err)
	}
	var f devFixture
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	for _, x := range f.Background {
		addTask(t, db, x)
	}
	stored := map[string]int64{}
	for _, p := range append(append([]devPair{}, f.Paraphrases...), f.Unrelated...) {
		stored[p.ID] = addTask(t, db, p.Stored)
	}
	var out []devOutcome
	run := func(p devPair, paraphrase bool) {
		found, err := lexical{minTasks: smallStore}.evidence(context.Background(), db, draftOf(p.Report), testNow.AddDate(0, 0, -30))
		if err != nil {
			t.Fatal(err)
		}
		o := devOutcome{id: p.ID, paraphrase: paraphrase, margin: math.Inf(-1)}
		for _, e := range found {
			if e.lead > o.margin && (!paraphrase || e.id == stored[p.ID]) {
				o.margin = e.lead
			}
		}
		out = append(out, o)
	}
	for _, p := range f.Paraphrases {
		run(p, true)
	}
	for _, p := range f.Unrelated {
		run(p, false)
	}
	return out
}

func rates(out []devOutcome, margin float64) (recall, fpr float64) {
	var hit, pos, fp, neg float64
	for _, o := range out {
		switch {
		case o.paraphrase:
			pos++
			if o.margin >= margin {
				hit++
			}
		default:
			neg++
			if o.margin >= margin {
				fp++
			}
		}
	}
	return hit / pos, fp / neg
}

// separator is the margin a cautious rule learns from a set of outcomes: halfway between
// the best unrelated report and the weakest paraphrase above it, so that no unrelated
// report of that set is stopped and as many paraphrases as possible are.
func separator(train []devOutcome) float64 {
	worst := math.Inf(-1)
	for _, o := range train {
		if !o.paraphrase && o.margin > worst {
			worst = o.margin
		}
	}
	next := math.Inf(1)
	for _, o := range train {
		if o.paraphrase && o.margin > worst && o.margin < next {
			next = o.margin
		}
	}
	return (worst + next) / 2
}

// TestMarginCrossValidation shows what the development fixture says about strongMargin
// and how far that can be trusted. Twenty times the pairs are shuffled and cut into five
// folds; each fold in turn is set aside, a margin is learned from the other four, and
// both the learned margin and the shipped one are measured on the fold not seen.
//
// The shipped margin is deliberately above the learned ones. It was the learned value
// (median 1.18, range 1.04 to 1.42) before titles that are one sentence filled in twice
// were ruled out; since then the fixture would allow half of it and gain nothing, every
// margin from 0.75 to 1.25 stopping the same pairs. The margin stayed where it was, as
// the cushion against near misses of shapes the fixture does not contain: a wrong stop
// costs more than a missed one.
func TestMarginCrossValidation(t *testing.T) {
	out := devOutcomes(t)
	var learned, recalls, fprs, shipRecalls, shipFPRs []float64
	for seed := int64(1); seed <= 20; seed++ {
		rng := rand.New(rand.NewSource(seed))
		fold := make([]int, len(out))
		for class, idx := range [][]int{indexes(out, true), indexes(out, false)} {
			rng.Shuffle(len(idx), func(i, j int) { idx[i], idx[j] = idx[j], idx[i] })
			for i, k := range idx {
				fold[k] = (i + class) % 5
			}
		}
		for held := 0; held < 5; held++ {
			var train, test []devOutcome
			for i, o := range out {
				if fold[i] == held {
					test = append(test, o)
				} else {
					train = append(train, o)
				}
			}
			m := separator(train)
			r, f := rates(test, m)
			learned, recalls, fprs = append(learned, m), append(recalls, r), append(fprs, f)
			r, f = rates(test, strongMargin)
			shipRecalls, shipFPRs = append(shipRecalls, r), append(shipFPRs, f)
		}
	}
	lo, mid, hi := spread(learned)
	t.Logf("margin learned on four folds:     median %.2f, range %.2f to %.2f", mid, lo, hi)
	report := func(what string, recalls, fprs []float64) {
		rlo, _, rhi := spread(recalls)
		flo, _, fhi := spread(fprs)
		t.Logf("%s recall mean %.1f%% (%.0f%% to %.0f%%), false-positive rate mean %.1f%% (%.0f%% to %.0f%%)",
			what, 100*mean(recalls), 100*rlo, 100*rhi, 100*mean(fprs), 100*flo, 100*fhi)
	}
	report("on the fold left out, learned margin:", recalls, fprs)
	report(fmt.Sprintf("on the fold left out, shipped %.2f:  ", strongMargin), shipRecalls, shipFPRs)
	for _, m := range []float64{0.75, 1, strongMargin, 1.5, 1.75} {
		r, f := rates(out, m)
		t.Logf("all pairs at margin %.2f: recall %.1f%%, false-positive rate %.1f%%", m, 100*r, 100*f)
	}
	if strongMargin < mid {
		t.Errorf("strongMargin %.2f is laxer than the cross-validated margin %.2f", strongMargin, mid)
	}
}

func indexes(out []devOutcome, paraphrase bool) []int {
	var idx []int
	for i, o := range out {
		if o.paraphrase == paraphrase {
			idx = append(idx, i)
		}
	}
	return idx
}

func spread(xs []float64) (lo, mid, hi float64) {
	s := append([]float64{}, xs...)
	sort.Float64s(s)
	return s[0], s[len(s)/2], s[len(s)-1]
}

func mean(xs []float64) float64 {
	var sum float64
	for _, x := range xs {
		sum += x
	}
	return sum / float64(len(xs))
}

// TestStoreGrowth measures the development fixture again inside larger stores, because
// term weights depend on what else is stored: once among 2,000 tasks in a vocabulary of
// their own, where the fixture's words become rarer, and once among 2,000 tasks made of
// the fixture's own words, where they become commoner.
func TestStoreGrowth(t *testing.T) {
	if testing.Short() {
		t.Skip("seeds two stores of 2,000 tasks")
	}
	b, err := os.ReadFile(filepath.Join("eval", "testdata", "dev.json"))
	if err != nil {
		t.Skip(err)
	}
	var own []string
	for _, w := range strings.Fields(string(b)) {
		if w = strings.Trim(w, `",.:;()[]{}'`); len(w) > 2 {
			own = append(own, w)
		}
	}
	for _, kind := range []string{"other", "same"} {
		db := newStore(t)
		rng := rand.New(rand.NewSource(7))
		tx, err := db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 2000; i++ {
			ws := make([]string, 4+rng.Intn(6))
			for j := range ws {
				if ws[j] = fmt.Sprintf("zq%d", rng.Intn(3000)); kind == "same" {
					ws[j] = own[rng.Intn(len(own))]
				}
			}
			addTask(t, tx, testTask{Title: strings.Join(ws, " ")})
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		recall, fpr := rates(devOutcomesIn(t, db), strongMargin)
		t.Logf("among 2,000 tasks in the %s vocabulary: recall %.1f%%, false-positive rate %.1f%%", kind, 100*recall, 100*fpr)
		if fpr > 0.05 {
			t.Errorf("false-positive rate %.1f%% in a larger store", 100*fpr)
		}
	}
}
