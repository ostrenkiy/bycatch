package cli

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/pflag"

	"github.com/ostrenkiy/bycatch/internal/advise"
	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/oldtracker"
	"github.com/ostrenkiy/bycatch/internal/project"
	"github.com/ostrenkiy/bycatch/internal/rules"
	"github.com/ostrenkiy/bycatch/internal/setup"
)

func init() {
	register(&Command{
		Name:    "init",
		Summary: "set a repository up: the inbox for leftovers, the skill, the hooks",
		Help:    initHelp,
		Flags: func(f *pflag.FlagSet) {
			f.String("project", "", "")
			f.String("only", "", "")
			f.Bool("no-allow", false, "")
			f.Bool("join", false, "")
			f.Bool("loop", false, "") // up to v0.6 the way to choose the inbox; now there is nothing else
			f.MarkHidden("loop")
			f.Bool("tracker", false, "")
			f.MarkHidden("tracker")
			f.StringArray("home", nil, "")
			f.String("tasks", "", "")
			f.String("decisions", "", "")
			f.String("ask-first", "", "")
			f.Bool("remove", false, "")
		},
		Run: runInit,
	})
}

const initHelp = `usage: {cmd} init [--home KIND=HOME]... [--tasks HOME] [--decisions HOME]
       [--project NAME] [--only claude|codex|project] [--no-allow] [--join]
       [--ask-first KINDS] [--remove]

Gives this repository an inbox: {file}, {rules} (the kinds
of note and where each goes), the skill, a block in AGENTS.md, allow rules, and
four hooks, the same for both: session start, a file (shows the old note that
fits), stop (asks to sort leftovers) and session end.
Looks at what the project uses and advises where each kind of item goes. The
person chooses, at a terminal or with these; run again to record a choice:

  --home KIND=HOME  {homes}
  --tasks HOME      the same for tasks and ideas; --decisions: decisions, facts
  --project NAME    name the inbox (default: the directory's, and four digits)
  --only WHAT       set up, or remove, only claude, codex or the project file
  --no-allow        leave out the entries that let {name} run without a prompt
  --join            attach to an inbox that other repositories here use; in a
                    submodule, to the one of the repository around it
  --ask-first KINDS a person says yes before these go home: task,idea; all; none
  --remove          take the setup out and detach; the store and its work stay
`

func runInit(c *Context) error {
	remove, join := c.Bool("remove"), c.Bool("join")
	opts := setup.Options{
		Project: strings.TrimSpace(c.Str("project")),
		NoAllow: c.Bool("no-allow"),
	}
	if err := c.Err(); err != nil {
		return err
	}
	if c.Bool("tracker") {
		return usagef("--tracker is gone, and the old task tracker with it").
			Hint("%s gives this repository the inbox", brand.Cmd("init"))
	}
	// A flag given with nothing in it is usually a shell variable that was never set.
	// Taking it as "not given" would quietly do something else than was asked.
	for _, name := range []string{"project", "only"} {
		if c.Has(name) && strings.TrimSpace(c.Str(name)) == "" {
			return api.Errorf(api.CodeUsage, "--%s is empty", name).
				Hint("give it a value, or leave the flag out")
		}
	}
	choices, err := initChoices(c)
	if err != nil {
		return err
	}
	if c.Has("only") {
		h, err := setup.ParseHarness(strings.TrimSpace(c.Str("only")))
		if err != nil {
			return err
		}
		opts.Harnesses = []setup.Harness{h}
	}

	if remove {
		for _, name := range []string{"project", "no-allow", "join", "home", "tasks", "decisions", "ask-first"} {
			if c.Has(name) {
				return api.Errorf(api.CodeUsage, "--%s means nothing with --remove", name).
					Hint("%s takes out whatever was set up, the allow entries included; --only limits it to one harness", brand.Cmd("init", "--remove"))
			}
		}
		return initRemove(c, opts)
	}
	return initInstall(c, opts, choices, join)
}

