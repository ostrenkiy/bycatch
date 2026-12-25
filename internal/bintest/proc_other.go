//go:build !unix && !windows

package bintest

import (
	"os"
	"os/exec"
)

// hasPermissionBits says whether a file's mode carries what was asked for when it was
// made.
const hasPermissionBits = true

// exeSuffix is what the platform appends to the name of a program file.
const exeSuffix = ""

// processAlive cannot be answered portably here; saying yes keeps the sweep from
// removing a directory that may be in use.
func processAlive(pid int) bool { return true }

// Interruptible prepares a command so that Interrupt can reach its process.
func Interruptible(*exec.Cmd) {}

// Interrupt has no gentle form here.
func Interrupt(p *os.Process) error { return p.Kill() }
