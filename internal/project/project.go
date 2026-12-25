// Package project answers the questions every command starts with: which backlog is
// this, where is its store or its server, who is calling, and whether the repository
// the command runs in is one the backlog belongs to (attach.go).
//
// Nothing here reads the process environment or the working directory by itself: both
// arrive as parameters, so the same code serves a command run in a shell, a harness hook
// that is told its directory on stdin, and tests that fake either.
package project

import (
	"path/filepath"
	"strings"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/clock"
)

// The environment variables the tool reads. They are listed in one place so that the
// command line, the server and the test harness cannot disagree on a spelling.
var (
	EnvProject     = brand.Env("PROJECT")         // names the backlog, instead of the project file
	EnvDataDir     = brand.Env("DATA_DIR")        // where local stores live: an absolute path
	EnvServer      = brand.Env("SERVER")          // base URL of a server to use instead of the local store; comes before the connection of `login`
	EnvToken       = brand.Env("TOKEN")           // bearer token sent to that server
	EnvClaimTTL    = brand.Env("CLAIM_TTL")       // how long a claim lasts without a write
	EnvWebhookURL  = brand.Env("WEBHOOK_URL")     // where the digest is pushed
	EnvActor       = brand.Env("ACTOR")           // identity: actor name
	EnvActorKind   = brand.Env("ACTOR_KIND")      // identity: person or agent
	EnvSession     = brand.Env("SESSION")         // identity: session id
	EnvClockFile   = brand.Env("TEST_CLOCK_FILE") // test seam: file holding unix seconds
	EnvServeTokens = brand.Env("SERVE_TOKENS")    // tokens the server accepts, comma separated

	EnvServeUpdateKey = brand.Env("SERVE_UPDATE_KEY_FILE") // file with the key that asks the server to update itself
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
//
// A variable of the former name counts where the one that replaced it is not set at all. An
// empty one is set: it switches the setting off, whatever the former one says.
func EnvFrom(environ []string) Env {
	e := make(Env, len(environ))
	for _, kv := range environ {
		if k, v, ok := strings.Cut(kv, "="); ok && k != "" {
			e[k] = v
		}
	}
	for k, v := range e {
		suffix, ok := strings.CutPrefix(k, brand.FormerEnvPrefix())
		if !ok || suffix == "" {
			continue
		}
		if _, set := e[brand.Env(suffix)]; !set {
			e[brand.Env(suffix)] = v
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
	Server     string        // base URL of a server, from the environment or the connection of this computer; empty means the local store
	Token      string        // bearer token for Server, from the same place as Server
	People     string        // where a person connected this computer to Server (login.go); empty when the environment named it
	ClaimTTL   time.Duration // how long a claim lasts without a write
	WebhookURL string        // where the digest is pushed; from the environment only
	Meta       api.Meta      // who is calling

	// FromEnv says that the environment named the project (EnvProject), not the project
	// file. A project that a file named is used only from a repository the backlog is
	// attached to (Admit); one that the environment named is held to the same inside a
	// git repository, and is the caller's own choice outside any (AdmitNamed).
	FromEnv bool

	// Derived says that neither names the project: the computer is set up as a whole, and
	// the repository has the inbox that is its own (derive.go). Root is then the top of the
	// working tree. Copy is the path of another repository on this computer that has the
	// inbox, where this one is a second copy of it that nobody has let in.
	Derived bool
	Copy    string

	// Dir is the working directory the configuration was resolved for.
	Dir string
}

// Load resolves the whole configuration for a command run in cwd.
func Load(env Env, cwd string, host Host) (*Config, error) {
	// A sandbox that talks to a server may have no home directory at all, so a data
	// directory that cannot be worked out only matters in local mode.
	dataDir, dataErr := DataDir(env, cwd)
	loc, err := Find(env, cwd)
	var own *derived
	if dataErr == nil && ComputerIsSetUp(dataDir) {
		if own, err = findDerived(dataDir, filepath.Clean(cwd), loc, err); err != nil {
			return nil, err
		}
	}
	if own != nil {
		loc, err = &Location{Project: own.name, Root: own.top}, nil
	}
	if err != nil {
		return nil, err
	}
	cfg := &Config{
		Project: loc.Project,
		Root:    loc.Root,
		File:    loc.File,
		FromEnv: loc.FromEnv,
		Dir:     filepath.Clean(cwd),
		// Blank space around the token is not the token: a line end that came along
		// from a file goes here, as it does around every other value.
		Token:      strings.TrimSpace(env.Get(EnvToken)),
		WebhookURL: env.Get(EnvWebhookURL),
	}
	if own != nil {
		cfg.Derived, cfg.Copy = true, own.copyOf
	}

	// Where requests and the token go is decided by the environment, or else by the
	// connection a person made for this computer (login.go). The project file is committed and may come from a repository the user does
	// not control, so it names the backlog and never a server (ReadFile refuses the key).
	if server := env.Get(EnvServer); server != "" {
		if cfg.Server, err = CleanServerURL(server, EnvServer); err != nil {
			return nil, err
		}
		if err := CheckServer(cfg.Server, cfg.Token != "", EnvServer); err != nil {
			return nil, err
		}
		// A token that cannot be sent is not found out from a request that fails.
		if err := CheckToken(cfg.Token, EnvToken); err != nil {
			return nil, err
		}
	}

	if dataErr != nil && cfg.Server == "" {
		return nil, dataErr
	}
	cfg.DataDir = dataDir
	if err := cfg.login(env); err != nil {
		return nil, err
	}

	cfg.ClaimTTL = DefaultClaimTTL
	ttl, source := env.Get(EnvClaimTTL), EnvClaimTTL
	if ttl == "" {
		ttl, source = loc.ClaimTTL, "claim_ttl in "+showPath(loc.File)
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
	if cfg.File == "" && !cfg.Derived {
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
