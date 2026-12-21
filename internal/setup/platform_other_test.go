//go:build !windows

package setup

import (
	"errors"
	"os"
	"testing"
)

// errNoLinkPrivilege stands for a refusal that only Windows gives: elsewhere anyone may
// make a symbolic link.
var errNoLinkPrivilege = errors.New("no privilege to make symbolic links")

// deniedText is how the operating system words a refused write.
const deniedText = "permission denied"

// readOnly makes a directory unwritable for the length of a test, the way a harness
// sandbox presents a path it protects.
func readOnly(t *testing.T, dir string) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("permission bits do not stop root")
	}
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o755) })
}
