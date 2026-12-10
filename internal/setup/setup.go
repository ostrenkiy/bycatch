// Package setup is what `init` and `init --remove` do to a repository: the project file,
// the skill, the hook entries, the allow entries, the block in AGENTS.md and the Codex
// rule, and taking exactly those out again.
//
// Four rules shape the code. Running it twice changes nothing the second time. Files
// that other people and tools also write keep every byte that is not ours. Nothing is
// written outside the repository; the one thing touched elsewhere is the project's store
// directory, which is created so that sandboxes can be told about a path that exists. And
// nothing is written through a symbolic link that init cannot vouch for, because the
// repository may be someone else's (links.go).
//
// What init lets a harness do unasked is as narrow as using the backlog needs: the
// everyday commands, and write access to this one project's store (merge.go).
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

	// ProjectOnly is the third value --only takes. It is not a harness: by itself it limits
	// a run to the project file and the store directory, for people who get the hooks and
	// the skill from the plugin and want no project hooks beside it. Next to a harness it
	// adds nothing, since every run covers the project file.
	ProjectOnly Harness = "project"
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

// ParseHarness reads the value of --only: a harness, or ProjectOnly.
func ParseHarness(s string) (Harness, error) {
	for _, h := range []Harness{Claude, Codex, ProjectOnly} {
		if s == string(h) {
			return h, nil
		}
	}
	return "", api.Errorf(api.CodeUsage, "%q is not something %s can be limited to", s, brand.Cmd("init")).
		Hint("--only takes %s or %s for one harness, or %s for the project file alone; leave it out for both harnesses", Claude, Codex, ProjectOnly)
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

	// Harnesses limits the run to some harnesses. Empty means all of them. ProjectOnly
	// as the only value means none: the project file and the store directory alone.
	Harnesses []Harness

	// NoAllow leaves out the entries that let the everyday commands run without a prompt
	// and reach the store: the Claude Code allow rules and sandbox paths, and the Codex
	// rule file. Remove ignores it and takes those entries out wherever it finds them.
	NoAllow bool

	// DataDir is the data directory: every project keeps its store in a directory of its
	// own under it, named after the project. Install creates that one directory; Remove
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

	// The project is empty when the project file could not be used; what is named after
	// the project is then left out, and the rest goes ahead.
	project := r.planProjectFile()
	if r.set[Claude] {
		r.planOwned(claudeSkillPath(), SkillText(), "")
		r.planClaudeSettings(project)
	}
	if r.set[Codex] {
		r.planOwned(codexSkillPath(), SkillText(), "")
		r.planCodexHooks()
		if !opts.NoAllow {
			// This file widens what Codex runs without asking, so the report says so.
			r.planOwned(codexRulesPath(), rulesText(), fmt.Sprintf(
				"lets Codex run the everyday `%s` commands, and only those, outside its sandbox without asking; `%s` sets up without it",
				brand.Name, brand.Cmd("init", "--no-allow")))
		}
		r.planAgents()
	}
	r.planStoreDir(project)
	if err := r.apply(); err != nil {
		return api.InitResult{}, err
	}
	return api.InitResult{Project: project, Root: r.dir, Actions: r.actions, Next: r.nextAfterInstall()}, nil
}

// Remove takes out what Install puts in: the files that are wholly ours, our entries in
// the shared files, the block in AGENTS.md, and the directories that are empty
// afterwards. The project file goes when no harness is left set up, or when the run is
// limited to it. The store is never touched. Like Install it changes everything or
// nothing.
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
	opts        Options
	dir         string // absolute path of the repository root
	root        *os.Root
	set         map[Harness]bool // the harnesses this run covers
	projectOnly bool             // it covers none: the project file alone was asked for
	removing    bool
	actions     []api.InitAction
	changes     []change
	held        map[string]string // files reached through a followed link, and the path that led there
	store       string            // the store directory to create, when it is not there yet
	err         error             // the first failure while planning; later steps do nothing
}

