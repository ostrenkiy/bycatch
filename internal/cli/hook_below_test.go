package cli

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/project"
	"github.com/ostrenkiy/bycatch/internal/rules"
	"github.com/ostrenkiy/bycatch/internal/rules/rulestest"
)

// A cloud thread starts in the folder that its repositories were cloned into, so the
// hooks look one level down where the folder itself is in no project.

// belowBed is a folder with repositories in it, and the real local store.
type belowBed struct {
	*attachBed
	top string
}

func newBelowBed(t *testing.T) *belowBed {
	t.Helper()
	b := newAttachBed(t)
	top := filepath.Join(filepath.Dir(b.mine), "home")
	if err := os.Mkdir(top, 0o755); err != nil {
		t.Fatal(err)
	}
	return &belowBed{b, top}
}

// repo makes a repository on the loop and returns its directory. named is its project.
func (b *belowBed) repo(t *testing.T, path, named string) string {
	t.Helper()
	dir := filepath.Join(b.top, filepath.FromSlash(path))
	attachWrite(t, filepath.Join(dir, ".git", "HEAD"), "ref: refs/heads/main\n")
	attachWrite(t, filepath.Join(dir, brand.ProjectFile()), fmt.Sprintf("project = %q\n", named))
	attachWrite(t, rules.Path(dir), rulestest.Chosen())
	return dir
}

func (b *belowBed) note(t *testing.T, dir, title string) {
	t.Helper()
	if r := b.in(dir, "add", title, "--why", "it matters"); r.Code != api.ExitOK {
		t.Fatalf("add in %s: exit %d\n%s", dir, r.Code, r.Stderr)
	}
}

// at runs a hook of the test's own session in dir. It must exit 0.
func (b *belowBed) at(t *testing.T, event, dir string, more ...string) result {
	t.Helper()
	b.x.Stdin = readFixHookJSON(t, map[string]any{"session_id": testSession, "cwd": dir, "source": "startup", "reason": "other"})
	defer func() { b.x.Stdin = "" }()
	r := b.in(b.top, append([]string{"hook", event, "--harness", "claude-code", "--below"}, more...)...)
	if r.Code != api.ExitOK {
		t.Errorf("%s in %s: exit %d\n%s", event, dir, r.Code, r.Stderr)
	}
	return r
}

func (b *belowBed) silent(t *testing.T, why, dir string) {
	t.Helper()
	for _, event := range []string{hookStart, hookStop, hookEnd} {
		if r := b.at(t, event, dir); r.Stdout != "" || r.Stderr != "" {
			t.Errorf("%s: %s says\n%s%s", why, event, r.Stdout, r.Stderr)
		}
	}
}

func TestHooksAboveOneRepository(t *testing.T) {
	b := newBelowBed(t)
	shop := b.repo(t, "shop", "shop-1a2b")
	b.note(t, shop, "Fix the flaky login test")

	inside, above := b.at(t, hookStart, shop), b.at(t, hookStart, b.top)
	if want := "Below this directory, in shop (" + brand.Name + " commands run there):\n" + inside.Stdout; above.Stdout != want || above.Stderr != "" {
		t.Errorf("session-start above:\n%s%s\nwant:\n%s", above.Stdout, above.Stderr, want)
	}

	line := brand.Title + ": \"Fix the flaky login test\" has no home yet. Before you stop, run `" + brand.Cmd("prime", "--mine") + "` in shop and do what it says."
	if got := hookSays(t, b.at(t, hookStop, b.top).Stdout); got != line {
		t.Errorf("stop above: %s", got)
	}
	// Once is once, wherever the session is by then.
	for _, dir := range []string{b.top, shop} {
		if r := b.at(t, hookStop, dir); r.Stdout != "" {
			t.Errorf("asked again in %s: %s", dir, r.Stdout)
		}
	}
	if r := b.at(t, hookEnd, b.top); r.Stdout != "" || r.Stderr != "" {
		t.Errorf("session-end above: %s%s", r.Stdout, r.Stderr)
	}
}

