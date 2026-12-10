// Package project answers the questions every command starts with: which backlog is
// this, where is its store or its server, and who is calling.
//
// Nothing here reads the process environment or the working directory by itself: both
// arrive as parameters, so the same code serves a command run in a shell, a harness hook
// that is told its directory on stdin, and tests that fake either.
package project

import (
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"github.com/ostrenkiy/tq/internal/api"
	"github.com/ostrenkiy/tq/internal/brand"
	"github.com/ostrenkiy/tq/internal/clock"
)

// The environment variables the tool reads. They are listed in one place so that the
// command line, the server and the test harness cannot disagree on a spelling.
var (
	EnvProject     = brand.Env("PROJECT")         // names the backlog, instead of the project file
	EnvDataDir     = brand.Env("DATA_DIR")        // where local stores live
	EnvServer      = brand.Env("SERVER")          // base URL of a server to use instead of the local store; the only place a server is named
	EnvToken       = brand.Env("TOKEN")           // bearer token sent to that server
	EnvClaimTTL    = brand.Env("CLAIM_TTL")       // how long a claim lasts without a write
	EnvWebhookURL  = brand.Env("WEBHOOK_URL")     // where the digest is pushed
	EnvActor       = brand.Env("ACTOR")           // identity: actor name
	EnvActorKind   = brand.Env("ACTOR_KIND")      // identity: person or agent
	EnvSession     = brand.Env("SESSION")         // identity: session id
	EnvClockFile   = brand.Env("TEST_CLOCK_FILE") // test seam: file holding unix seconds
	EnvServeTokens = brand.Env("SERVE_TOKENS")    // tokens the server accepts, comma separated
)

// DefaultClaimTTL is how long a claim lasts when nothing configures it. DECISIONS.md
// gives the reason for eight hours.
const DefaultClaimTTL = 8 * time.Hour

// Env is the environment as a lookup table. A variable set to the empty string counts
// as unset: exporting an empty value is how shells and harness wrappers switch a
// setting off.
type Env map[string]string

// EnvFrom builds an Env from "KEY=value" entries as os.Environ returns them. When a key
// repeats, the last entry wins, as it does for a process.
func EnvFrom(environ []string) Env {
	e := make(Env, len(environ))
	for _, kv := range environ {
		if k, v, ok := strings.Cut(kv, "="); ok && k != "" {
			e[k] = v
		}
	}
	return e
}

// Get returns the value of key, or "" when it is unset or empty.
func (e Env) Get(key string) string { return e[key] }

// Clock returns the clock the environment selects: the wall clock, or the file-backed
// test clock when the test seam names one.
func Clock(env Env) clock.Clock {
	if p := env.Get(EnvClockFile); p != "" {
		return clock.File(p)
	}
	return clock.System()
}

// Config is everything a command needs to know before it calls an operation.
type Config struct {
	Project    string        // the backlog's name
	Root       string        // where the project was found: the project file's directory, else the working directory
	File       string        // path of the project file; empty when only the environment named the project
	DataDir    string        // where local stores live; may be empty when a server is used
	Server     string        // base URL of a server, from the environment only; empty means the local store
	Token      string        // bearer token for Server; from the environment only
	ClaimTTL   time.Duration // how long a claim lasts without a write
	WebhookURL string        // where the digest is pushed; from the environment only
	Meta       api.Meta      // who is calling
}

// Load resolves the whole configuration for a command run in cwd.
func Load(env Env, cwd string, host Host) (*Config, error) {
	loc, err := Find(env, cwd)
	if err != nil {
		return nil, err
	}
	cfg := &Config{
		Project:    loc.Project,
		Root:       loc.Root,
		File:       loc.File,
		Token:      env.Get(EnvToken),
		WebhookURL: env.Get(EnvWebhookURL),
	}

	// Where requests and the token go is decided by the environment and by nothing
	// else. The project file is committed and may come from a repository the user does
	// not control, so it names the backlog and never a server (ReadFile refuses the key).
	if server := env.Get(EnvServer); server != "" {
		if cfg.Server, err = CleanServerURL(server, EnvServer); err != nil {
			return nil, err
		}
	}

	// A sandbox that talks to a server may have no home directory at all, so a data
	// directory that cannot be worked out only matters in local mode.
	cfg.DataDir, err = DataDir(env, cwd)
	if err != nil {
		if cfg.Server == "" {
			return nil, err
		}
		cfg.DataDir = ""
	}

	cfg.ClaimTTL = DefaultClaimTTL
	ttl, source := env.Get(EnvClaimTTL), EnvClaimTTL
	if ttl == "" {
		ttl, source = loc.ClaimTTL, "claim_ttl in "+loc.File
	}
	if ttl != "" {
		if cfg.ClaimTTL, err = ParseTTL(ttl, source); err != nil {
			return nil, err
		}
	}

	// The fallback session id is tied to the working tree, which is where the project
	// file is. When the environment alone names the project there is no tree to speak
	// of, and tying the id to whatever directory a command runs in would make one
	// person several sessions: the project's name stands in.
	anchor := cfg.Root
	if cfg.File == "" {
		anchor = "project:" + cfg.Project
	}
	if cfg.Meta, err = Identity(env, anchor, host); err != nil {
		return nil, err
	}
	return cfg, nil
}

// ParseTTL reads a claim lifetime. source says where the text came from (a flag, a
// variable, the project file) so the error can name it.
func ParseTTL(s, source string) (time.Duration, error) {
	d, err := ParseDuration(s)
	if err != nil {
		e := api.AsError(err)
		e.Message = source + ": " + e.Message
		return 0, e
	}
	// The TTL travels as whole seconds and zero means "not given", so anything shorter
	// than a second would silently turn into the default.
	if d < time.Second {
		return 0, api.Errorf(api.CodeUsage, "%s: a claim has to last at least one second, got %q", source, s).
			Hint("use a duration such as 30m, 8h or 3d")
	}
	return d.Truncate(time.Second), nil
}

// CleanServerURL checks a server address and returns it without a trailing slash.
// source says where the address came from so the error can name it.
func CleanServerURL(raw, source string) (string, error) {
	bad := func(why string) error {
		return api.Errorf(api.CodeUsage, "%s: %q is not a server address: %s", source, raw, why).
			Hint("write it as http://HOST:PORT or https://HOST, for example http://127.0.0.1:7878")
	}
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", bad("it does not parse as a URL")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", bad("it has to start with http:// or https://")
	}
	if u.Host == "" {
		return "", bad("it names no host")
	}
	if u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return "", bad("it may not carry a query, a fragment or credentials")
	}
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawPath = ""
	return u.String(), nil
}

// absolute makes path absolute against cwd without consulting the process's own
// working directory.
func absolute(cwd, path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Join(cwd, path)
}
