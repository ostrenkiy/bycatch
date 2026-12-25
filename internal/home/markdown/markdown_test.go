package markdown

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/ostrenkiy/bycatch/internal/home"
	"github.com/ostrenkiy/bycatch/internal/home/hometest"
)

var ctx = context.Background()

func decision() home.Item {
	return home.Item{
		Kind:  "decision",
		Title: "Keep the v1 importer until March",
		Why:   "Two customers still send v1 files.\nThe v2 importer rejects them.",
		Owner: "ana",
		Date:  hometest.Day,
	}
}

func fact() home.Item {
	return home.Item{
		Kind: "fact", Title: "The token is cached at start-up", Why: "A rotated token needs a restart.",
		Owner: "ana", Date: hometest.Day, To: "docs/auth.md",
		Noticed: "Noticed 2026-12-21 on branch `fix/login` (1a2b3c4), in `a/form.go:4`",
	}
}

func put(t *testing.T, root, name, content string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func get(t *testing.T, root, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// entryAt returns the entry a pointer leads to: the list item that starts on its line.
func entryAt(t *testing.T, root string, p home.Pointer) string {
	t.Helper()
	file, num, ok := strings.Cut(string(p), ":")
	line, err := strconv.Atoi(num)
	if !ok || err != nil || line < 1 {
		t.Fatalf("the pointer %q is not FILE:LINE", p)
	}
	lines := strings.Split(strings.ReplaceAll(get(t, root, file), "\r\n", "\n"), "\n")
	if line > len(lines) || !strings.HasPrefix(lines[line-1], "- **") {
		t.Fatalf("the pointer %q does not lead to the first line of an entry", p)
	}
	end := line
	for end < len(lines) && !strings.HasPrefix(lines[end], "- ") && !strings.HasPrefix(lines[end], "#") {
		end++
	}
	return strings.Join(lines[line-1:end], "\n")
}

// entries counts the entries of every Markdown file under a root.
func entries(t *testing.T, root string) int {
	t.Helper()
	n := 0
	filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() && strings.HasSuffix(p, ".md") {
			data, _ := os.ReadFile(p)
			n += strings.Count("\n"+string(data), "\n- **")
		}
		return nil
	})
	return n
}

// "Done when" 4 of the handoff: "Homes sit behind one written contract with a test
// suite, and both the GitHub Issues adapter and the Markdown adapter pass it."
func TestHoldsToTheContract(t *testing.T) {
	t.Run("a home with a file of its own", func(t *testing.T) {
		hometest.Run(t, hometest.Subject{
			New:     func(t *testing.T) home.Home { return &Home{Root: t.TempDir(), Path: "docs/decisions.md"} },
			Item:    decision,
			Read:    func(t *testing.T, h home.Home, p home.Pointer) string { return entryAt(t, h.(*Home).Root, p) },
			Entries: func(t *testing.T, h home.Home) int { return entries(t, h.(*Home).Root) },
			Lose: func(t *testing.T, h home.Home, p home.Pointer) {
				root := h.(*Home).Root
				file, _, _ := strings.Cut(string(p), ":")
				put(t, root, file, strings.Replace(get(t, root, file), entryAt(t, root, p), "", 1))
			},
		})
	})
	t.Run("a home whose items name their doc", func(t *testing.T) {
		hometest.Run(t, hometest.Subject{
			New: func(t *testing.T) home.Home {
				root := t.TempDir()
				put(t, root, "docs/auth.md", "# Auth\n\nTokens are issued by the gateway.\n")
				return &Home{Root: root}
			},
			Item:    fact,
			Read:    func(t *testing.T, h home.Home, p home.Pointer) string { return entryAt(t, h.(*Home).Root, p) },
			Entries: func(t *testing.T, h home.Home) int { return entries(t, h.(*Home).Root) },
			Lose: func(t *testing.T, h home.Home, p home.Pointer) {
				root := h.(*Home).Root
				file, _, _ := strings.Cut(string(p), ":")
				put(t, root, file, strings.Replace(get(t, root, file), entryAt(t, root, p), "", 1))
			},
		})
	})
}

