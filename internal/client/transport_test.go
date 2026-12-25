package client

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/project"
	"github.com/ostrenkiy/bycatch/internal/server"
)

// The tests in this file hold the client to DESIGN section 8: the token goes to the
// server the environment names and nowhere else, and never over plain http to another
// machine.

// spy is a transport that records what the client tried to send instead of sending it.
type spy struct {
	mu   sync.Mutex
	reqs []*http.Request
}

func (s *spy) RoundTrip(r *http.Request) (*http.Response, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reqs = append(s.reqs, r)
	return &http.Response{
		StatusCode: http.StatusOK,
		Status:     "200 OK",
		Header:     http.Header{"Content-Type": {"application/json"}},
		Body:       io.NopCloser(strings.NewReader(`{"result":{}}`)),
		Request:    r,
	}, nil
}

func (s *spy) sent() []*http.Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]*http.Request(nil), s.reqs...)
}

// spied returns a client for server whose requests end in a spy: nothing is resolved
// and nothing is dialled, so an address that names another machine can be tested.
func spied(t *testing.T, server, token string) (*HTTP, *spy) {
	t.Helper()
	c := NewHTTP(server, token, "demo", testMeta)
	t.Cleanup(func() { c.Close() })
	s := &spy{}
	c.hc.Transport = s
	return c, s
}

func TestHTTPRefusesToSendTheTokenInClearText(t *testing.T) {
	const token = "sesame-do-not-leak"
	remote := []string{
		"http://backlog.example",
		"http://backlog.example:7878",
		"http://backlog.example:7878/team",
		"HTTP://BACKLOG.EXAMPLE:7878",
		"http://10.0.0.5:7878",
		"http://192.168.1.20:7878",
		"http://0.0.0.0:7878",
		"http://[::]:7878",
		"http://[2001:db8::1]:7878",
		"http://[::ffff:127.0.0.1]:7878",
		"http://app.localhost:7878",
		"http://localhost.example:7878",
		"http://127.0.0.1.example:7878",
		"http://127.1:7878",
		"http://2130706433:7878",
	}
	for _, server := range remote {
		t.Run(server, func(t *testing.T) {
			c, s := spied(t, server, token)
			err := c.Call(context.Background(), api.OpReady, api.ReadyArgs{}, &api.ReadyResult{})
			e := wantError(t, err, api.CodeUsage)
			if e.Code.ExitCode() != api.ExitUsage {
				t.Errorf("exit code %d, want %d", e.Code.ExitCode(), api.ExitUsage)
			}
			// Raised before any connection is made: the transport never saw a request.
			if sent := s.sent(); len(sent) != 0 {
				t.Fatalf("%d requests were handed to the transport; the first carried Authorization %q", len(sent), sent[0].Header.Get("Authorization"))
			}
			if !strings.Contains(e.Message, project.EnvServer) || !strings.Contains(e.Message, project.EnvToken) || !strings.Contains(e.Message, "clear text") {
				t.Errorf("message %q should name the two variables and say why", e.Message)
			}
			if n := len(e.Hints); n < 2 || !strings.Contains(e.Hints[n-2], "https") || !strings.Contains(e.Hints[n-1], "tunnel to localhost") {
				t.Errorf("hints %q should offer https, then a tunnel to localhost", e.Hints)
			}
			if all := e.Message + strings.Join(e.Hints, " "); strings.Contains(all, token) {
				t.Errorf("the error repeats the token: %s", all)
			}
		})
	}
}