// initNew reports whether nothing in the directory says yet what the repository uses.
func initNew(dir string) bool {
	if rules.Exists(dir) {
		return false
	}
	_, err := os.Lstat(project.FileIn(dir))
	return os.IsNotExist(err)
}

// initInstall sets the directory up and then makes sure its inbox can be opened.
// join is the person's word that an inbox which belongs to other repositories is this
// one's as well.
func initInstall(c *Context, opts setup.Options, choices []rules.Choice, join bool) error {
	top, err := initPlace(c, false)
	if err != nil {
		return err
	}
	if join {
		if done, err := initJoinOuter(c); done || err != nil {
			return err
		}
	}
	// Whatever would make the first command after init fail (a variable with a bad
	// value, a project file that does not parse, no place for the store, a repository
	// that cannot be attached) is found before a byte is written. The project's name
	// is not known yet, so a stand-in takes its place.
	pre, err := initConfig(c, c.Dir, "precheck")
	if err != nil {
		return err
	}
	fresh := initNew(c.Dir)
	was := initWas(c)
	if fresh && opts.Project == "" && was != nil && was.Derived && was.Copy == "" && initSameDir(was.Root, c.Dir) {
		opts.Project = was.Project // its notes are there already
	}
	opts.Root = c.Dir
	var report advise.Report
	if opts.AskFirst, err = initAskFirst(c); err != nil {
		return err
	}
	var asked []string
	if choices, asked, report, err = initHomes(c, pre, choices); err != nil {
		return err
	}
	if opts.AskFirst == nil {
		opts.AskFirst = asked
	}
	opts.Homes = choices
	if initRecordOnly(c, choices) {
		res, err := setup.RecordHomes(opts)
		if err != nil {
			return err
		}
		res.Homes = initHomesResult(c, choices, report)
		res.Next = append(res.Next, initAskHint(c, opts)...)
		return initPrint(c, res)
	}
	if pre.Server == "" {
		// With a server (named by the environment) there is no local store, and nothing
		// of this machine's to create.
		opts.DataDir = pre.DataDir
		if _, err := project.RepoRoot(c.Dir); err != nil {
			return err
		}
	}

	res, err := setup.Install(opts)
	if err != nil {
		return err
	}

	attach, attachErr := initAttach(c, res, join)
	if attach != nil {
		res.Actions = append(res.Actions, *attach)
	}
	var store *api.InitAction
	var storeErr error
	if e, ok := attachErr.(*api.Error); !ok || e.Code != api.CodeRefused {
		// An inbox this repository was not let into is not opened: that would be
		// refused a second time, for the same reason.
		store, storeErr = initStore(c, res)
		if n, err := initRelease(c, was); err != nil {
			if storeErr == nil {
				storeErr = err
			}
		} else if n > 0 {
			res.Next = append(res.Next, plural(n, "note that waited is", "notes that waited are")+" in the inbox now.")
		}
	}
	if store != nil {
		res.Actions = append(res.Actions, *store)
	}
	if top != "" {
		res.Next = append(res.Next, fmt.Sprintf(
			"This directory is not the top of its git repository, which is %s. Claude Code reads .claude/settings.json only from the directory a session starts in. If the top was meant, run `%s` here and `%s` there.",
			top, brand.Cmd("init", "--remove"), brand.Cmd("init")))
	}
	if name := c.Env.Get(project.EnvProject); name != "" && name != res.Project {
		res.Next = append(res.Next, fmt.Sprintf(
			"%s is set to %q in this environment and takes precedence over %s: commands run here use that inbox, not %q, until it is unset. Inside a git repository they are refused unless that inbox is attached to the repository as well; this run attached %q only.",
			project.EnvProject, name, brand.ProjectFile(), res.Project, res.Project))
	}

	if rules.Exists(c.Dir) {
		if now := initWas(c); now != nil && now.People != "" {
			res.Next = append(res.Next, fmt.Sprintf("The inbox of this repository is in your account at %s.", now.People))
		} else if pre.Server != "" {
			res.Next = append(res.Next, fmt.Sprintf(
				"The inbox of this repository is on the server that %s names.", project.EnvServer))
		}
		res.Homes = initHomesResult(c, choices, report)
		res.Next = append(res.Next, initAskHint(c, opts)...)
	}
	if now := initWas(c); now != nil {
		if left, there := oldLeft(c.Context(), now); there {
			res.Next = append(res.Next, "About older work: "+oldHolds(left, true)+".")
		}
	}

	if err := initPrint(c, res); err != nil {
		return err
	}
	if attachErr != nil {
		return attachErr
	}
	return storeErr
}

