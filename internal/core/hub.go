// Package core holds the operations and the eight fixed rules. It is the only code that
// changes a store, and it is the same code in local mode and in serve mode.
//
// The core never reads the environment, flags, the working directory or the wall clock:
// everything it needs arrives in Options, in api.Meta or in the operation's arguments.
package core

import (
	"context"
	"encoding/json"

	"github.com/ostrenkiy/tq/internal/api"
	"github.com/ostrenkiy/tq/internal/clock"
	"github.com/ostrenkiy/tq/internal/rank"
)

// Options configure a Hub.
type Options struct {
	DataDir string      // directory holding one <project>.db file per project
	Clock   clock.Clock // nil means the system clock
	Ranker  rank.Ranker // nil means the default lexical ranker
	Version string      // binary version, reported by the info operation
}

// Hub owns the stores of one data directory and runs operations against them.
// It is safe for concurrent use.
type Hub struct {
	opts Options
}

// NewHub returns a Hub. Stores are opened, and created, on first use.
func NewHub(opts Options) *Hub {
	if opts.Clock == nil {
		opts.Clock = clock.System()
	}
	return &Hub{opts: opts}
}

// Dispatch runs one operation against a project's store and returns its result as JSON.
// args is the JSON form of the operation's api.*Args type. A failure is always an
// *api.Error.
func (h *Hub) Dispatch(ctx context.Context, project, op string, meta api.Meta, args json.RawMessage) (json.RawMessage, error) {
	return nil, api.Errorf(api.CodeInternal, "operation %q is not implemented yet", op)
}

// Close closes every open store.
func (h *Hub) Close() error { return nil }
