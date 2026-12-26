// Package origin finds out where a leftover is being noticed: the branch and the commit, the files
// it is about, and a few lines from around it (buffer.Origin). It reads files of this machine and
// starts no process.
//
// Nothing of it is worth losing a note for: what cannot be read is left out without an error. And
// nothing that looks like a password or a key is copied (package secret): the part that has it, a
// message or a piece of a file, is left out whole.
package origin

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/home"
	"github.com/ostrenkiy/bycatch/internal/project"
	"github.com/ostrenkiy/bycatch/internal/record"
	"github.com/ostrenkiy/bycatch/internal/secret"
)

const (
	maxNamed     = 10      // files that whoever notes the item can name
	maxMentioned = 5       // files that are found in its text
	maxSource    = 2 << 20 // bytes of a file that lines are taken from
	around       = 2       // lines before and after the one that was named
	checked      = 8       // lines before and after that are looked through for a secret
	lineChars    = 100     // characters of one line of a file
	saidChars    = 160     // characters of what somebody said
)

// Moment is what is known when an item is noted.
type Moment struct {
	Root string // the repository
	Dir  string // the working directory, which paths can be relative to

	Named []string // the files that the item is about, as they were given: PATH or PATH:LINE
	Text  string   // the title and the reason, which can mention files

	// Lines says to take lines too, and Record is the record of the session, if there is one.
	Lines  bool
	Record string
	Now    time.Time
}

// Read returns where the item is being noticed, and those of the named files that are not in the
// repository.
func Read(m Moment) (o buffer.Origin, unknown []string) {
	if c, ok := project.CheckoutOf(m.Root); ok {
		o.Branch, o.Commit = strings.TrimPrefix(c.Branch, "refs/heads/"), c.Tip
	}
	root, err := os.OpenRoot(m.Root)
	if err != nil {
		return o, m.Named
	}
	defer root.Close()

	var files []string
	add := func(name string, max int) bool {
		file, line, ok := m.find(root, name)
		if !ok {
			return false
		}
		for i, had := range files {
			if had == file || strings.HasPrefix(had, file+":") {
				if line > 0 && had == file {
					files[i] = at(file, line)
				}
				return true
			}
		}
		if len(files) < max {
			files = append(files, at(file, line))
		}
		return true
	}
	for _, name := range m.Named {
		if !add(name, maxNamed) {
			unknown = append(unknown, name)
		}
	}
	most := min(len(files)+maxMentioned, maxNamed)
	for _, name := range mention.FindAllString(m.Text, 200) {
		if strings.ContainsAny(name, "./\\") && strings.Trim(name, "./\\") != "" {
			add(strings.TrimRight(name, "."), most)
		}
	}
	o.Files = buffer.MakeFiles(files)
	if !m.Lines {
		return o, unknown
	}

	var parts []string
	asked, said := record.Around(m.Record, m.Now)
	for _, one := range [][2]string{{"asked: ", asked}, {"said: ", said}} {
		if one[1] != "" && !secret.Likely(one[1]) {
			parts = append(parts, one[0]+cut(strings.Join(strings.Fields(one[1]), " "), saidChars))
		}
	}
	for _, f := range files {
		if file, line := apart(f); line > 0 {
			if code := excerpt(root, file, line); code != "" {
				parts = append(parts, file+"\n"+code)
			}
			break // one is enough to find the place again
		}
	}
	o.Lines = strings.Join(parts, "\n")
	return o, unknown
}

// File is the path from the root of a file in the repository, given as a path from dir or from the
// root. ok is false where there is none.
func (m Moment) File(name string) (file string, ok bool) {
	root, err := os.OpenRoot(m.Root)
	if err != nil {
		return "", false
	}
	defer root.Close()
	file, _, ok = m.find(root, name)
	return file, ok
}

// mention is what can be a path in a text. Whether it is one is seen when it is looked for.
var mention = regexp.MustCompile(`[\p{L}\p{N}_.@~+\-/\\]+(?::\d+)?`)

