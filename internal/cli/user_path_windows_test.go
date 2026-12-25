package cli

import (
	"fmt"
	"os"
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
}
