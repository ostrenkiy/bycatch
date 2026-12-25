// Package server exposes the core's operations over HTTP for cloud sandboxes and small
// teams:
//
//	POST /v1/{project}/{op}   Authorization: Bearer <token>
//	                          {"meta":{…},"args":{…}}  →  200 {"result":{…}}
//	                                                       or an error status with {"error":{…}}
//	GET  /healthz             200 ok, no token needed
//	POST /update              where it is switched on: ask for an update (Updates)
//
// The handler is a transport and nothing more: it checks who may call, bounds what it
// reads, and hands the same JSON the local client would hand to the core. Identity in
// meta is self-declared, exactly as in local mode; tokens gate access to the server.
// A key can be limited to some projects and can have a name, which the inbox writes on what
// comes with it.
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
	"net/netip"
	"runtime/debug"
	"strconv"
	"strings"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/clock"
	"github.com/ostrenkiy/bycatch/internal/inbox"
	"github.com/ostrenkiy/bycatch/internal/limit"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// Dispatcher is the one call the handler makes into the core. *core.Hub implements it;
// tests put a fake behind it.
type Dispatcher interface {
	Dispatch(ctx context.Context, project, op string, meta api.Meta, args json.RawMessage) (json.RawMessage, error)
}

// MaxBodyBytes bounds a request body. The clients enforce the same limit before they
// send, in local mode too, so the two modes accept the same requests.
const MaxBodyBytes = 1 << 20

// Options configure the handler.
type Options struct {
	// Tokens are bearer tokens that open every project and have no name; Keys can have
	// both. At least one of either is required.
	Tokens []string
	Keys   []Key

	// Loopback says the listener is bound to a loopback address. The handler then
	// refuses a Host header that is not a loopback name, so a web page that points a
	// name of its own at 127.0.0.1 cannot drive a local server.
	Loopback bool

	// Logf reports failures of the server itself (internal errors, panics). It never
	// receives a token or a request body. nil discards.
	Logf func(format string, args ...any)

	// AllowQuery lets the query operation run. Without it query is refused: one
	// statement written to hold many values can exhaust the server's memory, and any
	// holder of a token could send it.
	AllowQuery bool

	// Inbox answers the operations of the inbox of leftovers, which lies beside the
	// tracker. nil is a server that does not share it, and says so.
	Inbox Inbox

	// Updates answers /update. nil is a server that nobody can ask for an update.
	Updates *Updates

	// Accounts takes the place of the tokens, the keys and the Inbox above: every request
	// finds the inbox of its own key there. Such a server has no tracker.
	Accounts Accounts

	// More are further addresses with a check of their own of who calls, such as the connector for
	// chat apps.
	More map[string]http.Handler

	Clock clock.Clock // for the limits; nil is the system's
}

// EndPath is where a computer gives its own key back.
const EndPath = "/v1/end-key"

// Accounts finds what a request may use on a server for several people.
type Accounts interface {
	// Open checks the key of a request and returns it with the inboxes it opens. done is
	// called when the request is over.
	Open(r *http.Request) (key Key, box Inbox, done func(), err error)

	// End takes back the key that a request carries (EndPath).
	End(r *http.Request) error
}

// Inbox is a second Dispatcher, which says which operations are its own. *inbox.Hub
// implements it.
type Inbox interface {
	Dispatcher
	Has(op string) bool
}

// StatusFor maps an error class to its HTTP status. The client goes by the class in the
// body, so the status is for proxies, logs and other callers.
func StatusFor(code api.Code) int {
	switch code {
	case api.CodeUsage:
		return http.StatusBadRequest
	case api.CodeUnauthorized:
		return http.StatusUnauthorized
	case api.CodeNotFound:
		return http.StatusNotFound
	case api.CodeCandidates, api.CodeRefused, api.CodeConflict:
		return http.StatusConflict
	case api.CodeUnavailable:
		return http.StatusServiceUnavailable
	default:
		return http.StatusInternalServerError
	}
}

