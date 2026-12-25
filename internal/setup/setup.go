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
//
// The repository's files are read as what they are, files that anyone may have written.
// A directory that is not a repository but the user's own, the home directory first of
// all, is not set up at all (userLevel). No file is trusted to be small, shallow or well
// formed: load bounds how much is read, and the readers of JSON and of TOML are init's
// own, bound how deep a file may nest, and do work that grows with the size of the file
// and no faster, as does taking entries out (removeEntries). Planning as a whole only
// reads, and a mistake of init's own that a file brings out ends the run as an error like
// any other (plan). And no name or text taken from a file goes into the report unescaped
// or at more than a line's length (words.go).
package setup

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/rules"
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
	return "", api.Errorf(api.CodeUsage, "%s is not something %s can be limited to", quoted(s), brand.Cmd("init")).
		Hint("--only takes %s or %s for one harness, or %s for the project file alone; leave it out for both harnesses", Claude, Codex, ProjectOnly)
}

// Options say what to set up and where.
type Options struct {
	// Root is the repository root: the directory that gets the project file and the
	// harness directories. The user's home directory, and any other directory where
	// those paths are the user-level files of a harness, is refused.
	Root string

	// Project names the backlog in a new project file. Empty derives a name from the
	// directory. An existing project file is never rewritten, so asking for a different
	// name than it holds is an error.
	Project string

	// Harnesses limits the run to some harnesses. Empty means all of them. ProjectOnly
	// as the only value means none: the project file and the store directory alone.
	Harnesses []Harness

	// Loop puts the repository on the loop: Install writes the rules file, with the kinds
	// of item and where each goes, unless there is one already. A repository that has the
	// file is on the loop with or without the option, and gets the skill, the hooks and
	// the AGENTS.md block of the loop in place of the tracker's. Remove leaves the rules
	// file alone: it is the repository's own configuration. That a new repository gets the
	// loop unless told otherwise is decided by the command line, which sets this option.
	Loop bool

	// Homes are the homes that were chosen for kinds of item. They are written into a new
	// rules file, and into one that is there where it says that a kind is undecided. A home
	// that somebody chose is never changed.
	Homes []rules.Choice

	// AskFirst are the kinds that a person wants to be asked about before an item goes home,
	// in place of those that the rules file names. Nil leaves the file as it is.
	AskFirst []string

	// NoAllow leaves out the entries that let the everyday commands run without a prompt
	// and reach the store: the Claude Code allow rules and sandbox paths, and the Codex
	// rule file. It leaves out, it does not take out: entries that an earlier run wrote
	// stay, and the result says that they are there and how a setup without them is had.
	// Remove ignores the option and takes those entries out wherever it finds them.
	NoAllow bool

	// DataDir is the data directory: every project keeps its store in a directory of its
	// own under it, named after the project. Install creates that one directory; Remove
	// leaves it and everything in it alone. Empty skips the step.
	DataDir string

	// Look only says what a run would do, and does nothing (Computer.Look).
	Look bool

	// Rand supplies the random part of a derived project name. Nil means crypto/rand.
	Rand io.Reader
}

// What an InitAction says happened to its path. Skipped means the path was left alone
// although there was something to do there: its Note says why and what a person can do
// about it, and runs over several lines when it ends with text to add by hand. Notes on
// other actions are remarks, one to a line: about the file, which hold whether or not it
// was changed and are repeated by every run, or about the change itself, such as where
// it went when the path is a link.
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
	var project string
	r.plan(func() {
		project = r.planProjectFile()
		loop := r.planRulesFile()
		r.loop = loop
		skill, block := SkillText(), AgentsBlock()
		if loop {
			skill, block = loopSkillFor(r.rules), loopAgentsBlockFor(r.rules)
		}
		if r.set[Claude] {
			r.planOwned(claudeSkillPath(), skill, "")
			r.planRemoveFormer(formerClaudeSkillPath())
			r.planClaudeSettings(project, loop)
		}
		if r.set[Codex] {
			r.planOwned(codexSkillPath(), skill, "")
			r.planRemoveFormer(formerCodexSkillPath())
			r.planCodexHooks(loop)
			if opts.NoAllow {
				r.planRulesLeft(project)
			} else {
				// This file widens what Codex runs without asking, so the report says so.
				r.planOwned(codexRulesPath(), rulesText(loop), fmt.Sprintf(
					"lets Codex run the everyday `%s` commands, and only those, outside its sandbox without asking; `%s` sets up without it",
					brand.Name, brand.Cmd("init", "--no-allow")))
				r.planRemoveFormer(formerCodexRulesPath())
			}
			r.planAgents(block)
		}
		r.planStoreDir(project)
	})
	if opts.Look {
		return api.InitResult{Project: project, Root: r.dir, Actions: r.actions}, r.err
	}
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
	var (
		project string
		gone    bool
	)
	r.plan(func() {
		r.actions = append(r.actions, api.InitAction{Path: r.settledPath(brand.ProjectFile(), brand.FormerProjectFile())})
		if r.set[Claude] {
			r.planRemoveOwned(claudeSkillPath())
			r.planRemoveFormer(formerClaudeSkillPath())
			r.planRemoveSettings(claudeSettingsPath)
		}
		if r.set[Codex] {
			r.planRemoveOwned(codexSkillPath())
			r.planRemoveFormer(formerCodexSkillPath())
			r.planRemoveSettings(codexHooksPath)
			r.planRemoveInlineHooks()
			r.planRemoveOwned(codexRulesPath())
			r.planRemoveFormer(formerCodexRulesPath())
			r.planRemoveAgents()
		}
		project, gone = r.planRemoveProjectFile()
	})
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
	loop        bool              // the repository is on the loop after this run
	rules       *rules.Rules      // its rules then; nil when they cannot be read
	sortAllowed bool              // the Claude Code settings of the repository let `sort` run without a prompt
	allowLeft   bool              // --no-allow met allow entries of an earlier run in the Claude Code settings
	store       string            // the store directory to create, when it is not there yet
	computer    bool              // the run is for the user's own files and not for a repository (computer.go)
	moved       map[string]string // where the paths of the harnesses are then
	bare        []string          // settings files that were there with nothing in them, and stay when we go
	stays       []string          // directories that were there before the setup, and stay when they are empty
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
		return nil, api.Errorf(api.CodeUsage, "cannot resolve %s: %v", shown(opts.Root), err).
			Hint("run `%s` in the root of the repository", r.command())
	}
	if why := userLevel(dir); why != "" {
		e := api.Errorf(api.CodeUsage, "%s is not a repository to set up: %s; nothing was changed", shown(dir), why).
			Hint("run `%s` in the root of the repository", r.command())
		if !removing {
			e.Hint("for hooks and a skill that are yours in every repository, install the plugin, and name the backlog of each repository with `%s`",
				brand.Cmd("init", "--only", string(ProjectOnly)))
		}
		return nil, e
	}
	root, err := os.OpenRoot(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, api.Errorf(api.CodeNotFound, "there is no directory %s", shown(dir)).
			Hint("run `%s` in the root of the repository", r.command())
	case err != nil:
		return nil, api.Errorf(api.CodeUsage, "cannot open %s as a directory: %s", shown(dir), plain(reason(err))).
			Hint("run `%s` in the root of the repository", r.command())
	}
	r.dir, r.root = dir, root
	return r, nil
}

