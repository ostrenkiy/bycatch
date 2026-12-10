//go:build !(darwin || linux)

package project

import (
	"os"
	"testing"
)

// openTerminal has no portable way to make a terminal here; the positive case of the
// terminal check is tested on Linux and macOS, where the binary ships.
func openTerminal(t *testing.T) *os.File {
	t.Helper()
	t.Skip("no pseudo-terminal helper for this system")
	return nil
}
