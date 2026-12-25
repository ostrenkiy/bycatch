package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/client"
	"github.com/ostrenkiy/bycatch/internal/project"
)

const testToken = "sesame-0123456789"

var testMeta = api.Meta{Actor: "claude-code", Kind: api.KindAgent, Session: "a3f2"}

// call is one request the fake core received.
type call struct {
	Project, Op string
	Meta        api.Meta
	Args        string
}

// fakeCore is a Dispatcher that records calls and answers from a function. It also
// satisfies client.Dispatcher, so the same fake can sit behind the local client.
type fakeCore struct {
	mu     sync.Mutex
	calls  []call
	answer func(c call) (string, error)
}

func (f *fakeCore) Dispatch(_ context.Context, project, op string, meta api.Meta, args json.RawMessage) (json.RawMessage, error) {
	c := call{Project: project, Op: op, Meta: meta, Args: string(args)}
	f.mu.Lock()
	f.calls = append(f.calls, c)
	answer := f.answer
	f.mu.Unlock()
	if answer == nil {
		return json.RawMessage(`{}`), nil
	}
	res, err := answer(c)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(res), nil
}

func (f *fakeCore) Close() error { return nil }

func (f *fakeCore) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

// start serves a handler for core on a loopback port.
func start(t *testing.T, core *fakeCore, opts Options) *httptest.Server {
	t.Helper()
	if opts.Tokens == nil {
		opts.Tokens = []string{testToken}
	}
	h, err := NewHandler(core, opts)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv
}

// request describes one raw HTTP request to the server under test.
type request struct {
	method, path string
	token        string // "" sends no Authorization header; see auth for a raw value
	auth         string // a raw Authorization header, when set
	host         string
	headers      map[string]string
	body         string
}

type reply struct {
	status int
	header http.Header
	body   string
	err    *api.Error // the error envelope, when the body holds one
}

func do(t *testing.T, srv *httptest.Server, rq request) reply {
	t.Helper()
	if rq.method == "" {
		rq.method = http.MethodPost
	}
	req, err := http.NewRequest(rq.method, srv.URL+rq.path, strings.NewReader(rq.body))
	if err != nil {
		t.Fatal(err)
	}
	if rq.token != "" {
		req.Header.Set("Authorization", "Bearer "+rq.token)
	}
	if rq.auth != "" {
		req.Header.Set("Authorization", rq.auth)
	}
	if rq.host != "" {
		req.Host = rq.host
	}
	for k, v := range rq.headers {
		req.Header.Set(k, v)
	}
	// No redirects and no shared connections: each request stands alone.
	hc := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer hc.CloseIdleConnections()
	resp, err := hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	r := reply{status: resp.StatusCode, header: resp.Header, body: string(raw)}
	var env api.Response
	if json.Unmarshal(raw, &env) == nil {
		r.err = env.Error
	}
	return r
}

func envelope(meta api.Meta, args string) string {
	m, _ := json.Marshal(meta)
	return `{"meta":` + string(m) + `,"args":` + args + `}`
}

// wantErr asserts status, class and that the error body carries a hint.
func wantErr(t *testing.T, r reply, status int, code api.Code) *api.Error {
	t.Helper()
	if r.status != status {
		t.Fatalf("status = %d, want %d (body %s)", r.status, status, r.body)
	}
	if r.err == nil {
		t.Fatalf("the body is not an error envelope: %s", r.body)
	}
	if r.err.Code != code {
		t.Fatalf("error class = %s, want %s (%s)", r.err.Code, code, r.err.Message)
	}
	if len(r.err.Hints) == 0 {
		t.Fatalf("error %q has no hint", r.err.Message)
	}
	if ct := r.header.Get("Content-Type"); ct != "application/json" {
		t.Fatalf("Content-Type = %q, want application/json", ct)
	}
	return r.err
}

func TestOperationReachesTheCore(t *testing.T) {
	core := &fakeCore{answer: func(c call) (string, error) {
		return `{"note_id":7,"task":"T-41","kind":"progress"}`, nil
	}}
	srv := start(t, core, Options{})

	r := do(t, srv, request{path: "/v1/demo-3fa9/note", token: testToken, body: envelope(testMeta, `{"task":"T-41","kind":"progress","body":"bisected <it>"}`)})
	if r.status != http.StatusOK {
		t.Fatalf("status = %d, body %s", r.status, r.body)
	}
	if want := `{"result":{"note_id":7,"task":"T-41","kind":"progress"}}` + "\n"; r.body != want {
		t.Errorf("body = %q, want %q", r.body, want)
	}
	if ct := r.header.Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q", ct)
	}
	want := call{Project: "demo-3fa9", Op: "note", Meta: testMeta, Args: `{"task":"T-41","kind":"progress","body":"bisected <it>"}`}
	if len(core.calls) != 1 || core.calls[0] != want {
		t.Errorf("the core saw %+v, want %+v", core.calls, want)
	}
}

func TestMissingArgsBecomeAnEmptyObject(t *testing.T) {
	core := &fakeCore{}
	srv := start(t, core, Options{})
	m, _ := json.Marshal(testMeta)
	for _, body := range []string{`{"meta":` + string(m) + `}`, envelope(testMeta, "null")} {
		r := do(t, srv, request{path: "/v1/demo/export", token: testToken, body: body})
		if r.status != http.StatusOK {
			t.Fatalf("status = %d, body %s", r.status, r.body)
		}
	}
	for _, c := range core.calls {
		if c.Args != "{}" {
			t.Errorf("args = %q, want {}", c.Args)
		}
	}
}

func TestHealthz(t *testing.T) {
	core := &fakeCore{}
	srv := start(t, core, Options{Loopback: true})

	r := do(t, srv, request{method: http.MethodGet, path: "/healthz"})
	if r.status != http.StatusOK || r.body != "ok\n" {
		t.Errorf("GET /healthz = %d %q, want 200 ok", r.status, r.body)
	}
	if r := do(t, srv, request{method: http.MethodHead, path: "/healthz"}); r.status != http.StatusOK {
		t.Errorf("HEAD /healthz = %d", r.status)
	}
	wantErr(t, do(t, srv, request{method: http.MethodDelete, path: "/healthz"}), http.StatusMethodNotAllowed, api.CodeUsage)
	if core.count() != 0 {
		t.Errorf("healthz reached the core")
	}
}

