package scenario

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/bintest"
)

// Two sessions of two worktrees, and more, send the same item at the same moment. Its home
// has it once: each file would have taken it, since every session writes to its own.
func TestOneItemSentFromManyWorktreesGoesHomeOnce(t *testing.T) {
	a, b, _ := lostWorld(t)
	const rounds, each = 4, 3
	for range rounds {
		id := loopNote(t, a, "Keep v1 until March", "--kind", "decision")
		var (
			wg      sync.WaitGroup
			mu      sync.Mutex
			results []bintest.Result
		)
		for range each {
			for _, who := range []*bintest.Actor{a, b} {
				wg.Add(1)
				go func() {
					defer wg.Done()
					r := who.Run("sort", id, "--send", "--owner", "ana")
					mu.Lock()
					defer mu.Unlock()
					results = append(results, r)
				}()
			}
		}
		wg.Wait()
		for _, r := range results {
			// Whoever came too late reads "already", or is told to try again.
			if r.Code != 0 && r.Code != api.CodeUnavailable.ExitCode() {
				t.Errorf("exit code %d: %s%s", r.Code, r.Stdout, r.Stderr)
			}
		}
	}
	if n := entriesOf(t, "Keep v1 until March", a, b); n != rounds {
		t.Errorf("%d items made %d entries", rounds, n)
	}
}

// entriesOf counts the entries with a title in the decisions of several checkouts.
func entriesOf(t *testing.T, title string, checkouts ...*bintest.Actor) (n int) {
	t.Helper()
	for _, who := range checkouts {
		text, err := os.ReadFile(filepath.Join(who.Dir, "docs", "decisions.md"))
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		n += strings.Count(string(text), title)
	}
	return n
}
