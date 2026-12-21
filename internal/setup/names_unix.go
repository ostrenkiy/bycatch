//go:build unix

package setup

import (
	"io/fs"
	"os"
	"syscall"
)

// names is how many names a file has in the file system: one, or more when it is hard
// linked. Where the count cannot be had it is taken to be one. The system hands the
// count over with the rest of what it says about a file, so the file is not opened.
func names(_ *os.Root, _ string, info fs.FileInfo) int {
	if st, ok := info.Sys().(*syscall.Stat_t); ok && st.Nlink > 0 {
		return int(st.Nlink)
	}
	return 1
}