func TestBearerAuth(t *testing.T) {
	core := &fakeCore{}
	srv := start(t, core, Options{Tokens: []string{"first-token", testToken, "x"}})
	body := envelope(testMeta, `{}`)

	refused := []struct {
		name string
		rq   request
	}{
		{"no header", request{}},
		{"a wrong token", request{token: "not-it"}},
		{"a prefix of a real token", request{token: testToken[:len(testToken)-1]}},
		{"a real token with more after it", request{token: testToken + "0"}},
		{"another scheme", request{auth: "Basic " + testToken}},
		{"the scheme alone", request{auth: "Bearer"}},
		{"the token alone", request{auth: testToken}},
		{"an empty token", request{auth: "Bearer    "}},
	}
	for _, tt := range refused {
		t.Run(tt.name, func(t *testing.T) {
			rq := tt.rq
			rq.path, rq.body = "/v1/demo/ready", body
			r := do(t, srv, rq)
			wantErr(t, r, http.StatusUnauthorized, api.CodeUnauthorized)
			if got := r.header.Get("WWW-Authenticate"); got != "Bearer" {
				t.Errorf("WWW-Authenticate = %q", got)
			}
			if strings.Contains(r.body, testToken) || strings.Contains(r.body, "first-token") {
				t.Errorf("the reply leaks a token: %s", r.body)
			}
		})
	}
	if core.count() != 0 {
		t.Fatalf("an unauthorized request reached the core %d times", core.count())
	}

	accepted := []request{
		{token: "first-token"},
		{token: testToken},
		{token: "x"},
		{auth: "bearer " + testToken},     // the scheme is case-insensitive
		{auth: "  Bearer   " + testToken}, // stray spaces are not a reason to refuse
	}
	for _, rq := range accepted {
		rq.path, rq.body = "/v1/demo/ready", body
		if r := do(t, srv, rq); r.status != http.StatusOK {
			t.Errorf("token %q%q: status = %d, body %s", rq.token, rq.auth, r.status, r.body)
		}
	}

	// Without a token nothing is revealed: not the method rule, not which projects or
	// operations exist.
	for _, rq := range []request{
		{method: http.MethodGet, path: "/v1/demo/ready"},
		{path: "/v1/BAD NAME/ready"},
		{path: "/v1/demo/no-such-op"},
	} {
		wantErr(t, do(t, srv, rq), http.StatusUnauthorized, api.CodeUnauthorized)
	}
}

func TestNewHandlerNeedsATokenItCanCompare(t *testing.T) {
	for name, tokens := range map[string][]string{
		"none":         nil,
		"empty":        {""},
		"with a space": {"two words"},
		"non-ASCII":    {"tökén"},
	} {
		if _, err := NewHandler(&fakeCore{}, Options{Tokens: tokens}); err == nil {
			t.Errorf("%s: NewHandler accepted %q", name, tokens)
		}
	}
}

// Each error class has its status, and the body carries the error whole.
func TestStatusMapping(t *testing.T) {
	tests := []struct {
		code   api.Code
		status int
	}{
		{api.CodeUsage, http.StatusBadRequest},
		{api.CodeUnauthorized, http.StatusUnauthorized},
		{api.CodeNotFound, http.StatusNotFound},
		{api.CodeCandidates, http.StatusConflict},
		{api.CodeRefused, http.StatusConflict},
		{api.CodeConflict, http.StatusConflict},
		{api.CodeUnavailable, http.StatusServiceUnavailable},
		{api.CodeInternal, http.StatusInternalServerError},
		{api.Code("something-new"), http.StatusInternalServerError},
	}
	for _, tt := range tests {
		t.Run(string(tt.code), func(t *testing.T) {
			if got := StatusFor(tt.code); got != tt.status {
				t.Errorf("StatusFor(%s) = %d, want %d", tt.code, got, tt.status)
			}
			core := &fakeCore{answer: func(call) (string, error) {
				return "", api.Errorf(tt.code, "it went like this").Hint("do that next")
			}}
			srv := start(t, core, Options{})
			r := do(t, srv, request{path: "/v1/demo/claim", token: testToken, body: envelope(testMeta, `{"next":true}`)})
			e := wantErr(t, r, tt.status, tt.code)
			if e.Message != "it went like this" || !reflect.DeepEqual(e.Hints, []string{"do that next"}) {
				t.Errorf("error = %+v", e)
			}
			if e.Retryable != (tt.code == api.CodeUnavailable) {
				t.Errorf("retryable = %v", e.Retryable)
			}
		})
	}

	t.Run("an error that is not an api.Error is internal", func(t *testing.T) {
		var logged []string
		core := &fakeCore{answer: func(call) (string, error) { return "", errors.New("disk on fire") }}
		srv := start(t, core, Options{Logf: func(f string, a ...any) { logged = append(logged, f) }})
		r := do(t, srv, request{path: "/v1/demo/ready", token: testToken, body: envelope(testMeta, `{}`)})
		if r.status != http.StatusInternalServerError || r.err == nil || r.err.Code != api.CodeInternal || r.err.Message != "disk on fire" {
			t.Errorf("reply = %d %s", r.status, r.body)
		}
		if len(logged) != 1 {
			t.Errorf("an internal error should be logged once, got %d", len(logged))
		}
	})
}

