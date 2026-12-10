package setup

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/ostrenkiy/tq/internal/brand"
)

// A repository may come from someone else, and a symbolic link in it can aim a write at a
// file init has no business changing: a hook under .git, a script that gets run, a file
// outside the repository. So before init reads or writes a path it decides whether a link
// stands in the way (DESIGN section 9, "Links"):
//
//   - A path that is init's as a whole (the skill files, the Codex rule, the project file)
//     is never read or written through a link: not when the path is a link, and not when
//     one of its directories is.
//   - A file init shares with other writers (AGENTS.md and the two settings files) may
//     itself be a link, because linking AGENTS.md and CLAUDE.md together is common. Such a
//     link is followed only to a regular file that is not executable, has the link's own
//     extension, and lies inside the repository and outside version-control metadata. The
//     directories of the path may not be links.
//
// A path that fails the test is left alone and reported, and the rest of the run goes on.
// Removal applies the same test before it edits or deletes anything, so it never changes
// a file that init would not have written.

// trust is how far init goes along with symbolic links at a path.
type trust int

const (
	owned  trust = iota // ours as a whole: no link anywhere on the path
	shared              // others write the file too: the path itself may be a link
)

// barrier is a symbolic link that keeps init away from a path.
type barrier struct {
	link string // the link: the path itself, or one of its directories
	leaf bool   // the link is the path itself
	why  string // for a link at a shared file: why init did not follow it
}

// String says what is in the way, as the start of a sentence about the path.
func (b *barrier) String() string {
	switch {
	case !b.leaf:
		return "the directory " + b.link + " on its path is a symbolic link, and nothing is written through a linked directory"
	case b.why == "":
		return "the path is a symbolic link, and this file is never written through one"
	default:
		return "the path is a symbolic link that was not followed (" + b.why + ")"
	}
}

// fix says how a person gets init to write a file of its own that the link keeps it
// from. The file is written whole by init, so a link at the path only has to go; a
// linked directory has to become a directory.
func (b *barrier) fix() string {
	if b.leaf {
		return "remove the link"
	}
	return "replace the link with a real directory"
}

// maxLinks is how many symbolic links init follows on the way from one path to its file.
// Real arrangements use one or two; a loop is cut off here.
const maxLinks = 16

var (
	// errOutside is a symbolic link that leads out of the repository.
	errOutside = errors.New("it leads out of the repository")
	// errAbsolute is a symbolic link to an absolute path. Such a link means something
	// else on every machine, and os.Root refuses it for the same reason.
	errAbsolute = errors.New("it is an absolute link, and only links that stay inside the repository by a relative path are followed")
	// errTooManyLinks is a chain of symbolic links that does not end, or not soon enough.
	errTooManyLinks = errors.New("it goes through too many symbolic links")
)

// vcsDirs are the directories in which version-control systems keep their own state. A
// file under one of them can be a hook that runs, or configuration that decides what
// runs, so init never writes there, whatever a link says.
var vcsDirs = []string{".git", ".hg", ".svn", ".jj"}

// lstat looks at the components of p one after the other, from the repository root down,
// and never goes through a symbolic link. It returns the first component that is a link
// (empty when none is) and, when the walk reaches p itself, what stands there. Nothing at
// p is not an error: info is then nil.
func (r *run) lstat(p string) (link string, info fs.FileInfo, err error) {
	parts := strings.Split(p, "/")
	for i := range parts {
		sub := strings.Join(parts[:i+1], "/")
		info, err = r.root.Lstat(native(sub))
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return "", nil, nil
		case err != nil:
			return "", nil, err
		case info.Mode()&fs.ModeSymlink != 0:
			return sub, info, nil
		case i < len(parts)-1 && !info.IsDir():
			return "", nil, &fs.PathError{Op: "open", Path: sub, Err: syscall.ENOTDIR}
		}
	}
	return "", info, nil
}

// resolve finds the file that the path p leads to once every symbolic link on the way has
// been followed, and returns it as a path from the repository root with no link left in
// it. It works the way the operating system does: one component at a time, so that ".."
// after a linked directory means the parent of where that link leads. The walk never
// leaves the repository. When the way ends at something that is not there, nothing
// beyond it can be a link, so the path is still returned, together with the error, and
// the caller can say where the link would lead.
func (r *run) resolve(p string) (string, error) {
	var done []string // components walked so far; none of them is a link
	rest := strings.Split(p, "/")
	for links := 0; len(rest) > 0; {
		part := rest[0]
		rest = rest[1:]
		switch part {
		case "", ".":
			continue
		case "..":
			if len(done) == 0 {
				return "", errOutside
			}
			done = done[:len(done)-1]
			continue
		}
		sub := strings.Join(append(done[:len(done):len(done)], part), "/")
		info, err := r.root.Lstat(native(sub))
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) && plainNames(rest) {
				return strings.Join(append([]string{sub}, rest...), "/"), err
			}
			return "", err
		}
		if info.Mode()&fs.ModeSymlink == 0 {
			// Nothing leads on from a file, not even "." or "..": the operating system
			// refuses such a path, so a link spelt that way leads nowhere.
			if len(rest) > 0 && !info.IsDir() {
				return "", &fs.PathError{Op: "follow", Path: sub, Err: syscall.ENOTDIR}
			}
			done = append(done, part)
			continue
		}
		if links++; links > maxLinks {
			return "", errTooManyLinks
		}
		target, err := r.root.Readlink(native(sub))
		if err != nil {
			return "", err
		}
		if filepath.IsAbs(target) || filepath.VolumeName(target) != "" || strings.HasPrefix(filepath.ToSlash(target), "/") {
			return "", errAbsolute
		}
		rest = append(strings.Split(filepath.ToSlash(target), "/"), rest...)
	}
	return strings.Join(done, "/"), nil
}

