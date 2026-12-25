package project

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/buffer"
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
// The repository at a path can be replaced by another one, so the record also keeps a mark
// that each attached repository holds (mark.go).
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

// IsAttached reports whether a repository is attached to a project: its path is on the
// record, and it is not known to be another repository than the one attached there.
func IsAttached(dataDir, name, root string) (bool, error) {
	roots, err := Attached(dataDir, name)
	if err != nil || !onRecord(roots, root) {
		return false, err
	}
	same, _, err := holdsMark(dataDir, name, root)
	return same, err
}

// letInFile names the repositories on the record of a project that a person put there. The first
// command to use a project here makes it its repository's own without one (admit). That is enough
// for a store on this computer, which was empty then. An inbox on a server may hold the notes of
// others, so there it takes a person's word (allowOnServer), which Attach is. The versions before
// this file did not keep who put a repository on the record, so what they let in is asked about.
const letInFile = "let-in"

func letInPath(dataDir, name string) string {
	return filepath.Join(StoreDir(dataDir, name), letInFile)
}

// Attach puts a repository on a project's record, at the word of a person, and reports whether
// that changed whom the record lists. The word also ends an earlier one that took it out.
func Attach(dataDir, name, root string) (added bool, err error) {
	if added, err = attach(dataDir, name, root); err != nil {
		return added, err
	}
	if in, err := letIn(dataDir, name, root); err != nil {
		return added, err
	} else if !in {
		if err := appendLine(letInPath(dataDir, name), root); err != nil {
			return added, recordFailure("written", letInPath(dataDir, name), err)
		}
	}
	return added, endTakenOut(dataDir, root)
}

// letIn reports whether a person's word put a repository on the record.
func letIn(dataDir, name, root string) (bool, error) {
	roots, _, err := readAttached(letInPath(dataDir, name))
	return onRecord(roots, root), err
}

// attachFirst is attach for a repository whose own command came first, and no person's word.
func attachFirst(dataDir, name, root string) error {
	// A word for a repository that was at this path before is none for this one.
	if _, err := dropLines(letInPath(dataDir, name), func(line string) bool { return sameRoot(line, root) }); err != nil {
		return err
	}
	_, err := attach(dataDir, name, root)
	return err
}

// attach puts a repository on a project's record and reports whether that changed whom
// the record lets in: a repository that took the place of an attached one is attached
// anew. It creates the directory of the store, private to the user, when it is not
// there yet. Any number of processes may attach at once: each adds its line with one
// append, and a line that is there twice says the same as once.
func attach(dataDir, name, root string) (added bool, err error) {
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
	added = !onRecord(roots, root)
	if added {
		if err := appendTo(path, root, whole); err != nil {
			return false, recordFailure("written", path, err)
		}
	}
	same, marked, err := holdsMark(dataDir, name, root)
	if err != nil {
		return added, err
	}
	// A repository that cannot be marked is attached by its path alone. Only where the
	// mark of an earlier one is on record would it stay locked out.
	if err := recordMark(dataDir, name, root); err != nil && marked && !same {
		return false, api.Errorf(api.CodeInternal, "another repository was attached at this path before, and this one, %s, cannot be marked as the one that is there now: %v", showPath(root), reason(err)).
			Hint("check that %s and the directory of %s can be written by the user who runs the command", showPath(markPath(root)), showPath(path))
	}
	return added || !same, nil
}

// appendLine adds a line to a file next to the store.
func appendLine(path, line string) error {
	_, whole, err := readAttached(path)
	if err != nil {
		return err
	}
	return appendTo(path, line, whole)
}