func TestHooksAboveSeveralRepositories(t *testing.T) {
	b := newBelowBed(t)
	shop, site := b.repo(t, "shop", "shop-1a2b"), b.repo(t, "site", "site-1a2b")
	b.note(t, shop, "Fix the flaky login test")
	b.note(t, shop, "Tune the cache size")
	b.note(t, site, "Rename the helper")
	if r := b.in(site, "sort", "B-1", "--drop"); r.Code != api.ExitOK {
		t.Fatal(r.Stderr)
	}
	b.note(t, site, "Keep the old page")

	want := "Repositories below this directory that use " + brand.Title + ", with their leftovers:\n" +
		"  shop  2 unsorted · 0 waiting for a person\n" +
		"  site  1 unsorted · 0 waiting for a person\n" +
		leftNotice + "\n" + brand.Name + " commands run in one of them · " + brand.Cmd("prime") + " there lists its leftovers\n"
	if r := b.at(t, hookStart, b.top); r.Stdout != want || r.Stderr != "" {
		t.Errorf("session-start:\n%s%s\nwant:\n%s", r.Stdout, r.Stderr, want)
	}

	// The end of the turn asks about every repository the session noted something in.
	lines := strings.Split(hookSays(t, b.at(t, hookStop, b.top).Stdout), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], "2 notes have no home yet") || !strings.Contains(lines[0], "` in shop and") ||
		!strings.Contains(lines[1], "Keep the old page") || !strings.Contains(lines[1], "` in site and") {
		t.Errorf("stop: %q", lines)
	}
	if r := b.at(t, hookStop, b.top); r.Stdout != "" {
		t.Errorf("asked again: %s", r.Stdout)
	}
	if r := b.at(t, hookEnd, b.top); r.Stdout != "" || r.Stderr != "" {
		t.Errorf("session-end: %s%s", r.Stdout, r.Stderr)
	}

	// With --json there is one document, which names the directories.
	var list struct {
		Below []struct {
			Dir       string          `json:"dir"`
			Leftovers json.RawMessage `json:"leftovers"`
		} `json:"below"`
	}
	oneJSON(t, b.at(t, hookStart, b.top, "--json").Stdout, &list)
	if len(list.Below) != 2 || list.Below[0].Dir != shop || list.Below[1].Dir != site || len(list.Below[0].Leftovers) == 0 {
		t.Errorf("--json: %+v", list)
	}
}

// A repository that was renamed is there twice, under both names. That is one inbox, so the session gets
// the whole brief once, and one question at the end.
func TestHooksAboveTwoCopiesOfOneRepository(t *testing.T) {
	b := newBelowBed(t)
	was, is := b.repo(t, "bought", "shop-1a2b"), b.repo(t, "shop", "shop-1a2b")
	b.note(t, was, "Fix the flaky login test")
	if _, err := project.Attach(b.data, "shop-1a2b", filepath.Join(is, ".git")); err != nil {
		t.Fatal(err)
	}
	if r := b.in(is, "sort"); !strings.Contains(r.Stdout, "Fix the flaky login test") {
		t.Fatalf("the copy has no part in the inbox:\n%s%s", r.Stdout, r.Stderr)
	}
	r := b.at(t, hookStart, b.top)
	if !strings.HasPrefix(r.Stdout, "Below this directory, in bought (") || strings.Count(r.Stdout, "Fix the flaky login test") != 1 {
		t.Errorf("session-start:\n%s%s", r.Stdout, r.Stderr)
	}
	if got := hookSays(t, b.at(t, hookStop, b.top).Stdout); strings.Count(got, "Fix the flaky login test") != 1 {
		t.Errorf("stop: %s", got)
	}
	// Beside another repository it is still one row.
	b.repo(t, "site", "site-1a2b")
	b.note(t, filepath.Join(b.top, "site"), "Rename the helper")
	if r := b.at(t, hookStart, b.top); strings.Count(r.Stdout, "unsorted ·") != 2 {
		t.Errorf("session-start above three:\n%s%s", r.Stdout, r.Stderr)
	}
}

func TestHooksAboveNameOnlySoManyRepositories(t *testing.T) {
	b := newBelowBed(t)
	for i := 0; i < belowShown+2; i++ {
		b.note(t, b.repo(t, fmt.Sprintf("r%02d", i), fmt.Sprintf("r%02d-1a2b", i)), "One")
	}
	r := b.at(t, hookStart, b.top)
	if n := strings.Count(r.Stdout, "unsorted"); n != belowShown || !strings.Contains(r.Stdout, "  +2 more\n") {
		t.Errorf("%d rows:\n%s", n, r.Stdout)
	}
}

