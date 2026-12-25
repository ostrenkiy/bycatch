package scenario

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/bintest"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/loop"
	"github.com/ostrenkiy/bycatch/internal/rules"
	"github.com/ostrenkiy/bycatch/internal/rules/rulestest"
)

// lostGit runs git in a directory, with nobody's settings.
func lostGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.invalid", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.invalid")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

// lostWorld is a repository on the loop in which every kind that can goes to a file, with a
// linked worktree. a works in the main working tree, b in the linked one.
func lostWorld(t *testing.T) (a, b *bintest.Actor, w *bintest.World) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not on PATH")
	}
	w = bintest.NewWorld(t, bintest.Local)
	a, b = w.ClaudeCode("sess-a"), w.ClaudeCode("sess-b")
	text := strings.Replace(rulestest.ByAgent(), "home = \"agent\"\nplace = \"GitHub Issues of this repository\"\n", "home = \"markdown\"\npath = \"docs/tasks.md\"\n", 1)
	if err := os.WriteFile(rules.Path(a.Dir), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(a.Dir, "HOW.md"), []byte("# How it works\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	lostGit(t, a.Dir, "init", "-q", "-b", "main")
	lostGit(t, a.Dir, "add", "-A")
	lostGit(t, a.Dir, "commit", "-qm", "first")
	if err := os.RemoveAll(b.Dir); err != nil {
		t.Fatal(err)
	}
	lostGit(t, a.Dir, "worktree", "add", "-q", b.Dir, "-b", "work")
	// The harness attached both directories before they were one git repository.
	common, err := filepath.EvalSymlinks(filepath.Join(a.Dir, ".git"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(w.AttachedPath(), []byte(common+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return a, b, w
}

// Issue 14, the reproduction: an entry is sent, and its worktree is deleted before anybody
// commits. Every kind that goes to a file is in the next brief again, whole.
func TestAnEntryThatIsLostWithItsWorktreeComesBack(t *testing.T) {
	a, b, _ := lostWorld(t)
	ids := map[string]string{}
	for _, kind := range []string{"task", "idea", "fact", "decision"} {
		more := []string{"--kind", kind}
		if kind == "task" {
			more = append(more, "--done-when", "50 runs pass")
		}
		ids[kind] = loopNote(t, b, "One "+kind, more...)
		send := []string{"sort", ids[kind], "--send", "--owner", "ana"}
		if kind == "fact" {
			send = append(send, "--to", "HOW.md")
		}
		if out := b.Run(send...).OK().Stdout; !strings.Contains(out, "\n  commit ") || !strings.Contains(out, "with the work it belongs to") {
			t.Errorf("the answer to the send does not say what makes the entry safe:\n%s", out)
		}
	}
	if s := loopState(t, a); len(s.Unsorted) != 0 {
		t.Fatalf("while the entries stand the brief lists %+v", s.Unsorted)
	}

	lostGit(t, a.Dir, "worktree", "remove", "--force", b.Dir)
	brief := loopStart(t, a, "sess-c", "startup")
	for kind, id := range ids {
		if !strings.Contains(strings.Join(strings.Fields(brief), " "), id+" <1m "+kind+` "One `+kind+`" came back`) {
			t.Errorf("the brief does not list the %s again:\n%s", kind, brief)
		}
	}
	s := loopState(t, a)
	if len(s.Unsorted) != 4 {
		t.Fatalf("the buffer holds %+v", s.Unsorted)
	}
	for _, e := range s.Unsorted {
		if e.Title != "One "+e.Kind || e.Ref != ids[e.Kind] || e.Why != loopWhy || e.Owner != "ana" || !strings.Contains(e.Back, "is not there any more") {
			t.Errorf("an item that came back: %+v", e.Item)
		}
	}
	// It is sent again with nothing said again, and a commit makes it safe.
	a.Run("sort", ids["decision"], "--send").OK()
	if got, err := os.ReadFile(filepath.Join(a.Dir, "docs", "decisions.md")); err != nil || strings.Count(string(got), "One decision") != 1 {
		t.Errorf("the decisions file (%v):\n%s", err, got)
	}
}

// The usual way: the entry is committed with its work, merged, and the worktree goes. No
// brief lists it, and the copy of its text is erased once the entry has arrived.
func TestAnEntryThatIsMergedStaysSorted(t *testing.T) {
	a, b, w := lostWorld(t)
	id := loopNote(t, b, "Keep v1 until March", "--kind", "decision")
	b.Run("sort", id, "--send", "--owner", "ana").OK()
	copies := func() int {
		t.Helper()
		buf := buffer.Open(filepath.Join(w.StoreDir(), buffer.FileName))
		defer buf.Close()
		kept, err := buf.Kept(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return len(kept)
	}
	lostGit(t, b.Dir, "add", "-A")
	lostGit(t, b.Dir, "commit", "-qm", "work")
	lostGit(t, a.Dir, "worktree", "remove", b.Dir)
	// On its branch, not merged yet: Bycatch waits.
	if s := loopState(t, a); len(s.Unsorted) != 0 || copies() != 1 {
		t.Errorf("before the merge the brief lists %+v; %d copies", s.Unsorted, copies())
	}
	lostGit(t, a.Dir, "merge", "-q", "--squash", "work")
	lostGit(t, a.Dir, "commit", "-qm", "squashed")
	if s := loopState(t, a); len(s.Unsorted) != 0 || copies() != 0 {
		t.Errorf("after the merge the brief lists %+v; %d copies", s.Unsorted, copies())
	}
}

// A branch that never arrives brings its entry back after the age limit.
func TestAnEntryOnABranchThatNeverArrivesComesBack(t *testing.T) {
	a, b, w := lostWorld(t)
	id := loopNote(t, b, "Keep v1 until March", "--kind", "decision")
	b.Run("sort", id, "--send", "--owner", "ana").OK()
	lostGit(t, b.Dir, "add", "-A")
	lostGit(t, b.Dir, "commit", "-qm", "work")
	lostGit(t, a.Dir, "worktree", "remove", b.Dir)
	lostGit(t, a.Dir, "branch", "-q", "-D", "work")
	if s := loopState(t, a); len(s.Unsorted) != 0 {
		t.Errorf("at once the brief lists %+v", s.Unsorted)
	}
	w.Advance(3 * 24 * time.Hour)
	if s := loopState(t, a); len(s.Unsorted) != 1 || s.Unsorted[0].Ref != id {
		t.Errorf("after the age limit the brief lists %+v", s.Unsorted)
	}
}

// A rule that an agent wrote by hand into a worktree that is then deleted.
func TestAPlacedItemComesBackWithItsWorktreeGone(t *testing.T) {
	a, b, _ := lostWorld(t)
	id := loopNote(t, b, "Run the linter before a commit", "--kind", "rule")
	if err := os.WriteFile(filepath.Join(b.Dir, "HOW.md"), []byte("# How it works\n\nRun the linter.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	b.Run("sort", id, "--placed", "HOW.md", "--owner", "ana").OK()
	if s := loopState(t, a); len(s.Unsorted) != 0 {
		t.Errorf("while the file stands the brief lists %+v", s.Unsorted)
	}
	lostGit(t, a.Dir, "worktree", "remove", "--force", b.Dir)
	if s := loopState(t, a); len(s.Unsorted) != 1 || s.Unsorted[0].Ref != id {
		t.Errorf("the brief lists %+v, want %s", s.Unsorted, id)
	}
}

// Issue 14: "A dropped item can be brought back for some days."
func TestAWrongDropIsUndone(t *testing.T) {
	w := bintest.NewWorld(t, bintest.Local)
	a := w.ClaudeCode("sess-a")
	loopOn(t, a, "")
	id := loopNote(t, a, "Tell Ben about the outage")
	a.Run("sort", id, "--drop").OK()
	w.Advance(13 * 24 * time.Hour)
	if out := a.Run("sort", id, "--undo").OK().Stdout; out != "+ "+id+" is in the buffer again: \"Tell Ben about the outage\"\n" {
		t.Errorf("--undo prints %q", out)
	}
	var res loop.Result
	a.JSON(&res, "sort", id, "--undo").OK()
	if !res.Already || res.Item.Title != "Tell Ben about the outage" || res.Item.Why != loopWhy {
		t.Errorf("--undo twice: %+v", res)
	}
	a.Run("sort", id, "--drop").OK()
	w.Advance(14 * 24 * time.Hour)
	r := convBy(a, "sort", id, "--undo")
	if e := convFails(t, r, api.CodeNotFound); !strings.Contains(e.Message, "the text of "+id+" is gone") {
		t.Errorf("after 14 days: %s", e.Message)
	}
	if out := a.Run("sort").OK().Stdout; !strings.HasPrefix(out, brand.Title+" leftovers · 0 unsorted") {
		t.Errorf("the buffer:\n%s", out)
	}
}
