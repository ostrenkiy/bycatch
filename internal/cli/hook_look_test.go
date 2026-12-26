package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/project"
	"github.com/ostrenkiy/bycatch/internal/rules"
	"github.com/ostrenkiy/bycatch/internal/secondlook"
)

// reviewCLI is a repository on the loop with a remote, on a branch with a pushed change of so many lines.
func reviewCLI(t *testing.T, on bool, lines int) (*testCLI, func(args ...string)) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not on PATH")
	}
	x := sortCLI(t)
	if on {
		file := rules.Path(x.Dir)
		text, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, append([]byte("[review]\nsecond_look = \"finished\"\n\n"), text...), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = x.Dir
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1",
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.invalid", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.invalid")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
		}
	}
	remote := filepath.Join(t.TempDir(), "remote.git")
	git("init", "-q", "-b", "main")
	git("add", "-A")
	git("commit", "-qm", "first")
	git("init", "-q", "--bare", remote)
	git("remote", "add", "origin", remote)
	git("push", "-q", "-u", "origin", "main")
	git("checkout", "-q", "-b", "work")
	if err := os.WriteFile(filepath.Join(x.Dir, "work.go"), []byte(strings.Repeat("x\n", lines)), 0o644); err != nil {
		t.Fatal(err)
	}
	git("add", "-A")
	git("commit", "-qm", "work")
	git("push", "-q", "-u", "origin", "work")
	return x, git
}

// lookTurn is the record of a turn that ran these commands, for the end of that turn.
func lookTurn(t *testing.T, commands ...string) map[string]any {
	t.Helper()
	text := `{"type":"user","message":{"content":"Build it and push it."}}` + "\n"
	for _, one := range commands {
		text += readFixHookJSON(t, map[string]any{"type": "assistant", "message": map[string]any{"content": []any{
			map[string]any{"type": "tool_use", "name": "Bash", "input": map[string]any{"command": one}}}}}) + "\n"
	}
	record := filepath.Join(t.TempDir(), "session.jsonl")
	if err := os.WriteFile(record, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return map[string]any{"last_assistant_message": "It is pushed.", "transcript_path": record}
}

const lookPushed = "git add -A && git commit -m work && git push -u origin work"

func TestAPushedBranchGetsOneSecondLook(t *testing.T) {
	x, git := reviewCLI(t, true, 40)
	if q := toldStop(t, x, lookTurn(t, "go test ./...", "git stash push")); q != "" {
		t.Errorf("asked after a turn that pushed nothing:\n%s", q)
	}
	if q := toldStop(t, x, lookTurn(t, lookPushed)); q != lookLine() {
		t.Fatalf("the question: %q", q)
	}
	for _, session := range []string{testSession, "another-session"} {
		in := lookTurn(t, lookPushed)
		in["session_id"] = session
		if q := toldStop(t, x, in); q != "" {
			t.Errorf("asked again in %s:\n%s", session, q)
		}
	}
	// A new branch is a new change.
	git("checkout", "-q", "-b", "more")
	git("commit", "-q", "--amend", "-m", "more", "--date=2026-01-01T00:00:00Z")
	git("push", "-q", "-u", "origin", "more")
	if q := toldStop(t, x, lookTurn(t, "git -C . push origin more")); q != lookLine() {
		t.Errorf("another branch: %q", q)
	}
}

func TestNoSecondLookWithoutTheSettingOrForLittle(t *testing.T) {
	x, _ := reviewCLI(t, false, 40)
	if q := toldStop(t, x, lookTurn(t, lookPushed)); q != "" {
		t.Errorf("asked without the setting:\n%s", q)
	}
	x, git := reviewCLI(t, true, lookLines-1)
	if q := toldStop(t, x, lookTurn(t, lookPushed)); q != "" {
		t.Errorf("asked about a small change:\n%s", q)
	}
	// It counts once the branch has grown, and a push that failed is none.
	if err := os.WriteFile(filepath.Join(x.Dir, "more.go"), []byte("x\nx\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("add", "-A")
	git("commit", "-qm", "more")
	if q := toldStop(t, x, lookTurn(t, lookPushed)); q != "" {
		t.Errorf("asked although the last commit is not on the remote:\n%s", q)
	}
	git("push", "-q")
	if q := toldStop(t, x, lookTurn(t, lookPushed)); q != lookLine() {
		t.Errorf("not asked once it had grown: %q", q)
	}
}

func TestPrimeLookSaysWhatToDo(t *testing.T) {
	x, _ := reviewCLI(t, true, 40)
	said := sortOK(t, x, "prime", "--look")
	contains(t, "prime --look", said, "40 lines of code", "repair it now", brand.Cmd("sort", "--all"), "at most 5", brand.Cmd("prime", "--mine"), "do not repeat your last message")
	// Who ran it has been asked.
	if q := toldStop(t, x, lookTurn(t, lookPushed)); q != "" {
		t.Errorf("asked although the look has begun:\n%s", q)
	}
	contains(t, "prime --help", sortOK(t, x, "prime", "--help"), "--look")
	sortFails(t, x, api.ExitUsage, "", "prime", "--look", "--mine")

	y, _ := reviewCLI(t, false, 40)
	contains(t, "without the setting", sortOK(t, y, "prime", "--look"), "40 lines of code")
}

func TestLookTextNamesTheReviewOfTheTool(t *testing.T) {
	x, git := reviewCLI(t, true, 40)
	l := sortOK(t, x, "prime", "--look")
	contains(t, "both", l, "code-review", "codex review --base origin/main")
	git("checkout", "-q", "main")
	sortFails(t, x, api.ExitNotFound, "commit the work first", "prime", "--look")
}

func TestOnlyAPlainBranchNameStandsInACommand(t *testing.T) {
	for name, plain := range map[string]bool{
		"main": true, "origin/main": true, "release/1.2_x-y": true,
		"": false, "-x": false, "x;id": false, "origin/x;id": false, "x$(id)": false, "x`id`": false, "x&y": false, "x|y": false,
		"x y": false, "x\ny": false, "x\n": false, "x'y": false, "é": false,
	} {
		if plainBranch(name) != plain {
			t.Errorf("plainBranch(%q) = %v", name, !plain)
		}
	}
	change := secondlook.Change{Branch: "work", Range: "aaa111..bbb222", Onto: "origin/x;id", Lines: 40}
	for _, harness := range []string{"", project.ActorClaudeCode} {
		if got := lookText(change, harness); strings.Contains(got, "x;id") || strings.Contains(got, "codex review") || !strings.Contains(got, change.Range) {
			t.Errorf("%q: %s", harness, got)
		}
	}
}

func TestPrimeLookGivesNoCommandForAnUnusualBranchName(t *testing.T) {
	x, git := reviewCLI(t, false, 30)
	git("update-ref", "refs/remotes/origin/x;id", "refs/remotes/origin/main")
	git("symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/x;id")
	r := x.run("prime", "--look")
	if r.Code != 0 || !strings.Contains(r.Stdout, "code-review") || strings.Contains(r.Stdout, "x;id") {
		t.Fatalf("exit %d\n%s%s", r.Code, r.Stdout, r.Stderr)
	}
	x.Env[brand.Env("ACTOR")] = project.ActorCodex
	r = x.run("prime", "--look")
	if r.Code == 0 || strings.Contains(r.Stdout+r.Stderr, "codex review") || strings.Contains(r.Stdout+r.Stderr, "x;id") {
		t.Fatalf("in Codex: exit %d\n%s%s", r.Code, r.Stdout, r.Stderr)
	}
}