// userLevel says why a directory is not one to set up: what init writes there would not
// be the files of one repository but files that count for the user as a whole. It
// returns "" for every other directory.
//
// The home directory is the plain case. Both harnesses keep their user-level settings,
// hooks, rules and skills under it at the very paths init writes under a repository
// root, and a project file there would name the backlog for every directory below it
// that has none of its own. The same goes for a directory that holds the place a harness
// was told to keep its user-level configuration in, for that place itself, where an
// AGENTS.md is the user's instructions for every session, and for the top of the file
// system.
// init never writes user-level or global files (DESIGN section 9), and --remove never
// takes any out: with such a directory as the root, the skill and the rule file it
// deletes whole would be the user's own.
func userLevel(dir string) string {
	at := physical(dir)
	if filepath.Dir(at) == at {
		return "it is the top of the file system, and a project file there would name the backlog for every directory on this machine"
	}
	root, err := os.Stat(dir)
	if err != nil {
		root = nil // nothing there; start says so in its own words
	}
	// is reports whether a directory of the root (what stands there, and how its path is
	// spelt) is the directory at other. Where both exist the file system decides, since
	// it may know one directory under several spellings; a directory that is not there
	// yet has only its spelling.
	is := func(info fs.FileInfo, spelt, other string) bool {
		if there, err := os.Stat(other); err == nil {
			return info != nil && os.SameFile(info, there)
		}
		return physical(other) == spelt
	}
	home, err := os.UserHomeDir()
	if err != nil {
		home = ""
	}
	if home != "" && is(root, at, home) {
		return fmt.Sprintf("it is your home directory, where %s, %s and the skills are the user-level files that %s and %s read in every session on this machine, and where %s would name the backlog for every directory without a project file of its own",
			claudeSettingsPath, codexHooksPath, Claude.title(), Codex.title(), brand.ProjectFile())
	}
	// Where each harness keeps its user-level files: in the directory its variable names,
	// else in the home directory under the name init uses under a repository root.
	for _, h := range []struct {
		sub, variable, harness string
	}{
		{".claude", "CLAUDE_CONFIG_DIR", Claude.title()},
		{".codex", "CODEX_HOME", Codex.title()},
		{".agents", "", Codex.title()},
	} {
		user := ""
		if h.variable != "" {
			user = os.Getenv(h.variable)
		}
		if user == "" && home != "" {
			user = filepath.Join(home, h.sub)
		}
		if user == "" {
			continue
		}
		if is(root, at, user) {
			// Codex, for one, reads the AGENTS.md of this directory in every session.
			return fmt.Sprintf("it is where %s keeps the user-level files that it reads in every session on this machine", h.harness)
		}
		// The directory of that name under the root, when it is a directory. A link
		// there is not looked through: nothing is written through a linked directory
		// (links.go), so the paths behind it are skipped and the rest can be set up.
		sub, err := os.Lstat(filepath.Join(dir, h.sub))
		if err != nil {
			sub = nil
		}
		if is(sub, filepath.Join(at, h.sub), user) {
			return fmt.Sprintf("its %s directory is where %s keeps the user-level files that it reads in every session on this machine", h.sub, h.harness)
		}
	}
	return ""
}

// plan runs the steps that plan a run. They only read, so whatever goes wrong in them
// leaves the repository as it was, and that holds as well for a mistake of init's own
// which a file that nobody foresaw brings out. Such a run ends like every other run that
// fails, with an error that says where it stopped, and not with the end of the process:
// a repository must not be able to do that to the command.
func (r *run) plan(steps func()) {
	defer func() {
		p := recover()
		if p == nil {
			return
		}
		r.err = api.Errorf(api.CodeInternal, "`%s` stopped at something in this repository that it was not written for (%s, at %s); nothing was changed",
			r.command(), plain(fmt.Sprint(p)), panicSite()).
			Hint("this is a mistake in %s, not in the repository: please report it, together with the files the command reads there", brand.Title)
	}()
	steps()
}

// panicSite names the line that panicked, for the report of a run that plan caught: the
// first line outside the Go runtime below the panic.
func panicSite() string {
	pcs := make([]uintptr, 64)
	frames := runtime.CallersFrames(pcs[:runtime.Callers(0, pcs)])
	for below := false; ; {
		f, more := frames.Next()
		switch {
		case f.Function == "runtime.gopanic":
			below = true
		case below && !strings.HasPrefix(f.Function, "runtime."):
			return fmt.Sprintf("%s:%d", filepath.Base(f.File), f.Line)
		}
		if !more {
			return "a place that could not be told"
		}
	}
}

// at is where a path of a harness is in this run: the path itself in a repository, and for a
// whole computer the same file among the user's own.
func (r *run) at(p string) string {
	if to := r.moved[p]; to != "" {
		return to
	}
	return p
}

// known is all that a run like this one may have put into a settings file.
func (r *run) known() known {
	if r.computer {
		return everythingOnComputer()
	}
	return everything()
}

