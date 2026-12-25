//go:build !windows

package main

import (
	"os"
	"os/exec"
)

// createForMe makes a new file that nobody else can read.
func createForMe(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
}

// hide keeps a terminal from showing what is typed, until show is called.
func hide(in *os.File) (show func(), err error) {
	info, err := in.Stat()
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeCharDevice == 0 {
		return func() {}, nil
	}
	stty := func(arg string) error {
		cmd := exec.Command("stty", arg)
		cmd.Stdin = in
		return cmd.Run()
	}
	if err := stty("-echo"); err != nil {
		return nil, err
	}
	return func() { stty("echo") }, nil
}
