package scenario

import (
	"fmt"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/bintest"
	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/loop"
)

// Scenario 3 of the loop, "Parallel worktrees":
//
//	Two sessions in two worktrees of one repository add items at the same moment. No
//	item is lost, and each session can see both.
//
// Each `add` is a process of its own; the first of them find no buffer file.
func TestLoopS3ParallelWorktrees(t *testing.T) {
	w := bintest.NewWorld(t, bintest.Local)
	sessions := []*bintest.Actor{
		w.Actor("claude-code", "agent", "sess-a"),
		w.Actor("claude-code", "agent", "sess-b"),
	}
	for _, a := range sessions {
		loopOn(t, a, "")
	}
	const each = 20
	var wg sync.WaitGroup
	ids := make(chan string, len(sessions)*each)
	errs := make(chan string, len(sessions)*each)
	for n, a := range sessions {
		for i := range each {
			wg.Add(1)
			go func() {
				defer wg.Done()
				r := a.Run("add", fmt.Sprintf("session %d, item %d", n, i), "--why", "noted at the same moment", "--json")
				var e loop.Entry
				if r.Code != api.ExitOK || r.Decode(&e) != nil || e.Ref == "" {
					errs <- convDump(r)
					return
				}
				ids <- e.Ref
			}()
		}
	}
	wg.Wait()
	close(ids)
	close(errs)
	for e := range errs {
		t.Errorf("an add failed:\n%s", e)
	}
	seen := map[string]bool{}
	for id := range ids {
		if seen[id] {
			t.Errorf("the id %s was given out twice", id)
		}
		seen[id] = true
	}
	if len(seen) != len(sessions)*each {
		t.Fatalf("%d adds returned %d ids", len(sessions)*each, len(seen))
	}
	// Each session sees its own items and the other's.
	for n, a := range sessions {
		s := loopState(t, a)
		if len(s.Unsorted) != len(sessions)*each {
			t.Errorf("session %d sees %d items, want %d", n, len(s.Unsorted), len(sessions)*each)
		}
		per := map[string]int{}
		for _, e := range s.Unsorted {
			per[e.Session]++
			if !seen[e.Ref] {
				t.Errorf("session %d sees %s, which no add returned", n, e.Ref)
			}
		}
		if per["sess-a"] != each || per["sess-b"] != each {
			t.Errorf("session %d sees %v", n, per)
		}
	}
	// One buffer and one store, in the one directory of the project.
	stores := concStores(t, w)
	slices.Sort(stores)
	want := []string{filepath.Join(w.StoreDir(), buffer.FileName)}
	if len(stores) != 1 || stores[0] != want[0] {
		t.Errorf("database files under the data directory: %v, want the buffer alone: %v", stores, want)
	}
}
