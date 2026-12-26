package cli

import (
	"fmt"

	"github.com/spf13/pflag"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/project"
	"github.com/ostrenkiy/bycatch/internal/server"
	"github.com/ostrenkiy/bycatch/internal/service"
)

func init() {
	register(&Command{
		Name:    "serve",
		Summary: "share the inboxes over HTTP, for sandboxes and small teams",
		Help:    serveHelp,
		Flags: func(f *pflag.FlagSet) {
			f.String("addr", server.DefaultAddr, "")
			f.String("token-file", "", "")
			f.String("data", "", "")
			// From when the server had a task tracker too. The command line of a server that updates
			// itself still has them, so they are taken and change nothing.
			for _, old := range []string{"inbox", "allow-query"} {
				f.Bool(old, false, "")
				f.MarkHidden(old)
			}
			f.String("accounts", "", "")
			f.String("invite", "", "")
			f.Bool("watcher-key", false, "")
			f.Bool("try", false, "")
		},
		Run: runServe,
	})
}

const serveHelp = `usage: {cmd} serve [--addr HOST:PORT] [--token-file FILE] [--data DIR]
       | --accounts FILE | --invite NAME | --watcher-key | --try

Shares the inbox of every project over HTTP until interrupted.
Clients set {env:SERVER} and {env:TOKEN}; {file} names none.

  --addr HOST:PORT   where to listen (default 127.0.0.1:7878; port 0 picks one)
  --token-file FILE  the accepted keys, one per line (# starts a comment)
  --data DIR         the data directory (default: the one of this user)
  --accounts FILE    a service for several people who sign in, with the settings
                     in FILE; --invite NAME lets somebody in, and --try tests a
                     new version on a COPY of DIR (docs/service.md)
  --watcher-key      print a new key for the watcher of that service, which has
                     an account of its own; the one before stops

A key is TOKEN, or NAME: TOKEN [PROJECT ...] to say whose it is and which
projects it opens (default: all). Keys also come from {env:SERVE_TOKENS},
comma separated. With none, one is generated and printed once on stderr.

When ready it prints "listening on http://HOST:PORT" (--json: {"listening":
"http://HOST:PORT"}). GET /healthz answers ok without a token. No TLS: put it
behind a reverse proxy or a tunnel, and have that send the Host header of the
address it listens on, not the name it was called by.
`

func runServe(c *Context) error {
	if err := c.Err(); err != nil {
		return err
	}
	dataDir := c.Str("data")
	if dataDir != "" {
		dataDir = c.Path(dataDir)
	} else {
		dir, err := project.DataDir(c.Env, c.Dir)
		if err != nil {
			// A server can be told where its inboxes are on its own command line as
			// well, where a path is taken against the directory it is started in.
			return api.AsError(err).Hint("or name the directory for this server alone: %s", brand.Cmd("serve", "--data", "DIR"))
		}
		dataDir = dir
	}

	switch {
	case c.Bool("try"):
		return serveTry(c, dataDir)
	case c.Str("invite") != "":
		return serveInvite(c, dataDir, c.Str("invite"))
	case c.Bool("watcher-key"):
		return serveWatcherKey(c, dataDir)
	case c.Str("accounts") != "":
		return serveAccounts(c, dataDir)
	}

	tokenFile := c.Str("token-file")
	if tokenFile != "" {
		tokenFile = c.Path(tokenFile)
	}
	keys, err := server.LoadTokens(c.Env.Get(project.EnvServeTokens), tokenFile)
	if err != nil {
		return err
	}
	if len(keys) == 0 {
		token, err := server.GenerateToken()
		if err != nil {
			return err
		}
		keys = []server.Key{{Token: token}}
		// Shown once and only here: it is never logged and cannot be asked for again.
		fmt.Fprintf(c.Stderr, "no token configured (%s or --token-file): generated one for this run\n", project.EnvServeTokens)
		fmt.Fprintf(c.Stderr, "clients send it as %s=%s\n", project.EnvToken, token)
	}

	updateKey := ""
	if file := c.Env.Get(project.EnvServeUpdateKey); file != "" {
		if updateKey, err = server.LoadUpdateKey(file); err != nil {
			return err
		}
	}

	var ready error
	err = server.Run(c.Context(), server.Config{
		Addr:      c.Str("addr"),
		DataDir:   dataDir,
		Keys:      keys,
		Clock:     c.app.clock(),
		Version:   Version,
		UpdateKey: updateKey,
		Ready: func(url string) {
			if c.JSON {
				ready = c.PrintJSON(struct {
					Listening string `json:"listening"`
				}{url})
			} else {
				c.Printf("listening on %s\n", url)
			}
			// Whoever started the server is waiting for this line.
			c.Flush()
		},
		Logf: func(format string, args ...any) {
			fmt.Fprintf(c.Stderr, "serve: "+format+"\n", args...)
		},
	})
	if err != nil {
		return api.AsError(err)
	}
	return ready
}

