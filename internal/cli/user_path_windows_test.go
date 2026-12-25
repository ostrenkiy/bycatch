package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	winreg "golang.org/x/sys/windows/registry"
)

// It works on a key of its own, never on the user's PATH.
func TestLeavePathInTheRegistry(t *testing.T) {
	name := fmt.Sprintf(`Software\path-test-%d`, os.Getpid())
	key, _, err := winreg.CreateKey(winreg.CURRENT_USER, name, winreg.ALL_ACCESS)
	if err != nil {
		t.Fatal(err)
	}
	defer winreg.DeleteKey(winreg.CURRENT_USER, name)
	defer key.Close()

	folder := os.Getenv("USERPROFILE") + `\.local\bin`
	if err := key.SetExpandStringValue("Path", `%USERPROFILE%\go\bin;%USERPROFILE%\.local\bin`); err != nil {
		t.Fatal(err)
	}
	if left, err := leavePathIn(winreg.CURRENT_USER, name, []string{folder}); err != nil || !left {
		t.Fatalf("left: %v, %v", left, err)
	}
	got, kind, err := key.GetStringValue("Path")
	if err != nil || got != `%USERPROFILE%\go\bin` || kind != winreg.EXPAND_SZ {
		t.Errorf("Path is %q of type %d, %v", got, kind, err)
	}
	if left, err := leavePathIn(winreg.CURRENT_USER, name, []string{folder}); err != nil || left {
		t.Errorf("the second time: %v, %v", left, err)
	}

	// A folder has a long and, on most drives, a short name. Either finds the other.
	long := filepath.Join(t.TempDir(), "a folder with a long name")
	if err := os.Mkdir(long, 0o755); err != nil {
		t.Fatal(err)
	}
	short := shortName(t, long)
	for _, pair := range [][2]string{{long, short}, {short, long}} {
		if err := key.SetExpandStringValue("Path", pair[0]+`;C:\Tools`); err != nil {
			t.Fatal(err)
		}
		if left, err := leavePathIn(winreg.CURRENT_USER, name, []string{pair[1]}); err != nil || !left {
			t.Errorf("%s was not found as %s: %v", pair[0], pair[1], err)
		}
	}
}

// shortName is the short spelling of a path, or the same path on a drive that has none.
func shortName(t *testing.T, long string) string {
	t.Helper()
	in, err := syscall.UTF16PtrFromString(long)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]uint16, 1024)
	n, err := syscall.GetShortPathName(in, &out[0], uint32(len(out)))
	if err != nil || n == 0 {
		t.Fatalf("no short name for %s: %v", long, err)
	}
	return syscall.UTF16ToString(out[:n])
}
