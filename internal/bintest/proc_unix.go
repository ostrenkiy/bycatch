//go:build unix

package bintest

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// hasPermissionBits says whether a file's mode carries what was asked for when it was
// made.
const hasPermissionBits = true

// exeSuffix is what the platform appends to the name of a program file.
const exeSuffix = ""

// processAlive reports whether a process with this id exists. Signal 0 delivers
// nothing; it only checks. A process we may not signal still exists.
func processAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// Interruptible prepares a command so that Interrupt can reach its process. A signal
// needs nothing prepared.
func Interruptible(*exec.Cmd) {}

// Interrupt asks a process to stop cleanly.
func Interrupt(p *os.Process) error { return p.Signal(syscall.SIGTERM) }
