package project

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/ostrenkiy/bycatch/internal/api"
)

// maxGitFileBytes bounds what is read of a `.git` file and of the two files of a
// worktree's git directory that are followed from it. Each holds one path.
const maxGitFileBytes = 16 << 10

// gitName is what a working tree keeps at its top: a directory in a plain checkout, a
// file in a linked worktree.
const gitName = ".git"

// RepoRoot returns the identity of the repository that the project file in dir belongs
// to. A backlog remembers the repositories it is attached to by this string (attach.go).
//
// Inside a git repository it is the real path of the repository's common directory, so
// that every worktree of one repository is the same repository. Anywhere else, and where
// the `.git` that was found is not one this function can follow, it is the real path of
// dir itself.
//
// The file system is read and git is never run: the answer is needed before every
// command, a hook included, and what a clone brings along decides nothing here that a
// process could be made to do. The walk goes up from dir to the first `.git`:
//
//   - a directory is the common directory;
//   - a file holding `gitdir: PATH` names the git directory of a linked worktree. Its
//     `commondir` file names the common directory, its `gitdir` file has to name this
//     very `.git` file again, as git writes it, and it has to lie where git puts it,
//     directly in the `worktrees` directory of that common directory. The last two are
//     what keeps the identity from being claimed: a `.git` file is one line of text
//     that an archive can carry, and so is a git directory with a way back in it. Held
//     to its place, the way back is inside the repository, where only its owner writes;
//   - anything else under the name (a link, a pipe, a file that says something else, a
//     git directory without `commondir`, as a submodule has) is not followed.
//
// Every read is of a regular file and bounded. An identity with a line break in it is
// refused: the record keeps one to a line.
func RepoRoot(dir string) (string, error) {
	if !filepath.IsAbs(dir) {
		return "", api.Errorf(api.CodeInternal, "the directory of the project file, %q, is not an absolute path", dir).
			Hint("run the command again from a directory that exists")
	}
	dir = filepath.Clean(dir)
	root := gitCommonDir(dir)
	if root == "" {
		real, err := filepath.EvalSymlinks(dir)
		if err != nil {
			return "", api.Errorf(api.CodeInternal, "cannot resolve the path of %s: %v", showPath(dir), reason(err)).
				Hint("check that the directory and every directory above it can be read by the user who runs the command")
		}
		root = real
	}
	if err := checkRoot(root); err != nil {
		return "", err
	}
	return root, nil
}

// checkRoot refuses an identity that cannot be kept on one line of the record.
func checkRoot(root string) error {
	switch {
	case strings.ContainsAny(root, "\n\r"):
		return api.Errorf(api.CodeRefused, "the path of this repository, %s, has a line break in it, and a backlog keeps the repositories it belongs to one to a line", showPath(root)).
			Hint("rename the directory that has the line break in its name, or move the repository out of it")
	case root == "" || !filepath.IsAbs(root):
		return api.Errorf(api.CodeInternal, "%q is not the absolute path of a repository", root).
			Hint("this is a bug: report it with the command that caused it")
	}
	return nil
}

// RepoAbove returns the identity of the git repository that dir is in, for a caller
// who named its project through the environment and has no project file to start from.
// inside is false when no `.git` is found above dir: the directory is in no repository.
//
// The identity is RepoRoot's: the real path of the common directory. Where the `.git`
// that was found cannot be followed, it is the real path of the directory that holds
// it, the top of that working tree, which is what RepoRoot gives a project file there.
func RepoAbove(dir string) (root string, inside bool, err error) {
	if !filepath.IsAbs(dir) {
		return "", false, api.Errorf(api.CodeInternal, "the working directory %q is not an absolute path", dir).
			Hint("run the command again from a directory that exists")
	}
	path, info, found := findGit(filepath.Clean(dir))
	if !found {
		return "", false, nil
	}
	root = commonDirOf(path, info)
	if root == "" {
		top := filepath.Dir(path)
		if root, err = filepath.EvalSymlinks(top); err != nil {
			return "", true, api.Errorf(api.CodeInternal, "cannot resolve the path of %s: %v", showPath(top), reason(err)).
				Hint("check that the directory and every directory above it can be read by the user who runs the command")
		}
	}
	if err := checkRoot(root); err != nil {
		return "", true, err
	}
	return root, true, nil
}

