//go:build windows

package setup

import "syscall"

// errNotDir is what init reports when a file stands where one of a path's directories
// belongs. Windows has no number of its own for that: syscall.ENOTDIR is the number for
// a path that cannot be found, and its text says so, which would hide from the person
// reading the report that a file is in the way. This error keeps the words and still
// counts as syscall.ENOTDIR for the checks that look for it.
var errNotDir error = notDirError{}

type notDirError struct{}

func (notDirError) Error() string { return "not a directory" }

func (notDirError) Is(target error) bool { return target == syscall.ENOTDIR }
