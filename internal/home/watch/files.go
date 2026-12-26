package watch

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/ostrenkiy/bycatch/internal/home"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// Files watches files of the repository at Root that no home wrote. It
// implements home.Files.
type Files struct{ Root string }

// Trace implements home.Files.
func (f Files) Trace(file string) string { return Trace(f.Root, file, "") }

// Look implements home.Files.
func (f Files) Look(_ context.Context, traces []string) []home.Standing {
	return Look(f.Root, traces)
}

// Away implements home.Files. A text that is not in the file of the branch it was put on either was
// put there in other words, or taken out again: nobody can say then that it is missing here.
func (f Files) Away(s, file, noted string, says func(text string) bool) (branch string, away bool) {
	here, ok := project.CheckoutOf(f.Root)
	if !ok || here.Branch == "" {
		return "", false
	}
	state, text := readText(f.Root, file)
	if state == unreadable || state == present && says(string(text)) {
		return "", false
	}
	branch = strings.TrimPrefix(noted, headsPrefix)
	var t trace
	if json.Unmarshal([]byte(s), &t) == nil && t.In != nil {
		branch = strings.TrimPrefix(t.In.Branch, headsPrefix)
		if there, ok := project.CheckoutOf(t.Dir); ok && there.Branch == t.In.Branch {
			if state, text := readText(t.Dir, file); state == absent || state == present && !says(string(text)) {
				return "", false
			}
		}
	}
	return branch, branch != "" && branch != strings.TrimPrefix(here.Branch, headsPrefix)
}

const headsPrefix = "refs/heads/"
