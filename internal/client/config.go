package client

import (
	"errors"
	"io/fs"

	"github.com/ostrenkiy/tq/internal/api"
	"github.com/ostrenkiy/tq/internal/clock"
	"github.com/ostrenkiy/tq/internal/core"
	"github.com/ostrenkiy/tq/internal/project"
	"github.com/ostrenkiy/tq/internal/store"
)

// Config says which backlog to work on, on whose behalf, and where it lives.
type Config struct {
	Project string
	Meta    api.Meta

	Server string // base URL of a server; empty means the local store
	Token  string // bearer token for Server

	DataDir string      // local mode: the data directory; the store is project.StorePath(DataDir, Project)
	Clock   clock.Clock // local mode: nil means the system clock
	Version string      // local mode: the binary's version, handed to the core
}

// New returns the client the configuration asks for: HTTP when a server is named,
// otherwise Local on the project's store under the data directory. Nothing is opened,
// created or sent until the first Call.
func New(cfg Config) (Client, error) {
	if !project.ValidName(cfg.Project) {
		return nil, api.Errorf(api.CodeUsage, "%q cannot name a project", cfg.Project).
			Hint("use 1 to 64 of a-z, 0-9, dot, dash and underscore, starting with a letter or digit")
	}
	if cfg.Server != "" {
		return NewHTTP(cfg.Server, cfg.Token, cfg.Project, cfg.Meta), nil
	}
	if cfg.DataDir == "" {
		return nil, api.Errorf(api.CodeUsage, "no data directory and no server to use").
			Hint("set %s to a directory, or %s to a server address", project.EnvDataDir, project.EnvServer)
	}
	hub := core.NewHub(core.Options{DataDir: cfg.DataDir, Clock: cfg.Clock, Version: cfg.Version})
	l := NewLocal(hub, cfg.Project, cfg.Meta)
	l.dataDir = cfg.DataDir
	return l, nil
}

// SchemaVersion is the store schema this binary reads and writes. The command line
// reports it without importing the store.
func SchemaVersion() int { return store.SchemaVersion }

// pathReason strips the path from a file error: the message around it names the file.
func pathReason(err error) error {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err
	}
	return err
}