func start(opts Options, removing bool) (*run, error) {
	r := &run{opts: opts, removing: removing, set: map[Harness]bool{}, held: map[string]string{}}
	for _, h := range opts.Harnesses {
		if _, err := ParseHarness(string(h)); err != nil {
			return nil, err
		}
		if h != ProjectOnly {
			r.set[h] = true
		}
	}
	switch {
	case len(opts.Harnesses) == 0:
		for _, h := range allHarnesses {
			r.set[h] = true
		}
	case len(r.set) == 0:
		r.projectOnly = true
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
	path   string // the path, as init reports it
	real   string // where its bytes live: the path itself, or the file the link at it leads to
	linked bool   // the path is a symbolic link that init goes along with
	exists bool   // there is a regular file to read
	data   []byte
	mode   fs.FileMode
	bar    *barrier // a symbolic link keeps init from the path: nothing was read, nothing may be written
}

// open reads a path, as far as links allow (links.go). A file that is not there is not an
// error, and neither is a link init does not go through: that is a property of the one
// path, and what to say about it depends on whose file it is.
func (r *run) open(p string, t trust) file {
	f := file{path: p, real: p}
	if r.err != nil {
		return f
	}
	if err := r.load(&f, t); err != nil {
		r.fail(r.fileFailure(&fileError{op: "read", path: p, err: err}))
		return file{path: p, real: p}
	}
	return f
}

func (r *run) load(f *file, t trust) error {
	link, info, err := r.lstat(f.path)
	switch {
	case err != nil:
		return err
	case link != "" && (t == owned || link != f.path):
		f.bar = &barrier{link: link, leaf: link == f.path}
		return nil
	case link != "":
		// Repositories link one instruction file to another so that two harnesses read
		// the same text. The change is then made to the file the link leads to, and the
		// link stays a link: a rewrite by rename at the path itself would replace it with
		// a plain file and quietly split the two.
		real, target, why := r.follow(f.path)
		if why != "" {
			f.bar = &barrier{link: link, leaf: true, why: why}
			return nil
		}
		f.real, f.linked, info = real, true, target
		r.held[real] = f.path
	case info == nil:
		return nil
	case info.IsDir():
		return &fs.PathError{Op: "read", Path: f.path, Err: errIsDirectory}
	case !info.Mode().IsRegular():
		return &fs.PathError{Op: "read", Path: f.path, Err: errNotRegular}
	}
	data, err := r.root.ReadFile(native(f.real))
	if err != nil {
		return err
	}
	f.data, f.mode, f.exists = data, info.Mode(), true
	return nil
}

// there reports whether anything stands at a path, without reading it: enough for a file
// init only needs to know about.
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
	if f.linked {
		note = joinNotes("the path is a symbolic link; the change was made to "+f.real, note)
	}
	r.report(f.path, action, note)
	r.changes = append(r.changes, change{path: f.real, existed: f.exists, old: f.data, mode: f.mode, content: content})
}

// delete plans the removal of the file at a path and reports it. It is never asked to
// delete a link, or a file behind one: those belong to whoever made the link.
func (r *run) delete(f file, note string) {
	r.report(f.path, ActionRemoved, note)
	r.changes = append(r.changes, change{path: f.path, existed: true, old: f.data, mode: f.mode, remove: true})
}

// byHand ends the note of a shared file that a link keeps init from: the text is someone's
// to add, in whichever file they decide the path should lead to.
const byHand = ", so nothing was changed there. To finish by hand, merge this into the file the path should lead to:\n"

// planOwned plans a file that is ours as a whole. note is a remark about the file that
// holds whether or not this run writes it.
func (r *run) planOwned(p, content, note string) {
	f := r.open(p, owned)
	switch {
	case r.err != nil:
	case f.bar != nil:
		r.report(p, ActionSkipped, fmt.Sprintf("%s, so it was not written. To have it written, %s and run `%s` again",
			f.bar, f.bar.fix(), r.command()))
	case f.exists && string(f.data) == content:
		r.report(p, ActionUnchanged, note)
	default:
		r.write(f, []byte(content), note)
	}
}

