package client

import (
	"context"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/ostrenkiy/tq/internal/api"
	"github.com/ostrenkiy/tq/internal/project"
)

// The tests in this file were written against the change that closed four security
// rules. Each one shows something the change left open or broke in this package.
// THEY FAIL BY DESIGN until the code is fixed: do not weaken them, fix what they show.

// The address is checked twice, when the configuration is resolved (project.Load, by
// project.CheckServer) and again by the client, "so that the text that is checked and
// the text that is called are one and the same" (NewHTTP). The two do not agree on an
// address whose port is empty, which is what
//
//	TQ_SERVER=http://127.0.0.1:$PORT
//
// gives when PORT is not set. Load accepts it, the client refuses it, and the reason it
// gives is wrong: nothing would go to another address. net/http drops the empty port
// when it builds the request, and the client, which compares the host it checked with
// the host of the request, takes the missing colon for another host. The user is told
// that the request would go elsewhere, to check an address that looks right, and, since
// the error is the client's and not the configuration's, to read the command's help.
//
// Either answer is fine: the address is called (port 80 or 443, as every HTTP client
// reads it), or it is refused where addresses are checked, in words about the port.
func TestAttackAnAddressTheConfigurationAcceptsCanBeCalled(t *testing.T) {
	root := t.TempDir()
	for server, wantHost := range map[string]string{
		"http://127.0.0.1:":        "127.0.0.1",
		"http://localhost:":        "localhost",
		"http://[::1]:":            "::1",
		"https://backlog.example:": "backlog.example",
	} {
		t.Run(server, func(t *testing.T) {
			env := project.Env{
				project.EnvProject: "demo", project.EnvActor: "ana", project.EnvDataDir: filepath.Join(root, "data"),
				project.EnvServer: server, project.EnvToken: "sesame",
			}
			cfg, err := project.Load(env, root, project.Host{Name: "box"})
			if err != nil {
				// Refused up front: then it has to say what is wrong with it.
				e := wantError(t, err, api.CodeUsage)
				if !strings.Contains(e.Message+strings.Join(e.Hints, " "), "port") {
					t.Errorf("the refusal should be about the port: %q %q", e.Message, e.Hints)
				}
				return
			}

			c, s := spied(t, cfg.Server, cfg.Token)
			err = c.Call(context.Background(), api.OpExport, nil, nil)
			if err != nil {
				t.Fatalf("project.Load accepts %s=%s (as %q), and the client then refuses to call it: %v",
					project.EnvServer, server, cfg.Server, err)
			}
			sent := s.sent()
			if len(sent) != 1 || sent[0].URL.Hostname() != wantHost || sent[0].URL.Port() != "" {
				t.Errorf("%d requests; the first went to %v, want host %s and the default port", len(sent), sent[0].URL, wantHost)
			}
		})
	}
}

// A token that cannot travel in a header is never sent: net/http refuses to write the
// header. The usual way to get one is a token file with Windows line ends read into the
// variable, which leaves a carriage return at the end. The server holds its own tokens
// to that rule when it starts (checkToken), so such a token cannot be right. The client
// finds out only from the transport's failure and reports it as an unreachable server:
// class unavailable, marked retryable, with hints to check that a server is running and
// what the address is. An agent that goes by the class tries again for ever, and
// nothing it is told to check is what is wrong.
//
// This is outside the letter of the four rules (nothing leaks, nothing is sent), and
// older than the change: it is the token's own error path, and it has the wrong class.
func TestAttackATokenThatCannotBeSentIsNotAServerThatIsDown(t *testing.T) {
	for name, token := range map[string]string{
		"a carriage return at the end": "sesame-0123\r",
		"a line break in the middle":   "sesame\n0123",
		"a delete":                     "sesame\x7f0123",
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
			if err == nil {
				t.Fatalf("the call went through; the server saw %q", seen)
			}
			e, ok := err.(*api.Error)
			if !ok {
				t.Fatalf("error is %T: %v", err, err)
			}
			all := e.Message + "\n" + strings.Join(e.Hints, "\n")
			if e.Code != api.CodeUsage || e.Retryable || !strings.Contains(all, project.EnvToken) {
				t.Errorf("class %s (retryable: %v), want a usage error that names %s: the token can never be sent, and trying again changes nothing\n  message: %s\n  hints: %q",
					e.Code, e.Retryable, project.EnvToken, e.Message, e.Hints)
			}
			if strings.Contains(all, "sesame") {
				t.Errorf("the error repeats the token: %q", all)
			}
			mu.Lock()
			defer mu.Unlock()
			if len(seen) != 0 {
				t.Errorf("the server received a request: %q", seen)
			}
		})
	}
}
