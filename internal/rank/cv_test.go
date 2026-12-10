package rank

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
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