// plainNames reports whether every component is a name: none that is empty, stays in
// place or goes up.
func plainNames(parts []string) bool {
	for _, part := range parts {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}

// follow decides whether init may change the file behind the symbolic link at p, a path it
// shares with other writers. It returns where the file's bytes live and what stands
// there, or the reason why the link is not followed.
func (r *run) follow(p string) (real string, info fs.FileInfo, why string) {
	real, err := r.resolve(p)
	// Where the link leads is known even when nothing is there yet, and a link to one of
	// init's own paths is refused on that ground whether or not the file exists: the answer
	// then does not change once init has created that file.
	if real != "" {
		if holder := r.holder(p, real, nil); holder != "" {
			return "", nil, heldBy(real, holder)
		}
	}
	switch {
	case errors.Is(err, errOutside), errors.Is(err, errAbsolute), errors.Is(err, errTooManyLinks):
		return "", nil, err.Error()
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, syscall.ENOTDIR):
		return "", nil, "it leads to a file that does not exist"
	case err != nil:
		return "", nil, "where it leads cannot be looked at: " + reason(err)
	}
	if real == "" {
		return "", nil, "it leads to the repository's own directory, which is not a regular file"
	}
	if dir := r.metadataDir(real); dir != "" {
		return "", nil, fmt.Sprintf("it leads to %s, inside version-control metadata (%s)", real, dir)
	}
	info, err = r.root.Lstat(native(real))
	switch {
	case err != nil:
		return "", nil, "where it leads cannot be looked at: " + reason(err)
	case !info.Mode().IsRegular():
		return "", nil, fmt.Sprintf("it leads to %s, which is not a regular file", real)
	case path.Ext(real) != path.Ext(p):
		return "", nil, fmt.Sprintf("it leads to %s, a file of another type than %s", real, path.Ext(p))
	case info.Mode().Perm()&0o111 != 0:
		return "", nil, fmt.Sprintf("it leads to %s, which is executable", real)
	}
	if holder := r.holder(p, real, info); holder != "" {
		return "", nil, heldBy(real, holder)
	}
	return real, info, ""
}

func heldBy(real, holder string) string {
	if real == holder {
		return fmt.Sprintf("it leads to %s, which is set up under its own name", real)
	}
	return fmt.Sprintf("it leads to %s, the file that is already set up as %s", real, holder)
}

// metadataDir returns the version-control directory that the path real lies in, or "".
func (r *run) metadataDir(real string) string {
	if dir := metadataByName(real); dir != "" {
		return dir
	}
	return r.metadataByIdentity(real)
}

// metadataByName finds a version-control directory among the components of a path. Names
// are compared without regard to case: on a file system that ignores case, .GIT is .git.
func metadataByName(real string) string {
	parts := strings.Split(real, "/")
	for i, part := range parts {
		for _, dir := range vcsDirs {
			if strings.EqualFold(part, dir) {
				return strings.Join(parts[:i+1], "/")
			}
		}
	}
	return ""
}

// metadataByIdentity compares the directories of a path with the version-control
// directories at the top of the repository as the file system sees them. Some file
// systems know one directory under several names that no comparison of spellings
// foresees, the metadata directory can itself be a link to a directory of another name,
// and the top of the repository is where its own metadata is.
func (r *run) metadataByIdentity(real string) string {
	parts := strings.Split(real, "/")
	for _, dir := range vcsDirs {
		meta, err := r.root.Stat(dir)
		if err != nil || !meta.IsDir() {
			continue
		}
		for i := range parts[:len(parts)-1] {
			at, err := r.root.Lstat(native(strings.Join(parts[:i+1], "/")))
			if err == nil && os.SameFile(meta, at) {
				return dir
			}
		}
	}
	return ""
}

// ownPaths are the paths init writes under their own names.
func ownPaths() []string {
	return []string{
		brand.ProjectFile(), claudeSkillPath(), claudeSettingsPath,
		codexSkillPath(), codexHooksPath, codexRulesPath(), agentsPath,
	}
}

// holder returns the path through which this run already handles the file at real, when
// that is not p: one of init's own paths, or a shared file whose link was followed to the
// same place. Two plans for one file would overwrite each other, so the second path is
// left alone instead. info, when given, lets a file be recognised under another spelling.
func (r *run) holder(p, real string, info fs.FileInfo) string {
	same := func(other string) bool {
		if other == real {
			return true
		}
		if info == nil {
			return false
		}
		at, err := r.root.Lstat(native(other))
		return err == nil && os.SameFile(info, at)
	}
	for _, own := range ownPaths() {
		if own != p && same(own) {
			return own
		}
	}
	for held, by := range r.held {
		if by != p && same(held) {
			return by
		}
	}
	return ""
}
