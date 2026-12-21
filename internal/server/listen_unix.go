//go:build !windows

package server

import (
	"errors"
	"syscall"
)

// addressInUse reports whether listening failed because the address is taken.
func addressInUse(err error) bool { return errors.Is(err, syscall.EADDRINUSE) }

// listenDenied reports whether listening failed because the system does not let this
// user have the address.
func listenDenied(err error) bool { return errors.Is(err, syscall.EACCES) }
