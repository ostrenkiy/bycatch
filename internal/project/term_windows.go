//go:build windows

package project

import "syscall"

// isTerminal asks Windows for the console mode of the handle; only a console has one.
// That covers cmd, PowerShell and Windows Terminal. A terminal that is no console, such
// as the window Git Bash opens, hands the program a pipe: a person there is taken for
// an agent unless the environment says who it is.
func isTerminal(fd uintptr) bool {
	var mode uint32
	return syscall.GetConsoleMode(syscall.Handle(fd), &mode) == nil
}
