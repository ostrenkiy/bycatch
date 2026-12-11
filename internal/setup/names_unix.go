//go:build unix

package setup

import (
	"io/fs"
	"syscall"
)

// names is how many names a file has in the file system: one, or more when it is hard
// linked. Where the count cannot be had it is taken to be one.
func names(info fs.FileInfo) int {
	if st, ok := info.Sys().(*syscall.Stat_t); ok && st.Nlink > 0 {
		return int(st.Nlink)
	}
	return 1
}