func TestHTTPSendsTheTokenOverHTTPSAndToLoopback(t *testing.T) {
	for _, server := range []string{
		"https://backlog.example",
		"https://backlog.example:8443/team",
		"https://10.0.0.5",
		"http://127.0.0.1:7878",
		"http://127.9.9.9:7878",
		"http://localhost:7878",
		"http://LocalHost.:7878",
		"http://[::1]:7878",
	} {
		c, s := spied(t, server, "sesame")
		if err := c.Call(context.Background(), api.OpExport, nil, nil); err != nil {
			t.Errorf("%s: %v", server, err)
			continue
		}
		sent := s.sent()
		if len(sent) != 1 || sent[0].Header.Get("Authorization") != "Bearer sesame" {
			t.Errorf("%s: %d requests, Authorization %q", server, len(sent), sent[0].Header.Get("Authorization"))
			continue
		}
		// It went to the host the address names, by the scheme it names.
		if want := strings.ToLower(server[:strings.Index(server, "://")]); sent[0].URL.Scheme != want {
			t.Errorf("%s: the request used scheme %q", server, sent[0].URL.Scheme)
		}
		if !strings.HasSuffix(sent[0].URL.Path, "/v1/demo/export") {
			t.Errorf("%s: the request went to %s", server, sent[0].URL)
		}
	}
}

// With no token there is nothing to protect: plain http to any host stays allowed, and
// no Authorization header is made up.
func TestHTTPWithoutATokenMayUsePlainHTTP(t *testing.T) {
	for _, server := range []string{"http://backlog.example:7878", "http://10.0.0.5", "http://127.0.0.1:7878", "https://backlog.example"} {
		c, s := spied(t, server, "")
		if err := c.Call(context.Background(), api.OpExport, nil, nil); err != nil {
			t.Errorf("%s: %v", server, err)
			continue
		}
		sent := s.sent()
		if len(sent) != 1 {
			t.Fatalf("%s: %d requests", server, len(sent))
		}
		if _, ok := sent[0].Header["Authorization"]; ok {
			t.Errorf("%s: an Authorization header was sent without a token", server)
		}
	}
}

// An address with credentials in it, or with a scheme that is not http or https, is a
// usage error before anything is sent: net/http would turn the first into a Basic
// Authorization header and the second into a confusing transport failure.
func TestHTTPRefusesAnAddressThatIsNotOne(t *testing.T) {
	tests := []struct {
		name, server string
		wantIn       string
		secrets      []string
	}{
		{"credentials", "https://ana:hunter2@backlog.example", "credentials", []string{"hunter2", "ana:"}},
		{"credentials on loopback", "http://ana:hunter2@127.0.0.1:7878", "credentials", []string{"hunter2", "ana:"}},
		{"a user name alone", "https://ana@backlog.example", "credentials", nil},
		{"a loopback address dressed as a user", "http://127.0.0.1@backlog.example", "credentials", nil},
		{"ftp", "ftp://backlog.example", "http:// or https://", nil},
		{"a file", "file:///etc/passwd", "http:// or https://", nil},
		{"a socket", "unix:///var/run/x.sock", "http:// or https://", nil},
		{"no scheme", "backlog.example:7878", "http:// or https://", nil},
		{"a query", "https://backlog.example/?next=1", "a query", nil},
		{"a fragment", "https://backlog.example/#x", "a fragment", nil},
		{"no host", "https://", "no host", nil},
		{"an empty port", "http://127.0.0.1:", "the port after the colon is empty", nil},
		{"an empty port on another machine", "https://backlog.example:", "the port after the colon is empty", nil},
		// A port that no machine has is not left to the dial to find out: that failure
		// is class unavailable, retryable, with the hint to check that a server is
		// running there, and an agent can follow it for ever.
		{"a port past the last one", "http://127.0.0.1:65536", "its port is above 65535", nil},
		{"a port with a digit too many", "http://localhost:78780", "its port is above 65535", nil},
		{"a port past the last one, on another machine", "https://backlog.example:443443", "its port is above 65535", nil},
		{"a port past the last one, on the IPv6 loopback", "http://[::1]:100000", "its port is above 65535", nil},
		{"port 0", "http://127.0.0.1:0", "its port is 0", nil},
		{"nothing", "", "http:// or https://", nil},
	}
	for _, tt := range tests {
		for _, token := range []string{"", "sesame"} {
			t.Run(tt.name, func(t *testing.T) {
				c, s := spied(t, tt.server, token)
				err := c.Call(context.Background(), api.OpReady, nil, nil)
				e := wantError(t, err, api.CodeUsage)
				if e.Retryable {
					t.Errorf("the refusal of %s is marked as worth trying again", tt.server)
				}
				if len(s.sent()) != 0 {
					t.Fatalf("a request was sent to %s", tt.server)
				}
				all := e.Message + "\n" + strings.Join(e.Hints, "\n")
				if !strings.Contains(e.Message, project.EnvServer) || !strings.Contains(all, tt.wantIn) {
					t.Errorf("error %q %q should name %s and mention %q", e.Message, e.Hints, project.EnvServer, tt.wantIn)
				}
				for _, secret := range tt.secrets {
					if strings.Contains(all, secret) {
						t.Errorf("the error repeats %q: %s", secret, all)
					}
				}
			})
		}
	}
}

