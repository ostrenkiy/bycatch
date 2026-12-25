package client

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/project"
)

var testMeta = api.Meta{Actor: "ana", Kind: api.KindPerson, Session: "s-1"}

// opRead and opWrite are two operations of an inbox.
const (
	opRead  = "inbox_list"
	opWrite = "inbox_add"
)

// listed is what the tests take from a result.
type listed struct {
	Items []struct {
		ID        int64     `json:"id"`
		Title     string    `json:"title"`
		CreatedAt time.Time `json:"created_at"`
	} `json:"items"`
	Total int `json:"total"`
}

// wantError asserts the class of err and that it carries a hint.
func wantError(t *testing.T, err error, code api.Code) *api.Error {
	t.Helper()
	if err == nil {
		t.Fatalf("got no error, want %s", code)
	}
	e, ok := err.(*api.Error)
	if !ok {
		t.Fatalf("error is %T, want *api.Error: %v", err, err)
	}
	if e.Code != code {
		t.Fatalf("error class = %s, want %s (%s)", e.Code, code, e.Message)
	}
	if len(e.Hints) == 0 {
		t.Fatalf("error %q has no hint", e.Message)
	}
	return e
}

func TestNew(t *testing.T) {
	c, err := New(Config{Project: "demo", Meta: testMeta, Server: "http://127.0.0.1:1", Token: "tok"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := c.(*HTTP); !ok {
		t.Errorf("New returned %T, want *HTTP", c)
	}
	_, err = New(Config{Project: "demo", Meta: testMeta})
	wantError(t, err, api.CodeUsage)
	_, err = New(Config{Project: "../x", Meta: testMeta, Server: "http://127.0.0.1:1"})
	wantError(t, err, api.CodeUsage)
}

// What is posted without arguments is an empty object, also when they are a nil pointer.
func TestNilArgsAndResult(t *testing.T) {
	var args string
	c, _ := serve(t, "tok", func(w http.ResponseWriter, r *http.Request) {
		var body api.Request
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		args = string(body.Args)
		io.WriteString(w, `{"result":{}}`)
	})
	var typedNil *listed
	for _, none := range []any{nil, typedNil} {
		if err := c.Call(context.Background(), opRead, none, nil); err != nil || args != "{}" {
			t.Errorf("sent as %s (%v), want {}", args, err)
		}
	}
	wantError(t, c.Call(context.Background(), opWrite, map[string]any{"f": func() {}}, nil), api.CodeInternal)
}

// Untyped numbers must not pass through float64: ids and counts above 2^53 would change.
func TestNumbersKeepTheirText(t *testing.T) {
	c, _ := serve(t, "tok", func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, `{"result":{"rows":[[9007199254740993,1.50,"x"]]}}`)
	})
	var res struct {
		Rows [][]any `json:"rows"`
	}
	if err := c.Call(context.Background(), opRead, nil, &res); err != nil {
		t.Fatal(err)
	}
	got, err := json.Marshal(res.Rows)
	if want := `[[9007199254740993,1.50,"x"]]`; err != nil || string(got) != want {
		t.Errorf("rows = %s (%v), want %s", got, err, want)
	}
}

// serve starts a loopback server with one handler and returns a client for it.
func serve(t *testing.T, token string, h http.HandlerFunc) (*HTTP, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c := NewHTTP(srv.URL, token, "demo", testMeta)
	t.Cleanup(func() { c.Close() })
	return c, srv
}

func TestHTTPCall(t *testing.T) {
	var got struct {
		method, path, auth, ctype string
		body                      api.Request
	}
	c, _ := serve(t, "sesame", func(w http.ResponseWriter, r *http.Request) {
		got.method, got.path = r.Method, r.URL.Path
		got.auth, got.ctype = r.Header.Get("Authorization"), r.Header.Get("Content-Type")
		if err := json.NewDecoder(r.Body).Decode(&got.body); err != nil {
			t.Errorf("request body: %v", err)
		}
		io.WriteString(w, `{"result":{"items":[{"id":41,"title":"Fix flaky login test","created_at":"2026-01-05T09:00:00Z"}],"total":14}}`)
	})

	var res listed
	if err := c.Call(context.Background(), opRead, map[string]any{"limit": 3, "labels": []string{"ci"}}, &res); err != nil {
		t.Fatal(err)
	}
	if got.method != http.MethodPost || got.path != "/v1/demo/inbox_list" {
		t.Errorf("request = %s %s, want POST /v1/demo/inbox_list", got.method, got.path)
	}
	if got.auth != "Bearer sesame" || got.ctype != "application/json" {
		t.Errorf("headers: Authorization %q, Content-Type %q", got.auth, got.ctype)
	}
	if got.body.Meta != testMeta || string(got.body.Args) != `{"labels":["ci"],"limit":3}` {
		t.Errorf("body = %+v %s", got.body.Meta, got.body.Args)
	}
	if res.Total != 14 || len(res.Items) != 1 || res.Items[0].ID != 41 {
		t.Errorf("result = %+v", res)
	}
	if want := time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC); !res.Items[0].CreatedAt.Equal(want) {
		t.Errorf("created_at = %v, want %v", res.Items[0].CreatedAt, want)
	}
}

