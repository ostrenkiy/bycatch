//go:build !(darwin || linux || windows)

package project

import (
	"os"
	"testing"
)

// openTerminal has no portable way to make a terminal here; the positive case of the
// terminal check is tested on Linux, macOS and Windows, where the binary ships.
func openTerminal(t *testing.T) *os.File {
	t.Helper()
	t.Skip("no pseudo-terminal helper for this system")
	return nil
}