// A token that cannot travel in a header is never sent: net/http refuses to write the
// header. Left to the transport, that failure reads as a server that is down: class
// unavailable, marked retryable, with hints to check that a server is running. An agent
// that goes by the class would try again for ever, and nothing it is told to check is
// what is wrong. The client says what is wrong instead, before a request is built: a
// usage error that names the variable and does not repeat the token. The usual way to
// get such a token is a file with Windows line ends read into the variable.
func TestHTTPRefusesATokenThatCannotBeSent(t *testing.T) {
	for name, token := range map[string]string{
		"a carriage return at the end": "sesame-0123\r",
		"a line break in the middle":   "sesame\n0123",
		"a delete":                     "sesame\x7f0123",
		"a space":                      "sesame 0123",
		"a letter that is not ASCII":   "sésame-0123",
	} {
		t.Run(name, func(t *testing.T) {
			var mu sync.Mutex
			var seen []string
			c, _ := serve(t, token, func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				seen = append(seen, r.Header.Get("Authorization"))
				io.WriteString(w, `{"result":{}}`)
			})
			err := c.Call(context.Background(), api.OpExport, nil, nil)
			e := wantError(t, err, api.CodeUsage)
			all := e.Message + "\n" + strings.Join(e.Hints, "\n")
			if e.Retryable || !strings.HasPrefix(e.Message, project.EnvToken+" has ") || !strings.Contains(e.Message, "nothing was sent") {
				t.Errorf("want a usage error that names %s and is not retryable: the token can never be sent, and trying again changes nothing\n  message: %s\n  hints: %q",
					project.EnvToken, e.Message, e.Hints)
			}
			if strings.Contains(all, "sesame") || strings.Contains(all, "0123") {
				t.Errorf("the error repeats the token: %q", all)
			}
			mu.Lock()
			defer mu.Unlock()
			if len(seen) != 0 {
				t.Errorf("the server received a request: %q", seen)
			}
		})
	}

	// The client holds the same line as the configuration (project.CheckToken), and
	// what a token can be it sends as it is.
	const odd = "A-Z_a-z.0-9~+/=!#$%&'()*,:;<>?@[]^`{|}"
	var got string
	c, _ := serve(t, odd, func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("Authorization")
		io.WriteString(w, `{"result":{}}`)
	})
	if err := c.Call(context.Background(), api.OpExport, nil, nil); err != nil || got != "Bearer "+odd {
		t.Errorf("a token of punctuation: %v, the server saw %q", err, got)
	}
}