func TestRequestsTheHandlerRefuses(t *testing.T) {
	core := &fakeCore{}
	srv := start(t, core, Options{})
	ok := envelope(testMeta, `{}`)
	meta := func(m api.Meta) string { return envelope(m, `{}`) }

	tests := []struct {
		name   string
		rq     request
		status int
		code   api.Code
		wantIn string
	}{
		{"GET on an operation", request{method: http.MethodGet, path: "/v1/demo/ready"}, http.StatusMethodNotAllowed, api.CodeUsage, "GET"},
		{"a project name with a path separator", request{path: "/v1/..%2F..%2Fetc/ready", body: ok}, http.StatusBadRequest, api.CodeUsage, "cannot name a project"},
		{"a project name of dots", request{path: "/v1/.%2E/ready", body: ok}, http.StatusBadRequest, api.CodeUsage, "cannot name a project"},
		{"a project name in upper case", request{path: "/v1/Demo/ready", body: ok}, http.StatusBadRequest, api.CodeUsage, "cannot name a project"},
		{"a project name that is too long", request{path: "/v1/" + strings.Repeat("x", 65) + "/ready", body: ok}, http.StatusBadRequest, api.CodeUsage, "cannot name a project"},
		{"an unknown operation", request{path: "/v1/demo/drop_everything", body: ok}, http.StatusBadRequest, api.CodeUsage, "no operation"},
		{"a body that is not JSON", request{path: "/v1/demo/ready", body: "ready please"}, http.StatusBadRequest, api.CodeUsage, "not usable"},
		{"an empty body", request{path: "/v1/demo/ready"}, http.StatusBadRequest, api.CodeUsage, "not usable"},
		{"two documents", request{path: "/v1/demo/ready", body: ok + ok}, http.StatusBadRequest, api.CodeUsage, "after the JSON document"},
		{"no actor", request{path: "/v1/demo/ready", body: meta(api.Meta{Kind: "agent", Session: "s"})}, http.StatusBadRequest, api.CodeUsage, "meta.actor"},
		{"an unknown kind", request{path: "/v1/demo/ready", body: meta(api.Meta{Actor: "a", Kind: "robot", Session: "s"})}, http.StatusBadRequest, api.CodeUsage, "meta.kind"},
		{"no session", request{path: "/v1/demo/ready", body: meta(api.Meta{Actor: "a", Kind: "agent"})}, http.StatusBadRequest, api.CodeUsage, "meta.session"},
		{"args that are not an object", request{path: "/v1/demo/ready", body: envelope(testMeta, `[1,2]`)}, http.StatusBadRequest, api.CodeUsage, "args has to be an object"},
		{"an unknown path", request{method: http.MethodGet, path: "/v2/demo"}, http.StatusNotFound, api.CodeNotFound, "/v2/demo"},
		{"a project without an operation", request{path: "/v1/demo", body: ok}, http.StatusNotFound, api.CodeNotFound, "/v1/demo"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rq := tt.rq
			rq.token = testToken
			e := wantErr(t, do(t, srv, rq), tt.status, tt.code)
			if !strings.Contains(e.Message, tt.wantIn) {
				t.Errorf("message %q does not mention %q", e.Message, tt.wantIn)
			}
		})
	}
	if core.count() != 0 {
		t.Errorf("a refused request reached the core %d times", core.count())
	}
}

func TestBodyLimit(t *testing.T) {
	if MaxBodyBytes != 1<<20 {
		t.Fatalf("MaxBodyBytes = %d, want 1 MiB", MaxBodyBytes)
	}
	// The clients refuse what the server would refuse, so the limits must agree.
	if client.MaxRequestBytes != MaxBodyBytes {
		t.Fatalf("the client's limit is %d and the server's %d", client.MaxRequestBytes, MaxBodyBytes)
	}
	core := &fakeCore{}
	srv := start(t, core, Options{})

	fit := func(size int) string {
		empty := envelope(testMeta, `{"body":""}`)
		pad := strings.Repeat("x", size-len(empty))
		return envelope(testMeta, `{"body":"`+pad+`"}`)
	}
	atLimit, over := fit(MaxBodyBytes), fit(MaxBodyBytes+1)

	if r := do(t, srv, request{path: "/v1/demo/note", token: testToken, body: atLimit}); r.status != http.StatusOK {
		t.Errorf("a body of exactly 1 MiB: status = %d, body %s", r.status, r.body)
	}
	e := wantErr(t, do(t, srv, request{path: "/v1/demo/note", token: testToken, body: over}), http.StatusRequestEntityTooLarge, api.CodeUsage)
	if !strings.Contains(e.Message, "1024 KiB") {
		t.Errorf("message = %q", e.Message)
	}
	if core.count() != 1 {
		t.Errorf("the core was called %d times, want once", core.count())
	}
}

func TestCrossOriginRequestsAreRefused(t *testing.T) {
	core := &fakeCore{}
	srv := start(t, core, Options{})
	host := strings.TrimPrefix(srv.URL, "http://")
	body := envelope(testMeta, `{}`)

	refused := map[string]map[string]string{
		"another site, by Sec-Fetch-Site":        {"Sec-Fetch-Site": "cross-site"},
		"a sibling subdomain":                    {"Sec-Fetch-Site": "same-site"},
		"an older browser, by Origin":            {"Origin": "https://evil.example"},
		"another port on this machine":           {"Origin": "http://127.0.0.1:1"},
		"cross-site even with a matching Origin": {"Sec-Fetch-Site": "cross-site", "Origin": "http://" + host},
	}
	for name, headers := range refused {
		t.Run(name, func(t *testing.T) {
			r := do(t, srv, request{path: "/v1/demo/ready", token: testToken, headers: headers, body: body})
			wantErr(t, r, http.StatusForbidden, api.CodeUnauthorized)
		})
	}
	if core.count() != 0 {
		t.Fatalf("a cross-origin request reached the core")
	}

	allowed := map[string]map[string]string{
		"not a browser":          nil,
		"the same origin":        {"Sec-Fetch-Site": "same-origin", "Origin": "http://" + host},
		"typed into the browser": {"Sec-Fetch-Site": "none"},
		"an Origin that matches": {"Origin": "http://" + host},
	}
	for name, headers := range allowed {
		t.Run(name, func(t *testing.T) {
			r := do(t, srv, request{path: "/v1/demo/ready", token: testToken, headers: headers, body: body})
			if r.status != http.StatusOK {
				t.Errorf("status = %d, body %s", r.status, r.body)
			}
		})
	}
}