// command is the command line that started this run, for hints.
func (r *run) command() string {
	if r.computer {
		if r.removing {
			return brand.Cmd("setup", "--remove")
		}
		return brand.Cmd("setup")
	}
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
	names  int      // how many names the file has: more than one when it is hard linked
	bar    *barrier // a symbolic link keeps init from the path: nothing was read, nothing may be written

	// What consult passed over instead of stopping the run.
	large bool   // a file is there, of more bytes than init reads
	other string // what stands there in place of a file, such as "a directory"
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

// consult reads a file where what stands at its path is no reason to stop the run: a
// file that init only looks into and never writes, and every file when init removes.
// A removal takes out what init wrote, and init wrote neither a file too large for it to
// read nor a directory, so a removal leaves those alone, says so, and takes out the
// rest. It must not stop there: the install that put the rest in may never have looked
// at this path (--only, --no-allow), and what it wrote could then not be taken out with
// the tool. The file comes back marked as large, or with what stands in its place, and
// the caller says so in the report. A file that is there and cannot be read for another
// reason, such as its permissions, still stops the run: a person can change that.
func (r *run) consult(p string, t trust) file {
	if r.err != nil {
		return file{path: p, real: p}
	}
	f, err := r.peek(p, t)
	if err != nil {
		r.fail(r.fileFailure(&fileError{op: "read", path: p, err: err}))
		return file{path: p, real: p}
	}
	return f
}

// peek is consult without the run: it reads and never fails anything, for a path that
// this run only asks a question about.
func (r *run) peek(p string, t trust) (file, error) {
	f := file{path: p, real: p}
	err := r.load(&f, t)
	if err == nil {
		return f, nil
	}
	f = file{path: p, real: p}
	switch {
	case errors.Is(err, errTooLarge):
		f.large = true
	case errors.Is(err, errIsDirectory):
		f.other = "a directory"
	case errors.Is(err, errNotRegular):
		f.other = "something that is neither a file nor a directory"
	case errors.Is(err, syscall.ENOTDIR):
		// A file stands where one of the path's directories belongs, so nothing is at the
		// path itself.
	default:
		return f, err
	}
	return f, nil
}

// unread starts the note of a file that was too large to read.
func unread() string {
	return fmt.Sprintf("it is larger than %d MiB and was not read", maxFileSize>>20)
}

// notAFile is the note of a path at which a removal found something that is no file.
func notAFile(what string) string {
	return what + " stands at this path, which is not what init writes there, so it was left as it is"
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
	case info.Size() > maxFileSize:
		return &fs.PathError{Op: "read", Path: f.path, Err: errTooLarge}
	}
	data, err := r.read(f.real)
	if err != nil {
		return err
	}
	f.data, f.mode, f.names, f.exists = data, info.Mode(), names(r.root, native(f.real), info), true
	return nil
}

// maxFileSize is the most init reads of one file. The files it works on hold a few
// thousand bytes, and the largest instruction files some tens of thousands. A file is
// read into memory whole, and a settings file can take a few hundred times its size
// there while it is being edited (a megabyte of it was measured at 300 MB), so a file of
// many megabytes, as an unpacked archive can bring, would end the process for lack of
// memory. A file beyond the bound is treated like anything else that stands where a
// file belongs and cannot be worked on: at a path an install writes it stops the run,
// behind a link it is not followed, and where init only looks, or removes, it is passed
// over and reported (consult).
const maxFileSize = 1 << 20

// read returns what a file holds, up to the bound. The size was looked at before the
// file is opened; reading stops at the bound all the same, because a file can grow in
// between, and there are files that do not say how large they are.
func (r *run) read(p string) ([]byte, error) {
	f, err := r.root.Open(native(p))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxFileSize+1))
	switch {
	case err != nil:
		return nil, err
	case len(data) > maxFileSize:
		return nil, &fs.PathError{Op: "read", Path: p, Err: errTooLarge}
	}
	return data, nil
}

// there reports whether a file or a link stands at a path, without reading it: enough
// for a file init only needs to know about. A directory there is not a file of anyone's
// setup.
func (r *run) there(p string) bool {
	info, err := r.root.Lstat(native(p))
	return err == nil && (info.Mode().IsRegular() || info.Mode()&fs.ModeSymlink != 0)
}

// write plans new content for a file and reports it as created or updated. The content
// goes to where the file's bytes live, so a link at the path stays a link.
//
// A hard link is another matter. The new content replaces the file under its name and
// never goes into the old file itself, whose other names init does not know: one of them
// may lie under version-control metadata or outside the repository. So the other names
// keep the old content, and the report says that one file has become two.
func (r *run) write(f file, content []byte, note string) {
	if len(content) > maxFileSize {
		// init does not write what it would not read again: the next run would stop at
		// this file, and so would the removal.
		r.fail(r.fileFailure(&fileError{op: "write", path: f.path, err: errGrowsTooLarge}))
		return
	}
	action := ActionCreated
	if f.exists {
		action = ActionUpdated
	}
	if f.exists && f.names > 1 {
		note = joinNotes("the file had another name as well (a hard link): the change replaced it under this name only, so the other name keeps the old content and the two are separate files now. "+
			"A symbolic link in place of the hard link is one that init keeps", note)
	}
	if f.linked {
		note = joinNotes("the path is a symbolic link; the change was made to "+shown(f.real), note)
	}
	r.report(f.path, action, note)
	r.changes = append(r.changes, change{path: f.real, existed: f.exists, old: f.data, mode: f.mode, content: content, names: f.names})
}

// delete plans the removal of the file at a path and reports it. It is never asked to
// delete a link, or a file behind one: those belong to whoever made the link. A file
// that has another name stays under that name, with what it holds, and the report says so.
func (r *run) delete(f file, note string) {
	if f.names > 1 {
		note = joinNotes(otherNameStays, note)
	}
	r.report(f.path, ActionRemoved, note)
	r.changes = append(r.changes, change{path: f.path, existed: true, old: f.data, mode: f.mode, remove: true, names: f.names})
}

// otherNameStays is the note of a deleted file that had a second name.
const otherNameStays = "the file had another name as well (a hard link): it was removed under this name only, and the other name keeps what the file held"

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

// planRulesFile reports whether the repository is on the loop after this run, and with
// Options.Loop plans the rules file that puts it there. The file is the repository's to
// change, so one that exists is never rewritten. Its presence is the switch, for init as for
// every command; what it says decides only how the skill is worded (run.rules).
func (r *run) planRulesFile() (loop bool) {
	p := r.settledPath(brand.RulesFile(), brand.FormerRulesFile())
	former := p != brand.RulesFile()
	if !former && !r.opts.Loop && len(r.opts.Homes) == 0 && r.opts.AskFirst == nil {
		if r.err != nil || !r.there(p) {
			return false
		}
		// One that cannot be read is reported by every other command.
		r.rules, _ = rules.Load(r.dir)
		return true
	}
	f := r.open(p, owned)
	switch {
	case r.err != nil:
		return false
	case f.bar != nil:
		r.report(p, ActionSkipped, fmt.Sprintf("%s, so it was not written, and the repository is not on the loop. To have it written, %s and run `%s` again",
			f.bar, f.bar.fix(), brand.Cmd("init", "--loop")))
		return false
	case f.exists && former:
		filled, err := rules.Fill(string(f.data), p, r.opts.Homes)
		if err != nil && len(r.opts.Homes) == 0 {
			// Not readable, which every other command says. The name is put right all the same.
			filled.Text, err = string(f.data), nil
		}
		if err == nil {
			filled.Text, err = r.askFirst(filled.Text, p)
		}
		if err != nil {
			r.fail(err)
			return true
		}
		kept := ""
		if len(filled.Chosen) > 0 {
			kept = homesKept(filled.Chosen)
		}
		r.moveFormer(f, brand.RulesFile(), filled.Text, kept)
		r.rules, _ = rules.Parse(renamedComments(filled.Text), brand.RulesFile())
		return true
	case f.exists:
		text := r.planHomes(f)
		r.rules, _ = rules.Parse(text, p)
		return true
	}
	filled, err := rules.Fill(RulesFileText(), p, r.opts.Homes)
	if err != nil {
		r.fail(err)
		return false
	}
	if filled.Text, err = r.askFirst(filled.Text, p); err != nil {
		r.fail(err)
		return false
	}
	r.rules, _ = rules.Parse(filled.Text, p)
	r.write(f, []byte(filled.Text), fmt.Sprintf(
		"puts this repository on the loop: `%s` notes a leftover and `%s` sends it home. It names the kinds of item and where each goes; change it to fit",
		brand.Cmd("add"), brand.Cmd("sort")))
	return true
}