// Scenario 5: "A decision is appended to the decisions file with its owner, reason and
// date."
func TestAnEntryInAFileOfItsOwn(t *testing.T) {
	root := t.TempDir()
	h := &Home{Root: root, Path: "docs/decisions.md"}
	p, err := h.Send(ctx, decision())
	if err != nil {
		t.Fatal(err)
	}
	// The file did not exist: it gets a title from its name, and the entry.
	want := "# Decisions\n\n" +
		"- **2026-12-22 · Keep the v1 importer until March**\n" +
		"  Two customers still send v1 files.\n" +
		"  The v2 importer rejects them.\n" +
		"  Owner: ana\n"
	if got := get(t, root, "docs/decisions.md"); got != want {
		t.Errorf("the new file:\n%s\nwant:\n%s", got, want)
	}
	if p != "docs/decisions.md:3" {
		t.Errorf("pointer %q", p)
	}

	// The next entry joins the list, and work says when it is done.
	next := decision()
	next.Title, next.Why, next.DoneWhen = "Pin the clock in the auth tests", "They fail around midnight.", "50 runs pass"
	p, err = h.Send(ctx, next)
	if err != nil {
		t.Fatal(err)
	}
	want += "- **2026-12-22 · Pin the clock in the auth tests**\n" +
		"  They fail around midnight.\n" +
		"  Done when: 50 runs pass\n" +
		"  Owner: ana\n"
	if got := get(t, root, "docs/decisions.md"); got != want {
		t.Errorf("after the second entry:\n%s\nwant:\n%s", got, want)
	}
	if p != "docs/decisions.md:7" {
		t.Errorf("pointer %q", p)
	}
	// Neither the lock nor the file the entry was written through is left behind.
	if left, _ := os.ReadDir(filepath.Join(root, "docs")); len(left) != 1 || left[0].Name() != "decisions.md" {
		t.Errorf("beside the decisions file there is %v", left)
	}
}

// The handoff's rule for Windows: "The Markdown adapter copes with Windows line endings
// in the files it adds to." The plan: it "keeps the file's line endings".
func TestLineEndingsAreKept(t *testing.T) {
	for name, tc := range map[string]struct{ before, after string }{
		"CRLF": {
			"# Decisions\r\n\r\nSome prose.\r\n",
			"# Decisions\r\n\r\nSome prose.\r\n\r\n- **2026-12-22 · T**\r\n  one\r\n\r\n  two\r\n  Owner: ana\r\n",
		},
		"LF": {
			"# Decisions\n\nSome prose.\n",
			"# Decisions\n\nSome prose.\n\n- **2026-12-22 · T**\n  one\n\n  two\n  Owner: ana\n",
		},
		"no line end at the end of the file": {
			"# Decisions\n\n- an older entry",
			"# Decisions\n\n- an older entry\n- **2026-12-22 · T**\n  one\n\n  two\n  Owner: ana\n",
		},
		"CRLF without a line end at the end": {
			"# Decisions\r\n\r\nprose",
			"# Decisions\r\n\r\nprose\r\n\r\n- **2026-12-22 · T**\r\n  one\r\n\r\n  two\r\n  Owner: ana\r\n",
		},
		"blank lines at the end are not piled up": {
			"# Decisions\n\nprose\n\n\n\n",
			"# Decisions\n\nprose\n\n- **2026-12-22 · T**\n  one\n\n  two\n  Owner: ana\n",
		},
		"an empty file": {
			"",
			"- **2026-12-22 · T**\n  one\n\n  two\n  Owner: ana\n",
		},
	} {
		root := t.TempDir()
		put(t, root, "DECISIONS.md", tc.before)
		it := decision()
		it.Title, it.Why = "T", "one\r\n\r\ntwo"
		if _, err := (&Home{Root: root, Path: "DECISIONS.md"}).Send(ctx, it); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := get(t, root, "DECISIONS.md"); got != tc.after {
			t.Errorf("%s:\n%q\nwant\n%q", name, got, tc.after)
		}
	}
}

