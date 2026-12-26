package cli

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// Somebody tried it in one project, and it is silent in all others, so nothing there reminds them that they
// could have it too. The one project it works in asks, a single time, once it has been of use
// (docs/decisions/2026-12-26-a-person-chooses-the-projects.md).

const (
	// othersFile says that the question was put. It lies in the data directory, under a name that no project can have.
	othersFile = project.AskedOthers
	// othersAfter is how many notes have to have gone home from the project first.
	othersAfter = 3
)

// othersLine is the question at the start of a session, or nothing.
func othersLine(c *Context, cfg *project.Config) string {
	if !project.OnlyChosen(cfg.DataDir) || c.Env.Get(envCloud) != "" || c.Env.Get("CI") != "" {
		return ""
	}
	said := filepath.Join(cfg.DataDir, othersFile)
	if _, err := os.Lstat(said); !os.IsNotExist(err) {
		return ""
	}
	n := loopTally(cfg).Read().Items
	if n < othersAfter {
		return ""
	}
	place, err := setupPlaces(c)
	if err != nil || len(setupChosen(c, place)) > 1 {
		return "" // whoever picked a second one knows how
	}
	if others, _ := setupWaiting(c, place); len(others) == 0 {
		return ""
	}
	// Kept first: where it cannot be kept, every session would ask.
	if os.WriteFile(said, nil, 0o600) != nil {
		return ""
	}
	return fmt.Sprintf("%[1]s works only in this project so far, and %[2]d notes have gone from here to where they belong. Ask the person in one line, after what they asked for, "+
		"whether they want it in their other projects too. It is asked this one time. If they say yes, %[3]s lists the projects to pick from, and %[4]s takes all, later ones too. "+
		"If they say no or nothing, leave it. This is no leftover: do not note it.\n",
		brand.Title, n, brand.Cmd("setup", "--projects"), brand.Cmd("setup", "--everywhere", "on"))
}
