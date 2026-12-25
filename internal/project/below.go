package project

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
)

// maxBelowEntries bounds how many names Below reads. A folder with more in it is no folder
// of repositories, and a hook has to be quick.
const maxBelowEntries = 1000

// Below returns the git repositories directly in dir that have a project file, by name. It is
// for the harness hooks alone: a session can start in the folder its repositories were cloned
// into, as a thread in Claude's cloud does. The hook has to be told to (--below): whoever
// wrote its command line says with it that the repositories in that folder are theirs.
//
// With all, one without a project file counts as well: on a computer that is set up as a whole.
//
// It looks only where no repository is around dir. Below a repository, others are what it
// brought along (a submodule, a clone under vendor/), and Admit says what holds for them. Links
// are not followed. What is found is a place to look and no more: whoever uses it asks
// MayUseBelow.
func Below(dir string, all bool) ([]string, error) {
	if _, inside, err := RepoAbove(dir); err != nil || inside {
		return nil, err
	}
	d, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	defer d.Close()
	entries, err := d.ReadDir(maxBelowEntries + 1)
	if err != nil && !errors.Is(err, io.EOF) || len(entries) > maxBelowEntries {
		return nil, err
	}
	var found []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		at := filepath.Join(dir, e.Name())
		if (all || exists(FileIn(at))) && exists(filepath.Join(at, gitName)) {
			found = append(found, at)
		}
	}
	sort.Strings(found)
	return found, nil
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// MayUseBelow reports whether a hook may use the project of a repository that Below found.
// The repository has to be let in already. Admit would attach the first one that comes with a
// new name, which is right for a command somebody ran in it, and wrong for a repository that
// merely lies there. A new machine in a cloud has no record: there the script that makes it
// says by their addresses which repositories are the person's own (Trust). With a server the
// error says what a person can do.
func MayUseBelow(cfg *Config) (bool, error) {
	if cfg.Server != "" {
		err := cfg.Allowed()
		return err == nil, err
	}
	if trusted(cfg.DataDir, cfg.Dir, cfg.Project) {
		return true, nil
	}
	root, err := RepoRoot(cfg.Root)
	if err != nil || cfg.DataDir == "" || cfg.Server != "" && !OwnDataDir(cfg.DataDir) {
		return false, err
	}
	return IsAttached(cfg.DataDir, cfg.Project, root)
}
