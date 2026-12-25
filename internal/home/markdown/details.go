package markdown

import (
	"context"
	"math"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/ostrenkiy/bycatch/internal/home"
	"github.com/ostrenkiy/bycatch/internal/home/watch"
)

// The quiet place of a document is a second file beside it: docs/login.details.md for
// docs/login.md. Whoever opens the document finds a link there, and an agent that reads the
// document does not load every detail with it. Details of a section or of an entry stand in the
// second file under a heading of the same name.

// quietMark is what the name of a file of details has before its ending.
const quietMark = ".details"

// quietFile is the file of details of a document. That of a file of details is itself.
func quietFile(file string) (quiet string, itself bool) {
	ext := path.Ext(file)
	stem := strings.TrimSuffix(file, ext)
	if strings.HasSuffix(strings.ToLower(stem), quietMark) {
		return file, true
	}
	return stem + quietMark + ext, false
}

var atLine = regexp.MustCompile(`^(.*\.(?i:md|markdown)):(\d{1,7})$`)

// larger takes the name of a larger item apart: FILE, FILE#Heading, or FILE:LINE, which is how
// a pointer of this home names an entry.
func larger(under string) (file, heading string, line int) {
	if m := atLine.FindStringSubmatch(under); m != nil {
		n, _ := strconv.Atoi(m[2])
		return m[1], "", n
	}
	file, heading = home.SplitDoc(under)
	return file, heading, 0
}

// Holds implements home.Quiet.
func (h *Home) Holds(under string) bool {
	file, _, _ := larger(under)
	switch strings.ToLower(path.Ext(file)) {
	case ".md", ".markdown":
		return home.CheckPath(file) == ""
	}
	return false
}

// AddDetail implements home.Quiet.
func (h *Home) AddDetail(ctx context.Context, under string, d home.Detail) (home.Added, error) {
	file, heading, at := larger(under)
	if why := home.CheckDoc(file); why != "" {
		return home.Added{}, home.Refuse("%q has no place for details: it is a path %s", file, why).
			Hint("name the document that the detail is about")
	}
	if err := home.Reachable(ctx); err != nil {
		return home.Added{}, err
	}
	root, err := os.OpenRoot(h.Root)
	if err != nil {
		return home.Added{}, home.Unreached("the repository at %s cannot be opened: %v", h.Root, reason(err))
	}
	defer root.Close()

	quiet, itself := quietFile(file)
	missing := home.Refuse("there is no file %s in the repository, so nothing can be a detail of it", file).
		Hint("name a document that is there, or a file of details for the topic: docs/TOPIC%s.md", quietMark)
	if err := directories(root, file, itself, missing); err != nil {
		return home.Added{}, err
	}
	// The document is locked first and its details second, by everybody, so nobody waits for
	// somebody who waits for them.
	unlock, err := lock(ctx, root, file)
	if err != nil {
		return home.Added{}, err
	}
	defer unlock()

	added := home.Added{Under: heading}
	var doc text
	var part region
	if !itself {
		content, mode, exists, err := read(root, file)
		if err != nil {
			return home.Added{}, err
		}
		if !exists {
			return home.Added{}, missing
		}
		doc = split(content)
		doc.mode = mode
		if part, err = doc.find(file, heading, at); err != nil {
			return home.Added{}, err
		}
		added.Under = part.name
		unlockQuiet, err := lock(ctx, root, quiet)
		if err != nil {
			return home.Added{}, err
		}
		defer unlockQuiet()
	} else if at > 0 {
		return home.Added{}, home.Refuse("%s is a file of details, and a detail has none of its own", file).
			Hint("name the file, or a heading in it: %s#Heading", file)
	}

	old, mode, exists, err := read(root, quiet)
	if err != nil {
		return home.Added{}, err
	}
	if !exists {
		title := strings.TrimSuffix(path.Base(quiet), path.Ext(quiet))
		old = "# " + heading1(title[:len(title)-len(quietMark)]+".md") + ": details\n"
	}
	content, line, fresh := AddDetail(old, added.Under, d)
	if fresh {
		if err := write(root, quiet, content, mode, exists); err != nil {
			return home.Added{}, err
		}
	}
	files := quiet
	if !itself {
		if linked, changed := doc.link(part, path.Base(quiet)); changed {
			if err := write(root, file, linked, doc.mode, true); err != nil {
				return home.Added{}, err
			}
			files = file + " and " + quiet
		}
	}
	added.Pointer = home.Pointer(quiet + ":" + strconv.Itoa(line))
	added.Trace = watch.Trace(h.Root, quiet, d.Line())
	added.Next = "commit " + files + " with the work it belongs to: until then only this working tree has the detail"
	return added, nil
}

