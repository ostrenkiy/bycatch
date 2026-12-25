package loop

import (
	"path"
	"slices"
	"strings"

	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/rank"
)

// A list of everything that was left behind is easy to read past. So while a session works, the one
// note that is about the file in its hands is put before it (issue 104). Which note fits is told by
// the files first and by words second, and in doubt none does: a note that does not belong costs
// attention and says that the next one need not be read either.

// Touch is what a session has just done with files, and what is known of its work.
type Touch struct {
	Changed []string // files it wrote to, as paths from the root with forward slashes
	Opened  []string // files it read, or named in a command
	Asked   string   // what the person asked last; empty where nobody can tell
	Branch  string
	Session string
}

// Fit is a note that fits, and the file that says so.
type Fit struct {
	Item    buffer.Item
	File    string
	Changed bool // the session wrote to the file, and did not only read it
}

const (
	// fitWords and fitShare are how much of a note's title the work has to say too, where the file
	// alone proves little.
	fitWords = 2
	fitShare = 0.5
	// fitFiles is how many files a note names at most to be about each of them. One that names more
	// is a larger matter, and nearly every change touches some part of it.
	fitFiles = 2
)

// passing are files that a change touches whatever it is about, by the start of their name.
var passing = []string{"changelog", "changes.", "history.", "news.", "readme", "agents.md", "claude.md",
	"go.mod", "go.sum", "package.json", "package-lock", "pnpm-lock", "yarn.lock", "cargo.toml", "cargo.lock", "pyproject.toml",
	"poetry.lock", "uv.lock", "requirements", "gemfile", "composer.", "index.", "__init__.py", ".gitignore"}

func passes(file string) bool {
	name := strings.ToLower(path.Base(file))
	return slices.ContainsFunc(passing, func(p string) bool { return strings.HasPrefix(name, p) })
}

// Fitting returns the notes that fit what a session does, the best first. A file that it changed is
// enough by itself where the note is about that file and hardly any other, and no other note is.
// Everywhere else the title and what the person asked need words in common as well: a file that was
// only opened, a folder, a file that every change touches. The session's own notes are never among
// them, nor is one whose text is locked, nor one that the person has just named.
//
// Measured on this product's own repository on 2026-12-25, with its open issues as the notes and 83
// merged pull requests as the sessions: with the changed file alone 63 got a note, and 31 of those
// had nothing to do with it. By this rule 16 got one, and each belonged. Words of the changed lines
// were tried as a sign and found the wrong ones again.
func Fitting(items []buffer.Item, t Touch) []Fit {
	about := map[string]int{} // how many notes are about a file
	for _, it := range items {
		for _, f := range it.Origin.Files.List() {
			about[unlined(f)]++
		}
	}
	work := rank.Words(t.Asked + "\n" + strings.NewReplacer("/", " ", "-", " ", "_", " ").Replace(t.Branch))
	type scored struct {
		Fit
		words float64
	}
	var found []scored
	for _, it := range items {
		if it.Session == t.Session || it.Locked() || it.Title == "" || names(t.Asked, it.Ref) {
			continue
		}
		words := said(rank.Words(it.Title), work)
		best := scored{words: words}
		narrow := len(it.Origin.Files.List()) <= fitFiles
		for _, f := range it.Origin.Files.List() {
			f = unlined(f)
			sure := narrow && about[f] == 1 && !passes(f)
			if slices.Contains(t.Changed, f) && (sure || words > 0) {
				best.File, best.Changed = f, true
				break
			}
			within := func(file string) bool { return file == f || strings.HasPrefix(file, f+"/") }
			if best.File == "" && words > 0 {
				if i := slices.IndexFunc(t.Changed, within); i >= 0 {
					best.File, best.Changed = t.Changed[i], true
				} else if i := slices.IndexFunc(t.Opened, within); i >= 0 {
					best.File = t.Opened[i]
				}
			}
		}
		if best.File != "" {
			best.Item = it
			found = append(found, best)
		}
	}
	slices.SortStableFunc(found, func(a, b scored) int {
		switch {
		case a.Changed != b.Changed:
			if a.Changed {
				return -1
			}
			return 1
		case a.words != b.words:
			if a.words > b.words {
				return -1
			}
			return 1
		}
		return int(b.Item.ID - a.Item.ID) // the newer one
	})
	out := make([]Fit, len(found))
	for i, f := range found {
		out[i] = f.Fit
	}
	return out
}

// said is how much of a title the work says too, or 0 where that is too little to count.
func said(title, work []string) float64 {
	n := 0
	for _, w := range title {
		if slices.Contains(work, w) {
			n++
		}
	}
	if n < fitWords || float64(n) < fitShare*float64(len(title)) {
		return 0
	}
	return float64(n) / float64(len(title))
}

// names reports whether a text names an item by its id.
func names(text, ref string) bool {
	return slices.ContainsFunc(strings.FieldsFunc(text, func(r rune) bool {
		return !(r == '-' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z')
	}), func(w string) bool { return strings.EqualFold(w, ref) })
}

// unlined is a file of an item without its line.
func unlined(file string) string {
	if i := strings.LastIndexByte(file, ':'); i > 0 && strings.Trim(file[i+1:], "0123456789") == "" {
		return file[:i]
	}
	return file
}
