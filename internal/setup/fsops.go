package setup

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"
)

// init changes several files, and the harness sandboxes protect some of them and not
// others. A run that wrote the unprotected half and then failed would leave a repository
// that looks set up and is not. So every change is prepared first and made visible last,
// and a failure in the middle of that last step puts back what was already moved.
//
// All paths go through an os.Root opened on the repository: a symbolic link that leads
// out of the repository is an error, not a way to write somewhere else.

// change is one file to write or to delete.
type change struct {
	path    string      // relative to the repository root, slash separated
	existed bool        // there is a file now
	old     []byte      // its content, for putting it back
	mode    fs.FileMode // its permission bits, which a rewrite keeps
	content []byte      // what to write; unused when remove is set
	remove  bool
	link    string // for the removal of a symbolic link: its target, for putting it back
}

// fileError is a file operation that failed, named the way init reports paths.
type fileError struct {
	op   string // "read", "write" or "remove"
	path string
	err  error
	left []string // files changed before the failure that could not be put back
}

var (
	// errIsDirectory is a directory standing where a file is expected.
	errIsDirectory = errors.New("is a directory")
	// errEscapes is a symbolic link that points out of the repository.
	errEscapes = errors.New("the link leads out of the repository")
	// errLinkLoop is a chain of symbolic links that does not end.
	errLinkLoop = errors.New("too many symbolic links")
	// errLinkUnclear is a symbolic link whose target cannot be named with certainty.
	errLinkUnclear = errors.New("the symbolic link passes through a directory that is missing or is itself a link")
)

// renameFile makes a prepared file visible under its real name. It is a variable so that
// a test can make it fail part-way through a run.
var renameFile = func(root *os.Root, from, to string) error { return root.Rename(from, to) }

func native(p string) string { return filepath.FromSlash(p) }

// tx carries one set of changes out.
type tx struct {
	root    *os.Root
	changes []change
	temps   []string // temps[i] holds the new content of changes[i] until it is renamed
	dirs    []string // directories this run created, parents first
}

// stage creates the directories and writes every new file under a temporary name beside
// its target. Nothing that a reader looks at has changed when it returns. If it fails it
// takes away what it created.
func (t *tx) stage() *fileError {
	t.temps = make([]string, len(t.changes))
	for i, c := range t.changes {
		if c.remove {
			continue
		}
		tmp, err := t.writeTemp(c)
		if err != nil {
			t.abort()
			return &fileError{op: "write", path: c.path, err: err}
		}
		t.temps[i] = tmp
	}
	return nil
}

// finish renames the prepared files into place and deletes the files to be removed, then
// removes directories the deletions left empty. If a step fails, the steps before it are
// undone.
func (t *tx) finish() *fileError {
	for i, c := range t.changes {
		op, err := "write", error(nil)
		if c.remove {
			op, err = "remove", t.root.Remove(native(c.path))
			// Two paths can name one file, when a team links one harness's skill
			// directory to the other's. Gone is what was wanted.
			if errors.Is(err, fs.ErrNotExist) {
				err = nil
			}
		} else if err = renameFile(t.root, native(t.temps[i]), native(c.path)); err == nil {
			t.temps[i] = ""
		}
		if err != nil {
			left := t.undo(i)
			t.abort()
			return &fileError{op: op, path: c.path, err: err, left: left}
		}
	}
	for _, c := range t.changes {
		if c.remove {
			t.prune(c.path)
		}
	}
	return nil
}

// abort removes the temporary files and the directories this run created.
func (t *tx) abort() {
	for i, tmp := range t.temps {
		if tmp != "" {
			t.root.Remove(native(tmp))
			t.temps[i] = ""
		}
	}
	// Remove fails, harmlessly, on a directory that something else has put a file into.
	for i := len(t.dirs) - 1; i >= 0; i-- {
		t.root.Remove(native(t.dirs[i]))
	}
	t.dirs = nil
}

