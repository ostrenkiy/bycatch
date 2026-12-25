package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

// The mode of a file says nothing on Windows, so its list of who may read it is looked at.
func TestAFileIsForThisUserOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := onlyMe(path); err != nil {
		t.Fatal(err)
	}
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	// P: nothing comes from the folder. Two entries: the system and this user.
	if got := sd.String(); !strings.HasPrefix(got, "D:P") || strings.Count(got, "(") != 2 {
		t.Errorf("who may read it: %s", got)
	}
	if err := os.WriteFile(path, []byte("still mine"), 0o600); err != nil {
		t.Error(err)
	}
}
