// Package scenario holds the acceptance tests of docs/SPEC.md: the seven scenarios, the
// concurrency proof and the command-line conventions. Every test drives the built binary
// through internal/bintest; a scenario is written once and run in local mode and through
// the server (bintest.EachMode).
//
// One file per scenario (s1_handoff_test.go … s7_two_harnesses_test.go). Helpers that
// serve one file carry that file's prefix (s1…, s2…), so files do not collide.
//
// The loop (docs/slice-one-plan.md) has nine scenarios of its own, one file each as well
// (loop_s1_normal_session_test.go … loop_s9_no_adapter_test.go), in local mode alone: a
// server has no buffer. What they share is in loop_test.go, and the stand-in for `gh`
// that every process of this package finds on PATH is in loop_gh_test.go.
package scenario

import (
	"os"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/bintest"
)

func TestMain(m *testing.M) {
	os.Exit(loopGhMain(func() int {
		defer bintest.Cleanup()
		return m.Run()
	}))
}
