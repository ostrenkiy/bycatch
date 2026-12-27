package cli

import (
	"slices"
	"strings"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/buffer"
)

// healthGone answers `health`, the check of a task list with a score, which was in the program up to
// v0.8 (docs/decisions/2026-12-26-the-health-check-is-removed.md). Skills that an older version wrote
// still name it, so it says what an agent does instead.
func healthGone() *api.Error {
	return api.Errorf(api.CodeUsage, "%s is gone: an agent reads the tasks and the code itself", brand.Cmd("health")).
		Hint("asked how healthy the tasks are: read all of them, open the code for each, and name what is done already, there twice, begun and left, or too vague to act on").
		Hint("%s says how to clean them up", brand.Cmd("groom"))
}

// nightGone answers `night`, which let an agent do small notes at night, up to v0.8
// (docs/decisions/2026-12-27-bycatch-becomes-small.md). A schedule in an agent app may still run it,
// with nobody there, so it says to stop.
func nightGone() *api.Error {
	return api.Errorf(api.CodeUsage, "%s is gone, and there is nothing to do: change nothing and stop here", brand.Cmd("night")).
		Hint("tell the person that the scheduled run can be deleted in their agent app")
}

// nightLeft is what a night shift of v0.8 or before left on an item: where its draft is, or why
// there is none. It stays in view until the item is settled.
func nightLeft(it buffer.Item) string {
	note := readPlain(it.Night.Note)
	switch {
	case note == "":
		return ""
	case it.Night.State == buffer.NightFailed:
		return "tried at night, not done: " + note
	}
	return "draft made at night: " + note
}

// digestGone answers `digest`, which counted a week and drew it, up to v0.8.
func digestGone() *api.Error {
	return api.Errorf(api.CodeUsage, "%s is gone, and so is its picture", brand.Cmd("digest")).
		Hint("%s says what waits now, and the history of the project says what was done", brand.Cmd("prime", "--overview"))
}

// homesTested reports whether `homes` is asked to test or to advise, as skills of v0.8 and before say.
func homesTested(args []string) bool {
	return slices.ContainsFunc(args, func(a string) bool {
		name, _, _ := strings.Cut(a, "=")
		return slices.Contains([]string{"--test", "--with", "--seen"}, name)
	})
}

func homesTestGone() *api.Error {
	return api.Errorf(api.CodeUsage, "the test of homes is gone, and so is the advice: a person says where their tasks live").
		Hint("ask them, and record the answer: %s, or %s in a repository with a rules file", brand.Cmd("setup", "--tasks", "HOME"), brand.Cmd("init", "--tasks", "HOME"))
}
