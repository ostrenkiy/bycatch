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
	"path"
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
		r.planOwned(claudeSkillPath(), SkillText(), "")
		r.planClaudeSettings()
	}
	if r.set[Codex] {
		r.planOwned(codexSkillPath(), SkillText(), "")
		r.planCodexHooks()
		if !opts.NoAllow {
			// This file widens what Codex runs without asking, so the report says so.
			r.planOwned(codexRulesPath(), rulesText(), fmt.Sprintf(
				"lets Codex run `%s` outside its sandbox without asking; `%s` sets up without it",
				brand.Name, brand.Cmd("init", "--no-allow")))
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

// file is one path as planning found it.
type file struct {
	path    string // the path, as init reports it
	real    string // where its bytes live: the path itself, or the end of the links that start at it
	link    string // what the link at the path says it points to; empty when the path is not a link
	present bool   // something stands at the path, be it a file or a link to nothing
	exists  bool   // there is content to read
	data    []byte
	mode    fs.FileMode
	blocked error // the link at the path cannot be followed, so the file was not read
}

// open reads a path. A file that is not there is not an error.
func (r *run) open(p string) file {
	f := file{path: p, real: p}
	if r.err != nil {
		return f
	}
	if err := r.load(&f); err != nil {
		r.fail(r.fileFailure(&fileError{op: "read", path: p, err: err}))
		return file{path: p, real: p}
	}
	return f
}

func (r *run) load(f *file) error {
	if err := r.follow(f); err != nil {
		// A link that leads nowhere init may write is a property of that one path, not a
		// failure of the run: what to do about it depends on whose file it is.
		if errors.Is(err, errEscapes) || errors.Is(err, errLinkLoop) || errors.Is(err, errLinkUnclear) {
			f.blocked = err
			return nil
		}
		return err
	}
	info, err := r.root.Stat(native(f.real))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return err
	case info.IsDir():
		return &fs.PathError{Op: "read", Path: f.path, Err: errIsDirectory}
	}
	f.data, err = r.root.ReadFile(native(f.real))
	f.mode, f.exists = info.Mode(), err == nil
	return err
}

// follow finds where the bytes of a path live when the path itself is a symbolic link.
// Repositories link one instruction file to another so that two harnesses read the same
// text; a rewrite by rename would replace such a link with a plain file and quietly split
// the two. So the link is followed here and the change is made to the file it names.
// (Links in the directories of a path need no such care: os.Root follows those itself.)
func (r *run) follow(f *file) error {
	for hops := 0; ; hops++ {
		info, err := r.root.Lstat(native(f.real))
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		f.present = true
		if info.Mode()&fs.ModeSymlink == 0 {
			return nil
		}
		if hops == 16 {
			return &fs.PathError{Op: "follow", Path: f.path, Err: errLinkLoop}
		}
		target, err := r.root.Readlink(native(f.real))
		if err != nil {
			return err
		}
		if hops == 0 {
			f.link = target
		}
		if f.real, err = r.linkTarget(f.real, filepath.ToSlash(target)); err != nil {
			return err
		}
	}
}

// linkTarget names the file that the link at from points to, as a clean path from the
// repository root. Cleaning "dir/../x" to "x" is right only when dir is not itself a link
// to somewhere else, so the directory the cleaned path names is compared with the one
// the path reaches as written; when they differ, or cannot be compared, the link is
// reported instead of guessed at.
func (r *run) linkTarget(from, target string) (string, error) {
	if path.IsAbs(target) {
		return "", &fs.PathError{Op: "follow", Path: from, Err: errEscapes}
	}
	raw := path.Dir(from) + "/" + target
	clean := path.Clean(raw)
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return "", &fs.PathError{Op: "follow", Path: from, Err: errEscapes}
	}
	asWritten, err := r.root.Stat(native(raw[:strings.LastIndexByte(raw, '/')]))
	if err != nil {
		return "", &fs.PathError{Op: "follow", Path: from, Err: errLinkUnclear}
	}
	cleaned, err := r.root.Stat(native(path.Dir(clean)))
	if err != nil || !os.SameFile(asWritten, cleaned) {
		return "", &fs.PathError{Op: "follow", Path: from, Err: errLinkUnclear}
	}
	return clean, nil
}

// there reports whether anything stands at a path, without reading it: enough for a file
// init only needs to know about, and for one it would delete whatever it holds.
func (r *run) there(p string) bool {
	_, err := r.root.Lstat(native(p))
	return err == nil
}

// write plans new content for a file and reports it as created or updated. The content
// goes to where the file's bytes live, so a link at the path stays a link.
func (r *run) write(f file, content []byte, note string) {
	action := ActionCreated
	if f.exists {
		action = ActionUpdated
	}
	if f.link != "" {
		note = joinNotes("the path is a symbolic link; the change was made to "+f.real, note)
	}
	r.report(f.path, action, note)
	r.changes = append(r.changes, change{path: f.real, existed: f.exists, old: f.data, mode: f.mode, content: content})
}