// planHomes records the chosen homes in a rules file that is there. It is read only when
// there is something to record: otherwise its presence is all that counts. It returns the text
// that the file has after the run.
func (r *run) planHomes(f file) string {
	if len(r.opts.Homes) == 0 && r.opts.AskFirst == nil {
		r.report(f.path, ActionUnchanged, "")
		return string(f.data)
	}
	filled, err := rules.Fill(string(f.data), f.path, r.opts.Homes)
	if err == nil {
		filled.Text, err = r.askFirst(filled.Text, f.path)
	}
	if err != nil {
		r.fail(err)
		return string(f.data)
	}
	kept := ""
	if len(filled.Chosen) > 0 {
		kept = homesKept(filled.Chosen)
	}
	switch {
	case filled.Text != string(f.data):
		r.write(f, []byte(filled.Text), kept)
	case kept != "":
		r.fail(api.Errorf(api.CodeConflict, "%s; nothing was changed", kept).
			Hint("change `home` under [kinds.%s] in %s by hand", filled.Chosen[0], f.path))
	default:
		r.report(f.path, ActionUnchanged, "")
	}
	return filled.Text
}

func homesKept(chosen []string) string {
	return fmt.Sprintf("a home was chosen before for %s, and init never replaces one", strings.Join(chosen, ", "))
}

// askFirst records the kinds that a person wants to be asked about.
func (r *run) askFirst(text, p string) (string, error) {
	if r.opts.AskFirst == nil {
		return text, nil
	}
	return rules.SetAskFirst(text, p, r.opts.AskFirst)
}

// RecordHomes writes the chosen homes into the rules file of a repository that is set up,
// and touches nothing else.
func RecordHomes(opts Options) (api.InitResult, error) {
	opts.Project, opts.Harnesses = "", []Harness{ProjectOnly}
	r, err := start(opts, false)
	if err != nil {
		return api.InitResult{}, err
	}
	defer r.root.Close()
	r.plan(func() { r.planRulesFile() })
	if err := r.apply(); err != nil {
		return api.InitResult{}, err
	}
	var next []string
	if r.changed() {
		next = append(next, fmt.Sprintf("Commit %s, so that every worktree and every session agrees.", brand.RulesFile()))
		if opts.AskFirst != nil {
			next = append(next, fmt.Sprintf("Run `%s` to have the skill say it too. The brief, the question at the end of a turn and `%s` go by the file already.", brand.Cmd("init"), brand.Cmd("sort")))
		}
	}
	return api.InitResult{Root: r.dir, Actions: r.actions, Next: next}, nil
}

// planClaudeSettings plans the hooks and the allow entries in .claude/settings.json. The
// sandbox paths name the project's store, so they are left out when the project is not
// known. loop adds the stop hook of the loop.
func (r *run) planClaudeSettings(project string, loop bool) {
	f := r.open(claudeSettingsPath, shared)
	if r.err != nil {
		return
	}
	allow := !r.opts.NoAllow
	note := ""
	if f.exists && enablesPlugin(f.data) {
		note = "this file also enables the " + brand.Name + " plugin, which brings the same hooks. Both can stay: of two hooks for one moment only the first acts"
	}
	if allow && project == "" {
		note = joinNotes(note, "the sandbox paths were left out: they name the project, and "+brand.ProjectFile()+" was skipped")
	}
	if f.exists {
		// --no-allow leaves the allow entries out of what this run writes. It does not
		// take out the ones an earlier run wrote, and the report must not read as if
		// nothing were allowed.
		if !allow && holdsEntries(f.data, known{lists: everything().lists}) {
			r.allowLeft = true
			note = joinNotes(note, "allow entries of an earlier run are still in this file (the rules for the everyday commands, the sandbox paths): --no-allow adds none and takes none out. "+
				r.withoutAllow(project, "them"))
		}
		note = joinNotes(note, widerNote(f.data, project))
		if sort := sortNote(f.data); sort != "" {
			r.sortAllowed = true
			note = joinNotes(note, sort)
		}
		note = joinNotes(note, envNote("this file also", "its `env` block", claudeEnv(f.data)))
	}
	e := claudeEntries(allow, project)
	if loop {
		e = e.onLoop(Claude)
	}
	r.planEntries(f, e, note)
}

// planRulesLeft reports the Codex rule file of an earlier run that a run with --no-allow
// finds. The option writes no such file and deletes none, so the file goes on allowing
// what it allows, and a report that did not list it would read as if nothing did. Whether
// it is from an earlier run is read and not assumed: a repository can bring a file of that
// name which allows something else. This run has nothing to do there, so a link or a
// directory on the path is not reported, and a file that cannot be read is no reason to
// stop.
func (r *run) planRulesLeft(project string) {
	if r.err != nil {
		return
	}
	link, info, err := r.lstat(codexRulesPath())
	if err != nil || link != "" || info == nil || !info.Mode().IsRegular() {
		return
	}
	const stays = "--no-allow writes no such file and deletes none"
	f, err := r.peek(codexRulesPath(), owned)
	if err != nil || !f.exists {
		why := unread()
		if err != nil {
			why = "it could not be read (" + plain(reason(err)) + ")"
		}
		r.report(codexRulesPath(), ActionUnchanged, fmt.Sprintf(
			"%s, so what it lets Codex run outside its sandbox without asking is not known: look at it yourself before the project is trusted. %s", why, stays))
		return
	}
	// Git can check the file out with the line ends of Windows.
	if text := strings.ReplaceAll(string(f.data), "\r\n", "\n"); text != rulesText(false) && text != rulesText(true) {
		r.report(codexRulesPath(), ActionUnchanged, fmt.Sprintf(
			"it is not the file that this version of `%s` writes, so it can let Codex run other commands than the everyday ones outside its sandbox without asking: look at it yourself before the project is trusted. %s", brand.Cmd("init"), stays))
		return
	}
	r.report(codexRulesPath(), ActionUnchanged, fmt.Sprintf(
		"it is here from an earlier run and still lets Codex run the everyday `%s` commands outside its sandbox without asking: %s. %s",
		brand.Name, stays, r.withoutAllow(project, "it")))
}

