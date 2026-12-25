package server

import (
	"context"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/clock"
	"github.com/ostrenkiy/bycatch/internal/inbox"
)

// DefaultAddr is where the server listens unless told otherwise: loopback only. There
// is no TLS; reaching it from another machine means a tunnel or a reverse proxy.
const DefaultAddr = "127.0.0.1:7878"

// Limits on a connection. A request is at most 1 MiB and an operation takes
// milliseconds, so these only have to outlast a busy file (ten seconds) and a slow
// link, and still shed a client that stalls.
const (
	readHeaderTimeout = 10 * time.Second
	readTimeout       = 30 * time.Second
	writeTimeout      = 60 * time.Second
	idleTimeout       = 120 * time.Second
	maxHeaderBytes    = 64 << 10
	shutdownGrace     = 5 * time.Second
)

// Config is what Run needs to serve one data directory.
type Config struct {
	Addr    string      // HOST:PORT; empty means DefaultAddr, port 0 picks a free port
	DataDir string      // each project's inbox lies in a directory of its own in here; created if missing
	Tokens  []string    // accepted bearer tokens that open every project
	Keys    []Key       // accepted keys with a name or for some projects; at least one of either
	Clock   clock.Clock // nil means the system clock
	Version string      // the binary's version

	// Ready is called once, with the server's base URL, when it accepts connections.
	Ready func(url string)

	// Logf reports failures of the server itself. nil discards.
	Logf func(format string, args ...any)

	// Inbox takes the place of the inboxes in DataDir. Tests use it; leave it nil otherwise.
	Inbox Inbox

	// UpdateKey opens /update (Updates), and only that. Empty: there is no such address.
	UpdateKey string
}

// Run serves until ctx is done, then stops accepting, lets requests in flight finish
// and closes the inboxes, which are opened on first use and kept open.
func Run(ctx context.Context, cfg Config) error {
	addr := cfg.Addr
	if addr == "" {
		addr = DefaultAddr
	}
	// Check the tokens before anything is opened or bound.
	if _, err := newKeySet(cfg.Tokens, cfg.Keys); err != nil {
		return err
	}

	box := cfg.Inbox
	if box == nil {
		if cfg.DataDir == "" {
			return api.Errorf(api.CodeUsage, "the server has no data directory").
				Hint("name one: %s", brand.Cmd("serve", "--data", "DIR"))
		}
		// What people wrote is private to the user who runs the server.
		if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
			return api.Errorf(api.CodeUsage, "cannot create the data directory %s: %v", cfg.DataDir, unwrapPath(err)).
				Hint("name a directory that can be written: %s", brand.Cmd("serve", "--data", "DIR"))
		}
		hub := inbox.NewHub(cfg.DataDir)
		defer hub.Close()
		box = hub
	}

	ln, loopback, err := listen(addr)
	if err != nil {
		return err
	}
	var updates *Updates
	if cfg.UpdateKey != "" {
		updates = &Updates{Key: cfg.UpdateKey, Version: cfg.Version, DataDir: cfg.DataDir}
	}
	h, err := NewHandler(Options{Tokens: cfg.Tokens, Keys: cfg.Keys, Loopback: loopback, Logf: cfg.Logf, Inbox: box, Updates: updates, Version: cfg.Version, Clock: cfg.Clock})
	if err != nil {
		ln.Close()
		return err
	}
	return serve(ctx, []net.Listener{ln}, []http.Handler{h}, cfg.Logf, func(urls []string) {
		if cfg.Ready != nil {
			cfg.Ready(urls[0])
		}
	})
}