// initWas is the project of this directory before init changes it, or nil.
func initWas(c *Context) *project.Config {
	env := maps.Clone(c.Env)
	delete(env, project.EnvProject)
	cfg, err := project.Load(env, c.Dir, c.app.host())
	if err != nil {
		return nil
	}
	return cfg
}

// initRelease puts the notes into the inbox that waited for somebody to let the repository in.
func initRelease(c *Context, was *project.Config) (int, error) {
	if was == nil || heldNotes(was) == 0 {
		return 0, nil
	}
	waits, err := heldDir(was)
	if err != nil {
		return 0, err
	}
	now := initWas(c)
	if now == nil {
		return 0, nil
	}
	return setupRelease(c, waits, now)
}

// initRemove takes the setup out and says where the work is that it leaves behind.
func initRemove(c *Context, opts setup.Options) error {
	if _, err := initPlace(c, true); err != nil {
		return err
	}
	if done, err := initLeaveOuter(c); done || err != nil {
		return err
	}
	opts.Root = c.Dir

	// Where the store is has to be worked out while the project file is still there.
	server, dataDir := c.Env.Get(project.EnvServer), ""
	if cfg, err := c.ConfigAt(c.Dir); err == nil {
		server, dataDir = cfg.Server, cfg.DataDir
	} else if server == "" {
		dataDir, _ = project.DataDir(c.Env, c.Dir)
	}

	res, err := setup.Remove(opts)
	if err != nil {
		return err
	}
	var detachErr error
	if res.Project != "" {
		if dataDir != "" && initFileGone(res) {
			var detach *api.InitAction
			if detach, detachErr = initDetach(res, dataDir); detach != nil {
				res.Actions = append(res.Actions, *detach)
			}
		}
		kept := "stays: --remove takes out the setup, never the work"
		switch {
		case server != "":
			res.Actions = append(res.Actions, api.InitAction{Path: server, Action: setup.ActionUnchanged,
				Note: fmt.Sprintf("inbox %s on this server %s", res.Project, kept)})
		case dataDir != "":
			// Only a store that is there is reported: an inbox that was never used on
			// this machine has left nothing behind.
			for _, left := range []struct{ path, what string }{
				{buffer.Path(project.StoreDir(dataDir, res.Project)), "inbox"},
				{oldtracker.Path(dataDir, res.Project), "file of the old task tracker"},
			} {
				if _, err := os.Stat(left.path); err == nil {
					res.Actions = append(res.Actions, api.InitAction{Path: left.path, Action: setup.ActionUnchanged,
						Note: fmt.Sprintf("the %s of %s %s", left.what, res.Project, kept)})
				}
			}
		}
	}
	if err := initPrint(c, res); err != nil {
		return err
	}
	return detachErr
}