type handler struct {
	d     Dispatcher
	keys  keySet
	ops   map[string]bool
	logf  func(format string, args ...any)
	query bool // the query operation runs (Options.AllowQuery)
	inbox Inbox

	accounts Accounts
	limits   *limit.Limiter // of a server with keys; nil where Accounts count for themselves
}

// NewHandler returns the HTTP handler for d, which is not used where there are Accounts.
func NewHandler(d Dispatcher, opts Options) (http.Handler, error) {
	var keys keySet
	if opts.Accounts == nil {
		var err error
		if keys, err = newKeySet(opts.Tokens, opts.Keys); err != nil {
			return nil, err
		}
	}
	h := &handler{accounts: opts.Accounts, d: d, keys: keys, ops: map[string]bool{}, logf: opts.Logf, query: opts.AllowQuery, inbox: opts.Inbox}
	if h.logf == nil {
		h.logf = func(string, ...any) {}
	}
	for _, op := range api.Ops {
		h.ops[op] = true
	}
	if opts.Accounts == nil {
		h.limits = limit.New(opts.Clock)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", h.healthz)
	mux.HandleFunc("/v1/{project}/{op}", h.operation)
	if opts.Accounts != nil {
		mux.HandleFunc("POST "+EndPath, h.endKey)
	}
	for at, more := range opts.More {
		mux.Handle(at, more)
	}
	if opts.Updates != nil {
		mux.HandleFunc("/update", opts.Updates.handler(h.logf, h.refuseKey))
	}
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, api.Errorf(api.CodeNotFound, "nothing is served at %s", r.URL.Path).
			Hint("operations are POST /v1/{project}/{op}; GET /healthz says whether the server is up"))
	})

	// Browsers are the callers to keep out: a page on another origin must not be able
	// to post to a server on this machine with whatever it can guess.
	cop := http.NewCrossOriginProtection()
	cop.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusForbidden, api.Errorf(api.CodeUnauthorized, "cross-origin request refused").
			Hint("call the server from the command line or from a page it serves itself, not from another site"))
	}))
	var next http.Handler = cop.Handler(mux)
	if opts.Loopback {
		next = loopbackOnly(next)
	}
	return h.recovering(h.limited(next)), nil
}

// address is where a request comes from, as the limits count it. ok is false where that says
// nothing: a program on this machine, or a proxy that does not say who calls. There one caller would
// use up what everybody has.
func (h *handler) address(r *http.Request) (ip netip.Addr, ok bool) {
	ip = limit.Caller(r)
	return ip, h.limits != nil && ip.IsValid() && !ip.IsLoopback()
}

// limited refuses an address that asks without end, before anything is read for it. Accounts count
// for each account instead, because the cloud sessions of many people share addresses.
func (h *handler) limited(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ip, ok := h.address(r); ok && !h.limits.Hit(limit.Requests, limit.Network(ip)) {
			h.tooMany(w, ip, limit.Requests, "too many requests came from this address")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// refuseKey answers a request without a key that opens something. Wrong ones are counted after
// the look at the key, so somebody who shares the address and has the right one works on.
func (h *handler) refuseKey(w http.ResponseWriter, r *http.Request, e *api.Error) {
	if ip, ok := h.address(r); ok && !h.limits.Hit(limit.WrongKey, limit.Network(ip)) {
		h.tooMany(w, ip, limit.WrongKey, "too many wrong keys came from this address")
		return
	}
	w.Header().Set("WWW-Authenticate", "Bearer")
	writeError(w, http.StatusUnauthorized, e)
}

func (h *handler) tooMany(w http.ResponseWriter, ip netip.Addr, r limit.Rule, what string) {
	// Once in each window, or the log would be flooded in place of the server.
	if h.limits.Hit(limit.Rule{Name: "said " + r.Name, Max: 1, Per: r.Per}, limit.Network(ip)) {
		h.logf("%s, %s: refused for up to %s", what, limit.Rough(ip), r.Per)
	}
	w.Header().Set("Retry-After", strconv.Itoa(int(r.Per.Seconds())))
	writeError(w, http.StatusTooManyRequests, api.Errorf(api.CodeUnavailable, "%s", what).Hint("wait ten minutes"))
}

// recovering turns a panic below it into a 500 with the usual error body, so one bad
// request neither kills the connection without a word nor takes the server down.
func (h *handler) recovering(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			v := recover()
			if v == nil {
				return
			}
			if v == http.ErrAbortHandler {
				panic(v)
			}
			// The path is the caller's text, decoded: in quotes, so that a line break in
			// it cannot start a line of the log.
			h.logf("panic serving %s %q: %v\n%s", r.Method, r.URL.Path, v, debug.Stack())
			writeError(w, http.StatusInternalServerError, api.Errorf(api.CodeInternal, "the server failed while handling the request: %v", v).
				Hint("this is a bug in %s: report it with the command that caused it", brand.Title))
		}()
		next.ServeHTTP(w, r)
	})
}

