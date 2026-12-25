//go:build windows

package project

import (
	"syscall"
	"unsafe"
)

// isTerminal asks Windows for the console mode of the handle; only a console has one.
// That covers cmd, PowerShell and Windows Terminal. A terminal that is no console, such
// as the window Git Bash opens, hands the program a pipe: a person there is taken for
// an agent unless the environment says who it is.
func isTerminal(fd uintptr) bool {
	var mode uint32
	return syscall.GetConsoleMode(syscall.Handle(fd), &mode) == nil
}

// screen asks the console to follow escape sequences, which it has done on request since
// Windows 10 of 2016; Windows Terminal does it anyway. An older one refuses, and is given
// plain text. The setting is the window's and not this program's, and other programs set it
// too and leave it on.
func screen(fd uintptr) int {
	var mode uint32
	if syscall.GetConsoleMode(syscall.Handle(fd), &mode) != nil {
		return 0
	}
	const follow = 0x4 // ENABLE_VIRTUAL_TERMINAL_PROCESSING
	if mode&follow == 0 {
		if ok, _, _ := setConsoleMode.Call(fd, uintptr(mode|follow)); ok == 0 {
			return 0
		}
	}
	// CONSOLE_SCREEN_BUFFER_INFO: the size, the cursor, the attributes, the window as left, top,
	// right and bottom, and the largest window.
	var info [11]int16
	if ok, _, _ := consoleInfo.Call(fd, uintptr(unsafe.Pointer(&info))); ok == 0 {
		return 80
	}
	return int(info[7]) - int(info[5]) + 1
}

// Called by name: golang.org/x/sys/windows would do it, and brings the network with it, which
// this package keeps out (imports_test.go in test/scenario).
var (
	kernel32       = syscall.NewLazyDLL("kernel32.dll")
	setConsoleMode = kernel32.NewProc("SetConsoleMode")
	consoleInfo    = kernel32.NewProc("GetConsoleScreenBufferInfo")
)
