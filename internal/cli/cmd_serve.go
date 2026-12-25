package cli

import (
	"fmt"

	"github.com/spf13/pflag"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/project"
	"github.com/ostrenkiy/bycatch/internal/server"
)

func init() {
	register(&Command{
		Name:    "serve",
		Summary: "the same operations over HTTP, for sandboxes and small teams",
		Help:    serveHelp,
		Flags: func(f *pflag.FlagSet) {
			f.String("addr", server.DefaultAddr, "")
			f.String("token-file", "", "")
			f.String("data", "", "")
			f.Bool("allow-query", false, "")
			f.Bool("inbox", false, "")
		},
		Run: runServe,
	})
}

const serveHelp = `usage: {cmd} serve [--addr HOST:PORT] [--token-file FILE] [--data DIR]
       [--inbox] [--allow-query]

Serves the tracker of every project over HTTP until interrupted.
Clients set {env:SERVER} and {env:TOKEN}; {file} names none.

  --addr HOST:PORT   where to listen (default 127.0.0.1:7878; port 0 picks one)
  --token-file FILE  the accepted keys, one per line (# starts a comment)
  --data DIR         the data directory (default: the same as local mode)
  --inbox            share the inbox of leftovers of every project as well
  --allow-query      also run query, which can exhaust the server's memory

A key is TOKEN, or NAME: TOKEN [PROJECT ...] to say whose it is and which
projects it opens (default: all). Keys also come from {env:SERVE_TOKENS},
comma separated. With none, one is generated and printed once on stderr.

When ready it prints "listening on http://HOST:PORT" (with --json one line,
{"listening":"http://HOST:PORT"}). GET /healthz answers ok without a token.

No TLS, and a client sends its token over plain http only to a loopback
address: use https (a reverse proxy) or a tunnel to localhost. On loopback
the server answers only to the Host header of that address, so a proxy has
to send that one, not the name it was called by.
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
			// A server can be told where its stores are on its own command line as
			// well, where a path is taken against the directory it is started in.
			return api.AsError(err).Hint("or name the directory for this server alone: %s", brand.Cmd("serve", "--data", "DIR"))
		}
		dataDir = dir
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
		Addr:    c.Str("addr"),
		DataDir: dataDir,
		Keys:    keys,
		Clock:   c.app.clock(),
		Version: Version,
		// query runs only when asked for: on a server any token holder could send a
		// statement that exhausts its memory.
		AllowQuery: c.Bool("allow-query"),
		Inbox:      c.Bool("inbox"),
		UpdateKey:  updateKey,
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
