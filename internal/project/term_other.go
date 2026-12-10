//go:build !(darwin || dragonfly || freebsd || linux || netbsd || openbsd)

package project

// isTerminal has no portable answer elsewhere. The binary ships for Linux and macOS;
// on any other system a caller is taken for an agent unless the environment says who
// it is.
func isTerminal(fd uintptr) bool { return false }
