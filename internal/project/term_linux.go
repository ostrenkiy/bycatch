//go:build linux

package project

import "golang.org/x/sys/unix"

// isTerminal asks the kernel for the descriptor's terminal settings; only a terminal
// has any.
func isTerminal(fd uintptr) bool {
	_, err := unix.IoctlGetTermios(int(fd), unix.TCGETS)
	return err == nil
}
