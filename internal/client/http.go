package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/ostrenkiy/tq/internal/api"
	"github.com/ostrenkiy/tq/internal/brand"
	"github.com/ostrenkiy/tq/internal/project"
)

// DefaultTimeout bounds one operation against a server, connection included. A server
// waits up to ten seconds for a busy store, so this leaves room for that and for a slow
// link without letting a dead address hang a session.
const DefaultTimeout = 60 * time.Second

// maxErrorBody is how much of a failed reply is read. An error envelope is small; a
// proxy's error page need not be.
const maxErrorBody = 1 << 20

// HTTP runs operations on a server: POST {server}/v1/{project}/{op} with a bearer token
// and the same JSON envelope the local client hands to the core.
type HTTP struct {
	server  string
	token   string
	project string
	meta    api.Meta
	hc      *http.Client
}

// NewHTTP returns a client for one project on the server at the given base URL.
func NewHTTP(server, token, project string, meta api.Meta) *HTTP {
	// A transport of its own, so that Close can drop this client's connections without
	// touching anyone else's. Proxy settings come from the environment as usual.
	transport := &http.Transport{Proxy: http.ProxyFromEnvironment}
	if def, ok := http.DefaultTransport.(*http.Transport); ok {
		transport = def.Clone()
	}
	return &HTTP{
		server:  strings.TrimRight(server, "/"),
		token:   token,
		project: project,
		meta:    meta,
		hc: &http.Client{
			Transport: transport,
			Timeout:   DefaultTimeout,
			// A redirected POST arrives as a GET, or at a host that should not see the
			// token. Report the new address instead of following it.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// SetTimeout changes the bound on one operation.
func (h *HTTP) SetTimeout(d time.Duration) { h.hc.Timeout = d }

// Call implements Client.
func (h *HTTP) Call(ctx context.Context, op string, args, result any) error {
	body, e := encodeRequest(op, h.meta, args)
	if e != nil {
		return e
	}
	target := h.server + "/v1/" + url.PathEscape(h.project) + "/" + url.PathEscape(op)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return api.Errorf(api.CodeUsage, "%q is not a usable server address: %v", h.server, err).
			Hint("check %s; it should look like http://HOST:PORT", project.EnvServer)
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
		dec := json.NewDecoder(resp.Body)
		if err := dec.Decode(&env); err != nil {
			if isTransport(err) {
				return h.unreachable(ctx, err)
			}
			return h.notOurs("its reply is not JSON")
		}
		if env.Error != nil {
			return h.fromServer(env.Error)
		}
		if e := decodeResult(op, env.Result, result); e != nil {
			return e
		}
		return nil
	}

	raw, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
	var env api.Response
	if json.Unmarshal(raw, &env) == nil && env.Error != nil && env.Error.Code != "" && env.Error.Message != "" {
		return h.fromServer(env.Error)
	}
	return h.fromStatus(resp)
}

// Close implements Client.
func (h *HTTP) Close() error {
	h.hc.CloseIdleConnections()
	return nil
}

// fromServer returns the server's own error, which carries its class, hints and
// candidates, so the command line prints and exits exactly as it would in local mode.
// Only a refused token gets a line added: the server cannot know how this client is
// configured.
func (h *HTTP) fromServer(e *api.Error) error {
	if e.Code == api.CodeUnauthorized {
		e.Hints = append([]string{h.tokenHint()}, e.Hints...)
	}
	return e
}

func (h *HTTP) tokenHint() string {
	if h.token == "" {
		return "set " + project.EnvToken + " to a token the server at " + h.server + " accepts"
	}
	return "the server at " + h.server + " does not accept the token in " + project.EnvToken + ": set it to one that server was started with"
}

// fromStatus explains a reply that carries no error envelope: something between this
// client and the server answered (a proxy, a login page), or the address is not a
// server of ours at all.
func (h *HTTP) fromStatus(resp *http.Response) error {
	status := resp.Status
	switch code := resp.StatusCode; {
	case code >= 300 && code < 400:
		e := api.Errorf(api.CodeUsage, "the server address %s redirects (%s)", h.server, status)
		if loc := resp.Header.Get("Location"); loc != "" {
			e.Hint("it points to %s: set %s to that server's base address", loc, project.EnvServer)
		}
		return e.Hint("check %s and the server line in %s", project.EnvServer, brand.ProjectFile())
	case code == http.StatusUnauthorized || code == http.StatusForbidden:
		return api.Errorf(api.CodeUnauthorized, "the server at %s refused the request (%s)", h.server, status).
			Hint("%s", h.tokenHint())
	case code == http.StatusBadGateway || code == http.StatusServiceUnavailable || code == http.StatusGatewayTimeout:
		return api.Errorf(api.CodeUnavailable, "the server at %s is not available (%s)", h.server, status).
			Hint("try again in a moment").
			Hint("check that the server behind %s is running", h.server)
	default:
		return h.notOurs("it answered " + status)
	}
}

func (h *HTTP) notOurs(what string) error {
	return api.Errorf(api.CodeInternal, "%s does not look like a %s server: %s", h.server, brand.Name, what).
		Hint("check %s and the server line in %s; a server answers %s/healthz with ok", project.EnvServer, brand.ProjectFile(), h.server)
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
		}
	}
	return api.Errorf(api.CodeUnavailable, "cannot reach the server at %s: %s", h.server, why).
		Hint("check that a server is running at %s (%s starts one)", h.server, brand.Cmd("serve")).
		Hint("the address comes from %s or the server line in %s", project.EnvServer, brand.ProjectFile())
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
