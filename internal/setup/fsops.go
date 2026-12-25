package setup

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
)

// init changes several files, and the harness sandboxes protect some of them and not
// others. A run that wrote the unprotected half and then failed would leave a repository
// that looks set up and is not. So every change is prepared first and made visible last,
// and a failure in the middle of that last step puts back what was already moved.
//
// What is put back is the file itself and not a copy of it. A file that is replaced or
// deleted is first given a spare name beside it, and that name is moved back if the run
// fails, so the file is then the one it was, with its other names if it had any (hard
// links) and with everything else a file has besides its bytes. The spare names go once
// every step has been made. Where a file cannot be given a second name, because the file
// system has no hard links or the system forbids one to this file, the old bytes are
// written back as a new file, which is the same to every reader of that one name; if the
// file had other names, the error says that they are a file of their own now.
//
// All paths go through an os.Root opened on the repository, so nothing here can reach a
// file outside it. Planning has already decided which paths may be touched at all
// (links.go); what arrives here are paths without a symbolic link in them, and every step
// checks that this is still so before it writes, renames or deletes. A rename replaces
// whatever stands at its destination, a link included, and that must never happen by
// accident.

// change is one file to write or to delete.
type change struct {
	path    string      // where the bytes live: relative to the repository root, slash separated, no link on it
	existed bool        // there is a file now
	old     []byte      // its content, for putting it back
	mode    fs.FileMode // its permission bits, which a rewrite keeps
	content []byte      // what to write; unused when remove is set
	remove  bool
	names   int // how many names the file has, when that is more than one
}

// fileError is a file operation that failed, named the way init reports paths.
type fileError struct {
	op     string // "read", "write" or "remove"
	path   string
	err    error
	left   []string // files changed before the failure that could not be put back
	parted []string // files put back as new files, which parted them from their other names
}

var (
	// errIsDirectory is a directory standing where a file is expected.
	errIsDirectory = errors.New("is a directory")
	// errNotRegular is something that is neither a file nor a directory, such as a pipe,
	// standing where a file is expected.
	errNotRegular = errors.New("is not a regular file")
	// errLinked is a symbolic link on a path that had none when the run was planned.
	errLinked = errors.New("a symbolic link stands on the path now, and nothing is written through one")
	// errTooLarge is a file of more bytes than init reads of any file.
	errTooLarge = fmt.Errorf("is larger than %d MiB, more than a file there ever holds", maxFileSize>>20)
	// errGrowsTooLarge is a file that init's part would take beyond that size.
	errGrowsTooLarge = fmt.Errorf("would grow beyond %d MiB, more than a file there ever holds", maxFileSize>>20)
)

// renameFile makes a prepared file visible under its real name. It is a variable so that
// a test can make it fail part-way through a run.
var renameFile = func(root *os.Root, from, to string) error { return root.Rename(from, to) }

// removeFile deletes a file that the run takes out, and linkFile gives a file a second
// name. They are variables for the same reason.
var (
	removeFile = func(root *os.Root, name string) error { return root.Remove(name) }
	linkFile   = func(root *os.Root, name, second string) error { return root.Link(name, second) }
)

func native(p string) string { return filepath.FromSlash(p) }

// tx carries one set of changes out.
type tx struct {
	root    *os.Root
	changes []change
	temps   []string // temps[i] holds the new content of changes[i] until it is renamed
	kept    []string // kept[i] is the spare name of the file that changes[i] replaced or deleted
	parted  []string // files that undo could only put back as new files, away from their other names
	dirs    []string // directories this run created, parents first
	stays   []string // directories that prune leaves, also when they are empty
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
	t.kept = make([]string, len(t.changes))
	for i, c := range t.changes {
		op := "write"
		if c.remove {
			op = "remove"
		}
		err := t.plain(c.path)
		if err == nil && c.existed {
			t.kept[i] = t.keep(c.path)
		}
		switch {
		case err != nil:
		case c.remove:
			// Gone already is what was wanted.
			if err = removeFile(t.root, native(c.path)); errors.Is(err, fs.ErrNotExist) {
				err = nil
			}
		default:
			if err = renameFile(t.root, native(t.temps[i]), native(c.path)); err == nil {
				t.temps[i] = ""
			}
		}
		if err != nil {
			// The step was not made, so the file is still under its own name.
			t.drop(i)
			left := t.undo(i)
			t.abort()
			return &fileError{op: op, path: c.path, err: err, left: left, parted: t.parted}
		}
	}
	for i := range t.changes {
		t.drop(i)
	}
	for _, c := range t.changes {
		if c.remove {
			t.prune(c.path)
		}
	}
	return nil
}

// keep gives the file at p a spare name beside it and returns that name, or "" when the
// file cannot have one. The name is new: a link is never made over something that is
// there.
func (t *tx) keep(p string) string {
	for attempt := 0; attempt < 5; attempt++ {
		var salt [4]byte
		rand.Read(salt[:])
		spare := path.Join(path.Dir(p), "."+path.Base(p)+".old-"+hex.EncodeToString(salt[:]))
		err := linkFile(t.root, native(p), native(spare))
		if err == nil {
			return spare
		}
		if !errors.Is(err, fs.ErrExist) {
			break
		}
	}
	return ""
}