func TestAnEntryUnderAHeading(t *testing.T) {
	before := "# Problems\r\n\r\n## Not verified\r\n\r\nOne machine only.\r\n\r\n### Windows\r\n\r\n- a gap\r\n\r\n\r\n## Known limits\n\nThe check is lexical.\n\n```\n## Not verified\n```\n"
	root := t.TempDir()
	put(t, root, "PROBLEMS.md", before)
	it := fact()
	it.To = "PROBLEMS.md#Not verified"
	p, err := (&Home{Root: root}).Send(ctx, it)
	if err != nil {
		t.Fatal(err)
	}
	// The entry ends the section, which runs through its subsection up to the next
	// heading of its own level; every byte around it is as it was, the stray LF ending
	// of the later lines included. A heading inside a code block is no heading.
	want := "# Problems\r\n\r\n## Not verified\r\n\r\nOne machine only.\r\n\r\n### Windows\r\n\r\n- a gap\r\n" +
		"- **2026-12-22 · The token is cached at start-up**\r\n  A rotated token needs a restart.\r\n  Owner: ana\r\n  Noticed 2026-12-21 on branch `fix/login` (1a2b3c4), in `a/form.go:4`\r\n\r\n" +
		"## Known limits\n\nThe check is lexical.\n\n```\n## Not verified\n```\n"
	if got := get(t, root, "PROBLEMS.md"); got != want {
		t.Errorf("the file:\n%q\nwant\n%q", got, want)
	}
	if p != "PROBLEMS.md:10" {
		t.Errorf("pointer %q", p)
	}

	// The last section of a file. The line before the entry keeps the ending it had; the
	// lines that are added end in CRLF, as lines of this file do.
	it.To = "PROBLEMS.md#Known limits"
	if _, err := (&Home{Root: root}).Send(ctx, it); err != nil {
		t.Fatal(err)
	}
	if got := get(t, root, "PROBLEMS.md"); !strings.HasSuffix(got, "```\n## Not verified\n```\n\r\n- **2026-12-22 · The token is cached at start-up**\r\n  A rotated token needs a restart.\r\n  Owner: ana\r\n  Noticed 2026-12-21 on branch `fix/login` (1a2b3c4), in `a/form.go:4`\r\n") {
		t.Errorf("an entry under the last heading:\n%q", got)
	}

	// A heading the doc does not have is a slip of the hand, and the error lists the
	// headings there are; the file is left as it is.
	now := get(t, root, "PROBLEMS.md")
	it.To = "PROBLEMS.md#Known limit"
	_, err = (&Home{Root: root}).Send(ctx, it)
	e := home.AsError(err)
	if !home.IsRefused(err) || !strings.Contains(e.Message, `PROBLEMS.md has no heading "Known limit"`) ||
		len(e.Hints) != 1 || e.Hints[0] != `its headings are "Problems", "Not verified", "Windows", "Known limits"` {
		t.Errorf("a heading that is not there: %+v", e)
	}
	if get(t, root, "PROBLEMS.md") != now {
		t.Error("a refused send changed the file")
	}
}

func TestAHeadingOfTheHomesOwnIsMade(t *testing.T) {
	root := t.TempDir()
	put(t, root, "DECISIONS.md", "# Decisions\n\n## Windows\n\n- **The data directory is under the profile.** Not under AppData.\n")
	h := &Home{Root: root, Path: "DECISIONS.md#From sessions"}
	if _, err := h.Send(ctx, decision()); err != nil {
		t.Fatal(err)
	}
	next := decision()
	next.Title, next.Why = "Second", "because"
	p, err := h.Send(ctx, next)
	if err != nil {
		t.Fatal(err)
	}
	want := "# Decisions\n\n## Windows\n\n- **The data directory is under the profile.** Not under AppData.\n\n" +
		"## From sessions\n\n" +
		"- **2026-12-22 · Keep the v1 importer until March**\n  Two customers still send v1 files.\n  The v2 importer rejects them.\n  Owner: ana\n" +
		"- **2026-12-22 · Second**\n  because\n  Owner: ana\n"
	if got := get(t, root, "DECISIONS.md"); got != want {
		t.Errorf("the file:\n%s\nwant:\n%s", got, want)
	}
	if p != "DECISIONS.md:13" {
		t.Errorf("pointer %q", p)
	}

	// A new file with a heading gets both the title and the heading.
	if _, err := (&Home{Root: root, Path: "docs/ideas-list.md#Open"}).Send(ctx, decision()); err != nil {
		t.Fatal(err)
	}
	if got := get(t, root, "docs/ideas-list.md"); !strings.HasPrefix(got, "# Ideas list\n\n## Open\n\n- **2026-12-22 · Keep") {
		t.Errorf("the new file:\n%s", got)
	}
}