func TestLoopbackHostCheck(t *testing.T) {
	body := envelope(testMeta, `{}`)

	t.Run("a loopback server answers only to loopback names", func(t *testing.T) {
		core := &fakeCore{}
		srv := start(t, core, Options{Loopback: true})
		for _, host := range []string{"evil.example", "evil.example:7878", "localhost.evil.example", "127.0.0.1.evil.example", "10.0.0.5:7878", "[2001:db8::1]:80", "notlocalhost"} {
			r := do(t, srv, request{path: "/v1/demo/ready", token: testToken, host: host, body: body})
			e := wantErr(t, r, http.StatusForbidden, api.CodeUnauthorized)
			if !strings.Contains(e.Message, host) {
				t.Errorf("message %q should name the host %q", e.Message, host)
			}
			if r := do(t, srv, request{method: http.MethodGet, path: "/healthz", host: host}); r.status != http.StatusForbidden {
				t.Errorf("healthz with Host %q = %d, want 403", host, r.status)
			}
		}
		if core.count() != 0 {
			t.Fatalf("a request with a foreign Host reached the core")
		}
		for _, host := range []string{"localhost", "localhost:7878", "LOCALHOST:1", "127.0.0.1", "127.0.0.1:7878", "127.9.9.9:1", "[::1]:7878", "[::1]", "app.localhost:3000", "localhost."} {
			r := do(t, srv, request{path: "/v1/demo/ready", token: testToken, host: host, body: body})
			if r.status != http.StatusOK {
				t.Errorf("Host %q: status = %d, body %s", host, r.status, r.body)
			}
		}
	})

	// DESIGN section 8 has a remote server reached through a reverse proxy or a tunnel
	// in front of a server on loopback, and many proxies hand on the Host header they
	// were called with: every request through such a one ends in this refusal. Its
	// hints say what repairs that setup, a setting of the proxy, with the address to
	// put there, and where the server is reached without one. Neither offers to start
	// the server on another address: that ends the refusal by ending the check.
	t.Run("the refusal says what to change at a proxy", func(t *testing.T) {
		srv := start(t, &fakeCore{}, Options{Loopback: true})
		listens := srv.Listener.Addr().String()
		proxy := "send the Host header of the address it forwards to (" + listens + ")"
		local := "on the machine the server runs on, reach it as http://" + listens

		r := do(t, srv, request{path: "/v1/demo/ready", token: testToken, host: "backlog.example.com", body: body})
		e := wantErr(t, r, http.StatusForbidden, api.CodeUnauthorized)
		if len(e.Hints) != 2 || e.Hints[0] != local || !strings.HasPrefix(e.Hints[1], "if a reverse proxy or a tunnel stands in front of it") || !strings.Contains(e.Hints[1], proxy) {
			t.Errorf("hints = %q", e.Hints)
		}
		// A request that shows it came through a proxy gets that hint first.
		for _, header := range []string{"X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto", "X-Real-IP", "Forwarded", "Via"} {
			r := do(t, srv, request{path: "/v1/demo/ready", token: testToken, host: "backlog.example.com", body: body, headers: map[string]string{header: "x"}})
			e := wantErr(t, r, http.StatusForbidden, api.CodeUnauthorized)
			if len(e.Hints) != 2 || !strings.HasPrefix(e.Hints[0], "the request came through a reverse proxy or a tunnel") || !strings.Contains(e.Hints[0], proxy) || e.Hints[1] != local {
				t.Errorf("with %s: hints = %q", header, e.Hints)
			}
		}
		for _, hint := range e.Hints {
			if strings.Contains(hint, "--addr") || strings.Contains(hint, "token") {
				t.Errorf("a hint leads away from the setup: %q", hint)
			}
		}
	})

	t.Run("a server on another address answers to any name", func(t *testing.T) {
		srv := start(t, &fakeCore{}, Options{Loopback: false})
		r := do(t, srv, request{path: "/v1/demo/ready", token: testToken, host: "backlog.example", body: body})
		if r.status != http.StatusOK {
			t.Errorf("status = %d, body %s", r.status, r.body)
		}
	})
}