// place is a path with a line behind it: a.go:42, a.go:42:7, a.go:42-50 or a.go#L42.
var place = regexp.MustCompile(`^(.*?)(?::(\d{1,7})(?:[:-]\d+)?|#L(\d{1,7})(?:-L?\d+)?)$`)

func apart(name string) (file string, line int) {
	m := place.FindStringSubmatch(name)
	if m == nil {
		return name, 0
	}
	line, _ = strconv.Atoi(m[2] + m[3])
	return m[1], line
}

func at(file string, line int) string {
	if line == 0 {
		return file
	}
	return file + ":" + strconv.Itoa(line)
}

// find looks for a file or a folder of the repository, first from the working directory and then
// from the root, and returns its path from the root.
//
// A name can come out of any text, and on Windows some names lead to another computer as soon as
// anybody looks at them. So whether a name lies in the repository is worked out from its letters
// alone, and only what does is looked at, through root, which follows no link out of it.
func (m Moment) find(root *os.Root, name string) (file string, line int, ok bool) {
	name, line = apart(strings.TrimSpace(name))
	if name == "" {
		return "", 0, false
	}
	top := real(m.Root)
	var tries []string
	if filepath.IsAbs(name) {
		// It may be spelled like the real path of the repository, or like either directory, which
		// a link can lead to (/tmp and /private/tmp on a Mac).
		tries = append(tries, filepath.Clean(name))
		for _, dir := range []string{m.Dir, m.Root} {
			if rel, err := filepath.Rel(dir, name); err == nil {
				tries = append(tries, filepath.Join(real(dir), rel))
			}
		}
	} else {
		if filepath.Separator != '\\' {
			name = strings.ReplaceAll(name, `\`, "/")
		}
		tries = append(tries, filepath.Join(real(m.Dir), name), filepath.Join(top, name))
	}
	for _, try := range tries {
		rel, err := filepath.Rel(top, try)
		if err != nil {
			continue // on another volume
		}
		rel = filepath.ToSlash(rel)
		if home.CheckPath(rel) != "" || rel == "." {
			continue
		}
		info, err := root.Stat(filepath.FromSlash(rel))
		if err != nil {
			continue
		}
		if info.IsDir() {
			line = 0
		}
		return rel, line, true
	}
	return "", 0, false
}

// follow resolves the links on the way to a directory. A variable for tests.
var follow = filepath.EvalSymlinks

// real is the real path of a directory of the session. It is never asked about a name from a text.
func real(dir string) string {
	if p, err := follow(dir); err == nil {
		return p
	}
	return dir
}

// excerpt returns the named line of a file with those around it, numbered, or nothing where it
// cannot be read, is no text, or may hold a secret.
func excerpt(root *os.Root, file string, line int) string {
	if secret.File(file) {
		return ""
	}
	info, err := root.Stat(filepath.FromSlash(file))
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxSource {
		return ""
	}
	f, err := root.Open(filepath.FromSlash(file))
	if err != nil {
		return ""
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxSource))
	if err != nil || bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
		return ""
	}
	lines := strings.Split(strings.TrimRight(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n"), "\n")
	if line > len(lines) {
		return ""
	}
	part := func(n int) []string { return lines[max(0, line-1-n):min(len(lines), line+n)] }
	if secret.Likely(strings.Join(part(checked), "\n")) {
		return ""
	}
	shown := part(around)
	indent := -1
	for i, l := range shown {
		l = strings.TrimRight(strings.ReplaceAll(l, "\t", "  "), " \r")
		shown[i] = l
		if n := len(l) - len(strings.TrimLeft(l, " ")); l != "" && (indent < 0 || n < indent) {
			indent = n
		}
	}
	first := max(0, line-1-around) + 1
	width := len(strconv.Itoa(first + len(shown) - 1))
	var b strings.Builder
	for i, l := range shown {
		number := strconv.Itoa(first + i)
		b.WriteString(strings.Repeat(" ", width-len(number)) + number)
		if l != "" {
			b.WriteString("  " + cut(l[indent:], lineChars))
		}
		b.WriteString("\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

func cut(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	return strings.TrimRight(string([]rune(s)[:max-1]), " ") + "…"
}
