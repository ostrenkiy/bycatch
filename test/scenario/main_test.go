// Package scenario holds the acceptance tests of docs/SPEC.md: the seven scenarios, the
// concurrency proof and the command-line conventions. Every test drives the built binary
// through internal/tqtest; a scenario is written once and run in local mode and through
// the server (tqtest.EachMode).
//
// One file per scenario (s1_handoff_test.go … s7_two_harnesses_test.go). Helpers that
// serve one file carry that file's prefix (s1…, s2…), so files do not collide.
package scenario

import (
	"testing"

	"github.com/ostrenkiy/tq/internal/tqtest"
)

func TestMain(m *testing.M) { tqtest.Main(m) }