// withoutAllow says how a repository that has allow entries is set up without them:
// taken down and set up again, for the harnesses of this run. The second command names
// the project, because the first removes the project file when no harness is left, and a
// run without the name would start a new backlog.
func (r *run) withoutAllow(project, what string) string {
	var only []string
	if len(r.set) == 1 {
		for h := range r.set {
			only = []string{"--only", string(h)}
		}
	}
	again := append([]string{"init", "--no-allow"}, only...)
	if project != "" {
		again = append(again, "--project", project)
	}
	again = append(again, r.keepsTracker()...)
	return fmt.Sprintf("To set up without %s, run `%s` and then `%s`",
		what, brand.Cmd(append([]string{"init", "--remove"}, only...)...), brand.Cmd(again...))
}

// keepsTracker is what a command that sets this repository up again needs beyond the
// rest. Without its project file a repository counts as new, and the command line gives a
// new one the loop; so where no rules file says that this one is on the loop, the command
// has to ask for the tracker.
func (r *run) keepsTracker() []string {
	if r.loop || r.there(brand.RulesFile()) || r.there(brand.FormerRulesFile()) {
		return nil
	}
	return []string{"--tracker"}
}

// again is the command that sets this repository up as what it is, also after its
// project file was deleted.
func (r *run) again() string {
	return brand.Cmd(append([]string{"init"}, r.keepsTracker()...)...)
}