// RunAccounts serves the programs' address and the people's address of a service with accounts
// until ctx is done. more are further addresses for programs (Options.More). ready gets both base URLs when they accept connections.
func RunAccounts(ctx context.Context, programsAddr, peopleAddr string, accounts Accounts, more map[string]http.Handler, people http.Handler, version string, logf func(string, ...any), ready func(programs, people string)) error {
	programs, loopback, err := listen(programsAddr)
	if err != nil {
		return err
	}
	pages, _, err := listen(peopleAddr)
	if err != nil {
		programs.Close()
		return err
	}
	h, err := NewHandler(Options{Accounts: accounts, More: more, Loopback: loopback, Version: version, Logf: logf})
	if err != nil {
		programs.Close()
		pages.Close()
		return err
	}
	return serve(ctx, []net.Listener{programs, pages}, []http.Handler{h, people}, logf, func(urls []string) { ready(urls[0], urls[1]) })
}

// listen binds an address and says whether only this machine can reach it.
func listen(addr string) (ln net.Listener, loopback bool, err error) {
	ln, err = net.Listen("tcp", addr)
	if err != nil {
		return nil, false, listenError(addr, err)
	}
	if tcp, ok := ln.Addr().(*net.TCPAddr); ok {
		loopback = tcp.IP.IsLoopback()
	}
	return ln, loopback, nil
}

// serve answers on each listener with the handler of the same place until ctx is done or one of
// them fails, and ends them all together.
func serve(ctx context.Context, lns []net.Listener, handlers []http.Handler, logf func(string, ...any), ready func(urls []string)) error {
	served := make(chan error, len(lns))
	var srvs []*http.Server
	var urls []string
	for i, ln := range lns {
		srv := newHTTPServer(handlers[i], logf)
		srvs = append(srvs, srv)
		urls = append(urls, "http://"+ln.Addr().String())
		go func() { served <- srv.Serve(ln) }()
	}
	ready(urls)

	var failed error
	running := len(srvs)
	select {
	case err := <-served:
		running--
		failed = api.Errorf(api.CodeInternal, "the server stopped: %v", err).
			Hint("start it again: %s", brand.Cmd("serve"))
	case <-ctx.Done():
	}
	grace, cancel := context.WithTimeout(context.Background(), shutdownGrace)
	defer cancel()
	for _, srv := range srvs {
		if err := srv.Shutdown(grace); err != nil {
			// Requests still running after the grace period are cut off; the stores are
			// closed right after, and an operation is one transaction, so nothing is left half done.
			srv.Close()
		}
	}
	for range running {
		<-served
	}
	return failed
}

// newHTTPServer applies the connection limits.
func newHTTPServer(h http.Handler, logf func(string, ...any)) *http.Server {
	out := io.Discard
	if logf != nil {
		out = logWriter(logf)
	}
	return &http.Server{
		Handler:           h,
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
		MaxHeaderBytes:    maxHeaderBytes,
		ErrorLog:          log.New(out, "", 0),
	}
}

// logWriter adapts Logf to the io.Writer net/http wants for its own complaints.
type logWriter func(format string, args ...any)

func (w logWriter) Write(p []byte) (int, error) {
	w("%s", strings.TrimRight(string(p), "\n"))
	return len(p), nil
}

func listenError(addr string, err error) error {
	free := brand.Cmd("serve", "--addr", "127.0.0.1:0")
	switch {
	case addressInUse(err):
		return api.Errorf(api.CodeConflict, "cannot listen on %s: the address is already in use", addr).
			Hint("another server may be running there already; to pick a free port: %s", free)
	case listenDenied(err):
		return api.Errorf(api.CodeUsage, "cannot listen on %s: permission denied", addr).
			Hint("use a port above 1023, or let the system pick one: %s", free)
	default:
		var op *net.OpError
		if errors.As(err, &op) {
			err = op.Err
		}
		return api.Errorf(api.CodeUsage, "cannot listen on %s: %v", addr, err).
			Hint("write the address as HOST:PORT, for example %s", DefaultAddr)
	}
}

func unwrapPath(err error) error {
	var pe *os.PathError
	if errors.As(err, &pe) {
		return pe.Err
	}
	return err
}