// delete plans the removal of what stands at a path and reports it. For a link that is
// the link: the file it points to belongs to whoever made the link.
func (r *run) delete(f file, note string) {
	if f.link != "" {
		note = joinNotes("the path was a symbolic link; the link was removed, not the file it names", note)
	}
	r.report(f.path, ActionRemoved, note)
	r.changes = append(r.changes, change{path: f.path, existed: true, old: f.data, mode: f.mode, link: f.link, remove: true})
}

// notFollowed says why a shared file behind a link was left alone. Such a file is someone
// else's arrangement, like a settings file with comments: init reports it and goes on.
func notFollowed(f file) string {
	return "the path is a symbolic link that was not followed (" + reason(f.blocked) + "), so nothing was changed there"
}

// planOwned plans a file that is ours as a whole. note is a remark about the file that
// holds whether or not this run writes it.
func (r *run) planOwned(p, content, note string) {
	f := r.open(p)
	switch {
	case r.err != nil:
	case f.blocked != nil:
		// Without this file the setup would be missing a part, so the run stops.
		r.fail(r.fileFailure(&fileError{op: "write", path: p, err: f.blocked}))
	case f.exists && string(f.data) == content:
		r.report(p, ActionUnchanged, note)
	default:
		r.write(f, []byte(content), note)
	}
}

