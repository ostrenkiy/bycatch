package cli

import (
	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/inbox"
	"github.com/ostrenkiy/bycatch/internal/project"
)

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
