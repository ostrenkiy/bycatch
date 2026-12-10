// Package setup is what `init` and `init --remove` do to a repository: the project file,
// the skill, the hook entries, the block in AGENTS.md and the Codex rule, and taking
// exactly those out again.
//
// Three rules shape the code. Running it twice changes nothing the second time. Files
// that other people and tools also write keep every byte that is not ours. And nothing
// is written outside the repository; the one thing touched elsewhere is the data
// directory, which is created so that sandboxes can be told about a path that exists.
package setup

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/ostrenkiy/tq/internal/api"
	"github.com/ostrenkiy/tq/internal/brand"
)

// Harness is an agent harness init can set a repository up for.
type Harness string

const (
	Claude Harness = "claude" // Claude Code
	Codex  Harness = "codex"
)

// allHarnesses is every harness, in the order their files are reported.
var allHarnesses = []Harness{Claude, Codex}

// hookName is how the harness is named to `hook --harness`, which records it as the
// actor of what the hook does.
func (h Harness) hookName() string {
	if h == Claude {
		return "claude-code"
	}
	return string(h)
}

// title is the harness's name in a sentence.
func (h Harness) title() string {
	if h == Claude {
		return "Claude Code"
	}
	return "Codex"
}

// ParseHarness reads the value of --only.
func ParseHarness(s string) (Harness, error) {
	for _, h := range allHarnesses {
		if s == string(h) {
			return h, nil
		}
	}
	return "", api.Errorf(api.CodeUsage, "%q is not a harness %s sets up", s, brand.Cmd("init")).
		Hint("--only takes %s or %s; leave it out for both", Claude, Codex)
}

// Options say what to set up and where.
type Options struct {
	// Root is the repository root: the directory that gets the project file and the
	// harness directories.
	Root string

	// Project names the backlog in a new project file. Empty derives a name from the
	// directory. An existing project file is never rewritten, so asking for a different
	// name than it holds is an error.
	Project string

	// Server, when set, is written to a new project file as the server to use instead
	// of the local store.
	Server string

	// Harnesses limits the run to some harnesses. Empty means all of them.
	Harnesses []Harness

	// NoAllow leaves out the entries that let the command run without a prompt and
	// reach its store: the Claude Code allow rule and sandbox paths, and the Codex rule.
	// Remove ignores it and takes those entries out wherever it finds them.
	NoAllow bool

	// DataDir is the directory the local store lives in. Install creates it; Remove
	// leaves it and everything in it alone. Empty skips the step.
	DataDir string

	// Rand supplies the random part of a derived project name. Nil means crypto/rand.
	Rand io.Reader
}

// What an InitAction says happened to its path. Skipped means the path was left alone
// although there was something to do there: its Note says why and what a person can do
// about it, and runs over several lines when it ends with text to add by hand. Notes on
// other actions are remarks about the file that hold whether or not it was changed.
const (
	ActionCreated   = "created"
	ActionUpdated   = "updated"
	ActionUnchanged = "unchanged"
	ActionRemoved   = "removed"
	ActionSkipped   = "skipped"
)

// Paths, relative to the repository root. The ones that carry the product name are
// functions so that they follow internal/brand.
const (
	claudeSettingsPath = ".claude/settings.json"
	codexHooksPath     = ".codex/hooks.json"
	codexConfigPath    = ".codex/config.toml"
	agentsPath         = "AGENTS.md"
	agentsOverridePath = "AGENTS.override.md"
)

func claudeSkillPath() string { return ".claude/skills/" + brand.SkillName() + "/SKILL.md" }
func codexSkillPath() string  { return ".agents/skills/" + brand.SkillName() + "/SKILL.md" }
func codexRulesPath() string  { return ".codex/rules/" + brand.Name + ".rules" }

// Install sets the repository up. It is safe to run again: a second run reports every
// path as unchanged, or as skipped for the same reason as before, and writes nothing.
// Every failure is an *api.Error and leaves the repository as it was.
func Install(opts Options) (api.InitResult, error) {
	r, err := start(opts, false)
	if err != nil {
		return api.InitResult{}, err
	}
	defer r.root.Close()

	project := r.planProjectFile()
	if r.set[Claude] {
		r.planOwned(claudeSkillPath(), SkillText())
		r.planClaudeSettings()
	}
	if r.set[Codex] {
		r.planOwned(codexSkillPath(), SkillText())
		r.planCodexHooks()
		if !opts.NoAllow {
			r.planOwned(codexRulesPath(), rulesText())
		}
		r.planAgents()
	}
	r.planDataDir()
	if err := r.apply(); err != nil {
		return api.InitResult{}, err
	}
	return api.InitResult{Project: project, Root: r.dir, Actions: r.actions, Next: r.nextAfterInstall()}, nil
}

