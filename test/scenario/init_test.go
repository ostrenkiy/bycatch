package scenario

// The installer, through the built binary.
//
// SPEC, "Done when" 5: "`bycatch init` sets up a fresh repo for Claude Code and for Codex, is
// safe to run twice, and `bycatch init --remove` undoes it." And 9: "The skill is under about
// 60 lines and holds no roles, no required step sequences and no emphasis words."
// DESIGN section 9 says what exactly `init` writes; the table there is what these tests
// hold the binary to.
//
// The harness's actors already stand in a directory with a project file, so these tests
// make their own place: a fresh git repository in a temporary directory, and processes
// with the same small, fixed environment the harness gives its own (a home directory, a
// data directory and a clock that belong to the test, nothing of the machine's).

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/bintest"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// ---------------------------------------------------------------------------------------
// The bed: a fresh repository and the machine around it
// ---------------------------------------------------------------------------------------

// initBed is a fresh git repository and what a process run in it sees of the machine.
type initBed struct {
	t    *testing.T
	root string // everything below lives here
	repo string // the repository `init` is run in
	home string // the home directory of every process; init must leave it alone
	data string // where the stores go; it does not exist until init makes it
	// env is the whole environment of a process, before anything says who is calling:
	// what a hook process has.
	env map[string]string
}

// initRun is what one process produced.
type initRun struct {
	line   string
	code   int
	stdout string
	stderr string
}

func (r initRun) String() string {
	return fmt.Sprintf("%s: exit %d\n--- stdout\n%s--- stderr\n%s", r.line, r.code, r.stdout, r.stderr)
}

// initNewBed makes the repository with `git init`, in a directory named name: the
// backlog's name derives from it. The binary is on PATH under its own name, as a harness
// finds it when it runs a hook.
func initNewBed(t *testing.T, name string) *initBed {
	t.Helper()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git is not on PATH: these tests set up a fresh git repository")
	}
	root := t.TempDir()
	// The temp dir may be reached through a symlink; resolve it, so that paths the
	// binary prints compare equal to paths the test builds.
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	}
	b := &initBed{
		t:    t,
		root: root,
		repo: filepath.Join(root, name),
		home: filepath.Join(root, "home"),
		data: filepath.Join(root, "data"),
	}
	bin := filepath.Join(root, "bin")
	for _, dir := range []string{b.repo, b.home, bin, filepath.Join(root, "tmp")} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(bintest.Binary(t), filepath.Join(bin, brand.Name)); err != nil {
		t.Fatal(err)
	}
	clock := filepath.Join(root, "clock")
	if err := os.WriteFile(clock, []byte(fmt.Sprintf("%d\n", bintest.Start.Unix())), 0o644); err != nil {
		t.Fatal(err)
	}
	b.env = map[string]string{
		"PATH":               bin + string(os.PathListSeparator) + os.Getenv("PATH"),
		"HOME":               b.home,
		"TMPDIR":             filepath.Join(root, "tmp"),
		project.EnvClockFile: clock,
		project.EnvDataDir:   b.data,
	}
	// A repository as `git init` leaves it, whatever this machine's git is configured to add.
	r := b.exec(b.repo, map[string]string{"PATH": os.Getenv("PATH"), "HOME": b.home, "GIT_CONFIG_NOSYSTEM": "1"}, "", git, "init", "-q")
	if r.code != 0 {
		t.Fatalf("%s", r)
	}
	return b
}

// exec runs one process to its end.
func (b *initBed) exec(dir string, env map[string]string, stdin, name string, args ...string) initRun {
	b.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	for k, v := range env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	cmd.Stdin = strings.NewReader(stdin)
	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	r := initRun{line: strings.Join(append([]string{filepath.Base(name)}, args...), " "), stdout: stdout.String(), stderr: stderr.String()}
	if err != nil {
		exit, ok := err.(*exec.ExitError)
		if !ok || ctx.Err() != nil || exit.ExitCode() < 0 {
			b.t.Fatalf("%s: %v\n%s", r.line, err, r)
		}
		r.code = exit.ExitCode()
	}
	return r
}

// run runs the binary in the repository as a person at a shell: ana.
func (b *initBed) run(args ...string) initRun {
	b.t.Helper()
	return b.as(map[string]string{project.EnvActor: "ana", project.EnvActorKind: api.KindPerson, project.EnvSession: "ana-terminal"}, args...)
}

// as runs the binary in the repository with the bed's environment and the variables
// that say who is calling: the tool's own, or the ones a harness sets in the commands of
// a session.
func (b *initBed) as(caller map[string]string, args ...string) initRun {
	b.t.Helper()
	env := map[string]string{}
	for k, v := range b.env {
		env[k] = v
	}
	for k, v := range caller {
		env[k] = v
	}
	return b.exec(b.repo, env, "", bintest.Binary(b.t), args...)
}

// ok is run for a command that has to succeed.
func (b *initBed) ok(args ...string) initRun {
	b.t.Helper()
	r := b.run(args...)
	if r.code != api.ExitOK {
		b.t.Fatalf("%s", r)
	}
	return r
}

// init runs `init --tracker --json` with more flags and returns its typed result. The
// table of DESIGN section 9, which these tests hold init to, is that of a repository that
// uses the tracker; TestInitGivesANewRepositoryTheInbox is about the other one.
func (b *initBed) init(flags ...string) api.InitResult {
	b.t.Helper()
	r := b.ok(append([]string{"init", "--tracker", "--json"}, flags...)...)
	var res api.InitResult
	if err := convStrict(r.stdout, &res); err != nil {
		b.t.Fatalf("%v\n%s", err, r)
	}
	return res
}

func (b *initBed) path(rel string) string { return filepath.Join(b.repo, filepath.FromSlash(rel)) }

func (b *initBed) write(rel, content string) {
	b.t.Helper()
	if err := os.MkdirAll(filepath.Dir(b.path(rel)), 0o755); err != nil {
		b.t.Fatal(err)
	}
	if err := os.WriteFile(b.path(rel), []byte(content), 0o644); err != nil {
		b.t.Fatal(err)
	}
}

func (b *initBed) read(rel string) string {
	b.t.Helper()
	data, err := os.ReadFile(b.path(rel))
	if err != nil {
		b.t.Fatal(err)
	}
	return string(data)
}

func (b *initBed) has(rel string) bool {
	_, err := os.Lstat(b.path(rel))
	return err == nil
}

// initTree is every directory, file and link under a root: for a file its mode and a
// hash of its bytes. Two trees that are equal are the same byte for byte. The
// repository's .git is part of it: nothing init does may reach in there.
type initTree map[string]string