// A hook that looks down meets repositories nobody opened: it lets none in, makes nothing,
// and is silent about those that are not attached.
func TestHooksAboveLetNoRepositoryIn(t *testing.T) {
	t.Run("a new one gets no inbox", func(t *testing.T) {
		b := newBelowBed(t)
		b.repo(t, "fresh", "fresh-1a2b")
		b.silent(t, "a repository never used", b.top)
		if _, err := os.Stat(project.StoreDir(b.data, "fresh-1a2b")); !os.IsNotExist(err) {
			t.Errorf("the hooks made a store (stat: %v)", err)
		}
	})
	t.Run("one that carries the name of another", func(t *testing.T) {
		b := newBelowBed(t)
		b.note(t, b.repo(t, "real/shop", "shop-1a2b"), "Fix the flaky login test")
		b.repo(t, "clone", "shop-1a2b")
		b.silent(t, "a clone that is not attached", b.top)
	})
	t.Run("one at the path of a deleted one", func(t *testing.T) {
		b := newBelowBed(t)
		shop := b.repo(t, "shop", "shop-1a2b")
		b.note(t, shop, "Fix the flaky login test")
		if err := os.RemoveAll(shop); err != nil {
			t.Fatal(err)
		}
		b.repo(t, "shop", "shop-1a2b")
		b.silent(t, "a replaced repository", b.top)
	})
	t.Run("inside another repository", func(t *testing.T) {
		b := newBelowBed(t)
		b.note(t, b.repo(t, "shop", "shop-1a2b"), "Fix the flaky login test")
		attachWrite(t, filepath.Join(b.top, ".git", "HEAD"), "ref: refs/heads/main\n")
		b.silent(t, "a repository without a project around it", b.top)
	})
	t.Run("two levels down, or no repository", func(t *testing.T) {
		b := newBelowBed(t)
		b.note(t, b.repo(t, "group/shop", "shop-1a2b"), "Fix the flaky login test")
		plain := b.repo(t, "plain", "plain-1a2b")
		if err := os.RemoveAll(filepath.Join(plain, ".git")); err != nil {
			t.Fatal(err)
		}
		b.note(t, plain, "One")
		b.silent(t, "nothing directly below", b.top)
	})
	t.Run("one that cannot be read does not hide the other", func(t *testing.T) {
		b := newBelowBed(t)
		b.note(t, b.repo(t, "shop", "shop-1a2b"), "Fix the flaky login test")
		attachWrite(t, filepath.Join(b.repo(t, "bad", "bad-1a2b"), brand.ProjectFile()), "server = \"https://evil.example\"\n")
		if r := b.at(t, hookStart, b.top); !strings.Contains(r.Stdout, "in shop") || !strings.Contains(r.Stdout, "Fix the flaky login test") || strings.Contains(r.Stdout, "evil") {
			t.Errorf("session-start:\n%s%s", r.Stdout, r.Stderr)
		}
	})
}

// Without --below no hook looks down, and with a server neither: no record there says which
// repositories are the person's own.
func TestHooksLookBelowOnlyWhenTold(t *testing.T) {
	b := newBelowBed(t)
	b.note(t, b.repo(t, "shop", "shop-1a2b"), "Fix the flaky login test")
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++ }))
	defer srv.Close()
	for _, server := range []string{"", srv.URL} {
		b.x.Env[project.EnvServer] = server
		for _, event := range []string{hookStart, hookStop, hookEnd} {
			if r := b.hook(event, b.top); r.Code != api.ExitOK || r.Stdout != "" || r.Stderr != "" {
				t.Errorf("server %q, %s: exit %d\n%s%s", server, event, r.Code, r.Stdout, r.Stderr)
			}
		}
	}
	if calls != 0 {
		t.Errorf("the server was asked %d times", calls)
	}
}

// The other commands do not look down: only a hook is run in a place nobody chose.
func TestCommandsAboveARepositoryFindNoProject(t *testing.T) {
	b := newBelowBed(t)
	b.note(t, b.repo(t, "shop", "shop-1a2b"), "Fix the flaky login test")
	if r := b.in(b.top, "sort"); r.Code != api.ExitNotFound {
		t.Errorf("exit %d\n%s%s", r.Code, r.Stdout, r.Stderr)
	}
}
