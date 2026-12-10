package client

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ostrenkiy/tq/internal/api"
	"github.com/ostrenkiy/tq/internal/project"
	"github.com/ostrenkiy/tq/internal/server"
)

// The tests in this file are an attacker's: each one states something the HTTP client
// has to hold (DESIGN section 8) and does not yet, and FAILS BY DESIGN until it does.
// They are here for the next engineer to watch fail, fix, and fold into the lasting
// tests.

// An address that can never work is a usage error that names the variable, raised
// before anything is dialled: that is what the client does for an empty port and for a
// token that no header can carry, and why ("that failure would read as a server that
// is down: retryable, with nothing to check but the address").
//
// A port above 65535 gets no such answer. The address passes project.CheckServer, the
// dial fails with "address 99999: invalid port", and the client reports a server that
// cannot be reached: class unavailable, retryable, exit 1, with the hint to check that
// a server is running there. An agent tries again; it can do so for ever.
func TestAttackPortThatNoMachineHasReadsAsAServerThatIsDown(t *testing.T) {
	for _, server := range []string{"http://127.0.0.1:65536", "http://127.0.0.1:99999", "http://localhost:78780", "http://[::1]:100000"} {
		t.Run(server, func(t *testing.T) {
			for _, token := range []string{"", "sesame"} {
				c := NewHTTP(server, token, "demo", testMeta)
				err := c.Call(context.Background(), api.OpExport, nil, nil)
				c.Close()
				if err == nil {
					t.Fatalf("a call to %s succeeded", server)
				}
				e := api.AsError(err)
				if e.Code != api.CodeUsage || e.Retryable {
					t.Errorf("token %q: the error is %s (retryable %v, exit %d): %q; want a usage error about the port in %s, which no retry repairs",
						token, e.Code, e.Retryable, e.Code.ExitCode(), e.Message, project.EnvServer)
				}
				if !strings.Contains(e.Message, project.EnvServer) {
					t.Errorf("token %q: message %q does not name %s", token, e.Message, project.EnvServer)
				}
			}
		})
	}
}

// What answers at the address is told from a server of ours by its reply: fromStatus
// and notOurs exist for "something between this client and the server answered, or the
// address is not a server of ours at all", and a 200 that is empty or not JSON is
// reported that way (TestHTTPRepliesThatAreNotOurs).
//
// A 200 whose JSON is not the envelope is not. A server of ours always writes
// {"result":…} or {"error":{…}}; a reply of {} or {"status":"ok"}, as a catch-all
// development server, a mock or a gateway's default route gives to any POST, has
// neither. The client takes it for a result that is empty: the call succeeds, the
// typed result stays zero, and the command prints an empty backlog and exits 0. With
// the variable pointing at the wrong port, `ready` says nothing is ready and a `done`
// or a `note` is "written" nowhere. The wrong address is never mentioned.
func TestAttackAReplyThatIsNoEnvelopeCountsAsAResult(t *testing.T) {
	for name, body := range map[string]string{
		"an empty object":                   `{}`,
		"some other service's JSON":         `{"status":"ok","data":[1,2,3]}`,
		"null":                              `null`,
		"an error object that says nothing": `{"error":{}}`,
	} {
		t.Run(name, func(t *testing.T) {
			c, srv := serve(t, "tok", func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				io.WriteString(w, body)
			})
			res := api.ReadyResult{Total: -1}
			err := c.Call(context.Background(), api.OpReady, api.ReadyArgs{}, &res)
			if err == nil {
				t.Fatalf("the reply %s was taken for a result: no error, result %+v; want an error that says %s is not a server of ours", body, res, srv.URL)
			}
			e := wantError(t, err, api.CodeInternal)
			if all := e.Message + "\n" + strings.Join(e.Hints, "\n"); !strings.Contains(all, srv.URL) || !strings.Contains(all, "/healthz") {
				t.Errorf("error %q %q should name the address and how to check it", e.Message, e.Hints)
			}
		})
	}

	// What a server of ours sends for an operation that returns nothing stays a success.
	c, _ := serve(t, "tok", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, `{"result":null}`) })
	if err := c.Call(context.Background(), api.OpReady, api.ReadyArgs{}, &api.ReadyResult{}); err != nil {
		t.Errorf(`{"result":null}: %v`, err)
	}
}

