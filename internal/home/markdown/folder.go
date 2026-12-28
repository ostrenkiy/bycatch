package markdown

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ostrenkiy/bycatch/internal/home"
)

// A folder as the place of a kind: every entry is a file of its own, such as
// docs/decisions/2026-12-22-keep-the-v1-importer-until-march.md:
//
//	# Keep the v1 importer until March
//
//	2026-12-22 · Owner: ana
//
//	Two customers still send v1 files.
//
// The pointer is the path alone, which stays true whatever is added to the folder.

const (
	maxSlug  = 80   // bytes of a title in the name of a file
	maxTries = 50   // files of one name and day
	maxFiles = 1000 // files of a folder that Entries reads, the newest first
	maxHead  = 4096 // bytes of a file in which its title is looked for
)

// titleLine is what the file of an entry opens with, and what it is found by later (Trace).
func titleLine(it home.Item) string { return "# " + oneLine(it.Title) }

// fileOf is an item as the text of its file.
func fileOf(it home.Item) string {
	var b strings.Builder
	b.WriteString(titleLine(it) + "\n\n" + it.Day() + " · Owner: " + oneLine(it.Owner) + "\n\n")
	if it.Kind == "idea" {
		b.WriteString(ideaLine + "\n\n")
	}
	for _, l := range strings.Split(strings.TrimSpace(strings.ReplaceAll(it.Why, "\r\n", "\n")), "\n") {
		b.WriteString(strings.TrimRight(l, " \t\r") + "\n")
	}
	if done := strings.TrimSpace(strings.ReplaceAll(it.DoneWhen, "\r\n", "\n")); done != "" {
		b.WriteString("\nDone when: " + done + "\n")
	}
	if it.PartOf != "" {
		b.WriteString("\nPart of " + oneLine(it.PartOf) + "\n")
	}
	if it.Noticed != "" {
		b.WriteString("\n" + oneLine(it.Noticed) + "\n")
	}
	return b.String()
}

// nameOf is the name of an entry's file without its ending: the day, and the title in the
// letters and digits it has. A title that does not fit, or has none, is told from others that
// begin alike by a few digits made from the whole of it: two branches cannot see each other's
// files, and the same name in both would clash.
func nameOf(it home.Item) string {
	title := oneLine(it.Title)
	var b strings.Builder
	gap := false
	whole := true
	for _, r := range strings.ToLower(title) {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && !(unicode.IsMark(r) && b.Len() > 0 && !gap) {
			gap = true
			continue
		}
		n := utf8.RuneLen(r)
		if gap && b.Len() > 0 {
			n++
		}
		if b.Len()+n > maxSlug {
			whole = false
			break
		}
		if gap && b.Len() > 0 {
			b.WriteByte('-')
		}
		gap = false
		b.WriteRune(r)
	}
	name := it.Day()
	if b.Len() > 0 {
		name += "-" + b.String()
	}
	if b.Len() == 0 || !whole {
		sum := sha256.Sum256([]byte(title))
		name += "-" + hex.EncodeToString(sum[:3])
	}
	return name
}

// sendFile writes an item into a new file of a folder. A file that is there is never touched:
// a second entry of the same day and title gets a number.
func sendFile(ctx context.Context, root *os.Root, folder string, own bool, it home.Item) (home.Pointer, error) {
	missing := home.Refuse("there is no folder %s in the repository: %s goes to a place that exists", folder, home.WithArticle(it.Kind)).
		Hint("name a folder or a doc by its path from the repository root")
	content, name := fileOf(it), nameOf(it)
	if err := directories(root, folder+"/"+name, own, missing); err != nil {
		return "", err
	}
	for n := 1; n <= maxTries; n++ {
		file := folder + "/" + name + ".md"
		if n > 1 {
			file = folder + "/" + name + "-" + strconv.Itoa(n) + ".md"
		}
		done, err := writeNew(ctx, root, file, content)
		if err != nil {
			return "", err
		}
		if done {
			return home.Pointer(file), nil
		}
	}
	return "", home.Refuse("%s has %d entries of this day and title already", folder, maxTries).Hint("give the item another title")
}

// writeNew writes a file unless there is something of that name, a link included.
func writeNew(ctx context.Context, root *os.Root, file, content string) (done bool, err error) {
	unlock, err := lock(ctx, root, file)
	if err != nil {
		return false, err
	}
	defer unlock()
	switch _, err := root.Lstat(file); {
	case err == nil:
		return false, nil
	case !errors.Is(err, fs.ErrNotExist):
		return false, home.Unreached("%s cannot be looked at: %v", file, reason(err))
	}
	return true, write(root, file, content, 0o644, false)
}

// filesIn lists the entries of a folder, the last by name first, which are the newest where
// names begin with a day or a number. Files of details and a README are no entries. A file is
// called by its first heading, and by its name where it has none. unread counts what may hold
// entries too and is not listed: files beyond the most, folders in it, and links.
func filesIn(ctx context.Context, root *os.Root, folder string) (out []home.Entry, unread int, err error) {
	// A linked directory is not looked through, as nothing is written into one. One that is
	// not there yet has no entries.
	switch err := directories(root, folder+"/x", false, home.Refuse("missing")); {
	case err != nil && home.IsRefused(err):
		return nil, 0, nil
	case err != nil:
		return nil, 0, err
	}
	d, err := root.Open(folder)
	if err != nil {
		return nil, 0, home.Unreached("%s cannot be looked through: %v", folder, reason(err))
	}
	defer d.Close()
	list, err := d.ReadDir(-1)
	if err != nil {
		return nil, 0, home.Unreached("%s cannot be looked through: %v", folder, reason(err))
	}
	var names []string
	for _, e := range list {
		low := strings.ToLower(e.Name())
		ext := path.Ext(low)
		_, details := quietFile(low)
		page := (ext == ".md" || ext == ".markdown") && !details && strings.TrimSuffix(low, ext) != "readme"
		switch {
		case e.IsDir(), page && !e.Type().IsRegular():
			unread++
		case page:
			names = append(names, e.Name())
		}
	}
	slices.Sort(names)
	slices.Reverse(names)
	if n := len(names) - maxFiles; n > 0 {
		names, unread = names[:maxFiles], unread+n
	}
	for _, name := range names {
		if err := home.Reachable(ctx); err != nil {
			return nil, 0, err
		}
		out = append(out, home.Entry{Title: titleOf(root, folder+"/"+name), Pointer: home.Pointer(folder + "/" + name)})
	}
	return out, unread, nil
}

// titleOf is the first heading of a file, or its name.
func titleOf(root *os.Root, file string) string {
	if f, err := root.Open(file); err == nil {
		defer f.Close()
		head, _ := io.ReadAll(io.LimitReader(f, maxHead))
		if found := headings(split(string(head)).lines); len(found) > 0 && found[0].text != "" {
			return found[0].text
		}
	}
	return strings.TrimSuffix(path.Base(file), path.Ext(file))
}