func initSnapshot(t *testing.T, root string) initTree {
	t.Helper()
	tree := initTree{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil || rel == "." {
			return err
		}
		rel = filepath.ToSlash(rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case d.IsDir():
			tree[rel] = "directory"
		case info.Mode()&fs.ModeSymlink != 0:
			target, err := os.Readlink(p)
			if err != nil {
				return err
			}
			tree[rel] = "link to " + target
		default:
			data, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			tree[rel] = fmt.Sprintf("file %o sha256 %x", info.Mode().Perm(), sha256.Sum256(data))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

func (b *initBed) tree() initTree { b.t.Helper(); return initSnapshot(b.t, b.repo) }

// initChanges lists what differs between two trees, one line each; none means the trees
// are the same byte for byte.
func initChanges(before, after initTree) []string {
	var out []string
	for p, was := range before {
		switch is, ok := after[p]; {
		case !ok:
			out = append(out, "gone: "+p)
		case is != was:
			out = append(out, fmt.Sprintf("changed: %s (%s, was %s)", p, is, was))
		}
	}
	for p := range after {
		if _, ok := before[p]; !ok {
			out = append(out, "new: "+p)
		}
	}
	sort.Strings(out)
	return out
}

// initMark is the mark by which an attached repository is told from another one at its
// path. It lies in the git directory, is no part of the setup that is committed, and goes
// with `init --remove` like the rest.
const initMark = ".git/" + brand.Name + "-id"

// initNewFiles lists the files and links of after that before does not have, but for the mark.
func initNewFiles(before, after initTree) []string {
	var out []string
	for p, what := range after {
		if _, ok := before[p]; !ok && what != "directory" && p != initMark {
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

// The paths of DESIGN section 9, "What `bycatch init` writes", with the product's name in them.
func initSkillClaude() string { return ".claude/skills/" + brand.SkillName() + "/SKILL.md" }
func initSkillCodex() string  { return ".agents/skills/" + brand.SkillName() + "/SKILL.md" }
func initRules() string       { return ".codex/rules/" + brand.Name + ".rules" }

const (
	initSettings   = ".claude/settings.json"
	initCodexHooks = ".codex/hooks.json"
	initAgents     = "AGENTS.md"
)

// initClaudeSet and initCodexSet are what each harness gets; the project file belongs to both.
func initClaudeSet() []string { return []string{initSkillClaude(), initSettings} }
func initCodexSet() []string {
	return []string{initSkillCodex(), initCodexHooks, initRules(), initAgents}
}

func initSorted(lists ...[]string) []string {
	var out []string
	for _, l := range lists {
		out = append(out, l...)
	}
	sort.Strings(out)
	return out
}

// initEveryday are the commands DESIGN section 9 lets run without a prompt: "Commands:
// `prime`, `add`, `claim`, `show`, `note`, `update`, `done`, `reopen`, `cancel`, `ask`,
// `answer`, `ready`, `groom`, `homes`, `query`."
var initEveryday = []string{"prime", "add", "claim", "show", "note", "update", "done", "reopen", "cancel", "ask", "answer", "ready", "groom", "homes", "query", "check"}

// initHook is one command hook of a settings file.
type initHook struct {
	Type    string `json:"type"`
	Command string `json:"command"`
	Timeout int    `json:"timeout"`
}

// initSettingsFile is the part of .claude/settings.json and of .codex/hooks.json that
// init writes to.
type initSettingsFile struct {
	Hooks map[string][]struct {
		Hooks []initHook `json:"hooks"`
	} `json:"hooks"`
	Permissions struct {
		Allow []string `json:"allow"`
	} `json:"permissions"`
	Sandbox struct {
		Filesystem struct {
			AllowWrite []string `json:"allowWrite"`
		} `json:"filesystem"`
	} `json:"sandbox"`
}

func (b *initBed) settings(rel string) initSettingsFile {
	b.t.Helper()
	var f initSettingsFile
	if err := json.Unmarshal([]byte(b.read(rel)), &f); err != nil {
		b.t.Fatalf("%s is not JSON: %v\n%s", rel, err, b.read(rel))
	}
	return f
}

// ours picks the hooks of an event that run the binary's hook command.
func (f initSettingsFile) ours(event string) []initHook {
	var out []initHook
	for _, entry := range f.Hooks[event] {
		for _, h := range entry.Hooks {
			if strings.Contains(h.Command, brand.Cmd("hook")) {
				out = append(out, h)
			}
		}
	}
	return out
}

// initHookCommand is the hook command text of DESIGN section 9: "Hook command text,
// identical in both harnesses apart from the harness name, and kept byte-stable across
// releases because Codex keys hook trust on it:
//
//	command -v bycatch >/dev/null 2>&1 && bycatch hook session-start --harness claude-code || true"
func initHookCommand(event, harness string) string {
	return fmt.Sprintf("command -v %[1]s >/dev/null 2>&1 && %[1]s hook %[2]s --harness %[3]s || true", brand.Name, event, harness)
}

// checkHooks holds the two hooks of one settings file to the design: the exact
// command text, and "Timeouts: 10 s for session start; 5 s (Claude Code) and 3 s (Codex)
// for session end."
func (b *initBed) checkHooks(rel, harness string, endTimeout int) {
	b.t.Helper()
	f := b.settings(rel)
	for _, want := range []struct {
		event   string
		command string
		timeout int
	}{
		{"SessionStart", initHookCommand("session-start", harness), 10},
		{"SessionEnd", initHookCommand("session-end", harness), endTimeout},
	} {
		got := f.ours(want.event)
		if len(got) != 1 {
			b.t.Errorf("%s: want one %s hook that runs `%s`, got %+v", rel, want.event, brand.Cmd("hook"), got)
			continue
		}
		if got[0].Type != "command" || got[0].Command != want.command || got[0].Timeout != want.timeout {
			b.t.Errorf("%s, %s: got  %+v\nwant {Type:command Command:%s Timeout:%d}", rel, want.event, got[0], want.command, want.timeout)
		}
	}
}

// ---------------------------------------------------------------------------------------
// init
// ---------------------------------------------------------------------------------------

// TestInitSetsUpAFreshRepository: SPEC "Done when" 5, "`bycatch init` sets up a fresh repo
// for Claude Code and for Codex". DESIGN section 9, "What `bycatch init` writes": the table of
// seven paths, and under it "`init` is idempotent …, writes through a temporary file and
// rename, creates the data directory, and never writes user-level or global files."
func TestInitSetsUpAFreshRepository(t *testing.T) {
	b := initNewBed(t, "webshop")
	before := b.tree()
	res := b.init()

	// DESIGN 2: "`init` writes `project = "<directory name>-<4 random hex digits>"`
	// unless `--project NAME` is given".
	if !regexp.MustCompile(`^webshop-[0-9a-f]{4}$`).MatchString(res.Project) {
		t.Errorf("the backlog is named after the directory and four hex digits, got %q", res.Project)
	}
	if res.Root != b.repo {
		t.Errorf("init reports the root %q, want %q", res.Root, b.repo)
	}

	// The seven paths of the table, and nothing else: no other file appears, none that
	// was there changes, and the repository's own .git gets the mark alone.
	after := b.tree()
	want := initSorted([]string{brand.ProjectFile()}, initClaudeSet(), initCodexSet())
	if got := initNewFiles(before, after); !slices.Equal(got, want) {
		t.Errorf("init created\n  %q\nDESIGN section 9 lists\n  %q", got, want)
	}
	if _, ok := after[initMark]; !ok {
		t.Errorf("init did not mark the repository: there is no %s", initMark)
	}
	for _, change := range initChanges(before, after) {
		if !strings.HasPrefix(change, "new: ") {
			t.Errorf("init changed what the repository had: %s", change)
		}
	}
	for _, p := range want {
		if !slices.ContainsFunc(res.Actions, func(a api.InitAction) bool { return a.Path == p && a.Action == "created" }) {
			t.Errorf("init does not report %s as created: %+v", p, res.Actions)
		}
	}

	// `.bycatch.toml` | the project name.
	if file := b.read(brand.ProjectFile()); !regexp.MustCompile(`(?m)^project = "` + regexp.QuoteMeta(res.Project) + `"$`).MatchString(file) {
		t.Errorf("%s does not name the project %q:\n%s", brand.ProjectFile(), res.Project, file)
	}
	// `.claude/skills/bycatch/SKILL.md` | the skill; `.agents/skills/bycatch/SKILL.md` | the same skill text.
	if b.read(initSkillClaude()) != b.read(initSkillCodex()) {
		t.Errorf("%s and %s differ; DESIGN: \"the same skill text\"", initSkillClaude(), initSkillCodex())
	}
	// `.claude/settings.json` | merged: `SessionStart` and `SessionEnd` command hooks;
	// `permissions.allow` gets the everyday-command rules; `sandbox.filesystem.allowWrite`
	// gets this project's store directory.
	b.checkHooks(initSettings, "claude-code", 5)
	claude := b.settings(initSettings)
	if len(claude.Permissions.Allow) == 0 || len(claude.Sandbox.Filesystem.AllowWrite) == 0 {
		t.Errorf("%s has no allow rules or no sandbox paths: %+v", initSettings, claude)
	}
	// `.codex/hooks.json` | merged: the same two hooks (SessionEnd `timeout` 3); nothing
	// added at top level.
	b.checkHooks(initCodexHooks, "codex", 3)
	var top map[string]json.RawMessage
	if err := json.Unmarshal([]byte(b.read(initCodexHooks)), &top); err != nil || len(top) != 1 || top["hooks"] == nil {
		t.Errorf("%s holds the key hooks and nothing else at top level, got %v (%v)", initCodexHooks, top, err)
	}
	// `.codex/rules/bycatch.rules` | the prefix rules for the everyday commands.
	if rules := b.read(initRules()); !strings.Contains(rules, `decision="allow"`) || !strings.Contains(rules, "prefix_rule(") {
		t.Errorf("%s holds no prefix rule that allows:\n%s", initRules(), rules)
	}
	// `AGENTS.md` | a block of about ten lines between the markers: what the backlog is,
	// a line asking for `bycatch prime` when no state block is in context, a pointer to the skill.
	agents := b.read(initAgents)
	_, rest, opened := strings.Cut(agents, brand.MarkerBegin()+"\n")
	block, _, closed := strings.Cut(rest, brand.MarkerEnd())
	if !opened || !closed {
		t.Fatalf("%s has no block between %s and %s:\n%s", initAgents, brand.MarkerBegin(), brand.MarkerEnd(), agents)
	}
	if n := strings.Count(block, "\n"); n < 3 || n > 15 {
		t.Errorf("the block in %s is %d lines; DESIGN: \"about ten\"", initAgents, n)
	}
	if !strings.Contains(block, "`"+brand.Cmd("prime")+"`") || !strings.Contains(block, "skill") {
		t.Errorf("the block asks for `%s` and points to the skill:\n%s", brand.Cmd("prime"), block)
	}

	// The hooks it writes name a command that exists, with the events and the flag that
	// command's help knows.
	helper := bintest.NewWorld(t, bintest.Local).Actor("ana", "person", "ana-terminal")
	if !slices.Contains(convCommands(t, helper), "hook") {
		t.Errorf("the hooks run `%s`, and the root help lists no such command", brand.Cmd("hook"))
	}
	for _, word := range []string{"session-start", "session-end", "--harness", "claude-code", "codex"} {
		if !strings.Contains(convHelp(t, helper, "hook"), word) {
			t.Errorf("the hooks run `%s` with %s, which its help does not know", brand.Cmd("hook"), word)
		}
	}

	// "creates the data directory, and never writes user-level or global files".
	if info, err := os.Stat(b.data); err != nil || !info.IsDir() {
		t.Errorf("init did not create the data directory %s: %v", b.data, err)
	}
	if left := initSnapshot(t, b.home); len(left) != 0 {
		t.Errorf("init wrote into the home directory: %v", left)
	}

	// "After writing it prints what a person still has to do: trust the folder in Claude
	// Code; in Codex trust the project and review the two hooks in `/hooks`."
	next := strings.Join(res.Next, "\n")
	for _, part := range []string{"Claude Code", "Codex", "trust", "/hooks"} {
		if !strings.Contains(next, part) {
			t.Errorf("what is left for a person does not mention %q:\n%s", part, next)
		}
	}
	if text := b.ok("init").stdout; !strings.Contains(text, res.Project) || !strings.Contains(text, "/hooks") {
		t.Errorf("init, as text, names the project and what is left for a person:\n%s", text)
	}
}

// TestInitTwiceChangesNoByte: SPEC "Done when" 5, "is safe to run twice". DESIGN section
// 9: "`init` is idempotent (a second run reports every path as unchanged and changes no
// byte)".
func TestInitTwiceChangesNoByte(t *testing.T) {
	b := initNewBed(t, "webshop")
	first := b.init()
	once := b.tree()

	again := b.init()
	if changes := initChanges(once, b.tree()); len(changes) > 0 {
		t.Errorf("the second init changed the repository:\n  %s", strings.Join(changes, "\n  "))
	}
	if again.Project != first.Project {
		t.Errorf("the second init names the project %q, the first named it %q", again.Project, first.Project)
	}
	if len(again.Actions) == 0 {
		t.Errorf("the second init reports no path")
	}
	for _, a := range again.Actions {
		if a.Action != "unchanged" {
			t.Errorf("the second init reports %s as %s, want unchanged", a.Path, a.Action)
		}
	}

	// A third time, as text, and still nothing moves.
	b.ok("init")
	if changes := initChanges(once, b.tree()); len(changes) > 0 {
		t.Errorf("the third init changed the repository:\n  %s", strings.Join(changes, "\n  "))
	}
	if left := initSnapshot(t, b.home); len(left) != 0 {
		t.Errorf("init wrote into the home directory: %v", left)
	}
}

// TestInitRemoveUndoesIt: SPEC "Done when" 5, "`bycatch init --remove` undoes it." In a fresh
// repository that means: the tree is byte for byte what it was before init, the
// directories init made included.
func TestInitRemoveUndoesIt(t *testing.T) {
	b := initNewBed(t, "webshop")
	b.write("README.md", "# webshop\n")
	b.write("src/main.go", "package main\n\nfunc main() {}\n")
	before := b.tree()

	b.init()
	if changes := initChanges(before, b.tree()); len(changes) == 0 {
		t.Fatal("init changed nothing; there is nothing to undo")
	}
	r := b.ok("init", "--remove", "--json")
	var res api.InitResult
	if err := convStrict(r.stdout, &res); err != nil {
		t.Fatalf("%v\n%s", err, r)
	}
	if changes := initChanges(before, b.tree()); len(changes) > 0 {
		t.Errorf("after init and init --remove the repository is not what it was:\n  %s", strings.Join(changes, "\n  "))
	}
	for _, p := range initSorted([]string{brand.ProjectFile()}, initClaudeSet(), initCodexSet()) {
		if !slices.ContainsFunc(res.Actions, func(a api.InitAction) bool { return a.Path == p && a.Action == "removed" }) {
			t.Errorf("init --remove does not report %s as removed: %+v", p, res.Actions)
		}
	}
	if left := initSnapshot(t, b.home); len(left) != 0 {
		t.Errorf("init or init --remove wrote into the home directory: %v", left)
	}

	// And the whole of it again: set up, removed, the same tree.
	b.init()
	b.ok("init", "--remove")
	if changes := initChanges(before, b.tree()); len(changes) > 0 {
		t.Errorf("a second round of init and init --remove left:\n  %s", strings.Join(changes, "\n  "))
	}
}

// initHolds reports whether everything of before is still in after: every key of an
// object with what it held, and every element of a list, unchanged and in its order.
func initHolds(before, after any) bool {
	switch was := before.(type) {
	case map[string]any:
		is, ok := after.(map[string]any)
		if !ok {
			return false
		}
		for k, v := range was {
			if now, ok := is[k]; !ok || !initHolds(v, now) {
				return false
			}
		}
		return true
	case []any:
		is, ok := after.([]any)
		if !ok {
			return false
		}
		i := 0
		for _, v := range was {
			for i < len(is) && !reflect.DeepEqual(v, is[i]) {
				i++
			}
			if i == len(is) {
				return false
			}
			i++
		}
		return true
	default:
		return reflect.DeepEqual(before, after)
	}
}

func initJSON(t *testing.T, text string) any {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(text), &v); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, text)
	}
	return v
}

// TestInitKeepsWhatTheRepositoryHad: the same two promises in a repository that already
// has harness files of its own. DESIGN section 9: `.claude/settings.json` "other keys
// untouched; our entries recognised by their command text"; `.codex/hooks.json` "foreign
// content untouched"; `AGENTS.md` "replaced in place when present, else appended;
// `--remove` deletes the block".
//
// What the repository had survives init unchanged, a second init changes no byte, and
// init --remove leaves the tree byte for byte as it was.
func TestInitKeepsWhatTheRepositoryHad(t *testing.T) {
	b := initNewBed(t, "webshop")
	own := map[string]string{
		"README.md":                      "# webshop\n",
		"src/main.go":                    "package main\n\nfunc main() {}\n",
		".claude/skills/review/SKILL.md": "---\nname: review\ndescription: house review rules\n---\n\nRead the diff before the description.\n",
		".codex/config.toml":             "model = \"gpt-5.2-codex\"\napproval_policy = \"on-request\"\n",
		".codex/rules/make.rules":        "prefix_rule(pattern=[\"make\"], decision=\"allow\")\n",
		// Written by hand: its own indentation, lists on one line.
		initSettings: `{
  "permissions": {
    "allow": ["Bash(go test *)", "Bash(make *)"],
    "deny": ["Read(./.env)"]
  },
  "hooks": {
    "SessionStart": [
      {"hooks": [{"type": "command", "command": "echo welcome to the webshop"}]}
    ],
    "PostToolUse": [
      {"matcher": "Edit|Write", "hooks": [{"type": "command", "command": "gofmt -l ."}]}
    ]
  },
  "env": {"GOFLAGS": "-mod=mod"}
}
`,
		// Written by a tool: one line.
		initCodexHooks: `{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"echo hello from codex","timeout":5}]}],"Stop":[{"hooks":[{"type":"command","command":"make lint"}]}]}}` + "\n",
		// No newline at its end, as files written by hand often are.
		initAgents: "# Agents\n\nRun `make test` before you finish.\n\n## Style\n\nTabs, not spaces.",
	}
	for rel, content := range own {
		b.write(rel, content)
	}
	before := b.tree()

	res := b.init()
	// The files init only adds to still hold all they held.
	for _, rel := range []string{initSettings, initCodexHooks} {
		if !initHolds(initJSON(t, own[rel]), initJSON(t, b.read(rel))) {
			t.Errorf("%s no longer holds what the repository had in it.\n--- before\n%s--- after init\n%s", rel, own[rel], b.read(rel))
		}
	}
	if !strings.HasPrefix(b.read(initAgents), own[initAgents]) {
		t.Errorf("%s no longer starts with the repository's own text:\n%s", initAgents, b.read(initAgents))
	}
	// Every other file of the repository is untouched.
	for rel, content := range own {
		if rel != initSettings && rel != initCodexHooks && rel != initAgents && b.read(rel) != content {
			t.Errorf("init changed %s, which is the repository's own", rel)
		}
	}
	// And init did its work in them: both of its hooks stand beside the repository's own.
	b.checkHooks(initSettings, "claude-code", 5)
	b.checkHooks(initCodexHooks, "codex", 3)
	if !strings.Contains(b.read(initAgents), brand.MarkerBegin()) {
		t.Errorf("%s did not get the block", initAgents)
	}
	// "nothing added at top level" of the Codex hooks file.
	var top map[string]json.RawMessage
	if err := json.Unmarshal([]byte(b.read(initCodexHooks)), &top); err != nil || len(top) != 1 {
		t.Errorf("%s got keys at top level beside hooks: %v (%v)", initCodexHooks, top, err)
	}
	for _, rel := range []string{initSettings, initCodexHooks, initAgents} {
		if !slices.ContainsFunc(res.Actions, func(a api.InitAction) bool { return a.Path == rel && a.Action == "updated" }) {
			t.Errorf("init does not report %s as updated: %+v", rel, res.Actions)
		}
	}

	// Safe to run twice.
	once := b.tree()
	b.init()
	if changes := initChanges(once, b.tree()); len(changes) > 0 {
		t.Errorf("the second init changed the repository:\n  %s", strings.Join(changes, "\n  "))
	}

	// Undone.
	b.ok("init", "--remove")
	if changes := initChanges(before, b.tree()); len(changes) > 0 {
		t.Errorf("after init and init --remove the repository is not what it was:\n  %s", strings.Join(changes, "\n  "))
		for _, rel := range []string{initSettings, initCodexHooks, initAgents} {
			if b.has(rel) && b.read(rel) != own[rel] {
				t.Logf("%s\n--- before init\n%s\n--- after init --remove\n%s", rel, own[rel], b.read(rel))
			}
		}
	}
}

// TestInitRemoveKeepsEmptyListsTheRepositoryHad: what `init --remove` gives back of a
// settings file whose own content stands on the paths init adds to.
//
// Decided by the design owner: --remove prunes the containers it leaves empty, so
// content with entries of its own comes back byte for byte, and an empty list or
// object that stood on one of init's paths before init is not kept. A settings file
// that held nothing else is then gone, and the .claude directory with it when that is
// empty. SPEC "Done when" 5: "`bycatch init --remove` undoes it"; this test states how far.
func TestInitRemoveKeepsEmptyListsTheRepositoryHad(t *testing.T) {
	const gone = "(the file is gone)"
	for name, tt := range map[string]struct{ settings, after string }{
		"an allow list and hooks with entries of their own": {
			settings: "{\n  \"permissions\": {\n    \"allow\": [\"Bash(make test)\"],\n    \"deny\": [\"Read(./.env)\"]\n  },\n" +
				"  \"hooks\": {\n    \"SessionStart\": [{\"hooks\": [{\"type\": \"command\", \"command\": \"echo hi\"}]}]\n  }\n}\n",
			after: "", // as it was
		},
		"an empty allow list beside a deny rule": {
			settings: "{\n  \"permissions\": {\n    \"allow\": [],\n    \"deny\": [\"Read(./.env)\"]\n  }\n}\n",
			after:    "{\n  \"permissions\": {\n    \"deny\": [\"Read(./.env)\"]\n  }\n}\n",
		},
		"an empty hooks object beside env": {
			settings: "{\n  \"env\": {\"GOFLAGS\": \"-mod=mod\"},\n  \"hooks\": {}\n}\n",
			after:    "{\n  \"env\": {\"GOFLAGS\": \"-mod=mod\"}\n}\n",
		},
		"nothing but an empty list of hooks": {
			settings: "{\n  \"hooks\": {\n    \"SessionStart\": []\n  }\n}\n",
			after:    gone,
		},
	} {
		t.Run(name, func(t *testing.T) {
			b := initNewBed(t, "webshop")
			b.write(initSettings, tt.settings)
			before := b.tree()

			b.init()
			if !initHolds(initJSON(t, tt.settings), initJSON(t, b.read(initSettings))) {
				t.Errorf("%s no longer holds what the repository had in it after init:\n%s", initSettings, b.read(initSettings))
			}
			b.ok("init", "--remove")
			after := gone
			if b.has(initSettings) {
				after = b.read(initSettings)
			}
			want := tt.after
			if want == "" {
				want = tt.settings
				if changes := initChanges(before, b.tree()); len(changes) > 0 {
					t.Errorf("after init and init --remove the repository is not what it was:\n  %s", strings.Join(changes, "\n  "))
				}
			}
			if after != want {
				t.Errorf("%s after init and init --remove:\n%s\nwant:\n%s\n--- before init\n%s", initSettings, after, want, tt.settings)
			}
			if want == gone && b.has(".claude") {
				t.Errorf("the .claude directory, left empty, is still there")
			}
		})
	}
}

// TestInitOnlyOneHarness: DESIGN section 9, "`--only claude` or `--only codex` limits it
// to one harness (the `AGENTS.md` block belongs to the Codex set)". Each harness alone is
// set up, is safe to set up twice, and is taken out again; and taking one harness out of
// a repository set up for both leaves the other one working.
func TestInitOnlyOneHarness(t *testing.T) {
	sets := map[string][]string{"claude": initClaudeSet(), "codex": initCodexSet()}
	other := map[string]string{"claude": "codex", "codex": "claude"}

	for _, harness := range []string{"claude", "codex"} {
		t.Run(harness, func(t *testing.T) {
			b := initNewBed(t, "webshop")
			before := b.tree()

			// Alone: its files and the project file, and none of the other harness's.
			b.init("--only", harness)
			alone := b.tree()
			want := initSorted([]string{brand.ProjectFile()}, sets[harness])
			if got := initNewFiles(before, alone); !slices.Equal(got, want) {
				t.Errorf("init --only %s created\n  %q\nwant\n  %q", harness, got, want)
			}
			b.init("--only", harness)
			if changes := initChanges(alone, b.tree()); len(changes) > 0 {
				t.Errorf("the second init --only %s changed the repository:\n  %s", harness, strings.Join(changes, "\n  "))
			}
			// A first command works with that alone.
			if r := b.run("prime"); r.code != api.ExitOK {
				t.Errorf("after init --only %s a first command fails:\n%s", harness, r)
			}
			b.ok("init", "--remove", "--only", harness)
			if changes := initChanges(before, b.tree()); len(changes) > 0 {
				t.Errorf("after init --only %[1]s and init --remove --only %[1]s the repository is not what it was:\n  %s", harness, strings.Join(changes, "\n  "))
			}

			// Out of both: the other harness keeps every byte of its setup, and the
			// backlog it works on.
			full := b.init()
			both := b.tree()
			b.ok("init", "--remove", "--only", harness)
			left := b.tree()
			for _, p := range sets[harness] {
				if _, there := left[p]; there {
					t.Errorf("init --remove --only %s left %s", harness, p)
				}
			}
			for _, p := range append([]string{brand.ProjectFile()}, sets[other[harness]]...) {
				if left[p] != both[p] {
					t.Errorf("init --remove --only %s touched %s, which the %s setup uses: %q, was %q", harness, p, other[harness], left[p], both[p])
				}
			}
			var state api.PrimeResult
			r := b.ok("prime", "--json")
			if err := convStrict(r.stdout, &state); err != nil || state.Project != full.Project {
				t.Errorf("with %s removed, a command still reaches the backlog %q; got %q (%v)", harness, full.Project, state.Project, err)
			}
			// Then the other one too, and nothing is left.
			b.ok("init", "--remove", "--only", other[harness])
			if changes := initChanges(before, b.tree()); len(changes) > 0 {
				t.Errorf("with both harnesses removed one after the other the repository is not what it was:\n  %s", strings.Join(changes, "\n  "))
			}
		})
	}
}

// TestInitOnlyProject: DESIGN section 7, "`init` | `[--project NAME] [--only
// claude|codex|project] [--no-allow] [--remove]`", and section 9: "`--only project`
// writes the project file alone, for people who installed the plugin and want no project
// hooks beside it."
func TestInitOnlyProject(t *testing.T) {
	b := initNewBed(t, "webshop")
	before := b.tree()

	r := b.run("init", "--tracker", "--only", "project", "--json")
	if r.code != api.ExitOK {
		t.Fatalf("init --only project is the third form DESIGN gives --only:\n%s", r)
	}
	var res api.InitResult
	if err := convStrict(r.stdout, &res); err != nil {
		t.Fatalf("%v\n%s", err, r)
	}
	if got := initNewFiles(before, b.tree()); !slices.Equal(got, []string{brand.ProjectFile()}) {
		t.Errorf("init --only project created %q; it writes the project file alone", got)
	}
	// That is enough for a command to find its backlog.
	var state api.PrimeResult
	r = b.ok("prime", "--json")
	if err := convStrict(r.stdout, &state); err != nil || state.Project != res.Project {
		t.Errorf("after init --only project a command reaches the backlog %q; got %q (%v)", res.Project, state.Project, err)
	}
}

// TestInitNamesTheBacklog: DESIGN section 2, "`init` writes `project = "<directory
// name>-<4 random hex digits>"` unless `--project NAME` is given", and section 9,
// "`.bycatch.toml` | the project name | never overwritten when present".
func TestInitNamesTheBacklog(t *testing.T) {
	t.Run("with --project", func(t *testing.T) {
		b := initNewBed(t, "webshop")
		if res := b.init("--project", "shop-backlog"); res.Project != "shop-backlog" {
			t.Errorf("init --project shop-backlog names the backlog %q", res.Project)
		}
		if file := b.read(brand.ProjectFile()); !strings.Contains(file, `project = "shop-backlog"`) {
			t.Errorf("%s does not name shop-backlog:\n%s", brand.ProjectFile(), file)
		}
		// Asking for another name later does not rewrite the file.
		file := b.read(brand.ProjectFile())
		if r := b.run("init", "--project", "another-name"); r.code == api.ExitOK {
			t.Errorf("init --project another-name succeeded on a repository that names its backlog already:\n%s", r)
		}
		if b.read(brand.ProjectFile()) != file {
			t.Errorf("%s was rewritten:\n%s", brand.ProjectFile(), b.read(brand.ProjectFile()))
		}
	})
	t.Run("with a project file already there", func(t *testing.T) {
		// A second clone: the file came with the repository.
		b := initNewBed(t, "webshop")
		file := "# the team's backlog\nproject = \"webshop-7c1e\"\n"
		b.write(brand.ProjectFile(), file)
		if res := b.init(); res.Project != "webshop-7c1e" {
			t.Errorf("init names the backlog %q; the project file says webshop-7c1e", res.Project)
		}
		if b.read(brand.ProjectFile()) != file {
			t.Errorf("init rewrote %s:\n%s", brand.ProjectFile(), b.read(brand.ProjectFile()))
		}
	})
	t.Run("two repositories with the same directory name", func(t *testing.T) {
		// DESIGN 2: "so two unrelated repos with the same directory name do not share a
		// backlog." Two sets of four hex digits coincide once in 65,536 runs; four sets
		// are not all the same by chance.
		names := map[string]bool{}
		for range 4 {
			names[initNewBed(t, "webshop").init("--only", "claude").Project] = true
		}
		if len(names) < 2 {
			t.Errorf("four repositories named webshop all got the backlog %v", names)
		}
	})
}

// TestInitPreAllowsTheEverydayCommandsOnly: DESIGN section 9, "What is pre-allowed, and
// what is not. The allow entries exist so that a session can use the backlog without a
// prompt on every call, and they are as narrow as that purpose:
//
//   - Commands: `prime`, `add`, `claim`, `show`, `note`, `update`, `done`, `reopen`,
//     `cancel`, `ask`, `answer`, `ready`, `groom`, `homes`, `query`, `check`. Not `init` (rewrites project
//     configuration), `serve` (opens a port), `digest` (`--push` sends data off the
//     machine) or `export`: those are a person's actions and keep prompting.
//   - Files: only `<data dir>/<project>`, never the data directory as a whole, so a
//     sandboxed command in one repository cannot touch another repository's backlog."
//
// The table above it gives the form: Claude Code, "`permissions.allow` with one `Bash(Bycatch
// <command> *)` rule per everyday command"; Codex, "`.codex/rules/bycatch.rules` with one
// `prefix_rule` per everyday command, `decision="allow"`".
func TestInitPreAllowsTheEverydayCommandsOnly(t *testing.T) {
	b := initNewBed(t, "webshop")
	res := b.init()
	helper := bintest.NewWorld(t, bintest.Local).Actor("ana", "person", "ana-terminal")
	commands := convCommands(t, helper)
	for _, name := range initEveryday {
		if !slices.Contains(convUnlisted, name) && !slices.Contains(commands, name) {
			t.Fatalf("DESIGN section 9 pre-allows %q, and the root help lists no such command", name)
		}
	}

	// Claude Code: one rule per everyday command, and no rule for anything else of ours.
	claude := b.settings(initSettings)
	var want []string
	for _, name := range initEveryday {
		want = append(want, "Bash("+brand.Cmd(name)+" *)")
	}
	var ours []string
	for _, rule := range claude.Permissions.Allow {
		if strings.HasPrefix(rule, "Bash("+brand.Name+" ") || strings.HasPrefix(rule, "Bash("+brand.Name+")") {
			ours = append(ours, rule)
		}
	}
	if !slices.Equal(initSorted(ours), initSorted(want)) {
		t.Errorf("%s allows\n  %q\nwant one rule per everyday command and no other:\n  %q", initSettings, ours, want)
	}

	// Codex: one prefix rule per everyday command; none for the bare program, which
	// would allow every command, and none for a command that is a person's action.
	rule := regexp.MustCompile(`(?m)^prefix_rule\(pattern=\[([^\]]*)\], decision="allow"\)`)
	var allowed []string
	for _, m := range rule.FindAllStringSubmatch(b.read(initRules()), -1) {
		allowed = append(allowed, strings.Join(strings.Fields(strings.NewReplacer(`"`, "", ",", " ").Replace(m[1])), " "))
	}
	var wantRules []string
	for _, name := range initEveryday {
		wantRules = append(wantRules, brand.Cmd(name))
	}
	if !slices.Equal(initSorted(allowed), initSorted(wantRules)) {
		t.Errorf("%s allows the prefixes\n  %q\nwant one per everyday command and no other:\n  %q", initRules(), allowed, wantRules)
	}

	// Files: the store directory of this project, on macOS and on Linux, and never a
	// data directory as a whole.
	paths := claude.Sandbox.Filesystem.AllowWrite
	if len(paths) != 2 {
		t.Errorf("%s lets the sandbox write %q; want this project's store directory, \"its macOS and its Linux path\"", initSettings, paths)
	}
	for _, p := range paths {
		if path.Base(p) != res.Project {
			t.Errorf("%s lets the sandbox write %q, which is not the directory of project %q alone", initSettings, p, res.Project)
		}
	}
}

// TestInitNoAllow: DESIGN section 9, `.claude/settings.json` "`--no-allow` skips the
// last two" (the allow rules and the sandbox paths) and `.codex/rules/bycatch.rules`
// "`--no-allow` skips it".
func TestInitNoAllow(t *testing.T) {
	b := initNewBed(t, "webshop")
	before := b.tree()
	b.init("--no-allow")

	want := initSorted([]string{brand.ProjectFile(), initSkillClaude(), initSettings, initSkillCodex(), initCodexHooks, initAgents})
	if got := initNewFiles(before, b.tree()); !slices.Equal(got, want) {
		t.Errorf("init --no-allow created\n  %q\nwant everything but %s:\n  %q", got, initRules(), want)
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal([]byte(b.read(initSettings)), &top); err != nil || len(top) != 1 || top["hooks"] == nil {
		t.Errorf("%s holds the hooks and neither permissions nor sandbox, got %v (%v)", initSettings, top, err)
	}
	// The hooks are there all the same.
	b.checkHooks(initSettings, "claude-code", 5)
	b.checkHooks(initCodexHooks, "codex", 3)

	b.ok("init", "--remove")
	if changes := initChanges(before, b.tree()); len(changes) > 0 {
		t.Errorf("after init --no-allow and init --remove the repository is not what it was:\n  %s", strings.Join(changes, "\n  "))
	}
}

// TestInitAllOrNothing: DESIGN section 9, "When run inside a harness sandbox that
// protects `.claude/`, `.codex/` or `.agents/`, it says so instead of failing halfway."
// A sandbox is stood in for by a directory that cannot be written: init fails, names the
// path and what a person can do, and leaves the repository exactly as it was. With the
// protection gone, the same command sets everything up.
func TestInitAllOrNothing(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("running as root: a directory cannot be protected from this process")
	}
	b := initNewBed(t, "webshop")
	b.write(".codex/config.toml", "model = \"gpt-5.2-codex\"\n")
	unprotect := protectDir(t, b.path(".codex"))
	before := b.tree()

	r := b.run("init", "--json")
	var doc struct {
		Error *api.Error `json:"error"`
	}
	if err := convStrict(r.stdout, &doc); r.code == api.ExitOK || err != nil || doc.Error == nil {
		t.Fatalf("init has to fail where it cannot write .codex/, with one error document (%v):\n%s", err, r)
	}
	if e := doc.Error; r.code != e.Code.ExitCode() || !strings.Contains(e.Message, ".codex") || len(e.Hints) == 0 {
		t.Errorf("the error names the path it could not write and says what to do next; exit %d, %+v", r.code, e)
	}
	if changes := initChanges(before, b.tree()); len(changes) > 0 {
		t.Errorf("init failed halfway; it left:\n  %s", strings.Join(changes, "\n  "))
	}
	if left := initSnapshot(t, b.home); len(left) != 0 {
		t.Errorf("the failed init wrote into the home directory: %v", left)
	}

	unprotect()
	b.init()
	if got, want := initNewFiles(before, b.tree()), initSorted([]string{brand.ProjectFile()}, initClaudeSet(), initCodexSet()); !slices.Equal(got, want) {
		t.Errorf("with the directory writable again init created\n  %q\nwant\n  %q", got, want)
	}
}

// ---------------------------------------------------------------------------------------
// The skill
// ---------------------------------------------------------------------------------------

var (
	// A sentence that hands the reader a role: "You are …" where a sentence starts, or
	// the other usual ways of saying it.
	initRole = regexp.MustCompile(`(^|[.!?:]\s+|^[\s>*#-]+)(You are|You're|You act as)\b|(?i)\b(act as an?|acting as an?|your role|your persona)\b`)
	// A line of a numbered sequence: "1. …", "2) …", "Step 3: …".
	initNumbered = regexp.MustCompile(`(?i)^\s*(\d+[.)]\s|step \d+\b)`)
	// A word in capitals.
	initCapitals = regexp.MustCompile(`\b[A-Z][A-Z]+\b`)
	initCodeSpan = regexp.MustCompile("`[^`]*`")
)

// initAbbreviations are words in capitals that are names of things, not emphasis.
var initAbbreviations = []string{"API", "CI", "CLI", "HTTP", "ID", "JSON", "PR", "SQL", "TOML", "URL", "UTC"}

// initLint says what is wrong with one line of guidance that the tool hands to agents,
// by the three rules of SPEC "Done when" 9: no roles, no required step sequences, no
// emphasis words. Text between ticks is a command or a name and is not read as prose.
func initLint(line string) []string {
	var wrong []string
	if m := initRole.FindString(line); m != "" {
		wrong = append(wrong, fmt.Sprintf("gives the reader a role (%q)", strings.TrimSpace(m)))
	}
	if initNumbered.MatchString(line) {
		wrong = append(wrong, "is a step of a numbered sequence")
	}
	for _, word := range initCapitals.FindAllString(initCodeSpan.ReplaceAllString(line, ""), -1) {
		if !slices.Contains(initAbbreviations, word) {
			wrong = append(wrong, "has a word in capitals, "+word)
		}
	}
	return wrong
}

// TestInitSkill: SPEC "Done when" 9, "The skill is under about 60 lines and holds no
// roles, no required step sequences and no emphasis words." SPEC "Plugin": "State goals
// and reasons. Leave out personas, required step sequences and emphasis words." DESIGN
// section 9, "The skill": "One file, at most 60 lines, frontmatter `name` and
// `description` only … shows `bycatch` commands on their own: no pipes, redirects, `&&` chains
// or variable prefixes … every command and flag it names exists in the binary".
//
// The file under test is the one init installs, read from the repository.
func TestInitSkill(t *testing.T) {
	b := initNewBed(t, "webshop")
	b.init()
	skill := b.read(initSkillClaude())
	if b.read(initSkillCodex()) != skill {
		t.Errorf("the Codex copy of the skill differs from the Claude Code copy")
	}

	lines := strings.Split(strings.TrimRight(skill, "\n"), "\n")
	if len(lines) > 60 {
		t.Errorf("the skill is %d lines; it is to stay at 60 or under", len(lines))
	}
	t.Logf("the skill: %d lines, %d characters", len(lines), utf8.RuneCountInString(skill))

	// Front matter: name and description, nothing else.
	if lines[0] != "---" {
		t.Fatalf("the skill starts with front matter, got %q", lines[0])
	}
	end := slices.Index(lines[1:], "---") + 1
	if end < 1 {
		t.Fatal("the front matter of the skill is not closed")
	}
	var keys []string
	for _, line := range lines[1:end] {
		key, value, ok := strings.Cut(line, ":")
		if !ok || strings.TrimSpace(value) == "" {
			t.Errorf("front matter line %q is not `key: value`", line)
		}
		keys = append(keys, key)
		if key == "name" && strings.TrimSpace(value) != brand.SkillName() {
			t.Errorf("the skill is named %q, want %q", strings.TrimSpace(value), brand.SkillName())
		}
	}
	if !slices.Equal(keys, []string{"name", "description"}) {
		t.Errorf("the front matter holds %q; DESIGN: \"`name` and `description` only\"", keys)
	}

	// No roles, no numbered sequences, no words in capitals; the description counts
	// too, and so does the block in AGENTS.md, which SPEC calls "the same guidance".
	for i, line := range lines {
		for _, wrong := range initLint(line) {
			t.Errorf("the skill, line %d, %s: %s", i+1, wrong, line)
		}
	}
	for i, line := range strings.Split(b.read(initAgents), "\n") {
		for _, wrong := range initLint(line) {
			t.Errorf("%s, line %d, %s: %s", initAgents, i+1, wrong, line)
		}
	}
	// The three rules catch what they are for, and let ordinary prose pass.
	for line, want := range map[string]int{
		"You are a senior engineer who keeps the backlog tidy.":              1,
		"Act as a careful reviewer of every task.":                           1,
		"1. Run `bycatch prime`":                                             1,
		"Step 2: claim a task":                                               1,
		"You MUST claim a task before you start. NEVER skip this.":           2,
		"IMPORTANT: always write a handoff note.":                            1,
		"When a session ends, its context goes with it.":                     0,
		"`bycatch claim --next` takes the top ready task; a CI run or an ID": 0,
		"When you are done, close the task with its evidence.":               0,
	} {
		if got := initLint(line); len(got) != want {
			t.Errorf("the lint finds %d things wrong with %q, want %d: %q", len(got), line, want, got)
		}
	}

	// The commands it shows exist, with their flags, and stand on their own.
	helper := bintest.NewWorld(t, bintest.Local).Actor("ana", "person", "ana-terminal")
	commands := convCommands(t, helper)
	named := map[string]bool{}
	var lone []string // flags shown by themselves
	for _, span := range initCodeSpan.FindAllString(skill, -1) {
		span = strings.Trim(span, "`")
		words := strings.Fields(span)
		switch {
		case len(words) == 0:
		case strings.HasPrefix(span, "--"):
			lone = append(lone, words[0])
		case words[0] == brand.Name && len(words) > 1:
			if strings.ContainsAny(span, "|<>&;$=") {
				t.Errorf("the skill shows `%s`; a command stands on its own, with no pipe, redirect, chain or variable", span)
			}
			if words[1] == "--help" {
				continue
			}
			if !slices.Contains(commands, words[1]) {
				t.Errorf("the skill shows `%s`, and there is no command %q", span, words[1])
				continue
			}
			named[words[1]] = true
			for _, w := range words[2:] {
				if strings.HasPrefix(w, "--") && !convHelpNames(convHelp(t, helper, words[1]), w) {
					t.Errorf("the skill shows `%s`, and `%s` does not know %s", span, brand.Cmd(words[1], "--help"), w)
				}
			}
		}
	}
	for _, flag := range lone {
		if !slices.ContainsFunc(commands, func(c string) bool { return named[c] && convHelpNames(convHelp(t, helper, c), flag) }) {
			t.Errorf("the skill names the flag %s, which none of the commands it shows knows", flag)
		}
	}
	// SPEC "Plugin": it covers "what a clean backlog means (`bycatch groom` reports nothing)",
	// and the session's start is `bycatch prime`.
	for _, name := range []string{"prime", "groom"} {
		if !named[name] {
			t.Errorf("the skill does not show `%s`", brand.Cmd(name))
		}
	}
}

// ---------------------------------------------------------------------------------------
// After init: a session
// ---------------------------------------------------------------------------------------

// TestInitThenASessionStartsAndEnds: after init, a first command in the repository works,
// and the hook commands init wrote run and exit 0 when given the JSON a harness sends.
//
// SPEC "Plugin": "A session-start hook that injects `bycatch prime` output" and "A session-end
// hook that releases that session's claims with an "ended without handoff" note."
// DESIGN section 9: the hook reads `session_id`, `cwd` and `source` or `reason` from
// stdin; session-start prints "plain text that never starts with `{` or `[`; under 2,000
// characters by default; exit 0 always"; session-end "prints nothing, exits 0 always".
// The commands are taken out of the files init wrote and run through a shell, the way a
// harness runs them: in a directory that is not the repository, with no identity in the
// environment, the binary found on PATH.
func TestInitThenASessionStartsAndEnds(t *testing.T) {
	shell, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sh is not on PATH: a harness runs hook commands through a shell")
	}
	b := initNewBed(t, "webshop")
	res := b.init()

	for _, h := range []struct {
		harness string            // the name init gives the hook
		file    string            // where init wrote its hooks
		session map[string]string // what the harness sets in the commands of a session
		id      string
	}{
		{"claude-code", initSettings, map[string]string{"CLAUDE_CODE_CHILD_SESSION": "1", "CLAUDE_CODE_SESSION_ID": "4f1c9a52-0d7e-4c1b-9a56-3f2e8b1c7d90"}, "4f1c9a52-0d7e-4c1b-9a56-3f2e8b1c7d90"},
		{"codex", initCodexHooks, map[string]string{"CODEX_SESSION_ID": "0b7e33d1-8a2f-7e6c-b1d4-7c9e2a5f6b13"}, "0b7e33d1-8a2f-7e6c-b1d4-7c9e2a5f6b13"},
	} {
		// The two hooks, as init wrote them into this harness's file.
		f := b.settings(h.file)
		start, end := f.ours("SessionStart"), f.ours("SessionEnd")
		if len(start) != 1 || len(end) != 1 {
			t.Fatalf("%s: want one hook of ours for the start and one for the end of a session, got %+v and %+v", h.file, start, end)
		}
		t.Run(h.harness, func(t *testing.T) {
			// A first command works, and knows who is calling.
			var state api.PrimeResult
			r := b.as(h.session, "prime", "--json")
			if err := convStrict(r.stdout, &state); r.code != api.ExitOK || err != nil {
				t.Fatalf("the first command after init fails (%v):\n%s", err, r)
			}
			if state.Project != res.Project || state.Actor != (api.Meta{Actor: h.harness, Kind: api.KindAgent, Session: h.id}) {
				t.Errorf("prime answers for project %q and %+v; want %q and the %s session %s", state.Project, state.Actor, res.Project, h.harness, h.id)
			}

			// The session files a task and takes it.
			var filed api.AddResult
			r = b.as(h.session, "add", "Speed up the checkout page for "+h.harness, "--done-when", "p95 under 300 ms on the checkout benchmark", "--new", "--json")
			if err := convStrict(r.stdout, &filed); r.code != api.ExitOK || err != nil || filed.Created == nil {
				t.Fatalf("add fails (%v):\n%s", err, r)
			}
			task := filed.Created.ID
			if r := b.as(h.session, "claim", task); r.code != api.ExitOK {
				t.Fatalf("%s", r)
			}

			hook := func(command, stdin string) initRun {
				// No identity and no project in the environment, and not the
				// repository as the working directory: the hook has only its stdin.
				return b.exec(b.root, b.env, stdin, shell, "-c", command)
			}

			// The start of a session.
			in := fmt.Sprintf(`{"session_id":%q,"transcript_path":"/sessions/%s.jsonl","cwd":%q,"hook_event_name":"SessionStart","source":"startup"}`, h.id, h.id, b.repo)
			r = hook(start[0].Command, in)
			if r.code != 0 || r.stderr != "" {
				t.Errorf("the SessionStart hook has to exit 0 and keep stderr clean:\n%s", r)
			}
			text := strings.TrimSpace(r.stdout)
			if text == "" || text[0] == '{' || text[0] == '[' {
				t.Errorf("the SessionStart hook prints plain text that never starts with { or [:\n%s", r.stdout)
			}
			if n := utf8.RuneCountInString(r.stdout); n >= 2000 {
				t.Errorf("the SessionStart hook prints %d characters; it stays under 2,000", n)
			}
			// The header names the project, the caller and the session (text may show a
			// session id by its first characters); the task it holds is listed.
			for _, part := range []string{res.Project, h.harness, "session " + h.id[:4], task} {
				if !strings.Contains(r.stdout, part) {
					t.Errorf("the SessionStart hook prints the state of this session; %q is not in it:\n%s", part, r.stdout)
				}
			}

			// The end of the session: nothing printed, and the claim is given back with
			// the note that says how.
			out := fmt.Sprintf(`{"session_id":%q,"transcript_path":"/sessions/%s.jsonl","cwd":%q,"hook_event_name":"SessionEnd","reason":"other"}`, h.id, h.id, b.repo)
			r = hook(end[0].Command, out)
			if r.code != 0 || r.stdout != "" || r.stderr != "" {
				t.Errorf("the SessionEnd hook prints nothing and exits 0:\n%s", r)
			}
			var brief api.ShowResult
			r = b.run("show", task, "--json")
			if err := convStrict(r.stdout, &brief); r.code != api.ExitOK || err != nil || brief.Brief == nil {
				t.Fatalf("show after the session ended fails (%v):\n%s", err, r)
			}
			if got := brief.Brief.Task; got.Status != api.StatusOpen || got.Claim != nil {
				t.Errorf("after the SessionEnd hook %s is open and unclaimed; got status %s, claim %+v", task, got.Status, got.Claim)
			}
			if !slices.ContainsFunc(brief.Brief.Notes, func(n api.Note) bool {
				return n.Kind == api.NoteHandoff && n.Auto && strings.Contains(n.Body, "ended without handoff")
			}) {
				t.Errorf("after the SessionEnd hook %s carries the tool's note \"ended without handoff\"; its notes: %+v", task, brief.Brief.Notes)
			}

			// "The guard keeps sessions quiet for teammates and cloud sandboxes that do
			// not have the binary."
			nothing := map[string]string{"PATH": filepath.Join(b.root, "tmp"), "HOME": b.home}
			for _, c := range []initHook{start[0], end[0]} {
				if r := b.exec(b.root, nothing, in, shell, "-c", c.Command); r.code != 0 || r.stdout != "" || r.stderr != "" {
					t.Errorf("without the binary on PATH the hook is silent and exits 0:\n%s", r)
				}
			}
		})
	}
}

// TestInitGivesANewRepositoryTheInbox: DESIGN section 11, "The switch". A plain `init` in
// a new repository is all it takes to note a leftover and to sort it, and a plain `init`
// in a repository that uses the tracker leaves it there.
func TestInitGivesANewRepositoryTheInbox(t *testing.T) {
	b := initNewBed(t, "webshop")
	before := b.tree()
	b.ok("init")
	want := initSorted([]string{brand.ProjectFile(), brand.RulesFile()}, initClaudeSet(), initCodexSet())
	if got := initNewFiles(before, b.tree()); !slices.Equal(got, want) {
		t.Errorf("init created\n  %q\nwant\n  %q", got, want)
	}
	if stop := b.settings(initSettings).ours("Stop"); len(stop) != 1 {
		t.Errorf("%s has %d stop hooks of ours, want 1", initSettings, len(stop))
	}
	if out := b.ok("add", "Cache the price list", "--why", "It is read on every page.", "--kind", "idea").stdout; !strings.Contains(out, "B-1 noted as an idea, unsorted") {
		t.Errorf("add prints %q", out)
	}
	// Nobody has said where ideas go: the item stays, and the way on is said.
	if out := b.ok("sort", "B-1", "--send", "--owner", "ana").stdout; !strings.Contains(out, "B-1 stays in the buffer") || !strings.Contains(out, brand.Cmd("init", "--tasks", "HOME")) {
		t.Errorf("sort before a home was chosen prints %q", out)
	}
	b.ok("init", "--tasks", "files")
	out := b.ok("sort", "B-1", "--send").stdout
	file := regexp.MustCompile(`B-1 sent to (docs/ideas/\d{4}-\d\d-\d\d-cache-the-price-list\.md)\n`).FindStringSubmatch(out)
	if file == nil {
		t.Fatalf("sort prints %q", out)
	}
	if ideas := b.read(file[1]); !strings.Contains(ideas, "Cache the price list") || !strings.Contains(ideas, "Owner: ana") {
		t.Errorf("docs/ideas/ holds:\n%s", ideas)
	}

	old := initNewBed(t, "archive")
	old.init()
	once := old.tree()
	old.ok("init")
	if changes := initChanges(once, old.tree()); len(changes) > 0 {
		t.Errorf("a plain init changed a repository that uses the tracker:\n  %s", strings.Join(changes, "\n  "))
	}
	if r := old.run("sort"); r.code != api.ExitNotFound {
		t.Errorf("sort in a repository that uses the tracker:\n%s", r)
	}
}

// TestInitHomeOfTheAgents: DESIGN section 11, "Choosing the homes" and "When an item is safe". A
// tool that the agent reaches itself is chosen with one command; what is put there is kept for a
// while and can be taken back, and what waits for a choice is neither sent nor lost.
func TestInitHomeOfTheAgents(t *testing.T) {
	b := initNewBed(t, "webshop")
	b.ok("init", "--tasks", "Linear, team Web")
	b.ok("add", "Fix the login", "--why", "It fails.", "--kind", "task")
	out := b.ok("sort", "B-1", "--send", "--owner", "ana", "--done-when", "50 runs pass").stdout
	for _, want := range []string{"B-1 goes to: Linear, team Web", "50 runs pass", brand.Cmd("sort", "B-1", "--placed", "ADDRESS")} {
		if !strings.Contains(out, want) {
			t.Errorf("the send does not say %q:\n%s", want, out)
		}
	}
	b.ok("sort", "B-1", "--placed", "https://linear.example.test/WEB-1")
	if out := b.ok("sort", "B-1").stdout; !strings.Contains(out, "placed in https://linear.example.test/WEB-1") || !strings.Contains(out, "text kept") {
		t.Errorf("the item, placed:\n%s", out)
	}
	if out := b.ok("sort", "B-1", "--undo").stdout; !strings.Contains(out, "B-1 is in the buffer again") {
		t.Errorf("--undo prints %q", out)
	}

	b.ok("add", "Keep v1", "--why", "Two customers.", "--kind", "decision")
	b.ok("sort", "B-2", "--send", "--owner", "ana")
	list := b.ok("sort").stdout
	if !strings.Contains(list, "B-2") || strings.Contains(list, "came back") || strings.Contains(list, "send failed") || !strings.Contains(list, "no home chosen yet for decisions and facts") {
		t.Errorf("the list:\n%s", list)
	}
}
