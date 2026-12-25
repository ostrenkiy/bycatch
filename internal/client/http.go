package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// DefaultTimeout bounds one operation against a server, connection included. A server
// waits up to ten seconds for a busy store, so this leaves room for that and for a slow
// link without letting a dead address hang a session.
const DefaultTimeout = 60 * time.Second

// maxErrorBody is how much of a failed reply is read. An error envelope is small; a
// proxy's error page need not be.
const maxErrorBody = 1 << 20

// maxReplyBody is how much of a reply with a result is read, for every operation but
// export, whose result is the whole backlog. The largest of the others is a query
// result, which the core holds to a few mebibytes. Without a bound, whatever answers at
// the configured address could make a command hold all it sends until the timeout.
const maxReplyBody = 64 << 20

// HTTP runs operations on a server: POST {server}/v1/{project}/{op} with a bearer token
// and the same JSON envelope the local client hands to the core.
//
// The token goes to that server and nowhere else. It is not sent over plain http:// to
// another machine (Call refuses before it connects; see project.CheckServer), and a
// redirect is reported instead of followed, so no other host is ever shown it. Plain
// http to this machine stays on this machine: such a request takes no proxy, and the
// name localhost is dialled as the loopback address it stands for, whatever a resolver
// would answer. The token is sent as it was given or not at all: one that no header can
// carry is refused before a request is built (project.CheckToken).
type HTTP struct {
	server  string
	token   string
	people  string // Config.People
	project string
	meta    api.Meta
	hc      *http.Client
}

// NewHTTP returns a client for one project on the server at the given base URL.
func NewHTTP(server, token, project string, meta api.Meta) *HTTP {
	return &HTTP{
		// Trimmed the way the address is checked, so that the text that is checked
		// and the text that is called are one and the same.
		server:  strings.TrimRight(strings.TrimSpace(server), "/"),
		token:   token,
		project: project,
		meta:    meta,
		hc:      newHTTPClient(DefaultTimeout),
	}
}