// gitCommonDir walks up from dir to the first `.git` and returns the real path of the
// common directory it stands for, or "" when there is none or it cannot be followed.
// The first `.git` decides: one that cannot be followed is not walked past, to a
// repository further up that merely contains this one.
func gitCommonDir(dir string) string {
	path, info, found := findGit(dir)
	if !found {
		return ""
	}
	return commonDirOf(path, info)
}

// findGit walks up from dir to the first `.git`, whatever it is.
func findGit(dir string) (path string, info fs.FileInfo, found bool) {
	for {
		path := filepath.Join(dir, gitName)
		info, err := os.Lstat(path)
		switch {
		case err == nil:
			return path, info, true
		case !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, fs.ErrPermission):
			return "", nil, false
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", nil, false
		}
		dir = parent
	}
}

// commonDirOf follows one `.git`: path is its name and info what Lstat says of it.
func commonDirOf(path string, info fs.FileInfo) string {
	if info.IsDir() {
		return realDir(path)
	}
	if !info.Mode().IsRegular() {
		return ""
	}
	// A linked worktree: `gitdir: PATH`, where a relative path starts at the working tree.
	line, ok := readGitLine(path)
	target, found := strings.CutPrefix(line, "gitdir: ")
	if !ok || !found || target == "" {
		return ""
	}
	// Its real path: the two paths read from it below start there, as they do for git,
	// and its place is judged by it.
	gitDir := realDir(from(filepath.Dir(path), target))
	if gitDir == "" {
		return ""
	}

	// The way back. Git keeps it current: a worktree that was moved by hand has it
	// rewritten by the next git command run in it.
	back, ok := readGitLine(filepath.Join(gitDir, "gitdir"))
	if !ok || back == "" {
		return ""
	}
	other, err := os.Stat(from(gitDir, back))
	if err != nil || !os.SameFile(info, other) {
		return ""
	}

	line, ok = readGitLine(filepath.Join(gitDir, "commondir"))
	if !ok || line == "" {
		return ""
	}
	common := realDir(from(gitDir, line))
	if common == "" {
		return ""
	}
	// The git directory of a worktree is where git makes it: <common>/worktrees/<name>.
	// Without this the way back proves nothing, because the `.git` file chooses the
	// directory it is looked for in: a tree could bring that directory along, way back
	// included, with a `commondir` that names the repository next to it.
	worktrees, err := os.Stat(filepath.Join(common, "worktrees"))
	if err != nil {
		return ""
	}
	parent, err := os.Stat(filepath.Dir(gitDir))
	if err != nil || !os.SameFile(worktrees, parent) {
		return ""
	}
	return common
}

// from resolves a path read from a git file: as it is when absolute, else against base. A file that
// came with somebody's folder does not get to name another computer: on Windows a look at such a
// path would reach it. Only a repository that lies there itself may. It returns "" for that.
func from(base, path string) string {
	if filepath.IsAbs(path) {
		if volume := filepath.VolumeName(filepath.Clean(path)); len(volume) > 2 && !strings.EqualFold(volume, filepath.VolumeName(filepath.Clean(base))) {
			return ""
		}
		return filepath.Clean(path)
	}
	return filepath.Join(base, path)
}

// realDir returns the real path of a directory, or "" when it is not one.
func realDir(path string) string {
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return ""
	}
	if info, err := os.Stat(real); err != nil || !info.IsDir() {
		return ""
	}
	return real
}

// readGitLine reads a git file that holds one line: a regular file of at most
// maxGitFileBytes, looked at before it is opened and again once it is open, as the
// project file is. The line's end is dropped. More than one line, or a NUL, is not such
// a file.
func readGitLine(path string) (string, bool) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxGitFileBytes {
		return "", false
	}
	f, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer f.Close()
	if info, err = f.Stat(); err != nil || !info.Mode().IsRegular() {
		return "", false
	}
	data, over, err := readAtMost(f, maxGitFileBytes)
	if err != nil || over {
		return "", false
	}
	line := strings.TrimRight(string(data), "\r\n")
	if strings.ContainsAny(line, "\n\r\x00") {
		return "", false
	}
	return line, true
}
