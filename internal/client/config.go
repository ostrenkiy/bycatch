package client

import (
	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// Config says which project's inbox to work on, on whose behalf, and on which server.
type Config struct {
	Project string
	Meta    api.Meta

	Server string // base URL of the server
	Token  string // bearer token for Server
	People string // project.Config.People: where this computer was connected to Server
}

// New returns the client for a configuration. Nothing is sent until the first Call.
func New(cfg Config) (Client, error) {
	if !project.ValidName(cfg.Project) {
		return nil, api.Errorf(api.CodeUsage, "%q cannot name a project", cfg.Project).
			Hint("use 1 to 64 of a-z, 0-9, dot, dash and underscore, starting with a letter or digit")
	}
	if cfg.Server == "" {
		return nil, api.Errorf(api.CodeUsage, "no server to use").
			Hint("set %s to a server address", project.EnvServer)
	}
	h := NewHTTP(cfg.Server, cfg.Token, cfg.Project, cfg.Meta)
	h.people = cfg.People
	return h, nil
}
