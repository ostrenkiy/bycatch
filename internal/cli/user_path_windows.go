package cli

import (
	"errors"
	"path/filepath"
	"syscall"
	"unsafe"

	winreg "golang.org/x/sys/windows/registry"
)

// leaveUserPath takes folders out of the user's own PATH, where the installer put one, and tells
// running programs, so that a new terminal goes without it. It reports whether one was there.
func leaveUserPath(folders ...string) (bool, error) {
	left, err := leavePathIn(winreg.CURRENT_USER, "Environment", folders)
	if left {
		tellEnvironment()
	}
	return left, err
}

// leavePathIn does it with the value Path of one key, as it stands: read in the usual way, entries
// such as %USERPROFILE%\bin would be replaced by what they mean today.
func leavePathIn(root winreg.Key, name string, folders []string) (bool, error) {
	key, err := winreg.OpenKey(root, name, winreg.QUERY_VALUE|winreg.SET_VALUE)
	if err != nil {
		return false, err
	}
	defer key.Close()
	list, kind, err := key.GetStringValue("Path")
	if errors.Is(err, winreg.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	for i := range folders {
		folders[i] = longName(folders[i])
	}
	rest, found := withoutFolder(list, folders, func(s string) string {
		if full, err := winreg.ExpandString(s); err == nil {
			s = full
		}
		return longName(s)
	})
	switch {
	case !found:
		return false, nil
	case rest == "":
		err = key.DeleteValue("Path")
	case kind == winreg.EXPAND_SZ:
		err = key.SetExpandStringValue("Path", rest)
	default:
		err = key.SetStringValue("Path", rest)
	}
	return err == nil, err
}

// longName is the full spelling of a folder that is there: Windows knows many by a short one too,
// such as C:\Users\OSTREN~1, and programs are handed either.
func longName(folder string) string {
	if full, err := filepath.EvalSymlinks(folder); err == nil {
		return full
	}
	return folder
}

// tellEnvironment says to every window that the environment changed, as the settings of Windows do.
func tellEnvironment() {
	what, err := syscall.UTF16PtrFromString("Environment")
	if err != nil {
		return
	}
	const everyWindow, settingChange, giveUpOnHung, milliseconds = 0xffff, 0x1a, 0x2, 1000
	send := syscall.NewLazyDLL("user32.dll").NewProc("SendMessageTimeoutW")
	if send.Find() == nil {
		send.Call(everyWindow, settingChange, 0, uintptr(unsafe.Pointer(what)), giveUpOnHung, milliseconds, 0)
	}
}
