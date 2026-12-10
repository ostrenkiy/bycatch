//go:build unix

package tqtest

import (
	"errors"
	"os"
	"syscall"
)

// processAlive reports whether a process with this id exists. Signal 0 delivers
// nothing; it only checks. A process we may not signal still exists.
func processAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// interrupt asks a process to stop cleanly.
func interrupt(p *os.Process) error { return p.Signal(syscall.SIGTERM) }