// appendTo is appendLine for a caller who knows whether the last line has its end.
func appendTo(path, line string, whole bool) error {
	line += "\n"
	if !whole {
		// The last line was left without its end, by hand: this one starts a new line.
		line = "\n" + line
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	_, err = f.WriteString(line)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// Detach takes a repository off a project's record and reports whether it was on it.
// The record is rewritten whole, beside itself, and put in place by a rename; a record
// that is not there is left that way. The store is not touched.
func Detach(dataDir, name, root string) (removed bool, err error) {
	removed, err = dropLines(AttachedPath(dataDir, name), func(line string) bool { return sameRoot(line, root) })
	if removed {
		_, _ = dropLines(letInPath(dataDir, name), func(line string) bool { return sameRoot(line, root) })
		// A mark that stays on record lets nobody in without the path.
		_, _ = dropLines(marksPath(dataDir, name), func(line string) bool {
			_, at, ok := strings.Cut(line, " ")
			return ok && sameRoot(at, root)
		})
		unmark(dataDir, root)
	}
	return removed, err
}

// dropLines rewrites a file next to the store without some of its lines and reports
// whether there were any.
func dropLines(path string, drop func(line string) bool) (dropped bool, err error) {
	lines, _, err := readAttached(path)
	if err != nil {
		return false, err
	}
	var kept strings.Builder
	for _, line := range lines {
		if drop(line) {
			dropped = true
			continue
		}
		kept.WriteString(line + "\n")
	}
	if !dropped {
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
//   - The repository is on the record: go on, unless it is known to be another one that
//     took the place of the one attached (mark.go).
//   - Nothing is there, neither a backlog, an inbox nor a record that names a repository: this
//     command creates the backlog, and the backlog belongs to the repository that
//     created it. The repository goes on the record.
//   - Otherwise the command is refused. A record that names other repositories says
//     whose the backlog is, whether or not the database is there yet. A database
//     without a record says nothing, and nothing is taken to mean this repository: a
//     store from before backlogs kept a record, or one that was copied here, is
//     attached by a person, once.
//
// from is the directory the command runs in. The project file above it can belong to
// another repository: a submodule or a clone under vendor/ that has no project file of its
// own finds the one of the repository around it. Such a repository is let in only when it
// is on the record itself.
//
// It runs before the store is opened and opens nothing itself.
func Admit(dataDir, name, file, from string) error {
	return admitFile(dataDir, name, file, from, false)
}

// admitFile is Admit. With look it writes nothing: a repository that would go on the record is
// let in and stays off it.
func admitFile(dataDir, name, file, from string, look bool) error {
	dir := filepath.Dir(file)
	root, err := RepoRoot(dir)
	if err != nil {
		return err
	}
	// Asked first, so that a command that is refused has not attached the outer one.
	if inner, nested, err := Nested(file, from); err != nil {
		return err
	} else if nested {
		attached, err := IsAttached(dataDir, name, inner)
		if err != nil {
			return err
		}
		if !attached {
			return api.Errorf(api.CodeRefused, "this repository lies inside another one, whose project file names backlog %s, and has not been attached to that backlog", name).
				Hint("if it is part of the same work, such as a submodule, a person attaches it by running `%s` in it", brand.Cmd("init", "--join")).
				Hint("to give it a backlog of its own instead, run `%s` in it", brand.Cmd("init"))
		}
	}
	init := "`" + brand.Cmd("init") + "` in " + showPath(dir)
	own := fmt.Sprintf("to give this repository a backlog of its own instead, change the project line in %s by hand to a new name, then run %s", showPath(file), init)
	return admit(dataDir, name, root, look, func(why refusal) error {
		switch why {
		case refusedReplaced:
			return api.Errorf(api.CodeRefused, "the repository at this path is not the one that was attached to backlog %s on this machine", name).
				Hint("if this is a new clone of that repository, a person attaches it by running %s", init).
				Hint("%s", own)
		case refusedNoRecord:
			return api.Errorf(api.CodeRefused, "backlog %s on this machine has no record of its repositories yet, so this one is not attached to it", name).
				Hint("if this is the backlog's repository, a person attaches it by running %s once", init).
				Hint("%s", own)
		}
		return api.Errorf(api.CodeRefused, "backlog %s on this machine belongs to another repository, and this one has not been attached to it", name).
			Hint("if this is another clone of that repository, a person attaches it by running %s", init).
			Hint("%s", own)
	})
}

// Nested returns the identity of the repository that dir is in when that is another one
// than the repository of the project file above it.
func Nested(file, dir string) (inner string, nested bool, err error) {
	inner, inside, err := RepoAbove(dir)
	if err != nil || !inside {
		return "", false, err
	}
	outer, err := RepoRoot(filepath.Dir(file))
	if err != nil || sameRoot(inner, outer) {
		return "", false, err
	}
	return inner, true, nil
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
	return admitNamed(dataDir, name, dir, false)
}

func admitNamed(dataDir, name, dir string, look bool) error {
	root, inside, err := RepoAbove(dir)
	if err != nil || !inside {
		return err
	}
	return admit(dataDir, name, root, look, func(why refusal) error {
		if why == refusedNoRecord {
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

// refusal is why a repository may not use a backlog.
type refusal int

const (
	refusedOther    refusal = iota // the record names other repositories
	refusedNoRecord                // the record names none
	refusedReplaced                // the record names this path, for a repository that was there before
)

// admit applies the rules to one repository. refuse makes the error.
func admit(dataDir, name, root string, look bool, refuse func(why refusal) error) error {
	if err := refuseTakenOut(dataDir, root); err != nil {
		return err
	}
	roots, _, err := readAttached(AttachedPath(dataDir, name))
	if err != nil {
		return err
	}
	if onRecord(roots, root) {
		return admitMarked(dataDir, name, root, look, refuse)
	}
	if len(roots) > 0 {
		return refuse(refusedOther)
	}
	admitBetween()
	if !holdsAnything(dataDir, name) {
		if look {
			return nil
		}
		return attachFirst(dataDir, name, root)
	}
	// Something is there and the record named nobody. Another first command may have made
	// both since the record was read: it writes the record before the store, so a record
	// that goes with it is there by now.
	if roots, _, err = readAttached(AttachedPath(dataDir, name)); err != nil {
		return err
	}
	if onRecord(roots, root) {
		return admitMarked(dataDir, name, root, look, refuse)
	}
	if len(roots) > 0 {
		return refuse(refusedOther)
	}
	return refuse(refusedNoRecord)
}

// holdsAnything reports whether a project has a backlog or an inbox on this computer. Most have only
// the inbox. What cannot be looked at counts as there.
func holdsAnything(dataDir, name string) bool {
	for _, path := range []string{StorePath(dataDir, name), buffer.Path(StoreDir(dataDir, name))} {
		if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
			return true
		}
	}
	return false
}

// admitMarked is admit for a repository whose path is on the record.
func admitMarked(dataDir, name, root string, look bool, refuse func(why refusal) error) error {
	same, marked, err := holdsMark(dataDir, name, root)
	switch {
	case err != nil:
		return err
	case !same:
		return refuse(refusedReplaced)
	case !marked && !look:
		// Attached by an older version, or where no mark could be written. If this command
		// cannot write one either, the next one tries again.
		_ = recordMark(dataDir, name, root)
	}
	return nil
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
		Hint("look at the file: it is text, with one attached repository on each line, and belongs to the user who runs the command")
}