// loopbackOnly refuses requests whose Host header does not name this machine.
//
// A browser is who this keeps out. Who it also meets is the reverse proxy or the tunnel
// that the design puts in front of a server for other machines to reach it: many hand
// on the Host header they were called with, the public name, and every request through
// them ends here. The refusal therefore says what repairs that setup, which is a
// setting of the proxy. It does not offer to start the server on another address: that
// ends the refusal by ending the check, and puts the port that speaks plain http on
// the network.
func loopbackOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isLoopbackHost(r.Host) {
			next.ServeHTTP(w, r)
			return
		}
		// The address this connection was accepted on is the one to reach the server
		// at, and the one a proxy forwards to.
		at, upstream := "127.0.0.1 or localhost", "the address it forwards to"
		if addr, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr); ok {
			at, upstream = "http://"+addr.String(), upstream+" ("+addr.String()+")"
		}
		e := api.Errorf(api.CodeUnauthorized, "this server listens on a loopback address and does not answer to the host name %q", r.Host)
		local := fmt.Sprintf("on the machine the server runs on, reach it as %s", at)
		if viaProxy(r) {
			// What is most likely wrong comes first.
			e.Hint("the request came through a reverse proxy or a tunnel that hands on the host name it was called by: have it send the Host header of %s instead", upstream).
				Hint("%s", local)
		} else {
			e.Hint("%s", local).
				Hint("if a reverse proxy or a tunnel stands in front of it, have that send the Host header of %s, not the name it was called by", upstream)
		}
		writeError(w, http.StatusForbidden, e)
	})
}

// viaProxy reports whether a request carries one of the headers a proxy adds to what
// it hands on. It only chooses the order of two hints.
func viaProxy(r *http.Request) bool {
	for _, name := range []string{"Forwarded", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto", "X-Real-Ip", "Via"} {
		if r.Header.Get(name) != "" {
			return true
		}
	}
	return false
}

