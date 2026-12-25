package client

import (
	"context"
	"encoding/json"
	"os"
	"sync"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// Dispatcher is the core as a client sees it: one entry point that takes and returns
// JSON. *core.Hub implements it; tests put a fake behind it.
type Dispatcher interface {
	Dispatch(ctx context.Context, project, op string, meta api.Meta, args json.RawMessage) (json.RawMessage, error)
	Close() error
}

// Local runs operations in this process. Arguments and results still travel as JSON,
// on purpose: whatever works here is then known to serialise and works through a server
// as well.
type Local struct {
	d       Dispatcher
	project string
	meta    api.Meta

	// dataDir is the data directory the core was given. The project's own directory in
	// it, where the core keeps the store, is created before the first operation. Empty
	// when the caller owns that (a Dispatcher of its own).
	dataDir string
	once    sync.Once
	mkErr   error
}

// NewLocal returns a client that calls d for one project on behalf of meta.
func NewLocal(d Dispatcher, project string, meta api.Meta) *Local {
	return &Local{d: d, project: project, meta: meta}
}

// Call implements Client.
func (l *Local) Call(ctx context.Context, op string, args, result any) error {
	body, e := encodeRequest(op, l.meta, args)
	if e != nil {
		return e
	}
	// Decode what was encoded, so the core sees exactly what a server would receive.
	var req api.Request
	if err := json.Unmarshal(body, &req); err != nil {
		return api.Errorf(api.CodeInternal, "cannot re-read the request for %s: %v", op, err).
			Hint("this is a bug: report it with the command that caused it")
	}
	if err := l.prepare(); err != nil {
		return err
	}
	raw, err := l.d.Dispatch(ctx, l.project, op, req.Meta, req.Args)
	if err != nil {
		return api.AsError(err)
	}
	if e := decodeResult(op, raw, result); e != nil {
		return e
	}
	return nil
}

// prepare creates the directory of the project's store, <data dir>/<project>, and the
// data directory above it, the first time an operation runs. The core then opens the
// store file in it. Commands that never reach the core (help, version, a usage error)
// leave no trace on disk.
func (l *Local) prepare() error {
	if l.dataDir == "" {
		return nil
	}
	l.once.Do(func() {
		// A store holds a project's whole history: both directories are private to
		// the user. One that exists already keeps the mode it has.
		dir := project.StoreDir(l.dataDir, l.project)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			l.mkErr = api.Errorf(api.CodeInternal, "cannot create the directory of the store, %s: %v", dir, pathReason(err)).
				Hint("set %s to a directory that can be written", project.EnvDataDir)
		}
	})
	return l.mkErr
}

// Close implements Client.
func (l *Local) Close() error {
	if err := l.d.Close(); err != nil {
		return api.AsError(err)
	}
	return nil
}