// undo puts the first n changes back, newest first, and returns the paths it could not
// restore.
func (t *tx) undo(n int) (left []string) {
	for i := n - 1; i >= 0; i-- {
		c := t.changes[i]
		var err error
		switch {
		case c.remove && c.link != "":
			err = t.root.Symlink(c.link, native(c.path))
		case c.existed:
			err = t.restore(c)
		default:
			if err = t.root.Remove(native(c.path)); errors.Is(err, fs.ErrNotExist) {
				err = nil
			}
		}
		if err != nil {
			left = append(left, c.path)
		}
	}
	return left
}

func (t *tx) restore(c change) error {
	tmp, err := t.writeTemp(change{path: c.path, existed: true, mode: c.mode, content: c.old})
	if err != nil {
		return err
	}
	if err := t.root.Rename(native(tmp), native(c.path)); err != nil {
		t.root.Remove(native(tmp))
		return err
	}
	return nil
}

// writeTemp writes a change's content to a new file next to its target and returns that
// file's path. The same directory means the same filesystem, so the rename that follows
// replaces the target in one step and a reader never sees half a file.
func (t *tx) writeTemp(c change) (string, error) {
	dir := path.Dir(c.path)
	if err := t.mkdirs(dir); err != nil {
		return "", err
	}
	mode := fs.FileMode(0o644)
	if c.existed {
		mode = c.mode.Perm()
	}
	for attempt := 0; ; attempt++ {
		var salt [4]byte
		rand.Read(salt[:])
		tmp := path.Join(dir, "."+path.Base(c.path)+".tmp-"+hex.EncodeToString(salt[:]))
		f, err := t.root.OpenFile(native(tmp), os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
		if errors.Is(err, fs.ErrExist) && attempt < 4 {
			continue
		}
		if err != nil {
			return "", err
		}
		_, err = f.Write(c.content)
		if err == nil && c.existed {
			// The umask shaped the mode at creation; a file that existed keeps its own.
			err = f.Chmod(mode)
		}
		if err == nil {
			err = f.Sync()
		}
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			t.root.Remove(native(tmp))
			return "", err
		}
		return tmp, nil
	}
}

// mkdirs creates dir and its missing parents, and remembers which ones it created so
// that abort can take exactly those away.
func (t *tx) mkdirs(dir string) error {
	if dir == "." {
		return nil
	}
	parts := strings.Split(dir, "/")
	for i := range parts {
		p := strings.Join(parts[:i+1], "/")
		info, err := t.root.Stat(native(p))
		switch {
		case err == nil && info.IsDir():
			continue
		case err == nil:
			return &fs.PathError{Op: "mkdir", Path: p, Err: syscall.ENOTDIR}
		case !errors.Is(err, fs.ErrNotExist):
			return err
		}
		if err := t.root.Mkdir(native(p), 0o755); err != nil {
			return err
		}
		t.dirs = append(t.dirs, p)
	}
	return nil
}

// prune removes the directories above a deleted file for as long as they are empty: the
// directories init made for its own files. A directory that holds anything else stays,
// and so does a symbolic link to a directory.
func (t *tx) prune(p string) {
	for dir := path.Dir(p); dir != "."; dir = path.Dir(dir) {
		info, err := t.root.Lstat(native(dir))
		if err != nil || !info.IsDir() {
			return
		}
		if t.root.Remove(native(dir)) != nil {
			return
		}
	}
}

// denied reports whether err is the operating system refusing a write: missing
// permission, or a read-only mount, which is how some sandboxes present a protected path.
func denied(err error) bool {
	return errors.Is(err, fs.ErrPermission) || errors.Is(err, syscall.EROFS)
}

// inTheWay reports whether err means that something of the wrong kind occupies a path:
// a directory where a file belongs, or a file where a directory does.
func inTheWay(err error) bool {
	for _, target := range []error{errIsDirectory, syscall.EISDIR, syscall.ENOTDIR, syscall.ENOTEMPTY, syscall.EEXIST} {
		if errors.Is(err, target) {
			return true
		}
	}
	return false
}

// reason is the cause of a file error without the operation and the path, which the
// caller states in its own words.
func reason(err error) string {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err.Error()
	}
	var le *os.LinkError
	if errors.As(err, &le) {
		return le.Err.Error()
	}
	return err.Error()
}
