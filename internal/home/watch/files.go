package watch

import (
	"context"

	"github.com/ostrenkiy/bycatch/internal/home"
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
