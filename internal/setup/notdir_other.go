//go:build !windows

package setup

import "syscall"

// errNotDir is what init reports when a file stands where one of a path's directories
// belongs.
var errNotDir error = syscall.ENOTDIR
