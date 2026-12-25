package eval_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/rank"
	"github.com/ostrenkiy/bycatch/internal/rank/eval"
)

// TestDuplicateEval prints recall and false-positive rate of the default ranker on each
// fixture set that is present. The development set is what the ranker was tuned on; the
// held-out set is the number to quote.
func TestDuplicateEval(t *testing.T) {
	ran := 0
	for _, name := range []string{"dev", "heldout"} {
		path := filepath.Join("testdata", name+".json")
		f, err := eval.Load(path)
		if errors.Is(err, os.ErrNotExist) {
			t.Logf("%-8s (no fixture at %s)", name, path)
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		res, err := eval.Run(context.Background(), rank.Default(), f, t.TempDir())
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		ran++
		t.Logf("%-8s %s", name, res)
		if len(res.Missed) > 0 {
			t.Logf("%-8s missed: %v", name, res.Missed)
		}
		if len(res.FalseAlarms) > 0 {
			t.Logf("%-8s false alarms: %v", name, res.FalseAlarms)
		}
		// The same tasks filed one by one into an empty store, in file order and in
		// three shuffled orders: every stop here is a wrong one.
		for _, seed := range []int64{0, 1, 2, 3} {
			rep, err := eval.Replay(context.Background(), rank.Default(), f, t.TempDir(), seed)
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			t.Logf("%-8s %s (order %d)", name, rep, seed)
			for _, s := range rep.Stops {
				t.Logf("%-8s   stopped %q against %q", name, s.Title, s.Against)
			}
		}
		if len(f.Paraphrases) < 30 || len(f.Unrelated) < 30 {
			t.Errorf("%s: the spec asks for at least 30 paraphrased and 30 unrelated pairs, got %d and %d",
				name, len(f.Paraphrases), len(f.Unrelated))
		}
	}
	if ran == 0 {
		t.Skip("no fixtures yet")
	}
}
