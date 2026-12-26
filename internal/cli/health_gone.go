package cli

import (
	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

// healthGone answers `health`, the check of a task list with a score, which was in the program up to
// v0.8 (docs/decisions/2026-12-26-the-health-check-is-removed.md). Skills that an older version wrote
// still name it, so it says what an agent does instead.
func healthGone() *api.Error {
	return api.Errorf(api.CodeUsage, "%s is gone: an agent reads the tasks and the code itself", brand.Cmd("health")).
		Hint("asked how healthy the tasks are: read all of them, open the code for each, and name what is done already, there twice, begun and left, or too vague to act on").
		Hint("%s says how to clean them up", brand.Cmd("groom"))
}