// Remove takes out what Install puts in: the files that are wholly ours, our entries in
// the shared files, the block in AGENTS.md, and the directories that are empty
// afterwards. The project file goes when no harness is left set up. The store is never
// touched. Like Install it changes everything or nothing.
func Remove(opts Options) (api.InitResult, error) {
	r, err := start(opts, true)
	if err != nil {
		return api.InitResult{}, err
	}
	defer r.root.Close()

	// The project file is decided last, since it depends on what stays, but reported
	// first, as Install reports it.
	r.actions = append(r.actions, api.InitAction{Path: brand.ProjectFile()})
	if r.set[Claude] {
		r.planRemoveOwned(claudeSkillPath())
		r.planRemoveSettings(claudeSettingsPath)
	}
	if r.set[Codex] {
		r.planRemoveOwned(codexSkillPath())
		r.planRemoveSettings(codexHooksPath)
		r.planRemoveInlineHooks()
		r.planRemoveOwned(codexRulesPath())
		r.planRemoveAgents()
	}
	project, gone := r.planRemoveProjectFile()
	if err := r.apply(); err != nil {
		return api.InitResult{}, err
	}
	return api.InitResult{Project: project, Root: r.dir, Actions: r.actions, Next: r.nextAfterRemove(project, gone)}, nil
}

// run is one Install or Remove: first a plan of actions and file changes, made by
// reading only, then the changes carried out together.
type run struct {
	opts     Options
	dir      string // absolute path of the repository root
	root     *os.Root
	set      map[Harness]bool
	removing bool
	actions  []api.InitAction
	changes  []change
	err      error // the first failure while planning; later steps do nothing
}

func start(opts Options, removing bool) (*run, error) {
	r := &run{opts: opts, removing: removing, set: map[Harness]bool{}}
	for _, h := range opts.Harnesses {
		if _, err := ParseHarness(string(h)); err != nil {
			return nil, err
		}
		r.set[h] = true
	}
	if len(r.set) == 0 {
		for _, h := range allHarnesses {
			r.set[h] = true
		}
	}
	if !removing {
		if err := checkProjectOptions(opts); err != nil {
			return nil, err
		}
	}
	if opts.Root == "" {
		return nil, api.Errorf(api.CodeUsage, "no repository directory was given").
			Hint("run `%s` in the root of the repository", r.command())
	}
	dir, err := filepath.Abs(opts.Root)
	if err != nil {
		return nil, api.Errorf(api.CodeUsage, "cannot resolve %s: %v", opts.Root, err).
			Hint("run `%s` in the root of the repository", r.command())
	}
	root, err := os.OpenRoot(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, api.Errorf(api.CodeNotFound, "there is no directory %s", dir).
			Hint("run `%s` in the root of the repository", r.command())
	case err != nil:
		return nil, api.Errorf(api.CodeUsage, "cannot open %s as a directory: %s", dir, reason(err)).
			Hint("run `%s` in the root of the repository", r.command())
	}
	r.dir, r.root = dir, root
	return r, nil
}

// command is the command line that started this run, for hints.
func (r *run) command() string {
	if r.removing {
		return brand.Cmd("init", "--remove")
	}
	return brand.Cmd("init")
}

func (r *run) fail(err error) {
	if r.err == nil {
		r.err = err
	}
}

func (r *run) report(path, action, note string) {
	r.actions = append(r.actions, api.InitAction{Path: path, Action: action, Note: note})
}

// read returns a file's content and mode. A file that is not there is not an error.
func (r *run) read(p string) (data []byte, mode fs.FileMode, exists bool) {
	if r.err != nil {
		return nil, 0, false
	}
	info, err := r.root.Stat(native(p))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, 0, false
	}
	if err == nil && info.IsDir() {
		err = &fs.PathError{Op: "read", Path: p, Err: errIsDirectory}
	}
	if err == nil {
		data, err = r.root.ReadFile(native(p))
	}
	if err != nil {
		r.fail(r.fileFailure(&fileError{op: "read", path: p, err: err}))
		return nil, 0, false
	}
	return data, info.Mode(), true
}