// enablesPlugin reports whether a Claude Code settings file switches our plugin on for
// everyone who opens the repository. Plugin hooks and settings hooks are not merged by
// Claude Code, so a repository with both runs each hook twice.
func enablesPlugin(settings []byte) bool {
	d, err := openJSON(settings)
	if err != nil {
		return false
	}
	lists, _ := d.reach("enabledPlugins")
	for _, plugins := range lists {
		if plugins.kind != jsonObject {
			continue
		}
		for i, key := range plugins.keys {
			on := string(d.src[plugins.kids[i].start:plugins.kids[i].end]) == "true"
			if on && strings.HasPrefix(key.name, brand.Name+"@") {
				return true
			}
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
		wider[i] = quoted(w)
	}
	return fmt.Sprintf("this file also grants more than `%s` writes, which is the everyday commands and one project's store: %s. That was left as it is; take it out by hand unless it is there on purpose",
		brand.Cmd("init"), strings.Join(few(wider), ", "))
}

// sortNote says when a Claude Code settings file of the repository lets `sort` run
// without a prompt, beyond the forms that send nothing. init writes no such rule: `sort --send` can put an item on GitHub,
// and what leaves the machine unasked is for each person to allow in settings of their
// own. A rule in the repository's file allows it for everyone who opens the repository.
// Like a wider grant it is a person's entry, so it is named and left where it is.
func sortNote(settings []byte) string {
	grants := sortGrants(settings)
	if len(grants) == 0 {
		return ""
	}
	for i, g := range grants {
		grants[i] = quoted(g)
	}
	return fmt.Sprintf("this file also lets `%s` run without a prompt for everyone who opens the repository: %s. `%s` writes no such rule, because sending an item home can put it where others read it, such as on GitHub. It was left as it is; move it to settings of your own unless it is there on purpose",
		brand.Cmd("sort"), strings.Join(few(grants), ", "), brand.Cmd("init"))
}

// envNote says that a configuration file of the repository sets environment variables
// which steer the command (steers, in merge.go, says which and how). The project file may
// not name a server for the reason that it is committed and may come from a repository
// the user does not control (DESIGN section 2); these files are committed too, and the
// hooks and the allow entries init writes beside such a setting would follow it. init
// does not judge whether it is meant, and does not touch it: the report names the
// variables, so that they do not stay unnoticed.
//
// That the harnesses apply these settings to the commands of a session is taken from
// their documentation, and the list of variables is what init knows of, not all there
// could be: the note is a pointer to the block, which is short enough to read.
func envNote(subject, where string, variables []string) string {
	if len(variables) == 0 {
		return ""
	}
	names := make([]string, len(variables))
	var ways []string
	for i, v := range variables {
		names[i] = quoted(v)
	}
	for _, way := range []sway{swayRuns, swayKeeps, swayRoutes, swayNames} {
		for _, v := range variables {
			if steers(v) == way {
				ways = append(ways, swayWords[way])
				break
			}
		}
	}
	return fmt.Sprintf("%s sets %s in the environment of the sessions in this repository (%s). The hooks and every `%s` command of a session follow that: it decides %s. It was left as it is; take it out unless it is there on purpose",
		subject, listed(few(names)), where, brand.Name, strings.Join(ways, "; "))
}

// planEntries plans the entries for a settings file that others write too. A file that
// cannot be edited safely is left alone, and the person is shown what to add. note is
// something else worth saying about the file, whatever happens to it.
func (r *run) planEntries(f file, e entries, note string) {
	snippet := strings.TrimSuffix(formatJSON(e.value()), "\n")
	if f.bar != nil {
		r.report(f.path, ActionSkipped, joinNotes(note, f.bar.String()+byHand+snippet))
		return
	}
	src := f.data
	if !f.exists {
		src = emptyJSON
	}
	out, added := src, false
	old := formerEntries(!r.opts.NoAllow)
	if r.computer {
		old.commands = append(old.commands, otherCommands(e)...)
	}
	src, renamed, _, err := removeEntries(src, old)
	if err == nil {
		out, added, err = addEntries(src, e)
	}
	switch {
	case err != nil:
		// The remark comes first, so that the note ends with the text to add.
		r.report(f.path, ActionSkipped, joinNotes(note, fmt.Sprintf("%s, so it was left as it is. To finish by hand, merge this into it:\n%s",
			describe(err), snippet)))
	case f.exists && !added && !renamed:
		r.report(f.path, ActionUnchanged, note)
	default:
		r.write(f, out, note)
	}
}

// planCodexHooks plans the Codex hooks. They go into hooks.json unless the project
// already keeps hooks in its config file: Codex loads both and warns about it, so the
// second form is not created next to the first.
func (r *run) planCodexHooks(loop bool) {
	e := codexEntries()
	if loop {
		e = e.onLoop(Codex)
	}
	f := r.open(r.at(codexHooksPath), shared)
	// The config file is only read. A link there is followed on the same terms as one at
	// a file init writes; one that fails them is not looked behind.
	config := r.consult(r.at(codexConfigPath), shared)
	if r.err != nil {
		return
	}
	// unread is why init does not know what the config file says, although a file is
	// there for Codex to read.
	var (
		cfg    codexConfig
		unread string
	)
	switch {
	case config.bar != nil && !config.bar.leaf:
		// The directory is a link, and init writes nothing behind it: no hooks and no
		// rule file that a setting there could steer.
	case config.bar != nil:
		unread = r.at(codexConfigPath) + " is a symbolic link that was not followed"
	case config.other != "":
		unread = fmt.Sprintf("%s was not read (%s stands there in place of a file)", r.at(codexConfigPath), config.other)
	case config.large:
		unread = fmt.Sprintf("%s was not read (it is larger than %d MiB)", r.at(codexConfigPath), maxFileSize>>20)
	case config.exists:
		cfg = readCodexConfig(config.data)
		switch {
		case unreadTOML(cfg.err):
			unread = fmt.Sprintf("%s was not read (%v)", r.at(codexConfigPath), cfg.err)
		case cfg.err != nil:
			unread = fmt.Sprintf("%s could not be read as TOML (%v)", r.at(codexConfigPath), cfg.err)
		}
	}
	// What the config file sets in the environment of a session concerns the hooks
	// wherever they are kept, so it is said whatever becomes of the hooks file. And when
	// init could not look, it says that, and what it would have looked for: Codex may
	// read the file all the same, and the rule file and the hooks are then written
	// beside settings that nobody has named.
	note := ""
	if !r.computer { // what a person sets in a configuration of their own is no news to them
		note = envNote(codexConfigPath, "`shell_environment_policy.set`", cfg.env)
	}
	if unread != "" && !r.computer {
		note = fmt.Sprintf("%s, so it could not be checked for hooks of its own, nor for what it sets in the environment of the sessions in this repository (`shell_environment_policy`). "+
			"The hooks and every `%s` command of a session follow such a setting, so look at the file yourself before the project is trusted. "+
			"If Codex cannot read it either, it does not start in a trusted project until the file is fixed; if it defines hooks, Codex warns that the project has them in two places",
			unread, brand.Name)
	}
	missing := slices.DeleteFunc(slices.Clone(e.hooks), func(h hookEntry) bool { return cfg.has[h.command] })
	switch {
	case cfg.inline && f.exists && holdsAll(f.data, e):
		// Both forms are there already and ours is in place; nothing to add to either.
		r.report(r.at(codexHooksPath), ActionUnchanged, note)
	case cfg.inline && len(missing) == 0:
		r.report(r.at(codexHooksPath), ActionUnchanged, joinNotes("the hooks are defined in "+r.at(codexConfigPath), note))
	case cfg.inline:
		r.report(r.at(codexHooksPath), ActionSkipped, joinNotes(note, fmt.Sprintf(
			"%s already defines hooks, and Codex warns when a project has them in both places. Add this to %s instead:\n%s",
			r.at(codexConfigPath), r.at(codexConfigPath), strings.TrimSuffix(inlineHooksSnippet(missing), "\n"))))
	default:
		// (A link that keeps init from the hooks file is said by planEntries.)
		r.planEntries(f, e, note)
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

// planAgents plans the block in AGENTS.md: block is the tracker's or the loop's.
func (r *run) planAgents(block string) {
	f := r.open(r.at(agentsPath), shared)
	if r.err != nil {
		return
	}
	if f.bar != nil {
		r.report(r.at(agentsPath), ActionSkipped, f.bar.String()+byHand+block)
		return
	}
	out, dropped, err := addBlock(string(f.data), block)
	var fence *openFence
	switch {
	case errors.As(err, &fence):
		r.report(r.at(agentsPath), ActionSkipped, fmt.Sprintf("%s, so it was left as it is. Close the code block, then run `%s` again", err, r.command()))
		return
	case err != nil:
		fix := "Fix or delete those lines"
		if errors.Is(err, errBlocks) {
			fix = "Keep the markers around one block only: delete the other block, take the marker lines away from text of your own, or put an example of them into a fenced code block"
		}
		r.report(r.at(agentsPath), ActionSkipped, fmt.Sprintf("%s (%s and %s), so it was left as it is. %s, then run `%s` again",
			err, brand.MarkerBegin(), brand.MarkerEnd(), fix, r.command()))
		return
	}
	unchanged := f.exists && out == string(f.data)
	// Two ways the block can be in the file and still not reach a Codex session.
	note := ""
	if r.overridden(f, !unchanged) {
		note = "Codex reads " + r.at(agentsOverridePath) + " instead of " + r.at(agentsPath) + " in this directory, and init does not write there: the block reaches a Codex session only when it is put into that file by hand"
	}
	if blocks, _ := findBlocks(out); len(blocks) > 0 && blocks[0].end > codexDocBudget {
		note = joinNotes(note, "the block sits beyond the first 32 KiB of "+r.at(agentsPath)+", where Codex stops reading project instructions; move it, markers included, towards the top")
	}
	if unchanged {
		r.report(r.at(agentsPath), ActionUnchanged, note)
		return
	}
	if dropped > 0 {
		// Nothing is taken out of this file without a word, not even a repetition.
		note = joinNotes(fmt.Sprintf("the file held the block %d times, word for word; the first was kept and the rest taken out", dropped+1), note)
	}
	r.write(f, []byte(out), note)
}

// overridden reports whether a Codex session reads another file than the one the block
// is in: AGENTS.override.md wins over AGENTS.md in a directory. When the two paths lead
// to one file, the block is in the file Codex reads, whichever name it goes by. writing
// says that this run rewrites the file with the block: two names of a hard-linked file
// are two files after that, and the one Codex reads is then the one without the block.
func (r *run) overridden(f file, writing bool) bool {
	if !r.there(r.at(agentsOverridePath)) {
		return false
	}
	real, err := r.resolve(r.at(agentsOverridePath))
	if err != nil {
		return true
	}
	if real == f.real {
		return false
	}
	// Two spellings can be one file, on a file system that ignores case.
	read, errA := r.root.Lstat(native(real))
	held, errB := r.root.Lstat(native(f.real))
	if errA != nil || errB != nil || !os.SameFile(read, held) {
		return true
	}
	return writing && names(r.root, native(f.real), held) > 1 && r.twoNames(real, f.real)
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
	if r.set[Claude] && !r.opts.NoAllow && !defaultDataDir(base, brand.DataDirName()) && !r.coversFormer(base, project) {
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
	f := r.consult(p, owned)
	switch {
	case r.err != nil:
	case f.large:
		r.report(p, ActionSkipped, unread()+", so it was left where it is. It is not the file init writes there; delete it by hand if it is not wanted")
	case f.other != "":
		r.report(p, ActionUnchanged, notAFile(f.other))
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
	f := r.consult(p, shared)
	if r.err != nil {
		return
	}
	if f.large {
		r.report(p, ActionSkipped, unread()+", so it was left as it is. If it names the hooks or the allow entries, take them out by hand")
		return
	}
	if f.other != "" {
		r.report(p, ActionUnchanged, notAFile(f.other))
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
		if p != claudeSettingsPath { // in settings of one's own a wider rule is one's own choice
			return ""
		}
		return joinNotes(widerNote(settings, ""), sortNote(settings))
	}
	k := r.known()
	out, removed, emptied, err := removeEntries(f.data, k)
	var found *leftError
	switch {
	case errors.As(err, &found), err != nil && namesEntries(f.data, k):
		// The entries are there and stay: found and not to be taken out safely, or
		// spelt in a file that cannot be read.
		r.report(p, ActionSkipped, describe(err)+", so it was left as it is. It still names the hooks or the allow entries: take them out by hand")
	case err != nil || !removed:
		r.report(p, ActionUnchanged, left(f.data))
	case emptied && !f.linked && !slices.Contains(r.bare, p):
		r.delete(f, "")
	default:
		r.write(f, out, left(out))
	}
}

// planRemoveInlineHooks tells the person about hooks of ours that live in the Codex
// config file. That file is not edited: there is no way to change TOML in place without
// reflowing it, and a config file Codex cannot parse stops it from starting.
func (r *run) planRemoveInlineHooks() {
	f := r.consult(r.at(codexConfigPath), shared)
	if f.large {
		r.report(r.at(codexConfigPath), ActionSkipped, unread()+", and this file is not edited. If it defines hooks that run `"+brand.Cmd("hook")+"`, take those tables out by hand")
		return
	}
	if r.err != nil || !f.exists {
		return
	}
	cfg := readCodexConfig(f.data)
	switch {
	case cfg.anyOurs:
		r.report(r.at(codexConfigPath), ActionSkipped, "it defines the hooks itself, and this file is not edited. Take the hook tables that run `"+brand.Cmd("hook")+"` out by hand")
	case cfg.err != nil && namesEntries(f.data, known{commands: everything().commands}):
		// Not readable, so nothing says whether the hooks count; but they are spelt there.
		r.report(r.at(codexConfigPath), ActionSkipped, "it could not be read as TOML and names the hooks, and this file is not edited. Take the hook tables that run `"+brand.Cmd("hook")+"` out by hand")
	}
}

// planRemoveAgents plans taking the block out of AGENTS.md. A file that held nothing
// else is deleted, unless the path is a link to a file of someone's.
func (r *run) planRemoveAgents() {
	f := r.consult(r.at(agentsPath), shared)
	if r.err != nil {
		return
	}
	if f.large {
		r.report(r.at(agentsPath), ActionSkipped, unread()+", so it was left as it is. If it holds the block, take it out by hand")
		return
	}
	if f.other != "" {
		r.report(r.at(agentsPath), ActionUnchanged, notAFile(f.other))
		return
	}
	if f.bar != nil {
		r.report(r.at(agentsPath), ActionSkipped, f.bar.String()+notThrough)
		return
	}
	if !f.exists {
		r.report(r.at(agentsPath), ActionUnchanged, "")
		return
	}
	out, err := removeBlocks(string(f.data))
	var fence *openFence
	switch {
	case errors.As(err, &fence):
		// An example of the markers, or init's block below a fence that was left open.
		r.report(r.at(agentsPath), ActionSkipped, fmt.Sprintf("%s, so it was left as it is. If what stands between them is the block and not an example of yours, take it out by hand",
			err))
	case err != nil:
		r.report(r.at(agentsPath), ActionSkipped, fmt.Sprintf("%s (%s and %s), so it was left as it is. Take the block out by hand",
			err, brand.MarkerBegin(), brand.MarkerEnd()))
	case out == string(f.data):
		r.report(r.at(agentsPath), ActionUnchanged, "")
	case blank(out) && !f.linked:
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
	f := r.consult(r.actions[0].Path, owned)
	if r.err != nil {
		return "", false
	}
	action := &r.actions[0]
	switch {
	case f.large:
		action.Action, action.Note = ActionSkipped, unread()+", so it was left where it is. It is not a project file as init writes one; delete it by hand if it is not wanted"
		return "", false
	case f.other != "":
		action.Action, action.Note = ActionUnchanged, notAFile(f.other)
		return "", false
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
	// inUse are the harnesses outside this run that are set up here; unsure, the paths
	// that could not be read to tell.
	var inUse, unsure []string
	for _, h := range allHarnesses {
		if r.set[h] {
			continue
		}
		found, unread := r.installed(h)
		if found {
			inUse = append(inUse, h.title())
		}
		unsure = append(unsure, unread...)
	}
	if !r.projectOnly && len(inUse) > 0 {
		action.Action = ActionUnchanged
		action.Note = "kept: the " + inUse[0] + " setup in this repository still uses it"
		return project, false
	}
	if !r.projectOnly && len(unsure) > 0 {
		// Rather kept than taken from a harness that may use it.
		action.Action = ActionUnchanged
		action.Note = fmt.Sprintf("kept: %s could not be looked into, so this run cannot tell whether a setup outside it still uses the project file; `%s` removes the file all the same",
			listed(unsure), brand.Cmd("init", "--remove", "--only", string(ProjectOnly)))
		return project, false
	}
	action.Action = ActionRemoved
	if len(inUse) > 0 {
		action.Note = fmt.Sprintf("the %s setup is still in this repository and finds no project now; `%s` takes it out",
			strings.Join(inUse, " and the "), brand.Cmd("init", "--remove"))
	}
	if f.names > 1 {
		action.Note = joinNotes(otherNameStays, action.Note)
	}
	r.changes = append(r.changes, change{path: f.path, existed: true, old: f.data, mode: f.mode, remove: true, names: f.names})
	return project, true
}

// installed reports whether anything of a harness's setup is in the repository. The
// harness is not one of this run's, and the install that this run undoes may never have
// looked at its paths, so nothing that stands there stops the run: a path that cannot be
// read to tell comes back in unsure.
func (r *run) installed(h Harness) (found bool, unsure []string) {
	// holds reads a settings file for entries of init's.
	holds := func(p string) bool {
		f, err := r.peek(p, shared)
		if err != nil || f.large {
			unsure = append(unsure, p)
			return false
		}
		return f.exists && holdsEntries(f.data, everything())
	}
	if h == Claude {
		found = r.there(claudeSkillPath()) || r.there(formerClaudeSkillPath()) || holds(claudeSettingsPath)
		return found, unsure
	}
	if r.there(codexSkillPath()) || r.there(codexRulesPath()) || r.there(formerCodexSkillPath()) || r.there(formerCodexRulesPath()) || holds(codexHooksPath) {
		return true, unsure
	}
	f, err := r.peek(agentsPath, shared)
	switch {
	case err != nil || f.large:
		return false, append(unsure, agentsPath)
	case !f.exists:
		return false, unsure
	}
	blocks, err := findBlocks(string(f.data))
	return err != nil || len(blocks) > 0, unsure
}

// apply carries the plan out: prepare every file, create the store directory, then make
// the files visible. Whatever fails, the repository is left as it was.
func (r *run) apply() error {
	if r.err != nil {
		return r.err
	}
	t := &tx{root: r.root, changes: r.changes, stays: r.stays}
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
// user, on macOS or on Linux, under the name given: today's name makes the two places the
// sandbox entries name.
func defaultDataDir(dir, name string) bool {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return false
	}
	at := physical(dir)
	for _, parts := range dataDirParents {
		if physical(filepath.Join(home, filepath.Join(parts...), name)) == at {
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
	for _, part := range strings.Split(p, "/") {
		if part == ".claude" || part == ".codex" || part == ".agents" {
			return true
		}
	}
	return false
}

// fileFailure turns a failed file operation into the error a user sees. The class says
// who can do something about it: a conflict is the state of the repository or of its
// surroundings, which a person can change; anything else was not foreseen.
func (r *run) fileFailure(fe *fileError) *api.Error {
	spell := func(paths []string) string {
		names := make([]string, len(paths))
		for i, p := range paths {
			names[i] = shown(p)
		}
		return strings.Join(names, ", ")
	}
	state := "nothing was changed"
	if len(fe.parted) > 0 {
		// The bytes are back; the file is another one (fsops.go).
		state = "every file was put back as it was, but as a new file where it could not be kept aside, and these had another name as well (a hard link), which is a file of its own now: " + spell(fe.parted)
	}
	if len(fe.left) > 0 {
		state = "these files were changed before the failure and could not be put back: " + spell(fe.left)
	}
	// The path can be where a link leads, and so a name that the repository chose; and
	// what the system says about a failure may repeat it.
	why := plain(reason(fe.err))
	at := shown(fe.path)
	switch {
	case denied(fe.err) && guarded(fe.path) && fe.op != "read":
		return api.Errorf(api.CodeConflict,
			"cannot %s %s: %s. A harness sandbox protects .claude/, .codex/ and .agents/ from the commands an agent runs; %s",
			fe.op, at, why, state).
			Hint("ask a person to run `%s` in a normal terminal, outside the agent session", r.command())
	case errors.Is(fe.err, errLinked) || strings.Contains(why, "path escapes"):
		// Planning leaves alone every path that has a link on it, so a link met while
		// writing was put there after the plan was made.
		return api.Errorf(api.CodeConflict, "cannot %s %s: %s; %s", fe.op, at, why, state).
			Hint("the repository changed while `%s` was running: run it again once nothing else is writing there", r.command())
	case denied(fe.err):
		able := "writable"
		if fe.op == "read" {
			able = "readable"
		}
		return api.Errorf(api.CodeConflict, "cannot %s %s: %s; %s", fe.op, at, why, state).
			Hint("make %s %s, then run `%s` again", at, able, r.command())
	case inTheWay(fe.err):
		return api.Errorf(api.CodeConflict, "cannot %s %s: %s; %s", fe.op, at, why, state).
			Hint("a file belongs at %s: move what is on that path out of the way, then run `%s` again", at, r.command())
	}
	return api.Errorf(api.CodeInternal, "cannot %s %s: %s; %s", fe.op, at, why, state).
		Hint("run `%s` again; a run that fails leaves the repository as it was", r.command())
}

func (r *run) storeDirFailure(dir string, err error) *api.Error {
	e := api.Errorf(api.CodeConflict, "cannot create the store directory %s: %s; nothing was changed", shown(dir), plain(reason(err)))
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
		what := "Only the project file was"
		if r.loop {
			what = "Only the project file and the rules file were"
		}
		next = append(next, fmt.Sprintf(
			what+" set up. The hooks and the skill come from the plugin, which each person installs for themselves; `%s` without --only writes them into the repository instead.",
			brand.Cmd("init")))
	}
	if r.set[Claude] {
		what := "The hooks and the allow rules take effect only after that."
		switch {
		case r.allowLeft:
			what = "The hooks, and the allow rules that an earlier run left in " + claudeSettingsPath + ", take effect only after that."
		case r.opts.NoAllow:
			what = "The hooks take effect only after that."
		}
		next = append(next, "Claude Code: start it in this directory and accept the prompt to trust the folder. "+what)
	}
	if r.set[Codex] {
		count := "two"
		if r.loop {
			count = "four"
		}
		next = append(next, fmt.Sprintf(
			"Codex: trust the project, then review the %s hooks with /hooks. Until then they do not run, and the block in %s asks a session to run `%s` itself.",
			count, agentsPath, brand.Cmd("prime")))
	}
	switch {
	case r.loop && r.sortAllowed:
		// The repository's own settings allow it already, for everybody: saying that it
		// asks would be false. The file's note names the rule; this says what to do.
		next = append(next, fmt.Sprintf(
			"`%s` runs without a prompt for everyone who opens this repository: %s allows it, though init writes no such rule. Sending an item home can put it where others read it, such as on GitHub, so the rule belongs in settings of your own: move it there.",
			brand.Cmd("sort"), claudeSettingsPath))
	case r.loop:
		// The one command of the loop that init does not pre-allow, and why; the way to
		// allow it is the person's own settings, never the repository's.
		step := fmt.Sprintf("`%s` asks before it runs: sending an item home can put it where others read it, such as on GitHub, so init does not allow it for everyone who opens this repository. What sends nothing runs without a prompt.",
			brand.Cmd("sort", "ID", "--send"))
		if r.set[Claude] {
			step += fmt.Sprintf(" To let your own Claude Code sessions sort without a prompt, add %q, and on Windows %q too, to permissions.allow in settings of your own (.claude/settings.local.json here, or your user settings).",
				allowRule("sort"), powerShellRules([]string{allowRule("sort")})[0])
		}
		next = append(next, step)
	}
	if r.loop {
		next = append(next, fmt.Sprintf(
			"What the project keeps can be tidied up from time to time: tell your agent \"groom this project every week\". It then prepares a proposal and changes nothing without your yes. Nothing is scheduled until you say so; `%s` says more.",
			brand.Cmd("groom", "--help")))
	}
	// What every session shows where the hooks run. On the loop the backlog state is not
	// there while the tracker is empty; the leftovers are, with nothing in the buffer too.
	shows := "backlog state"
	if r.loop {
		shows = "brief of leftovers"
	}
	if r.projectOnly {
		return next // the plugin's hooks start the program that came with it
	}
	next = append(next, fmt.Sprintf(
		"Hooks run with the PATH of the harness, not of this terminal. If a new session shows no %s, check that `%s` is on that PATH and restart the harness.",
		shows, brand.Name))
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
			project, brand.Cmd(append([]string{"init", "--project", project}, r.keepsTracker()...)...)))
		// A new repository gets the rules file unasked, so its person may not know it.
		if p := r.settledPath(brand.RulesFile(), brand.FormerRulesFile()); r.there(p) {
			next = append(next, fmt.Sprintf(
				"%s stays, since it holds this repository's own choices. Delete it by hand if nothing is to use it any more.", p))
		}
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
