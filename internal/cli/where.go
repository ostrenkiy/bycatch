package cli

import (
	"path/filepath"

	"github.com/ostrenkiy/bycatch/internal/project"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

// Which rules hold for a project. A rules file in the repository comes first: it is committed,
// so everybody who works there has the same. On a computer that is set up as a whole, a
// repository without files of ours has the rules its user gave it alone, else those of the
// computer. Both lie in the data directory, so no repository shows them. A repository with a project
// file and no rules is one that used the old task tracker: there it is the same, under the name in
// that file, and whether the repository may use that name is asked as ever (project.Allowed).

// rulesDir returns the directory of the rules file that holds for a configuration, and whether
// it is a person's own. on is false where there is none: the project has no inbox yet.
func rulesDir(cfg *project.Config) (dir string, personal, on bool) {
	switch {
	case rules.Exists(cfg.Root):
		return cfg.Root, false, true
	case !cfg.Derived && !(cfg.File != "" && project.ComputerIsSetUp(cfg.DataDir)):
		return "", false, false
	}
	own := project.StoreDir(cfg.DataDir, cfg.Project)
	if rules.Exists(own) {
		return own, true, true
	}
	return cfg.DataDir, true, true
}

// hasRules reports whether a project has an inbox.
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
