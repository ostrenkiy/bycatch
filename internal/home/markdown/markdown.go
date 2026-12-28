// Package markdown is the home that is a Markdown file inside the repository: a
// decisions file, an ideas file, a doc. Send adds one entry to the file and returns the
// file and the line the entry starts on.
//
// The entry is a list item, the form that reads as one thing wherever in a file it
// lands:
//
//   - **2026-12-22 · Keep the v1 importer until March**
//     Two customers still send v1 files.
//     Owner: ana
//
// or, where the place is a folder, a file of its own there, named by the day and the title
// (folder.go). Two branches that each add to one file add at the same spot, and the second
// merge stops; two new files never clash.
//
// A list item goes to the end of the file, or, when the place is named as FILE#Heading, to the
// end of the section under that heading. A file is written back with the line endings
// it has, and nothing else in it changes.
//
// The adapter writes inside the repository root and nowhere else, and to the file that
// was named and no other. The file is reached through the root, so that no path leads
// out of it; no directory on the way and no file it touches may be a symbolic link,
// which inside the root could lead anywhere, version-control metadata included; and the
// new content is written to a new file of a random name that then takes the target's
// place. A repository may be someone else's, and a link it brings must not decide where
// an entry lands. The adapter starts no process.
package markdown

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"strings"
	"time"

	"github.com/ostrenkiy/bycatch/internal/home"
)

// MaxFileBytes is the largest file an entry is added to. A file is read whole and
// written back whole.
const MaxFileBytes = 1 << 20

// Home is a Markdown home.
type Home struct {
	// Root is the repository root.
	Root string

	// Path is the place every item of this home goes to: "file.md", "file.md#Heading", or
	// "folder/", where each gets a file of its own.
	// A folder, a file or a heading that is not there yet is made. Empty means the home has no
	// place of its own: an item then names its doc (Item.To), which has to exist.
	Path string
}

// Send implements home.Home.
func (h *Home) Send(ctx context.Context, it home.Item) (home.Pointer, error) {
	if err := home.Check(it); err != nil {
		return "", err
	}
	target, own := h.Path, true
	if target == "" {
		target, own = strings.TrimSpace(it.To), false
	}
	if target == "" {
		// No catch-all file: one would become the pile this tool is there to prevent.
		return "", home.Refuse("%s goes to the doc it belongs in, and none was named", home.WithArticle(it.Kind)).
			Hint("name the file, and the heading if the file has sections: FILE or FILE#Heading; or a folder for a file of its own: FOLDER/")
	}
	if why := home.CheckPlace(target); why != "" {
		return "", home.Refuse("%q is not a doc of this repository: it is a path %s", target, why)
	}
	file, heading := home.SplitDoc(target)
	if err := home.Reachable(ctx); err != nil {
		return "", err
	}

	root, err := os.OpenRoot(h.Root)
	if err != nil {
		return "", home.Unreached("the repository at %s cannot be opened: %v", h.Root, reason(err))
	}
	defer root.Close()

	if home.IsFolder(file) {
		return sendFile(ctx, root, strings.TrimSuffix(file, "/"), own, it)
	}
	missing := home.Refuse("there is no file %s in the repository: %s goes to a doc that exists", file, home.WithArticle(it.Kind)).
		Hint("name the doc it belongs in by its path from the repository root")
	if err := directories(root, file, own, missing); err != nil {
		return "", err
	}
	unlock, err := lock(ctx, root, file)
	if err != nil {
		return "", err
	}
	defer unlock()

	old, mode, exists, err := read(root, file)
	if err != nil {
		return "", err
	}
	if !exists && !own {
		return "", missing
	}

	doc := split(old)
	var pre []string
	if !exists {
		pre = []string{"# " + heading1(file), ""}
	}
	at, section, err := place(doc.lines, heading, own, file)
	if err != nil {
		return "", err
	}
	content, line := splice(doc.raw, doc.lines, at, append(pre, section...), entry(it), doc.eol)

	if err := write(root, file, content, mode, exists); err != nil {
		return "", err
	}
	return home.Pointer(fmt.Sprintf("%s:%d", file, line)), nil
}

// text is a file as it is: every line with the end it has, which is written back untouched, and
// beside it the line's text, which is what is looked at.
type text struct {
	raw, lines []string
	eol        string // what an added line ends in
	mode       fs.FileMode
}