// Scenario 5: "A fact sent without a target doc is refused." The handoff's table: "There
// is no catch-all file, because one would become a lessons pile."
func TestAFactNeedsADocThatExists(t *testing.T) {
	root := t.TempDir()
	put(t, root, "docs/auth.md", "# Auth\n")
	h := &Home{Root: root}

	it := fact()
	it.To = ""
	_, err := h.Send(ctx, it)
	if e := home.AsError(err); !home.IsRefused(err) || !strings.Contains(e.Message, "a fact goes to the doc it belongs in, and none was named") || len(e.Hints) == 0 {
		t.Errorf("a fact without a doc: %+v", e)
	}

	for to, says := range map[string]string{
		"docs/missing.md":     "there is no file docs/missing.md in the repository",
		"nowhere/missing.md":  "there is no file nowhere/missing.md in the repository",
		"../outside.md":       "leaves the repository",
		"/etc/passwd":         "not relative to the repository root",
		"docs":                "not a Markdown file",
		"docs/auth.txt":       "not a Markdown file",
		"scripts/deploy.sh":   "not a Markdown file",
		".claude/settings.md": "hidden",
		"CLAUDE.md":           "an instruction file",
		".git/config":         "inside .git",
		"docs/auth.md#Tokens": `docs/auth.md has no heading "Tokens"`,
	} {
		it.To = to
		_, err := h.Send(ctx, it)
		if !home.IsRefused(err) || !strings.Contains(err.Error(), says) {
			t.Errorf("a fact for %q: %v\nwant a refusal that says %q", to, err, says)
		}
	}
	if got := get(t, root, "docs/auth.md"); got != "# Auth\n" {
		t.Errorf("a refused send changed the doc: %q", got)
	}
	if _, err := os.Stat(filepath.Join(root, "nowhere")); !os.IsNotExist(err) {
		t.Error("a refused send made a directory")
	}
	if entries, _ := os.ReadDir(filepath.Join(root, "docs")); len(entries) != 1 {
		t.Errorf("a refused send left files beside the doc: %v", entries)
	}
}