// initOuter finds the inbox of the repository around this one, for a repository without
// a project file of its own: a submodule, or a clone inside another working tree. res names
// that inbox and the top of this repository. cfg is nil when there is none.
func initOuter(c *Context) (cfg *project.Config, res api.InitResult, err error) {
	env := maps.Clone(c.Env)
	delete(env, project.EnvProject) // the file decides here, as everywhere in init
	cfg, err = project.Load(env, c.Dir, c.app.host())
	if err != nil {
		return nil, res, nil // no project above, or one that init reports in its own way
	}
	if cfg.Derived {
		// On a computer that is set up, a repository inside another one has an inbox of its
		// own until it joins. The project file above is what this is about.
		loc, err := project.Find(env, c.Dir)
		if err != nil {
			return nil, res, nil
		}
		cfg.Derived, cfg.Copy = false, ""
		cfg.Project, cfg.Root, cfg.File = loc.Project, loc.Root, loc.File
	}
	if _, nested, err := project.Nested(cfg.File, cfg.Dir); err != nil || !nested {
		return nil, res, err
	}
	top := cfg.Dir
	for filepath.Dir(top) != top {
		if _, err := os.Lstat(filepath.Join(top, ".git")); err == nil {
			break
		}
		top = filepath.Dir(top)
	}
	return cfg, api.InitResult{Project: cfg.Project, Root: top}, nil
}

// initJoinOuter attaches a repository that lies inside another one to that one's inbox
// and writes nothing into it. It is how a wanted submodule gets in. done is false when this
// is no such repository, or when the flags say that it is to be set up by itself.
func initJoinOuter(c *Context) (done bool, err error) {
	for _, name := range []string{"project", "only", "no-allow", "home", "tasks", "decisions", "ask-first"} {
		if c.Has(name) {
			return false, nil
		}
	}
	cfg, res, err := initOuter(c)
	if cfg == nil || err != nil {
		return false, err
	}
	outer, err := project.RepoRoot(filepath.Dir(cfg.File))
	if err != nil {
		return true, err
	}
	// Whose inbox it is, is settled where the project file is, before others join.
	if attached, err := project.IsAttached(cfg.DataDir, cfg.Project, outer); err != nil {
		return true, err
	} else if !attached {
		return true, api.Errorf(api.CodeRefused, "the repository around this one is not attached to inbox %s itself", cfg.Project).
			Hint("run `%s` in %s first", brand.Cmd("init"), flat(filepath.Dir(cfg.File)))
	}
	attach, attachErr := initAttach(c, res, true)
	if attach != nil {
		res.Actions = append(res.Actions, *attach)
	}
	if err := initPrint(c, res); err != nil {
		return true, err
	}
	return true, attachErr
}

// initLeaveOuter undoes initJoinOuter.
func initLeaveOuter(c *Context) (done bool, err error) {
	cfg, res, err := initOuter(c)
	if cfg == nil || cfg.DataDir == "" || err != nil {
		return false, err
	}
	detach, detachErr := initDetach(res, cfg.DataDir)
	if detach == nil {
		return false, nil // it was never attached
	}
	res.Actions = append(res.Actions, *detach)
	if err := initPrint(c, res); err != nil {
		return true, err
	}
	return true, detachErr
}