func split(content string) text {
	t := text{raw: strings.SplitAfter(content, "\n"), eol: "\n"}
	if t.raw[len(t.raw)-1] == "" {
		t.raw = t.raw[:len(t.raw)-1]
	}
	t.lines = make([]string, len(t.raw))
	for i, r := range t.raw {
		t.lines[i] = strings.TrimRight(r, "\r\n")
	}
	if strings.Contains(content, "\r\n") {
		t.eol = "\r\n"
	}
	return t
}

// firstLine is what an entry opens with, and what it is found by later (Trace).
func firstLine(it home.Item) string { return "**" + it.Day() + " · " + oneLine(it.Title) + "**" }

// ideaLine tells an idea from the tasks it stands among.
const ideaLine = "An idea: ask before you build it."

// entry is an item as the lines of one list item.
func entry(it home.Item) []string {
	lines := []string{"- " + firstLine(it)}
	body := func(said string) {
		for _, l := range strings.Split(strings.ReplaceAll(said, "\r\n", "\n"), "\n") {
			if l = strings.TrimRight(l, " \t\r"); l == "" {
				lines = append(lines, "")
			} else {
				lines = append(lines, "  "+l)
			}
		}
	}
	body(strings.TrimSpace(it.Why))
	if done := strings.TrimSpace(it.DoneWhen); done != "" {
		body("Done when: " + done)
	}
	body("Owner: " + oneLine(it.Owner))
	if it.Kind == "idea" {
		body(ideaLine)
	}
	if it.PartOf != "" {
		body("Part of " + oneLine(it.PartOf))
	}
	if it.Noticed != "" {
		body(oneLine(it.Noticed))
	}
	return lines
}

var atx = regexp.MustCompile(`^ {0,3}(#{1,6})[ \t]+(.*?)[ \t]*#*[ \t]*$`)

// headings returns the headings of a file that stand outside fenced code blocks: for
// each, its line, its level and its text.
type headingLine struct {
	line  int
	level int
	text  string
}

func headings(lines []string) []headingLine {
	var out []headingLine
	fence := ""
	for i, l := range lines {
		t := strings.TrimLeft(l, " ")
		if fence != "" {
			if strings.HasPrefix(t, fence) && strings.Trim(t, fence[:1]+" \t") == "" {
				fence = ""
			}
			continue
		}
		if len(l)-len(t) <= 3 && (strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~")) {
			fence = t[:3]
			continue
		}
		if m := atx.FindStringSubmatch(l); m != nil {
			out = append(out, headingLine{line: i, level: len(m[1]), text: strings.TrimSpace(m[2])})
		}
	}
	return out
}

// place finds the line an entry is inserted before: the end of the file, or the end of
// the section under a heading. A heading that is missing comes back as lines to write
// before the entry in a file that is this home's own, and is refused in a doc that an
// item named: a slip in the name of a section must not grow a second one.
func place(lines []string, heading string, own bool, file string) (at int, section []string, err error) {
	if heading == "" {
		return len(lines), nil, nil
	}
	found := headings(lines)
	for n, h := range found {
		if h.text != heading {
			continue
		}
		end := len(lines)
		for _, next := range found[n+1:] {
			if next.level <= h.level {
				end = next.line
				break
			}
		}
		return end, nil, nil
	}
	if own {
		return len(lines), []string{"## " + heading, ""}, nil
	}
	e := home.Refuse("%s has no heading %q", file, heading)
	var names []string
	for _, h := range found {
		if len(names) == 8 {
			names = append(names, fmt.Sprintf("%d more", len(found)-8))
			break
		}
		names = append(names, fmt.Sprintf("%q", h.text))
	}
	if len(names) > 0 {
		e.Hint("its headings are %s", strings.Join(names, ", "))
	} else {
		e.Hint("it has no headings: name the file alone, and the entry goes to its end")
	}
	return 0, nil, e
}

