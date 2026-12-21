//go:build windows

package setup

import (
	"os/exec"
	"syscall"
	"testing"
)

// errNoLinkPrivilege is ERROR_PRIVILEGE_NOT_HELD, the answer to a user who may not make
// symbolic links.
var errNoLinkPrivilege error = syscall.Errno(1314)

// deniedText is how the operating system words a refused write.
const deniedText = "Access is denied"

// readOnly makes a directory unwritable for the length of a test, the way a harness
// sandbox presents a path it protects. Windows ignores the permission bits of a
// directory, so the directory's access list is given an entry that denies everyone
// adding files, adding directories and deleting what is inside. The entry is inherited
// by what the directory holds: a file there could otherwise still be deleted on its own
// right to be deleted, which a directory's permission bits on Unix do not allow.
func readOnly(t *testing.T, dir string) {
	t.Helper()
	if out, err := exec.Command("icacls", dir, "/deny", "*S-1-1-0:(OI)(CI)(WD,AD,DC,DE)").CombinedOutput(); err != nil {
		t.Fatalf("icacls: %v\n%s", err, out)
	}
	t.Cleanup(func() { exec.Command("icacls", dir, "/remove:d", "*S-1-1-0").Run() })
}