// isLoopbackHost reports whether a Host header value names the local machine:
// localhost, a name under .localhost, or a loopback IP address, with or without a port.
func isLoopbackHost(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func (h *handler) healthz(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		writeError(w, http.StatusMethodNotAllowed, api.Errorf(api.CodeUsage, "%s is not allowed on /healthz", r.Method).
			Hint("use GET /healthz"))
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	io.WriteString(w, "ok\n")
}

func (h *handler) operation(w http.ResponseWriter, r *http.Request) {
	// The token comes first: without one a caller learns nothing, not even which
	// projects or operations exist.
	key, box, done, e := h.authorize(r)
	if e != nil {
		if e.Code != api.CodeUnauthorized {
			writeError(w, StatusFor(e.Code), e)
			return
		}
		h.refuseKey(w, r, e)
		return
	}
	defer done()
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeError(w, http.StatusMethodNotAllowed, api.Errorf(api.CodeUsage, "%s is not allowed here", r.Method).
			Hint("operations are POST /v1/{project}/{op}"))
		return
	}
	name, op := r.PathValue("project"), r.PathValue("op")
	// The name becomes a directory name in the data directory: nothing that could leave it.
	if !project.ValidName(name) {
		writeError(w, http.StatusBadRequest, api.Errorf(api.CodeUsage, "%q cannot name a project", name).
			Hint("use 1 to 64 of a-z, 0-9, dot, dash and underscore, starting with a letter or digit"))
		return
	}
	// The file that asks for an update lies beside the folders of the projects. Reserved on every
	// server, so that switching updates on never finds a project in its place.
	if name == UpdateAskedFile {
		writeError(w, http.StatusBadRequest, api.Errorf(api.CodeUsage, "the server uses the name %s itself", name).
			Hint("give the project another name"))
		return
	}
	// Before anything that depends on the project or the operation, and in the same words
	// for a project that is not there.
	if !key.opens(name) {
		writeError(w, http.StatusForbidden, api.Errorf(api.CodeUnauthorized, "this key does not open the project %s", name).
			Hint("whoever runs the server can add the project to the key"))
		return
	}
	d := h.d
	if box != nil && box.Has(op) {
		d = box
	} else if h.accounts != nil && h.ops[op] {
		writeError(w, StatusFor(api.CodeRefused), api.Errorf(api.CodeRefused, "this server keeps the inbox of leftovers and has no tracker").
			Hint("use the tracker with %s unset", brand.Env("SERVER")))
		return
	} else if box == nil && inbox.Is(op) {
		writeError(w, StatusFor(api.CodeRefused), api.Errorf(api.CodeRefused, "this server does not share the inbox of leftovers").
			Hint("whoever runs the server can turn that on: %s", brand.Cmd("serve", "--inbox")))
		return
	} else if !h.ops[op] {
		writeError(w, http.StatusBadRequest, api.Errorf(api.CodeUsage, "this server has no operation %q", op).
			Hint("the client may be newer than the server: compare %s on both", brand.Cmd("version")))
		return
	}
	if op == api.OpQuery && !h.query {
		writeError(w, StatusFor(api.CodeRefused), queryRefused())
		return
	}

	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxBodyBytes))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, api.Errorf(api.CodeUsage, "the request is larger than %d KiB", MaxBodyBytes/1024).
				Hint("shorten the text: keep long output in a file and name the file in the text"))
			return
		}
		writeError(w, http.StatusBadRequest, api.Errorf(api.CodeUsage, "the request body could not be read: %v", err).
			Hint("send the request again"))
		return
	}
	req, e := decodeRequest(body)
	if e != nil {
		writeError(w, http.StatusBadRequest, e)
		return
	}

	result, err := d.Dispatch(inbox.WithKey(r.Context(), key.Name), name, op, req.Meta, req.Args)
	if err != nil {
		e := api.AsError(err)
		if e.Code == api.CodeInternal {
			h.logf("%s/%s failed: %s", name, op, e.Message)
		}
		writeError(w, StatusFor(e.Code), e)
		return
	}
	if len(bytes.TrimSpace(result)) == 0 {
		result = json.RawMessage("null")
	}
	if !json.Valid(result) {
		h.logf("%s/%s returned a result that is not JSON", name, op)
		writeError(w, http.StatusInternalServerError, api.Errorf(api.CodeInternal, "operation %s returned a result that is not JSON", op).
			Hint("this is a bug in %s: report it with the command that caused it", brand.Title))
		return
	}
	// The result is written as the core produced it, byte for byte.
	setJSONHeaders(w)
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(`{"result":`))
	w.Write(result)
	w.Write([]byte("}\n"))
}

// authorize checks the bearer token and returns the key it is, and the inbox it opens.
func (h *handler) authorize(r *http.Request) (*Key, Inbox, func(), *api.Error) {
	if h.accounts != nil {
		key, box, done, err := h.accounts.Open(r)
		if err != nil {
			return nil, nil, nil, h.keyError(err)
		}
		return &key, box, done, nil
	}
	scheme, token, ok := strings.Cut(strings.TrimSpace(r.Header.Get("Authorization")), " ")
	token = strings.TrimSpace(token)
	if !ok || !strings.EqualFold(scheme, "Bearer") || token == "" {
		return nil, nil, nil, api.Errorf(api.CodeUnauthorized, "the request carries no bearer token").
			Hint("send the header Authorization: Bearer TOKEN, with a token this server was started with")
	}
	key := h.keys.match(token)
	if key == nil {
		return nil, nil, nil, api.Errorf(api.CodeUnauthorized, "the bearer token is not one this server accepts").
			Hint("use a token this server was started with (%s, or its token file)", project.EnvServeTokens)
	}
	return key, h.inbox, func() {}, nil
}