// serveAccounts is serve for several people (package service).
func serveAccounts(c *Context, dataDir string) error {
	for _, other := range []struct {
		name string
		set  bool
	}{{"--token-file", c.Str("token-file") != ""},
		{project.EnvServeTokens, c.Env.Get(project.EnvServeTokens) != ""}, {project.EnvServeUpdateKey, c.Env.Get(project.EnvServeUpdateKey) != ""}} {
		if other.set {
			return api.Errorf(api.CodeUsage, "a server with accounts takes no %s", other.name).
				Hint("each person gets their keys on the account page")
		}
	}
	cfg, err := service.Load(c.Path(c.Str("accounts")))
	if err != nil {
		return err
	}
	var ready error
	cfg.DataDir, cfg.ProgramsAddr, cfg.Clock = dataDir, c.Str("addr"), c.app.clock()
	cfg.Ready = func(programs, people string) {
		if c.JSON {
			ready = c.PrintJSON(struct {
				Listening string `json:"listening"`
				People    string `json:"people"`
			}{programs, people})
		} else {
			c.Printf("listening on %s\nand for people on %s\n", programs, people)
		}
		c.Flush()
	}
	cfg.Log = func(format string, args ...any) {
		fmt.Fprintf(c.Stderr, "serve: "+format+"\n", args...)
	}
	cfg.Version = Version
	if err := service.Run(c.Context(), cfg); err != nil {
		return api.AsError(err)
	}
	return ready
}

func serveInvite(c *Context, dataDir, name string) error {
	if err := service.Invite(c.Context(), dataDir, name); err != nil {
		return api.AsError(err)
	}
	if c.JSON {
		return c.PrintJSON(struct {
			Invited string `json:"invited"`
		}{name})
	}
	c.Printf("%s can sign in within 30 days\n", name)
	return nil
}

func serveWatcherKey(c *Context, dataDir string) error {
	key, err := service.WatcherKey(c.Context(), dataDir)
	if err != nil {
		return api.AsError(err)
	}
	if c.JSON {
		return c.PrintJSON(struct {
			Key string `json:"key"`
		}{key})
	}
	c.Printf("%s\n", key)
	return nil
}

func serveTry(c *Context, dataDir string) error {
	if c.Str("data") == "" {
		return api.Errorf(api.CodeUsage, "--try writes into the directory, so it takes no default").
			Hint("copy the data directory first, then: %s", brand.Cmd("serve", "--try", "--data", "COPY"))
	}
	t, err := service.Try(c.Context(), dataDir)
	if err != nil {
		return api.AsError(err)
	}
	if c.JSON {
		return c.PrintJSON(t)
	}
	c.Printf("everything opens: %d accounts, %d spaces, %d projects, %d notes\n", t.Accounts, t.Spaces, t.Projects, t.Notes)
	return nil
}
