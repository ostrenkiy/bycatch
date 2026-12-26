// Package connector lets a chat app such as Claude or ChatGPT work with the inbox of the person who
// uses it: it answers the Model Context Protocol (MCP) over http with three tools for a chat
// (tools.go) and three more for a session that works in a repository (work.go).
//
// The protocol has two forms, and both apps move from one to the other at their own pace, so both
// are answered at one address: the one with a greeting (2025-03-26 to 2025-11-25) and the one where
// each request says everything about itself (2026-07-28). Nothing is remembered between requests in
// either. An answer is always one JSON document, never a stream.
//
// The package knows neither accounts nor files. Whoever serves it says who asks and hands over
// their inboxes (Visit), so there is no way from here to those of somebody else.
package connector

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/buffer"
)

// Visit is one request of an app for one person.
type Visit struct {
	App    string // Claude
	Person string // whose word an answer is
	Notes  Notes
}

// Notes are the inboxes of one person.
type Notes interface {
	// Projects lists those that have an inbox.
	Projects() ([]string, error)
	// Inbox is the one of a project. What is written there says by itself that it came through
	// the app.
	Inbox(project string) buffer.Buffer
}

// Options configure the handler.
type Options struct {
	// Open says who sends a request; done is called when it is over. An error of class
	// unauthorized sends the app to the sign-in.
	Open func(r *http.Request) (v Visit, done func(), err error)

	// Metadata is where an app reads who lets it in, and Scope what it has to ask for there.
	Metadata, Scope string

	Version string
	Now     func() time.Time
	Logf    func(format string, args ...any)
}

const (
	maxBody = 64 << 10

	modern = "2026-07-28"
	// The key names of the modern form.
	keyVersion = "io.modelcontextprotocol/protocolVersion"
	keyCaps    = "io.modelcontextprotocol/clientCapabilities"
	keyServer  = "io.modelcontextprotocol/serverInfo"

	codeParse       = -32700
	codeRequest     = -32600
	codeMethod      = -32601
	codeParams      = -32602
	codeInternal    = -32603
	codeHeader      = -32020
	codeUnsupported = -32022
)

// legacy are the versions with a greeting, newest first.
var legacy = []string{"2025-11-25", "2025-06-18", "2025-03-26"}

