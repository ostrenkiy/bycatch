package markdown

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path"
	"strings"
	"unicode"

	"github.com/ostrenkiy/bycatch/internal/home"
)

// Test implements home.Tester with a file of its own, in the folder where the entries go. A file of
// the person's is only looked at, never changed.
func (h *Home) Test(ctx context.Context, title string) (home.Tested, error) {
	var done home.Tested
	if err := home.Reachable(ctx); err != nil {
		return done, err
	}
	if h.Path != "" {
		if why := home.CheckPlace(h.Path); why != "" {
			return done, home.Refuse("%q is not a doc of this repository: it is a path %s", h.Path, why)
		}
	}
	root, err := os.OpenRoot(h.Root)
	if err != nil {
		return done, home.Unreached("the repository cannot be opened: %v", reason(err))
	}
	defer root.Close()

	place, _, _ := strings.Cut(h.Path, "#")
	folder := path.Clean(strings.TrimSuffix(place, "/"))
	if !home.IsFolder(place) {
		folder = path.Dir(place)
	}
	if place == "" {
		folder = "."
	}
	done.Site = folder + "/"
	if folder == "." {
		done.Site = "the top of the repository"
	}
	name := strings.Join(strings.FieldsFunc(strings.ToLower(title), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}), "-") + ".md"
	file := path.Join(folder, name)

	// The folders that the test makes go with it.
	var mine []string
	for dir := folder; dir != "."; dir = path.Dir(dir) {
		if _, err := root.Lstat(dir); !errors.Is(err, fs.ErrNotExist) {
			break
		}
		mine = append(mine, dir)
	}
	clean := func() error {
		err := root.Remove(file)
		for _, dir := range mine {
			root.Remove(dir)
		}
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	content := "# " + oneLine(title) + "\n"
	if err := directories(root, file, true, nil); err != nil {
		clean()
		return done, err
	}
	if made, err := writeNew(ctx, root, file, content); err != nil {
		clean()
		return done, err
	} else if !made {
		return done, home.Refuse("%s is there already", file)
	}
	done.At = home.Pointer(file)
	text, _, _, err := read(root, file)
	if err == nil && place != "" && !home.IsFolder(place) {
		_, _, _, err = read(root, place) // a link, or a file too large to add to, takes no entry
	}
	if gone := clean(); gone != nil {
		done.Left = "the file could not be deleted: " + reason(gone).Error()
	}
	if err != nil {
		return done, err
	}
	if text != content {
		return done, home.Unreached("%s did not hold what was written", file)
	}
	return done, nil
}
