package cli

import (
	"path/filepath"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/inbox"
	"github.com/ostrenkiy/bycatch/internal/project"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

// Which rules hold for a project. A rules file in the repository comes first: it is committed,
// so everybody who works there has the same. On a computer that is set up as a whole, a
// repository without files of ours has the rules its user gave it alone, else those of the
// computer. Both lie in the data directory, so no repository shows them.

// rulesDir returns the directory of the rules file that holds for a configuration, and whether
// it is a person's own. on is false where there is none: the project uses the tracker.
func rulesDir(cfg *project.Config) (dir string, personal, on bool) {
	switch {
	case rules.Exists(cfg.Root):
		return cfg.Root, false, true
	case !cfg.Derived:
		return "", false, false
	}
	own := project.StoreDir(cfg.DataDir, cfg.Project)
	if rules.Exists(own) {
		return own, true, true
	}
	return cfg.DataDir, true, true
}

// hasRules reports whether a project has an inbox and not the tracker.
func hasRules(cfg *project.Config) bool {
	_, _, on := rulesDir(cfg)
	return on
}

// rulesFor reads the rules of a project, or returns nil where it has none.
func rulesFor(cfg *project.Config) (*rules.Rules, error) {
	dir, personal, on := rulesDir(cfg)
	switch {
	case !on:
		return nil, nil
	case personal:
		return rules.LoadPersonal(dir, cfg.Root)
	}
	return rules.Load(dir)
}

// rulesFileName is what a message calls the rules file.
func rulesFileName(r *rules.Rules) string {
	if r.Personal {
		return flat(r.File)
	}
	return filepath.Base(r.File)
}

// noTracker is the error of a command of the task tracker in a repository that has an inbox and
// no files of ours.
func noTracker(cfg *project.Config) error {
	return api.Errorf(api.CodeNotFound, "this repository has an inbox and no task tracker of %s", brand.Title).
		Hint("%s lists what is in the inbox", brand.Cmd("sort")).
		Hint("a repository gets the tracker by itself: `%s` in %s", brand.Cmd("init", "--tracker"), flat(cfg.Root))
}

// refused reports whether an error says that nobody has let the repository in.
func refused(err error) bool {
	return err != nil && api.AsError(err).Code == api.CodeRefused
}

// heldDir is where the notes of a repository wait that nobody has let into the inbox yet. Each
// repository has a place of its own, so what a foreign one noted never gets in with others.
func heldDir(cfg *project.Config) (string, error) {
	root, err := cfg.Repository()
	if err != nil || root == "" || cfg.DataDir == "" {
		return "", err
	}
	return inbox.HeldDir(project.StoreDir(cfg.DataDir, cfg.Project), root), nil
}

// heldNotes is how many notes of a repository wait there.
func heldNotes(cfg *project.Config) int {
	dir, err := heldDir(cfg)
	if err != nil || dir == "" {
		return 0
	}
	return inbox.HeldNotes(dir)
}