// A redirect is reported, never followed: a host the environment did not name is not
// shown the token, nor the request, whatever kind of redirect it is.
func TestHTTPRedirectNeverReceivesTheToken(t *testing.T) {
	var mu sync.Mutex
	var elsewhere []string // what the other host was sent
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		elsewhere = append(elsewhere, r.Method+" "+r.URL.Path+" Authorization="+r.Header.Get("Authorization"))
		io.WriteString(w, `{"result":{}}`)
	}))
	defer other.Close()

	// The same listener under another host name, and under its own: a redirect to
	// another host, and one to another port of the same host.
	targets := map[string]string{
		"another host": strings.Replace(other.URL, "127.0.0.1", "localhost", 1),
		"another port": other.URL,
	}
	for what, target := range targets {
		for _, status := range []int{http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther, http.StatusTemporaryRedirect, http.StatusPermanentRedirect} {
			var first []string
			c, _ := serve(t, "sesame", func(w http.ResponseWriter, r *http.Request) {
				first = append(first, r.Header.Get("Authorization"))
				w.Header().Set("Location", target+r.URL.Path)
				w.WriteHeader(status)
			})
			err := c.Call(context.Background(), api.OpClaim, api.ClaimArgs{Next: true}, &api.ClaimResult{})
			e := wantError(t, err, api.CodeUsage)
			if !strings.Contains(e.Message, "redirect") || !strings.Contains(strings.Join(e.Hints, " "), target) {
				t.Errorf("%s, %d: error %q %q should say that the address redirects, and where to", what, status, e.Message, e.Hints)
			}
			if len(first) != 1 || first[0] != "Bearer sesame" {
				t.Errorf("%s, %d: the named server saw %q, want one request with the token", what, status, first)
			}
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(elsewhere) != 0 {
		t.Errorf("the redirect target received %d requests: %q", len(elsewhere), elsewhere)
	}
}

// The check is made on every call, not once: a client is not trusted more for having
// been allowed before.
func TestHTTPChecksEveryCall(t *testing.T) {
	c, s := spied(t, "http://backlog.example:7878", "sesame")
	for range 3 {
		wantError(t, c.Call(context.Background(), api.OpReady, nil, nil), api.CodeUsage)
	}
	if len(s.sent()) != 0 {
		t.Errorf("%d requests were sent", len(s.sent()))
	}
}

// Plain http to this machine stays on this machine. The name localhost, in any
// spelling that counts, is dialled as the loopback address and never looked up.
func TestLocalhostIsDialledAsLoopback(t *testing.T) {
	var dialled []string
	refuse := map[string]bool{}
	dial := localhostIsLoopback(func(_ context.Context, network, addr string) (net.Conn, error) {
		dialled = append(dialled, network+" "+addr)
		if refuse[addr] {
			return nil, errors.New("connection refused: " + addr)
		}
		c, _ := net.Pipe()
		return c, nil
	})
	try := func(addr string) error {
		conn, err := dial(context.Background(), "tcp", addr)
		if conn != nil {
			conn.Close()
		}
		return err
	}

	for addr, want := range map[string]string{
		"localhost:7878":         "tcp 127.0.0.1:7878",
		"LOCALHOST:7878":         "tcp 127.0.0.1:7878",
		"LocalHost.:80":          "tcp 127.0.0.1:80",
		"127.0.0.1:7878":         "tcp 127.0.0.1:7878", // addresses go through as they are
		"127.9.9.9:7878":         "tcp 127.9.9.9:7878",
		"[::1]:7878":             "tcp [::1]:7878",
		"backlog.example:443":    "tcp backlog.example:443", // and so does every other host
		"app.localhost:7878":     "tcp app.localhost:7878",
		"localhost.example:7878": "tcp localhost.example:7878",
		"no-port-here":           "tcp no-port-here",
	} {
		dialled = nil
		if err := try(addr); err != nil {
			t.Errorf("%s: %v", addr, err)
		}
		if len(dialled) != 1 || dialled[0] != want {
			t.Errorf("%s was dialled as %q, want %q", addr, dialled, want)
		}
	}

	// Nothing listens on 127.0.0.1: the other loopback address is tried.
	dialled, refuse = nil, map[string]bool{"127.0.0.1:7878": true}
	if err := try("localhost:7878"); err != nil {
		t.Errorf("with only ::1 listening: %v", err)
	}
	if want := []string{"tcp 127.0.0.1:7878", "tcp [::1]:7878"}; !reflect.DeepEqual(dialled, want) {
		t.Errorf("dialled %q, want %q", dialled, want)
	}
	// Nothing listens at all: the error is the first one, about the usual address.
	dialled, refuse = nil, map[string]bool{"127.0.0.1:7878": true, "[::1]:7878": true}
	if err := try("localhost:7878"); err == nil || !strings.Contains(err.Error(), "127.0.0.1:7878") {
		t.Errorf("with nothing listening: %v", err)
	}
	if len(dialled) != 2 {
		t.Errorf("dialled %q", dialled)
	}
}

// A request to this machine takes no proxy, in whatever spelling the machine is named:
// over plain http a proxy would be handed the token as it is.
func TestLoopbackRequestsTakeNoProxy(t *testing.T) {
	var mu sync.Mutex
	var proxied []string
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		proxied = append(proxied, r.Method+" "+r.RequestURI+" Authorization="+r.Header.Get("Authorization"))
		io.WriteString(w, `{"result":{}}`)
	}))
	defer proxy.Close()
	proxyURL, err := url.Parse(proxy.URL)
	if err != nil {
		t.Fatal(err)
	}
	// The environment asks for a proxy for everything.
	saved := envProxy
	envProxy = func(*http.Request) (*url.URL, error) { return proxyURL, nil }
	defer func() { envProxy = saved }()

	var direct []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		direct = append(direct, r.Host+" "+r.Header.Get("Authorization"))
		io.WriteString(w, `{"result":{}}`)
	}))
	defer srv.Close()
	port := srv.URL[strings.LastIndex(srv.URL, ":"):]

	// The listener is on 127.0.0.1; every spelling of this machine reaches it directly.
	for _, host := range []string{"127.0.0.1", "localhost", "LOCALHOST", "LocalHost."} {
		c := NewHTTP("http://"+host+port, "sesame", "demo", testMeta)
		if err := c.Call(context.Background(), api.OpExport, nil, nil); err != nil {
			t.Errorf("%s: %v", host, err)
		}
		c.Close()
	}
	mu.Lock()
	if len(direct) != 4 || len(proxied) != 0 {
		t.Errorf("reached the server directly %d times %q; through the proxy %q", len(direct), direct, proxied)
	}
	for _, got := range direct {
		if !strings.HasSuffix(got, " Bearer sesame") {
			t.Errorf("the server saw %q", got)
		}
	}
	mu.Unlock()

	// Another host still goes through the proxy the environment names. Over plain http
	// it can only be a request without a token.
	c := NewHTTP("http://backlog.example:7878", "", "demo", testMeta)
	defer c.Close()
	if err := c.Call(context.Background(), api.OpExport, nil, nil); err != nil {
		t.Errorf("through the proxy: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(proxied) != 1 || proxied[0] != "POST http://backlog.example:7878/v1/demo/export Authorization=" {
		t.Errorf("the proxy saw %q", proxied)
	}
}

