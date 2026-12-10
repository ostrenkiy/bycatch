package client

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/ostrenkiy/tq/internal/api"
	"github.com/ostrenkiy/tq/internal/project"
)

// The tests in this file were written against the change that closed four security
// rules. Each one shows something the change left open or broke in this package.
// THEY FAIL BY DESIGN until the code is fixed: do not weaken them, fix what they show.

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