// answering is a core that answers every operation, for a test that is about the way
// to it.
type answering struct{}

func (answering) Dispatch(context.Context, string, string, api.Meta, json.RawMessage) (json.RawMessage, error) {
	return json.RawMessage(`{}`), nil
}

// DESIGN section 8 gives a remote server one way to be reached with a token: "through
// https:// (a reverse proxy) or through a tunnel to localhost", and the refusal of
// plain http says so in its hints ("put a reverse proxy with TLS in front of the
// server"). The server behind the proxy listens on a loopback address, which is its
// default, and a server on a loopback address "rejects a Host header that is not a
// loopback name".
//
// The two do not meet. A reverse proxy that hands the Host header on as it came
// (Caddy, Traefik, HAProxy, cloudflared and ngrok do so unless told otherwise; nginx
// and Apache do not) presents the public name to the server, the server refuses every
// request, and the client, with the right token, over https, reports this:
//
//	error: this server listens on a loopback address and does not answer to the host name "backlog.example.com"
//	  try: the server at https://backlog.example.com does not accept the token in TQ_TOKEN: set it to one that server was started with
//	  try: reach it as 127.0.0.1 or localhost
//	  try: to serve other machines, start it on another address: tq serve --addr HOST:PORT
//
// The first hint is false: the token was never looked at and is the right one. The
// client adds it to every error of class unauthorized, whatever was refused. The
// second cannot be followed from another machine. The third is the one that works,
// and it is the wrong way: started on another address the server no longer checks the
// host name, so the proxy gets through, and the port that speaks plain http is on the
// network. None of the three says what repairs the setup the design asks for: have
// the proxy send the Host header of the address it forwards to.
//
// The test server below stands for that pair: TLS in front, the real handler in its
// loopback mode behind it, the Host header as the client sent it.
func TestAttackServerBehindAReverseProxyBlamesTheToken(t *testing.T) {
	const token = "sesame"
	h, err := server.NewHandler(answering{}, server.Options{Tokens: []string{token}, Loopback: true})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewTLSServer(h)
	defer srv.Close()

	// call runs one operation against address, whose every connection ends at srv.
	call := func(address string) error {
		c := NewHTTP(address, token, "demo", testMeta)
		defer c.Close()
		tr := srv.Client().Transport.(*http.Transport).Clone()
		tr.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
		}
		c.hc.Transport = tr
		return c.Call(context.Background(), api.OpExport, nil, nil)
	}

	// The token is right: under a loopback name the same server answers.
	if err := call(srv.URL); err != nil {
		t.Fatalf("reached as %s: %v", srv.URL, err)
	}

	// The certificate of the test server is good for *.example.com.
	err = call("https://backlog.example.com")
	if err == nil {
		return // the server answered under its public name: nothing left to say
	}
	e := api.AsError(err)
	hints := strings.Join(e.Hints, "\n")
	if strings.Contains(hints, "does not accept the token") || strings.Contains(hints, "set "+project.EnvToken) {
		t.Errorf("the token is the right one and was never checked, and the error blames it:\nerror: %s\n  try: %s", e.Message, strings.Join(e.Hints, "\n  try: "))
	}
	if !strings.Contains(strings.ToLower(e.Message+"\n"+hints), "proxy") {
		t.Errorf("no hint is a next step for a server that is reached through a reverse proxy, which is how the design has a remote server reached:\n  try: %s", strings.Join(e.Hints, "\n  try: "))
	}
}
