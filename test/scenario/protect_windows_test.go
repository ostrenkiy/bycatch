//go:build windows

package scenario

import (
	"os/exec"
	"testing"
)

// everyone is the well-known name of the group every user belongs to, as icacls takes it.
const everyone = "*S-1-1-0"

// protectDir closes a directory to writing, the way a harness sandbox does: nothing can
// be created in it or deleted from it. It returns the way to open it again, which the
// end of the test takes if the test did not.
//
// Windows ignores the write bit of a directory, so the directory gets an entry in its
// access list instead, which denies everyone adding files (WD), adding directories (AD)
// and deleting what is in it (DC).
func protectDir(t *testing.T, dir string) (unprotect func()) {
	t.Helper()
	if out, err := exec.Command("icacls", dir, "/deny", everyone+":(WD,AD,DC)").CombinedOutput(); err != nil {
		t.Fatalf("protecting %s: %v\n%s", dir, err, out)
	}
	open := func() ([]byte, error) { return exec.Command("icacls", dir, "/remove:d", everyone).CombinedOutput() }
	unprotect = func() {
		if out, err := open(); err != nil {
			t.Fatalf("opening %s again: %v\n%s", dir, err, out)
		}
	}
	t.Cleanup(func() { open() })
	return unprotect
}