func TestPanicBecomesAnInternalError(t *testing.T) {
	var logged []string
	var mu sync.Mutex
	core := &fakeCore{answer: func(call) (string, error) { panic("boom") }}
	srv := start(t, core, Options{Logf: func(f string, a ...any) {
		mu.Lock()
		defer mu.Unlock()
		logged = append(logged, fmt.Sprintf(f, a...))
	}})
	r := do(t, srv, request{path: "/v1/demo/ready", token: testToken, body: envelope(testMeta, `{}`)})
	e := wantErr(t, r, http.StatusInternalServerError, api.CodeInternal)
	if !strings.Contains(e.Message, "boom") {
		t.Errorf("message = %q", e.Message)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(logged) != 1 {
		t.Fatalf("the panic should be logged once, got %d", len(logged))
	}
	// One line that says what was being served, the path in quotes because it is the
	// caller's text, and under it the stack.
	if first, _, _ := strings.Cut(logged[0], "\n"); first != `panic serving POST "/v1/demo/ready": boom` {
		t.Errorf("the log line = %q", first)
	}
	if strings.Contains(logged[0], testToken) {
		t.Errorf("the log holds the token")
	}
	// The server is still up.
	if r := do(t, srv, request{method: http.MethodGet, path: "/healthz"}); r.status != http.StatusOK {
		t.Errorf("healthz after a panic = %d", r.status)
	}
}

func TestResultThatIsNotJSON(t *testing.T) {
	core := &fakeCore{answer: func(call) (string, error) { return `{"tasks":`, nil }}
	srv := start(t, core, Options{})
	r := do(t, srv, request{path: "/v1/demo/ready", token: testToken, body: envelope(testMeta, `{}`)})
	wantErr(t, r, http.StatusInternalServerError, api.CodeInternal)
}

// The round trip the two modes rest on: the same core behind the local client and
// behind the HTTP client and this handler gives the same result, and the same error
// (class, message, hints, candidates), which maps to the same exit code.
func TestRoundTripMatchesLocalMode(t *testing.T) {
	closed := time.Date(2026, 1, 2, 9, 0, 0, 0, time.UTC)
	candidates := []api.Candidate{
		{ID: "T-41", Title: "Fix flaky login test", Status: "open", State: "ready", Score: 0.82, Reasons: []string{"shared words: login, test"}, Actor: "claude-code", Session: "a3f2", FiledAt: time.Date(2026, 1, 5, 7, 0, 0, 0, time.UTC)},
		{ID: "T-38", Title: "Stabilise <auth> tests & more", Status: "done", State: "done", Score: 0.61, Actor: "codex", FiledAt: closed.Add(-time.Hour), Outcome: "pinned the clock in auth tests", ClosedAt: &closed},
	}
	failures := map[string]*api.Error{
		api.OpAdd:    {Code: api.CodeCandidates, Message: "likely match, nothing created yet", Hints: []string{`x add "Login test fails randomly" --dup-of T-41`, `x add "Login test fails randomly" --new`}, Candidates: candidates},
		api.OpCancel: api.Errorf(api.CodeRefused, "T-5 was filed by a person").Hint(`x ask T-5 --approval "cancel it?"`).Hint("if a person told you to, add --for NAME"),
		api.OpClaim:  api.Errorf(api.CodeConflict, "T-41 is held by session b7c1 (codex) until 22:10 UTC").Hint("x claim --next").Hint("x show T-41"),
		api.OpShow:   api.Errorf(api.CodeNotFound, "no task T-999").Hint("x ready"),
		api.OpNote:   api.Errorf(api.CodeUsage, "missing text").Hint("x note --help"),
		api.OpReady:  api.Errorf(api.CodeUnavailable, "the store is busy").Hint("try again in a moment"),
		api.OpGroom:  api.Errorf(api.CodeInternal, "unexpected").Hint("report it"),
	}
	core := &fakeCore{answer: func(c call) (string, error) {
		if e, ok := failures[c.Op]; ok {
			return "", e
		}
		// Echo what arrived, so the test can compare what each mode delivered.
		echo, _ := json.Marshal(map[string]any{"project": c.Project, "op": c.Op, "meta": c.Meta, "args": json.RawMessage(c.Args)})
		return string(echo), nil
	}}
	srv := start(t, core, Options{Loopback: true})

	local := client.NewLocal(core, "demo", testMeta)
	remote := client.NewHTTP(srv.URL, testToken, "demo", testMeta)
	defer remote.Close()

	t.Run("a result", func(t *testing.T) {
		args := api.DoneArgs{Task: "T-41", Outcome: "passes 50 runs <in a row>", Evidence: "go test -count=50 ./auth & CI run 812"}
		var viaLocal, viaHTTP map[string]any
		if err := local.Call(context.Background(), api.OpDone, args, &viaLocal); err != nil {
			t.Fatal(err)
		}
		if err := remote.Call(context.Background(), api.OpDone, args, &viaHTTP); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(viaLocal, viaHTTP) {
			t.Errorf("local  %v\nserved %v", viaLocal, viaHTTP)
		}
		want := map[string]any{
			"project": "demo", "op": "done",
			"meta": map[string]any{"actor": "claude-code", "kind": "agent", "session": "a3f2"},
			"args": map[string]any{"task": "T-41", "outcome": "passes 50 runs <in a row>", "evidence": "go test -count=50 ./auth & CI run 812"},
		}
		if !reflect.DeepEqual(viaHTTP, want) {
			t.Errorf("served %v\nwant   %v", viaHTTP, want)
		}
	})

	for op, want := range failures {
		t.Run("an error of class "+string(want.Code), func(t *testing.T) {
			errLocal := local.Call(context.Background(), op, map[string]any{}, nil)
			errHTTP := remote.Call(context.Background(), op, map[string]any{}, nil)
			gotLocal, ok1 := errLocal.(*api.Error)
			gotHTTP, ok2 := errHTTP.(*api.Error)
			if !ok1 || !ok2 {
				t.Fatalf("errors are %T and %T, want *api.Error from both", errLocal, errHTTP)
			}
			if !reflect.DeepEqual(*gotHTTP, *gotLocal) {
				t.Errorf("served %+v\nlocal  %+v", *gotHTTP, *gotLocal)
			}
			if !reflect.DeepEqual(*gotHTTP, *want) {
				t.Errorf("served %+v\nwant   %+v", *gotHTTP, *want)
			}
			if gotHTTP.Code.ExitCode() != gotLocal.Code.ExitCode() {
				t.Errorf("exit code %d served, %d local", gotHTTP.Code.ExitCode(), gotLocal.Code.ExitCode())
			}
		})
	}

	t.Run("a wrong token", func(t *testing.T) {
		wrong := client.NewHTTP(srv.URL, "not-the-token", "demo", testMeta)
		defer wrong.Close()
		err := wrong.Call(context.Background(), api.OpReady, nil, nil)
		e, ok := err.(*api.Error)
		if !ok || e.Code != api.CodeUnauthorized {
			t.Fatalf("error = %#v", err)
		}
		if !strings.Contains(e.Hints[0], project.EnvToken) {
			t.Errorf("the first hint should say which variable to set: %q", e.Hints)
		}
		if e.Code.ExitCode() != api.ExitFailure {
			t.Errorf("exit code = %d", e.Code.ExitCode())
		}
	})

	t.Run("a request over the limit is refused the same way in both modes", func(t *testing.T) {
		before := core.count()
		big := api.NoteArgs{Task: "T-1", Kind: api.NoteProgress, Body: strings.Repeat("x", MaxBodyBytes)}
		errLocal := local.Call(context.Background(), api.OpNote, big, nil)
		errHTTP := remote.Call(context.Background(), api.OpNote, big, nil)
		if !reflect.DeepEqual(errLocal, errHTTP) || errLocal == nil {
			t.Errorf("local %v, served %v", errLocal, errHTTP)
		}
		if core.count() != before {
			t.Errorf("the request reached the core")
		}
	})
}

func TestLoadTokens(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	file := write("tokens", "# team tokens\nalpha-1\n\n  beta-2  \r\n#gamma\nalpha-1\n")
	empty := write("empty", "# nothing yet\n\n")
	spaced := write("spaced", "two words\n")

	tests := []struct {
		name      string
		env, file string
		want      []string
		wantErr   string
	}{
		{name: "nothing configured", want: nil},
		{name: "the variable, comma separated", env: "alpha-1, beta-2,,alpha-1", want: []string{"alpha-1", "beta-2"}},
		{name: "a file, one per line", file: file, want: []string{"alpha-1", "beta-2"}},
		{name: "both sources count", env: "delta-4,alpha-1", file: file, want: []string{"delta-4", "alpha-1", "beta-2"}},
		{name: "an empty file next to the variable is fine", env: "alpha-1", file: empty, want: []string{"alpha-1"}},
		{name: "a file that cannot be read", file: filepath.Join(dir, "missing"), wantErr: "cannot read the token file"},
		{name: "a file with no token", file: empty, wantErr: "holds no token"},
		{name: "a token with a space in a file", file: spaced, wantErr: "cannot be sent in a header"},
		{name: "a token with a space in the variable", env: "two words", wantErr: project.EnvServeTokens},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := LoadTokens(tt.env, tt.file)
			if tt.wantErr != "" {
				e, ok := err.(*api.Error)
				if !ok || e.Code != api.CodeUsage || len(e.Hints) == 0 || !strings.Contains(e.Message, tt.wantErr) {
					t.Fatalf("error = %#v, want a usage error about %q with a hint", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var tokens []string
			for _, k := range got {
				if k.Name != "" || k.Projects != nil {
					t.Errorf("a token alone has a name or projects: %+v", k)
				}
				tokens = append(tokens, k.Token)
			}
			if !reflect.DeepEqual(tokens, tt.want) {
				t.Errorf("LoadTokens = %q, want %q", tokens, tt.want)
			}
		})
	}
}

// The two ends hold a token to one rule. What a server can be started with is what a
// client is willing to send (project.CheckToken): a client never refuses, before a
// request is made, a token that some server holds, and it never sends one that no
// server could. The one difference is no token at all, which a server cannot be started
// with and which to a client means that it has none.
func TestServerAndClientAgreeOnWhatATokenIs(t *testing.T) {
	agree := func(token string) {
		t.Helper()
		server, client := checkToken(token) == nil, project.CheckToken(token, project.EnvToken) == nil
		if server != client {
			t.Fatalf("token %q: the server takes it: %v; the client sends it: %v", token, server, client)
		}
	}
	// Every character of the scripts and the punctuation up to U+2FFF, and one in 257
	// of the rest, in every place a token has. Beyond ASCII both ends refuse whatever
	// they are shown; the sample is for the day one of them stops.
	for r := rune(0); r <= 0x10ffff; r++ {
		if r >= 0xd800 && r <= 0xdfff {
			continue // not a character, and not something a string of runes holds
		}
		if r >= 0x3000 && r%0x101 != 0 {
			continue
		}
		agree(string(r))
		agree(string(r) + "sesame")
		agree("ses" + string(r) + "ame")
		agree("sesame" + string(r))
	}
	for b := 0x80; b <= 0xff; b++ { // and every byte that is no character
		agree(string([]byte{byte(b)}))
		agree(string([]byte{'a', byte(b), 'z'}))
	}
	for _, token := range []string{"sesame", testToken, "two words", "a\tb", "line\r\n", "\xc3\x28", "ok-._~+/="} {
		agree(token)
	}
	if checkToken("") == nil || project.CheckToken("", project.EnvToken) != nil {
		t.Error("no token: the server needs one, and the client has nothing to check")
	}
	if token, err := GenerateToken(); err != nil || project.CheckToken(token, project.EnvToken) != nil {
		t.Errorf("a generated token is not one a client sends: %v", err)
	}
}

func TestGenerateToken(t *testing.T) {
	a, err := GenerateToken()
	if err != nil {
		t.Fatal(err)
	}
	b, err := GenerateToken()
	if err != nil {
		t.Fatal(err)
	}
	if len(a) != 64 || a == b {
		t.Errorf("tokens %q and %q: want two different 64-digit tokens", a, b)
	}
	if _, err := newKeySet([]string{a}, nil); err != nil {
		t.Errorf("a generated token is not accepted as a token: %v", err)
	}
}

func TestTokenSetMatch(t *testing.T) {
	set, err := newKeySet([]string{"short", strings.Repeat("long", 40)}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tok := range []string{"short", strings.Repeat("long", 40)} {
		if set.match(tok) == nil {
			t.Errorf("match(%q) = false", tok)
		}
	}
	for _, tok := range []string{"", "shor", "shortt", "SHORT", strings.Repeat("long", 39)} {
		if set.match(tok) != nil {
			t.Errorf("match(%q) = true", tok)
		}
	}
}

func TestRun(t *testing.T) {
	t.Run("serves until the context ends", func(t *testing.T) {
		core := &fakeCore{}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		ready := make(chan string, 1)
		done := make(chan error, 1)
		go func() {
			done <- Run(ctx, Config{Addr: "127.0.0.1:0", Tokens: []string{testToken}, Dispatcher: core, Ready: func(url string) { ready <- url }})
		}()

		var url string
		select {
		case url = <-ready:
		case err := <-done:
			t.Fatalf("Run returned before it was ready: %v", err)
		case <-time.After(10 * time.Second):
			t.Fatal("the server did not become ready")
		}
		if !strings.HasPrefix(url, "http://127.0.0.1:") || strings.HasSuffix(url, ":0") {
			t.Fatalf("the ready URL is %q, want a real port on 127.0.0.1", url)
		}

		resp, err := http.Get(url + "/healthz")
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || string(body) != "ok\n" {
			t.Errorf("healthz = %d %q", resp.StatusCode, body)
		}

		c := client.NewHTTP(url, testToken, "demo", testMeta)
		defer c.Close()
		if err := c.Call(context.Background(), api.OpReady, api.ReadyArgs{}, nil); err != nil {
			t.Errorf("an operation through the running server: %v", err)
		}
		if core.count() != 1 {
			t.Errorf("the core was called %d times", core.count())
		}

		// Bound to loopback, so a foreign Host is refused.
		req, _ := http.NewRequest(http.MethodGet, url+"/healthz", nil)
		req.Host = "evil.example"
		resp, err = http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("a foreign Host on a loopback server = %d, want 403", resp.StatusCode)
		}

		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("Run = %v, want nil after a clean stop", err)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("Run did not return after the context ended")
		}
		if _, err := net.DialTimeout("tcp", strings.TrimPrefix(url, "http://"), time.Second); err == nil {
			t.Error("the port is still open after Run returned")
		}
	})

	t.Run("an address in use is a conflict that says how to pick another port", func(t *testing.T) {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
		err = Run(context.Background(), Config{Addr: ln.Addr().String(), Tokens: []string{testToken}, Dispatcher: &fakeCore{}})
		e, ok := err.(*api.Error)
		if !ok || e.Code != api.CodeConflict || len(e.Hints) == 0 || !strings.Contains(e.Hints[0], "127.0.0.1:0") {
			t.Errorf("error = %#v", err)
		}
	})

	t.Run("an address that is not one", func(t *testing.T) {
		err := Run(context.Background(), Config{Addr: "no-port-here", Tokens: []string{testToken}, Dispatcher: &fakeCore{}})
		e, ok := err.(*api.Error)
		if !ok || e.Code != api.CodeUsage || len(e.Hints) == 0 {
			t.Errorf("error = %#v", err)
		}
	})

	t.Run("no token", func(t *testing.T) {
		err := Run(context.Background(), Config{Addr: "127.0.0.1:0", Dispatcher: &fakeCore{}})
		if e, ok := err.(*api.Error); !ok || len(e.Hints) == 0 {
			t.Errorf("error = %#v", err)
		}
	})

	t.Run("the data directory is created, private to the user", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "stores")
		ctx, cancel := context.WithCancel(context.Background())
		ready := make(chan string, 1)
		done := make(chan error, 1)
		go func() {
			done <- Run(ctx, Config{Addr: "127.0.0.1:0", DataDir: dir, Tokens: []string{testToken}, Ready: func(url string) { ready <- url }})
		}()
		select {
		case <-ready:
		case err := <-done:
			t.Fatalf("Run returned early: %v", err)
		case <-time.After(10 * time.Second):
			t.Fatal("the server did not become ready")
		}
		info, err := os.Stat(dir)
		// Windows reports every directory as 0777: it has no permission bits to look at.
		if err != nil || !info.IsDir() || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o700) {
			t.Errorf("data directory: %v, %v", info, err)
		}
		cancel()
		if err := <-done; err != nil {
			t.Errorf("Run = %v", err)
		}
	})

	// DESIGN section 2: a project's store is <data dir>/<project>/<name>.db. The server
	// learns of a project when the first request for it arrives, and makes its
	// directory then, before the core opens the store in it.
	t.Run("each project gets a directory of its own, on first use", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "stores")
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		ready := make(chan string, 1)
		done := make(chan error, 1)
		go func() {
			done <- Run(ctx, Config{Addr: "127.0.0.1:0", DataDir: dir, Tokens: []string{testToken}, Ready: func(url string) { ready <- url }})
		}()
		var url string
		select {
		case url = <-ready:
		case err := <-done:
			t.Fatalf("Run returned early: %v", err)
		case <-time.After(10 * time.Second):
			t.Fatal("the server did not become ready")
		}
		entries := func() []string {
			t.Helper()
			list, err := os.ReadDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			var names []string
			for _, e := range list {
				names = append(names, e.Name())
			}
			return names
		}
		post := func(path, token string) int {
			t.Helper()
			req, err := http.NewRequest(http.MethodPost, url+path, strings.NewReader(envelope(testMeta, `{}`)))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Authorization", "Bearer "+token)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			io.Copy(io.Discard, resp.Body)
			return resp.StatusCode
		}

		if got := entries(); len(got) != 0 {
			t.Fatalf("the data directory holds %q before any request", got)
		}
		// Requests that are turned away make nothing: a wrong token, a name that cannot
		// be a project's, an operation that does not exist.
		for path, token := range map[string]string{
			"/v1/intruder/ready":  "not-the-token",
			"/v1/..%2Fescape/add": testToken,
			"/v1/Bad%20Name/add":  testToken,
			"/v1/nosuchop/drop":   testToken,
			"/v1/half":            testToken,
		} {
			if status := post(path, token); status < 400 || status >= 500 {
				t.Errorf("POST %s: status %d, want it refused", path, status)
			}
		}
		if got := entries(); len(got) != 0 {
			t.Errorf("refused requests left %q in the data directory", got)
		}

		// A request that reaches the core does. What the core then answers is its own
		// affair: the stub fails, the directory is there all the same.
		for _, name := range []string{"demo", "other-0a1b"} {
			post("/v1/"+name+"/ready", testToken)
			store := project.StoreDir(dir, name)
			if want := filepath.Join(dir, name); store != want {
				t.Fatalf("StoreDir = %q, want %q", store, want)
			}
			info, err := os.Stat(store)
			if err != nil || !info.IsDir() || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o700) {
				t.Errorf("the directory of %s: %v, %v; want a directory with mode 700", name, info, err)
			}
		}
		if got := entries(); len(got) != 2 {
			t.Errorf("the data directory holds %q, want the two projects' directories", got)
		}
		if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "escape")); err == nil {
			t.Error("a request created a directory outside the data directory")
		}

		cancel()
		if err := <-done; err != nil {
			t.Errorf("Run = %v", err)
		}
	})

	t.Run("a data directory that cannot be created", func(t *testing.T) {
		file := filepath.Join(t.TempDir(), "file")
		if err := os.WriteFile(file, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		err := Run(context.Background(), Config{Addr: "127.0.0.1:0", DataDir: filepath.Join(file, "x"), Tokens: []string{testToken}})
		if e, ok := err.(*api.Error); !ok || e.Code != api.CodeUsage || len(e.Hints) == 0 {
			t.Errorf("error = %#v", err)
		}
	})
}