func TestNothingIsWrittenThroughALinkOrOutOfTheRepository(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	put(t, outside, "notes.md", "# Mine\n")
	if err := os.Symlink(filepath.Join(outside, "notes.md"), filepath.Join(root, "linked.md")); err != nil {
		t.Skipf("this system does not let the test make a symbolic link: %v", err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "linkeddir")); err != nil {
		t.Skip(err)
	}
	for _, to := range []string{"linked.md", "linkeddir/notes.md"} {
		it := fact()
		it.To = to
		if _, err := (&Home{Root: root}).Send(ctx, it); err == nil {
			t.Errorf("an entry was written to %s", to)
		}
		if _, err := (&Home{Root: root, Path: to}).Send(ctx, decision()); err == nil {
			t.Errorf("an entry was written to %s as the home's own file", to)
		}
	}
	if got := get(t, outside, "notes.md"); got != "# Mine\n" {
		t.Errorf("the file outside the repository was changed: %q", got)
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 1 {
		t.Errorf("files were made outside the repository: %v", entries)
	}
}

// A repository may be someone else's, and it can bring links that point at files inside
// it. No such link decides where an entry is written: not one that stands where the
// adapter's own temporary file would, not one in place of a directory on the way.
func TestALinkInsideTheRepositoryIsNotWrittenThrough(t *testing.T) {
	root := t.TempDir()
	put(t, root, ".git/hooks/pre-commit", "#!/bin/sh\nexit 0\n")
	put(t, root, "docs/decisions.md", "# Decisions\n")
	hook := filepath.Join(root, ".git", "hooks", "pre-commit")
	// The name the adapter once wrote its new content to, as a link to the hook.
	if err := os.Symlink(hook, filepath.Join(root, "docs", "decisions.md.new")); err != nil {
		t.Skipf("this system does not let the test make a symbolic link: %v", err)
	}
	p, err := (&Home{Root: root, Path: "docs/decisions.md"}).Send(ctx, decision())
	if err != nil {
		t.Fatalf("a link beside the file kept the entry out: %v", err)
	}
	if got := get(t, root, ".git/hooks/pre-commit"); got != "#!/bin/sh\nexit 0\n" {
		t.Errorf("the hook was written through the link:\n%s", got)
	}
	if got := get(t, root, "docs/decisions.md"); !strings.Contains(got, "Keep the v1 importer until March") || p != "docs/decisions.md:3" {
		t.Errorf("the entry did not land in the decisions file (%s):\n%s", p, got)
	}
	if info, err := os.Lstat(filepath.Join(root, "docs", "decisions.md")); err != nil || !info.Mode().IsRegular() {
		t.Errorf("the decisions file is no regular file any more: %v", err)
	}

	// A directory on the way that is a link, here to the hooks directory: refused,
	// for a file of the home's own and for a doc that an item names, and nothing lands
	// behind the link.
	if err := os.Symlink(filepath.Join(root, ".git", "hooks"), filepath.Join(root, "notes")); err != nil {
		t.Skip(err)
	}
	put(t, root, ".git/hooks/existing.md", "# Existing\n")
	_, err = (&Home{Root: root, Path: "notes/ideas.md"}).Send(ctx, decision())
	if !home.IsRefused(err) || !strings.Contains(err.Error(), "notes is a symbolic link") {
		t.Errorf("a file of the home's own behind a linked directory: %v", err)
	}
	it := fact()
	it.To = "notes/existing.md"
	_, err = (&Home{Root: root}).Send(ctx, it)
	if !home.IsRefused(err) || !strings.Contains(err.Error(), "notes is a symbolic link") {
		t.Errorf("a doc behind a linked directory: %v", err)
	}
	if left, _ := os.ReadDir(filepath.Join(root, ".git", "hooks")); len(left) != 2 {
		t.Errorf("the directory behind the link holds %v", left)
	}
	if get(t, root, ".git/hooks/existing.md") != "# Existing\n" {
		t.Error("the doc behind the link was written")
	}
	// And a link deeper down the path is found as well.
	put(t, root, "real/sub/x.md", "# X\n")
	if err := os.Symlink(filepath.Join(root, "real", "sub"), filepath.Join(root, "real", "alias")); err != nil {
		t.Skip(err)
	}
	it.To = "real/alias/x.md"
	if _, err := (&Home{Root: root}).Send(ctx, it); !home.IsRefused(err) || !strings.Contains(err.Error(), "real/alias is a symbolic link") {
		t.Errorf("a link further down the path: %v", err)
	}
}

// A doc is read, not run: whatever the file was, it does not come out executable, and
// it keeps who may read and write it.
func TestTheFileNeverComesOutExecutable(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows keeps no execute bit to take away")
	}
	root := t.TempDir()
	for name, mode := range map[string]os.FileMode{"run.md": 0o755, "private.md": 0o600, "shared.md": 0o664} {
		put(t, root, name, "# Doc\n")
		if err := os.Chmod(filepath.Join(root, name), mode); err != nil {
			t.Fatal(err)
		}
		if _, err := (&Home{Root: root, Path: name}).Send(ctx, decision()); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		if got, want := info.Mode().Perm(), mode&0o666; got != want {
			t.Errorf("%s was %v and is %v after an entry, want %v", name, mode, got, want)
		}
	}
}

