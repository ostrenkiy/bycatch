package project

import (
	"os"
	"testing"
)

// openTerminal returns the input of the console the test process is attached to, or
// skips the test when it has none (a service, a detached process).
func openTerminal(t *testing.T) *os.File {
	t.Helper()
	console, err := os.OpenFile("CONIN$", os.O_RDWR, 0)
	if err != nil {
		t.Skipf("no console to test with: %v", err)
	}
	t.Cleanup(func() { console.Close() })
	return console
}
