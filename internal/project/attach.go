package project

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/ostrenkiy/tq/internal/api"
	"github.com/ostrenkiy/tq/internal/brand"
)

// A backlog remembers which repositories it belongs to.
//
// The project file is committed and its name is no secret, so a repository that someone
// else wrote can carry the name of one of the user's own backlogs. Cloned and opened in
// a session, it would have that backlog printed into the session by the start hook and
// read and written by the session's commands, without anyone doing anything unusual.
// The name therefore selects a store only for a repository the store knows: next to the
// database lies a record of the repositories attached to it, and a command is let
// through when its repository (RepoRoot) is on the record, or when it is the command
// that creates the backlog. Attaching another clone is a person's step: `init`, which
// no harness is set up to run by itself. The variable that names a project is held to
// the same rule inside a git repository (AdmitNamed).
//
// This is a rule of the local store. A server lets in whoever holds its token, and its
// data directory needs no records.

// attachedFile is the name of the record, in the directory of the store.
const attachedFile = "attached"

// maxAttachedBytes bounds what is read of a record: far more than the worktrees and
// clones of a repository on one machine come to.
const maxAttachedBytes = 1 << 20

// AttachedPath returns the record of one project: <data dir>/<project>/attached, a text
// file with the identity of one attached repository (RepoRoot) on each line. It is
// created with the directory around it, readable by the user alone, appended to by
// Attach and rewritten only by Detach.
func AttachedPath(dataDir, name string) string {
	return filepath.Join(StoreDir(dataDir, name), attachedFile)
}

// Attached returns the repositories on a project's record, in the order they were
// attached. A project without a record has none.
func Attached(dataDir, name string) ([]string, error) {
	roots, _, err := readAttached(AttachedPath(dataDir, name))
	return roots, err
}

// Attach puts a repository on a project's record and reports whether that changed the
// record. It creates the directory of the store, private to the user, when it is not
// there yet. Any number of processes may attach at once: each adds its line with one
// append, and a line that is there twice says the same as once.
func Attach(dataDir, name, root string) (added bool, err error) {
	if err := checkRoot(root); err != nil {
		return false, err
	}
	dir := StoreDir(dataDir, name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return false, api.Errorf(api.CodeInternal, "cannot create the directory of the store, %s: %v", dir, reason(err)).
			Hint("set %s to a directory that can be written", EnvDataDir)
	}
	path := AttachedPath(dataDir, name)
	roots, whole, err := readAttached(path)
	if err != nil {
		return false, err
	}
	if onRecord(roots, root) {
		return false, nil
	}
	line := root + "\n"
	if !whole {
		// The last line was left without its end, by hand: this one starts a new line.
		line = "\n" + line
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err == nil {
		_, err = f.WriteString(line)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
	}
	if err != nil {
		return false, recordFailure("written", path, err)
	}
	return true, nil
}

// Detach takes a repository off a project's record and reports whether it was on it.
// The record is rewritten whole, beside itself, and put in place by a rename; a record
// that is not there is left that way. The store is not touched.
func Detach(dataDir, name, root string) (removed bool, err error) {
	path := AttachedPath(dataDir, name)
	roots, _, err := readAttached(path)
	if err != nil {
		return false, err
	}
	var kept strings.Builder
	for _, r := range roots {
		if sameRoot(r, root) {
			removed = true
			continue
		}
		kept.WriteString(r + "\n")
	}
	if !removed {
		return false, nil
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), attachedFile+".*")
	if err != nil {
		return false, recordFailure("rewritten", path, err)
	}
	_, err = tmp.WriteString(kept.String())
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		os.Remove(tmp.Name())
		return false, recordFailure("rewritten", path, err)
	}
	return true, nil
}

// Admit decides whether a command may use a project's local store. file is the project
// file that named the project. A caller who named the project through the environment
// is AdmitNamed's, and one who uses a server is not asked.
//
//   - The repository is on the record: go on.
//   - Nothing is there, neither a database nor a record that names a repository: this
//     command creates the backlog, and the backlog belongs to the repository that
//     created it. The repository goes on the record.
//   - Otherwise the command is refused. A record that names other repositories says
//     whose the backlog is, whether or not the database is there yet. A database
//     without a record says nothing, and nothing is taken to mean this repository: a
//     store from before backlogs kept a record, or one that was copied here, is
//     attached by a person, once.
//
// It runs before the store is opened and opens nothing itself.
func Admit(dataDir, name, file string) error {
	dir := filepath.Dir(file)
	root, err := RepoRoot(dir)
	if err != nil {
		return err
	}
	init := "`" + brand.Cmd("init") + "` in " + showPath(dir)
	own := fmt.Sprintf("to give this repository a backlog of its own instead, change the project line in %s by hand to a new name, then run %s", showPath(file), init)
	return admit(dataDir, name, root, func(recorded bool) error {
		if !recorded {
			return api.Errorf(api.CodeRefused, "backlog %s on this machine has no record of its repositories yet, so this one is not attached to it", name).
				Hint("if this is the backlog's repository, a person attaches it by running %s once", init).
				Hint("%s", own)
		}
		return api.Errorf(api.CodeRefused, "backlog %s on this machine belongs to another repository, and this one has not been attached to it", name).
			Hint("if this is another clone of that repository, a person attaches it by running %s", init).
			Hint("%s", own)
	})
}