// initAttach puts the repository on the record of its inbox's local store: from then
// on the commands and hooks run in it, in any of its worktrees, may use the inbox
// (project.Admit). This is the step that takes a person. The everyday commands are let
// through only where it has been taken, and init is not among the commands a harness
// is set up to run without asking.
//
// An inbox whose record names other repositories is joined only with --join. Without
// it init says whose the inbox is and attaches nothing: the name is committed and
// public, so a repository that someone else wrote can have taken it on this machine
// first, and the refusal of the everyday commands does not say where the other
// repositories are. This is where a person sees them before deciding.
//
// With a server the record is the same, and stays on this machine: whoever holds the server's
// token is let in there, so this is the one place that asks.
func initAttach(c *Context, res api.InitResult, join bool) (*api.InitAction, error) {
	if res.Project == "" {
		return nil, nil // the project file was skipped: no inbox is known
	}
	cfg, err := initConfig(c, res.Root, res.Project)
	if err != nil || cfg.DataDir == "" {
		// A configuration that does not resolve is initStore's to report.
		return nil, nil
	}
	act := &api.InitAction{Path: project.AttachedPath(cfg.DataDir, cfg.Project), Action: setup.ActionUnchanged}
	fail := func(err error) (*api.InitAction, error) {
		// A copy: the error belongs to whoever returned it.
		e := *api.AsError(err)
		e.Hints = append(append([]string(nil), e.Hints...), fmt.Sprintf(
			"the files are in place: once this is fixed, `%s` again attaches the repository and changes nothing else", brand.Cmd("init")))
		act.Action = setup.ActionSkipped
		act.Note = "this repository could not be attached to inbox " + cfg.Project + ": " + readPlain(e.Message)
		return act, &e
	}
	root, err := project.RepoRoot(res.Root)
	if err != nil {
		return fail(err)
	}
	before, err := project.Attached(cfg.DataDir, cfg.Project)
	if err != nil {
		return fail(err)
	}
	attached, err := project.IsAttached(cfg.DataDir, cfg.Project, root)
	if err != nil {
		return fail(err)
	}
	if !attached && !join && project.OnRecord(before, root) {
		// The path is on the record, for a repository that is not there any more.
		act.Action = setup.ActionSkipped
		act.Note = fmt.Sprintf("this repository is not the one that was attached to inbox %s at this path", cfg.Project)
		e := api.Errorf(api.CodeRefused, "the repository that was attached to inbox %s at %s was replaced by another one, which is attached only with --join", cfg.Project, flat(root)).
			Hint("if this is a new clone of that repository: `%s`", brand.Cmd("init", "--join")).
			Hint("if it is not, give this repository an inbox of its own: change the project line in %s by hand to a new name, then run `%s`",
				flat(filepath.Join(res.Root, brand.ProjectFile())), brand.Cmd("init"))
		return act, e
	}
	if len(before) > 0 && !attached && !join {
		owners := initOwners(before)
		act.Action = setup.ActionSkipped
		act.Note = fmt.Sprintf("this repository is not attached to inbox %s, which belongs to %s", cfg.Project, owners)
		e := api.Errorf(api.CodeRefused, "inbox %s on this machine belongs to %s, and this repository (%s) is attached to it only with --join", cfg.Project, owners, flat(root)).
			Hint("if this is another clone of a repository named there: `%s`", brand.Cmd("init", "--join")).
			Hint("if it is not, give this repository an inbox of its own: change the project line in %s by hand to a new name, then run `%s`",
				flat(filepath.Join(res.Root, brand.ProjectFile())), brand.Cmd("init"))
		return act, e
	}
	added, err := project.Attach(cfg.DataDir, cfg.Project, root)
	if err != nil {
		return fail(err)
	}
	act.Note = fmt.Sprintf("this repository (%s) is attached to inbox %s", flat(root), cfg.Project)
	if added {
		act.Action = setup.ActionCreated
		// Whoever attaches a clone should see what else the inbox belongs to: it is
		// how a repository that borrowed the name of another one's inbox shows.
		if len(before) > 0 {
			act.Note += "; the inbox already belonged to " + initOwners(before)
		}
	}
	return act, nil
}

// initAttachedShown is how many of the repositories an inbox already belonged to a
// note or a refusal names.
const initAttachedShown = 3

// initOwners lists the repositories on a record: the first few, and how many more.
func initOwners(roots []string) string {
	shown := make([]string, 0, initAttachedShown)
	for _, r := range roots[:min(len(roots), initAttachedShown)] {
		shown = append(shown, flat(r))
	}
	list := strings.Join(shown, ", ")
	if more := len(roots) - len(shown); more > 0 {
		list += fmt.Sprintf(" and %d more", more)
	}
	return list
}

// initFileGone reports whether a removal took the project file out: the repository
// then has no inbox any more, and is taken off the inbox's record.
func initFileGone(res api.InitResult) bool {
	for _, a := range res.Actions {
		if a.Path == brand.ProjectFile() {
			return a.Action == setup.ActionRemoved
		}
	}
	return false
}