func TestHTTPKeepsAPathPrefix(t *testing.T) {
	var path string
	c, srv := serve(t, "tok", func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		io.WriteString(w, `{"result":{}}`)
	})
	behindProxy := NewHTTP(srv.URL+"/team/backlog/", "tok", "demo", testMeta)
	defer behindProxy.Close()
	if err := behindProxy.Call(context.Background(), opRead, nil, nil); err != nil {
		t.Fatal(err)
	}
	if path != "/team/backlog/v1/demo/inbox_list" {
		t.Errorf("path = %q", path)
	}
	_ = c
}

// An error from the server has to arrive as the same *api.Error it sent: class, message and
// hints, so the command line exits as it would without a server.
func TestHTTPErrorArrivesIntact(t *testing.T) {
	want := &api.Error{Message: "it is not that way", Hints: []string{"x add \"Login test fails randomly\"", "x prime"}}
	statuses := map[api.Code]int{
		api.CodeUsage: 400, api.CodeUnauthorized: 401, api.CodeNotFound: 404,
		api.CodeRefused: 409, api.CodeConflict: 409, api.CodeUnavailable: 503, api.CodeInternal: 500,
	}
	for code, status := range statuses {
		t.Run(string(code), func(t *testing.T) {
			sent := *want
			sent.Code = code
			sent.Retryable = code == api.CodeUnavailable
			c, _ := serve(t, "tok", func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(status)
				json.NewEncoder(w).Encode(api.Response{Error: &sent})
			})
			err := c.Call(context.Background(), opWrite, nil, &listed{})
			got, ok := err.(*api.Error)
			if !ok {
				t.Fatalf("error is %T: %v", err, err)
			}
			expect := sent
			if code == api.CodeUnauthorized {
				// The client adds how to fix its own configuration, ahead of the server's hints.
				if len(got.Hints) != len(sent.Hints)+1 || !strings.Contains(got.Hints[0], project.EnvToken) {
					t.Fatalf("hints = %q", got.Hints)
				}
				expect.Hints = got.Hints
			}
			if !reflect.DeepEqual(*got, expect) {
				t.Errorf("error = %+v\nwant    %+v", *got, expect)
			}
			if got.Code.ExitCode() != code.ExitCode() {
				t.Errorf("exit code %d, want %d", got.Code.ExitCode(), code.ExitCode())
			}
		})
	}
}