type message struct {
	Version string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type params struct {
	Meta      map[string]json.RawMessage `json:"_meta"`
	Version   string                     `json:"protocolVersion"` // of initialize
	Name      string                     `json:"name"`
	Arguments json.RawMessage            `json:"arguments"`
}

type fault struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

type handler struct{ Options }

// New returns the handler of the connector's one address.
func New(o Options) http.Handler {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Logf == nil {
		o.Logf = func(string, ...any) {}
	}
	return &handler{o}
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	head := w.Header()
	head.Set("Cache-Control", "no-store")
	head.Set("X-Content-Type-Options", "nosniff")
	v, done, err := h.Open(r)
	if err != nil {
		h.refuse(w, r, err)
		return
	}
	defer done()
	if r.Method != http.MethodPost {
		head.Set("Allow", http.MethodPost)
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		reply(w, http.StatusRequestEntityTooLarge, nil, nil, &fault{Code: codeRequest, Message: "the request is too long or broke off"})
		return
	}
	var m message
	if err := json.Unmarshal(body, &m); err != nil {
		reply(w, http.StatusBadRequest, nil, nil, &fault{Code: codeParse, Message: "send one JSON-RPC message"})
		return
	}
	if m.Version != "2.0" || m.Method == "" {
		reply(w, http.StatusBadRequest, nil, nil, &fault{Code: codeRequest, Message: "send one JSON-RPC request or notification"})
		return
	}
	if len(m.ID) == 0 { // a notification: none of them asks for anything here
		w.WriteHeader(http.StatusAccepted)
		return
	}
	if c := m.ID[0]; c != '"' && c != '-' && (c < '0' || c > '9') {
		reply(w, http.StatusBadRequest, nil, nil, &fault{Code: codeRequest, Message: "the id has to be a text or a number"})
		return
	}
	var p params
	if len(m.Params) > 0 && json.Unmarshal(m.Params, &p) != nil {
		reply(w, http.StatusBadRequest, m.ID, nil, &fault{Code: codeParams, Message: "the params cannot be read"})
		return
	}
	isModern, status, f := form(r.Header, m, p)
	if f != nil {
		reply(w, status, m.ID, nil, f)
		return
	}
	result, f := h.answer(r.Context(), v, m.Method, p, isModern)
	switch {
	case f != nil && f.Code == codeMethod && isModern:
		reply(w, http.StatusNotFound, m.ID, nil, f)
	default:
		reply(w, http.StatusOK, m.ID, result, f)
	}
}

// refuse answers a request that nobody can be found for. The header leads the app to the sign-in.
func (h *handler) refuse(w http.ResponseWriter, r *http.Request, err error) {
	e := api.AsError(err)
	switch e.Code {
	case api.CodeUnauthorized:
		say := `Bearer resource_metadata="` + h.Metadata + `", scope="` + h.Scope + `"`
		if r.Header.Get("Authorization") != "" {
			say += `, error="invalid_token"`
		}
		w.Header().Set("WWW-Authenticate", say)
		reply(w, http.StatusUnauthorized, nil, nil, &fault{Code: codeRequest, Message: "sign in first"})
	case api.CodeUnavailable:
		w.Header().Set("Retry-After", "600")
		reply(w, http.StatusServiceUnavailable, nil, nil, &fault{Code: codeInternal, Message: e.Message})
	default:
		h.Logf("the connector could not find out who asks: %s", e.Message)
		reply(w, http.StatusInternalServerError, nil, nil, &fault{Code: codeInternal, Message: "the server could not answer"})
	}
}

// form says whether a request has the modern form, and refuses one whose headers say something else
// than its body: a proxy may have gone by the headers.
func form(head http.Header, m message, p params) (isModern bool, status int, f *fault) {
	bad := func(code int, text string, data any) (bool, int, *fault) {
		return true, http.StatusBadRequest, &fault{Code: code, Message: text, Data: data}
	}
	var version string
	raw, inBody := p.Meta[keyVersion]
	_ = json.Unmarshal(raw, &version)
	header := head.Get("MCP-Protocol-Version")
	if !inBody {
		switch {
		case m.Method == "initialize" || header == "" || slices.Contains(legacy, header):
			return false, 0, nil
		case header == modern:
			return bad(codeHeader, "the header names "+modern+" and the body has no "+keyVersion, nil)
		}
		version = header
	}
	if version != modern {
		return bad(codeUnsupported, "Unsupported protocol version", map[string]any{"supported": append([]string{modern}, legacy...), "requested": cut(version, 40)})
	}
	if header != version {
		return bad(codeHeader, "MCP-Protocol-Version and the body do not name the same version", nil)
	}
	if head.Get("Mcp-Method") != m.Method {
		return bad(codeHeader, "Mcp-Method and the body do not name the same method", nil)
	}
	if m.Method == "tools/call" && decoded(head.Get("Mcp-Name")) != p.Name {
		return bad(codeHeader, "Mcp-Name and the body do not name the same tool", nil)
	}
	if _, ok := p.Meta[keyCaps]; !ok {
		return bad(codeParams, "_meta has no "+keyCaps, nil)
	}
	return true, 0, nil
}

// decoded reads a header value that may be wrapped as =?base64?...?=.
func decoded(s string) string {
	if in, ok := strings.CutPrefix(s, "=?base64?"); ok {
		if in, ok = strings.CutSuffix(in, "?="); ok {
			if data, err := base64.StdEncoding.DecodeString(in); err == nil {
				return string(data)
			}
		}
	}
	return s
}

func (h *handler) answer(ctx context.Context, v Visit, method string, p params, isModern bool) (any, *fault) {
	me := map[string]string{"name": brand.Name, "title": brand.Title, "version": h.Version}
	able := map[string]any{"tools": map[string]any{}}
	// full adds what the modern form wants in every result.
	full := func(result map[string]any, keep time.Duration) (any, *fault) {
		if isModern {
			result["resultType"] = "complete"
			result["_meta"] = map[string]any{keyServer: me}
			if keep > 0 {
				result["ttlMs"], result["cacheScope"] = keep.Milliseconds(), "public"
			}
		}
		return result, nil
	}
	switch {
	case method == "initialize" && !isModern:
		version := legacy[0]
		if slices.Contains(legacy, p.Version) {
			version = p.Version
		}
		return map[string]any{"protocolVersion": version, "capabilities": able, "serverInfo": me, "instructions": instructions}, nil
	case method == "ping" && !isModern:
		return map[string]any{}, nil
	case method == "server/discover" && isModern:
		return full(map[string]any{"supportedVersions": append([]string{modern}, legacy...), "capabilities": able, "instructions": instructions}, time.Hour)
	case method == "tools/list":
		return full(map[string]any{"tools": tools}, time.Hour)
	case method == "tools/call":
		run := calls[p.Name]
		if run == nil {
			return nil, &fault{Code: codeParams, Message: "there is no tool " + cut(p.Name, 40)}
		}
		text, err := run(call{ctx, v, h.Now()}, p.Arguments)
		if err != nil {
			text = h.told(err)
		}
		return full(map[string]any{"content": []any{map[string]string{"type": "text", "text": text}}, "isError": err != nil}, 0)
	}
	return nil, &fault{Code: codeMethod, Message: "there is no method " + cut(method, 40)}
}

// told is an error in words for the app, which reads them and tries again or tells the person.
func (h *handler) told(err error) string {
	var e *api.Error
	if !errors.As(err, &e) || e.Code == api.CodeInternal {
		h.Logf("the connector failed: %v", err)
		return "Nothing was changed: the server failed. Try it once more, then tell the person."
	}
	s := clean(e.Message) + "."
	for _, hint := range e.Hints {
		s += " " + clean(hint) + "."
	}
	return s
}

func reply(w http.ResponseWriter, status int, id json.RawMessage, result any, f *fault) {
	out := struct {
		Version string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id,omitempty"`
		Result  any             `json:"result,omitempty"`
		Error   *fault          `json:"error,omitempty"`
	}{"2.0", id, result, f}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(out)
}
