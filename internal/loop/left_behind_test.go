package loop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

// Issue 135: only what the readers of a change can look at anyway is named to them.
func TestOnlyWhatReadersCanSeeIsLeftBehind(t *testing.T) {
	code := []string{"github.com/acme/shop", "git.example.org/group/sub/app"}
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "docs", "todo.md"), []byte("# Later\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for where, want := range map[string]string{
		"https://github.com/acme/shop/issues/12":                    rules.LeftBehindRepository,
		"https://github.com/Acme/Shop/issues/12":                    rules.LeftBehindRepository,
		"https://github.com/acme/shop/discussions/3":                rules.LeftBehindRepository,
		"https://git.example.org/group/sub/app/-/issues/4":          rules.LeftBehindRepository,
		"https://git.example.org/group/sub/app/-/work_items/4":      rules.LeftBehindRepository,
		"docs/todo.md#Later":                                        rules.LeftBehindRepository,
		"https://github.com/acme/shop/security/advisories/GHSA-1":   rules.LeftBehindAll,
		"https://github.com/acme/shop-private/issues/12":            rules.LeftBehindAll,
		"https://github.com/acme/shop/../secret/issues/12":          rules.LeftBehindAll,
		"https://github.com.example.org/acme/shop/issues/12":        rules.LeftBehindAll,
		"https://linear.app/acme/issue/ENG-12/x":                    rules.LeftBehindAll,
		"https://ana:pw@github.com/acme/shop/issues/12":             "",
		"https://wiki.example.org/x?token=8f3kQz91LmT7vB2nXc5RwY0p": "",
		"/home/ana/notes.md":                                        "",
		"../elsewhere/notes.md":                                     "",
		"an entry in my own notes: call Ben":                        "",
	} {
		for _, setting := range rules.LeftBehinds {
			l := &Loop{Rules: &rules.Rules{Root: root, LeftBehind: setting}}
			seen := setting == rules.LeftBehindAll && want != "" || setting == rules.LeftBehindRepository && want == setting
			if got := l.readersSee(where, code); got != seen {
				t.Errorf("%s with %s: seen %v, want %v", where, setting, got, seen)
			}
		}
	}
}

func TestLeftBehindOnABranch(t *testing.T) {
	w := newWorld(t)
	w.rules.LeftBehind = rules.LeftBehindRepository
	l := w.agent()
	note := func(branch, title, kind string) int64 {
		t.Helper()
		e, err := l.Note(ctx, NoteArgs{Title: title, Why: "seen", Kind: kind, Origin: buffer.Origin{Branch: branch}})
		if err != nil {
			t.Fatal(err)
		}
		return e.ID
	}
	place := func(branch, title, kind, where string) {
		t.Helper()
		if _, err := l.Placed(ctx, note(branch, title, kind), where, SendArgs{Owner: "ana", DoneWhen: "done"}); err != nil {
			t.Fatal(err)
		}
	}
	const at = "https://github.com/acme/shop/issues/"
	place("fix/login", "First", "task", at+"1")
	place("fix/login", "The same entry", "task", at+"1")
	place("fix/login", "An idea", "idea", at+"2")
	place("fix/login", "Chosen", "decision", at+"3")
	place("fix/login", "Elsewhere", "task", "https://linear.app/acme/issue/ENG-12")
	place("fix/other", "Another branch", "task", at+"4")
	if _, err := l.Drop(ctx, note("fix/login", "Dropped", "")); err != nil {
		t.Fatal(err)
	}
	note("fix/login", "Private and unsorted", "")

	got, err := l.LeftBehind(ctx, "fix/login", []string{"github.com/acme/shop"})
	if err != nil {
		t.Fatal(err)
	}
	var where []string
	for _, it := range got.Items {
		where = append(where, strings.TrimPrefix(it.Address, at))
	}
	if strings.Join(where, " ") != "1 2" || got.Hidden != 1 {
		t.Errorf("left behind: %+v", got)
	}
	if got, err := l.LeftBehind(ctx, "", nil); err != nil || len(got.Items) != 0 {
		t.Errorf("without a branch: %+v, %v", got, err)
	}
}