// splice writes the file anew with an entry before line at, and returns the content and
// the number, from one, of the line the entry starts on. raw are the file's lines with
// their ends and lines the same without; what stands before and after the entry is
// written back byte for byte. pre are lines to put in front of the entry, such as a
// heading the file does not have yet. The entry joins a list that ends where it goes,
// and is set off by one blank line from anything else and from what follows it; blank
// lines that stood there before are not kept on top of that.
func splice(raw, lines []string, at int, pre, entry []string, eol string) (string, int) {
	keep := len(trimBlank(lines[:at]))
	var b strings.Builder
	n := 0
	for _, r := range raw[:keep] {
		b.WriteString(r)
		n++
	}
	if keep > 0 && !strings.HasSuffix(raw[keep-1], "\n") {
		b.WriteString(eol)
	}
	add := func(l string) {
		b.WriteString(l + eol)
		n++
	}
	if keep > 0 && (len(pre) > 0 || !inList(lines[:keep])) {
		add("")
	}
	for _, l := range pre {
		add(l)
	}
	line := n + 1
	for _, l := range entry {
		add(l)
	}
	if at < len(raw) {
		add("")
		for _, r := range raw[at:] {
			b.WriteString(r)
		}
	}
	return b.String(), line
}

// inList reports whether the lines end inside a list: the last one is a list item, or
// belongs to one as an indented line.
func inList(lines []string) bool {
	for i := len(lines) - 1; i >= 0; i-- {
		l := lines[i]
		t := strings.TrimLeft(l, " ")
		switch {
		case strings.HasPrefix(t, "- ") || strings.HasPrefix(t, "* ") || strings.HasPrefix(t, "+ "):
			return len(l)-len(t) <= 3
		case l == "" || len(l)-len(t) >= 2:
			continue // a line inside an item, or between two of its paragraphs
		default:
			return false
		}
	}
	return false
}

func trimBlank(lines []string) []string {
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// heading1 is the title of a file this home makes, from the file's name: "Ideas" for
// docs/ideas.md.
func heading1(file string) string {
	name := strings.TrimSuffix(path.Base(file), path.Ext(file))
	name = strings.TrimSpace(strings.NewReplacer("-", " ", "_", " ").Replace(name))
	if name == "" {
		return "Notes"
	}
	return strings.ToUpper(name[:1]) + name[1:]
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// read returns what the file holds. A file that is not there is not an error.
func read(root *os.Root, file string) (text string, mode fs.FileMode, exists bool, err error) {
	info, err := root.Lstat(file)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "", 0o644, false, nil
	case err != nil:
		return "", 0, false, home.Unreached("%s cannot be looked at: %v", file, reason(err))
	case info.Mode()&fs.ModeSymlink != 0:
		// Writing through a link would replace the link by a file, or write somewhere
		// nobody named.
		return "", 0, false, home.Refuse("%s is a symbolic link, and an entry is not written through one", file).
			Hint("name the file the link leads to")
	case info.IsDir():
		return "", 0, false, home.Refuse("%s is a directory, not a file", file)
	case !info.Mode().IsRegular():
		return "", 0, false, home.Refuse("%s is not a regular file", file)
	case info.Size() > MaxFileBytes:
		return "", 0, false, home.Refuse("%s is larger than %d MiB, and an entry is not added to a file of that size", file, MaxFileBytes>>20)
	}
	f, err := root.Open(file)
	if err != nil {
		return "", 0, false, home.Unreached("%s cannot be read: %v", file, reason(err))
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxFileBytes+1))
	switch {
	case err != nil:
		return "", 0, false, home.Unreached("%s cannot be read: %v", file, reason(err))
	case len(data) > MaxFileBytes:
		return "", 0, false, home.Refuse("%s is larger than %d MiB, and an entry is not added to a file of that size", file, MaxFileBytes>>20)
	}
	return string(data), info.Mode().Perm(), true, nil
}

// directories makes sure that every directory on the way to a file is a real directory
// of the repository. One that is a symbolic link is refused: inside the root a link can
// lead anywhere, into .git as well, and the entry would be written where nobody named.
// One that is missing is made for a file that is the home's own, and is the end of the
// road for a doc that an item named.
func directories(root *os.Root, file string, own bool, missing *home.Error) error {
	if path.Dir(file) == "." {
		return nil
	}
	dir := ""
	for _, part := range strings.Split(path.Dir(file), "/") {
		dir = path.Join(dir, part)
		info, err := root.Lstat(dir)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			if !own {
				return missing
			}
			if err := root.Mkdir(dir, 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
				return home.Unreached("the directory %s cannot be made: %v", dir, reason(err))
			}
		case err != nil:
			return home.Unreached("%s cannot be looked at: %v", dir, reason(err))
		case info.Mode()&fs.ModeSymlink != 0:
			return home.Refuse("%s is a symbolic link, and an entry is not written through one", dir).
				Hint("name the doc by the path of the directory the link leads to")
		case !info.IsDir():
			return home.Refuse("%s is not a directory", dir)
		}
	}
	return nil
}

