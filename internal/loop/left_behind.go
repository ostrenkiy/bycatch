package loop

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/project"
	"github.com/ostrenkiy/bycatch/internal/rules"
	"github.com/ostrenkiy/bycatch/internal/secret"
)

// What was noticed during a change matters most to those who review it. Where a project wants it,
// one comment on the change names what was noticed and not done (issue 135). The agent writes it. The
// loop says only what may stand there, and is careful: others read it, and what it names has to be
// where they can look anyway.

// LeftBehind is what a branch left behind that the readers of its change can look up.
type LeftBehind struct {
	Branch string     `json:"branch"`
	Items  []LeftItem `json:"items"`

	// Hidden is how many more went to a place that the readers may not see.
	Hidden int `json:"hidden,omitempty"`
}

// LeftItem is one of them. Its title is not here: the inbox lets go of it when the item goes
// home, and the entry can have a better one by now.
type LeftItem struct {
	Ref     string    `json:"ref"`
	Kind    string    `json:"kind,omitempty"`
	Address string    `json:"address"`
	Noticed time.Time `json:"noticed"`
	Day     string    `json:"-"` // the day of Noticed where the caller is
}

// keptKinds are the kinds that record something. Nothing about them is left to do, and one in a file is part of
// the change that its readers have in front of them.
var keptKinds = []string{"decision", "fact", "rule", "procedure", "plan"}

// entryPath is an entry in the tracker of a repository, behind the path of the repository. Its other
// pages are left out, because some are not for everybody: a report of a security hole, for one.
var entryPath = regexp.MustCompile(`^/(?:-/)?(?:issues|work_items|discussions)/\d+/?$`)

// LeftBehind lists what was noticed on a branch and went home, each entry once, in the order it was noted.
// repositories are the addresses of the code, as project.CleanAddress writes them.
func (l *Loop) LeftBehind(ctx context.Context, branch string, repositories []string) (LeftBehind, error) {
	out := LeftBehind{Branch: branch, Items: []LeftItem{}}
	if branch == "" {
		return out, nil
	}
	seen := map[string]bool{}
	for f := (buffer.Filter{Branch: branch}); ; {
		items, err := l.Buffer.Find(ctx, f)
		if err != nil {
			return LeftBehind{}, err
		}
		for _, it := range items {
			f.After = it.ID
			if !behind(it) || seen[it.Pointer] {
				continue
			}
			seen[it.Pointer] = true
			if !l.readersSee(it.Pointer, repositories) {
				out.Hidden++
				continue
			}
			out.Items = append(out.Items, LeftItem{it.Ref, it.Kind, it.Pointer, noticedAt(it).UTC(), l.noticedDay(it).Format(time.DateOnly)})
		}
		if len(items) < buffer.FindMost {
			return out, nil
		}
	}
}

// ForReaders reports whether a sorted item belongs into the comment on its change.
func (l *Loop) ForReaders(it buffer.Item, repositories []string) bool {
	return it.Origin.Branch != "" && behind(it) && l.readersSee(it.Pointer, repositories)
}

// behind reports whether an item went home and is still to be done there. A detail is not worth the
// readers' time.
func behind(it buffer.Item) bool {
	return (it.Outcome == buffer.Sent || it.Outcome == buffer.Placed) &&
		!strings.HasSuffix(it.Pointer, detailsPart) && !slices.Contains(keptKinds, it.Kind)
}

// readersSee reports whether everybody who reads the code can look at an address. In doubt they cannot.
func (l *Loop) readersSee(where string, repositories []string) bool {
	if !l.Rules.TellsReaders() || secret.Likely(where) {
		return false
	}
	if file, ok := l.repositoryFile(where); ok {
		// An address in words can look like the name of a file.
		info, err := os.Lstat(filepath.Join(l.Rules.Root, filepath.FromSlash(file)))
		return err == nil && info.Mode().IsRegular()
	}
	u, err := url.Parse(where)
	if err != nil || u.Host == "" || u.User != nil || u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	if l.Rules.LeftBehind == rules.LeftBehindAll {
		return true
	}
	for _, r := range repositories {
		// The path of the entry is behind that of the repository, which can lie in groups of groups.
		host, path, ok := strings.Cut(r, "/")
		if !ok || len(u.Path) < len(path)+1 {
			continue
		}
		at, rest := u.Path[:len(path)+1], u.Path[len(path)+1:]
		if entryPath.MatchString(rest) && project.CleanAddress("https://"+u.Host+at) == host+"/"+path {
			return true
		}
	}
	return false
}
