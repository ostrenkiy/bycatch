//go:build windows

package bintest

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// hasPermissionBits says whether a file's mode carries what was asked for when it was
// made. Windows reports 0666 for every file and 0777 for every directory, and keeps who
// may do what in access lists that a mode does not show.
const hasPermissionBits = false

// exeSuffix is what the platform appends to the name of a program file. Windows starts
// no program whose file lacks it.
const exeSuffix = ".exe"

// stillActive is the exit code Windows reports for a process that has not ended.
const stillActive = 259

// processQueryLimitedInformation is the access right that suffices to ask for a
// process's exit code.
const processQueryLimitedInformation = 0x1000

var generateConsoleCtrlEvent = syscall.NewLazyDLL("kernel32.dll").NewProc("GenerateConsoleCtrlEvent")

// processAlive reports whether a process with this id exists and has not ended. A
// process we may not open still exists.
func processAlive(pid int) bool {
	h, err := syscall.OpenProcess(processQueryLimitedInformation, false, uint32(pid))
	if err != nil {
		return errors.Is(err, syscall.ERROR_ACCESS_DENIED)
	}
	defer syscall.CloseHandle(h)
	var code uint32
	if err := syscall.GetExitCodeProcess(h, &code); err != nil {
		return true
	}
	return code == stillActive
}

// Interruptible prepares a command so that Interrupt can reach its process: Windows
// has no signals, and the one gentle request it knows, Ctrl+Break, goes to a console
// process group. The command gets a group of its own, or the request would reach the
// test process as well.
func Interruptible(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP}
}

// Interrupt asks a process to stop cleanly, with Ctrl+Break to its process group. A Go
// program receives that as os.Interrupt, the request Ctrl+C makes of a server a person
// runs in a terminal.
func Interrupt(p *os.Process) error {
	if r, _, err := generateConsoleCtrlEvent.Call(syscall.CTRL_BREAK_EVENT, uintptr(p.Pid)); r == 0 {
		return err
	}
	return nil
}
