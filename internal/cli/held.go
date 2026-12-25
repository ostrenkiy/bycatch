package cli

import (
	"strings"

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

// setupRelease puts the notes into the inbox that waited for the repository to be let in.
// waits is where they lie, by the project that the repository had before.
func setupRelease(c *Context, waits string, cfg *project.Config) (int, error) {
	if waits == "" || inbox.HeldNotes(waits) == 0 {
		return 0, nil
	}
	l, err := c.LoopAt(cfg)
	if err != nil || l == nil {
		return 0, err
	}
	n, err := inbox.Release(c.Context(), waits, l.Buffer)
	if err != nil {
		e := api.AsError(err)
		return n, api.Errorf(e.Code, "the repository is let in, but %s could not go into the inbox yet: %s",
			plural(inbox.HeldNotes(waits), "note that waited", "notes that waited"), strings.TrimSpace(readPlain(e.Message))).
			Hint("nothing is lost: run `%s` again later", project.LetInCommand())
	}
	return n, nil
}
