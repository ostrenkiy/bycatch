package markdown

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/home"
)

func listing(t *testing.T, root string) (out []string) {
	t.Helper()
	filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		rel, _ := filepath.Rel(root, p)
		text := ""
		if err == nil && !info.IsDir() {
			data, _ := os.ReadFile(p)
			text = string(data)
		}
		out = append(out, filepath.ToSlash(rel)+"="+text)
		return nil
	})
	return out
}

// A test leaves the repository as it was, folders included, and never changes a file.
func TestTheTestNoteGoesAgain(t *testing.T) {
	for _, tt := range []struct{ path, site string }{
		{"docs/tasks/", "docs/tasks/"}, {"docs/decisions.md", "docs/"}, {"new/deep/ideas.md#Later", "new/deep/"},
		{"TODO.md", "the top of the repository"}, {"", "the top of the repository"},
	} {
		root := t.TempDir()
		put(t, root, "docs/decisions.md", "# Decisions\n\n- **One**\n")
		before := listing(t, root)
		done, err := (&Home{Root: root, Path: tt.path}).Test(context.Background(), "Test note ABC234, please ignore")
		if err != nil || done.Site != tt.site || done.Left != "" || !strings.HasSuffix(string(done.At), "test-note-abc234-please-ignore.md") {
			t.Errorf("%q: %+v, %v", tt.path, done, err)
		}
		if after := listing(t, root); !reflect.DeepEqual(after, before) {
			t.Errorf("%q leaves\n%q\nwhere there was\n%q", tt.path, after, before)
		}
	}
}

func TestTheTestSaysWhatIsWrong(t *testing.T) {
	root, elsewhere := t.TempDir(), t.TempDir()
	put(t, root, "docs", "a file, and no folder")
	links := os.Symlink(elsewhere, filepath.Join(root, "linked")) == nil
	for path, want := range map[string]string{"docs/tasks/": "is not a directory", "../x/": "not a doc of this repository", "linked/": "is a symbolic link"} {
		if path == "linked/" && !links {
			continue
		}
		before := listing(t, root)
		_, err := (&Home{Root: root, Path: path}).Test(context.Background(), "Test note ABC234")
		var e *home.Error
		if !errors.As(err, &e) || !strings.Contains(e.Message, want) {
			t.Errorf("%q: %v, want %q", path, err, want)
		}
		if after := listing(t, root); !reflect.DeepEqual(after, before) {
			t.Errorf("%q leaves %q", path, after)
		}
	}
	if left := listing(t, elsewhere); len(left) != 1 {
		t.Errorf("written through the link: %q", left)
	}
}