func (r *run) exists(p string) bool {
	_, _, ok := r.read(p)
	return ok
}

// write plans new content for a file and reports it as created or updated.
func (r *run) write(p string, old []byte, mode fs.FileMode, existed bool, content []byte, note string) {
	action := ActionCreated
	if existed {
		action = ActionUpdated
	}
	r.report(p, action, note)
	r.changes = append(r.changes, change{path: p, existed: existed, old: old, mode: mode, content: content})
}

// delete plans the removal of a file and reports it.
func (r *run) delete(p string, old []byte, mode fs.FileMode, note string) {
	r.report(p, ActionRemoved, note)
	r.changes = append(r.changes, change{path: p, existed: true, old: old, mode: mode, remove: true})
}

// planOwned plans a file that is ours as a whole.
func (r *run) planOwned(p, content string) {
	data, mode, exists := r.read(p)
	switch {
	case r.err != nil:
	case exists && string(data) == content:
		r.report(p, ActionUnchanged, "")
	default:
		r.write(p, data, mode, exists, []byte(content), "")
	}
}

// planClaudeSettings plans the hooks and the allow entries in .claude/settings.json.
func (r *run) planClaudeSettings() {
	data, mode, exists := r.read(claudeSettingsPath)
	if r.err != nil {
		return
	}
	note := ""
	if exists && enablesPlugin(data) {
		note = "this file also enables the " + brand.Name + " plugin, which brings the same two hooks: with both in place each hook runs twice, so keep one of the two"
	}
	r.planEntries(claudeSettingsPath, data, mode, exists, claudeEntries(!r.opts.NoAllow), note)
}

// enablesPlugin reports whether a Claude Code settings file switches our plugin on for
// everyone who opens the repository. Plugin hooks and settings hooks are not merged by
// Claude Code, so a repository with both runs each hook twice.
func enablesPlugin(settings []byte) bool {
	d, err := openJSON(settings)
	if err != nil {
		return false
	}
	plugins := d.at("enabledPlugins")
	if plugins == nil || plugins.kind != jsonObject {
		return false
	}
	for i, key := range plugins.keys {
		on := string(d.src[plugins.kids[i].start:plugins.kids[i].end]) == "true"
		if on && strings.HasPrefix(key.name, brand.Name+"@") {
			return true
		}
	}
	return false
}

// planEntries plans the entries for a settings file that has been read. A file that
// cannot be edited safely is left alone, and the person is shown what to add. note is
// something else worth saying about the file, whatever happens to it.
func (r *run) planEntries(p string, data []byte, mode fs.FileMode, exists bool, e entries, note string) {
	src := data
	if !exists {
		src = emptyJSON
	}
	out, added, err := addEntries(src, e)
	switch {
	case err != nil:
		r.report(p, ActionSkipped, joinNotes(fmt.Sprintf("%s, so it was left as it is. To finish by hand, merge this into it:\n%s",
			describe(err), strings.TrimSuffix(formatJSON(e.value()), "\n")), note))
	case exists && !added:
		r.report(p, ActionUnchanged, note)
	default:
		r.write(p, data, mode, exists, out, note)
	}
}

// planCodexHooks plans the Codex hooks. They go into hooks.json unless the project
// already keeps hooks in its config file: Codex loads both and warns about it, so the
// second form is not created next to the first.
func (r *run) planCodexHooks() {
	e := codexEntries()
	cfgData, _, cfgExists := r.read(codexConfigPath)
	data, mode, exists := r.read(codexHooksPath)
	if r.err != nil {
		return
	}
	var cfg codexConfig
	if cfgExists {
		cfg = readCodexConfig(cfgData)
	}
	switch {
	case cfg.inline && exists && holdsAll(data, e):
		// Both forms are there already and ours is in place; nothing to add to either.
		r.report(codexHooksPath, ActionUnchanged, "")
	case cfg.inline && cfg.hasOurs:
		r.report(codexHooksPath, ActionUnchanged, "the hooks are defined in "+codexConfigPath)
	case cfg.inline:
		r.report(codexHooksPath, ActionSkipped, fmt.Sprintf(
			"%s already defines hooks, and Codex warns when a project has them in both places. Add this to %s instead:\n%s",
			codexConfigPath, codexConfigPath, strings.TrimSuffix(inlineHooksSnippet(), "\n")))
	case cfg.err != nil:
		r.planEntries(codexHooksPath, data, mode, exists, e,
			codexConfigPath+" is not valid TOML, so it could not be checked for hooks of its own; Codex does not start in a trusted project until it is fixed")
	default:
		r.planEntries(codexHooksPath, data, mode, exists, e, "")
	}
}

