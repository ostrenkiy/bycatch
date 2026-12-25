package project

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// What can be read off Git's own files about one working tree: which branch it is on, where
// that branch stands, and later whether the tree is still there and whether anything may
// have been committed from it. Git is never run (RepoRoot says why), and its objects are not
// read, so this never says what a commit holds. Every answer that Git's files do not give is
// "may be".

// Bounds on what is read. A file that is larger is not looked into.
const (
	maxRefsBytes = 8 << 20 // packed-refs, and one reflog
	maxCheckouts = 1000    // linked worktrees, and branches looked at
)

// Checkout is one working tree of a git repository as it was at one moment.
type Checkout struct {
	Top    string `json:"top"`              // the real path of its top directory
	Common string `json:"common"`           // the repository's common directory (RepoRoot)
	GitDir string `json:"git_dir"`          // its own git directory: Common in the main one
	Branch string `json:"branch,omitempty"` // refs/heads/NAME; empty when HEAD is on none
	Tip    string `json:"tip,omitempty"`    // the commit HEAD stands on; empty when it cannot be read
	Log    int64  `json:"log,omitempty"`    // the size of HEAD's reflog
}

// CheckoutOf reads the working tree that dir lies in. ok is false where dir is in none, or
// in one whose `.git` RepoRoot does not follow.
func CheckoutOf(dir string) (c Checkout, ok bool) {
	path, info, found := findGit(filepath.Clean(dir))
	if !found {
		return Checkout{}, false
	}
	c.Common = commonDirOf(path, info)
	c.Top = realDir(filepath.Dir(path))
	if c.Common == "" || c.Top == "" {
		return Checkout{}, false
	}
	c.GitDir = c.Common
	if !info.IsDir() {
		// commonDirOf followed this line already.
		line, _ := readGitLine(path)
		c.GitDir = realDir(from(filepath.Dir(path), strings.TrimPrefix(line, "gitdir: ")))
		if c.GitDir == "" {
			return Checkout{}, false
		}
	}
	head, _ := readGitLine(filepath.Join(c.GitDir, "HEAD"))
	if ref, on := strings.CutPrefix(head, "ref: "); on {
		c.Branch, c.Tip = ref, refTip(c.Common, ref)
	} else if isObjectName(head) {
		c.Tip = head
	}
	if info, err := os.Lstat(c.headLog()); err == nil {
		c.Log = info.Size()
	}
	return c, true
}

func (c Checkout) headLog() string { return filepath.Join(c.GitDir, "logs", "HEAD") }

// Checkouts returns the top directories of the working trees of the repository with this
// common directory: the main one and the linked ones, as far as Git has them on record. One
// that is on record need not be there any more.
func Checkouts(common string) []string {
	var tops []string
	if filepath.Base(common) == gitName {
		tops = append(tops, filepath.Dir(common))
	}
	linked, err := os.ReadDir(filepath.Join(common, "worktrees"))
	if err != nil {
		return tops
	}
	for i, e := range linked {
		if i == maxCheckouts {
			break
		}
		gitDir := filepath.Join(common, "worktrees", e.Name())
		if back, ok := readGitLine(filepath.Join(gitDir, "gitdir")); ok && back != "" {
			if at := from(gitDir, back); at != "" {
				tops = append(tops, filepath.Dir(at))
			}
		}
	}
	return tops
}

// Presence says whether a working tree is still there.
type Presence int

const (
	Unreachable Presence = iota // nothing says so: a disk may be away, or a directory closed
	Present
	Removed
)

// Presence looks whether the working tree is still there. It is Removed only when the
// repository is there to say so. A tree on a disk that is not mounted looks like one that
// was deleted, so where Git still has a tree on record, it is taken for deleted only when
// the directory it stood in is there, and when it is not locked, which is what Git asks of
// trees on such disks.
func (c Checkout) Presence() Presence {
	if info, err := os.Stat(c.Top); err == nil && info.IsDir() {
		return Present
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return Unreachable
	}
	if c.GitDir == c.Common || realDir(c.Common) == "" {
		return Unreachable
	}
	if _, err := os.Stat(c.GitDir); errors.Is(err, fs.ErrNotExist) {
		return Removed // `git worktree remove` takes its record along
	} else if err != nil {
		return Unreachable
	}
	if _, err := os.Lstat(filepath.Join(c.GitDir, "locked")); !errors.Is(err, fs.ErrNotExist) {
		return Unreachable
	}
	if info, err := os.Stat(filepath.Dir(c.Top)); err != nil || !info.IsDir() {
		return Unreachable
	}
	return Removed
}

