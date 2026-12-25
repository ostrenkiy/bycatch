package cli

import (
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/project"
)

func holdClaims(t *testing.T) {
	t.Helper()
	hookOnceFor = 10 * time.Second
	t.Cleanup(func() { hookOnceFor = 0 })
}

// Hooks of one event start side by side, from the user's settings, the repository's and a plugin.
// One of them acts.
func TestOneHookOfAnEventActs(t *testing.T) {
	holdClaims(t)
	cfg := &project.Config{DataDir: t.TempDir()}
	event := hookInput{SessionID: "s", Cwd: "/r", LastMessage: "done"}
	var first atomic.Int32
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if hookFirst(cfg, hookStop, "claude-code", event) {
				first.Add(1)
			}
		}()
	}
	wg.Wait()
	if n := first.Load(); n != 1 {
		t.Errorf("%d hooks act", n)
	}
}

func TestAnotherEventIsNotHeldBack(t *testing.T) {
	holdClaims(t)
	cfg := &project.Config{DataDir: t.TempDir()}
	event := hookInput{SessionID: "s", Cwd: "/r", LastMessage: "done"}
	hookFirst(cfg, hookStop, "claude-code", event)
	for name, change := range map[string]func(in *hookInput){
		"another session":        func(in *hookInput) { in.SessionID = "t" },
		"another turn":           func(in *hookInput) { in.LastMessage = "done again" },
		"the stop after an ask":  func(in *hookInput) { in.StopHookActive = true },
		"a turn with its own id": func(in *hookInput) { in.TurnID = "7" },
	} {
		in := event
		change(&in)
		if !hookFirst(cfg, hookStop, "claude-code", in) {
			t.Errorf("%s was taken for the same event", name)
		}
	}
	// What cannot be told apart is never held back: a question lost is worse than one asked twice.
	for range 2 {
		if !hookFirst(cfg, hookStop, "claude-code", hookInput{SessionID: "s"}) || !hookFirst(cfg, hookStop, "claude-code", hookInput{LastMessage: "x"}) {
			t.Error("an event without a name was held back")
		}
	}
}

func TestAnOldClaimDoesNotHold(t *testing.T) {
	holdClaims(t)
	cfg := &project.Config{DataDir: t.TempDir()}
	event := hookInput{SessionID: "s", Source: "resume"}
	age := func(by time.Duration) {
		t.Helper()
		claims, err := filepath.Glob(filepath.Join(cfg.DataDir, hookOnceDir, "*"))
		if err != nil || len(claims) != 1 {
			t.Fatalf("claims: %v, %v", claims, err)
		}
		then := time.Now().Add(-by)
		if err := os.Chtimes(claims[0], then, then); err != nil {
			t.Fatal(err)
		}
	}
	for _, step := range []struct {
		after time.Duration
		want  bool
	}{{0, true}, {time.Second, false}, {time.Minute, true}, {2 * time.Hour, true}} {
		if step.after > 0 {
			age(step.after)
		}
		if got := hookFirst(cfg, hookStart, "claude-code", event); got != step.want {
			t.Errorf("after %v: acts %v, want %v", step.after, got, step.want)
		}
	}
}
