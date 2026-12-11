package cli

import (
	"fmt"

	"github.com/spf13/pflag"

	"github.com/ostrenkiy/tq/internal/api"
	"github.com/ostrenkiy/tq/internal/brand"
	"github.com/ostrenkiy/tq/internal/project"
	"github.com/ostrenkiy/tq/internal/server"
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
		},
		Run: runServe,
	})
}

const serveHelp = `usage: {cmd} serve [--addr HOST:PORT] [--token-file FILE] [--data DIR]

Serves every project in the data directory over HTTP until interrupted.
Clients set {env:SERVER} and {env:TOKEN} in their environment; {file}
cannot name a server.

  --addr HOST:PORT   where to listen (default 127.0.0.1:7878; port 0 picks one)
  --token-file FILE  accepted bearer tokens, one per line (# starts a comment)
  --data DIR         the data directory (default: the same as local mode);
                     each project's store has a directory of its own in it

Tokens also come from {env:SERVE_TOKENS}, comma separated; never from the
command line. With none configured, one is generated and printed once on
stderr. Tokens gate access to the server; identity is self-declared.

When ready it prints "listening on http://HOST:PORT" (with --json one line,
{"listening":"http://HOST:PORT"}). GET /healthz answers ok without a token.

There is no TLS, and a client does not send its token over plain http to
another machine: reach the server through https (a reverse proxy in front of
it) or through a tunnel to localhost. On a loopback address the server
answers only to the Host header of that address, which keeps web pages out:
a proxy in front of it has to send that one, not the name it was called by.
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
	tokens, err := server.LoadTokens(c.Env.Get(project.EnvServeTokens), tokenFile)
	if err != nil {
		return err
	}
	if len(tokens) == 0 {
		token, err := server.GenerateToken()
		if err != nil {
			return err
		}
		tokens = []string{token}
		// Shown once and only here: it is never logged and cannot be asked for again.
		fmt.Fprintf(c.Stderr, "no token configured (%s or --token-file): generated one for this run\n", project.EnvServeTokens)
		fmt.Fprintf(c.Stderr, "clients send it as %s=%s\n", project.EnvToken, token)
	}

	var ready error
	err = server.Run(c.Context(), server.Config{
		Addr:    c.Str("addr"),
		DataDir: dataDir,
		Tokens:  tokens,
		Clock:   c.app.clock(),
		Version: Version,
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