func newHTTPClient(timeout time.Duration) *http.Client {
	// A transport of its own, so that Close can drop this client's connections without
	// touching anyone else's. Proxy settings come from the environment as usual, except
	// for requests to this machine.
	transport := &http.Transport{}
	if def, ok := http.DefaultTransport.(*http.Transport); ok {
		transport = def.Clone()
	}
	transport.Proxy = proxyFor
	dial := transport.DialContext
	if dial == nil {
		dial = (&net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	}
	transport.DialContext = localhostIsLoopback(dial)
	return &http.Client{
		Transport: transport,
		Timeout:   timeout,
		// A redirected POST arrives as a GET, or at a host that should not see the
		// token. Report the new address instead of following it.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// envProxy reads the proxy settings of the environment. It is a variable because
// net/http reads the environment once per process, which a test cannot change afterwards.
var envProxy = http.ProxyFromEnvironment

// proxyFor says which proxy a request takes: the environment's, except that a request
// to this machine goes there directly. Over plain http a proxy would be handed the
// request as it is, token and all, and the proxy may be anywhere. net/http makes the
// same exception, but only for the exact spelling "localhost" and for addresses, not
// for the other spellings of the name that count as this machine here.
func proxyFor(req *http.Request) (*url.URL, error) {
	if project.LoopbackHost(req.URL.Hostname()) {
		return nil, nil
	}
	return envProxy(req)
}

// localhostIsLoopback wraps a dialler so that the name localhost leads to this machine
// and nowhere else: 127.0.0.1, or ::1 when nothing listens there. The token may be sent
// to that name over plain http, so where it leads must not depend on a hosts file that
// lacks the entry or on what a DNS server makes of the name.
func localhostIsLoopback(dial func(ctx context.Context, network, addr string) (net.Conn, error)) func(ctx context.Context, network, addr string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil || !project.LoopbackHost(host) {
			return dial(ctx, network, addr)
		}
		if _, err := netip.ParseAddr(host); err == nil {
			return dial(ctx, network, addr) // an address already: nothing to look up
		}
		conn, err := dial(ctx, network, net.JoinHostPort("127.0.0.1", port))
		if err == nil {
			return conn, nil
		}
		if conn, err6 := dial(ctx, network, net.JoinHostPort("::1", port)); err6 == nil {
			return conn, nil
		}
		return nil, err
	}
}

// SetTimeout changes the bound on one operation.
func (h *HTTP) SetTimeout(d time.Duration) { h.hc.Timeout = d }

// Call implements Client.
func (h *HTTP) Call(ctx context.Context, op string, args, result any) error {
	// Before anything else, and before any connection: is this an address the request,
	// and the token with it, may be sent to at all?
	if err := project.CheckServer(h.server, h.token != "", project.EnvServer); err != nil {
		return api.AsError(err)
	}
	// And is the token one that can be sent? net/http refuses to write a header with a
	// control character in it, and that failure would read as a server that is down:
	// retryable, with nothing to check but the address.
	if err := project.CheckToken(h.token, project.EnvToken); err != nil {
		return api.AsError(err)
	}
	base, err := url.Parse(h.server)
	if err != nil {
		return h.unusable(err)
	}
	body, e := encodeRequest(op, h.meta, args)
	if e != nil {
		return e
	}
	target := h.server + "/v1/" + url.PathEscape(h.project) + "/" + url.PathEscape(op)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return h.unusable(err)
	}
	// The request goes to the host that was checked, or it does not go: building it
	// must not have made another address of it. The rule for the token is asked once
	// more of the URL that is about to be called, whatever the text above it said.
	if req.URL.Scheme != base.Scheme || req.URL.Host != base.Host || req.URL.User != nil ||
		(h.token != "" && req.URL.Scheme != "https" && !project.LoopbackHost(req.URL.Hostname())) {
		return h.unusable(errors.New("the request would go to another address"))
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", brand.Name)
	if h.token != "" {
		req.Header.Set("Authorization", "Bearer "+h.token)
	}

	resp, err := h.hc.Do(req)
	if err != nil {
		return h.unreachable(ctx, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusOK {
		var env api.Response
		body := &io.LimitedReader{R: resp.Body, N: maxReplyBody}
		if op == api.OpExport {
			body.N = math.MaxInt64
		}
		dec := json.NewDecoder(body)
		if err := dec.Decode(&env); err != nil {
			var typ *json.UnmarshalTypeError
			switch {
			case body.N <= 0:
				return h.notOurs(fmt.Sprintf("its reply to %s is larger than %d MiB", op, maxReplyBody>>20))
			case isTransport(err):
				return h.unreachable(ctx, err)
			case errors.As(err, &typ):
				return h.notOurs("its reply is JSON, but not the reply of an operation")
			}
			return h.notOurs("its reply is not JSON")
		}
		// A server of ours answers an operation with a result or with an error, and
		// with nothing else. A reply that holds neither is some other service's JSON:
		// a mock, a development server that answers every request, the default route
		// of a gateway. Taken for a result it would be an empty one, and the command
		// would report an empty backlog, or a note written, from an address that
		// keeps no backlog at all.
		switch {
		case env.Error != nil && isError(env.Error):
			return h.fromServer(env.Error, resp.StatusCode)
		case env.Error != nil || env.Result == nil:
			return h.notOurs("its reply is JSON, but holds neither the result of an operation nor an error")
		}
		if e := decodeResult(op, env.Result, result); e != nil {
			return e
		}
		return nil
	}

	raw, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
	var env api.Response
	if json.Unmarshal(raw, &env) == nil && env.Error != nil && isError(env.Error) {
		return h.fromServer(env.Error, resp.StatusCode)
	}
	return h.fromStatus(resp)
}

// isError reports whether an error object in a reply is one a server of ours wrote: it
// has a class and says something.
func isError(e *api.Error) bool { return e.Code != "" && e.Message != "" }

// Close implements Client.
func (h *HTTP) Close() error {
	h.hc.CloseIdleConnections()
	return nil
}

// unusable is the error for an address no request can be built from. CheckServer has
// accepted the address by then, so this is a net under it and not a path a user takes.
func (h *HTTP) unusable(err error) error {
	// A URL error repeats the whole URL; the reason alone is enough, and safe to show.
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	return api.Errorf(api.CodeUsage, "%s is not a usable server address: %v", project.EnvServer, err).
		Hint("check %s; it should look like http://HOST:PORT or https://HOST", project.EnvServer)
}

// fromServer returns the server's own error, which carries its class, hints and
// candidates, so the command line prints and exits exactly as it would in local mode.
// Only a refused token gets a line added: the server cannot know how this client is
// configured.
//
// A refused token is status 401 and nothing else. The server has other things to
// refuse in the same class (a host name it does not answer to, a request from another
// origin), with 403, and for those the token was never looked at: a line about it
// would send the reader to change the one setting that is right.
func (h *HTTP) fromServer(e *api.Error, status int) error {
	if e.Code == api.CodeUnauthorized && status == http.StatusUnauthorized {
		e.Hints = append([]string{h.tokenHint()}, e.Hints...)
	}
	return e
}

func (h *HTTP) tokenHint() string {
	if h.people != "" {
		return "this computer is not connected any more: a person connects it again with `" + project.LoginCommand(h.people) + "`"
	}
	if h.token == "" {
		return "set " + project.EnvToken + " to a token the server at " + h.server + " accepts"
	}
	return "the server at " + h.server + " does not accept the token in " + project.EnvToken + ": set it to one that server was started with"
}

// check says what to look at when the address may be wrong.
func (h *HTTP) check() string {
	if h.people != "" {
		return "this computer was connected there with `" + project.LoginCommand(h.people) + "`"
	}
	return "check " + project.EnvServer
}

func (h *HTTP) running() string {
	if h.people != "" {
		return "check that this computer is online, and try again in a moment"
	}
	return "check that a server is running at " + h.server + " (" + brand.Cmd("serve") + " starts one)"
}

// fromStatus explains a reply that carries no error envelope: something between this
// client and the server answered (a proxy, a login page), or the address is not a
// server of ours at all.
func (h *HTTP) fromStatus(resp *http.Response) error {
	status := resp.Status
	switch code := resp.StatusCode; {
	case code >= 300 && code < 400:
		// Nothing was sent to the new address, the token least of all: whether to trust
		// it is the user's decision, made by changing the variable.
		e := api.Errorf(api.CodeUsage, "the server address %s redirects (%s); the redirect was not followed", h.server, status)
		if h.people != "" {
			return e.Hint("%s", h.check())
		}
		if loc := resp.Header.Get("Location"); loc != "" {
			e.Hint("it points to %s: if that is the server you mean, set %s to its base address", loc, project.EnvServer)
		}
		return e.Hint("check %s: it has to be the address the server itself answers at", project.EnvServer)
	case code == http.StatusUnauthorized:
		return api.Errorf(api.CodeUnauthorized, "the server at %s refused the request (%s)", h.server, status).
			Hint("%s", h.tokenHint())
	case code == http.StatusForbidden:
		// Not the token, which is refused with 401, and not the server, whose own
		// refusals come with an error that says what they are: something in front of
		// it has rules of its own.
		return api.Errorf(api.CodeUnauthorized, "the request to %s was refused (%s), in a reply that is not a %s server's", h.server, status, brand.Title).
			Hint("look at what stands in front of the server at %s, a proxy, a gateway or a firewall: it turned the request away", h.server).
			Hint("%s; a server answers %s/healthz with ok", h.check(), h.server)
	case code == http.StatusBadGateway || code == http.StatusServiceUnavailable || code == http.StatusGatewayTimeout:
		return api.Errorf(api.CodeUnavailable, "the server at %s is not available (%s)", h.server, status).
			Hint("try again in a moment").
			Hint("check that the server behind %s is running", h.server)
	default:
		return h.notOurs("it answered " + status)
	}
}

func (h *HTTP) notOurs(what string) error {
	return api.Errorf(api.CodeInternal, "%s does not look like a %s server: %s", h.server, brand.Title, what).
		Hint("%s; a server answers %s/healthz with ok", h.check(), h.server)
}

// unreachable turns a transport failure into the retryable class, naming the address so
// the caller can tell a typo from a server that is down.
func (h *HTTP) unreachable(ctx context.Context, err error) error {
	if ctx.Err() != nil && errors.Is(err, ctx.Err()) {
		return api.Errorf(api.CodeUnavailable, "interrupted while waiting for the server at %s", h.server).
			Hint("run the command again; if it had reached the server, repeating it is safe")
	}
	why := err.Error()
	var ue *url.Error
	if errors.As(err, &ue) {
		why = ue.Err.Error()
		if ue.Timeout() {
			why = "no answer within " + h.hc.Timeout.String()
			// A connection that cannot be made is given up sooner than that, by the
			// dialler's own bound: the time above would be one nobody waited.
			var op *net.OpError
			if errors.As(ue.Err, &op) && op.Op == "dial" {
				why = "no connection could be made in time"
			}
		}
	}
	return api.Errorf(api.CodeUnavailable, "cannot reach the server at %s: %s", h.server, why).
		Hint("%s", h.running()).
		Hint("%s", h.check())
}

// isTransport reports whether a failure while reading a reply came from the connection
// rather than from the content. An empty or malformed body is content; a body cut off
// half way, a reset or a timeout is the connection.
func isTransport(err error) bool {
	var syn *json.SyntaxError
	var typ *json.UnmarshalTypeError
	if errors.As(err, &syn) || errors.As(err, &typ) {
		return false
	}
	return !errors.Is(err, io.EOF)
}
