//go:build windows

package setup

import (
	"io/fs"
	"os"
	"syscall"
)

// names is how many names a file has in the file system: one, or more when it is hard
// linked. Where the count cannot be had it is taken to be one. Windows hands the count
// over only for an open file, so the file at name, a path under root, is opened for it.
func names(root *os.Root, name string, _ fs.FileInfo) int {
	f, err := root.Open(name)
	if err != nil {
		return 1
	}
	defer f.Close()
	var info syscall.ByHandleFileInformation
	if err := syscall.GetFileInformationByHandle(syscall.Handle(f.Fd()), &info); err != nil || info.NumberOfLinks == 0 {
		return 1
	}
	return int(info.NumberOfLinks)
}
