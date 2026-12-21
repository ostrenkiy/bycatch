package buffer_test

import (
	"testing"

	"github.com/ostrenkiy/tq/internal/buffer"
	"github.com/ostrenkiy/tq/internal/buffer/buffertest"
)

// The suite itself, run against the buffer in memory: it shows that the contract can be
// met without a file, and holds the stand-in that other tests use to the same rules.
func TestMemoryHoldsToTheContract(t *testing.T) {
	buffertest.Run(t, func(t *testing.T) func() buffer.Buffer {
		m := buffertest.NewMemory()
		return func() buffer.Buffer { return m }
	})
}

func TestRef(t *testing.T) {
	if got := buffer.Ref(12); got != "B-12" {
		t.Errorf("Ref(12) = %q", got)
	}
	for in, want := range map[string]int64{"B-12": 12, "b-12": 12, "B12": 12, "b12": 12, "12": 12, " B-7 ": 7} {
		if got, err := buffer.ParseRef(in); err != nil || got != want {
			t.Errorf("ParseRef(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"", "B-", "B", "T-12", "Q-3", "B-0", "0", "-4", "B--4", "B-1x", "twelve", "B-9999999999999999999"} {
		if got, err := buffer.ParseRef(in); err == nil {
			t.Errorf("ParseRef(%q) = %d; want an error", in, got)
		}
	}
}

func TestOutcomes(t *testing.T) {
	for _, o := range buffer.Outcomes {
		if !buffer.ValidOutcome(o) {
			t.Errorf("%q is listed and not valid", o)
		}
	}
	if buffer.ValidOutcome("") || buffer.ValidOutcome("archived") {
		t.Error("an outcome that is none is taken for one")
	}
	if !(buffer.Item{}).Open() || (buffer.Item{Outcome: buffer.Done}).Open() {
		t.Error("an item is in the buffer exactly while it has no outcome")
	}
}
