//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd

package project

import "golang.org/x/sys/unix"

// screen is the width of the terminal, or 80 where it does not say one.
func screen(fd uintptr) int {
	size, err := unix.IoctlGetWinsize(int(fd), unix.TIOCGWINSZ)
	if err != nil || size.Col == 0 {
		return 80
	}
	return int(size.Col)
}