// keyError is what a caller is told about an error of Accounts.
func (h *handler) keyError(err error) *api.Error {
	e := api.AsError(err)
	if e.Code == api.CodeInternal {
		h.logf("a key could not be checked: %s", e.Message)
		e = api.Errorf(api.CodeInternal, "the server could not check the key").Hint("run the command again; if it fails again, tell whoever runs the server")
	}
	return e
}

func (h *handler) endKey(w http.ResponseWriter, r *http.Request) {
	if err := h.accounts.End(r); err != nil {
		e := h.keyError(err)
		status := StatusFor(e.Code)
		if e.Code == api.CodeUnauthorized {
			status = http.StatusUnauthorized
		}
		writeError(w, status, e)
		return
	}
	setJSONHeaders(w)
	io.WriteString(w, `{"result":true}`+"\n")
}

// decodeRequest reads the envelope and checks what the core would otherwise trust:
// identity is self-declared, but it still has to be an identity.
func decodeRequest(body []byte) (*api.Request, *api.Error) {
	bad := func(format string, args ...any) *api.Error {
		return api.Errorf(api.CodeUsage, "the request body is not usable: "+format, args...).
			Hint(`send {"meta":{"actor":"NAME","kind":"agent","session":"ID"},"args":{…}}, where kind is %s or %s`, api.KindPerson, api.KindAgent)
	}
	var req api.Request
	dec := json.NewDecoder(bytes.NewReader(body))
	if err := dec.Decode(&req); err != nil {
		return nil, bad("%v", err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, bad("there is something after the JSON document")
	}
	if strings.TrimSpace(req.Meta.Actor) == "" {
		return nil, bad("meta.actor is missing")
	}
	if req.Meta.Kind != api.KindPerson && req.Meta.Kind != api.KindAgent {
		return nil, bad("meta.kind is %q, want %s or %s", req.Meta.Kind, api.KindPerson, api.KindAgent)
	}
	if strings.TrimSpace(req.Meta.Session) == "" {
		return nil, bad("meta.session is missing")
	}
	args := bytes.TrimSpace(req.Args)
	switch {
	case len(args) == 0 || bytes.Equal(args, []byte("null")):
		req.Args = json.RawMessage("{}")
	case args[0] != '{':
		return nil, bad("args has to be an object")
	}
	return &req, nil
}

func setJSONHeaders(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
}

// writeError sends the error envelope. HTML escaping is off because the text is read by
// people and agents; the content type and nosniff keep a browser from rendering it.
func writeError(w http.ResponseWriter, status int, e *api.Error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(api.Response{Error: e}); err != nil {
		buf.Reset()
		fmt.Fprintf(&buf, `{"error":{"code":%q,"message":"the error could not be encoded"}}`+"\n", api.CodeInternal)
		status = http.StatusInternalServerError
	}
	setJSONHeaders(w)
	w.WriteHeader(status)
	w.Write(buf.Bytes())
}

// queryRefused is the answer to query on a server that was not started with
// --allow-query. SQL is checked for being read-only, not for what it costs: one
// statement can be written to build values without end, and on a server any holder of
// a token could send it. Where the store is, a query costs only the one who runs it.
func queryRefused() *api.Error {
	return api.Errorf(api.CodeRefused, "this server does not run query: one statement can be written to hold enough values to exhaust its memory").
		Hint("on the machine that holds the store, run the query with %s unset: %s", brand.Env("SERVER"), brand.Cmd("query", `"SELECT ..."`)).
		Hint("or restart the server with %s", brand.Cmd("serve", "--allow-query"))
}