// drop takes the spare name of change i away again.
func (t *tx) drop(i int) {
	if t.kept[i] != "" {
		t.discard(t.kept[i])
		t.kept[i] = ""
	}
}

// abort removes the temporary files and the directories this run created. It takes away
// only what is still what the run made: where something else has since put a link in the
// place of a directory, the link is not ours to remove, and nothing is deleted through it.
func (t *tx) abort() {
	for i, tmp := range t.temps {
		if tmp != "" {
			t.discard(tmp)
			t.temps[i] = ""
		}
	}
	// Remove fails, harmlessly, on a directory that something else has put a file into.
	for i := len(t.dirs) - 1; i >= 0; i-- {
		if info, err := t.root.Lstat(native(t.dirs[i])); err == nil && info.IsDir() {
			t.root.Remove(native(t.dirs[i]))
		}
	}
	t.dirs = nil
}

// discard deletes a file this run created, unless a link has appeared on its path.
func (t *tx) discard(p string) error {
	if err := t.plain(p); err != nil {
		return err
	}
	if err := t.root.Remove(native(p)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// undo puts the first n changes back, newest first, and returns the paths it could not
// restore.
func (t *tx) undo(n int) (left []string) {
	for i := n - 1; i >= 0; i-- {
		c := t.changes[i]
		var err error
		if c.existed {
			err = t.restore(i)
		} else {
			err = t.discard(c.path)
		}
		if err != nil {
			left = append(left, c.path)
		}
	}
	return left
}

// restore puts the file of change i back: the file itself, from its spare name, or else
// its bytes in a new file.
func (t *tx) restore(i int) error {
	c := t.changes[i]
	if spare := t.kept[i]; spare != "" {
		err := t.plain(c.path)
		if err == nil {
			err = t.root.Rename(native(spare), native(c.path))
		}
		if err == nil {
			t.kept[i] = ""
			return nil
		}
		t.drop(i)
	}
	tmp, err := t.writeTemp(change{path: c.path, existed: true, mode: c.mode, content: c.old})
	if err != nil {
		return err
	}
	err = t.plain(c.path)
	if err == nil {
		err = t.root.Rename(native(tmp), native(c.path))
	}
	switch {
	case err != nil:
		t.discard(tmp)
	case c.names > 1:
		t.parted = append(t.parted, c.path)
	}
	return err
}

// plain checks, just before a path is renamed onto or deleted, that it is still what
// planning saw: a regular file or nothing at all, in directories that are directories. A
// rename would replace a symbolic link standing there with a plain file, and a delete
// would take the link away; neither is ever meant.
func (t *tx) plain(p string) error {
	if dir := path.Dir(p); dir != "." {
		parts := strings.Split(dir, "/")
		for i := range parts {
			sub := strings.Join(parts[:i+1], "/")
			info, err := t.root.Lstat(native(sub))
			switch {
			case errors.Is(err, fs.ErrNotExist):
				return nil // nothing there, so nothing at p either
			case err != nil:
				return err
			case info.Mode()&fs.ModeSymlink != 0:
				return &fs.PathError{Op: "write", Path: sub, Err: errLinked}
			case !info.IsDir():
				return &fs.PathError{Op: "write", Path: sub, Err: errNotDir}
			}
		}
	}
	info, err := t.root.Lstat(native(p))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return err
	case info.Mode()&fs.ModeSymlink != 0:
		return &fs.PathError{Op: "write", Path: p, Err: errLinked}
	case info.IsDir():
		return &fs.PathError{Op: "write", Path: p, Err: errIsDirectory}
	case !info.Mode().IsRegular():
		return &fs.PathError{Op: "write", Path: p, Err: errNotRegular}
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
			t.discard(tmp)
			return "", err
		}
		return tmp, nil
	}
}

// mkdirs creates dir and its missing parents, and remembers which ones it created so
// that abort can take exactly those away. A directory that is there has to be a real one:
// a symbolic link to a directory is not gone through.
func (t *tx) mkdirs(dir string) error {
	if dir == "." {
		return nil
	}
	parts := strings.Split(dir, "/")
	for i := range parts {
		p := strings.Join(parts[:i+1], "/")
		info, err := t.root.Lstat(native(p))
		switch {
		case err == nil && info.IsDir():
			continue
		case err == nil && info.Mode()&fs.ModeSymlink != 0:
			return &fs.PathError{Op: "mkdir", Path: p, Err: errLinked}
		case err == nil:
			return &fs.PathError{Op: "mkdir", Path: p, Err: errNotDir}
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
// so does a symbolic link to a directory, and what t.stays names.
func (t *tx) prune(p string) {
	for dir := path.Dir(p); dir != "." && !slices.Contains(t.stays, dir); dir = path.Dir(dir) {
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
	for _, target := range []error{errIsDirectory, errNotRegular, errTooLarge, errGrowsTooLarge, syscall.EISDIR, syscall.ENOTDIR, syscall.ENOTEMPTY, syscall.EEXIST} {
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
