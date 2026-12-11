//go:build !unix

package setup

import "io/fs"

// names is how many names a file has in the file system. This system does not hand the
// count over with the rest of what it says about a file, so it is taken to be one.
func names(fs.FileInfo) int { return 1 }