// holdsAll reports whether a settings file already has every entry.
func holdsAll(src []byte, e entries) bool {
	_, added, err := addEntries(src, e)
	return err == nil && !added
}

func joinNotes(a, b string) string {
	if a == "" || b == "" {
		return a + b
	}
	return a + "\n" + b
}

// codexDocBudget is where Codex stops reading a project's instruction files unless its
// project_doc_max_bytes setting says otherwise. It reads the repository root's file
// first, so text beyond this offset in AGENTS.md is the first to be cut.
const codexDocBudget = 32 * 1024

// planAgents plans the block in AGENTS.md.
func (r *run) planAgents() {
	data, mode, exists := r.read(agentsPath)
	override := r.exists(agentsOverridePath)
	if r.err != nil {
		return
	}
	out, err := addBlock(string(data), AgentsBlock())
	if err != nil {
		r.report(agentsPath, ActionSkipped, fmt.Sprintf("%s (%s and %s), so it was left as it is. Fix or delete those lines, then run `%s` again",
			err, brand.MarkerBegin(), brand.MarkerEnd(), r.command()))
		return
	}
	// Two ways the block can be in the file and still not reach a Codex session.
	note := ""
	if override {
		note = "Codex reads " + agentsOverridePath + " instead of " + agentsPath + " in this directory, and the block is not in that file"
	}
	if blocks, _ := findBlocks(out); len(blocks) > 0 && blocks[0].end > codexDocBudget {
		note = joinNotes(note, "the block sits beyond the first 32 KiB of "+agentsPath+", where Codex stops reading project instructions; move it, markers included, towards the top")
	}
	if exists && out == string(data) {
		r.report(agentsPath, ActionUnchanged, note)
		return
	}
	r.write(agentsPath, data, mode, exists, []byte(out), note)
}

// planDataDir reports the data directory. It is created in apply, after everything in
// the repository is known to be writable.
func (r *run) planDataDir() {
	dir := r.opts.DataDir
	if dir == "" || r.err != nil {
		return
	}
	info, err := os.Stat(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		r.report(dir, ActionCreated, "")
	case err != nil:
		r.fail(r.dataDirFailure(err))
	case !info.IsDir():
		r.fail(r.dataDirFailure(errors.New("it is not a directory")))
	default:
		r.report(dir, ActionUnchanged, "")
	}
}

// planRemoveOwned plans the removal of a file that is ours as a whole.
func (r *run) planRemoveOwned(p string) {
	data, mode, exists := r.read(p)
	switch {
	case r.err != nil:
	case exists:
		r.delete(p, data, mode, "")
	default:
		r.report(p, ActionUnchanged, "")
	}
}

// planRemoveSettings plans taking our entries out of a settings file. A file that held
// nothing else is deleted.
func (r *run) planRemoveSettings(p string) {
	data, mode, exists := r.read(p)
	if r.err != nil {
		return
	}
	if !exists {
		r.report(p, ActionUnchanged, "")
		return
	}
	e := everything()
	out, removed, emptied, err := removeEntries(data, e)
	switch {
	case err != nil && namesEntries(data, e):
		r.report(p, ActionSkipped, describe(err)+", so it was left as it is. It still names the hooks or the allow entries: take them out by hand")
	case err != nil || !removed:
		r.report(p, ActionUnchanged, "")
	case emptied:
		r.delete(p, data, mode, "")
	default:
		r.write(p, data, mode, true, out, "")
	}
}

// planRemoveInlineHooks tells the person about hooks of ours that live in the Codex
// config file. That file is not edited: there is no way to change TOML in place without
// reflowing it, and a config file Codex cannot parse stops it from starting.
func (r *run) planRemoveInlineHooks() {
	data, _, exists := r.read(codexConfigPath)
	if r.err != nil || !exists {
		return
	}
	if cfg := readCodexConfig(data); cfg.anyOurs {
		r.report(codexConfigPath, ActionSkipped, "it defines the hooks itself, and this file is not edited. Take the hook tables that run `"+brand.Cmd("hook")+"` out by hand")
	}
}