// The address is checked twice, when the configuration is resolved (project.Load) and
// again by the client on every call. The two agree. An address the configuration takes
// is one the client calls, at the host and the port it names; one the configuration
// refuses, the client refuses in the same words. The client never turns an address
// down for a reason of its own, which would be a reason the user cannot act on.
func TestClientAndConfigurationAgreeOnTheAddress(t *testing.T) {
	root := t.TempDir()
	for _, server := range []string{
		"http://127.0.0.1:7878", "http://127.0.0.1:7878/", " http://127.0.0.1:7878 ", "http://127.0.0.1", "http://127.0.0.1:80",
		"http://127.0.0.1:1", "http://127.0.0.1:07878", "http://localhost:7878", "HTTP://LOCALHOST:7878/team/", "http://[::1]:7878", "http://[::1]:65535",
		"https://backlog.example", "https://backlog.example:443", "https://backlog.example:8443/a/b//", "https://BACKLOG.example.",
		// An empty port is what http://127.0.0.1:$PORT comes to without the variable.
		// net/http drops the colon when it builds the request, so the address that is
		// called would not be the one that was checked: it is refused where addresses
		// are checked, in words about the port.
		"http://127.0.0.1:", "http://localhost:", "http://[::1]:", "https://backlog.example:", "http://127.0.0.1:/team",
		// A port that no machine has would fail to dial, and that reads as a server
		// that is down; port 0 is where a server is started, not where it is reached.
		"http://127.0.0.1:65536", "http://localhost:78780", "https://backlog.example:443443", "http://[::1]:100000/team", "http://127.0.0.1:0",
		"http://backlog.example:7878", "ftp://127.0.0.1", "http://ana@127.0.0.1", "http://127.0.0.1:port", "127.0.0.1:7878", "",
	} {
		t.Run(server, func(t *testing.T) {
			env := project.Env{
				project.EnvProject: "demo", project.EnvActor: "ana", project.EnvDataDir: filepath.Join(root, "data"),
				project.EnvServer: server, project.EnvToken: "sesame",
			}
			cfg, err := project.Load(env, root, project.Host{Name: "box"})
			if server == "" {
				// No address is no server: there is nothing to agree on.
				if err != nil || cfg.Server != "" {
					t.Fatalf("Load = %+v, %v", cfg, err)
				}
				return
			}
			if err != nil {
				refused := wantError(t, err, api.CodeUsage)
				c, s := spied(t, server, "sesame")
				e := wantError(t, c.Call(context.Background(), api.OpExport, nil, nil), api.CodeUsage)
				if e.Message != refused.Message || !reflect.DeepEqual(e.Hints, refused.Hints) {
					t.Errorf("the configuration says:\n  %s %q\nthe client says:\n  %s %q", refused.Message, refused.Hints, e.Message, e.Hints)
				}
				if len(s.sent()) != 0 {
					t.Errorf("a request was sent")
				}
				return
			}

			want, perr := url.Parse(cfg.Server)
			if perr != nil {
				t.Fatalf("Load returned the address %q: %v", cfg.Server, perr)
			}
			c, s := spied(t, cfg.Server, cfg.Token)
			if err := c.Call(context.Background(), api.OpExport, nil, nil); err != nil {
				t.Fatalf("the configuration takes %s=%q (as %q), and the client refuses to call it: %v", project.EnvServer, server, cfg.Server, err)
			}
			sent := s.sent()
			if len(sent) != 1 || sent[0].URL.Scheme != want.Scheme || sent[0].URL.Host != want.Host || sent[0].URL.Path != want.Path+"/v1/demo/export" {
				t.Errorf("%d requests; the first went to %v, want %s and the path of the operation under it", len(sent), sent[0].URL, cfg.Server)
			}
		})
	}
}