// MayHaveCommitted reports whether anything may have been committed in this working tree
// since it was read, at the time given. False is certain as far as Git's files go; true may
// also mean that they do not tell.
//
// Three things are looked at. The branch it was on: when that has moved or is gone, a commit
// may be why. While the tree is there, what HEAD did in it since, on whichever branch. And
// when it is gone, the branches made since at the same commit that have moved on, because
// that is how work leaves a branch nobody commits to: `git switch -c`, then commit.
func (c Checkout) MayHaveCommitted(since time.Time) bool {
	if c.Tip == "" {
		return true
	}
	if c.Branch != "" && refTip(c.Common, c.Branch) != c.Tip {
		return true
	}
	if now, ok := CheckoutOf(c.Top); ok && now.GitDir == c.GitDir {
		return movedSince(c.headLog(), c.Log)
	}
	if c.Branch == "" {
		return true // its commits had no branch to show them
	}
	return c.branchedOff(since)
}

// logEntry is one line of a reflog: from which commit to which, when, and why.
type logEntry struct {
	from, to string
	at       int64
	why      string
}

// readLog parses the lines of a reflog. ok is false when one is not what Git writes.
func readLog(data []byte) (entries []logEntry, ok bool) {
	for _, line := range strings.Split(strings.TrimSuffix(string(data), "\n"), "\n") {
		if line == "" {
			continue
		}
		head, why, _ := strings.Cut(line, "\t")
		f := strings.Fields(head)
		if len(f) < 4 || !isObjectName(f[0]) || !isObjectName(f[1]) {
			return nil, false
		}
		at, err := strconv.ParseInt(f[len(f)-2], 10, 64)
		if err != nil {
			return nil, false
		}
		entries = append(entries, logEntry{from: f[0], to: f[1], at: at, why: why})
	}
	return entries, true
}

// movedSince reports whether a reflog says, after its first size bytes, that HEAD moved
// other than from one branch to another. A log that cannot be read says nothing, and one
// that is shorter than it was has been written anew.
func movedSince(log string, size int64) bool {
	data, ok := readWhole(log)
	if !ok || size == 0 || int64(len(data)) < size {
		return true
	}
	entries, ok := readLog(data[size:])
	if !ok {
		return true
	}
	for _, e := range entries {
		if e.from != e.to && !strings.HasPrefix(e.why, "checkout:") {
			return true
		}
	}
	return false
}

// branchedOff reports whether a branch was made since then at the commit this tree stood
// on, and has moved on from it.
func (c Checkout) branchedOff(since time.Time) bool {
	found, seen := false, 0
	logs := filepath.Join(c.Common, "logs", "refs", "heads")
	filepath.WalkDir(logs, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if seen++; seen > maxCheckouts {
			found = true
			return fs.SkipAll
		}
		info, err := d.Info()
		if err != nil || info.ModTime().Unix() < since.Unix() {
			return nil // nothing was written to it since
		}
		data, ok := readWhole(path)
		if !ok {
			return nil
		}
		entries, ok := readLog(data)
		if !ok || len(entries) == 0 {
			return nil
		}
		first, last := entries[0], entries[len(entries)-1]
		if first.at >= since.Unix() && first.to == c.Tip && last.to != c.Tip {
			found = true
			return fs.SkipAll
		}
		return nil
	})
	return found
}

// IsMain reports whether a branch, by its short name, is the one that changes go into. It is the one that
// origin names; where that is not known, one with a usual name.
func IsMain(dir, branch string) bool {
	if line, ok := readGitLine(filepath.Join(gitCommonDir(filepath.Clean(dir)), "refs", "remotes", "origin", "HEAD")); ok {
		if name, ok := strings.CutPrefix(line, "ref: refs/remotes/origin/"); ok {
			return branch == name
		}
	}
	return branch == "main" || branch == "master" || branch == "trunk"
}

// refTip is the commit a branch stands on, or "" when it is not there or cannot be read: in
// its own file, or else among the packed ones.
func refTip(common, ref string) string {
	name, ok := strings.CutPrefix(ref, "refs/heads/")
	if !ok || !filepath.IsLocal(filepath.FromSlash(name)) {
		return ""
	}
	if line, ok := readGitLine(filepath.Join(common, filepath.FromSlash(ref))); ok && isObjectName(line) {
		return line
	}
	data, ok := readWhole(filepath.Join(common, "packed-refs"))
	if !ok {
		return ""
	}
	for _, line := range bytes.Split(data, []byte("\n")) {
		if id, packed, _ := strings.Cut(strings.TrimRight(string(line), "\r"), " "); packed == ref && isObjectName(id) {
			return id
		}
	}
	return ""
}

// isObjectName reports whether s is the full name of a git object, in SHA-1 or SHA-256.
func isObjectName(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	return strings.Trim(s, "0123456789abcdef") == ""
}

// readWhole reads a regular file of at most maxRefsBytes. It is opened through os.Root,
// which on Windows does not keep others from deleting it meanwhile.
func readWhole(path string) ([]byte, bool) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxRefsBytes {
		return nil, false
	}
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nil, false
	}
	defer root.Close()
	f, err := root.Open(filepath.Base(path))
	if err != nil {
		return nil, false
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxRefsBytes+1))
	return data, err == nil && len(data) <= maxRefsBytes
}