// initDetach takes the repository off the record of its inbox's local store. A
// record that does not name it, or is not there, is not reported: the inbox was never
// this repository's on this machine.
func initDetach(res api.InitResult, dataDir string) (*api.InitAction, error) {
	act := &api.InitAction{Path: project.AttachedPath(dataDir, res.Project), Action: setup.ActionRemoved}
	root, err := project.RepoRoot(res.Root)
	var removed bool
	if err == nil {
		removed, err = project.Detach(dataDir, res.Project, root)
	}
	switch {
	case err != nil:
		e := *api.AsError(err)
		act.Action = setup.ActionSkipped
		act.Note = "this repository could not be detached from inbox " + res.Project + ": " + readPlain(e.Message)
		return act, &e
	case !removed:
		return nil, nil
	}
	act.Note = fmt.Sprintf("this repository (%s) is no longer attached to inbox %s", flat(root), res.Project)
	return act, nil
}

// initPlace checks that this directory is the place to set up, or to take a setup out
// of. init writes in the directory it runs in and nowhere above it, so:
//
//   - the home directory is refused, because .claude/ and .codex/ there are the user's
//     own settings, read by every session on the machine;
//   - a directory inside a repository that is already set up further up is refused,
//     because a second project file here would silently split the inbox for
//     everything below it.
//
// It returns the top of the enclosing git repository when that is another directory
// than this one, for a remark: the setup works in full only at the top.
func initPlace(c *Context, removing bool) (top string, err error) {
	dir := filepath.Clean(c.Dir)
	command := brand.Cmd("init")
	if removing {
		command = brand.Cmd("init", "--remove")
	}

	if !removing && initSameDir(dir, project.HomeDir(c.Env)) {
		return "", api.Errorf(api.CodeConflict,
			"%s is the home directory: .claude/ and .codex/ here hold the user's own settings, which every session on this machine reads, and `%s` writes project files only", dir, command).
			Hint("run `%s` in the repository that should get an inbox", command)
	}

	// The nearest project file and the nearest repository top, looking upwards.
	file, git := "", ""
	for d := dir; ; d = filepath.Dir(d) {
		if file == "" {
			if info, err := os.Stat(project.FileIn(d)); err == nil && !info.IsDir() {
				file = d
			}
		}
		if git == "" {
			// A directory in a plain checkout, a file in a worktree or a submodule.
			if _, err := os.Lstat(filepath.Join(d, ".git")); err == nil {
				git = d
			}
		}
		if (file != "" && git != "") || filepath.Dir(d) == d {
			break
		}
	}

	// Both are this directory or one above it, so the longer path is the deeper one.
	// A project file above the repository's top belongs to something that merely
	// contains this repository; one at the top or below it is this repository's own.
	if file != "" && file != dir && len(file) >= len(git) {
		e := api.Errorf(api.CodeConflict,
			"this directory belongs to the inbox that %s names, and `%s` works in the directory of the project file", project.FileIn(file), command).
			Hint("run `%s` in %s", command, file)
		if !removing {
			// The way out for a directory that is meant to stand apart, said second:
			// almost always the run above is what was wanted.
			e.Hint("to give this directory an inbox of its own instead, create %s here with the line project = \"NAME\" and run `%s` again", brand.ProjectFile(), command)
		}
		return "", e
	}
	if git != "" && git != dir && file != dir {
		return git, nil
	}
	return "", nil
}