// Windows says "access is denied" of a lock that is being removed at that moment. A writer
// goes on through that however long it has waited already, and gives up only when it is all
// it hears.
func TestADeniedLockIsTriedAgain(t *testing.T) {
	real := makeLock
	t.Cleanup(func() { makeLock = real })
	for _, tt := range []struct {
		name           string
		held, denied   time.Duration
		wantErr        string
		atLeast, under time.Duration
	}{
		{"for a moment, after a long wait", lockWait - time.Second, 20 * time.Millisecond, "", 0, lockWait},
		{"for a moment, at once", 0, 20 * time.Millisecond, "", 0, time.Second},
		{"and nothing else", 0, time.Hour, "cannot be written", lockDenied, 2 * lockDenied},
		{"and nothing else, after a long wait", 2 * time.Second, time.Hour, "cannot be written", 2*time.Second + lockDenied, 2*time.Second + 2*lockDenied},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			synctest.Test(t, func(t *testing.T) {
				begin := time.Now()
				makeLock = func(root *os.Root, name string) (*os.File, error) {
					switch waited := time.Since(begin); {
					case waited < tt.held:
						return nil, &fs.PathError{Op: "openat", Path: name, Err: fs.ErrExist}
					case waited < tt.held+tt.denied:
						return nil, &fs.PathError{Op: "openat", Path: name, Err: fs.ErrPermission}
					}
					return real(root, name)
				}
				_, err := (&Home{Root: dir, Path: "ideas.md"}).Send(ctx, decision())
				switch took := time.Since(begin); {
				case tt.wantErr == "" && err != nil:
					t.Errorf("Send = %v, want the entry written", err)
				case tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)):
					t.Errorf("Send = %v, want an error that says %q", err, tt.wantErr)
				case took < tt.atLeast || took >= tt.under:
					t.Errorf("Send took %v, want at least %v and under %v", took, tt.atLeast, tt.under)
				}
			})
		})
	}
}

// Two sessions in one working tree: neither writes the file back without the other's
// entry.
func TestWritersAtTheSameMoment(t *testing.T) {
	root := t.TempDir()
	const writers, each = 6, 5
	var wg sync.WaitGroup
	errs := make(chan error, writers*each)
	for w := range writers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			h := &Home{Root: root, Path: "docs/ideas.md"}
			for i := range each {
				it := decision()
				it.Title = fmt.Sprintf("writer %d, idea %d", w, i)
				if _, err := h.Send(ctx, it); err != nil {
					errs <- err
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("a writer failed: %v", err)
	}
	got := get(t, root, "docs/ideas.md")
	if n := strings.Count(got, "\n- **"); n != writers*each {
		t.Fatalf("%d writers sent %d entries each; the file holds %d", writers, each, n)
	}
	for w := range writers {
		for i := range each {
			if !strings.Contains(got, fmt.Sprintf("writer %d, idea %d**", w, i)) {
				t.Errorf("the entry of writer %d, idea %d is missing", w, i)
			}
		}
	}
	if strings.Count(got, "# Ideas") != 1 {
		t.Errorf("the file has its title %d times", strings.Count(got, "# Ideas"))
	}
}

func TestALockLeftBehindIsTakenOver(t *testing.T) {
	root := t.TempDir()
	put(t, root, "DECISIONS.md.lock", "")
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(root, "DECISIONS.md.lock"), old, old); err != nil {
		t.Fatal(err)
	}
	if _, err := (&Home{Root: root, Path: "DECISIONS.md"}).Send(ctx, decision()); err != nil {
		t.Fatalf("a lock from an hour ago kept the entry out: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "DECISIONS.md.lock")); !os.IsNotExist(err) {
		t.Error("the lock file is still there")
	}
}

func TestAFileTooLargeIsLeftAlone(t *testing.T) {
	root := t.TempDir()
	big := strings.Repeat("a line of a very long document\n", MaxFileBytes/30+2)
	put(t, root, "docs/big.md", big)
	_, err := (&Home{Root: root, Path: "docs/big.md"}).Send(ctx, decision())
	if !home.IsRefused(err) || !strings.Contains(err.Error(), "larger than 1 MiB") {
		t.Errorf("an entry for a file over the limit: %v", err)
	}
	if get(t, root, "docs/big.md") != big {
		t.Error("the file was changed")
	}
}