// planRemoveAgents plans taking the block out of AGENTS.md. A file that held nothing
// else is deleted.
func (r *run) planRemoveAgents() {
	data, mode, exists := r.read(agentsPath)
	if r.err != nil {
		return
	}
	if !exists {
		r.report(agentsPath, ActionUnchanged, "")
		return
	}
	out, err := removeBlocks(string(data))
	switch {
	case err != nil:
		r.report(agentsPath, ActionSkipped, fmt.Sprintf("%s (%s and %s), so it was left as it is. Take the block out by hand",
			err, brand.MarkerBegin(), brand.MarkerEnd()))
	case out == string(data):
		r.report(agentsPath, ActionUnchanged, "")
	case strings.TrimSpace(out) == "":
		r.delete(agentsPath, data, mode, "")
	default:
		r.write(agentsPath, data, mode, true, []byte(out), "")
	}
}

// planRemoveProjectFile fills in the project file's action, which Remove put first in the
// list. The file goes only when no harness is left set up: taking the Claude Code files
// out of a repository whose Codex sessions still use the backlog must not disconnect
// them, while removing the one harness that was set up should leave nothing behind.
func (r *run) planRemoveProjectFile() (project string, gone bool) {
	p := brand.ProjectFile()
	data, mode, exists := r.read(p)
	if r.err != nil {
		return "", false
	}
	action := &r.actions[0]
	if !exists {
		action.Action = ActionUnchanged
		return "", false
	}
	if pf, err := parseProjectFile(data); err == nil {
		project = pf.Project
	}
	for _, h := range allHarnesses {
		if !r.set[h] && r.installed(h) {
			action.Action = ActionUnchanged
			action.Note = "kept: the " + h.title() + " setup in this repository still uses it"
			return project, false
		}
	}
	if r.err != nil {
		return "", false
	}
	action.Action = ActionRemoved
	r.changes = append(r.changes, change{path: p, existed: true, old: data, mode: mode, remove: true})
	return project, true
}

// installed reports whether anything of a harness's setup is in the repository.
func (r *run) installed(h Harness) bool {
	holds := func(p string) bool {
		data, _, exists := r.read(p)
		return exists && holdsEntries(data, everything())
	}
	if h == Claude {
		return r.exists(claudeSkillPath()) || holds(claudeSettingsPath)
	}
	if r.exists(codexSkillPath()) || r.exists(codexRulesPath()) || holds(codexHooksPath) {
		return true
	}
	data, _, exists := r.read(agentsPath)
	if !exists {
		return false
	}
	blocks, err := findBlocks(string(data))
	return err != nil || len(blocks) > 0
}

// apply carries the plan out: prepare every file, create the data directory, then make
// the files visible. Whatever fails, the repository is left as it was.
func (r *run) apply() error {
	if r.err != nil {
		return r.err
	}
	t := &tx{root: r.root, changes: r.changes}
	if fe := t.stage(); fe != nil {
		return r.fileFailure(fe)
	}
	undo, err := r.makeDataDir()
	if err != nil {
		t.abort()
		return err
	}
	if fe := t.finish(); fe != nil {
		undo()
		return r.fileFailure(fe)
	}
	return nil
}

// makeDataDir creates the data directory, which is outside the repository: the Linux
// sandboxes of both harnesses ignore a writable path that does not exist when a command
// starts, so it has to be there before the first sandboxed command runs. The returned
// function removes what was created, for when the rest of the run fails.
func (r *run) makeDataDir() (undo func(), err error) {
	undo = func() {}
	dir := r.opts.DataDir
	if dir == "" || r.removing {
		return undo, nil
	}
	if _, err := os.Stat(dir); err == nil {
		return undo, nil
	}
	dir, err = filepath.Abs(dir)
	if err != nil {
		return undo, r.dataDirFailure(err)
	}
	top := dir // the highest directory that MkdirAll will create
	for parent := filepath.Dir(top); parent != top; parent = filepath.Dir(top) {
		if _, err := os.Stat(parent); err == nil {
			break
		}
		top = parent
	}
	// Only the user's own backlogs live here.
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return undo, r.dataDirFailure(err)
	}
	return func() {
		for d := dir; ; d = filepath.Dir(d) {
			if os.Remove(d) != nil || d == top {
				return
			}
		}
	}, nil
}

// guarded reports whether a path is one that the harness sandboxes write-protect.
func guarded(p string) bool {
	for _, dir := range []string{".claude", ".codex", ".agents"} {
		if p == dir || strings.HasPrefix(p, dir+"/") {
			return true
		}
	}
	return false
}

