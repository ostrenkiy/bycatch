package rank

import (
	"context"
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

// devOutcome is how far one report of the development fixture is from being stopped:
// for a paraphrase the margin (shared - alone) of its own stored task, for an unrelated
// report the largest margin of any stored task.
type devOutcome struct {
	id         string
	paraphrase bool
	margin     float64
	detail     string
}

func devOutcomes(t testing.TB) []devOutcome {
	b, err := os.ReadFile(filepath.Join("eval", "testdata", "dev.json"))
	if err != nil {
		t.Skip(err)
	}
	var f devFixture
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	db := newStore(t)
	titles := map[int64]string{}
	for _, x := range f.Background {
		titles[addTask(t, db, x)] = x.Title
	}
	stored := map[string]int64{}
	for _, p := range append(append([]devPair{}, f.Paraphrases...), f.Unrelated...) {
		stored[p.ID] = addTask(t, db, p.Stored)
		titles[stored[p.ID]] = p.Stored.Title
	}
	var out []devOutcome
	run := func(p devPair, paraphrase bool) {
		found, err := lexical{}.evidence(context.Background(), db, draftOf(p.Report), testNow.AddDate(0, 0, -30))
		if err != nil {
			t.Fatal(err)
		}
		o := devOutcome{id: p.ID, paraphrase: paraphrase, margin: math.Inf(-1)}
		for _, e := range found {
			if paraphrase == (e.id == stored[p.ID]) || !paraphrase {
				if m := e.shared - e.alone; m > o.margin {
					o.margin = m
					o.detail = fmt.Sprintf("%.2f-%.2f [%s]\n        R: %s\n        S: %s", e.shared, e.alone, strings.Join(e.words, ","), p.Report.Title, titles[e.id])
				}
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

func TestDevMargins(t *testing.T) {
	if os.Getenv("RESEARCH") == "" {
		t.Skip("set RESEARCH=1")
	}
	out := devOutcomes(t)
	sort.SliceStable(out, func(i, j int) bool { return out[i].margin > out[j].margin })
	for _, o := range out {
		kind := "NEG"
		if o.paraphrase {
			kind = "POS"
		}
		if o.margin > 0.3 || o.paraphrase {
			t.Logf("%s %s %.2f %s", kind, o.id, o.margin, o.detail)
		}
	}
	for m := 0.8; m < 2.01; m += 0.1 {
		r, f := rates(out, m)
		t.Logf("margin %.2f  recall %.1f%%  fpr %.1f%%", m, 100*r, 100*f)
	}
}

// separator is the margin a threshold rule learns from a set of outcomes: halfway between
// the best unrelated report and the weakest paraphrase above it, so that no unrelated
// report of that set is stopped.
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

// TestMarginCrossValidation shows how strongMargin was chosen and how far the choice can
// be trusted: twenty times, the development pairs are shuffled and cut into five folds;
// each fold in turn is set aside, the margin is learned from the other four and then
// measured on the fold it has not seen.
func TestMarginCrossValidation(t *testing.T) {
	out := devOutcomes(t)
	var learned, recalls, fprs []float64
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
		}
	}
	lo, mid, hi := spread(learned)
	t.Logf("margin learned on four folds: median %.2f, range %.2f to %.2f", mid, lo, hi)
	lo, _, hi = spread(recalls)
	t.Logf("recall on the fold left out:  mean %.1f%%, range %.1f%% to %.1f%%", 100*mean(recalls), 100*lo, 100*hi)
	lo, _, hi = spread(fprs)
	t.Logf("false-positive rate left out: mean %.1f%%, range %.1f%% to %.1f%%", 100*mean(fprs), 100*lo, 100*hi)
	r, f := rates(out, strongMargin)
	t.Logf("strongMargin %.2f on all pairs: recall %.1f%%, false-positive rate %.1f%%", strongMargin, 100*r, 100*f)
	if all := separator(out); math.Abs(all-strongMargin) > 0.15 {
		t.Errorf("strongMargin is %.2f, but the development set now separates at %.2f: rerun the choice", strongMargin, all)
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