// planClaudeSettings plans the hooks and the allow entries in .claude/settings.json.
func (r *run) planClaudeSettings() {
	f := r.open(claudeSettingsPath)
	if r.err != nil {
		return
	}
	note := ""
	if f.exists && enablesPlugin(f.data) {
		note = "this file also enables the " + brand.Name + " plugin, which brings the same two hooks: with both in place each hook runs twice, so keep one of the two"
	}
	r.planEntries(f, claudeEntries(!r.opts.NoAllow), note)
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

// planEntries plans the entries for a settings file that others write too. A file that
// cannot be edited safely is left alone, and the person is shown what to add. note is
// something else worth saying about the file, whatever happens to it.
func (r *run) planEntries(f file, e entries, note string) {
	snippet := strings.TrimSuffix(formatJSON(e.value()), "\n")
	if f.blocked != nil {
		r.report(f.path, ActionSkipped, joinNotes(notFollowed(f)+". To finish by hand, merge this into the file it names:\n"+snippet, note))
		return
	}
	src := f.data
	if !f.exists {
		src = emptyJSON
	}
	out, added, err := addEntries(src, e)
	switch {
	case err != nil:
		r.report(f.path, ActionSkipped, joinNotes(fmt.Sprintf("%s, so it was left as it is. To finish by hand, merge this into it:\n%s",
			describe(err), snippet), note))
	case f.exists && !added:
		r.report(f.path, ActionUnchanged, note)
	default:
		r.write(f, out, note)
	}
}

// planCodexHooks plans the Codex hooks. They go into hooks.json unless the project
// already keeps hooks in its config file: Codex loads both and warns about it, so the
// second form is not created next to the first.
func (r *run) planCodexHooks() {
	e := codexEntries()
	config := r.open(codexConfigPath)
	f := r.open(codexHooksPath)
	if r.err != nil {
		return
	}
	var cfg codexConfig
	if config.exists {
		cfg = readCodexConfig(config.data)
	}
	switch {
	case config.blocked != nil:
		r.planEntries(f, e, codexConfigPath+" is a symbolic link that was not followed, so it could not be checked for hooks of its own")
	case cfg.inline && f.exists && holdsAll(f.data, e):
		// Both forms are there already and ours is in place; nothing to add to either.
		r.report(codexHooksPath, ActionUnchanged, "")
	case cfg.inline && cfg.hasOurs:
		r.report(codexHooksPath, ActionUnchanged, "the hooks are defined in "+codexConfigPath)
	case cfg.inline:
		r.report(codexHooksPath, ActionSkipped, fmt.Sprintf(
			"%s already defines hooks, and Codex warns when a project has them in both places. Add this to %s instead:\n%s",
			codexConfigPath, codexConfigPath, strings.TrimSuffix(inlineHooksSnippet(), "\n")))
	case cfg.err != nil:
		r.planEntries(f, e, codexConfigPath+" is not valid TOML, so it could not be checked for hooks of its own; Codex does not start in a trusted project until it is fixed")
	default:
		r.planEntries(f, e, "")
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
	f := r.open(agentsPath)
	if r.err != nil {
		return
	}
	override := r.there(agentsOverridePath)
	if f.blocked != nil {
		r.report(agentsPath, ActionSkipped, notFollowed(f)+". To finish by hand, add this to the file it names:\n"+AgentsBlock())
		return
	}
	out, err := addBlock(string(f.data), AgentsBlock())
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
	if f.exists && out == string(f.data) {
		r.report(agentsPath, ActionUnchanged, note)
		return
	}
	r.write(f, []byte(out), note)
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
	f := r.open(p)
	switch {
	case r.err != nil:
	case f.present:
		r.delete(f, "")
	default:
		r.report(p, ActionUnchanged, "")
	}
}

// planRemoveSettings plans taking our entries out of a settings file. A file that held
// nothing else is deleted; when the path is a link, the file it names is left as an
// empty object instead, since that file was someone's before init wrote to it.
func (r *run) planRemoveSettings(p string) {
	f := r.open(p)
	if r.err != nil {
		return
	}
	if f.blocked != nil {
		// init never wrote through this link, so nothing of ours is behind it.
		r.report(p, ActionSkipped, notFollowed(f))
		return
	}
	if !f.exists {
		r.report(p, ActionUnchanged, "")
		return
	}
	e := everything()
	out, removed, emptied, err := removeEntries(f.data, e)
	switch {
	case err != nil && namesEntries(f.data, e):
		r.report(p, ActionSkipped, describe(err)+", so it was left as it is. It still names the hooks or the allow entries: take them out by hand")
	case err != nil || !removed:
		r.report(p, ActionUnchanged, "")
	case emptied && f.link == "":
		r.delete(f, "")
	default:
		r.write(f, out, "")
	}
}

// planRemoveInlineHooks tells the person about hooks of ours that live in the Codex
// config file. That file is not edited: there is no way to change TOML in place without
// reflowing it, and a config file Codex cannot parse stops it from starting.
func (r *run) planRemoveInlineHooks() {
	f := r.open(codexConfigPath)
	if r.err != nil || !f.exists {
		return
	}
	if cfg := readCodexConfig(f.data); cfg.anyOurs {
		r.report(codexConfigPath, ActionSkipped, "it defines the hooks itself, and this file is not edited. Take the hook tables that run `"+brand.Cmd("hook")+"` out by hand")
	}
}

// planRemoveAgents plans taking the block out of AGENTS.md. A file that held nothing
// else is deleted, unless the path is a link to a file of someone's.
func (r *run) planRemoveAgents() {
	f := r.open(agentsPath)
	if r.err != nil {
		return
	}
	if f.blocked != nil {
		r.report(agentsPath, ActionSkipped, notFollowed(f))
		return
	}
	if !f.exists {
		r.report(agentsPath, ActionUnchanged, "")
		return
	}
	out, err := removeBlocks(string(f.data))
	switch {
	case err != nil:
		r.report(agentsPath, ActionSkipped, fmt.Sprintf("%s (%s and %s), so it was left as it is. Take the block out by hand",
			err, brand.MarkerBegin(), brand.MarkerEnd()))
	case out == string(f.data):
		r.report(agentsPath, ActionUnchanged, "")
	case strings.TrimSpace(out) == "" && f.link == "":
		r.delete(f, "")
	default:
		r.write(f, []byte(out), "")
	}
}

// planRemoveProjectFile fills in the project file's action, which Remove put first in the
// list. The file goes only when no harness is left set up: taking the Claude Code files
// out of a repository whose Codex sessions still use the backlog must not disconnect
// them, while removing the one harness that was set up should leave nothing behind.
func (r *run) planRemoveProjectFile() (project string, gone bool) {
	f := r.open(brand.ProjectFile())
	if r.err != nil {
		return "", false
	}
	action := &r.actions[0]
	if !f.present {
		action.Action = ActionUnchanged
		return "", false
	}
	if pf, err := parseProjectFile(f.data); err == nil {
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
	r.changes = append(r.changes, change{path: f.path, existed: true, old: f.data, mode: f.mode, link: f.link, remove: true})
	return project, true
}

// installed reports whether anything of a harness's setup is in the repository.
func (r *run) installed(h Harness) bool {
	holds := func(p string) bool {
		f := r.open(p)
		return f.exists && holdsEntries(f.data, everything())
	}
	if h == Claude {
		return r.there(claudeSkillPath()) || holds(claudeSettingsPath)
	}
	if r.there(codexSkillPath()) || r.there(codexRulesPath()) || holds(codexHooksPath) {
		return true
	}
	f := r.open(agentsPath)
	if !f.exists {
		return false
	}
	blocks, err := findBlocks(string(f.data))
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
	case errors.Is(fe.err, errEscapes) || strings.Contains(why, "path escapes"):
		return api.Errorf(api.CodeConflict,
			"cannot %s %s: the path leads out of the repository, and `%s` only writes inside it; %s",
			fe.op, fe.path, r.command(), state).
			Hint("replace the symbolic link on that path with a real file or directory, then run `%s` again", r.command())
	case errors.Is(fe.err, errLinkLoop) || errors.Is(fe.err, errLinkUnclear):
		return api.Errorf(api.CodeConflict, "cannot %s %s: %s; %s", fe.op, fe.path, why, state).
			Hint("replace the symbolic link at %s with the file itself, then run `%s` again", fe.path, r.command())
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
