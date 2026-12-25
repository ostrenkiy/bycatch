//go:build !(darwin || dragonfly || freebsd || linux || netbsd || openbsd || windows)

package project

// isTerminal has no portable answer elsewhere. The binary ships for Linux, macOS and
// Windows; on any other system a caller is taken for an agent unless the environment
// says who it is.
func isTerminal(fd uintptr) bool { return false }

func screen(fd uintptr) int { return 0 }
