// Package watch watches a text that was put into a file of a working tree, for whoever has
// to know whether it is still there: the Markdown home for what it wrote, and the loop for
// what an agent placed by hand.
//
// A file in a working tree is not safe there. The tree can be deleted, or the change undone,
// before anybody commits it. So Trace remembers where the text was put, and Look finds out
// later what became of it:
//
//   - It stands in another working tree of the repository: only a commit carries it from one
//     to the other, so it is safe.
//   - It stands where it was put, committed or not.
//   - It is nowhere, and nothing was committed since: it is lost.
//   - It is nowhere, but something may have been committed: it can be on a branch that is
//     not merged yet, or not pulled here.
//   - A directory that should be there cannot be reached: nothing can be told.
//
// Git's files are read and git is never run (package project).
package watch

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/ostrenkiy/bycatch/internal/home"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// maxFileBytes is the largest file that is looked into: twice what the Markdown home adds
// an entry to.
const maxFileBytes = 2 << 20

// trace is what is remembered of a text in a file. It is stored as JSON.
type trace struct {
	File string            `json:"file"`           // relative to Dir, with slashes
	Mark string            `json:"mark,omitempty"` // a line of the text; empty when only the file is known
	Dir  string            `json:"dir"`            // the directory of the rules file, a real path
	Sub  string            `json:"sub,omitempty"`  // Dir inside its working tree
	In   *project.Checkout `json:"in,omitempty"`   // the working tree; nil outside a git repository
	At   int64             `json:"at"`             // when, by the clock that Git writes too
}

// Trace remembers that a text was put into a file, now. root is the directory the file is
// named from, and mark a line of the text to know it by; without one only the file is
// watched.
func Trace(root, file, mark string) string {
	t := trace{File: file, Mark: fold(mark), Dir: root, At: time.Now().Unix()}
	if abs, err := filepath.Abs(root); err == nil {
		t.Dir = abs
	}
	if real, err := filepath.EvalSymlinks(t.Dir); err == nil {
		t.Dir = real
	}
	if c, ok := project.CheckoutOf(t.Dir); ok {
		if sub, err := filepath.Rel(c.Top, t.Dir); err == nil && filepath.IsLocal(sub) {
			t.Sub, t.In = filepath.ToSlash(sub), &c
		}
	}
	data, err := json.Marshal(t)
	if err != nil {
		return ""
	}
	return string(data)
}

// Look finds out what became of what Trace remembered, one answer for each trace. root is
// the directory of the rules file where the caller runs, in a working tree that may be a new
// one. What is no trace of this package cannot be told anything about.
func Look(root string, traces []string) []home.Standing {
	l := looker{files: map[string]content{}, trees: map[string][]string{}}
	if c, ok := project.CheckoutOf(root); ok {
		l.here = c.Common
	}
	out := make([]home.Standing, len(traces))
	for i, s := range traces {
		var t trace
		if json.Unmarshal([]byte(s), &t) == nil && t.File != "" && t.Dir != "" {
			out[i] = l.look(t)
		}
	}
	return out
}

// looker holds what one Look has read, so that many entries of one file read it once.
type looker struct {
	here  string // the common directory of the caller's repository
	files map[string]content
	trees map[string][]string // by where a text was put: the directories to look in
}

type found int

const (
	unreadable found = iota
	absent
	present
)

// content is a file as it was read: what came of it, and its text on one line.
type content struct {
	state found
	text  string
}

func (l *looker) look(t trace) home.Standing {
	origin := l.in(t.Dir, t.File, t.Mark)
	elsewhere := absent
	for _, dir := range l.others(t) {
		switch l.in(dir, t.File, t.Mark) {
		case present:
			if t.Mark != "" {
				return home.Safe
			}
			// The file was there before the text was put into it, so it proves nothing.
			elsewhere = present
		case unreadable:
			if elsewhere == absent {
				elsewhere = unreadable
			}
		}
	}
	switch origin {
	case present:
		return home.Stands
	case unreadable:
		return home.CannotTell
	}

	// It is not where it was put.
	if t.In == nil {
		if info, err := os.Stat(t.Dir); err != nil || !info.IsDir() {
			return home.CannotTell
		}
		return home.NotFound
	}
	if t.In.Presence() == project.Unreachable {
		return home.CannotTell
	}
	if !t.In.MayHaveCommitted(time.Unix(t.At, 0)) {
		return home.Lost
	}
	switch elsewhere {
	case present:
		return home.Stands
	case unreadable:
		return home.CannotTell
	}
	return home.NotFound
}

// others are the directories that hold the same file in the other working trees: those of
// the repository the text was put into, and of the one the caller is in, which may be
// another clone.
func (l *looker) others(t trace) []string {
	if t.In == nil {
		return nil
	}
	key := t.Dir + "\x00" + t.In.Common
	dirs, ok := l.trees[key]
	if ok {
		return dirs
	}
	repositories := []string{t.In.Common}
	if l.here != "" && l.here != t.In.Common {
		repositories = append(repositories, l.here)
	}
	for _, common := range repositories {
		for _, top := range project.Checkouts(common) {
			if dir := filepath.Join(top, filepath.FromSlash(t.Sub)); !same(dir, t.Dir) {
				dirs = append(dirs, dir)
			}
		}
	}
	l.trees[key] = dirs
	return dirs
}

// same reports whether two names lead to one directory.
func same(a, b string) bool {
	if a == b {
		return true
	}
	one, err := os.Stat(a)
	if err != nil {
		return false
	}
	other, err := os.Stat(b)
	return err == nil && os.SameFile(one, other)
}

// in looks for a mark in a file, or for the file alone when there is none.
func (l *looker) in(dir, file, mark string) found {
	key := dir + "\x00" + file
	c, ok := l.files[key]
	if !ok {
		c = read(dir, file)
		l.files[key] = c
	}
	if c.state == present && !strings.Contains(c.text, mark) {
		return absent
	}
	return c.state
}

// read is readText for a mark to be looked for.
func read(dir, file string) content {
	state, text := readText(dir, file)
	return content{state: state, text: fold(string(text))}
}

// readText reads a file through its root, so that no name leads out of it. On Windows a file
// opened that way does not keep others from deleting it, or the working tree around it.
func readText(dir, file string) (found, []byte) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return missing(err), nil
	}
	defer root.Close()
	name := filepath.FromSlash(file)
	info, err := root.Stat(name)
	if err != nil {
		return missing(err), nil
	}
	if !info.Mode().IsRegular() || info.Size() > maxFileBytes {
		return unreadable, nil
	}
	f, err := root.Open(name)
	if err != nil {
		return missing(err), nil
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxFileBytes+1))
	if err != nil || len(data) > maxFileBytes {
		return unreadable, nil
	}
	return present, data
}

// missing says what an error means: that there is no such file, or that nobody can tell.
func missing(err error) found {
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
		return absent
	}
	return unreadable
}

// fold puts a text on one line with single spaces, so that a mark is found also where a
// line was wrapped or indented since.
func fold(s string) string { return strings.Join(strings.Fields(s), " ") }