func TestStoreDirs(t *testing.T) {
	t.Run("the directory is made, then the core is called", func(t *testing.T) {
		dir := t.TempDir()
		core := &fakeCore{answer: func(c call) (string, error) {
			// By the time the core runs, the place for its store exists.
			if info, err := os.Stat(filepath.Join(dir, c.Project)); err != nil || !info.IsDir() {
				t.Errorf("the core was called before the directory of %s existed: %v", c.Project, err)
			}
			return `{"ok":true}`, nil
		}}
		d := storeDirs{core: core, dataDir: dir}
		for range 2 { // the second call finds the directory in place
			res, err := d.Dispatch(context.Background(), "demo", api.OpReady, testMeta, json.RawMessage(`{}`))
			if err != nil || string(res) != `{"ok":true}` {
				t.Fatalf("Dispatch = %s, %v", res, err)
			}
		}
		if core.count() != 2 || core.calls[0].Project != "demo" || core.calls[0].Op != api.OpReady || core.calls[0].Meta != testMeta {
			t.Errorf("calls = %+v", core.calls)
		}
	})

	t.Run("a name that cannot be a project's makes no directory", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "data")
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		core := &fakeCore{}
		d := storeDirs{core: core, dataDir: dir}
		for _, name := range []string{"..", "../escape", "a/b", "", "UPPER", ".hidden", "a b"} {
			if _, err := d.Dispatch(context.Background(), name, api.OpReady, testMeta, nil); err != nil {
				t.Errorf("%q: %v", name, err)
			}
		}
		// The core still gets to say what is wrong with the name.
		if core.count() != 7 {
			t.Errorf("the core was called %d times, want 7", core.count())
		}
		if list, _ := os.ReadDir(dir); len(list) != 0 {
			t.Errorf("the data directory holds %v", list)
		}
		if list, _ := os.ReadDir(filepath.Dir(dir)); len(list) != 1 {
			t.Errorf("something was created beside the data directory: %v", list)
		}
	})

	t.Run("a directory that cannot be made is the server's failure, and the log says where", func(t *testing.T) {
		file := filepath.Join(t.TempDir(), "not-a-directory")
		if err := os.WriteFile(file, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		var logged []string
		core := &fakeCore{}
		d := storeDirs{core: core, dataDir: file, logf: func(format string, args ...any) {
			logged = append(logged, strings.TrimSpace(fmt.Sprintf(format, args...)))
		}}
		_, err := d.Dispatch(context.Background(), "demo", api.OpReady, testMeta, nil)
		e, ok := err.(*api.Error)
		if !ok || e.Code != api.CodeInternal || len(e.Hints) == 0 {
			t.Fatalf("error = %#v", err)
		}
		// The caller is told what failed, not where the server keeps its files.
		if strings.Contains(e.Message, file) || !strings.Contains(e.Message, "demo") {
			t.Errorf("message = %q", e.Message)
		}
		if len(logged) != 1 || !strings.Contains(logged[0], filepath.Join(file, "demo")) {
			t.Errorf("log = %q, want one line naming the directory", logged)
		}
		if core.count() != 0 {
			t.Errorf("the core was called although its store has no directory")
		}
	})
}

