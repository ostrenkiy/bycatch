//go:build !windows

package main

import (
	"os"
	"os/exec"
)

// onlyMe has nothing to do here: the mode of the file says it.
func onlyMe(string) error { return nil }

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