// Blank space around the address is dropped the same way where the address is checked
// and where it is called: what was allowed is what is dialled, to the byte.
func TestHTTPCallsExactlyTheAddressItChecked(t *testing.T) {
	for _, blank := range []string{" ", "\t", "\n", "\u00a0", "\u2003", " \t \u00a0"} {
		for _, server := range []string{"http://127.0.0.1:7878" + blank, blank + "http://127.0.0.1:7878", blank + "http://127.0.0.1:7878/" + blank} {
			c, s := spied(t, server, "sesame")
			if err := c.Call(context.Background(), api.OpExport, nil, nil); err != nil {
				t.Errorf("%q: %v", server, err)
				continue
			}
			sent := s.sent()
			if len(sent) != 1 || sent[0].URL.Host != "127.0.0.1:7878" || sent[0].URL.Scheme != "http" || sent[0].URL.Path != "/v1/demo/export" {
				t.Errorf("%q: sent %d requests, the first to %v", server, len(sent), sent[0].URL)
			}
		}
		// The same blanks do not make another machine pass for this one.
		for _, server := range []string{"http://backlog.example:7878" + blank, blank + "http://backlog.example", "http://127.0.0.1" + blank + ".backlog.example"} {
			c, s := spied(t, server, "sesame")
			wantError(t, c.Call(context.Background(), api.OpExport, nil, nil), api.CodeUsage)
			if len(s.sent()) != 0 {
				t.Errorf("%q: a request was sent", server)
			}
		}
	}
}