// initSameDir reports whether two paths name one directory, however each is spelt.
func initSameDir(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	ia, errA := os.Stat(a)
	ib, errB := os.Stat(b)
	if errA == nil && errB == nil {
		return os.SameFile(ia, ib)
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

// initConfig resolves the configuration the repository's own project file gives, for
// one project name: the environment's choice of project is set aside, because init
// reports on the inbox it has just set up, not on the one this shell happens to
// point at.
func initConfig(c *Context, root, name string) (*project.Config, error) {
	env := maps.Clone(c.Env)
	if env == nil {
		env = project.Env{}
	}
	env[project.EnvProject] = name
	return project.Load(env, root, c.app.host())
}

// initStore looks into the inbox once. That proves that it can be reached, and tells whether the
// repository was attached to one that already holds notes. On this computer the first note makes the
// file.
func initStore(c *Context, res api.InitResult) (*api.InitAction, error) {
	cfg, err := initConfig(c, res.Root, res.Project)
	if err != nil {
		return nil, err
	}
	// initConfig names the project through the environment, to set this shell's own
	// choice aside. The inbox is still opened as the project file's: by the repository
	// initAttach has just put on the record, under the identity it used there.
	if cfg.File != "" && filepath.Dir(cfg.File) == filepath.Clean(res.Root) {
		cfg.FromEnv = false
	}
	act := &api.InitAction{Path: cfg.Server, Action: setup.ActionUnchanged}
	what := fmt.Sprintf("inbox %s on this server", cfg.Project)
	if cfg.Server == "" {
		act.Path, what = loopBufferPath(cfg), "the inbox of "+cfg.Project
	}
	b, err := c.loopBuffer(cfg)
	if err != nil {
		return initUnopened(act, what, err)
	}
	defer b.Close()
	items, err := b.List(c.Context())
	if err != nil {
		return initUnopened(act, what, err)
	}
	act.Note = what + " is empty"
	if len(items) > 0 {
		act.Note = what + " holds " + plural(len(items), "note", "notes")
	} else if _, err := os.Stat(act.Path); cfg.Server == "" && os.IsNotExist(err) {
		act.Note = what + ": the first note makes this file"
	}
	return act, nil
}

func initUnopened(act *api.InitAction, what string, err error) (*api.InitAction, error) {
	// A copy: the error belongs to whoever returned it.
	e := *api.AsError(err)
	e.Hints = append(append([]string(nil), e.Hints...), fmt.Sprintf(
		"the files are in place: once this is fixed, `%s` again checks the store and changes nothing else", brand.Cmd("init")))
	act.Action = setup.ActionSkipped
	act.Note = what + " could not be opened: " + readPlain(e.Message)
	return act, &e
}

// initPrint prints the result: each path with what was done to it, then what is left
// for a person.
func initPrint(c *Context, res api.InitResult) error {
	if c.JSON {
		return c.PrintJSON(res)
	}
	c.Printf("%s", initText(res))
	return nil
}

// initNextLabel opens the list of what init could not do itself.
const initNextLabel = "left for a person:"

// initActionWidth is the width of the first column: the longest action.
const initActionWidth = len(setup.ActionUnchanged)

// initText renders a result:
//
//	project myrepo-3fa9, root /home/ana/dev/myrepo
//	created    .bycatch.toml
//	unchanged  .claude/settings.json
//	skipped    .codex/hooks.json
//	           .codex/config.toml already defines hooks, ...
//	left for a person:
//	  - Commit the files above, ...
//
// A note is printed whole, under its path: for a skipped file it ends with the text to
// add by hand, which a person has to be able to copy. The last section is labelled for
// whom it is: an agent that ran init should hand these steps on, not take them.
func initText(res api.InitResult) string {
	var b strings.Builder
	head := "root " + res.Root
	if res.Project != "" {
		head = "project " + res.Project + ", " + head
	}
	b.WriteString(head + "\n")
	under := strings.Repeat(" ", initActionWidth+2)
	for _, a := range res.Actions {
		b.WriteString(padRight(a.Action, initActionWidth) + "  " + a.Path + "\n")
		b.WriteString(readIndent(a.Note, under))
	}
	if res.Homes != nil {
		b.WriteString(initHomesText(res.Homes))
	}
	if len(res.Next) > 0 {
		b.WriteString(initNextLabel + "\n")
		for _, step := range res.Next {
			b.WriteString("  - " + step + "\n")
		}
	}
	return b.String()
}
