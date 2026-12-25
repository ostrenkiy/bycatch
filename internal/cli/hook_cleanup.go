package cli

import (
	"path/filepath"

	"github.com/ostrenkiy/bycatch/internal/loop"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// The message of a clean-up is the last thing a person reads in a turn: they answer it. A question
// from the hook after it makes the agent write once more, and on a Mac it sent the seven changes
// again in its own words, in two of two runs. So the commands that print such a message leave a
// mark, and the end of that turn is silent.

const (
	cleanupShown = 1 // the session was given a message to send
	cleanupOver  = 0 // that turn has ended
)

// loopShown is the list of the sessions on this machine that put a clean-up to a person. It has the
// form of asked.log, with one of the two marks above in place of a size.
func loopShown(cfg *project.Config) loop.Asked {
	return loop.Asked{File: filepath.Join(project.StoreDir(cfg.DataDir, cfg.Project), "shown.log")}
}

// cleanupToPerson notes that this session got the message of a clean-up. Without the note the hook
// asks as after any other turn, so nothing depends on it.
func cleanupToPerson(c *Context) {
	if cfg, err := c.Config(); err == nil && cfg.DataDir != "" && cfg.Meta.Session != "" {
		loopShown(cfg).Add(cfg.Meta.Session, cleanupShown, c.Now())
	}
}

// cleanupEndsTurn reports whether the turn that ends now put a clean-up to the person, once.
func cleanupEndsTurn(c *Context, cfg *project.Config, session string) bool {
	if cfg.DataDir == "" {
		return false
	}
	shown := loopShown(cfg)
	_, mark, ok := shown.Last(session)
	return ok && mark == cleanupShown && shown.Add(session, cleanupOver, c.Now())
}

// notProposal leaves out the item of a prepared clean-up. The brief of the next session brings it
// up, and the run that prepared it has nobody to put it to.
func notProposal(entries []loop.Entry, ref string) []loop.Entry {
	out := []loop.Entry{}
	for _, e := range entries {
		if ref == "" || e.Ref != ref {
			out = append(out, e)
		}
	}
	return out
}
