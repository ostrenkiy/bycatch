// Package scenario tests the built binary from outside, through internal/bintest: the
// scenarios of the inbox, init from end to end, attached repositories and the conventions of
// the command line.
//
// The inbox (docs/slice-one-plan.md) has nine scenarios, one file each
// (loop_s1_normal_session_test.go … loop_s9_no_adapter_test.go). What they share is in
// loop_test.go. Helpers that serve one file carry that file's prefix, so files do not collide.
package scenario

import (
	"os"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/bintest"
)

func TestMain(m *testing.M) {
	code := m.Run()
	bintest.Cleanup()
	os.Exit(code)
}