// AddDetail adds a detail to a text, as the last item of the list under a heading, and returns
// the text and the number, from one, of the detail's line. A heading that is not there is made
// at the end; an empty one means the part before the first section. The rest of the text stays
// as it is, byte for byte. fresh is false, and nothing was added, where the detail is there
// already, of whatever day.
func AddDetail(old, heading string, d home.Detail) (content string, line int, fresh bool) {
	t := split(old)
	from, to := 0, len(t.lines)
	var pre []string
	found := headings(t.lines)
	if heading == "" {
		for _, h := range found {
			if h.level > 1 {
				to = h.line
				break
			}
		}
	} else {
		to, pre, _ = place(t.lines, heading, true, "")
		from = to
		for _, h := range found {
			if h.text == heading {
				from = h.line
				break
			}
		}
	}
	for i := from; i < to; i++ {
		if _, said, ok := strings.Cut(t.lines[i], " · "); ok && strings.HasPrefix(t.lines[i], "- ") && strings.TrimSpace(said) == d.Text {
			return old, i + 1, false
		}
	}
	content, line = splice(t.raw, t.lines, to, pre, []string{"- " + d.Line()}, t.eol)
	return content, line, true
}

// region is the part of a document that is a larger item: the lines from from up to, and
// without, to.
type region struct {
	name     string // its heading, or the title of the entry; empty for the whole document
	from, to int
	entry    bool // an item of a list
}

var (
	bold  = regexp.MustCompile(`^ {0,3}[-*+] +\*\*(.+?)\*\*`)
	dated = regexp.MustCompile(`^\d{4}-\d{2}-\d{2} · `)

	opened = regexp.MustCompile(`^ {0,3}[-*+] +\*\*`)         // a bold title that may end on a later line
	item   = regexp.MustCompile(`^(?:[-*+]|\d{1,9}[.)]) +\S`) // an item of a list that is in no other
	row    = regexp.MustCompile(`^\|.*\|`)                    // a row of a table
	ruler  = regexp.MustCompile(`^\|[ :|-]+\|\s*$`)           // the line under its head
)

// find finds a larger item: the section under a heading, or what stands at a line, or the
// whole document. at counts from one; 0 is none.
func (t text) find(file, heading string, at int) (region, error) {
	switch {
	case heading != "":
		to, _, err := place(t.lines, heading, false, file)
		if err != nil {
			return region{}, err
		}
		return region{name: heading, to: to, from: t.heading(heading)}, nil
	case at == 0:
		return region{to: len(t.lines)}, nil
	case at > len(t.lines):
		return region{}, home.Refuse("%s has no line %d: it has %d", file, at, len(t.lines)).
			Hint("name the item by the line it starts on now, or the section: %s#Heading", file)
	}
	// Up from the line to the first line of its entry.
	for i := at - 1; i >= 0; i-- {
		l := t.lines[i]
		if m := bold.FindStringSubmatch(l); m != nil {
			to := i + 1
			for to < len(t.lines) && (strings.TrimSpace(t.lines[to]) == "" || strings.HasPrefix(t.lines[to], "  ")) {
				to++
			}
			to = i + 1 + len(trimBlank(t.lines[i+1:to]))
			return region{name: dated.ReplaceAllString(m[1], ""), from: i, to: to, entry: true}, nil
		}
		if strings.TrimSpace(l) != "" && !strings.HasPrefix(l, "  ") {
			break
		}
	}
	// No entry: the section it is in. The title of the document names no section.
	name := ""
	for _, h := range headings(t.lines) {
		if h.line < at {
			name = h.text
			if h.level == 1 {
				name = ""
			}
		}
	}
	if name == "" {
		return region{to: len(t.lines)}, nil
	}
	return t.find(file, name, 0)
}

func (t text) heading(name string) int {
	for _, h := range headings(t.lines) {
		if h.text == name {
			return h.line
		}
	}
	return 0
}

