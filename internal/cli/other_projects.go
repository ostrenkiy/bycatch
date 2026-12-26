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

// othersLine is the question, or nothing. It stands in the text that an agent reads right before the message that
// ends its turn. Given at the start of a session it was asked twice: in the answer, and in the message after the look back.
func othersLine(c *Context, cfg *project.Config) string {
	if !project.OnlyChosen(cfg.DataDir) || c.Env.Get(envCloud) != "" || c.Env.Get("CI") != "" {
		return ""
	}
	said := filepath.Join(cfg.DataDir, othersFile)
	if _, err := os.Lstat(said); !os.IsNotExist(err) {
		return ""
	}
	if loopTally(cfg).Read().Items < othersAfter {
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
	return fmt.Sprintf("- One question more, for this message alone: %[1]s works only in this project so far. Ask the person in one line and in your own words "+
		"whether they want it in their other projects too, and say what it does for them: it keeps what a session notices and nobody has done yet. It is the last number of the list and counts in the number above it, or it is the last line where nothing else waits. "+
		"If they say yes, %[2]s lists the projects to pick from, and %[3]s takes all, later ones too. "+
		"If they say no or nothing, leave it. This is no leftover: do not note it.\n",
		brand.Title, brand.Cmd("setup", "--projects"), brand.Cmd("setup", "--everywhere", "on"))
}
