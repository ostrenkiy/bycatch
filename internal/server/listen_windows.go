//go:build windows

package server

import (
	"errors"
	"syscall"
)

// Windows reports socket errors under codes of its own; the names the syscall package
// has in common with Unix are placeholders there and never match one.
const (
	wsaeacces     = syscall.Errno(10013)
	wsaeaddrinuse = syscall.Errno(10048)
)

// addressInUse reports whether listening failed because the address is taken.
func addressInUse(err error) bool { return errors.Is(err, wsaeaddrinuse) }

// listenDenied reports whether listening failed because the system does not let this
// user have the address. Windows answers so for a port another program has reserved.
func listenDenied(err error) bool { return errors.Is(err, wsaeacces) }