// AdmitNamed is Admit for a caller who named the project through the environment
// (EnvProject) and runs in dir.
//
// Outside any git repository the variable is the caller's own word and nothing is
// asked: a script, a scheduled job, a person looking in from elsewhere. Inside one it
// is not enough. What a harness puts into the environment of a session can come from
// the settings a repository commits, so a clone could name somebody's backlog there as
// well as in its project file. The repository the command runs in is therefore held to
// the record of the backlog the variable names, by the same rules.
func AdmitNamed(dataDir, name, dir string) error {
	root, inside, err := RepoAbove(dir)
	if err != nil || !inside {
		return err
	}
	return admit(dataDir, name, root, func(recorded bool) error {
		if !recorded {
			return api.Errorf(api.CodeRefused, "backlog %s on this machine, which %s names, has no record of its repositories yet, so this repository is not attached to it", name, EnvProject).
				Hint("a person attaches the backlog's repository by running `%s` once there, with %s unset", brand.Cmd("init"), EnvProject).
				Hint("or run the command from a directory outside any git repository: there %s is not checked", EnvProject)
		}
		return api.Errorf(api.CodeRefused, "%s names backlog %s, and this repository is not attached to it", EnvProject, name).
			Hint("run the command from a directory outside any git repository: there %s is not checked", EnvProject).
			Hint("or run it in a repository the backlog is attached to")
	})
}

// admitBetween runs in admit after the record was read and before the store is looked for.
// It does nothing; a test puts another command there.
var admitBetween = func() {}

// admit applies the rules to one repository. refuse makes the error; recorded says
// whether the record names any repository at all.
func admit(dataDir, name, root string, refuse func(recorded bool) error) error {
	roots, _, err := readAttached(AttachedPath(dataDir, name))
	if err != nil {
		return err
	}
	if onRecord(roots, root) {
		return nil
	}
	if len(roots) > 0 {
		return refuse(true)
	}
	admitBetween()
	if _, err := os.Lstat(StorePath(dataDir, name)); errors.Is(err, fs.ErrNotExist) {
		_, err := Attach(dataDir, name, root)
		return err
	}
	// The store is there and the record named nobody. Another first command may have made
	// both since the record was read: it writes the record before the store, so a record
	// that goes with this store is there by now.
	if roots, _, err = readAttached(AttachedPath(dataDir, name)); err != nil {
		return err
	}
	if onRecord(roots, root) {
		return nil
	}
	return refuse(len(roots) > 0)
}

// OnRecord reports whether a repository is one of roots, the repositories of a record
// as Attached returns them.
func OnRecord(roots []string, root string) bool { return onRecord(roots, root) }

// onRecord reports whether a repository is one of roots.
func onRecord(roots []string, root string) bool {
	for _, r := range roots {
		if r == root {
			return true
		}
	}
	// Not under this spelling. A file system that ignores case, or keeps names in more
	// than one normal form, has several real paths for one directory.
	for _, r := range roots {
		if sameRoot(r, root) {
			return true
		}
	}
	return false
}

// sameRoot reports whether two identities name one directory.
func sameRoot(a, b string) bool {
	if a == b {
		return true
	}
	ia, errA := os.Stat(a)
	ib, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(ia, ib)
}

// readAttached reads a record: the lines that hold something, and whether the file's
// last line has its end (true for an empty or missing file). What is read is a regular
// file of bounded size, as with every other file a command reads before it starts.
func readAttached(path string) (roots []string, whole bool, err error) {
	info, err := os.Stat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, true, nil
	case err != nil:
		return nil, false, recordFailure("read", path, err)
	case !info.Mode().IsRegular():
		return nil, false, recordFailure("read", path, errors.New("it is not a regular file"))
	}
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, true, nil
		}
		return nil, false, recordFailure("read", path, err)
	}
	defer f.Close()
	data, over, err := readAtMost(f, maxAttachedBytes)
	switch {
	case err != nil:
		return nil, false, recordFailure("read", path, err)
	case over:
		return nil, false, recordFailure("read", path, errors.New("it is larger than such a record can be"))
	}
	for _, line := range strings.Split(string(data), "\n") {
		if line != "" {
			roots = append(roots, line)
		}
	}
	return roots, len(data) == 0 || data[len(data)-1] == '\n', nil
}

// recordFailure is the error for a record that could not be read or written. A command
// that cannot tell whether its repository is attached does not go on as if it were.
func recordFailure(done, path string, err error) error {
	return api.Errorf(api.CodeInternal, "the record of the repositories this backlog belongs to, %s, cannot be %s: %v", showPath(path), done, reason(err)).
		Hint("look at the file: it is text, with the path of one attached repository on each line, and belongs to the user who runs the command")
}
