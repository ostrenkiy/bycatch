package scenario

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/loop"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

// Issue 14: "Two branches that each send a decision merge without a conflict, and both entries
// keep their owner." So does every kind that has a folder as its place.
func TestTwoBranchesThatEachSendAnEntryMerge(t *testing.T) {
	a, b, _ := lostWorld(t)
	data, err := os.ReadFile(rules.Path(a.Dir))
	if err != nil {
		t.Fatal(err)
	}
	text := strings.NewReplacer(`"docs/tasks.md"`, `"docs/tasks/"`, `"docs/ideas.md"`, `"docs/ideas/"`, `"docs/decisions.md"`, `"docs/decisions/"`).Replace(string(data))
	if err := os.WriteFile(rules.Path(a.Dir), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	lostGit(t, a.Dir, "commit", "-qam", "folders")
	lostGit(t, b.Dir, "merge", "-q", "main")

	sent := map[string]string{} // the owner by file
	for _, branch := range []struct {
		dir, says, owner string
		run              func(title string, args ...string) string
	}{
		{a.Dir, "main", "ana", func(title string, args ...string) string {
			var res loop.Result
			a.JSON(&res, append([]string{"sort", loopNote(t, a, title)}, args...)...).OK()
			return string(res.Item.Pointer)
		}},
		{b.Dir, "work", "ben", func(title string, args ...string) string {
			var res loop.Result
			b.JSON(&res, append([]string{"sort", loopNote(t, b, title)}, args...)...).OK()
			return string(res.Item.Pointer)
		}},
	} {
		for _, kind := range []string{"task", "idea", "decision"} {
			args := []string{"--send", "--kind", kind, "--owner", branch.owner}
			if kind == "task" {
				args = append(args, "--done-when", "50 runs pass")
			}
			file := branch.run("Keep "+kind+" of "+branch.says, args...)
			if !strings.HasPrefix(file, "docs/"+kind+"s/") || sent[file] != "" {
				t.Fatalf("the %s of %s went to %q", kind, branch.says, file)
			}
			sent[file] = branch.owner
		}
		lostGit(t, branch.dir, "add", "-A")
		lostGit(t, branch.dir, "commit", "-qm", "entries of "+branch.says)
	}

	lostGit(t, a.Dir, "merge", "-q", "work", "-m", "merge") // fails the test on a conflict
	for file, owner := range sent {
		got, err := os.ReadFile(filepath.Join(a.Dir, filepath.FromSlash(file)))
		if err != nil || !strings.Contains(string(got), "Owner: "+owner+"\n") || !strings.Contains(string(got), loopWhy) {
			t.Errorf("%s after the merge (%v):\n%s", file, err, got)
		}
	}
	// Nothing counts as lost while both stand.
	if s := loopState(t, a); len(s.Unsorted) != 0 {
		t.Errorf("the buffer lists %+v", s.Unsorted)
	}
}

// An entry with a file of its own that is lost with its worktree comes back as well.
func TestAFileThatIsLostWithItsWorktreeComesBack(t *testing.T) {
	a, b, _ := lostWorld(t)
	if err := os.MkdirAll(filepath.Join(b.Dir, "docs", "facts"), 0o755); err != nil {
		t.Fatal(err)
	}
	id := loopNote(t, b, "The token is cached at start-up", "--kind", "fact")
	if out := b.Run("sort", id, "--send", "--owner", "ana", "--to", "docs/facts/").OK().Stdout; !strings.Contains(out, "-the-token-is-cached-at-start-up.md with the work it belongs to") {
		t.Errorf("the answer names no file to commit:\n%s", out)
	}
	if s := loopState(t, a); len(s.Unsorted) != 0 {
		t.Fatalf("while the file stands the buffer lists %+v", s.Unsorted)
	}
	lostGit(t, a.Dir, "worktree", "remove", "--force", b.Dir)
	if s := loopState(t, a); len(s.Unsorted) != 1 || s.Unsorted[0].Ref != id {
		t.Errorf("the lost entry did not come back: %+v", s.Unsorted)
	}
}
