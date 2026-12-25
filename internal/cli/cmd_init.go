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
			f.Bool("loop", false, "")
			f.Bool("tracker", false, "")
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
       [--loop | --tracker] [--ask-first KINDS] [--remove]

Sets this repository up: {file}, the skill, a block in AGENTS.md, allow
rules, and the hooks. Claude Code gets three: session start, stop (asks
a session to sort its leftovers) and session end; Codex gets the same. A new one
gets the inbox ({rules}); one already set up keeps what it uses.
Looks at what the project uses and advises where each kind of item goes. The
person chooses, at a terminal or with these; run again to record a choice:

  --home KIND=HOME  {homes}
  --tasks HOME      the same for tasks and ideas; --decisions: decisions, facts
  --project NAME    name the backlog (default: the directory's, and four digits)
  --only WHAT       set up, or remove, only claude, codex or the project file
  --no-allow        leave out the entries that let {name} run without a prompt
  --join            attach to a backlog that other repositories here use; in a
                    submodule, to the one of the repository around it
  --loop, --tracker give one that uses the task tracker the inbox; or the other
  --ask-first KINDS a person says yes before these go home: task,idea; all; none
  --remove          take the setup out and detach; the store and its work stay
`

func runInit(c *Context) error {
	remove, join, tracker := c.Bool("remove"), c.Bool("join"), c.Bool("tracker")
	opts := setup.Options{
		Project: strings.TrimSpace(c.Str("project")),
		NoAllow: c.Bool("no-allow"),
		Loop:    c.Bool("loop"),
	}
	if err := c.Err(); err != nil {
		return err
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
		for _, name := range []string{"project", "no-allow", "join", "loop", "tracker", "home", "tasks", "decisions", "ask-first"} {
			if c.Has(name) {
				return api.Errorf(api.CodeUsage, "--%s means nothing with --remove", name).
					Hint("%s takes out whatever was set up, the allow entries included; --only limits it to one harness", brand.Cmd("init", "--remove"))
			}
		}
		return initRemove(c, opts)
	}
	if opts.Loop && tracker {
		return api.Errorf(api.CodeUsage, "--loop and --tracker exclude each other: a repository uses the inbox for leftovers or the task tracker").
			Hint("leave both out: a new repository gets the inbox, and one that is set up stays with what it uses")
	}
	return initInstall(c, opts, choices, join, tracker)
}

// initNew reports whether nothing in the directory says yet what the repository uses.
// The rules file says the inbox. The project file without it says the tracker, however
// the file came there: it is what every repository had before the inbox was the default,
// and running init once more must not switch one of them.
func initNew(dir string) bool {
	if rules.Exists(dir) {
		return false
	}
	_, err := os.Lstat(project.FileIn(dir))
	return os.IsNotExist(err)
}

// initInstall sets the directory up and then makes sure its backlog can be opened.
// join is the person's word that a backlog which belongs to other repositories is this
// one's as well; tracker, that a new repository is to have the tracker.
func initInstall(c *Context, opts setup.Options, choices []rules.Choice, join, tracker bool) error {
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
	if tracker && rules.Exists(c.Dir) {
		return api.Errorf(api.CodeConflict, "this repository uses the inbox for leftovers: %s is there, and init never takes it out", brand.RulesFile()).
			Hint("to go over to the tracker, sort what is in the buffer (`%s` lists it), delete %s by hand and run `%s` again",
				brand.Cmd("sort"), brand.RulesFile(), brand.Cmd("init", "--tracker"))
	}
	fresh := initNew(c.Dir)
	was := initWas(c)
	if fresh && opts.Project == "" && was != nil && was.Derived && was.Copy == "" && initSameDir(was.Root, c.Dir) {
		opts.Project = was.Project // its notes are there already
	}
	if fresh && !tracker {
		opts.Loop = true
	}
	opts.Root = c.Dir
	var report advise.Report
	if opts.Loop || rules.Exists(c.Dir) {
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
	} else if len(choices) > 0 || c.Has("ask-first") {
		return api.Errorf(api.CodeUsage, "where things go, and who is asked first, is for the inbox for leftovers, and this repository is to have the task tracker").
			Hint("%s gives it the inbox", brand.Cmd("init", "--loop"))
	}
	if initRecordOnly(c, choices) {
		res, err := setup.RecordHomes(opts)
		if err != nil {
			return err
		}
		res.Homes = initHomesResult(c, choices, report)
		res.Next = append(append(res.Next, initReady(c, choices)...), initAskHint(c, opts)...)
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
		// A backlog this repository was not let into is not opened: that would be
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
			"%s is set to %q in this environment and takes precedence over %s: commands run here use that backlog, not %q, until it is unset. Inside a git repository they are refused unless that backlog is attached to the repository as well; this run attached %q only.",
			project.EnvProject, name, brand.ProjectFile(), res.Project, res.Project))
	}

	// Whoever did not ask for the tracker is told that this is what the repository has.
	switch {
	case tracker || opts.Loop || rules.Exists(c.Dir):
	default:
		res.Next = append(res.Next, fmt.Sprintf(
			"This repository uses the task tracker, and that was not changed. `%s` gives it the inbox for leftovers instead.", brand.Cmd("init", "--loop")))
	}

	if rules.Exists(c.Dir) {
		if now := initWas(c); now != nil && now.People != "" {
			res.Next = append(res.Next, fmt.Sprintf("The inbox of this repository is in your account at %s.", now.People))
		} else if pre.Server != "" {
			res.Next = append(res.Next, fmt.Sprintf(
				"The inbox of this repository is on the server that %s names. Whoever runs that server has to share it: `%s`.",
				project.EnvServer, brand.Cmd("serve", "--inbox")))
		}
		res.Homes = initHomesResult(c, choices, report)
		res.Next = append(append(res.Next, initReady(c, choices)...), initAskHint(c, opts)...)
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
				Note: fmt.Sprintf("backlog %s on this server %s", res.Project, kept)})
		case dataDir != "":
			// Only a store that is there is reported: a backlog that was never used on
			// this machine has left nothing behind.
			path := project.StorePath(dataDir, res.Project)
			if _, err := os.Stat(path); err == nil {
				res.Actions = append(res.Actions, api.InitAction{Path: path, Action: setup.ActionUnchanged,
					Note: fmt.Sprintf("the store of backlog %s %s", res.Project, kept)})
			}
		}
	}
	if err := initPrint(c, res); err != nil {
		return err
	}
	return detachErr
}

// initOuter finds the backlog of the repository around this one, for a repository without
// a project file of its own: a submodule, or a clone inside another working tree. res names
// that backlog and the top of this repository. cfg is nil when there is none.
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

// initJoinOuter attaches a repository that lies inside another one to that one's backlog
// and writes nothing into it. It is how a wanted submodule gets in. done is false when this
// is no such repository, or when the flags say that it is to be set up by itself.
func initJoinOuter(c *Context) (done bool, err error) {
	for _, name := range []string{"project", "only", "no-allow", "loop", "tracker", "home", "tasks", "decisions", "ask-first"} {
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
	// Whose backlog it is, is settled where the project file is, before others join.
	if attached, err := project.IsAttached(cfg.DataDir, cfg.Project, outer); err != nil {
		return true, err
	} else if !attached {
		return true, api.Errorf(api.CodeRefused, "the repository around this one is not attached to backlog %s itself", cfg.Project).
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

// initAttach puts the repository on the record of its backlog's local store: from then
// on the commands and hooks run in it, in any of its worktrees, may use the backlog
// (project.Admit). This is the step that takes a person. The everyday commands are let
// through only where it has been taken, and init is not among the commands a harness
// is set up to run without asking.
//
// A backlog whose record names other repositories is joined only with --join. Without
// it init says whose the backlog is and attaches nothing: the name is committed and
// public, so a repository that someone else wrote can have taken it on this machine
// first, and the refusal of the everyday commands does not say where the other
// repositories are. This is where a person sees them before deciding.
//
// With a server the record is the same, and stays on this machine: whoever holds the server's
// token is let in there, so this is the one place that asks.
func initAttach(c *Context, res api.InitResult, join bool) (*api.InitAction, error) {
	if res.Project == "" {
		return nil, nil // the project file was skipped: no backlog is known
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
		act.Note = "this repository could not be attached to backlog " + cfg.Project + ": " + readPlain(e.Message)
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
		act.Note = fmt.Sprintf("this repository is not the one that was attached to backlog %s at this path", cfg.Project)
		e := api.Errorf(api.CodeRefused, "the repository that was attached to backlog %s at %s was replaced by another one, which is attached only with --join", cfg.Project, flat(root)).
			Hint("if this is a new clone of that repository: `%s`", brand.Cmd("init", "--join")).
			Hint("if it is not, give this repository a backlog of its own: change the project line in %s by hand to a new name, then run `%s`",
				flat(filepath.Join(res.Root, brand.ProjectFile())), brand.Cmd("init"))
		return act, e
	}
	if len(before) > 0 && !attached && !join {
		owners := initOwners(before)
		act.Action = setup.ActionSkipped
		act.Note = fmt.Sprintf("this repository is not attached to backlog %s, which belongs to %s", cfg.Project, owners)
		e := api.Errorf(api.CodeRefused, "backlog %s on this machine belongs to %s, and this repository (%s) is attached to it only with --join", cfg.Project, owners, flat(root)).
			Hint("if this is another clone of a repository named there: `%s`", brand.Cmd("init", "--join")).
			Hint("if it is not, give this repository a backlog of its own: change the project line in %s by hand to a new name, then run `%s`",
				flat(filepath.Join(res.Root, brand.ProjectFile())), brand.Cmd("init"))
		return act, e
	}
	added, err := project.Attach(cfg.DataDir, cfg.Project, root)
	if err != nil {
		return fail(err)
	}
	act.Note = fmt.Sprintf("this repository (%s) is attached to backlog %s", flat(root), cfg.Project)
	if added {
		act.Action = setup.ActionCreated
		// Whoever attaches a clone should see what else the backlog belongs to: it is
		// how a repository that borrowed the name of another one's backlog shows.
		if len(before) > 0 {
			act.Note += "; the backlog already belonged to " + initOwners(before)
		}
	}
	return act, nil
}

// initAttachedShown is how many of the repositories a backlog already belonged to a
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
// then has no backlog any more, and is taken off the backlog's record.
func initFileGone(res api.InitResult) bool {
	for _, a := range res.Actions {
		if a.Path == brand.ProjectFile() {
			return a.Action == setup.ActionRemoved
		}
	}
	return false
}

// initDetach takes the repository off the record of its backlog's local store. A
// record that does not name it, or is not there, is not reported: the backlog was never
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
		act.Note = "this repository could not be detached from backlog " + res.Project + ": " + readPlain(e.Message)
		return act, &e
	case !removed:
		return nil, nil
	}
	act.Note = fmt.Sprintf("this repository (%s) is no longer attached to backlog %s", flat(root), res.Project)
	return act, nil
}

// initPlace checks that this directory is the place to set up, or to take a setup out
// of. init writes in the directory it runs in and nowhere above it, so:
//
//   - the home directory is refused, because .claude/ and .codex/ there are the user's
//     own settings, read by every session on the machine;
//   - a directory inside a repository that is already set up further up is refused,
//     because a second project file here would silently split the backlog for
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
			Hint("run `%s` in the repository that should get a backlog", command)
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
			"this directory belongs to the backlog that %s names, and `%s` works in the directory of the project file", project.FileIn(file), command).
			Hint("run `%s` in %s", command, file)
		if !removing {
			// The way out for a directory that is meant to stand apart, said second:
			// almost always the run above is what was wanted.
			e.Hint("to give this directory a backlog of its own instead, create %s here with the line project = \"NAME\" and run `%s` again", brand.ProjectFile(), command)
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
// reports on the backlog it has just set up, not on the one this shell happens to
// point at.
func initConfig(c *Context, root, name string) (*project.Config, error) {
	env := maps.Clone(c.Env)
	if env == nil {
		env = project.Env{}
	}
	env[project.EnvProject] = name
	return project.Load(env, root, c.app.host())
}

// initStore opens the backlog once, with the operation every session starts with. That
// creates the store on first use, proves that it can be reached, and tells whether the
// repository was attached to a backlog that already holds work.
func initStore(c *Context, res api.InitResult) (*api.InitAction, error) {
	cfg, err := initConfig(c, res.Root, res.Project)
	if err != nil {
		return nil, err
	}
	// initConfig names the project through the environment, to set this shell's own
	// choice aside. The store is still opened as the project file's: by the repository
	// initAttach has just put on the record, under the identity it used there.
	if cfg.File != "" && filepath.Dir(cfg.File) == filepath.Clean(res.Root) {
		cfg.FromEnv = false
	}
	act := &api.InitAction{Path: cfg.Server, Action: setup.ActionUnchanged}
	what := fmt.Sprintf("backlog %s on this server", cfg.Project)
	existed := true // a server's stores are the server's to create
	if cfg.Server == "" {
		act.Path = project.StorePath(cfg.DataDir, cfg.Project)
		what = "the store of backlog " + cfg.Project
		_, statErr := os.Stat(act.Path)
		existed = statErr == nil
	}

	var state api.PrimeResult
	cl, err := c.Client(cfg)
	if err == nil {
		err = cl.Call(c.Context(), api.OpPrime, api.PrimeArgs{}, &state)
	}
	if refused(err) && cfg.Server != "" && rules.Exists(cfg.Root) {
		return initInbox(c, cfg) // a server for several people has no tracker
	}
	if err != nil {
		return initUnopened(act, what, err)
	}

	q := state.Queue
	live := q.Ready + q.Active + q.Blocked + q.Waiting + q.Stuck + q.Goals + q.NoCriteria
	var holds []string
	if live > 0 {
		holds = append(holds, fmt.Sprintf("%s (%d ready)", plural(live, "live task", "live tasks"), q.Ready))
	}
	if state.QuestionsOpen > 0 {
		holds = append(holds, plural(state.QuestionsOpen, "open question", "open questions"))
	}
	switch {
	case len(holds) > 0:
		act.Note = what + " already holds work: " + strings.Join(holds, ", ")
	case existed:
		act.Note = what + " holds no live tasks and no open questions"
	default:
		act.Note = what + ", new and empty"
	}
	if !existed {
		act.Action = setup.ActionCreated
	}
	return act, nil
}

// initInbox is initStore for a server that has the inbox alone.
func initInbox(c *Context, cfg *project.Config) (*api.InitAction, error) {
	act := &api.InitAction{Path: cfg.Server, Action: setup.ActionUnchanged}
	what := fmt.Sprintf("inbox %s on this server", cfg.Project)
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
