//go:build !windows

package scenario

import (
	"os"
	"testing"
)

// protectDir closes a directory to writing, the way a harness sandbox does: nothing can
// be created in it or deleted from it. It returns the way to open it again, which the
// end of the test takes if the test did not.
func protectDir(t *testing.T, dir string) (unprotect func()) {
	t.Helper()
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	unprotect = func() {
		if err := os.Chmod(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { os.Chmod(dir, 0o755) })
	return unprotect
}