// write puts the new content in place: into a new file beside the target, which then
// takes the target's name, so that a reader sees the old file or the new one and never
// half.
//
// The new file has a random name and must not exist yet. A name that could be foreseen
// could be a link that someone put in the way, and opening it would write the content
// wherever the link leads; a name that has to be new cannot be one. And the file never
// comes out executable, whatever the old one was: a doc is read, not run.
func write(root *os.Root, file, content string, mode fs.FileMode, exists bool) error {
	if len(content) > MaxFileBytes {
		return home.Refuse("%s would grow beyond %d MiB with this entry", file, MaxFileBytes>>20)
	}
	perm := mode.Perm() & 0o666
	if perm&0o600 == 0 {
		perm = 0o644
	}
	var (
		tmp string
		f   *os.File
		err error
	)
	for range 8 {
		var random [6]byte
		rand.Read(random[:])
		tmp = file + "." + hex.EncodeToString(random[:]) + ".new"
		if f, err = root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm); !errors.Is(err, fs.ErrExist) {
			break
		}
	}
	if err != nil {
		return home.Unreached("%s cannot be written: %v", file, reason(err)).
			Hint("check that the file and its directory can be written by the user who runs the command")
	}
	_, err = io.WriteString(f, content)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && exists {
		// The file keeps who may read and write it.
		root.Chmod(tmp, perm)
	}
	if err == nil {
		err = root.Rename(tmp, file)
	}
	if err != nil {
		root.Remove(tmp)
		return home.Unreached("%s cannot be written: %v", file, reason(err)).
			Hint("check that the file and its directory can be written by the user who runs the command")
	}
	return nil
}

// How long a writer waits for another one, and when a lock is taken for left behind.
const (
	lockWait   = 5 * time.Second
	lockStale  = 30 * time.Second
	lockDenied = 500 * time.Millisecond // how long a failure that is not "taken" is tried again
)

// makeLock makes the lock file, which must not be there. A variable so that a test can say
// what the system answers.
var makeLock = func(root *os.Root, name string) (*os.File, error) {
	return root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
}

// lock keeps two sessions in one working tree from adding to a file at the same moment,
// where the second would write the file back without the first one's entry. The lock is
// a file beside the target that exists while a writer works. One left behind by a
// writer that was killed is taken over once it is older than any writer takes.
func lock(ctx context.Context, root *os.Root, file string) (unlock func(), err error) {
	name := file + ".lock"
	begin := time.Now()
	var denied time.Time // since when every answer was something else than "taken"
	for {
		f, err := makeLock(root, name)
		if err == nil {
			f.Close()
			return func() { root.Remove(name) }, nil
		}
		held := errors.Is(err, fs.ErrExist)
		if held {
			denied = time.Time{}
			if info, serr := root.Lstat(name); serr == nil && time.Since(info.ModTime()) > lockStale {
				root.Remove(name)
				continue
			}
		} else if denied.IsZero() {
			denied = time.Now()
		}
		// A lock that another writer is removing at this moment is reported by Windows
		// as a file that may not be touched, not as one that exists. So any failure is
		// tried again for a short while before it is taken for what it says. That while
		// begins with the failure: the time spent waiting for other writers is no part of it.
		switch {
		case time.Since(begin) > lockWait:
			return nil, home.Unreached("%s is being written by another session", file).
				Hint("send the item again in a moment; if no session is writing, delete %s", name)
		case !held && time.Since(denied) > lockDenied:
			return nil, home.Unreached("%s cannot be written: %v", file, reason(err)).
				Hint("check that the file's directory can be written by the user who runs the command")
		}
		select {
		case <-ctx.Done():
			return nil, home.Reachable(ctx)
		case <-time.After(5 * time.Millisecond):
		}
	}
}

// reason strips the path from a file error: the message around it names the file.
func reason(err error) error {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err
	}
	var le *os.LinkError
	if errors.As(err, &le) {
		return le.Err
	}
	return err
}
