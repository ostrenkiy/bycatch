package project

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ostrenkiy/bycatch/internal/brand"
)

// A path says where a repository is and not which one it is. When an attached repository
// is deleted and another one is made or cloned at its path, the path is still on the
// record. So a repository gets a mark when it is attached: a random id in a file of its
// git directory, which git leaves alone and no clone brings along. The id is kept next to
// the record as well, and the repository at an attached path is let in only while it
// holds that id.
//
// The marks on record are a file of their own, because an older version takes every line
// of the record for a path. A path without one is let in as before and marked by the
// first command that can. That leaves two cases in which the path alone decides: a
// repository whose git directory cannot be written, as in some sandboxes, and a directory
// whose identity is not a git directory (outside git, or a submodule), where a file would
// lie among the user's own.

// marksFile is the name of the marks on record, in the directory of the store. Each line
// is an id, a space and the identity of the repository; the last line for one counts.
const marksFile = "attached-ids"

func marksPath(dataDir, name string) string {
	return filepath.Join(StoreDir(dataDir, name), marksFile)
}

// markPath is the file that holds a repository's own mark.
func markPath(root string) string {
	return brand.Settled(filepath.Join(root, brand.Name+"-id"), filepath.Join(root, brand.Former+"-id"))
}

// markBytes is how many random bytes an id is made of.
const markBytes = 16

// readMark returns the mark a repository holds, or "" when it holds none.
func readMark(root string) string {
	line, ok := readGitLine(markPath(root))
	if raw, err := hex.DecodeString(line); !ok || err != nil || len(raw) != markBytes {
		return ""
	}
	return line
}

// errNoGitDir is an identity that is not a git directory, which gets no mark.
var errNoGitDir = errors.New("it is not a git directory")

// ensureMark returns the mark of a repository and gives it one when it has none.
func ensureMark(root string) (string, error) {
	if mark := readMark(root); mark != "" {
		return mark, nil
	}
	if _, err := os.Lstat(filepath.Join(root, "HEAD")); err != nil {
		return "", errNoGitDir
	}
	raw := make([]byte, markBytes)
	rand.Read(raw) // it never fails
	mark, path := hex.EncodeToString(raw), markPath(root)
	for try := 0; ; try++ {
		// Only the process that creates the file writes it, and it follows no link.
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err == nil {
			_, err = f.WriteString(mark + "\n")
			if cerr := f.Close(); err == nil {
				err = cerr
			}
			if err != nil {
				os.Remove(path)
				return "", err
			}
			return mark, nil
		}
		if !errors.Is(err, fs.ErrExist) || try > 0 {
			return "", err
		}
		// Another command may be writing it at this moment. What still holds no id after
		// that was left by one that was cut off, and is replaced.
		for wait := 0; wait < 50; wait++ {
			if other := readMark(root); other != "" {
				return other, nil
			}
			if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
				break
			}
			time.Sleep(2 * time.Millisecond)
		}
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
	}
}

// recordedMark returns the mark on record for a repository, or "" when there is none.
func recordedMark(dataDir, name, root string) (string, error) {
	lines, _, err := readAttached(marksPath(dataDir, name))
	if err != nil {
		return "", err
	}
	for i := len(lines) - 1; i >= 0; i-- {
		if mark, path, ok := strings.Cut(lines[i], " "); ok && sameRoot(path, root) {
			return mark, nil
		}
	}
	return "", nil
}

// recordMark marks a repository, if it is not marked, and puts the mark on record.
func recordMark(dataDir, name, root string) error {
	mark, err := ensureMark(root)
	if err != nil {
		return err
	}
	if was, err := recordedMark(dataDir, name, root); err != nil || was == mark {
		return err
	}
	return appendLine(marksPath(dataDir, name), mark+" "+root)
}

// holdsMark reports whether the repository at an attached path is the one that was
// attached, as far as the record can tell. marked is false when it cannot, because no
// mark is on record.
func holdsMark(dataDir, name, root string) (same, marked bool, err error) {
	mark, err := recordedMark(dataDir, name, root)
	if err != nil || mark == "" {
		return err == nil, false, err
	}
	return readMark(root) == mark, true, nil
}

// unmark takes the mark out of a repository, unless a backlog in the data directory still
// goes by it or that cannot be told.
func unmark(dataDir, root string) {
	mark := readMark(root)
	stores, err := os.ReadDir(dataDir)
	if mark == "" || err != nil {
		return
	}
	for _, store := range stores {
		lines, _, err := readAttached(marksPath(dataDir, store.Name()))
		if err != nil {
			return
		}
		for _, line := range lines {
			if strings.HasPrefix(line, mark+" ") {
				return
			}
		}
	}
	_ = os.Remove(markPath(root))
}