func TestServerLimits(t *testing.T) {
	srv := newHTTPServer(http.NotFoundHandler(), nil)
	if srv.ReadHeaderTimeout <= 0 || srv.ReadTimeout <= 0 || srv.WriteTimeout <= 0 || srv.IdleTimeout <= 0 {
		t.Errorf("a timeout is not set: header %v, read %v, write %v, idle %v", srv.ReadHeaderTimeout, srv.ReadTimeout, srv.WriteTimeout, srv.IdleTimeout)
	}
	if srv.MaxHeaderBytes <= 0 || srv.MaxHeaderBytes > 1<<20 {
		t.Errorf("MaxHeaderBytes = %d", srv.MaxHeaderBytes)
	}
	if DefaultAddr != "127.0.0.1:7878" {
		t.Errorf("DefaultAddr = %q", DefaultAddr)
	}
}

// A client that sends headers and then stalls is cut off by the read timeout instead of
// holding a connection for ever.
func TestSlowRequestIsCutOff(t *testing.T) {
	h, err := NewHandler(&fakeCore{}, Options{Tokens: []string{testToken}})
	if err != nil {
		t.Fatal(err)
	}
	srv := newHTTPServer(h, nil)
	srv.ReadTimeout = 200 * time.Millisecond
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go srv.Serve(ln)
	defer srv.Close()

	conn, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	// Promise a body and never send it.
	io.WriteString(conn, "POST /v1/demo/ready HTTP/1.1\r\nHost: 127.0.0.1\r\nAuthorization: Bearer "+testToken+"\r\nContent-Length: 100\r\n\r\n")
	start := time.Now()
	conn.SetReadDeadline(start.Add(10 * time.Second))
	reply, _ := io.ReadAll(conn)
	if waited := time.Since(start); waited > 5*time.Second {
		t.Fatalf("the server held a stalled request for %v", waited)
	}
	// It is told why when the server can still answer; otherwise the connection just closes.
	if len(reply) != 0 && !bytes.HasPrefix(reply, []byte("HTTP/1.1 400")) {
		t.Errorf("a stalled request got %q, want 400 or a closed connection", reply)
	}
}
