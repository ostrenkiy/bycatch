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
	"syscall"
	"time"

	"github.com/ostrenkiy/tq/internal/api"
	"github.com/ostrenkiy/tq/internal/brand"
	"github.com/ostrenkiy/tq/internal/clock"
	"github.com/ostrenkiy/tq/internal/core"
)

// DefaultAddr is where the server listens unless told otherwise: loopback only. There
// is no TLS; reaching it from another machine means a tunnel or a reverse proxy.
const DefaultAddr = "127.0.0.1:7878"

// Limits on a connection. A request is at most 1 MiB and an operation takes
// milliseconds, so these only have to outlast a busy store (ten seconds) and a slow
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
	DataDir string      // one store per project lives here; created if missing
	Tokens  []string    // accepted bearer tokens; at least one
	Clock   clock.Clock // nil means the system clock
	Version string      // the binary's version, handed to the core

	// Ready is called once, with the server's base URL, when it accepts connections.
	Ready func(url string)

	// Logf reports failures of the server itself. nil discards.
	Logf func(format string, args ...any)

	// Dispatcher replaces the core. Tests use it; leave it nil otherwise.
	Dispatcher Dispatcher
}

// Run serves until ctx is done, then stops accepting, lets requests in flight finish
// and closes the stores. Stores are opened on first use and kept open.
func Run(ctx context.Context, cfg Config) error {
	addr := cfg.Addr
	if addr == "" {
		addr = DefaultAddr
	}
	// Check the tokens before anything is opened or bound.
	if _, err := newTokenSet(cfg.Tokens); err != nil {
		return err
	}

	d := cfg.Dispatcher
	if d == nil {
		if cfg.DataDir == "" {
			return api.Errorf(api.CodeUsage, "the server has no data directory").
				Hint("name one: %s", brand.Cmd("serve", "--data", "DIR"))
		}
		// The stores hold every project's history: private to the user who runs the server.
		if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
			return api.Errorf(api.CodeUsage, "cannot create the data directory %s: %v", cfg.DataDir, unwrapPath(err)).
				Hint("name a directory that can be written: %s", brand.Cmd("serve", "--data", "DIR"))
		}
		hub := core.NewHub(core.Options{DataDir: cfg.DataDir, Clock: cfg.Clock, Version: cfg.Version})
		defer hub.Close()
		d = hub
	}

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return listenError(addr, err)
	}
	loopback := false
	if tcp, ok := ln.Addr().(*net.TCPAddr); ok {
		loopback = tcp.IP.IsLoopback()
	}
	h, err := NewHandler(d, Options{Tokens: cfg.Tokens, Loopback: loopback, Logf: cfg.Logf})
	if err != nil {
		ln.Close()
		return err
	}
	srv := newHTTPServer(h, cfg.Logf)

	served := make(chan error, 1)
	go func() { served <- srv.Serve(ln) }()
	if cfg.Ready != nil {
		cfg.Ready("http://" + ln.Addr().String())
	}

	select {
	case err := <-served:
		return api.Errorf(api.CodeInternal, "the server stopped: %v", err).
			Hint("start it again: %s", brand.Cmd("serve"))
	case <-ctx.Done():
	}
	grace, cancel := context.WithTimeout(context.Background(), shutdownGrace)
	defer cancel()
	if err := srv.Shutdown(grace); err != nil {
		// Requests still running after the grace period are cut off; the stores are
		// closed right after, and an operation is one transaction, so nothing is left half done.
		srv.Close()
	}
	<-served
	return nil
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
	case errors.Is(err, syscall.EADDRINUSE):
		return api.Errorf(api.CodeConflict, "cannot listen on %s: the address is already in use", addr).
			Hint("another server may be running there already; to pick a free port: %s", free)
	case errors.Is(err, syscall.EACCES):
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