// fileFailure turns a failed file operation into the error a user sees. The class says
// who can do something about it: a conflict is the state of the repository or of its
// surroundings, which a person can change; anything else was not foreseen.
func (r *run) fileFailure(fe *fileError) *api.Error {
	state := "nothing was changed"
	if len(fe.left) > 0 {
		state = "these files were changed before the failure and could not be put back: " + strings.Join(fe.left, ", ")
	}
	why := reason(fe.err)
	switch {
	case denied(fe.err) && guarded(fe.path) && fe.op != "read":
		return api.Errorf(api.CodeConflict,
			"cannot %s %s: %s. A harness sandbox protects .claude/, .codex/ and .agents/ from the commands an agent runs; %s",
			fe.op, fe.path, why, state).
			Hint("ask a person to run `%s` in a normal terminal, outside the agent session", r.command())
	case strings.Contains(why, "path escapes"):
		return api.Errorf(api.CodeConflict,
			"cannot %s %s: the path leads out of the repository, and `%s` only writes inside it; %s",
			fe.op, fe.path, r.command(), state).
			Hint("replace the symbolic link on that path with a real directory, then run `%s` again", r.command())
	case denied(fe.err):
		able := "writable"
		if fe.op == "read" {
			able = "readable"
		}
		return api.Errorf(api.CodeConflict, "cannot %s %s: %s; %s", fe.op, fe.path, why, state).
			Hint("make %s %s, then run `%s` again", fe.path, able, r.command())
	case inTheWay(fe.err):
		return api.Errorf(api.CodeConflict, "cannot %s %s: %s; %s", fe.op, fe.path, why, state).
			Hint("a file belongs at %s: move what is on that path out of the way, then run `%s` again", fe.path, r.command())
	}
	return api.Errorf(api.CodeInternal, "cannot %s %s: %s; %s", fe.op, fe.path, why, state).
		Hint("run `%s` again; a run that fails leaves the repository as it was", r.command())
}

func (r *run) dataDirFailure(err error) *api.Error {
	e := api.Errorf(api.CodeConflict, "cannot create the data directory %s: %s; nothing was changed", r.opts.DataDir, reason(err))
	if denied(err) {
		return e.Hint("a harness sandbox keeps an agent's commands from writing outside the repository: ask a person to run `%s` in a normal terminal", r.command())
	}
	return e.Hint("make that path a writable directory, or set %s to another one, then run `%s` again", brand.Env("DATA_DIR"), r.command())
}

// changed reports whether the run wrote or deleted anything in the repository.
func (r *run) changed() bool { return len(r.changes) > 0 }

// nextAfterInstall is what a person still has to do. Whether a folder is trusted and a
// hook reviewed is recorded per user by each harness, where init neither reads nor
// writes, so the steps are stated every time.
func (r *run) nextAfterInstall() []string {
	var next []string
	if r.changed() {
		next = append(next, "Commit the files above, so that every clone and worktree of this repository uses the same backlog.")
	}
	if r.set[Claude] {
		what := "The hooks and the allow rule take effect only after that."
		if r.opts.NoAllow {
			what = "The hooks take effect only after that."
		}
		next = append(next, "Claude Code: start it in this directory and accept the prompt to trust the folder. "+what)
	}
	if r.set[Codex] {
		next = append(next, fmt.Sprintf(
			"Codex: trust the project, then review the two hooks with /hooks. Until then they do not run, and the block in %s asks a session to run `%s` itself.",
			agentsPath, brand.Cmd("prime")))
	}
	next = append(next, fmt.Sprintf(
		"Hooks run with the PATH of the harness, not of this terminal. If a new session shows no backlog state, check that `%s` is on that PATH and restart the harness.",
		brand.Name))
	return next
}

func (r *run) nextAfterRemove(project string, projectFileGone bool) []string {
	var next []string
	if r.changed() {
		next = append(next, "Commit the change, so that other clones and worktrees follow.")
	}
	if projectFileGone && project != "" {
		next = append(next, fmt.Sprintf(
			"The backlog itself was not deleted: the store of project %q is still in the data directory, and `%s` attaches a repository to it again.",
			project, brand.Cmd("init", "--project", project)))
	}
	return next
}

// randomSource is where a derived project name gets its suffix.
func (o Options) randomSource() io.Reader {
	if o.Rand != nil {
		return o.Rand
	}
	return rand.Reader
}