// answering is a core that answers every operation, for a test that is about the way
// to it.
type answering struct{}

func (answering) Dispatch(context.Context, string, string, api.Meta, json.RawMessage) (json.RawMessage, error) {
	return json.RawMessage(`{}`), nil
}

// DESIGN section 8 gives a remote server one way to be reached with a token: through
// https (a reverse proxy) or through a tunnel to localhost. The server behind the proxy
// listens on a loopback address, its default, and there it refuses a Host header that
// is not a loopback name. A proxy that hands the Host header on as it came presents the
// public name, and every request ends in that refusal.
//
// What the client then prints has to lead out of it. It does not blame the token, which
// is the right one and was never looked at, and it says what repairs the setup the
// design asks for: have the proxy send the Host header of the address it forwards to.
// It does not offer to start the server on another address, which ends the refusal by
// ending the check and puts the port that speaks plain http on the network.
//
// The test server stands for the pair: TLS in front, the real handler in its loopback
// mode behind it, the Host header as the client sent it.
func TestServerBehindAProxyThatKeepsTheHostName(t *testing.T) {
	const token = "sesame"
	h, err := server.NewHandler(answering{}, server.Options{Tokens: []string{token}, Loopback: true})
	if err != nil {
		t.Fatal(err)
	}
	// forwarded is set by the proxy the test server plays, as most proxies set it.
	forwarded := false
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if forwarded {
			r.Header.Set("X-Forwarded-For", "203.0.113.7")
		}
		h.ServeHTTP(w, r)
	}))
	defer srv.Close()
	upstream := srv.Listener.Addr().String()

	// call runs one operation against address, whose every connection ends at srv.
	call := func(address, token string) error {
		c := NewHTTP(address, token, "demo", testMeta)
		defer c.Close()
		tr := srv.Client().Transport.(*http.Transport).Clone()
		tr.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, upstream)
		}
		c.hc.Transport = tr
		return c.Call(context.Background(), api.OpExport, nil, nil)
	}

	// Under a loopback name the server answers: the token is the right one.
	if err := call(srv.URL, token); err != nil {
		t.Fatalf("reached as %s: %v", srv.URL, err)
	}

	// The certificate of the test server is good for *.example.com.
	for _, forwarded = range []bool{false, true} {
		e := wantError(t, call("https://backlog.example.com", token), api.CodeUnauthorized)
		if !strings.Contains(e.Message, `does not answer to the host name "backlog.example.com"`) {
			t.Errorf("message = %q", e.Message)
		}
		hints := strings.Join(e.Hints, "\n")
		if strings.Contains(hints, project.EnvToken) || strings.Contains(hints, "token") {
			t.Errorf("the token is the right one and was never checked, and a hint is about it: %q", e.Hints)
		}
		if strings.Contains(hints, "--addr") {
			t.Errorf("a hint offers another address to listen on: %q", e.Hints)
		}
		// The hint for the proxy names the address the proxy forwards to, and comes
		// first when the request shows that it came through one.
		at := 1
		if forwarded {
			at = 0
		}
		if len(e.Hints) != 2 || !strings.Contains(e.Hints[at], "proxy") || !strings.Contains(e.Hints[at], "send the Host header of the address it forwards to ("+upstream+")") {
			t.Errorf("forwarded %v: hints = %q, want hint %d to say what to change at the proxy", forwarded, e.Hints, at)
		}
		if !strings.Contains(e.Hints[1-at], "http://"+upstream) {
			t.Errorf("forwarded %v: hints = %q, want the other to name the address on the server's machine", forwarded, e.Hints)
		}
	}

	// A token that is wrong is still said to be wrong, under the name the server
	// answers to.
	e := wantError(t, call(srv.URL, "wrong"), api.CodeUnauthorized)
	if !strings.Contains(e.Hints[0], "does not accept the token in "+project.EnvToken) {
		t.Errorf("a wrong token: hints = %q", e.Hints)
	}
}