func TestHTTPRepliesThatAreNotOurs(t *testing.T) {
	tests := []struct {
		name     string
		token    string
		handler  http.HandlerFunc
		wantCode api.Code
		wantIn   string
		notIn    string
	}{
		{
			name:  "a proxy's bad gateway page",
			token: "tok",
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusBadGateway)
				io.WriteString(w, "<html>bad gateway</html>")
			},
			wantCode: api.CodeUnavailable, wantIn: "502",
		},
		{
			name:     "a 401 without our envelope and no token configured",
			handler:  func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusUnauthorized) },
			wantCode: api.CodeUnauthorized, wantIn: "set " + project.EnvToken,
		},
		{
			name:     "a 401 without our envelope although a token was sent",
			token:    "wrong",
			handler:  func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusUnauthorized) },
			wantCode: api.CodeUnauthorized, wantIn: "does not accept the token",
		},
		{
			name:  "a redirect is reported, not followed",
			token: "tok",
			handler: func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/moved" {
					t.Error("the client followed the redirect")
				}
				w.Header().Set("Location", "https://elsewhere.example/moved")
				w.WriteHeader(http.StatusMovedPermanently)
			},
			wantCode: api.CodeUsage, wantIn: "https://elsewhere.example/moved",
		},
		{
			name:     "some other web server",
			token:    "tok",
			handler:  func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) },
			wantCode: api.CodeInternal, wantIn: "/healthz",
		},
		{
			name:     "a 200 that is not JSON",
			token:    "tok",
			handler:  func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "welcome") },
			wantCode: api.CodeInternal, wantIn: "/healthz",
		},
		{
			name:     "a 200 with nothing in it",
			token:    "tok",
			handler:  func(w http.ResponseWriter, r *http.Request) {},
			wantCode: api.CodeInternal, wantIn: "/healthz",
		},
		{
			// Not the token, which a server refuses with 401, and not a server of
			// ours, whose refusals say what they are: something in front of it.
			name:  "a 403 without our envelope is not about the token",
			token: "tok",
			handler: func(w http.ResponseWriter, r *http.Request) {
				http.Error(w, "<html>denied</html>", http.StatusForbidden)
			},
			wantCode: api.CodeUnauthorized, wantIn: "what stands in front of the server", notIn: project.EnvToken,
		},
		{
			name:     "a 200 that is JSON and no object",
			token:    "tok",
			handler:  func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, `[1,2,3]`) },
			wantCode: api.CodeInternal, wantIn: "/healthz",
		},
		{
			name:  "an error envelope without a class is not trusted",
			token: "tok",
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusTeapot)
				io.WriteString(w, `{"error":{"message":"x"}}`)
			},
			wantCode: api.CodeInternal, wantIn: "418",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _ := serve(t, tt.token, tt.handler)
			err := c.Call(context.Background(), opRead, nil, &listed{})
			e := wantError(t, err, tt.wantCode)
			all := e.Message + "\n" + strings.Join(e.Hints, "\n")
			if !strings.Contains(all, tt.wantIn) {
				t.Errorf("error %q %q does not mention %q", e.Message, e.Hints, tt.wantIn)
			}
			if tt.notIn != "" && strings.Contains(all, tt.notIn) {
				t.Errorf("error %q %q mentions %q", e.Message, e.Hints, tt.notIn)
			}
		})
	}
}

