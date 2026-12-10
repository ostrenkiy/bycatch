//go:build !unix

package tqtest

import "os"

// processAlive cannot be answered portably here; saying yes keeps the sweep from
// removing a directory that may be in use.
func processAlive(pid int) bool { return true }

// interrupt has no gentle form here.
func interrupt(p *os.Process) error { return p.Kill() }