// link makes the larger item name the file of its details, unless it does already.
func (t text) link(r region, name string) (content string, changed bool) {
	target := name
	if strings.ContainsAny(name, " ()") {
		target = "<" + name + ">"
	}
	link := "](" + target + ")"
	for _, l := range t.lines[r.from:r.to] {
		if strings.Contains(l, link) {
			return "", false
		}
	}
	line := "Details: [" + name + link
	if !r.entry {
		content, _ = splice(t.raw, t.lines, r.to, nil, []string{line}, t.eol)
		if inList(trimBlank(t.lines[:r.to])) {
			// Right below a list the line would belong to its last item.
			content, _ = splice(t.raw, t.lines, r.to, []string{line}, nil, t.eol)
		}
		return content, true
	}
	var b strings.Builder
	for i, raw := range t.raw {
		b.WriteString(raw)
		if i == r.to-1 {
			if !strings.HasSuffix(raw, "\n") {
				b.WriteString(t.eol)
			}
			b.WriteString("  " + line + t.eol)
		}
	}
	return b.String(), true
}

// Entries implements home.Reader: the entries of the home's own file or folder. A home without one has
// nothing to look through before an item names its doc.
func (h *Home) Entries(ctx context.Context) ([]home.Entry, error) {
	if folder, ok := h.folder(); ok {
		root, err := h.open(ctx)
		if err != nil {
			return nil, err
		}
		defer root.Close()
		entries, _, err := filesIn(ctx, root, folder)
		return entries, err
	}
	content, file, err := h.content(ctx)
	if err != nil {
		return nil, err
	}
	entries, _ := entriesOf(file, split(content).lines)
	return entries, nil
}

// Most is where Entries stops: a folder is read up to a number of files, and a file to its end.
func (h *Home) Most() int {
	if _, ok := h.folder(); ok {
		return maxFiles
	}
	return math.MaxInt
}

// Unread counts the lines of the file that may be items and that Entries does not list: list
// items without a bold title, and rows of tables; in a folder what filesIn leaves out. Whoever
// counts what is there has to know.
func (h *Home) Unread(ctx context.Context) (int, error) {
	if folder, ok := h.folder(); ok {
		root, err := h.open(ctx)
		if err != nil {
			return 0, err
		}
		defer root.Close()
		_, unread, err := filesIn(ctx, root, folder)
		return unread, err
	}
	_, unread, err := h.lines(ctx)
	return unread, err
}

// folder is the folder of the home, without its slash, where every entry has a file of its own.
func (h *Home) folder() (string, bool) {
	if !home.IsFolder(h.Path) || home.CheckPlace(h.Path) != "" {
		return "", false
	}
	return strings.TrimSuffix(strings.TrimSpace(h.Path), "/"), true
}

// open opens the repository, for reading what is in it.
func (h *Home) open(ctx context.Context) (*os.Root, error) {
	if err := home.Reachable(ctx); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(h.Root)
	if err != nil {
		return nil, home.Unreached("the repository at %s cannot be opened: %v", h.Root, reason(err))
	}
	return root, nil
}

// content reads the file of the home; without one, and without a file, it is empty.
func (h *Home) content(ctx context.Context) (content, file string, err error) {
	file, _ = home.SplitDoc(h.Path)
	if file == "" || home.CheckDoc(file) != "" {
		return "", "", nil
	}
	root, err := h.open(ctx)
	if err != nil {
		return "", "", err
	}
	defer root.Close()
	content, _, _, err = read(root, file)
	return content, file, err
}

// titleLines is over how many lines a bold title may be wrapped.
const titleLines = 4

// entriesOf reads the entries: list items that open with a bold title, which may be wrapped.
// The other lines that may be items are counted.
func entriesOf(file string, lines []string) (out []home.Entry, unread int) {
	for i, l := range lines {
		m := bold.FindStringSubmatch(l)
		if m == nil && opened.MatchString(l) {
			wrapped := l
			for _, next := range lines[i+1 : min(len(lines), i+titleLines)] {
				if next = strings.TrimSpace(next); next == "" || item.MatchString(next) {
					break
				}
				wrapped += " " + next
				if m = bold.FindStringSubmatch(wrapped); m != nil {
					break
				}
			}
		}
		switch {
		case m != nil:
			out = append(out, home.Entry{Title: dated.ReplaceAllString(m[1], ""), Pointer: home.Pointer(file + ":" + strconv.Itoa(i+1))})
		case item.MatchString(l):
			unread++
		case row.MatchString(l) && i > 0 && row.MatchString(lines[i-1]) && !ruler.MatchString(l):
			unread++ // every row but the head, which is the first
		}
	}
	return out, unread
}