// A server of ours answers an operation with {"result":…} or {"error":{…}} and with
// nothing else. A 200 whose JSON holds neither is some other service's: a mock, a
// development server that answers every POST, the default route of a gateway. Taken
// for a result it would be an empty one: with the variable pointing at the wrong port,
// the inbox would look empty and a note would be written
// nowhere, exit 0, and the wrong address never mentioned.
func TestHTTPReplyThatIsNoEnvelopeIsNotAResult(t *testing.T) {
	for name, body := range map[string]string{
		"an empty object":                    `{}`,
		"some other service's JSON":          `{"status":"ok","data":[1,2,3]}`,
		"null":                               `null`,
		"an error object that says nothing":  `{"error":{}}`,
		"an error object without a class":    `{"error":{"message":"no"}}`,
		"an error object without a message":  `{"error":{"code":"conflict"}}`,
		"an error that is null, and nothing": `{"error":null}`,
		"a result under another name":        `{"Results":{"total":3}}`,
	} {
		t.Run(name, func(t *testing.T) {
			c, srv := serve(t, "tok", func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				io.WriteString(w, body)
			})
			res := listed{Total: -1}
			err := c.Call(context.Background(), opRead, nil, &res)
			e := wantError(t, err, api.CodeInternal)
			if !strings.Contains(e.Message, srv.URL) || !strings.Contains(e.Message, "neither the result of an operation nor an error") || !strings.Contains(e.Hints[0], srv.URL+"/healthz") {
				t.Errorf("error %q %q should name the address, say what the reply lacks and how to check the address", e.Message, e.Hints)
			}
			if res.Total != -1 || res.Items != nil {
				t.Errorf("the result was written to: %+v", res)
			}
		})
	}

	// What a server of ours sends stays what it was: a result that is null, for an
	// operation that returns nothing, and an error at status 200 that is one.
	for _, body := range []string{`{"result":null}`, `{"result":{}}`, `{"result":{"total":3},"error":null}`} {
		c, _ := serve(t, "tok", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, body) })
		if err := c.Call(context.Background(), opRead, nil, &listed{}); err != nil {
			t.Errorf("%s: %v", body, err)
		}
	}
	c, _ := serve(t, "tok", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"error":{"code":"conflict","message":"T-41 is held","hints":["x claim --next"]}}`)
	})
	if e := wantError(t, c.Call(context.Background(), opRead, nil, nil), api.CodeConflict); e.Message != "T-41 is held" {
		t.Errorf("an error at status 200: %+v", e)
	}
}

// The line about the token is added to a refused token and to nothing else. A server
// refuses a token with 401; what else it refuses in the same class (a host name it does
// not answer to, a request from another origin) it refuses with 403, without having
// looked at the token.
func TestHTTPBlamesTheTokenOnlyForARefusedToken(t *testing.T) {
	refusal := api.Errorf(api.CodeUnauthorized, "refused").Hint("the server's own hint")
	for status, wantTokenHint := range map[int]bool{http.StatusUnauthorized: true, http.StatusForbidden: false, http.StatusOK: false} {
		for _, token := range []string{"", "tok"} {
			c, _ := serve(t, token, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(status)
				json.NewEncoder(w).Encode(api.Response{Error: refusal})
			})
			e := wantError(t, c.Call(context.Background(), opRead, nil, nil), api.CodeUnauthorized)
			if got := strings.Contains(strings.Join(e.Hints, "\n"), project.EnvToken); got != wantTokenHint {
				t.Errorf("status %d, token %q: hints %q; a line about %s: %v, want %v", status, token, e.Hints, project.EnvToken, got, wantTokenHint)
			}
			if e.Hints[len(e.Hints)-1] != "the server's own hint" {
				t.Errorf("status %d: the server's hint is gone: %q", status, e.Hints)
			}
		}
	}
}

// An unreachable server is `unavailable` (retryable) and the hint names the URL.
func TestHTTPUnreachable(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := "http://" + ln.Addr().String()
	ln.Close() // nothing listens there now

	c := NewHTTP(addr, "tok", "demo", testMeta)
	defer c.Close()
	e := wantError(t, c.Call(context.Background(), opRead, nil, &listed{}), api.CodeUnavailable)
	if !e.Retryable {
		t.Error("an unreachable server should be retryable")
	}
	if !strings.Contains(e.Message, addr) || !strings.Contains(e.Hints[0], addr) {
		t.Errorf("message %q and first hint %q should name %s", e.Message, e.Hints[0], addr)
	}
	if e.Code.ExitCode() != api.ExitFailure {
		t.Errorf("exit code = %d", e.Code.ExitCode())
	}
}

func TestHTTPTimeoutAndInterrupt(t *testing.T) {
	release := make(chan struct{})
	c, _ := serve(t, "tok", func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	})
	defer close(release)

	t.Run("no answer in time", func(t *testing.T) {
		c.SetTimeout(50 * time.Millisecond)
		defer c.SetTimeout(DefaultTimeout)
		e := wantError(t, c.Call(context.Background(), opRead, nil, nil), api.CodeUnavailable)
		if !strings.Contains(e.Message, "no answer within 50ms") {
			t.Errorf("message = %q", e.Message)
		}
	})
	// A connection that could not be made in time was given up by the dialler, after
	// its own bound: the message does not name the bound on an answer, which nobody
	// waited for.
	t.Run("no connection in time", func(t *testing.T) {
		dial := &url.Error{Op: "Post", URL: "http://192.0.2.1:7878/v1/demo/ready", Err: &net.OpError{Op: "dial", Net: "tcp", Err: os.ErrDeadlineExceeded}}
		e := wantError(t, c.unreachable(context.Background(), dial), api.CodeUnavailable)
		if !strings.Contains(e.Message, "no connection could be made in time") || strings.Contains(e.Message, "within") {
			t.Errorf("message = %q", e.Message)
		}
	})
	t.Run("interrupted", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		time.AfterFunc(50*time.Millisecond, cancel)
		e := wantError(t, c.Call(ctx, opRead, nil, nil), api.CodeUnavailable)
		if !strings.Contains(e.Message, "interrupted") {
			t.Errorf("message = %q", e.Message)
		}
	})
}

func TestHTTPRefusesOversizedRequestWithoutSending(t *testing.T) {
	c, _ := serve(t, "tok", func(w http.ResponseWriter, r *http.Request) {
		t.Error("the request was sent")
	})
	big := map[string]string{"why": strings.Repeat("x", MaxRequestBytes)}
	wantError(t, c.Call(context.Background(), opWrite, big, nil), api.CodeUsage)
}

func TestHTTPSendsNoAuthorizationWithoutAToken(t *testing.T) {
	c, _ := serve(t, "", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := r.Header["Authorization"]; ok {
			t.Errorf("Authorization header sent without a token: %q", r.Header.Get("Authorization"))
		}
		io.WriteString(w, `{"result":{}}`)
	})
	if err := c.Call(context.Background(), opRead, nil, nil); err != nil {
		t.Fatal(err)
	}
}