// planClaudeSettings plans the hooks and the allow entries in .claude/settings.json. The
// sandbox paths name the project's store, so they are left out when the project is not
// known.
func (r *run) planClaudeSettings(project string) {
	f := r.open(claudeSettingsPath, shared)
	if r.err != nil {
		return
	}
	allow := !r.opts.NoAllow
	note := ""
	if f.exists && enablesPlugin(f.data) {
		note = "this file also enables the " + brand.Name + " plugin, which brings the same two hooks: with both in place each hook runs twice, so keep one of the two"
	}
	if allow && project == "" {
		note = joinNotes(note, "the sandbox paths were left out: they name the project, and "+brand.ProjectFile()+" was skipped")
	}
	if f.exists {
		note = joinNotes(note, widerNote(f.data, project))
	}
	r.planEntries(f, claudeEntries(allow, project), note)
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

// widerNote says when a Claude Code settings file lets the command do more than the
// entries init writes for this project: the rule and the paths of the first version of
// init, which covered every command and every project's store, or the store of another
// project. init neither writes nor removes such entries, since nothing tells its own from
// ones a person added. They would otherwise stay unnoticed, so the report names them.
func widerNote(settings []byte, project string) string {
	wider := widerGrants(settings, project)
	if len(wider) == 0 {
		return ""
	}
	for i, w := range wider {
		wider[i] = quoteJSON(w)
	}
	return fmt.Sprintf("this file also grants more than `%s` writes, which is the everyday commands and one project's store: %s. That was left as it is; take it out by hand unless it is there on purpose",
		brand.Cmd("init"), strings.Join(wider, ", "))
}

// planEntries plans the entries for a settings file that others write too. A file that
// cannot be edited safely is left alone, and the person is shown what to add. note is
// something else worth saying about the file, whatever happens to it.
func (r *run) planEntries(f file, e entries, note string) {
	snippet := strings.TrimSuffix(formatJSON(e.value()), "\n")
	if f.bar != nil {
		r.report(f.path, ActionSkipped, f.bar.String()+byHand+snippet)
		return
	}
	src := f.data
	if !f.exists {
		src = emptyJSON
	}
	out, added, err := addEntries(src, e)
	switch {
	case err != nil:
		// The remark comes first, so that the note ends with the text to add.
		r.report(f.path, ActionSkipped, joinNotes(note, fmt.Sprintf("%s, so it was left as it is. To finish by hand, merge this into it:\n%s",
			describe(err), snippet)))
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
	f := r.open(codexHooksPath, shared)
	// The config file is only read. A link there is followed on the same terms as one at
	// a file init writes; one that fails them is not looked behind.
	config := r.open(codexConfigPath, shared)
	if r.err != nil {
		return
	}
	var cfg codexConfig
	if config.exists {
		cfg = readCodexConfig(config.data)
	}
	switch {
	case cfg.inline && f.exists && holdsAll(f.data, e):
		// Both forms are there already and ours is in place; nothing to add to either.
		r.report(codexHooksPath, ActionUnchanged, "")
	case cfg.inline && cfg.hasOurs:
		r.report(codexHooksPath, ActionUnchanged, "the hooks are defined in "+codexConfigPath)
	case cfg.inline:
		r.report(codexHooksPath, ActionSkipped, fmt.Sprintf(
			"%s already defines hooks, and Codex warns when a project has them in both places. Add this to %s instead:\n%s",
			codexConfigPath, codexConfigPath, strings.TrimSuffix(inlineHooksSnippet(), "\n")))
	case f.bar != nil:
		// A link keeps init from the hooks file. (When the config file holds the hooks,
		// the cases above have already said so: there was nothing to write here.)
		r.planEntries(f, e, "")
	case config.bar != nil:
		r.planEntries(f, e, codexConfigPath+" is a symbolic link that was not followed, so it could not be checked for hooks of its own")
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
	f := r.open(agentsPath, shared)
	if r.err != nil {
		return
	}
	override := r.there(agentsOverridePath)
	if f.bar != nil {
		r.report(agentsPath, ActionSkipped, f.bar.String()+byHand+AgentsBlock())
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

// planStoreDir reports the directory of this project's store, <data dir>/<project>. It
// is created in apply, after everything in the repository is known to be writable.
func (r *run) planStoreDir(project string) {
	base := r.opts.DataDir
	if base == "" || r.err != nil {
		return
	}
	if project == "" {
		r.report(base, ActionSkipped, "no store directory was created in it: that directory is named after the project, and "+brand.ProjectFile()+" was skipped")
		return
	}
	dir := filepath.Join(base, project)
	// The sandbox entries are committed for everyone, so they name the default data
	// directories. A person who keeps the data directory elsewhere is told that the
	// entries do not reach it; nothing about one person's paths goes into the repository.
	note := ""
	if r.set[Claude] && !r.opts.NoAllow && !defaultDataDir(base) {
		note = fmt.Sprintf("the sandbox entries in %s name the default data directories and do not cover a store that was moved here: "+
			"with the Claude Code sandbox on, a command can write this directory only once it is in %s of your own settings",
			claudeSettingsPath, strings.Join(allowWritePath, "."))
	}
	info, err := os.Stat(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		r.store = dir
		r.report(dir, ActionCreated, note)
	case err != nil:
		r.fail(r.storeDirFailure(dir, err))
	case !info.IsDir():
		r.fail(r.storeDirFailure(dir, errors.New("it is not a directory")))
	default:
		r.report(dir, ActionUnchanged, note)
	}
}

// planRemoveOwned plans the removal of a file that is ours as a whole. A link on the
// path means init never wrote there, so there is nothing of ours to take away, and the
// link and what is behind it are someone else's.
func (r *run) planRemoveOwned(p string) {
	f := r.open(p, owned)
	switch {
	case r.err != nil:
	case f.bar != nil:
		r.report(p, ActionSkipped, f.bar.String()+", so nothing was removed there")
	case f.exists:
		r.delete(f, "")
	default:
		r.report(p, ActionUnchanged, "")
	}
}

// notThrough ends the note of a shared file that removal does not go through a link to.
// init never wrote through that link, so the only text of ours that can be behind it is
// text a person merged in by hand, from the snippet the install showed.
const notThrough = ", so nothing was changed there. What was merged in by hand is taken out by hand"

// planRemoveSettings plans taking our entries out of a settings file. A file that held
// nothing else is deleted; when the path is a link, the file it leads to is left as an
// empty object instead, since that file was someone's before init wrote to it.
func (r *run) planRemoveSettings(p string) {
	f := r.open(p, shared)
	if r.err != nil {
		return
	}
	if f.bar != nil {
		r.report(p, ActionSkipped, f.bar.String()+notThrough)
		return
	}
	if !f.exists {
		r.report(p, ActionUnchanged, "")
		return
	}
	// What stays in the Claude Code file and still reaches further than init's entries.
	left := func(settings []byte) string {
		if p != claudeSettingsPath {
			return ""
		}
		return widerNote(settings, "")
	}
	k := everything()
	out, removed, emptied, err := removeEntries(f.data, k)
	switch {
	case err != nil && namesEntries(f.data, k):
		r.report(p, ActionSkipped, describe(err)+", so it was left as it is. It still names the hooks or the allow entries: take them out by hand")
	case err != nil || !removed:
		r.report(p, ActionUnchanged, left(f.data))
	case emptied && !f.linked:
		r.delete(f, "")
	default:
		r.write(f, out, left(out))
	}
}

// planRemoveInlineHooks tells the person about hooks of ours that live in the Codex
// config file. That file is not edited: there is no way to change TOML in place without
// reflowing it, and a config file Codex cannot parse stops it from starting.
func (r *run) planRemoveInlineHooks() {
	f := r.open(codexConfigPath, shared)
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
	f := r.open(agentsPath, shared)
	if r.err != nil {
		return
	}
	if f.bar != nil {
		r.report(agentsPath, ActionSkipped, f.bar.String()+notThrough)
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
	case strings.TrimSpace(out) == "" && !f.linked:
		r.delete(f, "")
	default:
		r.write(f, []byte(out), "")
	}
}

// planRemoveProjectFile fills in the project file's action, which Remove put first in the
// list. With harnesses named, the file goes only when no harness is left set up: taking
// the Claude Code files out of a repository whose Codex sessions still use the backlog
// must not disconnect them, while removing the one harness that was set up should leave
// nothing behind. A run limited to the project file removes it, as it was asked to, and
// says which setup now finds no project.
func (r *run) planRemoveProjectFile() (project string, gone bool) {
	f := r.open(brand.ProjectFile(), owned)
	if r.err != nil {
		return "", false
	}
	action := &r.actions[0]
	switch {
	case f.bar != nil:
		action.Action, action.Note = ActionSkipped, f.bar.String()+", so it was left where it is"
		return "", false
	case !f.exists:
		action.Action = ActionUnchanged
		return "", false
	}
	// The name goes into a command line shown to a person, so only a name that has the
	// form of one is passed on.
	if pf, err := parseProjectFile(f.data); err == nil && projectName.MatchString(pf.Project) {
		project = pf.Project
	}
	var inUse []string
	for _, h := range allHarnesses {
		if !r.set[h] && r.installed(h) {
			inUse = append(inUse, h.title())
		}
	}
	if r.err != nil {
		return "", false
	}
	if len(inUse) > 0 && !r.projectOnly {
		action.Action = ActionUnchanged
		action.Note = "kept: the " + inUse[0] + " setup in this repository still uses it"
		return project, false
	}
	action.Action = ActionRemoved
	if len(inUse) > 0 {
		action.Note = fmt.Sprintf("the %s setup is still in this repository and finds no project now; `%s` takes it out",
			strings.Join(inUse, " and the "), brand.Cmd("init", "--remove"))
	}
	r.changes = append(r.changes, change{path: f.path, existed: true, old: f.data, mode: f.mode, remove: true})
	return project, true
}

// installed reports whether anything of a harness's setup is in the repository.
func (r *run) installed(h Harness) bool {
	holds := func(p string) bool {
		f := r.open(p, shared)
		return f.exists && holdsEntries(f.data, everything())
	}
	if h == Claude {
		return r.there(claudeSkillPath()) || holds(claudeSettingsPath)
	}
	if r.there(codexSkillPath()) || r.there(codexRulesPath()) || holds(codexHooksPath) {
		return true
	}
	f := r.open(agentsPath, shared)
	if !f.exists {
		return false
	}
	blocks, err := findBlocks(string(f.data))
	return err != nil || len(blocks) > 0
}

// apply carries the plan out: prepare every file, create the store directory, then make
// the files visible. Whatever fails, the repository is left as it was.
func (r *run) apply() error {
	if r.err != nil {
		return r.err
	}
	t := &tx{root: r.root, changes: r.changes}
	if fe := t.stage(); fe != nil {
		return r.fileFailure(fe)
	}
	undo, err := r.makeStoreDir()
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

// makeStoreDir creates the directory of this project's store, which is outside the
// repository: the Linux sandboxes of both harnesses ignore a writable path that does not
// exist when a command starts, so it has to be there before the first sandboxed command
// runs. The returned function removes what was created, for when the rest of the run
// fails.
func (r *run) makeStoreDir() (undo func(), err error) {
	undo = func() {}
	if r.store == "" {
		return undo, nil
	}
	dir, err := filepath.Abs(r.store)
	if err != nil {
		return undo, r.storeDirFailure(r.store, err)
	}
	top := dir // the highest directory that MkdirAll will create
	for parent := filepath.Dir(top); parent != top; parent = filepath.Dir(top) {
		if _, err := os.Stat(parent); err == nil {
			break
		}
		top = parent
	}
	// Only the user's own backlog lives here.
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return undo, r.storeDirFailure(r.store, err)
	}
	return func() {
		for d := dir; ; d = filepath.Dir(d) {
			if os.Remove(d) != nil || d == top {
				return
			}
		}
	}, nil
}

// defaultDataDir reports whether dir is where the data directory is by default for this
// user, on macOS or on Linux: the two places the sandbox entries name.
func defaultDataDir(dir string) bool {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return false
	}
	at := physical(dir)
	for _, parts := range dataDirParents {
		if physical(filepath.Join(home, filepath.Join(parts...), brand.DataDirName())) == at {
			return true
		}
	}
	return false
}

// physical spells a path absolutely and without the symbolic links in the part of it that
// exists, so that two spellings of one place compare equal whether or not the last
// directories have been created yet.
func physical(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		return filepath.Clean(p)
	}
	rest := ""
	for dir := abs; ; {
		if real, err := filepath.EvalSymlinks(dir); err == nil {
			return filepath.Join(real, rest)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return abs
		}
		rest = filepath.Join(filepath.Base(dir), rest)
		dir = parent
	}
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
	case errors.Is(fe.err, errLinked) || strings.Contains(why, "path escapes"):
		// Planning leaves alone every path that has a link on it, so a link met while
		// writing was put there after the plan was made.
		return api.Errorf(api.CodeConflict, "cannot %s %s: %s; %s", fe.op, fe.path, why, state).
			Hint("the repository changed while `%s` was running: run it again once nothing else is writing there", r.command())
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

func (r *run) storeDirFailure(dir string, err error) *api.Error {
	e := api.Errorf(api.CodeConflict, "cannot create the store directory %s: %s; nothing was changed", dir, reason(err))
	if denied(err) {
		return e.Hint("a harness sandbox keeps an agent's commands from writing outside the repository: ask a person to run `%s` in a normal terminal", r.command())
	}
	return e.Hint("make that path a writable directory, or set %s to another data directory, then run `%s` again", brand.Env("DATA_DIR"), r.command())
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
	if r.projectOnly {
		next = append(next, fmt.Sprintf(
			"Only the project file was set up. The hooks and the skill come from the plugin, which each person installs for themselves; `%s` without --only writes them into the repository instead.",
			brand.Cmd("init")))
	}
	if r.set[Claude] {
		what := "The hooks and the allow rules take effect only after that."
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
