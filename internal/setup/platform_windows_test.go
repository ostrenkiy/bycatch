//go:build windows

package setup

import (
	"os/exec"
	"sync"
	"syscall"
	"testing"
	"unsafe"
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
	if err := obeyAccessLists(); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("icacls", dir, "/deny", "*S-1-1-0:(OI)(CI)(WD,AD,DC,DE)").CombinedOutput(); err != nil {
		t.Fatalf("icacls: %v\n%s", err, out)
	}
	t.Cleanup(func() { exec.Command("icacls", dir, "/remove:d", "*S-1-1-0").Run() })
}

// obeyAccessLists switches two privileges of this process off, those to back up and to restore files. An
// administrator has them, and Git Bash switches them on for whatever it starts. With them Windows lets Go's
// os.Root write and delete whatever an access list says, so readOnly would protect nothing (issue 445).
var obeyAccessLists = sync.OnceValue(func() error {
	type luid struct{ low, high uint32 }
	type privilege struct {
		id         luid
		attributes uint32 // 0 is off
	}
	off := struct {
		count uint32
		list  [2]privilege
	}{count: 2}
	advapi := syscall.NewLazyDLL("advapi32.dll")
	for i, name := range []string{"SeBackupPrivilege", "SeRestorePrivilege"} {
		text, err := syscall.UTF16PtrFromString(name)
		if err != nil {
			return err
		}
		if ok, _, err := advapi.NewProc("LookupPrivilegeValueW").Call(0, uintptr(unsafe.Pointer(text)), uintptr(unsafe.Pointer(&off.list[i].id))); ok == 0 {
			return err
		}
	}
	self, err := syscall.GetCurrentProcess()
	if err != nil {
		return err
	}
	const adjustPrivileges = 0x20
	var token syscall.Token
	if err := syscall.OpenProcessToken(self, adjustPrivileges|syscall.TOKEN_QUERY, &token); err != nil {
		return err
	}
	defer token.Close()
	// It succeeds as well for a user who has neither of them.
	if ok, _, err := advapi.NewProc("AdjustTokenPrivileges").Call(uintptr(token), 0, uintptr(unsafe.Pointer(&off)), 0, 0, 0); ok == 0 {
		return err
	}
	return nil
})
